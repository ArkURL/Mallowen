import { authenticate } from "./auth";
import { RelayError, methodNotAllowed } from "./errors";
import { SnapshotSeqHeader } from "./protocol";
import type { Env, SnapshotRow } from "./types";
import { changesOf, maxSnapshot, nowMicros } from "./util";

async function latestSnapshot(env: Env, workspaceID: string): Promise<SnapshotRow | null> {
  return env.DB.prepare(
    "SELECT id, workspace_id, seq, r2_key, created_at FROM snapshot WHERE workspace_id = ? ORDER BY seq DESC LIMIT 1",
  )
    .bind(workspaceID)
    .first<SnapshotRow>();
}

async function getSnapshot(request: Request, env: Env, workspaceID: string): Promise<Response> {
  const info = await latestSnapshot(env, workspaceID);
  if (!info) {
    throw new RelayError(404, "not_found", "no snapshot has been uploaded");
  }
  const headers = new Headers({
    [SnapshotSeqHeader]: String(info.seq),
    "Content-Type": "application/octet-stream",
  });
  if (request.method === "HEAD") {
    const obj = await env.BLOBS.head(info.r2_key);
    if (!obj) {
      throw new RelayError(404, "not_found", "snapshot file is missing");
    }
    headers.set("Content-Length", String(obj.size));
    return new Response(null, { status: 200, headers });
  }
  const obj = await env.BLOBS.get(info.r2_key);
  if (!obj) {
    throw new RelayError(404, "not_found", "snapshot file is missing");
  }
  headers.set("Content-Length", String(obj.size));
  return new Response(obj.body, { status: 200, headers });
}

async function deleteOpsThrough(env: Env, workspaceID: string, seq: number): Promise<void> {
  for (let i = 0; i < 1000; i++) {
    const res = await env.DB.prepare(
      `DELETE FROM op WHERE seq IN (
         SELECT seq FROM op WHERE workspace_id = ? AND seq <= ? LIMIT 5000
       )`,
    )
      .bind(workspaceID, seq)
      .run();
    if (changesOf(res) === 0) {
      return;
    }
  }
}

async function putSnapshot(request: Request, env: Env, workspaceID: string): Promise<Response> {
  const rawSeq = (request.headers.get(SnapshotSeqHeader) ?? "").trim();
  if (!/^\d+$/.test(rawSeq) || !Number.isSafeInteger(Number(rawSeq)) || Number(rawSeq) <= 0) {
    throw new RelayError(400, "invalid_request", "X-Mallowen-Seq must be a positive integer");
  }
  const seq = Number(rawSeq);
  const limit = maxSnapshot(env);
  const lenHeader = request.headers.get("Content-Length");
  if (lenHeader && /^\d+$/.test(lenHeader) && Number(lenHeader) > limit) {
    throw new RelayError(413, "payload_too_large", "snapshot exceeds the size limit");
  }
  let data: ArrayBuffer;
  try {
    data = await request.arrayBuffer();
  } catch {
    throw new RelayError(400, "invalid_request", "could not read snapshot");
  }
  if (data.byteLength > limit) {
    throw new RelayError(413, "payload_too_large", "snapshot exceeds the size limit");
  }
  if (data.byteLength === 0) {
    throw new RelayError(400, "invalid_request", "snapshot is empty");
  }

  const maxOp = await env.DB.prepare("SELECT COALESCE(MAX(seq), 0) AS max_seq FROM op WHERE workspace_id = ?")
    .bind(workspaceID)
    .first<{ max_seq: number }>();
  const previous = await latestSnapshot(env, workspaceID);
  let maxSeq = maxOp?.max_seq ?? 0;
  if (previous && previous.seq > maxSeq) {
    maxSeq = previous.seq;
  }
  if (seq > maxSeq) {
    throw new RelayError(409, "snapshot_ahead", "snapshot covers operations the relay does not have");
  }

  const r2Key = `snapshots/${workspaceID}/${seq}.snap`;
  await env.BLOBS.put(r2Key, data);

  const res = await env.DB.prepare(
    `INSERT INTO snapshot(id, workspace_id, seq, r2_key, created_at) VALUES(?, ?, ?, ?, ?)
     ON CONFLICT(id) DO UPDATE SET
       seq = excluded.seq,
       r2_key = excluded.r2_key,
       created_at = excluded.created_at
     WHERE excluded.seq >= snapshot.seq`,
  )
    .bind(workspaceID, workspaceID, seq, r2Key, nowMicros())
    .run();
  if (changesOf(res) === 0) {
    if (!previous || previous.r2_key !== r2Key) {
      await env.BLOBS.delete(r2Key);
    }
    throw new RelayError(409, "snapshot_stale", "the relay already has a newer snapshot");
  }
  if (previous && previous.r2_key !== r2Key) {
    await env.BLOBS.delete(previous.r2_key);
  }
  await deleteOpsThrough(env, workspaceID, seq);
  return new Response(null, { status: 204 });
}

export async function handleSnapshot(request: Request, env: Env): Promise<Response> {
  const device = await authenticate(request, env);
  switch (request.method) {
    case "GET":
    case "HEAD":
      return getSnapshot(request, env, device.workspace_id);
    case "PUT":
      return putSnapshot(request, env, device.workspace_id);
    default:
      methodNotAllowed("GET, HEAD, PUT");
  }
}
