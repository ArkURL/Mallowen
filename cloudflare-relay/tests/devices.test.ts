import { describe, expect, it } from "vitest";
import { TEST_DEVICE_ID, authHeaders, fetchJSON, getEnv, jsonRequest, seedDevice } from "./helpers";

const DEVICES_URL = "http://relay.test/v1/devices";

describe("devices", () => {
  it("lists devices and marks the current one", async () => {
    await seedDevice();
    const { status, body } = await fetchJSON(new Request(DEVICES_URL, { headers: authHeaders() }));
    expect(status).toBe(200);
    expect(body.devices).toHaveLength(1);
    expect(body.devices[0].id).toBe(TEST_DEVICE_ID);
    expect(body.devices[0].current).toBe(true);
    expect(body.devices[0].name).toBe("test");
  });

  it("renames a device", async () => {
    await seedDevice();
    const patch = await fetchJSON(
      jsonRequest(`${DEVICES_URL}/${TEST_DEVICE_ID}`, {
        method: "PATCH",
        headers: authHeaders(),
        body: { name: "Work Mac" },
      }),
    );
    expect(patch.status).toBe(204);
    const { body } = await fetchJSON(new Request(DEVICES_URL, { headers: authHeaders() }));
    expect(body.devices[0].name).toBe("Work Mac");
  });

  it("rejects an empty rename", async () => {
    await seedDevice();
    const patch = await fetchJSON(
      jsonRequest(`${DEVICES_URL}/${TEST_DEVICE_ID}`, {
        method: "PATCH",
        headers: authHeaders(),
        body: { name: "   " },
      }),
    );
    expect(patch.status).toBe(400);
  });

  it("returns 404 renaming an unknown device", async () => {
    await seedDevice();
    const patch = await fetchJSON(
      jsonRequest(`${DEVICES_URL}/missing`, {
        method: "PATCH",
        headers: authHeaders(),
        body: { name: "X" },
      }),
    );
    expect(patch.status).toBe(404);
  });

  it("revokes a device, clears its blob refs, and blocks its token", async () => {
    const env = getEnv();
    await seedDevice();
    const sha = "a".repeat(64);
    await env.DB.prepare("INSERT INTO blob_ref(device_id, sha256, updated_at) VALUES(?, ?, ?)")
      .bind(TEST_DEVICE_ID, sha, Date.now() * 1000)
      .run();

    const del = await fetchJSON(new Request(`${DEVICES_URL}/${TEST_DEVICE_ID}`, { method: "DELETE", headers: authHeaders() }));
    expect(del.status).toBe(204);

    const row = await env.DB.prepare("SELECT revoked_at, key_envelope FROM device WHERE id = ?")
      .bind(TEST_DEVICE_ID)
      .first<{ revoked_at: number; key_envelope: string }>();
    expect(row!.revoked_at).toBeGreaterThan(0);
    expect(row!.key_envelope).toBe("");

    const refs = await env.DB.prepare("SELECT COUNT(*) AS n FROM blob_ref WHERE device_id = ?")
      .bind(TEST_DEVICE_ID)
      .first<{ n: number }>();
    expect(refs!.n).toBe(0);

    const blocked = await fetchJSON(new Request(DEVICES_URL, { headers: authHeaders() }));
    expect(blocked.status).toBe(403);
  });
});
