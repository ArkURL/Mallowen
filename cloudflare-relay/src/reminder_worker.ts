import { sendResendEmail } from "./email";
import { metrics } from "./metrics";
import {
  CHANNEL_WXPUSHER,
  EMAIL_CONTENT_FULL,
  EMAIL_RETRY_DELAYS_MICROS,
  MAX_EMAIL_ATTEMPTS,
  SendError,
  emailConfigRow,
  emailVerified,
  resendConfig,
  sptHint,
  truncateErrorText,
  wxPusherConfigRow,
  wxPusherEnvConfig,
} from "./reminders";
import type { EmailDeliveryRow, Env } from "./types";
import { nowMicros } from "./util";
import { sendWxPusher } from "./wxpusher";

// Keep each cron invocation well inside Workers' subrequest limits; the next
// minute's trigger continues any remaining deliveries.
const MAX_DELIVERIES_PER_RUN = 10;

export function formatReminderTime(micros: number, timezone: string): string {
  const date = new Date(micros / 1000);
  let tz = timezone.trim();
  if (tz === "" || tz === "Local") {
    tz = "UTC";
  }
  try {
    return new Intl.DateTimeFormat("sv-SE", {
      timeZone: tz,
      year: "numeric",
      month: "2-digit",
      day: "2-digit",
      hour: "2-digit",
      minute: "2-digit",
      hourCycle: "h23",
      timeZoneName: "short",
    }).format(date);
  } catch {
    return date.toISOString().replace("T", " ").slice(0, 16) + " UTC";
  }
}

export function buildReminderMessage(row: EmailDeliveryRow): { summary: string; content: string } {
  const when = formatReminderTime(row.fire_at, row.timezone);
  if (row.content_mode === EMAIL_CONTENT_FULL && row.title !== "") {
    const lines: string[] = [`Reminder: ${row.title}`];
    if (row.project !== "") {
      lines.push(`Project: ${row.project}`);
    }
    lines.push(`Time: ${when}`);
    if (row.due_at !== 0) {
      lines.push(`Due: ${formatReminderTime(row.due_at, row.timezone)}`);
    }
    let content = lines.join("\n");
    if (row.body.trim() !== "") {
      content += `\n\n${row.body.trim()}`;
    }
    content += "\n\n— Mallowen";
    return { summary: `Mallowen reminder: ${row.title}`, content };
  }
  return {
    summary: "Mallowen reminder",
    content: `You have a Mallowen reminder scheduled for ${when}.\n\nOpen Mallowen on your Mac to view the task.\n\n— Mallowen\n`,
  };
}

async function finishDelivery(
  env: Env,
  row: EmailDeliveryRow,
  status: string,
  lastError: string,
  attempts: number,
  nextAttemptAt: number,
  now: number,
): Promise<void> {
  let delivery: D1PreparedStatement;
  if (status === "sent") {
    delivery = env.DB.prepare(
      "UPDATE email_delivery SET status = 'sent', attempts = ?, last_error = '', sent_at = ? WHERE id = ? AND workspace_id = ?",
    ).bind(attempts, now, row.id, row.workspace_id);
  } else if (status === "pending") {
    delivery = env.DB.prepare(
      "UPDATE email_delivery SET status = 'pending', attempts = ?, last_error = ?, next_attempt_at = ? WHERE id = ? AND workspace_id = ?",
    ).bind(attempts, lastError, nextAttemptAt, row.id, row.workspace_id);
  } else if (status === "canceled") {
    delivery = env.DB.prepare(
      "UPDATE email_delivery SET status = 'canceled', last_error = ? WHERE id = ? AND workspace_id = ?",
    ).bind(lastError, row.id, row.workspace_id);
  } else {
    status = "failed";
    delivery = env.DB.prepare(
      "UPDATE email_delivery SET status = 'failed', attempts = ?, last_error = ?, next_attempt_at = 0 WHERE id = ? AND workspace_id = ?",
    ).bind(attempts, lastError, row.id, row.workspace_id);
  }
  const stmts: D1PreparedStatement[] = [delivery];
  if (status !== "pending") {
    stmts.push(
      env.DB.prepare(
        `UPDATE email_reminder SET status = CASE
           WHEN EXISTS (
             SELECT 1 FROM email_delivery d
             WHERE d.workspace_id = ? AND d.reminder_id = ? AND d.fire_at = ? AND d.status IN ('pending', 'sending')
           ) THEN 'pending'
           ELSE ?
         END, updated_at = ?
         WHERE workspace_id = ? AND reminder_id = ? AND fire_at = ?`,
      ).bind(
        row.workspace_id,
        row.reminder_id,
        row.fire_at,
        status,
        now,
        row.workspace_id,
        row.reminder_id,
        row.fire_at,
      ),
    );
  }
  await env.DB.batch(stmts);
}

async function claimDelivery(env: Env, row: EmailDeliveryRow): Promise<boolean> {
  const res = await env.DB.prepare(
    "UPDATE email_delivery SET status = 'sending' WHERE id = ? AND workspace_id = ? AND status = 'pending'",
  )
    .bind(row.id, row.workspace_id)
    .run();
  return ((res.meta as { changes?: number } | undefined)?.changes ?? 0) > 0;
}

// processReminderQueue sends due reminder deliveries for every workspace and
// updates their retry state. It runs from the per-minute cron trigger and can
// be called directly in tests.
export async function processReminderQueue(env: Env): Promise<number> {
  const now = nowMicros();
  const rows = await env.DB.prepare(
    `SELECT id, workspace_id, channel, reminder_id, fire_at, recipient, content_mode,
            title, body, project, due_at, timezone, status, attempts, last_error,
            next_attempt_at, created_at, sent_at
     FROM email_delivery
     WHERE status = 'pending' AND next_attempt_at <= ?
     ORDER BY next_attempt_at ASC, fire_at ASC LIMIT ?`,
  )
    .bind(now, MAX_DELIVERIES_PER_RUN)
    .all<EmailDeliveryRow>();
  let processed = 0;
  for (const row of rows.results) {
    if (!(await claimDelivery(env, row))) {
      continue;
    }
    processed++;
    const isWx = row.channel === CHANNEL_WXPUSHER;
    let sendErr: unknown = null;
    if (isWx) {
      const wxEnv = wxPusherEnvConfig(env);
      const wx = await wxPusherConfigRow(env, row.workspace_id);
      if (!wxEnv.enabled || wx.enabled === 0 || wx.spt.trim() === "" || sptHint(wx.spt) !== row.recipient) {
        await finishDelivery(env, row, "canceled", "WxPusher configuration changed", row.attempts, 0, nowMicros());
        continue;
      }
      const message = buildReminderMessage(row);
      try {
        await sendWxPusher(env, { spt: wx.spt, summary: message.summary, content: message.content });
      } catch (err) {
        sendErr = err;
      }
    } else {
      const sender = resendConfig(env);
      const cfg = await emailConfigRow(env, row.workspace_id);
      if (
        sender === null ||
        cfg.enabled === 0 ||
        !emailVerified(cfg) ||
        cfg.recipient !== row.recipient
      ) {
        await finishDelivery(env, row, "canceled", "email configuration changed", row.attempts, 0, nowMicros());
        continue;
      }
      const message = buildReminderMessage(row);
      try {
        await sendResendEmail(env, {
          to: row.recipient,
          subject: message.summary,
          text: message.content,
          idempotencyKey: row.id,
        });
      } catch (err) {
        sendErr = err;
      }
    }
    const finishedAt = nowMicros();
    if (sendErr === null) {
      if (isWx) {
        metrics.wxpusherSent++;
      } else {
        metrics.emailsSent++;
      }
      await finishDelivery(env, row, "sent", "", row.attempts + 1, 0, finishedAt);
      continue;
    }
    if (isWx) {
      metrics.wxpusherFailed++;
    } else {
      metrics.emailsFailed++;
    }
    const attempts = row.attempts + 1;
    const errText = truncateErrorText(sendErr instanceof Error ? sendErr.message : String(sendErr));
    const retryable = sendErr instanceof SendError ? sendErr.retryable : true;
    let status = "failed";
    let nextAttemptAt = 0;
    if (attempts < MAX_EMAIL_ATTEMPTS && retryable) {
      status = "pending";
      const delay = EMAIL_RETRY_DELAYS_MICROS[Math.min(attempts - 1, EMAIL_RETRY_DELAYS_MICROS.length - 1)];
      nextAttemptAt = finishedAt + delay;
    }
    await finishDelivery(env, row, status, errText, attempts, nextAttemptAt, finishedAt);
    console.error(
      JSON.stringify({
        level: "error",
        event: "reminder_delivery_failed",
        channel: row.channel,
        reminder_id: row.reminder_id,
        attempt: attempts,
        error: errText,
      }),
    );
  }
  return processed;
}
