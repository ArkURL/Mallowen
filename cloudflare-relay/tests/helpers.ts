import { env as testEnv } from "cloudflare:test";
import { handleFetch } from "../src/index";
import type { Env } from "../src/types";
import { sha256Hex, toBase64Url, randomBytes } from "../src/util";

export { sha256Hex, toBase64Url, randomBytes };

// Schema mirrors migrations/0001_init.sql so each test starts from a clean DB.
// D1's exec() in workerd does not split multi-line scripts, so we keep each
// statement as its own entry and run them individually.
const SCHEMA_STATEMENTS: string[] = [
  `CREATE TABLE IF NOT EXISTS workspace (
    id TEXT PRIMARY KEY,
    created_at INTEGER NOT NULL,
    key_version INTEGER NOT NULL DEFAULT 1
  )`,
  `CREATE TABLE IF NOT EXISTS device (
    id TEXT PRIMARY KEY,
    workspace_id TEXT NOT NULL,
    name TEXT NOT NULL,
    platform TEXT NOT NULL,
    token_hash TEXT NOT NULL UNIQUE,
    public_key TEXT NOT NULL DEFAULT '',
    key_envelope TEXT NOT NULL DEFAULT '',
    created_at INTEGER NOT NULL,
    last_seen_at INTEGER NOT NULL,
    revoked_at INTEGER NOT NULL DEFAULT 0
  )`,
  `CREATE INDEX IF NOT EXISTS device_workspace ON device(workspace_id)`,
  `CREATE TABLE IF NOT EXISTS op (
    seq INTEGER PRIMARY KEY AUTOINCREMENT,
    workspace_id TEXT NOT NULL,
    op_id TEXT NOT NULL,
    device_id TEXT NOT NULL,
    entity TEXT NOT NULL,
    entity_id TEXT NOT NULL,
    field TEXT NOT NULL,
    value TEXT NOT NULL,
    hlc TEXT NOT NULL,
    created_at INTEGER NOT NULL,
    UNIQUE(workspace_id, op_id)
  )`,
  `CREATE INDEX IF NOT EXISTS op_workspace_seq ON op(workspace_id, seq)`,
  `CREATE TABLE IF NOT EXISTS blob (
    sha256 TEXT PRIMARY KEY,
    bytes INTEGER NOT NULL,
    created_at INTEGER NOT NULL
  )`,
  `CREATE TABLE IF NOT EXISTS blob_ref (
    device_id TEXT NOT NULL,
    sha256 TEXT NOT NULL,
    updated_at INTEGER NOT NULL,
    PRIMARY KEY(device_id, sha256)
  )`,
  `CREATE INDEX IF NOT EXISTS blob_ref_sha ON blob_ref(sha256)`,
  `CREATE TABLE IF NOT EXISTS snapshot (
    id TEXT PRIMARY KEY,
    workspace_id TEXT NOT NULL,
    seq INTEGER NOT NULL,
    r2_key TEXT NOT NULL,
    created_at INTEGER NOT NULL
  )`,
  `CREATE INDEX IF NOT EXISTS snapshot_workspace_seq ON snapshot(workspace_id, seq DESC)`,
  `CREATE TABLE IF NOT EXISTS pairing (
    id TEXT PRIMARY KEY,
    workspace_id TEXT NOT NULL,
    code_hash TEXT NOT NULL UNIQUE,
    initiator_device TEXT NOT NULL,
    initiator_public_key TEXT NOT NULL DEFAULT '',
    claimer_name TEXT NOT NULL DEFAULT '',
    claimer_platform TEXT NOT NULL DEFAULT '',
    claimer_public_key TEXT NOT NULL DEFAULT '',
    claim_token_hash TEXT,
    status TEXT NOT NULL,
    key_envelope TEXT NOT NULL DEFAULT '',
    expires_at INTEGER NOT NULL,
    confirmed_at INTEGER NOT NULL DEFAULT 0,
    completed_at INTEGER NOT NULL DEFAULT 0
  )`,
  `CREATE INDEX IF NOT EXISTS pairing_claim ON pairing(claim_token_hash)`,
  `CREATE INDEX IF NOT EXISTS pairing_expires ON pairing(expires_at)`,
  `CREATE TABLE IF NOT EXISTS rate_limit (
    bucket TEXT PRIMARY KEY,
    window_start INTEGER NOT NULL,
    count INTEGER NOT NULL
  )`,
  `CREATE TABLE IF NOT EXISTS email_config (
    workspace_id TEXT PRIMARY KEY,
    enabled INTEGER NOT NULL DEFAULT 0,
    recipient TEXT NOT NULL DEFAULT '',
    content_mode TEXT NOT NULL DEFAULT 'generic',
    verified_at INTEGER NOT NULL DEFAULT 0,
    verify_hash TEXT,
    verify_expires_at INTEGER NOT NULL DEFAULT 0,
    updated_at INTEGER NOT NULL DEFAULT 0
  )`,
  `CREATE TABLE IF NOT EXISTS wxpusher_config (
    workspace_id TEXT PRIMARY KEY,
    enabled INTEGER NOT NULL DEFAULT 0,
    spt TEXT NOT NULL DEFAULT '',
    content_mode TEXT NOT NULL DEFAULT 'generic',
    updated_at INTEGER NOT NULL DEFAULT 0
  )`,
  `CREATE TABLE IF NOT EXISTS email_reminder (
    workspace_id TEXT NOT NULL,
    reminder_id TEXT NOT NULL,
    todo_id TEXT NOT NULL,
    fire_at INTEGER NOT NULL,
    due_at INTEGER NOT NULL DEFAULT 0,
    timezone TEXT NOT NULL DEFAULT '',
    title TEXT NOT NULL DEFAULT '',
    body TEXT NOT NULL DEFAULT '',
    project TEXT NOT NULL DEFAULT '',
    status TEXT NOT NULL DEFAULT 'pending',
    updated_at INTEGER NOT NULL,
    PRIMARY KEY (workspace_id, reminder_id)
  )`,
  `CREATE INDEX IF NOT EXISTS email_reminder_due ON email_reminder(workspace_id, status, fire_at)`,
  `CREATE TABLE IF NOT EXISTS email_delivery (
    id TEXT PRIMARY KEY,
    workspace_id TEXT NOT NULL,
    channel TEXT NOT NULL DEFAULT 'email',
    reminder_id TEXT NOT NULL,
    fire_at INTEGER NOT NULL,
    recipient TEXT NOT NULL,
    content_mode TEXT NOT NULL,
    title TEXT NOT NULL DEFAULT '',
    body TEXT NOT NULL DEFAULT '',
    project TEXT NOT NULL DEFAULT '',
    due_at INTEGER NOT NULL DEFAULT 0,
    timezone TEXT NOT NULL DEFAULT '',
    status TEXT NOT NULL DEFAULT 'pending',
    attempts INTEGER NOT NULL DEFAULT 0,
    last_error TEXT NOT NULL DEFAULT '',
    next_attempt_at INTEGER NOT NULL DEFAULT 0,
    created_at INTEGER NOT NULL,
    sent_at INTEGER NOT NULL DEFAULT 0,
    UNIQUE(workspace_id, reminder_id, fire_at, channel)
  )`,
  `CREATE INDEX IF NOT EXISTS email_delivery_due ON email_delivery(workspace_id, status, next_attempt_at)`,
];

export const TEST_DEVICE_TOKEN = "test-device-token";
export const TEST_DEVICE_ID = "device-test-1";

export function getEnv(): Env {
  return testEnv as unknown as Env;
}

/** Drops all rows and recreates the schema. */
export async function resetDatabase(env: Env = getEnv()): Promise<void> {
  const tables = [
    "workspace",
    "device",
    "op",
    "blob",
    "blob_ref",
    "snapshot",
    "pairing",
    "rate_limit",
    "email_config",
    "wxpusher_config",
    "email_reminder",
    "email_delivery",
  ];
  for (const table of tables) {
    await env.DB.prepare(`DROP TABLE IF EXISTS ${table}`).run();
  }
  for (const statement of SCHEMA_STATEMENTS) {
    await env.DB.prepare(statement).run();
  }
  await resetBlobs(env);
}

/** Removes every object from the R2 bucket. */
export async function resetBlobs(env: Env = getEnv()): Promise<void> {
  let cursor: string | undefined;
  for (;;) {
    const listed = await env.BLOBS.list({ cursor });
    for (const obj of listed.objects) {
      await env.BLOBS.delete(obj.key);
    }
    if (!listed.truncated) {
      return;
    }
    cursor = listed.cursor;
  }
}

/** Resets the DB and seeds one workspace + one authenticated device. */
export async function seedDevice(env: Env = getEnv()): Promise<{ workspaceID: string; token: string; deviceID: string }> {
  await resetDatabase(env);
  const workspaceID = "ws-test-1";
  const now = Date.now() * 1000;
  await env.DB.prepare("INSERT INTO workspace(id, created_at, key_version) VALUES(?, ?, 1)")
    .bind(workspaceID, now)
    .run();
  const tokenHash = await sha256Hex(TEST_DEVICE_TOKEN);
  await env.DB.prepare(
    `INSERT INTO device(id, workspace_id, name, platform, token_hash, created_at, last_seen_at, revoked_at)
     VALUES(?, ?, 'test', 'macOS', ?, ?, ?, 0)`,
  )
    .bind(TEST_DEVICE_ID, workspaceID, tokenHash, now, now)
    .run();
  return { workspaceID, token: TEST_DEVICE_TOKEN, deviceID: TEST_DEVICE_ID };
}

export function authHeaders(token = TEST_DEVICE_TOKEN): Record<string, string> {
  return { Authorization: `Bearer ${token}` };
}

export interface OpOverrides {
  device_id?: string;
  entity?: string;
  entity_id?: string;
  field?: string;
  value?: string;
  hlc?: string;
  created_at?: number;
}

export function makeOp(id: string, overrides: OpOverrides = {}) {
  return {
    id,
    device_id: overrides.device_id ?? TEST_DEVICE_ID,
    entity: overrides.entity ?? "todo",
    entity_id: overrides.entity_id ?? "t1",
    field: overrides.field ?? "title",
    value: overrides.value ?? '"task"',
    hlc: overrides.hlc ?? "1000.0.mac",
    created_at: overrides.created_at ?? 10,
  };
}

export interface JSONResult<T = any> {
  status: number;
  body: T;
  headers: Headers;
}

export async function fetchJSON<T = any>(request: Request, env: Env = getEnv()): Promise<JSONResult<T>> {
  const res = await handleFetch(request, env);
  const text = await res.text();
  let body: any = undefined;
  if (text !== "") {
    try {
      body = JSON.parse(text);
    } catch {
      body = text;
    }
  }
  return { status: res.status, body, headers: res.headers };
}

export async function fetchRaw(request: Request, env: Env = getEnv()): Promise<Response> {
  return handleFetch(request, env);
}

export function jsonRequest(
  url: string,
  init: { method: string; headers?: Record<string, string>; body?: unknown },
): Request {
  const headers: Record<string, string> = { ...(init.headers ?? {}) };
  let body: string | undefined;
  if (init.body !== undefined) {
    headers["Content-Type"] = "application/json";
    body = JSON.stringify(init.body);
  }
  return new Request(url, { method: init.method, headers, body });
}
