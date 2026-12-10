# Running the Mallowen sync relay

The reference implementation lives in "internal/relay" and is built from
"cmd/mallowen-sync". It implements the operations, pagination and blob parts
of "docs/sync-server-v1.md". Pairing, snapshots and rate limiting are next.

## Build and start

~~~sh
go build -o mallowen-sync ./cmd/mallowen-sync
./mallowen-sync -addr 127.0.0.1:8787 -db ./mallowen-sync.db -blobs ./blobs
~~~

On the first run the relay creates one workspace and one device, and prints
the device token once. Clients use that token as a bearer token. Keep the
database and blob directory together: they are the server's whole state.

To add another device before pairing exists:

~~~sh
./mallowen-sync -db ./mallowen-sync.db -blobs ./blobs -add-device -device-name "MacBook Pro"
~~~

This prints another token and exits without starting the server.

## Flags

| Flag | Default | Meaning |
| --- | --- | --- |
| -addr | 127.0.0.1:8787 | listen address |
| -db | mallowen-sync.db | SQLite database file |
| -blobs | blobs | attachment directory |
| -token | $MALLOWEN_SYNC_TOKEN | token for the first device; generated when empty |
| -device-name | hostname | name recorded for the first device |
| -max-blob | 26214400 | maximum attachment size in bytes (25 MiB) |
| -cert, -key | empty | serve TLS directly instead of using a proxy |
| -add-device | false | create one more device token and exit |

## TLS

Listen on loopback and put a TLS reverse proxy in front, or pass both
"-cert" and "-key". The relay warns when it listens on a non-loopback
address without TLS.

## Endpoints

- "GET /healthz" returns "ok" without authentication.
- "POST /v1/ops" and "GET /v1/ops" exchange operations.
- "PUT /v1/blobs/{sha256}" and "GET /v1/blobs/{sha256}" exchange attachments.
- "GET /v1/snapshot" currently returns 404 "not_found"; new devices replay
  operations from sequence 0.

Every "/v1" request needs "Authorization: Bearer <token>". Tokens are stored
as SHA-256 hashes; the plaintext token is only printed when a device is
created.

## Backup

Stop the relay, then copy the database file and the blob directory. The
client-side JSON export and zip backup remain the way to move a single
user's data.

## Not implemented yet

- Pairing, device listing and revoke API. Devices are added with
  "-add-device" for now; revoking needs direct database access.
- Snapshots and the 410 snapshot_required path.
- Rate limiting, request ids and E2EE.
- Client settings, token storage and scheduling; "app.SyncOnce" exists but
  the window does not call it yet.
