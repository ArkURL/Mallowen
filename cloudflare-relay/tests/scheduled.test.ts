import { describe, expect, it } from "vitest";
import { runScheduled } from "../src/scheduled";
import { getEnv, seedDevice, sha256Hex } from "./helpers";

describe("scheduled", () => {
  it("prunes pairings older than the keep window", async () => {
    const env = getEnv();
    await seedDevice();
    const oldExpiry = Date.now() * 1000 - 48 * 60 * 60 * 1_000_000;
    const recentExpiry = Date.now() * 1000 - 60 * 1_000_000;
    await env.DB.prepare(
      `INSERT INTO pairing(id, workspace_id, code_hash, initiator_device, status, expires_at)
       VALUES(?, ?, ?, ?, 'pending', ?)`,
    )
      .bind("old-pairing", "ws-test-1", "hash-old", "device-test-1", oldExpiry)
      .run();
    await env.DB.prepare(
      `INSERT INTO pairing(id, workspace_id, code_hash, initiator_device, status, expires_at)
       VALUES(?, ?, ?, ?, 'pending', ?)`,
    )
      .bind("recent-pairing", "ws-test-1", "hash-recent", "device-test-1", recentExpiry)
      .run();

    await runScheduled(env);

    const rows = await env.DB.prepare("SELECT id FROM pairing ORDER BY id").all<{ id: string }>();
    expect(rows.results.map((r) => r.id)).toEqual(["recent-pairing"]);
  });

  it("prunes unreferenced blobs past the grace period and their R2 objects", async () => {
    const env = getEnv();
    await seedDevice();
    const oldData = new TextEncoder().encode("old-blob");
    const oldSha = await sha256Hex(oldData);
    const recentData = new TextEncoder().encode("recent-blob");
    const recentSha = await sha256Hex(recentData);
    const oldTime = Date.now() * 1000 - 8 * 24 * 60 * 60 * 1_000_000;
    const recentTime = Date.now() * 1000;

    await env.BLOBS.put(`blobs/${oldSha}`, oldData);
    await env.DB.prepare("INSERT INTO blob(sha256, bytes, created_at) VALUES(?, ?, ?)")
      .bind(oldSha, oldData.byteLength, oldTime)
      .run();
    await env.BLOBS.put(`blobs/${recentSha}`, recentData);
    await env.DB.prepare("INSERT INTO blob(sha256, bytes, created_at) VALUES(?, ?, ?)")
      .bind(recentSha, recentData.byteLength, recentTime)
      .run();

    await runScheduled(env);

    const rows = await env.DB.prepare("SELECT sha256 FROM blob ORDER BY sha256").all<{ sha256: string }>();
    expect(rows.results.map((r) => r.sha256)).toEqual([recentSha]);
    expect(await env.BLOBS.get(`blobs/${oldSha}`)).toBeNull();
    expect(await env.BLOBS.get(`blobs/${recentSha}`)).not.toBeNull();
  });

  it("keeps blobs that are still referenced", async () => {
    const env = getEnv();
    await seedDevice();
    const data = new TextEncoder().encode("referenced-blob");
    const sha = await sha256Hex(data);
    const oldTime = Date.now() * 1000 - 8 * 24 * 60 * 60 * 1_000_000;
    await env.BLOBS.put(`blobs/${sha}`, data);
    await env.DB.prepare("INSERT INTO blob(sha256, bytes, created_at) VALUES(?, ?, ?)")
      .bind(sha, data.byteLength, oldTime)
      .run();
    await env.DB.prepare("INSERT INTO blob_ref(device_id, sha256, updated_at) VALUES(?, ?, ?)")
      .bind("device-test-1", sha, oldTime)
      .run();

    await runScheduled(env);

    expect(await env.BLOBS.get(`blobs/${sha}`)).not.toBeNull();
    const row = await env.DB.prepare("SELECT sha256 FROM blob WHERE sha256 = ?").bind(sha).first();
    expect(row).not.toBeNull();
  });

  it("prunes old rate-limit windows", async () => {
    const env = getEnv();
    await seedDevice();
    const oldWindow = Math.floor(Date.now() / 1000) - 7200;
    await env.DB.prepare("INSERT INTO rate_limit(bucket, window_start, count) VALUES(?, ?, 5)")
      .bind("old-bucket", oldWindow)
      .run();
    await runScheduled(env);
    const row = await env.DB.prepare("SELECT bucket FROM rate_limit WHERE bucket = ?").bind("old-bucket").first();
    expect(row).toBeNull();
  });

  it("prunes old terminal reminder deliveries", async () => {
    const env = getEnv();
    await seedDevice();
    const now = Date.now() * 1000;
    const insert = (id: string, fireAt: number, status: string) =>
      env.DB.prepare(
        `INSERT INTO email_delivery(id, workspace_id, channel, reminder_id, fire_at, recipient, content_mode, status, created_at)
         VALUES(?, 'ws-test-1', 'email', ?, ?, 'me@example.com', 'generic', ?, ?)`,
      )
        .bind(id, id, fireAt, status, now)
        .run();
    await insert("old-sent", now - 100 * 24 * 60 * 60 * 1_000_000, "sent");
    await insert("old-failed", now - 100 * 24 * 60 * 60 * 1_000_000, "failed");
    await insert("old-pending", now - 100 * 24 * 60 * 60 * 1_000_000, "pending");
    await insert("recent-sent", now - 24 * 60 * 60 * 1_000_000, "sent");

    await runScheduled(env);

    const rows = await env.DB.prepare("SELECT id FROM email_delivery ORDER BY id").all<{ id: string }>();
    expect(rows.results.map((r) => r.id)).toEqual(["old-pending", "recent-sent"]);
  });
});
