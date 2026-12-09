# ADR-004: Device pairing and sync without accounts

Status: proposed (2026-12-04)

See `docs/sync-server-v1.md` for the concrete v1 wire contract that this
ADR's protocol is implemented against.

## Context

ADR-002 defines the local operation log, HLC ordering and field-level LWW.
What it does not define is how a second device joins. Mallowen is single-user
and local-first: there are no accounts, no email sign-in and no user directory.
The server is a self-hosted relay and snapshot store, not an authority on
todos.

A second device must be able to join by proving it is physically near an
already trusted device, without typing a password and without the server ever
becoming the source of identity.

## Decision

Pair devices with a short-lived code relayed through the sync server, then
authorize each device with its own long-lived token.

- One workspace per server. A workspace id exists so sharing can be added
  later, but v1 creates exactly one and never exposes workspace management.
- Pairing uses a 5-minute, single-use code and a QR code. The server relays
  device public keys and a wrapped key envelope, but never sees a token or,
  once E2EE is enabled, any todo content.
- Both devices show a 6-digit short authentication string (SAS) derived from
  both public keys and the pairing code. The trusted device confirms only when
  the numbers match, which stops a malicious relay from inserting its own key.
- Each device gets a random 32-byte bearer token. The device keeps it in the
  macOS Keychain; the server stores only its SHA-256 hash.
- Sync is client-driven push/pull of operations. The server assigns a
  monotonically increasing sequence per workspace; clients store a cursor and
  pull everything after it.
- v1 stores operations in plaintext on the user's own server. The pairing
  records reserve a key envelope and public keys, so end-to-end encryption can
  be switched on later without changing the pairing UX.

## Pairing protocol

Devices: A is trusted, B is joining. Server: S.

```text
A  -> S   POST /v1/pairings            {device_name, platform, public_key}
S  -> A   {pairing_id, code, expires_at}
A  shows  code + QR (mallowen://pair?url=...&code=...&name=...)

B  scans or types the code
B  -> S   POST /v1/pairings/{code}/claim   {device_name, platform, public_key}
S  -> B   {pairing_id, initiator_public_key, expires_at}
B  shows  SAS = f(code, A_pub, B_pub)

A  polls  GET /v1/pairings/{pairing_id}   (or listens on SSE)
S  -> A   {status: claimed, claimer_name, platform, public_key}
A  shows  claimer_name + SAS, user confirms

A  -> S   POST /v1/pairings/{pairing_id}/confirm   {sas_ok: true, key_envelope}
S  -> B   (on next poll) {status: confirmed, key_envelope}

B  -> S   POST /v1/pairings/{pairing_id}/complete
S  -> B   {device_id, token, workspace_id}
```

Details:

- Code: 8 characters from Crockford base32 without `0 O 1 I`, about 40 bits.
  Stored as a hash, expires after 5 minutes, single use.
- Claim rate limit: 5 attempts per code per minute, 20 per IP per minute; a
  code locks after 10 failed claims.
- SAS: six digits from `HKDF-SHA256(code || sorted(A_pub, B_pub))`. The server
  cannot make both screens agree without knowing both private keys.
- `key_envelope` is empty in v1. In E2EE it is the workspace key wrapped to
  B's X25519 public key (ephemeral X25519 + HKDF + XChaCha20-Poly1305).
- A revoked device cannot claim or complete a pairing.
- A pairing is visible in the trusted device's UI only while it is pending.

## Device identity and tokens

```text
device(id, workspace_id, name, platform, public_key, token_hash,
       created_at, last_seen_at, revoked_at)
```

- Token: 32 random bytes, base64url, sent as `Authorization: Bearer ...`.
- The server compares SHA-256(token); a stolen database does not yield tokens.
- The client stores the token in the Keychain, never in SQLite or logs.
- `last_seen_at` updates on every authenticated request, at most once a minute.
- Revoking a device deletes its token. Later, E2EE revocation also rotates the
  workspace key and re-wraps it for the remaining devices.

## Sync protocol

The server orders delivery, not edits. Conflicts are decided by the client
with the HLC and the field clock from ADR-002.

```text
POST /v1/ops        {ops: [{id, entity, entity_id, field, value, hlc, created_at}]}
                    -> {accepted: [seq...], rejected: [...]}
GET  /v1/ops?since=<seq>&limit=500
                    -> {ops: [{seq, device_id, ...}], next: <seq>, has_more}
GET  /v1/snapshot   -> SQLite file + snapshot seq
PUT  /v1/blobs/{sha256}
GET  /v1/blobs/{sha256}
```

Push:

- Client sends every local op whose `server_seq` is 0, oldest first, in
  batches of 200.
- `op.id` is the idempotency key; the server inserts with
  `ON CONFLICT DO NOTHING` and returns the sequence it already had.
- On success the client writes `server_seq` locally. Retries are safe.
- Ops received from the server are stored with `remote = 1` and are never
  pushed back.

Pull:

- Client reads `cursor` from meta, requests ops after it, applies each to
  SQLite in one transaction, then advances the cursor.
- Apply rule: compare the incoming HLC with `field_clock` for
  (entity, entity_id, field); write only when the incoming value is newer.
- After a batch, rebuild the visible view once, not per op.
- Loop until `has_more` is false. Sync runs on launch, on foreground, after a
  local write (debounced 1s), and when the network returns.

Bootstrap:

- A new device first calls `GET /v1/snapshot`, opens the returned SQLite file,
  sets `cursor` to its seq, then pulls ops after it.
- The server creates a snapshot after every 5,000 ops and once a day when
  idle, using a checkpoint + file copy, not `VACUUM INTO` (the SQLite plugin
  rejects it).
- If no snapshot exists, the client replays ops from 0.

## Conflict rules

- Field-level LWW with HLC, ties broken by device id.
- Delete is a `deleted_at` field. A tombstone wins over edits to other fields;
  a later edit does not resurrect a deleted todo. Restore is an explicit op.
- Comments are append-only; edits are LWW. Attachments are immutable and
  content-addressed, so they never conflict.
- A todo whose parent is deleted is reparented to the nearest live ancestor or
  the project root, as ADR-002 says.

## Attachments and reminders

- The comment op references `mallowen://attachment/<id>`; the attachment row
  syncs like any other entity. The blob uploads after its metadata op.
- Receivers download a blob on first render and cache it under the existing
  content-addressed directory. A missing blob shows a placeholder, not an
  error.
- Reminder rows sync. Each device schedules its own local notifications from
  the synced rows; the server never sends push notifications.

## Server data model

```sql
workspace(id, created_at)
device(id, workspace_id, name, platform, public_key, token_hash,
       created_at, last_seen_at, revoked_at)
pairing(id, workspace_id, code_hash, initiator_device, claimer_public_key,
        claimer_name, claimer_platform, status, key_envelope,
        expires_at, confirmed_at, completed_at)
op(seq INTEGER PRIMARY KEY AUTOINCREMENT, workspace_id, op_id UNIQUE,
   device_id, entity, entity_id, field, value, hlc, created_at)
snapshot(id, workspace_id, seq, blob_sha256, created_at)
blob(sha256 PRIMARY KEY, bytes, created_at)
```

The server never needs a domain model. It validates shape and ownership, not
todo semantics.

## UI

- Settings → Sync: server URL, status, "Pair a device" (code, QR, countdown),
  "Enter a code", and the device list with last seen and revoke.
- Sidebar footer: "Saved on this Mac" / "Synced 2 min ago" / "Offline, N to push".
- Pairing screens show the device name, platform and the 6-digit SAS before
  anything is confirmed.
- Revoking the last other device is allowed; revoking the current device signs
  it out and leaves its local data intact.

## Non-goals

- No accounts, passwords, OAuth, email verification or user profiles.
- No shared workspaces, roles or multi-user collaboration in v1.
- No server-side search or server-side conflict resolution.
- No web client.
- No key escrow: with E2EE, losing every paired device loses the data unless
  the user exported a key.

## Phases

1. Pairing, tokens, device list. No data sync yet.
2. Push/pull, cursor, snapshot bootstrap, convergence tests.
3. Attachment upload and download.
4. E2EE key envelope, encrypted ops and blobs, key rotation on revoke.
5. Background sync, sync status UI, export/import fallback.

## Consequences

- A second device joins by proximity and a 6-digit check, with no account.
- The server stays a relay; deleting it loses no local data.
- Two devices can edit offline and converge deterministically.
- Pairing is the only place where identity is established, so it must be
  small, auditable and well tested.
- Plaintext on the user's own server is acceptable for v1; E2EE remains an
  additive layer, not a rewrite.
