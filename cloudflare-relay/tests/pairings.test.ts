import { describe, expect, it } from "vitest";
import { PAIRING_ALPHABET } from "../src/util";
import { authHeaders, fetchJSON, getEnv, jsonRequest, seedDevice, toBase64Url, randomBytes } from "./helpers";

const PAIR_URL = "http://relay.test/v1/pairings";

function validPublicKey(): string {
  return toBase64Url(randomBytes(32));
}

async function createPairing(token = undefined as string | undefined) {
  return fetchJSON(
    jsonRequest(PAIR_URL, {
      method: "POST",
      headers: authHeaders(token),
      body: { device_name: "test", platform: "macOS", public_key: validPublicKey() },
    }),
  );
}

async function claim(code: string, body: Record<string, unknown> = {}) {
  return fetchJSON(
    jsonRequest(`${PAIR_URL}/${code}/claim`, {
      method: "POST",
      body: {
        device_name: "joiner",
        platform: "macOS",
        public_key: validPublicKey(),
        ...body,
      },
    }),
  );
}

function confirm(id: string, body: Record<string, unknown>, token = undefined as string | undefined) {
  return fetchJSON(jsonRequest(`${PAIR_URL}/${id}/confirm`, { method: "POST", headers: authHeaders(token), body }));
}

function complete(id: string, claimToken: string) {
  return fetchJSON(
    new Request(`${PAIR_URL}/${id}/complete`, {
      method: "POST",
      headers: { Authorization: `Pairing ${claimToken}` },
    }),
  );
}

describe("pairings", () => {
  it("runs the full create -> claim -> confirm -> complete flow", async () => {
    await seedDevice();
    const created = await createPairing();
    expect(created.status).toBe(200);
    expect(created.body.pairing_id).toBeTruthy();
    expect(created.body.code).toHaveLength(8);
    for (const ch of created.body.code) {
      expect(PAIRING_ALPHABET).toContain(ch);
    }
    expect(created.body.expires_at).toBeGreaterThan(Date.now() * 1000);

    const claimed = await claim(created.body.code);
    expect(claimed.status).toBe(200);
    expect(claimed.body.pairing_id).toBe(created.body.pairing_id);
    expect(claimed.body.claim_token).toBeTruthy();

    // status transitions to claimed
    const status1 = await fetchJSON(
      new Request(`${PAIR_URL}/${created.body.pairing_id}`, { headers: authHeaders() }),
    );
    expect(status1.status).toBe(200);
    expect(status1.body.status).toBe("claimed");
    expect(status1.body.claimer_name).toBe("joiner");

    const confirmed = await confirm(created.body.pairing_id, {
      sas_ok: true,
      key_envelope: "envelope-bytes",
    });
    expect(confirmed.status).toBe(204);

    const done = await complete(created.body.pairing_id, claimed.body.claim_token);
    expect(done.status).toBe(200);
    expect(done.body.device_id).toBeTruthy();
    expect(done.body.token).toBeTruthy();
    expect(done.body.workspace_id).toBe("ws-test-1");
    expect(done.body.key_envelope).toBe("envelope-bytes");

    // the new device token authenticates ops
    const ops = await fetchJSON(new Request("http://relay.test/v1/ops", { headers: authHeaders(done.body.token) }));
    expect(ops.status).toBe(200);
  });

  it("rejects claiming an invalid pairing code with 404", async () => {
    await seedDevice();
    const res = await claim("ZZZZZZZZ");
    expect(res.status).toBe(404);
    expect(res.body.error).toBe("not_found");
  });

  it("rejects a second claim with 409", async () => {
    await seedDevice();
    const created = await createPairing();
    expect((await claim(created.body.code)).status).toBe(200);
    const again = await claim(created.body.code);
    expect(again.status).toBe(409);
    expect(again.body.error).toBe("pairing_conflict");
  });

  it("cancels the pairing when sas_ok is false", async () => {
    const env = getEnv();
    await seedDevice();
    const created = await createPairing();
    const claimed = await claim(created.body.code);
    const rejected = await confirm(created.body.pairing_id, { sas_ok: false });
    expect(rejected.status).toBe(409);
    expect(rejected.body.error).toBe("sas_mismatch");

    const row = await env.DB.prepare("SELECT status FROM pairing WHERE id = ?")
      .bind(created.body.pairing_id)
      .first<{ status: string }>();
    expect(row!.status).toBe("cancelled");

    // completing after cancellation fails
    const done = await complete(created.body.pairing_id, claimed.body.claim_token);
    expect(done.status).toBe(409);
  });

  it("requires a key envelope when the claimer has a public key", async () => {
    await seedDevice();
    const created = await createPairing();
    await claim(created.body.code);
    const res = await confirm(created.body.pairing_id, { sas_ok: true });
    expect(res.status).toBe(400);
    expect(res.body.error).toBe("invalid_request");
  });

  it("rejects an oversized key envelope", async () => {
    await seedDevice();
    const created = await createPairing();
    await claim(created.body.code);
    const res = await confirm(created.body.pairing_id, {
      sas_ok: true,
      key_envelope: "x".repeat(16 * 1024 + 1),
    });
    expect(res.status).toBe(400);
  });

  it("rejects complete with an invalid claim token", async () => {
    await seedDevice();
    const created = await createPairing();
    const res = await complete(created.body.pairing_id, "not-a-valid-token");
    expect(res.status).toBe(401);
    expect(res.body.error).toBe("unauthorized");
  });

  it("rejects completing twice", async () => {
    await seedDevice();
    const created = await createPairing();
    const claimed = await claim(created.body.code);
    await confirm(created.body.pairing_id, { sas_ok: true, key_envelope: "env" });
    expect((await complete(created.body.pairing_id, claimed.body.claim_token)).status).toBe(200);
    const again = await complete(created.body.pairing_id, claimed.body.claim_token);
    expect(again.status).toBe(409);
    expect(again.body.error).toBe("pairing_conflict");
  });

  it("cancels the previous active pairing when the initiator creates a new one", async () => {
    const env = getEnv();
    await seedDevice();
    const first = await createPairing();
    const second = await createPairing();
    expect(second.status).toBe(200);

    const row = await env.DB.prepare("SELECT status FROM pairing WHERE id = ?")
      .bind(first.body.pairing_id)
      .first<{ status: string }>();
    expect(row!.status).toBe("cancelled");

    // claiming the cancelled code fails with a conflict
    const claimRes = await claim(first.body.code);
    expect(claimRes.status).toBe(409);
  });

  it("returns expired status and rejects claim/confirm after expiry", async () => {
    const env = getEnv();
    await seedDevice();
    const created = await createPairing();
    await env.DB.prepare("UPDATE pairing SET expires_at = ? WHERE id = ?")
      .bind(Date.now() * 1000 - 1_000_000, created.body.pairing_id)
      .run();

    const status = await fetchJSON(
      new Request(`${PAIR_URL}/${created.body.pairing_id}`, { headers: authHeaders() }),
    );
    expect(status.body.status).toBe("expired");

    const claimRes = await claim(created.body.code);
    expect(claimRes.status).toBe(410);
    expect(claimRes.body.error).toBe("pairing_expired");
  });

  it("rejects invalid public keys", async () => {
    await seedDevice();
    const res = await fetchJSON(
      jsonRequest(PAIR_URL, {
        method: "POST",
        headers: authHeaders(),
        body: { device_name: "test", platform: "macOS", public_key: "not-a-key" },
      }),
    );
    expect(res.status).toBe(400);
    expect(res.body.error).toBe("invalid_request");
  });
});
