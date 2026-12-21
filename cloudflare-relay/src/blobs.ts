import { authenticate } from "./auth";
import { RelayError, methodNotAllowed } from "./errors";
import { metrics } from "./metrics";
import { BlobEncryptedHeader, type BlobRetain } from "./protocol";
import type { Env } from "./types";
import {
  MAX_RETAIN_BODY,
  MAX_RETAIN_SHAS,
  blobQuota,
  isRecord,
  maxBlob,
  nowMicros,
  readJson,
  sha256Hex,
  validBlobSHA,
} from "./util";

function blobKey(sha: string): string {
  return `blobs/${sha}`;
}

function chunk<T>(items: T[], size: number): T[][] {
  const out: T[][] = [];
  for (let i = 0; i < items.length; i += size) {
    out.push(items.slice(i, i + size));
  }
  return out;
}

async function retainBlobs(request: Request, env: Env, deviceID: string): Promise<Response> {
  const body = await readJson<BlobRetain>(request, MAX_RETAIN_BODY);
  if (!isRecord(body)) {
    throw new RelayError(400, "invalid_request", "invalid JSON body");
  }
  const shas = body.sha256 ?? [];
  if (!Array.isArray(shas)) {
    throw new RelayError(400, "invalid_request", "invalid JSON body");
  }
  if (shas.length > MAX_RETAIN_SHAS) {
    throw new RelayError(400, "invalid_request", "too many attachments in one request");
  }
  for (const sha of shas) {
    if (typeof sha !== "string" || !validBlobSHA(sha)) {
      throw new RelayError(400, "invalid_request", "blob hash must be 64 lowercase hex characters");
    }
  }
  await env.DB.prepare("DELETE FROM blob_ref WHERE device_id = ?").bind(deviceID).run();
  const now = nowMicros();
  const unique = Array.from(new Set(shas));
  for (const group of chunk(unique, 100)) {
    const stmts = group.map((sha) =>
      env.DB.prepare(
        `INSERT INTO blob_ref(device_id, sha256, updated_at) VALUES(?, ?, ?)
         ON CONFLICT(device_id, sha256) DO UPDATE SET updated_at = excluded.updated_at`,
      ).bind(deviceID, sha, now),
    );
    await env.DB.batch(stmts);
  }
  return new Response(null, { status: 204 });
}

async function putBlob(request: Request, env: Env, sha: string): Promise<Response> {
  const limit = maxBlob(env);
  const lenHeader = request.headers.get("Content-Length");
  if (lenHeader && /^\d+$/.test(lenHeader) && Number(lenHeader) > limit) {
    throw new RelayError(413, "payload_too_large", "blob exceeds the size limit");
  }
  let raw: ArrayBuffer;
  try {
    raw = await request.arrayBuffer();
  } catch {
    throw new RelayError(400, "invalid_request", "could not read blob");
  }
  const bytes = new Uint8Array(raw);
  if (bytes.byteLength > limit) {
    throw new RelayError(413, "payload_too_large", "blob exceeds the size limit");
  }
  if (request.headers.get(BlobEncryptedHeader) !== "1") {
    if ((await sha256Hex(bytes)) !== sha) {
      throw new RelayError(400, "blob_hash_mismatch", "blob does not match its hash");
    }
  }
  const key = blobKey(sha);
  const existing = await env.BLOBS.head(key);
  if (existing) {
    await env.DB.prepare(
      "INSERT INTO blob(sha256, bytes, created_at) VALUES(?, ?, ?) ON CONFLICT(sha256) DO NOTHING",
    )
      .bind(sha, existing.size, nowMicros())
      .run();
    return new Response(null, { status: 204 });
  }

  const quota = blobQuota(env);
  if (quota > 0) {
    const used = await env.DB.prepare("SELECT COALESCE(SUM(bytes), 0) AS used FROM blob").first<{ used: number }>();
    if ((used?.used ?? 0) + bytes.byteLength > quota) {
      throw new RelayError(413, "quota_exceeded", "attachment storage is full");
    }
  }

  await env.BLOBS.put(key, bytes);
  await env.DB.prepare(
    "INSERT INTO blob(sha256, bytes, created_at) VALUES(?, ?, ?) ON CONFLICT(sha256) DO NOTHING",
  )
    .bind(sha, bytes.byteLength, nowMicros())
    .run();
  metrics.blobsUploaded++;
  return new Response(null, { status: 201 });
}

async function getBlob(request: Request, env: Env, sha: string): Promise<Response> {
  const key = blobKey(sha);
  if (request.method === "HEAD") {
    const obj = await env.BLOBS.head(key);
    if (!obj) {
      throw new RelayError(404, "not_found", "unknown blob");
    }
    return new Response(null, {
      status: 200,
      headers: {
        "Content-Type": "application/octet-stream",
        "Content-Length": String(obj.size),
      },
    });
  }
  const obj = await env.BLOBS.get(key);
  if (!obj) {
    throw new RelayError(404, "not_found", "unknown blob");
  }
  metrics.blobsDownloaded++;
  return new Response(obj.body, {
    status: 200,
    headers: {
      "Content-Type": "application/octet-stream",
      "Content-Length": String(obj.size),
    },
  });
}

export async function handleBlob(request: Request, env: Env, rest: string): Promise<Response> {
  const device = await authenticate(request, env);
  if (rest === "retain") {
    if (request.method !== "POST") {
      methodNotAllowed("POST");
    }
    return retainBlobs(request, env, device.id);
  }
  if (rest === "" || rest.includes("/")) {
    throw new RelayError(404, "not_found", "unknown blob");
  }
  if (!validBlobSHA(rest)) {
    throw new RelayError(400, "invalid_request", "blob hash must be 64 lowercase hex characters");
  }
  switch (request.method) {
    case "PUT":
      return putBlob(request, env, rest);
    case "GET":
    case "HEAD":
      return getBlob(request, env, rest);
    default:
      methodNotAllowed("GET, HEAD, PUT");
  }
}
