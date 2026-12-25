import type { EmailConfig, WxPusherConfig } from "./protocol";
import type { EmailConfigRow, Env, WxPusherConfigRow } from "./types";

export const EMAIL_CONTENT_GENERIC = "generic";
export const EMAIL_CONTENT_FULL = "full";
export const CHANNEL_EMAIL = "email";
export const CHANNEL_WXPUSHER = "wxpusher";

export const MAX_EMAIL_BODY = 64 << 10;
export const MAX_EMAIL_REMINDERS = 500;
export const MAX_EMAIL_ATTEMPTS = 5;
export const EMAIL_VERIFY_TTL_MICROS = 10 * 60 * 1_000_000;
export const EMAIL_SEND_TIMEOUT_MS = 30_000;
export const EMAIL_RETRY_DELAYS_MICROS = [
  60 * 1_000_000,
  5 * 60 * 1_000_000,
  15 * 60 * 1_000_000,
  60 * 60 * 1_000_000,
];
export const MAX_EMAIL_TITLE_RUNES = 200;
export const MAX_EMAIL_BODY_RUNES = 2000;
export const MAX_EMAIL_PROJECT_RUNES = 120;
export const MAX_IDEMPOTENCY_KEY_LEN = 256;
export const DELIVERY_RETENTION_MICROS = 90 * 24 * 60 * 60 * 1_000_000;

export class SendError extends Error {
  provider: string;
  statusCode: number;
  code: string;
  retryable: boolean;

  constructor(
    provider: string,
    message: string,
    opts: { statusCode?: number; code?: string; retryable?: boolean } = {},
  ) {
    super(message);
    this.name = "SendError";
    this.provider = provider;
    this.statusCode = opts.statusCode ?? 0;
    this.code = opts.code ?? "";
    this.retryable = opts.retryable ?? false;
  }
}

export function envString(env: Env, ...names: (keyof Env)[]): string {
  for (const name of names) {
    const value = env[name];
    if (typeof value === "string" && value.trim() !== "") {
      return value.trim();
    }
  }
  return "";
}

export interface ResendConfig {
  apiKey: string;
  from: string;
  baseURL: string;
}

// resendConfig returns the Resend sender config, or null when the email
// channel is not configured. Workers cannot open raw SMTP connections, so
// only Resend HTTP API is supported here.
export function resendConfig(env: Env): ResendConfig | null {
  const provider = (envString(env, "EMAIL_PROVIDER", "MALLOWEN_EMAIL_PROVIDER") || "auto").toLowerCase();
  if (provider === "smtp") {
    return null;
  }
  if (provider !== "auto" && provider !== "resend") {
    return null;
  }
  const apiKey = envString(env, "RESEND_API_KEY", "MALLOWEN_RESEND_API_KEY");
  const from = envString(env, "EMAIL_FROM", "MALLOWEN_EMAIL_FROM");
  if (apiKey === "" || !validFromAddress(from)) {
    return null;
  }
  if (/[\s\t\r\n]/.test(apiKey)) {
    return null;
  }
  const rawBase = envString(env, "RESEND_BASE_URL", "MALLOWEN_EMAIL_RESEND_BASE_URL") || "https://api.resend.com";
  try {
    const u = new URL(rawBase);
    if (u.protocol !== "http:" && u.protocol !== "https:") {
      return null;
    }
  } catch {
    return null;
  }
  return { apiKey, from, baseURL: rawBase.replace(/\/+$/, "") };
}

export interface WxPusherEnvConfig {
  enabled: boolean;
  baseURL: string;
}

export function wxPusherEnvConfig(env: Env): WxPusherEnvConfig {
  const raw = envString(env, "WXPUSHER", "MALLOWEN_WXPUSHER").toLowerCase();
  let enabled = !["0", "false", "no", "off"].includes(raw);
  let baseURL = envString(env, "WXPUSHER_BASE_URL", "MALLOWEN_WXPUSHER_BASE_URL") || "https://wxpusher.zjiecode.com";
  try {
    const u = new URL(baseURL);
    if (u.protocol !== "http:" && u.protocol !== "https:") {
      enabled = false;
    }
  } catch {
    enabled = false;
  }
  baseURL = baseURL.replace(/\/+$/, "");
  return { enabled, baseURL };
}

export function validEmailRecipient(raw: string): { ok: boolean; value: string } {
  const value = raw.trim();
  if (value === "") {
    return { ok: true, value: "" };
  }
  if (value.length > 254 || /[\s<>",;:\r\n]/.test(value)) {
    return { ok: false, value };
  }
  const parts = value.split("@");
  if (parts.length !== 2 || parts[0] === "" || parts[1] === "") {
    return { ok: false, value };
  }
  return { ok: true, value };
}

export function validFromAddress(raw: string): boolean {
  const value = raw.trim();
  if (value === "" || /[\r\n]/.test(value)) {
    return false;
  }
  const match = /<([^<>]+)>$/.exec(value);
  const address = match ? match[1].trim() : value;
  if (address === "") {
    return false;
  }
  return validEmailRecipient(address).ok;
}

export function validSPT(raw: string): { ok: boolean; value: string } {
  const value = raw.trim();
  if (value === "") {
    return { ok: true, value: "" };
  }
  if (value.length > 256) {
    return { ok: false, value };
  }
  for (let i = 0; i < value.length; i++) {
    const c = value.charCodeAt(i);
    if (c < 0x21 || c > 0x7e) {
      return { ok: false, value };
    }
  }
  return { ok: true, value };
}

export function sptHint(spt: string): string {
  const value = spt.trim();
  if (value === "") {
    return "";
  }
  if (value.length <= 4) {
    return "••••";
  }
  return "…" + value.slice(-4);
}

export function validTimezone(tz: string): boolean {
  if (tz === "" || tz === "Local") {
    return true;
  }
  if (tz.length > 64) {
    return false;
  }
  try {
    new Intl.DateTimeFormat("en-US", { timeZone: tz }).format(new Date());
    return true;
  } catch {
    return false;
  }
}

export function contentModeOrDefault(raw: unknown): string | null {
  if (raw === undefined || raw === null) {
    return EMAIL_CONTENT_GENERIC;
  }
  if (typeof raw !== "string") {
    return null;
  }
  const mode = raw.trim().toLowerCase();
  if (mode === "") {
    return EMAIL_CONTENT_GENERIC;
  }
  if (mode !== EMAIL_CONTENT_GENERIC && mode !== EMAIL_CONTENT_FULL) {
    return null;
  }
  return mode;
}

export function truncateErrorText(msg: string, max = 500): string {
  const value = msg.trim();
  return value.length > max ? value.slice(0, max) : value;
}

export function validIdempotencyKey(key: string): string {
  const value = key.trim();
  if (value === "" || value.length > MAX_IDEMPOTENCY_KEY_LEN || /[\r\n]/.test(value)) {
    return "";
  }
  return value;
}

export async function latestSeq(env: Env, workspaceID: string): Promise<number> {
  const op = await env.DB.prepare("SELECT MAX(seq) AS max_seq FROM op WHERE workspace_id = ?")
    .bind(workspaceID)
    .first<{ max_seq: number | null }>();
  const snap = await env.DB.prepare("SELECT seq FROM snapshot WHERE workspace_id = ? ORDER BY seq DESC LIMIT 1")
    .bind(workspaceID)
    .first<{ seq: number }>();
  return Math.max(op?.max_seq ?? 0, snap?.seq ?? 0);
}

export async function emailConfigRow(env: Env, workspaceID: string): Promise<EmailConfigRow> {
  const row = await env.DB.prepare(
    `SELECT workspace_id, enabled, recipient, content_mode, verified_at, verify_hash, verify_expires_at, updated_at
     FROM email_config WHERE workspace_id = ?`,
  )
    .bind(workspaceID)
    .first<EmailConfigRow>();
  if (!row) {
    return {
      workspace_id: workspaceID,
      enabled: 0,
      recipient: "",
      content_mode: EMAIL_CONTENT_GENERIC,
      verified_at: 0,
      verify_hash: null,
      verify_expires_at: 0,
      updated_at: 0,
    };
  }
  return {
    ...row,
    content_mode: row.content_mode || EMAIL_CONTENT_GENERIC,
  };
}

export async function wxPusherConfigRow(env: Env, workspaceID: string): Promise<WxPusherConfigRow> {
  const row = await env.DB.prepare(
    "SELECT workspace_id, enabled, spt, content_mode, updated_at FROM wxpusher_config WHERE workspace_id = ?",
  )
    .bind(workspaceID)
    .first<WxPusherConfigRow>();
  if (!row) {
    return {
      workspace_id: workspaceID,
      enabled: 0,
      spt: "",
      content_mode: EMAIL_CONTENT_GENERIC,
      updated_at: 0,
    };
  }
  return { ...row, content_mode: row.content_mode || EMAIL_CONTENT_GENERIC };
}

export function emailVerified(row: EmailConfigRow): boolean {
  return row.recipient !== "" && row.verified_at !== 0;
}

export function emailConfigResponse(row: EmailConfigRow, sender: ResendConfig | null): EmailConfig {
  const out: EmailConfig = {
    enabled: row.enabled !== 0,
    recipient: row.recipient,
    content_mode: row.content_mode || EMAIL_CONTENT_GENERIC,
    verified: emailVerified(row),
    server_ready: sender !== null,
    updated_at: row.updated_at,
  };
  if (sender) {
    out.from = sender.from;
  }
  return out;
}

export function wxPusherConfigResponse(row: WxPusherConfigRow, env: Env): WxPusherConfig {
  const wxEnv = wxPusherEnvConfig(env);
  const out: WxPusherConfig = {
    enabled: row.enabled !== 0,
    spt_configured: row.spt.trim() !== "",
    content_mode: row.content_mode || EMAIL_CONTENT_GENERIC,
    server_ready: wxEnv.enabled,
  };
  if (row.spt.trim() !== "") {
    out.spt_hint = sptHint(row.spt);
  }
  if (row.updated_at !== 0) {
    out.updated_at = row.updated_at;
  }
  return out;
}

// cancelEmptyRemindersStatement marks pending reminder rows canceled when no
// channel still has a pending or in-flight delivery for them.
export function cancelEmptyRemindersStatement(env: Env, workspaceID: string, now: number): D1PreparedStatement {
  return env.DB.prepare(
    `UPDATE email_reminder SET status = 'canceled', updated_at = ?
     WHERE workspace_id = ? AND status = 'pending'
       AND NOT EXISTS (
         SELECT 1 FROM email_delivery d
         WHERE d.workspace_id = email_reminder.workspace_id
           AND d.reminder_id = email_reminder.reminder_id
           AND d.fire_at = email_reminder.fire_at
           AND d.status IN ('pending', 'sending')
       )`,
  ).bind(now, workspaceID);
}

export function deliveryUpsertStatement(
  env: Env,
  workspaceID: string,
  channel: string,
  reminder: {
    reminder_id: string;
    fire_at: number;
    timezone: string;
  },
  recipient: string,
  contentMode: string,
  content: { title: string; body: string; project: string; dueAt: number },
  now: number,
): D1PreparedStatement {
  const id = crypto.randomUUID();
  return env.DB.prepare(
    `INSERT INTO email_delivery(id, workspace_id, channel, reminder_id, fire_at, recipient, content_mode, title, body, project, due_at, timezone, status, attempts, last_error, next_attempt_at, created_at, sent_at)
     VALUES(?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, 'pending', 0, '', ?, ?, 0)
     ON CONFLICT(workspace_id, reminder_id, fire_at, channel) DO UPDATE SET
       recipient = excluded.recipient,
       content_mode = excluded.content_mode,
       title = excluded.title,
       body = excluded.body,
       project = excluded.project,
       due_at = excluded.due_at,
       timezone = excluded.timezone,
       status = 'pending',
       attempts = 0,
       last_error = '',
       next_attempt_at = excluded.next_attempt_at,
       sent_at = 0
     WHERE email_delivery.status NOT IN ('sent', 'sending')`,
  ).bind(
    id,
    workspaceID,
    channel,
    reminder.reminder_id,
    reminder.fire_at,
    recipient,
    contentMode,
    content.title,
    content.body,
    content.project,
    content.dueAt,
    reminder.timezone,
    reminder.fire_at,
    now,
  );
}

export function reminderContentFor(
  reminder: { title: string; body: string; project: string; due_at: number },
  contentMode: string,
): { title: string; body: string; project: string; dueAt: number } {
  if (contentMode === EMAIL_CONTENT_FULL) {
    return {
      title: reminder.title,
      body: reminder.body,
      project: reminder.project,
      dueAt: reminder.due_at,
    };
  }
  return { title: "", body: "", project: "", dueAt: 0 };
}

