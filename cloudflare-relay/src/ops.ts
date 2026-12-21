import { authenticate } from "./auth";
import { RelayError, jsonResponse, methodNotAllowed } from "./errors";
import { metrics } from "./metrics";
import type { Op, PullResult, PushRequest, PushResult } from "./protocol";
import type { Env, OpRow, SnapshotRow } from "./types";
import {
  MAX_PUSH_BODY,
  MAX_PUSH_OPS,
  changesOf,
  isRecord,
  readJson,
  validateOp,
} from "./util";

const INSERT_CHUNK = 100;
const LOOKUP_CHUNK = 50;

function chunk<T>(items: T[], size: number): T[][] {
  const out: T[][] = [];
  for (let i = 0; i < items.length; i += size) {
    out.push(items.slice(i, i + size));
  }
  return out;
}

async function pushOps(request: Request, env: Env, deviceID: string, workspaceID: string): Promise<Response> {
  const body = await readJson<PushRequest>(request, MAX_PUSH_BODY, "push body is too large");
  if (!isRecord(body)) {
    throw new RelayError(400, "invalid_request", "invalid JSON body");
  }
  const rawOps = body.ops ?? [];
  if (!Array.isArray(rawOps)) {
    throw new RelayError(400, "invalid_request", "invalid JSON body");
  }
  if (rawOps.length > MAX_PUSH_OPS) {
    throw new RelayError(400, "invalid_request", "at most 500 operations per push");
  }

  const result: PushResult = { accepted: [], rejected: [] };
  const valid: Op[] = [];
  for (const raw of rawOps) {
    if (!validateOp(raw)) {
      const id = isRecord(raw) && typeof raw.id === "string" ? raw.id : "";
      result.rejected.push({ id, reason: "invalid_op" });
      continue;
    }
    valid.push({ ...raw, device_id: deviceID });
  }

  if (valid.length > 0) {
    const now = Date.now() * 1000;
    for (const group of chunk(valid, INSERT_CHUNK)) {
      const stmts = group.map((op) =>
        env.DB.prepare(
          `INSERT INTO op(workspace_id, op_id, device_id, entity, entity_id, field, value, hlc, created_at)
           VALUES(?, ?, ?, ?, ?, ?, ?, ?, ?)
           ON CONFLICT(workspace_id, op_id) DO NOTHING`,
        ).bind(workspaceID, op.id, deviceID, op.entity, op.entity_id, op.field, op.value, op.hlc, op.created_at),
      );
      await env.DB.batch(stmts);
    }
    const seqs = new Map<string, number>();
    for (const group of chunk(valid.map((op) => op.id), LOOKUP_CHUNK)) {
      const placeholders = group.map(() => "?").join(",");
      const rows = await env.DB.prepare(
        `SELECT op_id, seq FROM op WHERE workspace_id = ? AND op_id IN (${placeholders})`,
      )
        .bind(workspaceID, ...group)
        .all<{ op_id: string; seq: number }>();
      for (const row of rows.results) {
        seqs.set(row.op_id, row.seq);
      }
    }
    for (const op of valid) {
      const seq = seqs.get(op.id);
      if (seq === undefined) {
        throw new Error(`relay: stored op ${op.id} is missing`);
      }
      result.accepted.push({ id: op.id, seq });
    }
  }

  metrics.opsPushed += result.accepted.length;
  return jsonResponse(result);
}

async function pullOps(request: Request, env: Env, workspaceID: string): Promise<Response> {
  const url = new URL(request.url);
  let since = 0;
  const sinceRaw = url.searchParams.get("since");
  if (sinceRaw !== null && sinceRaw !== "") {
    if (!/^\d+$/.test(sinceRaw) || !Number.isSafeInteger(Number(sinceRaw))) {
      throw new RelayError(400, "invalid_request", "since must be a non-negative integer");
    }
    since = Number(sinceRaw);
  }
  let limit = 500;
  const limitRaw = url.searchParams.get("limit");
  if (limitRaw !== null && limitRaw !== "") {
    if (!/^\d+$/.test(limitRaw) || Number(limitRaw) < 1) {
      throw new RelayError(400, "invalid_request", "limit must be between 1 and 500");
    }
    limit = Math.min(Number(limitRaw), 500);
  }

  const latest = await env.DB.prepare(
    "SELECT seq FROM snapshot WHERE workspace_id = ? ORDER BY seq DESC LIMIT 1",
  )
    .bind(workspaceID)
    .first<Pick<SnapshotRow, "seq">>();
  if (latest && since < latest.seq) {
    throw new RelayError(410, "snapshot_required", "operations before the snapshot were compacted");
  }

  const rows = await env.DB.prepare(
    `SELECT seq, op_id, device_id, entity, entity_id, field, value, hlc, created_at
     FROM op WHERE workspace_id = ? AND seq > ? ORDER BY seq ASC LIMIT ?`,
  )
    .bind(workspaceID, since, limit + 1)
    .all<OpRow>();
  const hasMore = rows.results.length > limit;
  const list = hasMore ? rows.results.slice(0, limit) : rows.results;
  const out: PullResult = { ops: [], next: since, has_more: hasMore };
  for (const row of list) {
    out.ops.push({
      id: row.op_id,
      device_id: row.device_id,
      entity: row.entity,
      entity_id: row.entity_id,
      field: row.field,
      value: row.value,
      hlc: row.hlc,
      created_at: row.created_at,
      server_seq: row.seq,
    });
    out.next = row.seq;
  }
  metrics.opsPulled += out.ops.length;
  return jsonResponse(out);
}

export async function handleOps(request: Request, env: Env): Promise<Response> {
  const device = await authenticate(request, env);
  switch (request.method) {
    case "POST":
      return pushOps(request, env, device.id, device.workspace_id);
    case "GET":
      return pullOps(request, env, device.workspace_id);
    default:
      methodNotAllowed("GET, POST");
  }
}
