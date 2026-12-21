import { describe, expect, it } from "vitest";
import { TEST_DEVICE_ID, authHeaders, fetchJSON, getEnv, jsonRequest, seedDevice } from "./helpers";

const KEY_URL = "http://relay.test/v1/key";

describe("workspace key", () => {
  it("GET returns version 1 and the device envelope", async () => {
    const env = getEnv();
    await seedDevice();
    await env.DB.prepare("UPDATE device SET key_envelope = ? WHERE id = ?")
      .bind("initial-envelope", TEST_DEVICE_ID)
      .run();
    const { status, body } = await fetchJSON(new Request(KEY_URL, { headers: authHeaders() }));
    expect(status).toBe(200);
    expect(body.version).toBe(1);
    expect(body.key_envelope).toBe("initial-envelope");
  });

  it("PUT advances the key version and updates envelopes", async () => {
    const env = getEnv();
    await seedDevice();
    const res = await fetchJSON(
      jsonRequest(KEY_URL, {
        method: "PUT",
        headers: authHeaders(),
        body: {
          version: 2,
          envelopes: [{ device_id: TEST_DEVICE_ID, key_envelope: "rotated-envelope" }],
        },
      }),
    );
    expect(res.status).toBe(204);

    const ws = await env.DB.prepare("SELECT key_version FROM workspace WHERE id = ?")
      .bind("ws-test-1")
      .first<{ key_version: number }>();
    expect(ws!.key_version).toBe(2);

    const { body } = await fetchJSON(new Request(KEY_URL, { headers: authHeaders() }));
    expect(body.version).toBe(2);
    expect(body.key_envelope).toBe("rotated-envelope");
  });

  it("PUT rejects a version that is not the next one", async () => {
    await seedDevice();
    const res = await fetchJSON(
      jsonRequest(KEY_URL, {
        method: "PUT",
        headers: authHeaders(),
        body: { version: 3, envelopes: [{ device_id: TEST_DEVICE_ID, key_envelope: "env" }] },
      }),
    );
    expect(res.status).toBe(409);
    expect(res.body.error).toBe("key_version_conflict");
  });

  it("PUT requires envelopes for active devices with a public key", async () => {
    const env = getEnv();
    await seedDevice();
    // Give the device a public key so an envelope is required.
    await env.DB.prepare("UPDATE device SET public_key = ? WHERE id = ?")
      .bind("pubkey", TEST_DEVICE_ID)
      .run();
    const res = await fetchJSON(
      jsonRequest(KEY_URL, {
        method: "PUT",
        headers: authHeaders(),
        body: { version: 2, envelopes: [] },
      }),
    );
    expect(res.status).toBe(400);
    expect(res.body.error).toBe("invalid_request");
  });

  it("PUT rejects envelopes for unknown devices", async () => {
    await seedDevice();
    const res = await fetchJSON(
      jsonRequest(KEY_URL, {
        method: "PUT",
        headers: authHeaders(),
        body: {
          version: 2,
          envelopes: [
            { device_id: TEST_DEVICE_ID, key_envelope: "env" },
            { device_id: "unknown-device", key_envelope: "env" },
          ],
        },
      }),
    );
    expect(res.status).toBe(400);
    expect(res.body.error).toBe("invalid_request");
  });

  it("PUT rejects empty envelopes and invalid versions", async () => {
    await seedDevice();
    const empty = await fetchJSON(
      jsonRequest(KEY_URL, {
        method: "PUT",
        headers: authHeaders(),
        body: { version: 2, envelopes: [{ device_id: TEST_DEVICE_ID, key_envelope: "   " }] },
      }),
    );
    expect(empty.status).toBe(400);

    const badVersion = await fetchJSON(
      jsonRequest(KEY_URL, {
        method: "PUT",
        headers: authHeaders(),
        body: { version: 0, envelopes: [{ device_id: TEST_DEVICE_ID, key_envelope: "env" }] },
      }),
    );
    expect(badVersion.status).toBe(400);
  });
});
