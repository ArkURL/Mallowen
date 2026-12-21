import { RelayError } from "./errors";
import type { DeviceRow, Env, WorkspaceRow } from "./types";
import { bearerToken, nowMicros, sha256Hex } from "./util";

const requestDevices = new WeakMap<Request, string>();

export function setRequestDevice(request: Request, deviceID: string): void {
  requestDevices.set(request, deviceID);
}

export function requestDeviceID(request: Request): string | undefined {
  return requestDevices.get(request);
}

export async function authenticate(request: Request, env: Env): Promise<DeviceRow> {
  const token = bearerToken(request);
  if (token === "") {
    throw new RelayError(401, "unauthorized", "missing device token", { "WWW-Authenticate": "Bearer" });
  }
  const hash = await sha256Hex(token);
  const device = await env.DB.prepare(
    `SELECT id, workspace_id, name, platform, token_hash, public_key, key_envelope,
            created_at, last_seen_at, revoked_at
     FROM device WHERE token_hash = ?`,
  )
    .bind(hash)
    .first<DeviceRow>();
  if (!device) {
    throw new RelayError(401, "unauthorized", "invalid device token", { "WWW-Authenticate": "Bearer" });
  }
  if (device.revoked_at !== 0) {
    throw new RelayError(403, "forbidden", "device is revoked");
  }
  await env.DB.prepare("UPDATE device SET last_seen_at = ? WHERE id = ?")
    .bind(nowMicros(), device.id)
    .run();
  setRequestDevice(request, device.id);
  return device;
}

export async function ensureWorkspace(env: Env): Promise<WorkspaceRow> {
  let row = await env.DB.prepare("SELECT id, created_at, key_version FROM workspace LIMIT 1").first<WorkspaceRow>();
  if (row) {
    return row;
  }
  const id = crypto.randomUUID();
  await env.DB.prepare("INSERT OR IGNORE INTO workspace(id, created_at, key_version) VALUES(?, ?, 1)")
    .bind(id, nowMicros())
    .run();
  row = await env.DB.prepare("SELECT id, created_at, key_version FROM workspace LIMIT 1").first<WorkspaceRow>();
  if (!row) {
    throw new Error("relay: could not create workspace");
  }
  return row;
}
