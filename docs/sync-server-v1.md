# Mallowen Sync Server v1 API Contract

Status: draft for implementation (2026-12-08). The reference relay in
internal/relay implements operations, pagination, blobs, pairing and
snapshots.

This document is the concrete wire contract for the self-hosted Mallowen relay. ADR-002 defines why sync is an operation log with client-side merging; ADR-004 defines pairing and the relay model. This contract fixes the v1 request and response shapes, so client and server can be built independently.

## 1. Scope

- One user, one workspace per server.
- The server is a relay and snapshot store, not an authority on todo semantics.
- The server assigns sequence numbers and stores operations and blobs; clients merge with HLC and field clocks.
- No accounts, passwords, email sign-in, shared workspaces or roles in v1.
- End-to-end encryption is available: paired clients encrypt op values, blobs
  and snapshots with a workspace keyring distributed during pairing. A manual
  token connection without a keyring speaks plaintext.
- TLS is required in production.
- Email reminders are an optional extension defined separately in
  `docs/email-reminders-v1.md`; a relay without SMTP configured reports
  `server_ready: false` and keeps all other v1 endpoints unchanged.

## 2. Conventions

- Base URL is configured by the user and may include a path prefix, for example https://host.example/mallowen.
- All endpoints below are relative to the base URL and start with /v1.
- JSON is UTF-8. JSON requests use Content-Type: application/json.
- Timestamps are int64 Unix microseconds in UTC.
- IDs are opaque strings. Clients must not parse them.
- HLC strings have the form wall.counter.device, as produced by internal/op.
- server_seq is an int64 assigned by the server inside one workspace. It is monotonic and never reused.
- A cursor is the newest server_seq the client has successfully applied.
- Unknown JSON fields are ignored.
- Requests may carry X-Request-Id for tracing. Responses may include it back.
- All authenticated requests use Authorization: Bearer <device token>.
- Pairing claim and complete use the pairing-specific rules in section 6.

Common headers:

    Authorization: Bearer <token>
    Content-Type: application/json
    Accept: application/json
    X-Mallowen-Seq: <snapshot sequence>
    X-Mallowen-Encrypted: 1
    X-Mallowen-Server-Version: 1
    Retry-After: <seconds>

## 3. Error format

Every non-2xx response with a body uses:

    {
      "error": "invalid_request",
      "message": "human readable explanation",
      "details": {}
    }

error is a stable machine code. message is for logs and UI. details is optional and must not be required by clients.

Codes and HTTP statuses:

    unauthorized          401  missing or invalid bearer token
    forbidden             403  valid token, but device revoked or not allowed
    not_found             404  resource or blob does not exist
    invalid_request       400  malformed JSON, bad field, bad HLC
    invalid_op            400  operation shape or value is invalid
    blob_hash_mismatch    400  uploaded bytes do not match the SHA-256
    pairing_expired       410  pairing code or pairing session expired
    pairing_conflict      409  code already claimed or pairing already completed
    sas_mismatch          409  initiator rejected the pairing
    snapshot_required     410  cursor is older than retained operations
    key_version_conflict  409  key rotation did not carry the next version
    payload_too_large     413  request or blob exceeds the configured limit
    rate_limited          429  retry after Retry-After seconds
    internal              500  unexpected server error
    unavailable           503  database or snapshot temporarily unavailable

Rate-limited responses include Retry-After.

## 4. Operation wire format

Op is the only syncable unit. It is the same content as the local op log.

    {
      "id": "01J...",
      "device_id": "device-a",
      "entity": "todo",
      "entity_id": "01J...",
      "field": "title",
      "value": "\"New title\"",
      "hlc": "1765000000000000.0.device-a",
      "created_at": 1765000000000000,
      "server_seq": 0
    }

Rules:

- id is globally unique and is the idempotency key.
- entity is one of project, todo, comment, reminder, attachment.
- field is created for a whole entity, or a concrete field update.
- value is a JSON string containing the JSON encoding of the field value. The server treats it as opaque. Example values:
    - title: "\"A title\""
    - status: "1"
    - tags: "\"work,urgent\""
    - created: "{\"ID\":\"...\",\"Title\":\"...\"}"
- With E2EE, value is a JSON object {"e2ee":"<base64url ciphertext>"}
  whose XChaCha20-Poly1305 ciphertext decrypts to the JSON field value. The
  server still only checks that value is valid JSON.
- hlc must be a syntactically valid HLC. The server does not compare HLCs; clients do.
- created_at is the client's operation time.
- server_seq is ignored on push. It is filled by the server in pull responses.

## 5. Sync endpoints

### 5.1 POST /v1/ops

Push a batch of local operations.

Request:

    {
      "ops": [ Op, ... ]
    }

Response 200:

    {
      "accepted": [
        { "id": "01J...", "seq": 101 }
      ],
      "rejected": [
        { "id": "01J...", "reason": "invalid_op" }
      ]
    }

- At most 500 operations per request.
- The server accepts or rejects each operation independently.
- If an op id already exists, its existing sequence is returned as accepted; retries are safe.
- A rejected operation is not assigned a sequence.
- The server may return an empty accepted list when every operation was rejected.
- Clients mark only accepted ids as pushed and retry rejected ones after fixing or surfacing the problem.

### 5.2 GET /v1/ops

Pull operations after a cursor.

Query:

    since=<server_seq>&limit=<1..500>

Response 200:

    {
      "ops": [ Op, ... ],
      "next": 106,
      "has_more": false
    }

- ops are ordered by server_seq ascending.
- Ops include their assigned server_seq.
- next is the highest sequence in this response, or since when no ops were returned.
- has_more is true when more ops exist after next.
- limit defaults to 500 and is capped at 500.
- An empty response is valid.
- If since is older than the stored snapshot, the covered operations were
  compacted and the response is 410 snapshot_required. The client downloads
  the snapshot and pulls again from its sequence.

### 5.3 Snapshot endpoints

A snapshot is a checkpoint a client produces so a new device can skip the
operation log. The relay stores it as opaque bytes: it never opens or
interprets the file, so it carries no todo semantics. With E2EE the client
encrypts the gzip body before upload and decrypts it after download.

PUT /v1/snapshot

    Authorization: Bearer <device token>
    Content-Type: application/octet-stream
    X-Mallowen-Seq: <sequence covered>

- Body: gzip-compressed JSON holding the projects, todos, comments,
  reminders and attachment metadata, or its E2EE ciphertext (MLE1 prefix).
  Attachment bytes are excluded; they travel through the blob endpoints.
- X-Mallowen-Seq must be positive and must not exceed the newest stored
  operation sequence, or the relay returns 409 snapshot_ahead.
- An upload older than the stored snapshot returns 409 snapshot_stale, so a
  device that has been offline cannot roll the workspace back.
- Bodies over 64 MiB return 413 payload_too_large.
- 204 on success. One snapshot is kept per workspace; the file it replaces
  is deleted.
- The operations the snapshot covers are deleted, so the snapshot is the
  only way to reach that state afterwards. Devices behind it get 410.

GET /v1/snapshot, HEAD /v1/snapshot

    Content-Type: application/octet-stream
    X-Mallowen-Seq: <sequence covered>

- 404 not_found when no snapshot exists. The client then pulls from 0.
- HEAD returns only the headers; the client uses it to decide whether its
  own snapshot is stale.
- After downloading, the client replaces its rows, sets its cursor to
  X-Mallowen-Seq, then calls GET /v1/ops with that cursor.
- A device adopts a snapshot only when it holds no local data. A device that
  already has work pushes that work instead, so two histories are not mixed.
- The client writes a snapshot after a sync when the relay has none, or when
  2,000 operations have accumulated after the stored one. A failed upload
  does not fail the sync.

### 5.4 Blob endpoints

PUT /v1/blobs/{sha256}

- Body: raw bytes, Content-Type application/octet-stream.
- sha256 is lowercase hex, 64 characters.
- Server verifies SHA-256. A mismatch returns 400 blob_hash_mismatch.
- With E2EE the path is HMAC-SHA256(key, "mallowen-blob-v1:"+plaintextSHA),
  which is also 64 lowercase hex characters, the body is ciphertext, and the
  request carries X-Mallowen-Encrypted: 1 to skip the plaintext hash check.
  Clients that rotate keys keep old blob names in their keyring and try each
  on download; retain reports the names under the current key.
- Idempotent: uploading the same bytes again returns 204.
- First successful upload returns 201.
- Maximum blob size is configured by the server; default 25 MiB. Larger bodies return 413.
- Attachment storage is capped per workspace; default 5 GiB. A new blob that
  would exceed it returns 413 quota_exceeded. Re-uploading a stored blob is
  always accepted.

GET /v1/blobs/{sha256}, HEAD /v1/blobs/{sha256}

- Returns raw bytes with Content-Type application/octet-stream; HEAD returns
  only the headers.
- Unknown hashes return 404 not_found.
- The client checks HEAD before uploading, so it does not resend bytes the
  relay already holds.
- The client caches by hash and shows a placeholder for a missing blob instead of failing the comment.

POST /v1/blobs/retain

    { "sha256": ["...", "..."] }

- Replaces the set of attachments this device still holds.
- Blobs no device lists are pruned after a grace period (7 days) together
  with their metadata.
- Revoking a device drops its set.

## 6. Pairing and devices

Pairing establishes a second device without accounts. Initiator and claimer are connected by a short-lived code. TLS is required.

### 6.1 POST /v1/pairings

Authenticated by the trusted device.

Request:

    {
      "device_name": "MacBook Pro",
      "platform": "macOS",
      "public_key": "base64url..."
    }

Response 200:

    {
      "pairing_id": "pair-...",
      "code": "7KQ4M2XA",
      "expires_at": 1765000300000000
    }

- code has 8 characters from Crockford base32, excluding 0, O, 1 and I.
- The code is stored as a hash and expires after 5 minutes.
- Creating a new pairing cancels the initiating device's earlier active
  pending/claimed/confirmed sessions, so at most one code is live per device.
- public_key, when non-empty, must be a base64url-encoded 32-byte X25519
  public key; malformed keys return 400 invalid_request. Empty is kept only
  for legacy plaintext pairings.
- The initiator shows the code and an optional QR code. The QR payload is client-defined and must not be trusted without the SAS check.

### 6.2 POST /v1/pairings/{code}/claim

No bearer token.

Request:

    {
      "device_name": "iPhone",
      "platform": "iOS",
      "public_key": "base64url..."
    }

Response 200:

    {
      "pairing_id": "pair-...",
      "initiator_public_key": "base64url...",
      "expires_at": 1765000300000000,
      "claim_token": "base64url..."
    }

- A code can be claimed once. Malformed codes return 404 not_found.
- claim_token is a random 32-byte pairing secret. The server stores only its hash.
- device_name is limited to 80 characters and platform to 40; longer values
  return 400 invalid_request.
- public_key, when non-empty, must be a base64url-encoded 32-byte X25519
  public key; malformed keys return 400 invalid_request.
- The claimer computes the 6-digit SAS client-side from the code and both public keys:
      SAS = first 6 decimal digits of HKDF-SHA256(code || sorted(initiator_pub, claimer_pub))
  The server never sees the SAS.
- Claim attempts are rate-limited per code and per IP.

### 6.3 GET /v1/pairings/{pairing_id}

Authenticated by the initiating device. Used for polling.

Response 200:

    {
      "pairing_id": "pair-...",
      "status": "pending|claimed|confirmed|completed|expired|cancelled",
      "claimer_name": "iPhone",
      "claimer_platform": "iOS",
      "claimer_public_key": "base64url...",
      "key_envelope": "sealed keyring for the claimer",
      "expires_at": 1765000300000000
    }

### 6.4 POST /v1/pairings/{pairing_id}/confirm

Authenticated by the initiating device.

Request:

    {
      "sas_ok": true,
      "key_envelope": "{...}"
    }

- sas_ok must be true. false changes the pairing to cancelled and returns sas_mismatch.
- key_envelope wraps the workspace keyring JSON to the claimer's X25519
  public key (ephemeral X25519 ECDH, HKDF-SHA256 with info
  "mallowen-envelope-v1", XChaCha20-Poly1305). It is required when the
  joining device supplied a public_key (400 invalid_request otherwise), may
  be empty only for a legacy plaintext pairing without a public key, and is
  capped at 16 KiB (400 invalid_request when larger).
- Response 204.

### 6.5 POST /v1/pairings/{pairing_id}/complete

No bearer token. Uses the pairing secret:

    Authorization: Pairing <claim_token>

Response 200:

    {
      "device_id": "device-...",
      "token": "base64url...",
      "workspace_id": "workspace-...",
      "key_envelope": "{...}"
    }

- The pairing must be confirmed and unexpired.
- The server creates the device and stores only SHA-256(token).
- The token is returned once. The client stores it in the OS keychain, never in SQLite or logs.
- A pairing can be completed once.

### 6.6 GET /v1/devices

Authenticated. Returns:

    {
      "devices": [
        {
          "id": "device-...",
          "name": "MacBook Pro",
          "platform": "macOS",
          "public_key": "base64url...",
          "created_at": 1765000000000000,
          "last_seen_at": 1765000000000000,
          "revoked_at": 0,
          "current": true
        }
      ]
    }

`current` is true only for the device that made the request.

### 6.7 DELETE /v1/devices/{device_id}

Authenticated. Revokes a device and invalidates its bearer token. Response 204.
Revoking the current device signs it out but keeps its local data.

### 6.8 PATCH /v1/devices/{device_id}

Authenticated. Renames a workspace device:

    {"name": "MacBook Pro"}

Response 204. The trimmed name must be non-empty and at most 80 characters.
Unknown device returns 404 not_found; malformed names return 400 invalid_request.

### 6.9 GET /v1/key

Authenticated. Returns the workspace key version and the sealed keyring
envelope addressed to the calling device:

    {
      "version": 1,
      "key_envelope": "{...}"
    }

A device whose keyring version is older than version opens key_envelope with
its X25519 private key and adopts the keyring on its next sync. It accepts the
new keyring only when the envelope's keyring version matches version, the
keyring still contains the device's current key, and its current key changed;
this prevents a relay or another token holder from installing a keyring of
their own. The envelope is empty for a plaintext workspace or a device that
has not received one.

### 6.10 PUT /v1/key

Authenticated. Publishes a rotated keyring envelope for every active device:

    {
      "version": 2,
      "envelopes": [
        { "device_id": "device-...", "key_envelope": "{...}" }
      ]
    }

- version must be the current version plus one; otherwise 409
  key_version_conflict.
- Every active device with a non-empty public_key must have an envelope, and
  envelopes may only name active devices; otherwise 400 invalid_request.
- Revoked devices are not required and their envelope is cleared.
- Response 204.

## 7. Server state

The server needs at least:

    workspace(id, created_at, key_version)
    device(id, workspace_id, name, platform, public_key, key_envelope,
           token_hash, created_at, last_seen_at, revoked_at)
    pairing(id, workspace_id, code_hash, initiator_device,
            claimer_public_key, claimer_name, claimer_platform,
            claim_token_hash, status, key_envelope,
            expires_at, confirmed_at, completed_at)
    op(seq INTEGER PRIMARY KEY AUTOINCREMENT, workspace_id, op_id UNIQUE,
       device_id, entity, entity_id, field, value, hlc, created_at)
    snapshot(id, workspace_id, seq, blob_path, created_at)
    blob(sha256 PRIMARY KEY, bytes, created_at)
    blob_ref(device_id, sha256, updated_at)

The server validates shape and ownership, not todo semantics. The reference
set is the only attachment knowledge it keeps, so pruning needs no operation
parsing and survives E2EE.

## 8. Ordering, idempotency and retention

- Sequence assignment and op insertion happen in one database transaction.
- op_id is unique per workspace. A repeated push returns the existing sequence.
- The server never rewrites an op.
- A snapshot upload deletes the ops it covers. A pull with an older cursor
  returns 410 snapshot_required.
- A client receiving 410 must first push its pending local ops, then download
  the snapshot, replace its local rows, set its cursor, and pull the tail. The
  pushed ops are replayed over the snapshot, so local work is not lost.
- Unreferenced attachments are pruned after the grace period; see 5.4.
- Pairing claims are limited per address and authenticated requests per
  device. Over-limit requests return 429 rate_limited with Retry-After.
- The client never pushes an op with remote=true. The server rejects such pushes as invalid_op if they arrive.

## 9. Client sync loop

`app.SyncOnce` implements the push and pull loop:

    0. If the cursor is 0 and the device holds no data, try GET /v1/snapshot
       first; when it exists, replace the rows and set the cursor.
    1. Push pending local ops in batches of 200.
       - For each accepted id, mark the op with its server sequence.
       - Stop on rejected ops or transport errors so they can be inspected.
    2. Read the local sync cursor.
    3. Pull ops with since=cursor, limit=500.
       - On 410, download the snapshot, replace the rows, set the cursor to its
         sequence and pull again. Local ops were already pushed, so the tail
         restores them.
    4. Apply each batch with field-clock LWW, then advance the cursor to next.
    5. Repeat while has_more is true.
    6. Upload missing attachments, download missing ones, then POST the
       attachment hashes this device holds.
    7. Reload the visible view once after a pull or snapshot changes data.

Error policy is the caller's, not the loop's: on 401 stop and require
re-pairing, on 410 download a snapshot and set the cursor, on 429 back off.
`app.SyncOnce` currently returns `*syncer.APIError` unchanged, so the sync
scheduler can apply that policy once it exists.

The client does not schedule sync itself in this contract; the app decides when to call the loop on launch, foreground, after a debounced write, or from the sync settings.

## 10. Compatibility with internal/syncer

This contract matches the client package:

- POST /v1/ops: PushRequest and PushResult
- GET /v1/ops: PullResult
- GET /v1/snapshot: Snapshot and X-Mallowen-Seq
- PUT/GET /v1/blobs/{sha256}: raw bytes
- Authorization: Bearer for sync and device endpoints
- GET/PUT /v1/key: WorkspaceKey and WorkspaceKeyUpdate
- APIError parses the error and message fields

The server should be implemented against this document, not against the client's internal database schema.

## 11. Open questions kept out of v1

- Hosted relay service and multi-user accounts.
- Shared workspaces, roles and invitations.
- WebDAV as a file transport or backup target.
- Server-side search and server-side conflict resolution.
- Platform push notifications; each device schedules its own reminders.

## 12. Minimum acceptance tests

- Push is idempotent across retries.
- Pull returns ops strictly ascending and reports has_more correctly.
- A new device can bootstrap from a snapshot and then pull the tail.
- Two clients editing different fields converge.
- An older HLC never overwrites a newer field.
- Revoked tokens receive 401/403 and cannot sync.
- A blob with the wrong hash is rejected.
- A pairing code expires and cannot be reused.
- A new device bootstraps from a snapshot without replaying the log, and a
device with local work does not adopt it.
