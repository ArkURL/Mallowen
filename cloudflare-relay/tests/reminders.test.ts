import { afterEach, describe, expect, it, vi } from "vitest";
import { processReminderQueue } from "../src/reminder_worker";
import type { Env } from "../src/types";
import { TEST_DEVICE_ID, authHeaders, fetchJSON, getEnv, jsonRequest, makeOp, seedDevice } from "./helpers";

const RESEND_URL = "https://api.resend.test";
const WXPUSHER_URL = "https://wxpusher.test";

function reminderEnv(overrides: Partial<Env> = {}): Env {
  return {
    ...getEnv(),
    EMAIL_PROVIDER: "resend",
    RESEND_API_KEY: "re_test_key",
    EMAIL_FROM: "Mallowen <reminders@example.com>",
    RESEND_BASE_URL: RESEND_URL,
    WXPUSHER: "true",
    WXPUSHER_BASE_URL: WXPUSHER_URL,
    ...overrides,
  };
}

function api(
  env: Env,
  method: string,
  path: string,
  body?: unknown,
): Promise<{ status: number; body: any; headers: Headers }> {
  return fetchJSON(
    jsonRequest(`http://relay.test${path}`, {
      method,
      headers: authHeaders(),
      ...(body !== undefined ? { body } : {}),
    }),
    env,
  );
}

interface FetchCall {
  url: string;
  method: string;
  headers: Headers;
  body: any;
}

type FetchHandler = (call: FetchCall) => Response | Promise<Response>;

function mockFetch(handler: FetchHandler): FetchCall[] {
  const calls: FetchCall[] = [];
  vi.stubGlobal(
    "fetch",
    vi.fn(async (input: RequestInfo | URL, init?: RequestInit) => {
      const url =
        typeof input === "string" ? input : input instanceof URL ? input.toString() : input.url;
      const rawBody = typeof init?.body === "string" ? init.body : "";
      let body: any = null;
      if (rawBody !== "") {
        try {
          body = JSON.parse(rawBody);
        } catch {
          body = rawBody;
        }
      }
      const call: FetchCall = {
        url,
        method: init?.method ?? "GET",
        headers: new Headers(init?.headers),
        body,
      };
      calls.push(call);
      return handler(call);
    }),
  );
  return calls;
}

function json(body: unknown, status = 200): Response {
  return new Response(JSON.stringify(body), {
    status,
    headers: { "Content-Type": "application/json" },
  });
}

function resendOk(): Response {
  return json({ id: "email_test_1" });
}

function wxPusherOk(): Response {
  return json({ code: 1000, msg: "处理成功", success: true, data: [] });
}

async function seedVerifiedEmail(
  env: Env,
  opts: { recipient?: string; mode?: string } = {},
): Promise<void> {
  const recipient = opts.recipient ?? "me@example.com";
  const mode = opts.mode ?? "generic";
  const now = Date.now() * 1000;
  await env.DB.prepare(
    `INSERT INTO email_config(workspace_id, enabled, recipient, content_mode, verified_at, verify_hash, verify_expires_at, updated_at)
     VALUES(?, 1, ?, ?, ?, NULL, 0, ?)
     ON CONFLICT(workspace_id) DO UPDATE SET
       enabled = 1, recipient = excluded.recipient, content_mode = excluded.content_mode,
       verified_at = excluded.verified_at, verify_hash = NULL, verify_expires_at = 0,
       updated_at = excluded.updated_at`,
  )
    .bind("ws-test-1", recipient, mode, now, now)
    .run();
}

async function seedWxPusher(
  env: Env,
  opts: { spt?: string; mode?: string; enabled?: boolean } = {},
): Promise<void> {
  const spt = opts.spt ?? "SPT_test_token";
  const mode = opts.mode ?? "generic";
  const enabled = opts.enabled === false ? 0 : 1;
  const now = Date.now() * 1000;
  await env.DB.prepare(
    `INSERT INTO wxpusher_config(workspace_id, enabled, spt, content_mode, updated_at)
     VALUES(?, ?, ?, ?, ?)
     ON CONFLICT(workspace_id) DO UPDATE SET
       enabled = excluded.enabled, spt = excluded.spt,
       content_mode = excluded.content_mode, updated_at = excluded.updated_at`,
  )
    .bind("ws-test-1", enabled, spt, mode, now)
    .run();
}

async function pushOp(env: Env): Promise<void> {
  const res = await api(env, "POST", "/v1/ops", { ops: [makeOp("op-1")] });
  expect(res.status).toBe(200);
}

async function forceDeliveriesDue(env: Env, reminderID: string): Promise<void> {
  await env.DB.prepare(
    "UPDATE email_delivery SET next_attempt_at = ? WHERE workspace_id = ? AND reminder_id = ? AND status = 'pending'",
  )
    .bind(Date.now() * 1000 - 1_000_000, "ws-test-1", reminderID)
    .run();
}

async function deliveriesFor(env: Env, reminderID: string): Promise<any[]> {
  const res = await api(env, "GET", "/v1/email/deliveries?limit=100");
  expect(res.status).toBe(200);
  return res.body.deliveries.filter((d: any) => d.reminder_id === reminderID);
}

afterEach(() => {
  vi.unstubAllGlobals();
});

describe("email reminders", () => {
  it("configures, verifies and sends a test email", async () => {
    const env = reminderEnv();
    await seedDevice(env);

    let res = await api(env, "GET", "/v1/email/config");
    expect(res.status).toBe(200);
    expect(res.body).toMatchObject({
      enabled: false,
      recipient: "",
      content_mode: "generic",
      verified: false,
      server_ready: true,
      from: "Mallowen <reminders@example.com>",
      updated_at: 0,
    });

    res = await api(env, "PUT", "/v1/email/config", { enabled: true, recipient: "", content_mode: "generic" });
    expect(res.status).toBe(400);
    expect(res.body.error).toBe("email_not_configured");
    res = await api(env, "PUT", "/v1/email/config", { enabled: true, recipient: "not-an-email", content_mode: "generic" });
    expect(res.status).toBe(400);
    res = await api(env, "PUT", "/v1/email/config", { enabled: true, recipient: "me@example.com", content_mode: "loud" });
    expect(res.status).toBe(400);

    res = await api(env, "PUT", "/v1/email/config", {
      enabled: true,
      recipient: "me@example.com",
      content_mode: "generic",
    });
    expect(res.status).toBe(200);
    expect(res.body.enabled).toBe(true);
    expect(res.body.verified).toBe(false);

    res = await api(env, "POST", "/v1/email/test");
    expect(res.status).toBe(409);
    expect(res.body.error).toBe("email_not_verified");

    const calls = mockFetch((call) => {
      expect(call.url).toBe(`${RESEND_URL}/emails`);
      expect(call.method).toBe("POST");
      expect(call.headers.get("Authorization")).toBe("Bearer re_test_key");
      return resendOk();
    });
    res = await api(env, "POST", "/v1/email/verify");
    expect(res.status).toBe(200);
    expect(res.body.sent).toBe(true);
    expect(res.body.expires_at).toBeGreaterThan(Date.now() * 1000);
    expect(calls).toHaveLength(1);
    expect(calls[0].body.from).toBe("Mallowen <reminders@example.com>");
    expect(calls[0].body.to).toEqual(["me@example.com"]);
    expect(calls[0].body.subject).toBe("Mallowen verification code");
    const code = /\b\d{6}\b/.exec(calls[0].body.text)?.[0] ?? "";
    expect(code).toHaveLength(6);

    const wrong = code === "000000" ? "000001" : "000000";
    res = await api(env, "POST", "/v1/email/verify/confirm", { code: wrong });
    expect(res.status).toBe(400);
    expect(res.body.error).toBe("invalid_code");
    res = await api(env, "POST", "/v1/email/verify/confirm", { code });
    expect(res.status).toBe(200);
    expect(res.body.verified).toBe(true);
    res = await api(env, "POST", "/v1/email/verify/confirm", { code });
    expect(res.status).toBe(409);
    expect(res.body.error).toBe("already_verified");

    calls.length = 0;
    await env.DB.prepare("DELETE FROM rate_limit").run();
    res = await api(env, "POST", "/v1/email/test");
    expect(res.status).toBe(200);
    expect(res.body.sent).toBe(true);
    expect(calls).toHaveLength(1);
    expect(calls[0].body.subject).toBe("Mallowen test email");
    expect(calls[0].body.to).toEqual(["me@example.com"]);

    res = await api(env, "PUT", "/v1/email/config", {
      enabled: true,
      recipient: "other@example.com",
      content_mode: "generic",
    });
    expect(res.status).toBe(200);
    expect(res.body.verified).toBe(false);
    expect(res.body.recipient).toBe("other@example.com");
  });

  it("reports email unavailable without Resend config and SMTP provider", async () => {
    const env = reminderEnv({ RESEND_API_KEY: "", EMAIL_PROVIDER: "smtp", WXPUSHER: "false" });
    await seedDevice(env);
    let res = await api(env, "GET", "/v1/email/config");
    expect(res.status).toBe(200);
    expect(res.body.server_ready).toBe(false);
    expect(res.body.from).toBeUndefined();
    res = await api(env, "PUT", "/v1/email/config", { enabled: true, recipient: "me@example.com", content_mode: "generic" });
    expect(res.status).toBe(503);
    expect(res.body.error).toBe("email_unavailable");
    res = await api(env, "POST", "/v1/email/verify");
    expect(res.status).toBe(503);
  });

  it("schedules generic and full reminders, delivers them and skips duplicates", async () => {
    const env = reminderEnv();
    await seedDevice(env);
    await seedVerifiedEmail(env, { mode: "generic" });
    await pushOp(env);
    const now = Date.now() * 1000;
    const future = now + 60 * 60 * 1_000_000;

    let res = await api(env, "PUT", "/v1/email/reminders", {
      base_seq: 0,
      reminders: [{ reminder_id: "rem-1", todo_id: "todo-1", fire_at: future }],
    });
    expect(res.status).toBe(409);
    expect(res.body.error).toBe("stale_schedule");
    expect(res.body.details.latest_seq).toBe(1);

    res = await api(env, "PUT", "/v1/email/reminders", {
      base_seq: 1,
      reminders: [
        {
          reminder_id: "rem-1",
          todo_id: "todo-1",
          fire_at: future,
          due_at: future + 1000,
          timezone: "Asia/Shanghai",
          title: "Secret title",
          body: "Secret body",
          project: "Work",
        },
        { reminder_id: "rem-past", todo_id: "todo-2", fire_at: now - 60 * 1_000_000 },
      ],
    });
    expect(res.status).toBe(200);
    expect(res.body).toMatchObject({ scheduled: 1, skipped_past: 1, cancelled: 0, next_fire_at: future });
    expect(res.body.server_time).toBeGreaterThan(0);

    res = await api(env, "GET", "/v1/email/reminders");
    expect(res.status).toBe(200);
    expect(res.body.reminders).toHaveLength(1);
    expect(res.body.reminders[0]).toMatchObject({
      reminder_id: "rem-1",
      todo_id: "todo-1",
      fire_at: future,
      title: "",
      status: "pending",
    });

    let deliveries = await deliveriesFor(env, "rem-1");
    expect(deliveries).toHaveLength(1);
    expect(deliveries[0]).toMatchObject({ channel: "email", recipient: "me@example.com", status: "pending" });
    const deliveryID = deliveries[0].id;

    const calls = mockFetch((call) => {
      expect(call.headers.get("Idempotency-Key")).toBe(deliveryID);
      return resendOk();
    });
    await forceDeliveriesDue(env, "rem-1");
    expect(await processReminderQueue(env)).toBe(1);
    expect(calls).toHaveLength(1);
    expect(calls[0].body.subject).toBe("Mallowen reminder");
    expect(calls[0].body.text).toContain("Mallowen reminder scheduled for");
    expect(calls[0].body.text).not.toContain("Secret");
    deliveries = await deliveriesFor(env, "rem-1");
    expect(deliveries[0]).toMatchObject({ status: "sent", attempts: 1 });
    expect(deliveries[0].sent_at).toBeGreaterThan(0);

    res = await api(env, "GET", "/v1/email/reminders");
    expect(res.body.reminders).toHaveLength(0);

    // Re-submitting a sent reminder does not send it twice.
    res = await api(env, "PUT", "/v1/email/reminders", {
      base_seq: 1,
      reminders: [{ reminder_id: "rem-1", todo_id: "todo-1", fire_at: future }],
    });
    expect(res.status).toBe(200);
    await forceDeliveriesDue(env, "rem-1");
    expect(await processReminderQueue(env)).toBe(0);

    // Full content mode includes title, note and project.
    res = await api(env, "PUT", "/v1/email/config", {
      enabled: true,
      recipient: "me@example.com",
      content_mode: "full",
    });
    expect(res.status).toBe(200);
    expect(res.body.verified).toBe(true);
    const fullFire = future + 3600 * 1_000_000;
    res = await api(env, "PUT", "/v1/email/reminders", {
      base_seq: 1,
      reminders: [
        {
          reminder_id: "rem-full",
          todo_id: "todo-1",
          fire_at: fullFire,
          due_at: fullFire,
          timezone: "Asia/Shanghai",
          title: "Full title",
          body: "Full body",
          project: "Work",
        },
      ],
    });
    expect(res.status).toBe(200);
    calls.length = 0;
    await forceDeliveriesDue(env, "rem-full");
    expect(await processReminderQueue(env)).toBe(1);
    expect(calls).toHaveLength(1);
    expect(calls[0].body.subject).toBe("Mallowen reminder: Full title");
    expect(calls[0].body.text).toContain("Full title");
    expect(calls[0].body.text).toContain("Full body");
    expect(calls[0].body.text).toContain("Project: Work");
  });

  it("validates schedule requests", async () => {
    const env = reminderEnv();
    await seedDevice(env);
    await seedVerifiedEmail(env);
    const future = Date.now() * 1000 + 3600 * 1_000_000;
    let res = await api(env, "PUT", "/v1/email/reminders", {
      base_seq: 0,
      reminders: [
        { reminder_id: "dup", todo_id: "t", fire_at: future },
        { reminder_id: "dup", todo_id: "t", fire_at: future + 1 },
      ],
    });
    expect(res.status).toBe(400);
    expect(res.body.message).toContain("duplicate");
    res = await api(env, "PUT", "/v1/email/reminders", {
      base_seq: 0,
      reminders: [{ reminder_id: "tz", todo_id: "t", fire_at: future, timezone: "Mars/Olympus" }],
    });
    expect(res.status).toBe(400);
    res = await api(env, "PUT", "/v1/email/reminders", {
      base_seq: 0,
      reminders: Array.from({ length: 501 }, (_, i) => ({
        reminder_id: `many-${i}`,
        todo_id: "t",
        fire_at: future + i,
      })),
    });
    expect(res.status).toBe(400);
    expect(res.body.error).toBe("too_many_reminders");
    res = await api(env, "GET", "/v1/email/deliveries?limit=0");
    expect(res.status).toBe(400);
  });

  it("retries transient failures and fails permanent errors immediately", async () => {
    const env = reminderEnv();
    await seedDevice(env);
    await seedVerifiedEmail(env);
    const future = Date.now() * 1000 + 3600 * 1_000_000;

    await api(env, "PUT", "/v1/email/reminders", {
      base_seq: 0,
      reminders: [
        { reminder_id: "rem-perm", todo_id: "t", fire_at: future },
        { reminder_id: "rem-retry", todo_id: "t", fire_at: future + 1_000_000 },
      ],
    });

    mockFetch((call) => {
      if (call.body.subject?.includes("Mallowen reminder")) {
        if (call.body.text?.includes("Mallowen reminder scheduled")) {
          // Both reminders use generic text; distinguish by idempotency order below.
        }
      }
      return json({ statusCode: 422, name: "validation_error", message: "recipient rejected" }, 422);
    });
    await forceDeliveriesDue(env, "rem-perm");
    expect(await processReminderQueue(env)).toBe(1);
    let deliveries = await deliveriesFor(env, "rem-perm");
    expect(deliveries[0]).toMatchObject({ status: "failed", attempts: 1 });
    expect(deliveries[0].last_error).toContain("recipient rejected");
    await forceDeliveriesDue(env, "rem-perm");
    expect(await processReminderQueue(env)).toBe(0);

    vi.unstubAllGlobals();
    const calls = mockFetch((call) => {
      if (calls.length === 1) {
        return json({ statusCode: 500, message: "upstream down" }, 500);
      }
      expect(call.headers.get("Idempotency-Key")).not.toBe("");
      return resendOk();
    });
    await forceDeliveriesDue(env, "rem-retry");
    expect(await processReminderQueue(env)).toBe(1);
    deliveries = await deliveriesFor(env, "rem-retry");
    expect(deliveries[0]).toMatchObject({ status: "pending", attempts: 1 });
    expect(deliveries[0].last_error).toContain("upstream down");
    const pendingRow = await env.DB.prepare(
      "SELECT next_attempt_at FROM email_delivery WHERE reminder_id = ? AND status = 'pending'",
    )
      .bind("rem-retry")
      .first<{ next_attempt_at: number }>();
    expect(pendingRow!.next_attempt_at).toBeGreaterThan(Date.now() * 1000);

    await forceDeliveriesDue(env, "rem-retry");
    expect(await processReminderQueue(env)).toBe(1);
    deliveries = await deliveriesFor(env, "rem-retry");
    expect(deliveries[0]).toMatchObject({ status: "sent", attempts: 2 });
    expect(calls).toHaveLength(2);
  });
});

describe("WxPusher reminders", () => {
  it("configures, keeps SPT write-only and sends a test push", async () => {
    const env = reminderEnv();
    await seedDevice(env);

    let res = await api(env, "GET", "/v1/wxpusher/config");
    expect(res.status).toBe(200);
    expect(res.body).toMatchObject({
      enabled: false,
      spt_configured: false,
      content_mode: "generic",
      server_ready: true,
    });

    res = await api(env, "PUT", "/v1/wxpusher/config", { enabled: true, content_mode: "generic" });
    expect(res.status).toBe(400);
    expect(res.body.error).toBe("wxpusher_not_configured");
    res = await api(env, "PUT", "/v1/wxpusher/config", {
      enabled: true,
      spt: "SPT bad",
      content_mode: "generic",
    });
    expect(res.status).toBe(400);
    res = await api(env, "PUT", "/v1/wxpusher/config", {
      enabled: true,
      spt: "SPT_test_token",
      content_mode: "loud",
    });
    expect(res.status).toBe(400);

    res = await api(env, "PUT", "/v1/wxpusher/config", {
      enabled: true,
      spt: "SPT_test_token",
      content_mode: "generic",
    });
    expect(res.status).toBe(200);
    expect(JSON.stringify(res.body)).not.toContain("SPT_test_token");
    expect(res.body).toMatchObject({
      enabled: true,
      spt_configured: true,
      spt_hint: "…oken",
      content_mode: "generic",
      server_ready: true,
    });

    res = await api(env, "PUT", "/v1/wxpusher/config", { enabled: true, content_mode: "full" });
    expect(res.status).toBe(200);
    expect(res.body.spt_configured).toBe(true);
    expect(res.body.content_mode).toBe("full");

    res = await api(env, "GET", "/v1/wxpusher/config");
    expect(res.status).toBe(200);
    expect(JSON.stringify(res.body)).not.toContain("SPT_test_token");

    const calls = mockFetch((call) => {
      expect(call.url).toBe(`${WXPUSHER_URL}/api/send/message/simple-push`);
      expect(call.method).toBe("POST");
      return wxPusherOk();
    });
    res = await api(env, "POST", "/v1/wxpusher/test");
    expect(res.status).toBe(200);
    expect(res.body.sent).toBe(true);
    expect(calls).toHaveLength(1);
    expect(calls[0].body.spt).toBe("SPT_test_token");
    expect(calls[0].body.summary).toBe("Mallowen test");
    expect(calls[0].body.content).toContain("test message");

    res = await api(env, "PUT", "/v1/wxpusher/config", { enabled: false, content_mode: "generic" });
    expect(res.status).toBe(200);
    await env.DB.prepare("DELETE FROM rate_limit").run();
    res = await api(env, "POST", "/v1/wxpusher/test");
    expect(res.status).toBe(409);
    expect(res.body.error).toBe("wxpusher_disabled");
  });

  it("schedules WxPusher-only reminders and sends generic and full content", async () => {
    const env = reminderEnv();
    await seedDevice(env);
    await seedWxPusher(env, { mode: "generic" });
    const now = Date.now() * 1000;
    const future = now + 3600 * 1_000_000;

    let res = await api(env, "PUT", "/v1/email/reminders", {
      base_seq: 0,
      reminders: [
        {
          reminder_id: "rem-wx",
          todo_id: "todo-1",
          fire_at: future,
          due_at: future,
          timezone: "Asia/Shanghai",
          title: "Secret title",
          body: "Secret body",
          project: "Work",
        },
      ],
    });
    expect(res.status).toBe(200);
    let deliveries = await deliveriesFor(env, "rem-wx");
    expect(deliveries).toHaveLength(1);
    expect(deliveries[0]).toMatchObject({
      channel: "wxpusher",
      recipient: "…oken",
      status: "pending",
    });

    const calls = mockFetch(() => wxPusherOk());
    await forceDeliveriesDue(env, "rem-wx");
    expect(await processReminderQueue(env)).toBe(1);
    expect(calls).toHaveLength(1);
    expect(calls[0].body.spt).toBe("SPT_test_token");
    expect(calls[0].body.summary).toBe("Mallowen reminder");
    expect(calls[0].body.content).toContain("Mallowen reminder scheduled for");
    expect(calls[0].body.content).not.toContain("Secret");
    deliveries = await deliveriesFor(env, "rem-wx");
    expect(deliveries[0]).toMatchObject({ status: "sent", attempts: 1 });

    await seedWxPusher(env, { mode: "full" });
    const fullFire = future + 3600 * 1_000_000;
    res = await api(env, "PUT", "/v1/email/reminders", {
      base_seq: 0,
      reminders: [
        {
          reminder_id: "rem-wx-full",
          todo_id: "todo-1",
          fire_at: fullFire,
          due_at: fullFire,
          timezone: "Asia/Shanghai",
          title: "Full title",
          body: "Full body",
          project: "Work",
        },
      ],
    });
    expect(res.status).toBe(200);
    calls.length = 0;
    await forceDeliveriesDue(env, "rem-wx-full");
    expect(await processReminderQueue(env)).toBe(1);
    expect(calls[0].body.summary).toBe("Mallowen reminder: Full title");
    expect(calls[0].body.content).toContain("Full title");
    expect(calls[0].body.content).toContain("Full body");
    expect(calls[0].body.content).toContain("Project: Work");
  });

  it("delivers both channels independently and cancels WxPusher when disabled", async () => {
    const env = reminderEnv();
    await seedDevice(env);
    await seedVerifiedEmail(env, { mode: "generic" });
    await seedWxPusher(env, { mode: "generic" });
    const future = Date.now() * 1000 + 3600 * 1_000_000;

    let res = await api(env, "PUT", "/v1/email/reminders", {
      base_seq: 0,
      reminders: [{ reminder_id: "rem-both", todo_id: "todo-1", fire_at: future }],
    });
    expect(res.status).toBe(200);
    let deliveries = await deliveriesFor(env, "rem-both");
    expect(deliveries).toHaveLength(2);
    expect(new Set(deliveries.map((d) => d.channel))).toEqual(new Set(["email", "wxpusher"]));

    res = await api(env, "PUT", "/v1/wxpusher/config", { enabled: false, content_mode: "generic" });
    expect(res.status).toBe(200);
    deliveries = await deliveriesFor(env, "rem-both");
    const byChannel = Object.fromEntries(deliveries.map((d) => [d.channel, d]));
    expect(byChannel.wxpusher.status).toBe("canceled");
    expect(byChannel.email.status).toBe("pending");

    const calls = mockFetch((call) => {
      expect(call.url).toBe(`${RESEND_URL}/emails`);
      return resendOk();
    });
    await forceDeliveriesDue(env, "rem-both");
    expect(await processReminderQueue(env)).toBe(1);
    expect(calls).toHaveLength(1);
    expect(calls[0].body.to).toEqual(["me@example.com"]);
    deliveries = await deliveriesFor(env, "rem-both");
    expect(deliveries.find((d) => d.channel === "email").status).toBe("sent");
    expect(deliveries.find((d) => d.channel === "wxpusher").status).toBe("canceled");
  });

  it("classifies WxPusher API errors as permanent and HTTP 5xx as retryable", async () => {
    const env = reminderEnv();
    await seedDevice(env);
    await seedWxPusher(env);
    const future = Date.now() * 1000 + 3600 * 1_000_000;
    await api(env, "PUT", "/v1/email/reminders", {
      base_seq: 0,
      reminders: [
        { reminder_id: "rem-api", todo_id: "t", fire_at: future },
        { reminder_id: "rem-http", todo_id: "t", fire_at: future + 1_000_000 },
      ],
    });

    mockFetch(() => json({ code: 1001, msg: "invalid spt", success: false }));
    await forceDeliveriesDue(env, "rem-api");
    expect(await processReminderQueue(env)).toBe(1);
    let deliveries = await deliveriesFor(env, "rem-api");
    expect(deliveries[0]).toMatchObject({ status: "failed", attempts: 1 });
    expect(deliveries[0].last_error).toContain("invalid spt");

    vi.unstubAllGlobals();
    mockFetch(() => json({ code: 500, msg: "upstream error" }, 502));
    await forceDeliveriesDue(env, "rem-http");
    expect(await processReminderQueue(env)).toBe(1);
    deliveries = await deliveriesFor(env, "rem-http");
    expect(deliveries[0]).toMatchObject({ status: "pending", attempts: 1 });
  });

  it("reports WxPusher unavailable when disabled by env", async () => {
    const env = reminderEnv({ WXPUSHER: "false" });
    await seedDevice(env);
    let res = await api(env, "GET", "/v1/wxpusher/config");
    expect(res.status).toBe(200);
    expect(res.body.server_ready).toBe(false);
    res = await api(env, "PUT", "/v1/wxpusher/config", {
      enabled: true,
      spt: "SPT_test_token",
      content_mode: "generic",
    });
    expect(res.status).toBe(503);
    expect(res.body.error).toBe("wxpusher_unavailable");
    res = await api(env, "POST", "/v1/wxpusher/test");
    expect(res.status).toBe(503);
  });
});
