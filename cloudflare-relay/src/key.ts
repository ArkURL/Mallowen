import { authenticate } from "./auth";
import { RelayError, jsonResponse, methodNotAllowed } from "./errors";
import type { DeviceEnvelope, WorkspaceKey, WorkspaceKeyUpdate } from "./protocol";
import type { Env } from "./types";
import {
  MAX_JSON_BODY,
  MAX_KEY_ENVELOPE,
  changesOf,
  isRecord,
  readJson,
} from "./util";

async function getWorkspaceKey(env: Env, workspaceID: string, deviceID: string): Promise<Response> {
  const row = await env.DB.prepare(
    `SELECT w.key_version AS version, d.key_envelope AS key_envelope
     FROM workspace w JOIN device d ON d.workspace_id = w.id
     WHERE w.id = ? AND d.id = ?`,
  )
    .bind(workspaceID, deviceID)
    .first<{ version: number; key_envelope: string }>();
  if (!row) {
    throw new RelayError(404, "not_found", "workspace or device not found");
  }
  const out: WorkspaceKey = {
    version: row.version,
    key_envelope: row.key_envelope || undefined,
  };
  return jsonResponse(out);
}

async function updateWorkspaceKey(request: Request, env: Env, workspaceID: string): Promise<Response> {
  const req = await readJson<WorkspaceKeyUpdate>(request, MAX_JSON_BODY);
  if (!isRecord(req)) {
    throw new RelayError(400, "invalid_request", "invalid JSON body");
  }
  const version = req.version;
  if (typeof version !== "number" || !Number.isSafeInteger(version) || version <= 0) {
    throw new RelayError(400, "invalid_request", "invalid key update: invalid key version");
  }
  const rawEnvelopes = req.envelopes ?? [];
  if (!Array.isArray(rawEnvelopes)) {
    throw new RelayError(400, "invalid_request", "invalid JSON body");
  }
  const envelopes = new Map<string, string>();
  for (const item of rawEnvelopes as DeviceEnvelope[]) {
    if (!isRecord(item) || typeof item.device_id !== "string" || typeof item.key_envelope !== "string") {
      throw new RelayError(400, "invalid_request", "invalid key update: invalid envelope");
    }
    envelopes.set(item.device_id, item.key_envelope);
  }

  const ws = await env.DB.prepare("SELECT key_version FROM workspace WHERE id = ?")
    .bind(workspaceID)
    .first<{ key_version: number }>();
  if (!ws) {
    throw new RelayError(404, "not_found", "workspace not found");
  }
  const current = ws.key_version;
  if (version !== current + 1) {
    throw new RelayError(409, "key_version_conflict", "key version is not the next one");
  }

  const devices = await env.DB.prepare(
    "SELECT id, public_key FROM device WHERE workspace_id = ? AND revoked_at = 0",
  )
    .bind(workspaceID)
    .all<{ id: string; public_key: string }>();
  const active = new Map<string, string>();
  for (const row of devices.results) {
    active.set(row.id, row.public_key);
  }
  for (const [id, envelope] of envelopes) {
    if (!active.has(id)) {
      throw new RelayError(400, "invalid_request", `invalid key update: unknown device ${id}`);
    }
    if (envelope.trim() === "") {
      throw new RelayError(400, "invalid_request", `invalid key update: empty envelope for device ${id}`);
    }
    if (envelope.length > MAX_KEY_ENVELOPE) {
      throw new RelayError(400, "invalid_request", `invalid key update: envelope too large for device ${id}`);
    }
  }
  for (const [id, pub] of active) {
    if (pub === "") {
      continue;
    }
    if (!envelopes.has(id)) {
      throw new RelayError(400, "invalid_request", `invalid key update: missing envelope for device ${id}`);
    }
  }

  const stmts: D1PreparedStatement[] = [
    env.DB.prepare("UPDATE workspace SET key_version = ? WHERE id = ? AND key_version = ?").bind(
      version,
      workspaceID,
      current,
    ),
  ];
  for (const [id, envelope] of envelopes) {
    stmts.push(
      env.DB.prepare(
        `UPDATE device SET key_envelope = ?
         WHERE id = ? AND workspace_id = ? AND revoked_at = 0
           AND (SELECT key_version FROM workspace WHERE id = ?) = ?`,
      ).bind(envelope, id, workspaceID, workspaceID, version),
    );
  }
  const results = await env.DB.batch(stmts);
  if (results.length === 0 || changesOf(results[0]) === 0) {
    throw new RelayError(409, "key_version_conflict", "key version is not the next one");
  }
  return new Response(null, { status: 204 });
}

export async function handleKey(request: Request, env: Env): Promise<Response> {
  const device = await authenticate(request, env);
  switch (request.method) {
    case "GET":
      return getWorkspaceKey(env, device.workspace_id, device.id);
    case "PUT":
      return updateWorkspaceKey(request, env, device.workspace_id);
    default:
      methodNotAllowed("GET, PUT");
  }
}
