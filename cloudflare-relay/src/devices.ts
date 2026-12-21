import { authenticate } from "./auth";
import { RelayError, jsonResponse, methodNotAllowed } from "./errors";
import type { DeviceInfo, DeviceRename } from "./protocol";
import type { Env } from "./types";
import {
  MAX_DEVICE_NAME,
  MAX_JSON_BODY,
  changesOf,
  isRecord,
  nowMicros,
  readJson,
  runeLength,
} from "./util";

async function listDevices(env: Env, workspaceID: string, currentID: string): Promise<Response> {
  const rows = await env.DB.prepare(
    `SELECT id, name, platform, public_key, created_at, last_seen_at, revoked_at
     FROM device WHERE workspace_id = ? ORDER BY created_at, id`,
  )
    .bind(workspaceID)
    .all<{
      id: string;
      name: string;
      platform: string;
      public_key: string;
      created_at: number;
      last_seen_at: number;
      revoked_at: number;
    }>();
  const devices: DeviceInfo[] = rows.results.map((row) => ({
    id: row.id,
    name: row.name,
    platform: row.platform,
    public_key: row.public_key || undefined,
    created_at: row.created_at,
    last_seen_at: row.last_seen_at,
    revoked_at: row.revoked_at,
    current: row.id === currentID ? true : undefined,
  }));
  return jsonResponse({ devices });
}

async function renameDevice(request: Request, env: Env, workspaceID: string, id: string): Promise<Response> {
  const req = await readJson<DeviceRename>(request, MAX_JSON_BODY);
  if (!isRecord(req)) {
    throw new RelayError(400, "invalid_request", "invalid JSON body");
  }
  const name = typeof req.name === "string" ? req.name.trim() : "";
  if (name === "") {
    throw new RelayError(400, "invalid_request", "device name is empty");
  }
  if (runeLength(name) > MAX_DEVICE_NAME) {
    throw new RelayError(400, "invalid_request", "device name is too long");
  }
  const res = await env.DB.prepare("UPDATE device SET name = ? WHERE id = ? AND workspace_id = ?")
    .bind(name, id, workspaceID)
    .run();
  if (changesOf(res) === 0) {
    throw new RelayError(404, "not_found", "device not found");
  }
  return new Response(null, { status: 204 });
}

async function revokeDevice(env: Env, workspaceID: string, id: string): Promise<Response> {
  if (id === "") {
    throw new RelayError(400, "invalid_request", "empty device id");
  }
  const now = nowMicros();
  await env.DB.batch([
    env.DB.prepare(
      "UPDATE device SET revoked_at = ?, key_envelope = '' WHERE id = ? AND workspace_id = ? AND revoked_at = 0",
    ).bind(now, id, workspaceID),
    env.DB.prepare("DELETE FROM blob_ref WHERE device_id = ?").bind(id),
  ]);
  return new Response(null, { status: 204 });
}

export async function handleDevices(request: Request, env: Env, rest: string): Promise<Response> {
  if (rest === "") {
    if (request.method !== "GET") {
      methodNotAllowed("GET");
    }
    const device = await authenticate(request, env);
    return listDevices(env, device.workspace_id, device.id);
  }
  const device = await authenticate(request, env);
  switch (request.method) {
    case "PATCH":
      return renameDevice(request, env, device.workspace_id, rest);
    case "DELETE":
      return revokeDevice(env, device.workspace_id, rest);
    default:
      methodNotAllowed("PATCH, DELETE");
  }
}
