import { authenticate } from "./auth";
import { RelayError, jsonResponse, methodNotAllowed, rateLimited } from "./errors";
import type {
  PairingClaim,
  PairingCompleted,
  PairingConfirm,
  PairingCreated,
  PairingJoined,
  PairingRequest,
  PairingStatus,
} from "./protocol";
import {
  PAIR_CLAIM_CODE_LIMIT,
  PAIR_CLAIM_IP_LIMIT,
  PAIR_COMPLETE_IP_LIMIT,
  checkRateLimit,
} from "./ratelimit";
import type { DeviceRow, Env, PairingRow } from "./types";
import {
  MAX_DEVICE_NAME,
  MAX_DEVICE_PLATFORM,
  MAX_JSON_BODY,
  MAX_KEY_ENVELOPE,
  PAIRING_ALPHABET,
  changesOf,
  clientIP,
  isRecord,
  nowMicros,
  pairingToken,
  randomBase64Url,
  randomBytes,
  readJson,
  runeLength,
  sha256Hex,
  validPairingCode,
  validPublicKey,
} from "./util";

const PAIRING_TTL_MICROS = 5 * 60 * 1_000_000;
const PAIRING_PRUNE_MICROS = 24 * 60 * 60 * 1_000_000;

function pairingHash(code: string): Promise<string> {
  return sha256Hex(code.trim().toUpperCase());
}

function generatePairingCode(): string {
  const raw = randomBytes(8);
  let out = "";
  for (const b of raw) {
    out += PAIRING_ALPHABET[b % PAIRING_ALPHABET.length];
  }
  return out;
}

async function createPairing(request: Request, env: Env): Promise<Response> {
  const device = await authenticate(request, env);
  const req = await readJson<PairingRequest>(request, MAX_JSON_BODY);
  if (!isRecord(req)) {
    throw new RelayError(400, "invalid_request", "invalid JSON body");
  }
  const publicKey = typeof req.public_key === "string" ? req.public_key.trim() : "";
  if (!validPublicKey(publicKey)) {
    throw new RelayError(400, "invalid_request", "public_key must be a base64url X25519 public key");
  }
  if (publicKey !== "") {
    await env.DB.prepare("UPDATE device SET public_key = ? WHERE id = ? AND workspace_id = ?")
      .bind(publicKey, device.id, device.workspace_id)
      .run();
  }
  const now = nowMicros();
  await env.DB.prepare("DELETE FROM pairing WHERE expires_at < ?")
    .bind(now - PAIRING_PRUNE_MICROS)
    .run();
  await env.DB.prepare(
    `UPDATE pairing SET status = 'cancelled'
     WHERE workspace_id = ? AND initiator_device = ? AND status IN ('pending', 'claimed', 'confirmed')`,
  )
    .bind(device.workspace_id, device.id)
    .run();

  for (let attempt = 0; attempt < 5; attempt++) {
    const code = generatePairingCode();
    const id = crypto.randomUUID();
    const expires = now + PAIRING_TTL_MICROS;
    try {
      await env.DB.prepare(
        `INSERT INTO pairing(id, workspace_id, code_hash, initiator_device, initiator_public_key, status, expires_at)
         VALUES(?, ?, ?, ?, ?, 'pending', ?)`,
      )
        .bind(id, device.workspace_id, await pairingHash(code), device.id, publicKey, expires)
        .run();
      const created: PairingCreated = { pairing_id: id, code, expires_at: expires };
      return jsonResponse(created);
    } catch {
      // code hash collision; try another code
    }
  }
  throw new Error("relay: could not allocate a pairing code");
}

async function claimPairing(request: Request, env: Env, code: string): Promise<Response> {
  if (!(await checkRateLimit(env, `claim:ip:${clientIP(request)}`, PAIR_CLAIM_IP_LIMIT.limit, PAIR_CLAIM_IP_LIMIT.window))) {
    rateLimited();
  }
  if (!(await checkRateLimit(env, `claim:code:${await pairingHash(code)}`, PAIR_CLAIM_CODE_LIMIT.limit, PAIR_CLAIM_CODE_LIMIT.window))) {
    rateLimited();
  }
  const req = await readJson<PairingClaim>(request, MAX_JSON_BODY);
  if (!isRecord(req)) {
    throw new RelayError(400, "invalid_request", "invalid JSON body");
  }
  if (!validPairingCode(code)) {
    throw new RelayError(404, "not_found", "pairing not found");
  }
  const publicKey = typeof req.public_key === "string" ? req.public_key.trim() : "";
  if (!validPublicKey(publicKey)) {
    throw new RelayError(400, "invalid_request", "public_key must be a base64url X25519 public key");
  }
  const name = (typeof req.device_name === "string" ? req.device_name.trim() : "") || "device";
  const platform = (typeof req.platform === "string" ? req.platform.trim() : "") || "unknown";
  if (runeLength(name) > MAX_DEVICE_NAME || runeLength(platform) > MAX_DEVICE_PLATFORM) {
    throw new RelayError(400, "invalid_request", "device name or platform is too long");
  }
  const pairing = await env.DB.prepare(
    `SELECT id, workspace_id, code_hash, initiator_device, initiator_public_key, claimer_name,
            claimer_platform, claimer_public_key, claim_token_hash, status, key_envelope,
            expires_at, confirmed_at, completed_at
     FROM pairing WHERE code_hash = ?`,
  )
    .bind(await pairingHash(code))
    .first<PairingRow>();
  if (!pairing) {
    throw new RelayError(404, "not_found", "pairing not found");
  }
  const now = nowMicros();
  if (pairing.expires_at <= now) {
    throw new RelayError(410, "pairing_expired", "pairing has expired");
  }
  if (pairing.status !== "pending") {
    throw new RelayError(409, "pairing_conflict", "pairing is no longer available");
  }
  const claimToken = randomBase64Url(32);
  const claimHash = await sha256Hex(claimToken);
  const res = await env.DB.prepare(
    `UPDATE pairing
     SET claimer_name = ?, claimer_platform = ?, claimer_public_key = ?, claim_token_hash = ?, status = 'claimed'
     WHERE id = ? AND status = 'pending' AND expires_at > ?`,
  )
    .bind(name, platform, publicKey, claimHash, pairing.id, now)
    .run();
  if (changesOf(res) === 0) {
    throw new RelayError(409, "pairing_conflict", "pairing is no longer available");
  }
  const joined: PairingJoined = {
    pairing_id: pairing.id,
    initiator_public_key: pairing.initiator_public_key || undefined,
    expires_at: pairing.expires_at,
    claim_token: claimToken,
  };
  return jsonResponse(joined);
}

async function loadPairingForInitiator(env: Env, device: DeviceRow, id: string): Promise<PairingRow> {
  const pairing = await env.DB.prepare(
    `SELECT id, workspace_id, code_hash, initiator_device, initiator_public_key, claimer_name,
            claimer_platform, claimer_public_key, claim_token_hash, status, key_envelope,
            expires_at, confirmed_at, completed_at
     FROM pairing WHERE id = ? AND initiator_device = ?`,
  )
    .bind(id, device.id)
    .first<PairingRow>();
  if (!pairing) {
    throw new RelayError(404, "not_found", "pairing not found");
  }
  return pairing;
}

async function pairingStatus(request: Request, env: Env, id: string): Promise<Response> {
  const device = await authenticate(request, env);
  const pairing = await loadPairingForInitiator(env, device, id);
  let status = pairing.status;
  if (pairing.expires_at <= nowMicros() && status !== "completed" && status !== "cancelled") {
    status = "expired";
  }
  const out: PairingStatus = {
    pairing_id: pairing.id,
    status,
    claimer_name: pairing.claimer_name || undefined,
    claimer_platform: pairing.claimer_platform || undefined,
    claimer_public_key: pairing.claimer_public_key || undefined,
    key_envelope: pairing.key_envelope || undefined,
    expires_at: pairing.expires_at,
  };
  return jsonResponse(out);
}

async function confirmPairing(request: Request, env: Env, id: string): Promise<Response> {
  const device = await authenticate(request, env);
  const req = await readJson<PairingConfirm>(request, MAX_JSON_BODY);
  if (!isRecord(req)) {
    throw new RelayError(400, "invalid_request", "invalid JSON body");
  }
  const pairing = await loadPairingForInitiator(env, device, id);
  const now = nowMicros();
  if (pairing.expires_at <= now) {
    throw new RelayError(410, "pairing_expired", "pairing has expired");
  }
  if (pairing.status !== "claimed") {
    throw new RelayError(409, "pairing_conflict", "pairing is no longer available");
  }
  const sasOK = req.sas_ok === true;
  if (!sasOK) {
    await env.DB.prepare("UPDATE pairing SET status = 'cancelled' WHERE id = ? AND status = 'claimed'")
      .bind(id)
      .run();
    throw new RelayError(409, "sas_mismatch", "the pairing was rejected");
  }
  const keyEnvelope = typeof req.key_envelope === "string" ? req.key_envelope : "";
  if (keyEnvelope.trim() === "" && pairing.claimer_public_key !== "") {
    throw new RelayError(400, "invalid_request", "key envelope is required");
  }
  if (keyEnvelope.length > MAX_KEY_ENVELOPE) {
    throw new RelayError(400, "invalid_request", "key envelope is too large");
  }
  const res = await env.DB.prepare(
    `UPDATE pairing SET status = 'confirmed', key_envelope = ?, confirmed_at = ?
     WHERE id = ? AND status = 'claimed' AND expires_at > ?`,
  )
    .bind(keyEnvelope, now, id, now)
    .run();
  if (changesOf(res) === 0) {
    throw new RelayError(409, "pairing_conflict", "pairing is no longer available");
  }
  return new Response(null, { status: 204 });
}

async function completePairing(request: Request, env: Env): Promise<Response> {
  if (!(await checkRateLimit(env, `complete:ip:${clientIP(request)}`, PAIR_COMPLETE_IP_LIMIT.limit, PAIR_COMPLETE_IP_LIMIT.window))) {
    rateLimited();
  }
  const token = pairingToken(request);
  if (token === "") {
    throw new RelayError(401, "unauthorized", "missing pairing token", { "WWW-Authenticate": "Pairing" });
  }
  const pairing = await env.DB.prepare(
    `SELECT id, workspace_id, code_hash, initiator_device, initiator_public_key, claimer_name,
            claimer_platform, claimer_public_key, claim_token_hash, status, key_envelope,
            expires_at, confirmed_at, completed_at
     FROM pairing WHERE claim_token_hash = ?`,
  )
    .bind(await sha256Hex(token))
    .first<PairingRow>();
  if (!pairing) {
    throw new RelayError(401, "unauthorized", "invalid pairing token", { "WWW-Authenticate": "Pairing" });
  }
  const now = nowMicros();
  if (pairing.status === "completed") {
    throw new RelayError(409, "pairing_conflict", "pairing is no longer available");
  }
  if (pairing.expires_at <= now) {
    throw new RelayError(410, "pairing_expired", "pairing has expired");
  }
  if (pairing.status !== "confirmed") {
    throw new RelayError(409, "pairing_conflict", "pairing is no longer available");
  }
  const deviceID = crypto.randomUUID();
  const deviceToken = randomBase64Url(32);
  const tokenHash = await sha256Hex(deviceToken);
  const results = await env.DB.batch([
    env.DB.prepare(
      `INSERT INTO device(id, workspace_id, name, platform, public_key, key_envelope, token_hash, created_at, last_seen_at, revoked_at)
       SELECT ?, workspace_id, ?, ?, claimer_public_key, key_envelope, ?, ?, ?, 0
       FROM pairing WHERE id = ? AND status = 'confirmed' AND expires_at > ?`,
    ).bind(
      deviceID,
      pairing.claimer_name,
      pairing.claimer_platform,
      tokenHash,
      now,
      now,
      pairing.id,
      now,
    ),
    env.DB.prepare("UPDATE pairing SET status = 'completed', completed_at = ? WHERE id = ? AND status = 'confirmed'")
      .bind(now, pairing.id),
  ]);
  if (results.length === 0 || changesOf(results[0]) === 0) {
    if (nowMicros() >= pairing.expires_at) {
      throw new RelayError(410, "pairing_expired", "pairing has expired");
    }
    throw new RelayError(409, "pairing_conflict", "pairing is no longer available");
  }
  const out: PairingCompleted = {
    device_id: deviceID,
    token: deviceToken,
    workspace_id: pairing.workspace_id,
    key_envelope: pairing.key_envelope || undefined,
  };
  return jsonResponse(out);
}

export async function handlePairings(request: Request, env: Env, rest: string): Promise<Response> {
  if (rest === "") {
    if (request.method !== "POST") {
      methodNotAllowed("POST");
    }
    return createPairing(request, env);
  }
  const parts = rest.split("/");
  if (parts.length === 2 && parts[1] === "claim") {
    if (request.method !== "POST") {
      methodNotAllowed("POST");
    }
    return claimPairing(request, env, parts[0]);
  }
  if (parts.length === 2 && parts[1] === "confirm") {
    if (request.method !== "POST") {
      methodNotAllowed("POST");
    }
    return confirmPairing(request, env, parts[0]);
  }
  if (parts.length === 2 && parts[1] === "complete") {
    if (request.method !== "POST") {
      methodNotAllowed("POST");
    }
    return completePairing(request, env);
  }
  if (parts.length === 1 && parts[0] !== "") {
    if (request.method !== "GET") {
      methodNotAllowed("GET");
    }
    return pairingStatus(request, env, parts[0]);
  }
  throw new RelayError(404, "not_found", "unknown endpoint");
}
