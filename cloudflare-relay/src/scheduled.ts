import type { Env } from "./types";
import { nowMicros, nowSeconds } from "./util";

const BLOB_GC_GRACE_MICROS = 7 * 24 * 60 * 60 * 1_000_000;
const PAIRING_KEEP_MICROS = 24 * 60 * 60 * 1_000_000;
const GC_BATCH = 1000;
const GC_MAX_BATCHES = 10;

const BACKUP_TABLES = [
  "workspace",
  "device",
  "op",
  "blob",
  "blob_ref",
  "snapshot",
  "pairing",
] as const;

async function prunePairings(env: Env): Promise<void> {
  await env.DB.prepare("DELETE FROM pairing WHERE expires_at < ?")
    .bind(nowMicros() - PAIRING_KEEP_MICROS)
    .run();
}

async function pruneRateLimits(env: Env): Promise<void> {
  await env.DB.prepare("DELETE FROM rate_limit WHERE window_start < ?")
    .bind(nowSeconds() - 3600)
    .run();
}

async function pruneBlobs(env: Env): Promise<void> {
  const olderThan = nowMicros() - BLOB_GC_GRACE_MICROS;
  for (let i = 0; i < GC_MAX_BATCHES; i++) {
    const rows = await env.DB.prepare(
      `SELECT sha256 FROM blob
       WHERE created_at < ?
         AND NOT EXISTS (SELECT 1 FROM blob_ref WHERE blob_ref.sha256 = blob.sha256)
       LIMIT ?`,
    )
      .bind(olderThan, GC_BATCH)
      .all<{ sha256: string }>();
    if (rows.results.length === 0) {
      return;
    }
    for (const row of rows.results) {
      await env.BLOBS.delete(`blobs/${row.sha256}`);
      await env.DB.prepare("DELETE FROM blob WHERE sha256 = ?").bind(row.sha256).run();
    }
    if (rows.results.length < GC_BATCH) {
      return;
    }
  }
}

async function exportBackup(env: Env): Promise<void> {
  const prefix = (env.BACKUP_PREFIX ?? "").trim().replace(/\/+$/, "");
  if (prefix === "") {
    return;
  }
  const stamp = new Date().toISOString().replace(/[:.]/g, "-");
  for (const table of BACKUP_TABLES) {
    const rows = await env.DB.prepare(`SELECT * FROM ${table}`).all<Record<string, unknown>>();
    const lines = rows.results.map((row) => JSON.stringify(row)).join("\n");
    await env.BLOBS.put(`${prefix}/${stamp}/d1/${table}.ndjson`, lines + (lines ? "\n" : ""));
  }
}

export async function runScheduled(env: Env): Promise<void> {
  await prunePairings(env);
  await pruneRateLimits(env);
  await pruneBlobs(env);
  await exportBackup(env);
}
