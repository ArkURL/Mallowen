import { authenticate } from "./auth";
import { RelayError, jsonResponse, methodNotAllowed } from "./errors";
import type { WxPusherTestResult } from "./protocol";
import { checkRateLimit } from "./ratelimit";
import {
  EMAIL_CONTENT_FULL,
  EMAIL_SEND_TIMEOUT_MS,
  SendError,
  cancelEmptyRemindersStatement,
  contentModeOrDefault,
  emailConfigRow,
  truncateErrorText,
  validSPT,
  wxPusherConfigResponse,
  wxPusherConfigRow,
  wxPusherEnvConfig,
} from "./reminders";
import type { Env } from "./types";
import { isRecord, nowMicros, readJson } from "./util";

const MAX_WXPUSHER_BODY = 64 << 10;
const MAX_WXPUSHER_RESPONSE = 64 << 10;
const WXPUSHER_TEST_LIMIT = { limit: 1, window: 60 };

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

function wxPusherHTTPError(status: number, body: string): SendError {
  let code = "";
  let message = "";
  try {
    const parsed = JSON.parse(body) as { code?: unknown; msg?: unknown };
    if (typeof parsed.code === "number" && parsed.code !== 0) {
      code = String(parsed.code);
    }
    if (typeof parsed.msg === "string") {
      message = parsed.msg.trim();
    }
  } catch {
    // Fall back to the raw body below.
  }
  if (message === "") {
    message = body.trim() || "WxPusher request failed";
  }
  const retryable = status === 408 || status === 425 || status === 429 || status >= 500;
  return new SendError("wxpusher", truncateErrorText(message, 300), { statusCode: status, code, retryable });
}

export interface WxPusherPush {
  spt: string;
  summary: string;
  content: string;
  url?: string;
}

// sendWxPusher delivers one simple-push message using the workspace SPT.
// Standard appToken mode is reserved for later use and is not exposed here.
export async function sendWxPusher(env: Env, push: WxPusherPush): Promise<void> {
  const wxEnv = wxPusherEnvConfig(env);
  if (!wxEnv.enabled) {
    throw new SendError("wxpusher", "WxPusher service is not configured", { retryable: false });
  }
  const spt = push.spt.trim();
  if (spt === "") {
    throw new SendError("wxpusher", "relay: WxPusher SPT is empty", { retryable: false });
  }
  if (!validSPT(spt).ok) {
    throw new SendError("wxpusher", "relay: invalid WxPusher SPT", { retryable: false });
  }
  const content = push.content.trim();
  if (content === "") {
    throw new SendError("wxpusher", "relay: WxPusher content is empty", { retryable: false });
  }
  const summary = push.summary.trim() || "Mallowen reminder";
  const payload: Record<string, unknown> = {
    spt,
    summary,
    content,
    contentType: 1,
  };
  const url = (push.url ?? "").trim();
  if (url !== "") {
    payload.url = url;
  }
  let response: Response;
  try {
    response = await fetch(`${wxEnv.baseURL}/api/send/message/simple-push`, {
      method: "POST",
      headers: {
        "Content-Type": "application/json",
        Accept: "application/json",
        "User-Agent": "Mallowen-Relay",
      },
      body: JSON.stringify(payload),
      signal: AbortSignal.timeout(EMAIL_SEND_TIMEOUT_MS),
    });
  } catch (err) {
    throw new SendError("wxpusher", err instanceof Error ? err.message : String(err), { retryable: true });
  }
  const raw = await response.text();
  if (response.status < 200 || response.status >= 300) {
    throw wxPusherHTTPError(response.status, raw.slice(0, MAX_WXPUSHER_RESPONSE));
  }
  let parsed: { code?: unknown; msg?: unknown; success?: unknown };
  try {
    parsed = JSON.parse(raw) as { code?: unknown; msg?: unknown; success?: unknown };
  } catch {
    throw new SendError("wxpusher", truncateErrorText(raw || "invalid WxPusher response", 300), {
      statusCode: response.status,
      retryable: false,
    });
  }
  if (parsed.code === 1000 && parsed.success === true) {
    return;
  }
  const message = typeof parsed.msg === "string" && parsed.msg.trim() !== "" ? parsed.msg.trim() : "WxPusher rejected the message";
  throw new SendError("wxpusher", truncateErrorText(message, 300), {
    statusCode: response.status,
    code: typeof parsed.code === "number" ? String(parsed.code) : "",
    retryable: false,
  });
}

async function getWxPusherConfig(env: Env, workspaceID: string): Promise<Response> {
  const row = await wxPusherConfigRow(env, workspaceID);
  return jsonResponse(wxPusherConfigResponse(row, env));
}

async function putWxPusherConfig(request: Request, env: Env, workspaceID: string): Promise<Response> {
  const body = await readJson<unknown>(request, MAX_WXPUSHER_BODY, "WxPusher config body is too large");
  if (!isRecord(body)) {
    throw new RelayError(400, "invalid_request", "invalid JSON body");
  }
  const enabled = readBool(body, "enabled");
  const sptRaw = readString(body, "spt");
  const contentModeRaw = readString(body, "content_mode");
  if (enabled === null || sptRaw === null || contentModeRaw === null) {
    throw new RelayError(400, "invalid_request", "invalid JSON body");
  }
  const sptResult = validSPT(sptRaw);
  if (!sptResult.ok) {
    throw new RelayError(400, "invalid_request", "invalid SPT token");
  }
  const contentMode = contentModeOrDefault(contentModeRaw);
  if (contentMode === null) {
    throw new RelayError(400, "invalid_request", "content_mode must be generic or full");
  }
  const wxEnv = wxPusherEnvConfig(env);
  if (enabled && !wxEnv.enabled) {
    throw new RelayError(503, "wxpusher_unavailable", "WxPusher service is not configured");
  }
  const prev = await wxPusherConfigRow(env, workspaceID);
  const spt = sptResult.value !== "" ? sptResult.value : prev.spt;
  if (enabled && spt === "") {
    throw new RelayError(400, "wxpusher_not_configured", "SPT token is required");
  }
  const emailCfg = await emailConfigRow(env, workspaceID);
  const emailFull =
    emailCfg.enabled !== 0 && emailCfg.recipient !== "" && emailCfg.verified_at !== 0 && emailCfg.content_mode === EMAIL_CONTENT_FULL;
  const now = nowMicros();
  const sptChanged = spt !== prev.spt;
  const stmts: D1PreparedStatement[] = [
    env.DB.prepare(
      `INSERT INTO wxpusher_config(workspace_id, enabled, spt, content_mode, updated_at)
       VALUES(?, ?, ?, ?, ?)
       ON CONFLICT(workspace_id) DO UPDATE SET
         enabled = excluded.enabled,
         spt = excluded.spt,
         content_mode = excluded.content_mode,
         updated_at = excluded.updated_at`,
    ).bind(workspaceID, enabled ? 1 : 0, spt, contentMode, now),
  ];
  if (sptChanged || !enabled) {
    stmts.push(
      env.DB.prepare(
        "UPDATE email_delivery SET status = 'canceled' WHERE workspace_id = ? AND channel = 'wxpusher' AND status = 'pending'",
      ).bind(workspaceID),
      cancelEmptyRemindersStatement(env, workspaceID, now),
    );
  }
  if (contentMode !== EMAIL_CONTENT_FULL) {
    stmts.push(
      env.DB.prepare(
        "UPDATE email_delivery SET title = '', body = '', project = '', due_at = 0 WHERE workspace_id = ? AND channel = 'wxpusher'",
      ).bind(workspaceID),
    );
    if (!emailFull) {
      stmts.push(
        env.DB.prepare(
          "UPDATE email_reminder SET title = '', body = '', project = '', due_at = 0 WHERE workspace_id = ?",
        ).bind(workspaceID),
      );
    }
  }
  await env.DB.batch(stmts);
  const row = await wxPusherConfigRow(env, workspaceID);
  return jsonResponse(wxPusherConfigResponse(row, env));
}

async function sendWxPusherTest(env: Env, workspaceID: string): Promise<Response> {
  if (!wxPusherEnvConfig(env).enabled) {
    throw new RelayError(503, "wxpusher_unavailable", "WxPusher service is not configured");
  }
  const ok = await checkRateLimit(env, `wxpusher_test:${workspaceID}`, WXPUSHER_TEST_LIMIT.limit, WXPUSHER_TEST_LIMIT.window);
  if (!ok) {
    throw new RelayError(429, "rate_limited", "too many email requests", { "Retry-After": "60" });
  }
  const cfg = await wxPusherConfigRow(env, workspaceID);
  if (cfg.spt.trim() === "") {
    throw new RelayError(400, "wxpusher_not_configured", "SPT token is not configured");
  }
  if (cfg.enabled === 0) {
    throw new RelayError(409, "wxpusher_disabled", "WxPusher reminders are disabled");
  }
  const summary = "Mallowen test";
  const content =
    "This is a test message from your Mallowen sync server.\n\nIf you received it, WxPusher reminders are configured correctly.\n\n— Mallowen\n";
  try {
    await sendWxPusher(env, { spt: cfg.spt, summary, content });
  } catch (err) {
    console.error(
      JSON.stringify({
        level: "error",
        event: "wxpusher_test_failed",
        error: truncateErrorText(err instanceof Error ? err.message : String(err)),
      }),
    );
    throw new RelayError(503, "wxpusher_unavailable", "could not send test message");
  }
  const result: WxPusherTestResult = { sent: true };
  return jsonResponse(result);
}

export async function handleWxPusher(request: Request, env: Env, rest: string): Promise<Response> {
  const device = await authenticate(request, env);
  const workspaceID = device.workspace_id;
  switch (rest) {
    case "/config":
      switch (request.method) {
        case "GET":
          return getWxPusherConfig(env, workspaceID);
        case "PUT":
          return putWxPusherConfig(request, env, workspaceID);
        default:
          methodNotAllowed("GET, PUT");
      }
    case "/test":
      if (request.method !== "POST") {
        methodNotAllowed("POST");
      }
      return sendWxPusherTest(env, workspaceID);
    default:
      throw new RelayError(404, "not_found", "unknown endpoint");
  }
}

