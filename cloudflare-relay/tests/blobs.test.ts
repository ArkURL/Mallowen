import { describe, expect, it } from "vitest";
import { BlobEncryptedHeader } from "../src/protocol";
import { authHeaders, fetchJSON, fetchRaw, getEnv, jsonRequest, seedDevice, sha256Hex } from "./helpers";

const BLOBS_URL = "http://relay.test/v1/blobs";

function putBlob(sha: string, body: Uint8Array | string, encrypted = false) {
  const headers = new Headers(authHeaders());
  if (encrypted) {
    headers.set(BlobEncryptedHeader, "1");
  }
  return fetchRaw(new Request(`${BLOBS_URL}/${sha}`, { method: "PUT", headers, body }));
}

describe("blobs", () => {
  it("uploads plaintext blob with matching hash and downloads it", async () => {
    await seedDevice();
    const data = new TextEncoder().encode("picture");
    const sha = await sha256Hex(data);

    const put = await putBlob(sha, data);
    expect(put.status).toBe(201);

    const get = await fetchRaw(new Request(`${BLOBS_URL}/${sha}`, { headers: authHeaders() }));
    expect(get.status).toBe(200);
    expect(new TextDecoder().decode(new Uint8Array(await get.arrayBuffer()))).toBe("picture");

    const head = await fetchRaw(new Request(`${BLOBS_URL}/${sha}`, { method: "HEAD", headers: authHeaders() }));
    expect(head.status).toBe(200);
    expect(head.headers.get("Content-Length")).toBe(String(data.byteLength));
  });

  it("re-uploading an existing blob is idempotent (204)", async () => {
    await seedDevice();
    const data = new TextEncoder().encode("picture");
    const sha = await sha256Hex(data);
    expect((await putBlob(sha, data)).status).toBe(201);
    expect((await putBlob(sha, data)).status).toBe(204);
  });

  it("rejects plaintext blob whose hash does not match", async () => {
    await seedDevice();
    const data = new TextEncoder().encode("picture");
    const wrong = "0".repeat(64);
    const res = await putBlob(wrong, data);
    expect(res.status).toBe(400);
    const body = (await res.json()) as any;
    expect(body.error).toBe("blob_hash_mismatch");
  });

  it("skips hash check when X-Mallowen-Encrypted is set", async () => {
    await seedDevice();
    const ciphertext = new TextEncoder().encode("encrypted-bytes");
    // The path hash is the keyed hash of the plaintext, not the ciphertext hash.
    const keyedPath = "a".repeat(64);
    const res = await putBlob(keyedPath, ciphertext, true);
    expect(res.status).toBe(201);
    const get = await fetchRaw(new Request(`${BLOBS_URL}/${keyedPath}`, { headers: authHeaders() }));
    expect(get.status).toBe(200);
  });

  it("validates blob sha format", async () => {
    await seedDevice();
    const res = await fetchRaw(new Request(`${BLOBS_URL}/not-a-sha`, { method: "GET", headers: authHeaders() }));
    expect(res.status).toBe(400);
  });

  it("returns 404 for missing blob", async () => {
    await seedDevice();
    const res = await fetchRaw(new Request(`${BLOBS_URL}/${"a".repeat(64)}`, { headers: authHeaders() }));
    expect(res.status).toBe(404);
  });

  it("enforces MAX_BLOB with 413 payload_too_large", async () => {
    const env = getEnv();
    await seedDevice();
    const small = { ...env, MAX_BLOB: "4" } as typeof env;
    const data = new TextEncoder().encode("123456789");
    const sha = await sha256Hex(data);
    const headers = new Headers(authHeaders());
    const res = await fetchRaw(new Request(`${BLOBS_URL}/${sha}`, { method: "PUT", headers, body: data }), small);
    expect(res.status).toBe(413);
    const body = (await res.json()) as any;
    expect(body.error).toBe("payload_too_large");
  });

  it("enforces BLOB_QUOTA with 413 quota_exceeded", async () => {
    const env = getEnv();
    await seedDevice();
    const limited = { ...env, BLOB_QUOTA: "8" } as typeof env;
    const first = new TextEncoder().encode("123456");
    const second = new TextEncoder().encode("abcdef");
    const sha1 = await sha256Hex(first);
    const sha2 = await sha256Hex(second);

    const headers1 = new Headers(authHeaders());
    const r1 = await fetchRaw(new Request(`${BLOBS_URL}/${sha1}`, { method: "PUT", headers: headers1, body: first }), limited);
    expect(r1.status).toBe(201);

    const headers2 = new Headers(authHeaders());
    const r2 = await fetchRaw(new Request(`${BLOBS_URL}/${sha2}`, { method: "PUT", headers: headers2, body: second }), limited);
    expect(r2.status).toBe(413);
    const body = (await r2.json()) as any;
    expect(body.error).toBe("quota_exceeded");
  });

  it("retain replaces the device's referenced blob set", async () => {
    const env = getEnv();
    const seeded = await seedDevice();
    const shas = ["a".repeat(64), "b".repeat(64)];

    const first = await fetchJSON(
      jsonRequest(`${BLOBS_URL}/retain`, { method: "POST", headers: authHeaders(), body: { sha256: shas } }),
    );
    expect(first.status).toBe(204);
    let refs = await env.DB.prepare("SELECT sha256 FROM blob_ref WHERE device_id = ? ORDER BY sha256")
      .bind(seeded.deviceID)
      .all<{ sha256: string }>();
    expect(refs.results.map((r) => r.sha256)).toEqual(shas);

    const second = await fetchJSON(
      jsonRequest(`${BLOBS_URL}/retain`, {
        method: "POST",
        headers: authHeaders(),
        body: { sha256: ["c".repeat(64)] },
      }),
    );
    expect(second.status).toBe(204);
    refs = await env.DB.prepare("SELECT sha256 FROM blob_ref WHERE device_id = ? ORDER BY sha256")
      .bind(seeded.deviceID)
      .all<{ sha256: string }>();
    expect(refs.results.map((r) => r.sha256)).toEqual(["c".repeat(64)]);
  });

  it("retain rejects invalid hashes", async () => {
    await seedDevice();
    const res = await fetchJSON(
      jsonRequest(`${BLOBS_URL}/retain`, {
        method: "POST",
        headers: authHeaders(),
        body: { sha256: ["not-a-hash"] },
      }),
    );
    expect(res.status).toBe(400);
    expect(res.body.error).toBe("invalid_request");
  });
});
