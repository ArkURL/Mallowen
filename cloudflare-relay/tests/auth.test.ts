import { describe, expect, it } from "vitest";
import { ensureWorkspace } from "../src/auth";
import { TEST_DEVICE_ID, TEST_DEVICE_TOKEN, authHeaders, fetchJSON, getEnv, seedDevice } from "./helpers";

describe("auth", () => {
  it("rejects missing token with 401 and WWW-Authenticate", async () => {
    await seedDevice();
    const { status, body, headers } = await fetchJSON(new Request("http://relay.test/v1/ops"));
    expect(status).toBe(401);
    expect(body.error).toBe("unauthorized");
    expect(headers.get("WWW-Authenticate")).toBe("Bearer");
  });

  it("rejects wrong token with 401", async () => {
    await seedDevice();
    const { status, body } = await fetchJSON(
      new Request("http://relay.test/v1/ops", { headers: authHeaders("wrong-token") }),
    );
    expect(status).toBe(401);
    expect(body.error).toBe("unauthorized");
  });

  it("rejects revoked device with 403", async () => {
    const env = getEnv();
    await seedDevice();
    await env.DB.prepare("UPDATE device SET revoked_at = ? WHERE id = ?")
      .bind(Date.now() * 1000, TEST_DEVICE_ID)
      .run();
    const { status, body } = await fetchJSON(
      new Request("http://relay.test/v1/ops", { headers: authHeaders(TEST_DEVICE_TOKEN) }),
    );
    expect(status).toBe(403);
    expect(body.error).toBe("forbidden");
  });

  it("updates last_seen_at on authenticated request", async () => {
    const env = getEnv();
    await seedDevice();
    const before = await env.DB.prepare("SELECT last_seen_at FROM device WHERE id = ?")
      .bind(TEST_DEVICE_ID)
      .first<{ last_seen_at: number }>();
    // Ensure the stored value is in the past so the update is observable.
    await env.DB.prepare("UPDATE device SET last_seen_at = 1 WHERE id = ?").bind(TEST_DEVICE_ID).run();
    await fetchJSON(new Request("http://relay.test/v1/ops", { headers: authHeaders(TEST_DEVICE_TOKEN) }));
    const after = await env.DB.prepare("SELECT last_seen_at FROM device WHERE id = ?")
      .bind(TEST_DEVICE_ID)
      .first<{ last_seen_at: number }>();
    expect(after!.last_seen_at).toBeGreaterThan(before!.last_seen_at);
  });

  it("ensureWorkspace creates a workspace once", async () => {
    const env = getEnv();
    await seedDevice();
    // seedDevice already created a workspace; ensureWorkspace should reuse it.
    const ws = await ensureWorkspace(env);
    expect(ws.id).toBe("ws-test-1");
    await env.DB.prepare("DELETE FROM workspace").run();
    const created = await ensureWorkspace(env);
    expect(created.id).toBeTruthy();
    const again = await ensureWorkspace(env);
    expect(again.id).toBe(created.id);
  });
});
