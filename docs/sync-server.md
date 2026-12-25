# Running the Mallowen sync relay

The reference implementation lives in "internal/relay" and is built from
"cmd/mallowen-sync". It implements the operations, pagination, blob, pairing
and snapshot parts of "docs/sync-server-v1.md" and runs from one binary plus
its SQLite shared library.

## Build and start

~~~sh
go build -o mallowen-sync ./cmd/mallowen-sync
./mallowen-sync -addr 127.0.0.1:8787 -db ./mallowen-sync.db -blobs ./blobs
~~~

"-max-blob" caps one attachment (default 25 MiB) and "-blob-quota" caps the
whole workspace (default 5 GiB, 0 for no cap).

The relay loads MyGo's SQLite module, a shared library named
"libSqlitecore.so". The Docker image and the systemd unit below install it
beside the binary; a manual build needs it there too, or the environment
variable "MYGO_NATIVE_SQLITECORE" pointing at it.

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
| -blob-quota | 5368709120 | attachment storage cap in bytes; 0 means unlimited |
| -cert, -key | empty | serve TLS directly instead of using a proxy |
| -add-device | false | create one more device token and exit |
| -backup | empty | write one backup archive and exit |
| -restore | empty | restore an archive and exit; stop the relay first |
| -force | false | replace existing data when restoring |
| -backup-dir | empty | write automatic backups here; empty disables them |
| -backup-every | 24h | interval between automatic backups |
| -backup-keep | 7 | automatic backups to keep |
| -email-provider | $MALLOWEN_EMAIL_PROVIDER | email sender: `auto` (default), `smtp` or `resend` |
| -email-smtp-host | $MALLOWEN_EMAIL_SMTP_HOST | SMTP host for email reminders; empty disables email |
| -email-smtp-port | 587 | SMTP port |
| -email-smtp-user | $MALLOWEN_EMAIL_SMTP_USER | SMTP username |
| -email-smtp-pass | $MALLOWEN_EMAIL_SMTP_PASSWORD | SMTP password (prefer the environment variable) |
| -email-from | $MALLOWEN_EMAIL_FROM | From address, for example `Mallowen <reminders@example.com>` |
| -email-smtp-tls | starttls | SMTP TLS mode: `starttls`, `tls` (port 465) or `none` |
| -email-resend-key | $MALLOWEN_RESEND_API_KEY (fallback $RESEND_API_KEY) | Resend API key (prefer the environment variable) |
| -email-resend-base-url | $MALLOWEN_EMAIL_RESEND_BASE_URL | Resend API base URL; empty uses `https://api.resend.com` |
| -wxpusher | $MALLOWEN_WXPUSHER | enable the WxPusher reminder channel (default `true`) |
| -wxpusher-base-url | $MALLOWEN_WXPUSHER_BASE_URL | WxPusher API base URL; empty uses `https://wxpusher.zjiecode.com` |
| -admin-token | $MALLOWEN_ADMIN_TOKEN | token for the optional `/admin` operations panel; empty disables it |

## Admin panel

Set `MALLOWEN_ADMIN_TOKEN` (or `-admin-token`) to enable a lightweight
single-page operations panel at `/admin`. When the token is empty, `/admin`
returns 404 and nothing is exposed. The panel is embedded in the relay
binary with no frontend build chain and no external assets.

The panel shows server health and metrics, sync/storage counts, backup
status with a "Backup now" button, email and WxPusher reminder status with a
"Send test email" button and recent delivery records (with a channel column),
and the device list with a revoke action. It never shows todo content,
attachment bytes, device tokens, SMTP passwords, SPT tokens or the admin
token.

Security:

- Login is a POST form that exchanges the admin token for an HttpOnly,
  SameSite=Strict session cookie; the token is never put in a URL or log.
- Login attempts are rate limited per client address.
- Every mutating request requires the session's `X-Admin-CSRF` token.
- The panel sends a strict Content-Security-Policy and is meant to be used
  over loopback or behind a TLS reverse proxy.
- Sessions live in memory for 12 hours and are cleared on relay restart.

## Email and WxPusher reminders

Reminders are optional. Without an email provider configured, the email
channel reports `server_ready: false` and clients keep its switch disabled.
The full API is in `docs/email-reminders-v1.md`.

The relay stores a workspace email config, WxPusher config, verified
recipient, future reminder schedule and delivery log in SQLite (schema
version 4). A single background worker polls every 15 seconds, claims due
deliveries atomically, sends through the delivery's channel and retries
transient failures with backoff (at most five attempts). Permanent provider
errors (for example an invalid recipient) fail the delivery immediately.
Reminder times are computed by the client; the relay only sends at `fire_at`
and deduplicates on `(workspace_id, reminder_id, fire_at, channel)`. Each
email reminder send carries the delivery ID as an idempotency key so provider
retries do not duplicate mail.

Each reminder can be delivered to every enabled channel, and each channel has
its own content mode. Two content modes exist: `generic` (default) sends no
task content and the relay never stores titles or notes; `full` opts in to
sending the title, note and project in plaintext for that channel. Email and
WxPusher credentials stay in the server or workspace config and are never
exposed through the API (WxPusher responses only return `spt_configured` and
a short hint).

### Providers

`-email-provider` selects the email sender. In `auto` mode (default) the relay
chooses Resend when an API key is set and either no SMTP host is configured or
the SMTP host is `smtp.resend.com`; otherwise it uses SMTP. Set `smtp` or
`resend` explicitly to override.

Resend uses the HTTP API (`POST /emails`) and needs no SMTP credentials:

~~~sh
MALLOWEN_RESEND_API_KEY=re_xxx \
MALLOWEN_EMAIL_FROM='Mallowen <reminders@example.com>' \
mallowen-sync -addr 127.0.0.1:8787
~~~

WxPusher is enabled by default (`-wxpusher=false` or
`MALLOWEN_WXPUSHER=false` disables the channel). Users configure their SPT
token in the desktop app's Notifications settings; the relay calls the
simple-push API (`POST /api/send/message/simple-push`). The sender layer also
reserves standard appToken mode (`WxPusherSenderConfig.Mode = "app"`) for
later use; it is not exposed in the workspace API yet.

For Docker Compose set `MALLOWEN_EMAIL_PROVIDER`, `MALLOWEN_EMAIL_SMTP_HOST`,
`MALLOWEN_EMAIL_SMTP_PORT`, `MALLOWEN_EMAIL_SMTP_USER`,
`MALLOWEN_EMAIL_SMTP_PASSWORD`, `MALLOWEN_EMAIL_SMTP_TLS`,
`MALLOWEN_EMAIL_FROM`, `MALLOWEN_RESEND_API_KEY`,
`MALLOWEN_EMAIL_RESEND_BASE_URL`, `MALLOWEN_WXPUSHER` and
`MALLOWEN_WXPUSHER_BASE_URL` in the environment.

## TLS

Listen on loopback and put a TLS reverse proxy in front, or pass both
"-cert" and "-key". The relay warns when it listens on a non-loopback
address without TLS.

## Docker

~~~sh
docker compose up -d
~~~

The image builds the relay, ships the SQLite library beside it, and keeps the
database, attachments and backups on the "mallowen-sync" volume. It listens on
0.0.0.0:8787 inside the container, published on loopback only; put a TLS
proxy in front before pairing devices over the network. Set
MALLOWEN_SYNC_TOKEN to choose the first device token, or leave it empty and
read the generated token from "docker compose logs sync".

Without compose:

~~~sh
docker build -t mallowen-sync .
docker run -d --name mallowen-sync -p 127.0.0.1:8787:8787 -v mallowen-sync:/data mallowen-sync
~~~

## Run as a service

Put the binary at /usr/local/bin/mallowen-sync and the SQLite library at
/usr/local/lib/mallowen-sync/libSqlitecore.so, then install
"deploy/mallowen-sync.service":

~~~sh
sudo useradd --system --home /var/lib/mallowen-sync --shell /usr/sbin/nologin mallowen
sudo install -d -o mallowen -g mallowen /var/lib/mallowen-sync
sudo install -m 0755 mallowen-sync /usr/local/bin/
sudo install -d /usr/local/lib/mallowen-sync
sudo install -m 0644 libSqlitecore.so /usr/local/lib/mallowen-sync/
sudo install -m 0644 deploy/mallowen-sync.service /etc/systemd/system/
sudo systemctl daemon-reload
sudo systemctl enable --now mallowen-sync
journalctl -u mallowen-sync -f
~~~

The first start prints the device token to the journal. The unit keeps state
under /var/lib/mallowen-sync, listens on loopback, restarts on failure, and
runs with a read-only system apart from that directory.

## Reverse proxy

"deploy/Caddyfile" and "deploy/nginx.conf" are starting points. Both terminate
TLS and proxy to 127.0.0.1:8787; the nginx example raises
client_max_body_size so attachments fit. Devices enter the public https://
address as the sync server.

## Endpoints

- "GET /healthz" returns "ok" without authentication.
- "GET /metrics" returns process-local Prometheus text counters (requests,
  5xx errors, in-flight requests, ops pushed/pulled, blobs uploaded/downloaded,
  uptime, emails sent/failed) without authentication.
- Every response carries "X-Request-Id"; a client-supplied one is echoed when
  short and printable, otherwise the relay generates one. Access and error
  logs are JSON lines with request_id, method, path, status, duration_ms,
  bytes, and device_id/error when present. Pairing codes and session ids in
  paths are redacted to "{code}" / "{id}" in logs.
- "POST /v1/ops" and "GET /v1/ops" exchange operations. With E2EE the field
  values are sealed JSON wrappers; the relay never sees plaintext content.
- "PUT /v1/blobs/{sha256}" and "GET /v1/blobs/{sha256}" exchange attachments.
  With E2EE the path is a keyed hash and the body is ciphertext, marked with
  X-Mallowen-Encrypted: 1 so the relay skips the plaintext hash check.
- "GET /v1/key" returns the device's sealed keyring envelope and
  "PUT /v1/key" publishes a rotated keyring for every active device.
- "POST /v1/pairings", claim, status, confirm and complete pair a device.
- "GET /v1/devices" lists devices (with "current": true on the caller's own
  device and its public_key), "PATCH /v1/devices/{id}" renames one, and
  "DELETE /v1/devices/{id}" revokes one.
- The trusted device shows the pairing code with a QR code encoding
  "mallowen://pair?url=...&code=...&name=...".
- "HEAD /v1/blobs/{sha256}" lets a client skip an upload it already made, and
  "POST /v1/blobs/retain" records which attachments a device still holds so
  unreferenced blobs can be pruned after seven days.
- Rate limits: pairing claims are limited per address and per code, pairing
  completion polls use a separate address limit, and authenticated
  requests per device. Over-limit calls return 429 rate_limited.
- "GET/PUT /v1/email/config", "POST /v1/email/verify" and
  "/v1/email/verify/confirm" configure and verify the reminder recipient;
  "GET/PUT /v1/email/reminders", "GET /v1/email/deliveries" and
  "POST /v1/email/test" manage the schedule, delivery log and test emails.
- "PUT /v1/snapshot" stores a snapshot a client produced; "GET" and "HEAD"
  serve it with the sequence it covers. The relay never opens the file, so it
  holds no todo semantics and stores E2EE ciphertext unchanged. A new device
  downloads the snapshot, sets its cursor to that sequence, and pulls the tail
  instead of replaying the whole log. Uploading a snapshot deletes the
  operations it covers; a device whose cursor is older receives 410
  snapshot_required, pushes its pending work, adopts the snapshot and pulls
  the rest, so local edits survive.

Every "/v1" request needs "Authorization: Bearer <token>". Tokens are stored
as SHA-256 hashes; the plaintext token is only printed when a device is
created.

## Client

See "docs/sync-guide.md" for the bilingual client and server setup guide.

Settings → Sync opens on the current state. When connected it shows the server
and last sync, with "Sync now" and "Disconnect"; when it is off it offers
onboarding steps, pairing and manual setup instead. The server URL and device
token live behind "Connect manually", and the token is kept in the system
keychain, not in the database. Changing to another server asks first, then
rebases the local history so the current data uploads to the new server.

Settings → Sync → Pair devices creates an 8-character code on the trusted
device, or joins with one. Both devices show a six-digit security code; the
trusted device confirms only when the numbers match, and the joining device
saves its new token to the keychain automatically. Pairing also transfers the
workspace keyring: the trusted device seals it to the joining device's X25519
public key and the joining device opens it after completing the pairing, so
ops, attachments and snapshots travel encrypted from then on. The keyring and
the device's X25519 private key live in the keychain, never in SQLite.

Each device used to create its own Inbox before pairing. After the first
sync the extra Inbox projects are merged into the oldest one on every device,
with their tasks moved there.

A device with no local data downloads the relay's snapshot on its first
sync, which skips replaying the operation log; a device that already has work
pushes it instead. Afterwards the client refreshes the snapshot when the
relay has none, or once 2,000 operations have piled up after it.

The sync settings also list the paired devices and revoke them. Revoking
another device rotates the workspace keyring: the revoking device mints a new
current key, keeps older keys in the ring so existing ciphertext stays
readable, and publishes fresh envelopes for the remaining devices through
PUT /v1/key. Each device adopts a newer envelope on its next sync. Revoking
the current device signs this Mac out; the local data stays.

The app syncs at launch, after saving the sync settings, after local writes
once they have been quiet for about a second, when the window gains focus,
and when the network comes back. Remote operations and sync bookkeeping do
not trigger another sync. The sidebar shows the current state; clicking it
opens the sync settings.

Attachments upload and download with the operations: a device asks the relay
before uploading, downloads the blobs it lacks, and posts the hashes it still
holds so unused ones can be pruned. A relay that no longer has a blob leaves
the existing placeholder in place.

Failures retry with a growing pause (2s, 5s, 15s, then 60s). An invalid or
revoked token stops retrying, is removed from the keychain, and the sidebar
asks for pairing again.

Importing or restoring data disconnects sync and records the imported rows for
a fresh upload, so two histories are not mixed.

## Backup and restore

The database and attachments are one unit, so an archive holds both. A
one-off backup works while the relay runs:

~~~sh
mallowen-sync -db /var/lib/mallowen-sync/relay.db \
  -blobs /var/lib/mallowen-sync/blobs \
  -backup /var/lib/mallowen-sync/$(date +%F).zip
~~~

Automatic backups are enabled with "-backup-dir". The relay writes one at
start and then every "-backup-every" (default 24h), keeping the newest
"-backup-keep" (default 7):

~~~sh
mallowen-sync ... -backup-dir /var/lib/mallowen-sync/backups
~~~

An archive holds "manifest.json", the SQLite database, and "blobs/". It is
written beside its destination and renamed when complete. Restoring replaces
the database and the blob directory, so stop the relay first; "-restore"
refuses to touch existing data unless "-force" is given:

~~~sh
systemctl stop mallowen-sync
mallowen-sync -db /var/lib/mallowen-sync/relay.db \
  -blobs /var/lib/mallowen-sync/blobs \
  -restore /var/lib/mallowen-sync/backups/mallowen-sync-20260101T000000Z.zip -force
systemctl start mallowen-sync
~~~

A restore validates the manifest and opens the archive's database read-only
before replacing anything. The client-side JSON export and zip backup still
move a single user's data between apps.

## Not implemented yet

- Shared workspaces, roles and invitations.
- WebDAV as a file transport or backup target.