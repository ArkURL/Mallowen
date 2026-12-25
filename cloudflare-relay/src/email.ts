import { authenticate } from "./auth";
import { RelayError, jsonResponse, methodNotAllowed } from "./errors";
import type {
  EmailDelivery,
  EmailDeliveryList,
  EmailReminder,
  EmailReminderInfo,
  EmailReminderList,
  EmailScheduleResult,
  EmailTestResult,
  EmailVerifyResult,
} from "./protocol";
import { checkRateLimit } from "./ratelimit";
import {
  CHANNEL_EMAIL,
  CHANNEL_WXPUSHER,
  EMAIL_CONTENT_FULL,
  EMAIL_SEND_TIMEOUT_MS,
  EMAIL_VERIFY_TTL_MICROS,
  MAX_EMAIL_BODY,
  MAX_EMAIL_BODY_RUNES,
  MAX_EMAIL_PROJECT_RUNES,
  MAX_EMAIL_REMINDERS,
  MAX_EMAIL_TITLE_RUNES,
  SendError,
  cancelEmptyRemindersStatement,
  contentModeOrDefault,
  deliveryUpsertStatement,
  emailConfigResponse,
  emailConfigRow,
  emailVerified,
  latestSeq,
  reminderContentFor,
  resendConfig,
  sptHint,
  truncateErrorText,
  validEmailRecipient,
  validIdempotencyKey,
  validTimezone,
  wxPusherConfigRow,
  wxPusherEnvConfig,
} from "./reminders";
import type { Env } from "./types";
import { isRecord, nowMicros, readJson, runeLength, sha256Hex } from "./util";

const EMAIL_VERIFY_MINUTE_LIMIT = { limit: 1, window: 60 };
const EMAIL_VERIFY_HOUR_LIMIT = { limit: 5, window: 3600 };
const EMAIL_CONFIRM_LIMIT = { limit: 10, window: 60 };
const EMAIL_TEST_LIMIT = { limit: 1, window: 60 };
const MAX_RESEND_RESPONSE = 64 << 10;

function readBool(body: Record<string, unknown>, key: string): boolean | null {
  const value = body[key];
  if (value === undefined || value === null) {
    return false;
  }
  return typeof value === "boolean" ? value : null;
}

function readString(body: Record<string, unknown>, key: string): string | null {
  const value = body[key];
  if (value === undefined || value === null) {
    return "";
  }
  return typeof value === "string" ? value : null;
}

async function rateLimitOrThrow(
  env: Env,
  workspaceID: string,
  bucket: string,
  spec: { limit: number; window: number },
): Promise<void> {
  const ok = await checkRateLimit(env, `${bucket}:${workspaceID}`, spec.limit, spec.window);
  if (!ok) {
    throw new RelayError(429, "rate_limited", "too many email requests", { "Retry-After": "60" });
  }
}

function newEmailCode(): string {
  const values = new Uint32Array(1);
  crypto.getRandomValues(values);
  return String(values[0] % 1_000_000).padStart(6, "0");
}

function constantTimeEqual(a: string, b: string): boolean {
  if (a.length !== b.length) {
    return false;
  }
  let diff = 0;
  for (let i = 0; i < a.length; i++) {
    diff |= a.charCodeAt(i) ^ b.charCodeAt(i);
  }
  return diff === 0;
}

function resendError(status: number, body: string): SendError {
  let code = "";
  let message = "";
  try {
    const parsed = JSON.parse(body) as { name?: unknown; code?: unknown; message?: unknown };
    if (typeof parsed.code === "string" && parsed.code.trim() !== "") {
      code = parsed.code.trim();
    } else if (typeof parsed.name === "string" && parsed.name.trim() !== "") {
      code = parsed.name.trim();
    }
    if (typeof parsed.message === "string") {
      message = parsed.message.trim();
    }
  } catch {
    // Fall back to the raw body below.
  }
  if (message === "") {
    message = body.trim() || "Resend request failed";
  }
  const retryable = status === 408 || status === 425 || status === 429 || status >= 500;
  return new SendError("resend", truncateErrorText(message, 300), { statusCode: status, code, retryable });
}

export async function sendResendEmail(
  env: Env,
  msg: { to: string; subject: string; text: string; idempotencyKey?: string },
): Promise<void> {
  const config = resendConfig(env);
  if (!config) {
    throw new SendError("resend", "email service is not configured", { retryable: false });
  }
  const recipient = validEmailRecipient(msg.to);
  if (!recipient.ok || recipient.value === "") {
    throw new SendError("resend", "relay: invalid email recipient", { retryable: false });
  }
  const payload = JSON.stringify({
    from: config.from,
    to: [recipient.value],
    subject: msg.subject,
    text: msg.text,
  });
  const headers: Record<string, string> = {
    Authorization: `Bearer ${config.apiKey}`,
    "Content-Type": "application/json",
    Accept: "application/json",
    "User-Agent": "Mallowen-Relay",
  };
  const idempotencyKey = validIdempotencyKey(msg.idempotencyKey ?? "");
  if (idempotencyKey !== "") {
    headers["Idempotency-Key"] = idempotencyKey;
  }
  let response: Response;
  try {
    response = await fetch(`${config.baseURL}/emails`, {
      method: "POST",
      headers,
      body: payload,
      signal: AbortSignal.timeout(EMAIL_SEND_TIMEOUT_MS),
    });
  } catch (err) {
    throw new SendError("resend", err instanceof Error ? err.message : String(err), { retryable: true });
  }
  const raw = await response.text();
  if (response.status >= 200 && response.status < 300) {
    return;
  }
  throw resendError(response.status, raw);
}

async function getEmailConfig(request: Request, env: Env, workspaceID: string): Promise<Response> {
  const row = await emailConfigRow(env, workspaceID);
  return jsonResponse(emailConfigResponse(row, resendConfig(env)));
}

async function putEmailConfig(request: Request, env: Env, workspaceID: string): Promise<Response> {
  const body = await readJson<unknown>(request, MAX_EMAIL_BODY, "email config body is too large");
  if (!isRecord(body)) {
    throw new RelayError(400, "invalid_request", "invalid JSON body");
  }
  const enabled = readBool(body, "enabled");
  const recipientRaw = readString(body, "recipient");
  const contentModeRaw = readString(body, "content_mode");
  if (enabled === null || recipientRaw === null || contentModeRaw === null) {
    throw new RelayError(400, "invalid_request", "invalid JSON body");
  }
  const recipientResult = validEmailRecipient(recipientRaw);
  if (!recipientResult.ok) {
    throw new RelayError(400, "invalid_request", "invalid recipient email");
  }
  const recipient = recipientResult.value;
  if (enabled && recipient === "") {
    throw new RelayError(400, "email_not_configured", "recipient email is required");
  }
  const contentMode = contentModeOrDefault(contentModeRaw);
  if (contentMode === null) {
    throw new RelayError(400, "invalid_request", "content_mode must be generic or full");
  }
  const sender = resendConfig(env);
  if (enabled && sender === null) {
    throw new RelayError(503, "email_unavailable", "email service is not configured");
  }
  const prev = await emailConfigRow(env, workspaceID);
  const wx = await wxPusherConfigRow(env, workspaceID);
  const wxFull = wx.enabled !== 0 && wx.spt.trim() !== "" && wx.content_mode === EMAIL_CONTENT_FULL;
  const now = nowMicros();
  const recipientChanged = prev.recipient.toLowerCase() !== recipient.toLowerCase();
  const stmts: D1PreparedStatement[] = [
    env.DB.prepare(
      `INSERT INTO email_config(workspace_id, enabled, recipient, content_mode, verified_at, verify_hash, verify_expires_at, updated_at)
       VALUES(?, ?, ?, ?, 0, NULL, 0, ?)
       ON CONFLICT(workspace_id) DO UPDATE SET
         enabled = excluded.enabled,
         recipient = excluded.recipient,
         content_mode = excluded.content_mode,
         verified_at = CASE WHEN lower(email_config.recipient) = lower(excluded.recipient) THEN email_config.verified_at ELSE 0 END,
         verify_hash = CASE WHEN lower(email_config.recipient) = lower(excluded.recipient) THEN email_config.verify_hash ELSE NULL END,
         verify_expires_at = CASE WHEN lower(email_config.recipient) = lower(excluded.recipient) THEN email_config.verify_expires_at ELSE 0 END,
         updated_at = excluded.updated_at`,
    ).bind(workspaceID, enabled ? 1 : 0, recipient, contentMode, now),
  ];
  if (recipientChanged || !enabled) {
    stmts.push(
      env.DB.prepare(
        "UPDATE email_delivery SET status = 'canceled' WHERE workspace_id = ? AND channel = 'email' AND status = 'pending'",
      ).bind(workspaceID),
      cancelEmptyRemindersStatement(env, workspaceID, now),
    );
  }
  if (contentMode !== EMAIL_CONTENT_FULL || recipientChanged) {
    stmts.push(
      env.DB.prepare(
        "UPDATE email_delivery SET title = '', body = '', project = '', due_at = 0 WHERE workspace_id = ? AND channel = 'email'",
      ).bind(workspaceID),
    );
    if (!wxFull) {
      stmts.push(
        env.DB.prepare(
          "UPDATE email_reminder SET title = '', body = '', project = '', due_at = 0 WHERE workspace_id = ?",
        ).bind(workspaceID),
      );
    }
  }
  await env.DB.batch(stmts);
  const row = await emailConfigRow(env, workspaceID);
  return jsonResponse(emailConfigResponse(row, sender));
}

async function sendEmailVerify(request: Request, env: Env, workspaceID: string): Promise<Response> {
  const sender = resendConfig(env);
  if (sender === null) {
    throw new RelayError(503, "email_unavailable", "email service is not configured");
  }
  await rateLimitOrThrow(env, workspaceID, "email_verify_minute", EMAIL_VERIFY_MINUTE_LIMIT);
  await rateLimitOrThrow(env, workspaceID, "email_verify_hour", EMAIL_VERIFY_HOUR_LIMIT);
  const cfg = await emailConfigRow(env, workspaceID);
  if (cfg.recipient === "") {
    throw new RelayError(400, "email_not_configured", "recipient email is not configured");
  }
  if (emailVerified(cfg)) {
    throw new RelayError(409, "already_verified", "email recipient is already verified");
  }
  const code = newEmailCode();
  const now = nowMicros();
  const expiresAt = now + EMAIL_VERIFY_TTL_MICROS;
  const hash = await sha256Hex(`${workspaceID}:${code}`);
  const res = await env.DB.prepare(
    "UPDATE email_config SET verify_hash = ?, verify_expires_at = ?, updated_at = ? WHERE workspace_id = ?",
  )
    .bind(hash, expiresAt, now, workspaceID)
    .run();
  if (((res.meta as { changes?: number } | undefined)?.changes ?? 0) === 0) {
    throw new RelayError(400, "email_not_configured", "recipient email is not configured");
  }
  const subject = "Mallowen verification code";
  const text = `Your Mallowen verification code is ${code}.\n\nIt expires in 10 minutes.\n\n— Mallowen\n`;
  try {
    await sendResendEmail(env, { to: cfg.recipient, subject, text });
  } catch (err) {
    await env.DB.prepare(
      "UPDATE email_config SET verify_hash = NULL, verify_expires_at = 0 WHERE workspace_id = ?",
    )
      .bind(workspaceID)
      .run();
    console.error(
      JSON.stringify({
        level: "error",
        event: "email_verification_send_failed",
        error: truncateErrorText(err instanceof Error ? err.message : String(err)),
      }),
    );
    throw new RelayError(503, "email_unavailable", "could not send verification email");
  }
  const result: EmailVerifyResult = { sent: true, expires_at: expiresAt };
  return jsonResponse(result);
}

async function confirmEmailVerify(request: Request, env: Env, workspaceID: string): Promise<Response> {
  await rateLimitOrThrow(env, workspaceID, "email_confirm", EMAIL_CONFIRM_LIMIT);
  const body = await readJson<unknown>(request, MAX_EMAIL_BODY, "request body is too large");
  if (!isRecord(body)) {
    throw new RelayError(400, "invalid_request", "invalid JSON body");
  }
  const codeRaw = readString(body, "code");
  if (codeRaw === null) {
    throw new RelayError(400, "invalid_request", "invalid JSON body");
  }
  const code = codeRaw.trim();
  if (code.length !== 6) {
    throw new RelayError(400, "invalid_code", "invalid verification code");
  }
  const cfg = await emailConfigRow(env, workspaceID);
  if (cfg.recipient === "") {
    throw new RelayError(400, "email_not_configured", "recipient email is not configured");
  }
  if (emailVerified(cfg)) {
    throw new RelayError(409, "already_verified", "email recipient is already verified");
  }
  if (!cfg.verify_hash) {
    throw new RelayError(400, "invalid_code", "invalid verification code");
  }
  const now = nowMicros();
  if (cfg.verify_expires_at <= now) {
    throw new RelayError(410, "code_expired", "verification code expired");
  }
  const hash = await sha256Hex(`${workspaceID}:${code}`);
  if (!constantTimeEqual(cfg.verify_hash, hash)) {
    throw new RelayError(400, "invalid_code", "invalid verification code");
  }
  await env.DB.prepare(
    "UPDATE email_config SET verified_at = ?, verify_hash = NULL, verify_expires_at = 0, updated_at = ? WHERE workspace_id = ?",
  )
    .bind(now, now, workspaceID)
    .run();
  const updated = await emailConfigRow(env, workspaceID);
  return jsonResponse(emailConfigResponse(updated, resendConfig(env)));
}

function parseReminder(raw: unknown, index: number): Required<EmailReminder> {
  if (!isRecord(raw)) {
    throw new RelayError(400, "invalid_request", `reminders[${index}]: invalid reminder`);
  }
  const reminderID = raw.reminder_id;
  if (typeof reminderID !== "string" || reminderID === "" || reminderID.length > 128) {
    throw new RelayError(400, "invalid_request", `reminders[${index}]: invalid reminder_id`);
  }
  const todoID = raw.todo_id;
  if (typeof todoID !== "string" || todoID === "" || todoID.length > 128) {
    throw new RelayError(400, "invalid_request", `reminders[${index}]: invalid todo_id`);
  }
  const fireAt = raw.fire_at;
  if (typeof fireAt !== "number" || !Number.isSafeInteger(fireAt) || fireAt <= 0) {
    throw new RelayError(400, "invalid_request", `reminders[${index}]: invalid fire_at`);
  }
  let dueAt = 0;
  if (raw.due_at !== undefined && raw.due_at !== null) {
    if (typeof raw.due_at !== "number" || !Number.isSafeInteger(raw.due_at) || raw.due_at < 0) {
      throw new RelayError(400, "invalid_request", `reminders[${index}]: invalid due_at`);
    }
    dueAt = raw.due_at;
  }
  let timezone = "";
  if (raw.timezone !== undefined && raw.timezone !== null) {
    if (typeof raw.timezone !== "string" || !validTimezone(raw.timezone)) {
      throw new RelayError(400, "invalid_request", `reminders[${index}]: invalid timezone`);
    }
    timezone = raw.timezone;
  }
  const optionalText = (key: string, maxRunes: number): string => {
    const value = raw[key];
    if (value === undefined || value === null) {
      return "";
    }
    if (typeof value !== "string") {
      throw new RelayError(400, "invalid_request", `reminders[${index}]: invalid ${key}`);
    }
    if (runeLength(value) > maxRunes) {
      throw new RelayError(400, "invalid_request", `reminders[${index}]: ${key} is too long`);
    }
    return value;
  };
  return {
    reminder_id: reminderID,
    todo_id: todoID,
    fire_at: fireAt,
    due_at: dueAt,
    timezone,
    title: optionalText("title", MAX_EMAIL_TITLE_RUNES),
    body: optionalText("body", MAX_EMAIL_BODY_RUNES),
    project: optionalText("project", MAX_EMAIL_PROJECT_RUNES),
  };
}

async function listEmailReminders(env: Env, workspaceID: string): Promise<Response> {
  const rows = await env.DB.prepare(
    `SELECT reminder_id, todo_id, fire_at, title, status, updated_at
     FROM email_reminder WHERE workspace_id = ? AND status = 'pending'
     ORDER BY fire_at ASC, reminder_id ASC`,
  )
    .bind(workspaceID)
    .all<{
      reminder_id: string;
      todo_id: string;
      fire_at: number;
      title: string;
      status: string;
      updated_at: number;
    }>();
  const reminders: EmailReminderInfo[] = [];
  let nextFireAt = 0;
  let updatedAt = 0;
  for (const row of rows.results) {
    reminders.push({
      reminder_id: row.reminder_id,
      todo_id: row.todo_id,
      fire_at: row.fire_at,
      title: row.title,
      status: row.status,
    });
    if (nextFireAt === 0 || row.fire_at < nextFireAt) {
      nextFireAt = row.fire_at;
    }
    if (row.updated_at > updatedAt) {
      updatedAt = row.updated_at;
    }
  }
  const out: EmailReminderList = { reminders, updated_at: updatedAt };
  if (nextFireAt !== 0) {
    out.next_fire_at = nextFireAt;
  }
  return jsonResponse(out);
}

async function replaceEmailSchedule(request: Request, env: Env, workspaceID: string): Promise<Response> {
  const body = await readJson<unknown>(request, MAX_EMAIL_BODY, "reminder schedule body is too large");
  if (!isRecord(body)) {
    throw new RelayError(400, "invalid_request", "invalid JSON body");
  }
  let baseSeq = 0;
  if (body.base_seq !== undefined && body.base_seq !== null) {
    if (typeof body.base_seq !== "number" || !Number.isSafeInteger(body.base_seq) || body.base_seq < 0) {
      throw new RelayError(400, "invalid_request", "invalid JSON body");
    }
    baseSeq = body.base_seq;
  }
  const rawReminders = body.reminders ?? [];
  if (!Array.isArray(rawReminders)) {
    throw new RelayError(400, "invalid_request", "invalid JSON body");
  }
  if (rawReminders.length > MAX_EMAIL_REMINDERS) {
    throw new RelayError(400, "too_many_reminders", "at most 500 reminders per request");
  }
  const reminders = rawReminders.map((raw, index) => parseReminder(raw, index));
  const seen = new Set<string>();
  for (const reminder of reminders) {
    if (seen.has(reminder.reminder_id)) {
      throw new RelayError(400, "invalid_request", "duplicate reminder_id");
    }
    seen.add(reminder.reminder_id);
  }
  const sender = resendConfig(env);
  const wxEnv = wxPusherEnvConfig(env);
  if (sender === null && !wxEnv.enabled && reminders.length > 0) {
    throw new RelayError(503, "email_unavailable", "email service is not configured");
  }
  const latest = await latestSeq(env, workspaceID);
  if (baseSeq < latest) {
    throw new RelayError(409, "stale_schedule", "reminder schedule is behind the server; sync first", undefined, {
      latest_seq: latest,
    });
  }
  const emailCfg = await emailConfigRow(env, workspaceID);
  const wxCfg = await wxPusherConfigRow(env, workspaceID);
  const emailUsable = emailCfg.enabled !== 0 && emailVerified(emailCfg);
  const wxUsable = wxCfg.enabled !== 0 && wxCfg.spt.trim() !== "" && wxEnv.enabled;
  const now = nowMicros();
  const desired: Array<Required<EmailReminder>> = [];
  let skippedPast = 0;
  let nextFireAt = 0;
  for (const reminder of reminders) {
    if (reminder.fire_at <= now) {
      skippedPast++;
      continue;
    }
    desired.push(reminder);
    if (nextFireAt === 0 || reminder.fire_at < nextFireAt) {
      nextFireAt = reminder.fire_at;
    }
  }
  if (desired.length > 0 && !emailUsable && !wxUsable) {
    if (emailCfg.recipient === "" && wxCfg.spt.trim() === "") {
      throw new RelayError(400, "email_not_configured", "recipient email is not configured");
    }
    throw new RelayError(409, "email_not_verified", "email is disabled or recipient is not verified");
  }

  const pendingRows = await env.DB.prepare(
    "SELECT reminder_id, fire_at FROM email_delivery WHERE workspace_id = ? AND status = 'pending'",
  )
    .bind(workspaceID)
    .all<{ reminder_id: string; fire_at: number }>();
  const pendingKeys = new Set(pendingRows.results.map((row) => `${row.reminder_id}:${row.fire_at}`));
  const desiredKeys = new Set(desired.map((reminder) => `${reminder.reminder_id}:${reminder.fire_at}`));
  let cancelled = 0;
  for (const key of pendingKeys) {
    if (!desiredKeys.has(key)) {
      cancelled++;
    }
  }

  const stmts: D1PreparedStatement[] = [
    env.DB.prepare(
      "UPDATE email_delivery SET status = 'canceled' WHERE workspace_id = ? AND status = 'pending'",
    ).bind(workspaceID),
    env.DB.prepare("DELETE FROM email_reminder WHERE workspace_id = ?").bind(workspaceID),
    env.DB.prepare(
      "DELETE FROM email_delivery WHERE workspace_id = ? AND status IN ('sent', 'failed', 'canceled') AND fire_at < ?",
    ).bind(workspaceID, now - 90 * 24 * 60 * 60 * 1_000_000),
  ];
  for (const reminder of desired) {
    const storeContent =
      (emailUsable && emailCfg.content_mode === EMAIL_CONTENT_FULL) ||
      (wxUsable && wxCfg.content_mode === EMAIL_CONTENT_FULL);
    const reminderContent = storeContent
      ? { title: reminder.title, body: reminder.body, project: reminder.project, dueAt: reminder.due_at }
      : { title: "", body: "", project: "", dueAt: 0 };
    if (emailUsable) {
      stmts.push(
        deliveryUpsertStatement(
          env,
          workspaceID,
          CHANNEL_EMAIL,
          reminder,
          emailCfg.recipient,
          emailCfg.content_mode,
          reminderContentFor(reminder, emailCfg.content_mode),
          now,
        ),
      );
    }
    if (wxUsable) {
      stmts.push(
        deliveryUpsertStatement(
          env,
          workspaceID,
          CHANNEL_WXPUSHER,
          reminder,
          // Store only a short hint, never the SPT token itself.
          sptHint(wxCfg.spt),
          wxCfg.content_mode,
          reminderContentFor(reminder, wxCfg.content_mode),
          now,
        ),
      );
    }
    stmts.push(
      env.DB.prepare(
        `INSERT INTO email_reminder(workspace_id, reminder_id, todo_id, fire_at, due_at, timezone, title, body, project, status, updated_at)
         SELECT ?, ?, ?, ?, ?, ?, ?, ?, ?, 'pending', ?
         WHERE NOT EXISTS (SELECT 1 FROM email_delivery WHERE workspace_id = ? AND reminder_id = ? AND fire_at = ? AND status IN ('sent', 'sending'))
            OR EXISTS (SELECT 1 FROM email_delivery WHERE workspace_id = ? AND reminder_id = ? AND fire_at = ? AND status = 'pending')`,
      ).bind(
        workspaceID,
        reminder.reminder_id,
        reminder.todo_id,
        reminder.fire_at,
        reminderContent.dueAt,
        reminder.timezone,
        reminderContent.title,
        reminderContent.body,
        reminderContent.project,
        now,
        workspaceID,
        reminder.reminder_id,
        reminder.fire_at,
        workspaceID,
        reminder.reminder_id,
        reminder.fire_at,
      ),
    );
  }
  await env.DB.batch(stmts);
  const result: EmailScheduleResult = {
    scheduled: desired.length,
    skipped_past: skippedPast,
    cancelled,
    server_time: now,
  };
  if (nextFireAt !== 0) {
    result.next_fire_at = nextFireAt;
  }
  return jsonResponse(result);
}

async function listEmailDeliveries(request: Request, env: Env, workspaceID: string): Promise<Response> {
  const url = new URL(request.url);
  const rawLimit = url.searchParams.get("limit");
  let limit = 20;
  if (rawLimit !== null && rawLimit !== "") {
    if (!/^\d+$/.test(rawLimit)) {
      throw new RelayError(400, "invalid_request", "limit must be between 1 and 100");
    }
    const n = Number(rawLimit);
    if (!Number.isSafeInteger(n) || n < 1 || n > 100) {
      throw new RelayError(400, "invalid_request", "limit must be between 1 and 100");
    }
    limit = n;
  }
  const rows = await env.DB.prepare(
    `SELECT id, channel, reminder_id, fire_at, recipient, status, attempts, last_error, sent_at
     FROM email_delivery WHERE workspace_id = ?
     ORDER BY created_at DESC, rowid DESC LIMIT ?`,
  )
    .bind(workspaceID, limit)
    .all<{
      id: string;
      channel: string;
      reminder_id: string;
      fire_at: number;
      recipient: string;
      status: string;
      attempts: number;
      last_error: string;
      sent_at: number;
    }>();
  const deliveries: EmailDelivery[] = rows.results.map((row) => {
    const item: EmailDelivery = {
      id: row.id,
      reminder_id: row.reminder_id,
      fire_at: row.fire_at,
      recipient: row.recipient,
      status: row.status,
      attempts: row.attempts,
    };
    if (row.channel !== "") {
      item.channel = row.channel;
    }
    if (row.last_error !== "") {
      item.last_error = row.last_error;
    }
    if (row.sent_at !== 0) {
      item.sent_at = row.sent_at;
    }
    return item;
  });
  const out: EmailDeliveryList = { deliveries };
  return jsonResponse(out);
}

async function sendTestEmail(env: Env, workspaceID: string): Promise<Response> {
  if (resendConfig(env) === null) {
    throw new RelayError(503, "email_unavailable", "email service is not configured");
  }
  await rateLimitOrThrow(env, workspaceID, "email_test", EMAIL_TEST_LIMIT);
  const cfg = await emailConfigRow(env, workspaceID);
  if (cfg.recipient === "") {
    throw new RelayError(400, "email_not_configured", "recipient email is not configured");
  }
  if (cfg.enabled === 0 || !emailVerified(cfg)) {
    throw new RelayError(409, "email_not_verified", "email is disabled or recipient is not verified");
  }
  const subject = "Mallowen test email";
  const text =
    "This is a test email from your Mallowen sync server.\n\nIf you received it, email reminders are configured correctly.\n\n— Mallowen\n";
  try {
    await sendResendEmail(env, { to: cfg.recipient, subject, text });
  } catch (err) {
    console.error(
      JSON.stringify({
        level: "error",
        event: "test_email_failed",
        error: truncateErrorText(err instanceof Error ? err.message : String(err)),
      }),
    );
    throw new RelayError(503, "email_unavailable", "email service is not configured");
  }
  const result: EmailTestResult = { sent: true };
  return jsonResponse(result);
}

export async function handleEmail(request: Request, env: Env, rest: string): Promise<Response> {
  const device = await authenticate(request, env);
  const workspaceID = device.workspace_id;
  switch (rest) {
    case "/config":
      switch (request.method) {
        case "GET":
          return getEmailConfig(request, env, workspaceID);
        case "PUT":
          return putEmailConfig(request, env, workspaceID);
        default:
          methodNotAllowed("GET, PUT");
      }
    case "/verify":
      if (request.method !== "POST") {
        methodNotAllowed("POST");
      }
      return sendEmailVerify(request, env, workspaceID);
    case "/verify/confirm":
      if (request.method !== "POST") {
        methodNotAllowed("POST");
      }
      return confirmEmailVerify(request, env, workspaceID);
    case "/reminders":
      switch (request.method) {
        case "GET":
          return listEmailReminders(env, workspaceID);
        case "PUT":
          return replaceEmailSchedule(request, env, workspaceID);
        default:
          methodNotAllowed("GET, PUT");
      }
    case "/deliveries":
      if (request.method !== "GET") {
        methodNotAllowed("GET");
      }
      return listEmailDeliveries(request, env, workspaceID);
    case "/test":
      if (request.method !== "POST") {
        methodNotAllowed("POST");
      }
      return sendTestEmail(env, workspaceID);
    default:
      throw new RelayError(404, "not_found", "unknown endpoint");
  }
}

