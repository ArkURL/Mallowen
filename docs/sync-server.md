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
- "POST /v1/pairings", claim, status, confirm and complete pair a device.
- "GET /v1/devices" and "DELETE /v1/devices/{id}" list and revoke devices.
- "GET /v1/snapshot" currently returns 404 "not_found"; new devices replay
  operations from sequence 0.

Every "/v1" request needs "Authorization: Bearer <token>". Tokens are stored
as SHA-256 hashes; the plaintext token is only printed when a device is
created.

## Client

Settings → Sync holds the server URL and device token. The token is kept in
the system keychain, not in the database. "Save and connect" stores both and
starts a sync; "Sync now" runs one on demand; "Disconnect" clears them after
asking. Changing to another server asks first, then rebases the local history
so the current data uploads to the new server.

Settings → Sync → Pair devices creates an 8-character code on the trusted
device, or joins with one. Both devices show a six-digit security code; the
trusted device confirms only when the numbers match, and the joining device
saves its new token to the keychain automatically.

The app syncs at launch, after saving the sync settings, after local writes
once they have been quiet for about a second, when the window gains focus,
and when the network comes back. Remote operations and sync bookkeeping do
not trigger another sync. The sidebar shows the current state; clicking it
opens the sync settings.

Attachments upload and download with the operations: a device missing a
blob asks the relay for it, and one holding it uploads it again idempotently.
A relay that no longer has a blob leaves the existing placeholder in place.

Failures retry with a growing pause (2s, 5s, 15s, then 60s). An invalid or
revoked token stops retrying until a new token is saved. Importing or
restoring data disconnects sync and records the imported rows for a fresh
upload, so two histories are not mixed.

## Backup

Stop the relay, then copy the database file and the blob directory. The
client-side JSON export and zip backup remain the way to move a single
user's data.

## Not implemented yet

- Snapshots and the 410 snapshot_required path.
- Rate limiting, request ids and E2EE.
- A device list and revoke screen in the app; the relay endpoints exist.
