# Mallowen Cloudflare Relay

A serverless implementation of the Mallowen v1 sync protocol on Cloudflare
Workers + D1 + R2. The macOS app connects to it unchanged: point the sync
server URL at your Worker and use the same manual token or device pairing
flow. End-to-end encryption, snapshots, attachments, device pairing, key
rotation, blob GC and reminder delivery (Resend email + WxPusher) are
supported.

Design decisions and protocol mapping are in
[`docs/cloudflare-relay.md`](../docs/cloudflare-relay.md).

## Requirements

- Node.js 20+ and npm
- A Cloudflare account with Workers, D1 and R2 enabled
- Wrangler (installed locally through `npm install`)

## Local development

```sh
cd cloudflare-relay
npm install
npm run typecheck
npm test
```

`scripts/local-integration.sh` starts a temporary `wrangler dev` with isolated
D1/R2 state and runs the Go client integration test against it:

```sh
cloudflare-relay/scripts/local-integration.sh
```

## Deploy

1. Create the D1 database and R2 bucket:

```sh
cd cloudflare-relay
npx wrangler d1 create mallowen-sync
npx wrangler r2 bucket create mallowen-sync-blobs
```

2. Put the returned `database_id` into `wrangler.toml` (replace the
   placeholder value). Adjust `[vars]` if needed:

| Variable | Default | Purpose |
|---|---|---|
| `MAX_BLOB` | `26214400` | maximum attachment size in bytes (25 MiB) |
| `BLOB_QUOTA` | `5368709120` | attachment storage cap in bytes; `0` means unlimited |
| `MAX_SNAPSHOT` | `67108864` | maximum snapshot body in bytes |
| `BACKUP_PREFIX` | empty | optional R2 prefix for scheduled D1 NDJSON exports |

3. Apply the D1 migrations:

```sh
npx wrangler d1 migrations apply mallowen-sync --remote
```

4. Create the workspace and first device token. The plaintext token is
   printed once and only its SHA-256 hash is stored:

```sh
node scripts/add-device.mjs --remote --name "MacBook Pro" --platform macos
```

Use `--db NAME` if your database is not named `mallowen-sync`, and
`--token TOKEN` to choose a token yourself (otherwise one is generated).

5. Deploy the Worker:

```sh
npx wrangler deploy
```

Bind a custom domain (for example `sync.example.com`) in the Cloudflare
dashboard or via `routes` in `wrangler.toml`.

6. In Mallowen, open Settings → Sync, set the server URL to your Worker URL
   and paste the device token. Generate a pairing code on the first device to
   add more devices.

7. Smoke test:

```sh
curl https://sync.example.com/healthz
```

Then use "Sync now" in the app and confirm a second device pulls the data.

## Reminder channels

Email reminders (via the Resend HTTP API) and WxPusher pushes are available
through the same `/v1/email/*` and `/v1/wxpusher/*` endpoints the desktop app
uses against the Go relay. Configure them in the app under Settings →
Notifications; the relay stores the workspace config and schedules deliveries.

Email requires a Resend API key and a verified sender address. Workers cannot
open raw SMTP connections, so SMTP is not supported here:

```sh
npx wrangler secret put RESEND_API_KEY
```

Then set the sender in `wrangler.toml` (or as a secret):

```toml
[vars]
EMAIL_PROVIDER = "resend" # "auto" also picks Resend when the key is set
EMAIL_FROM = "Mallowen <reminders@example.com>"
WXPUSHER = "true"         # default true; set "false" to disable WxPusher
```

Optional overrides: `RESEND_BASE_URL` (default `https://api.resend.com`) and
`WXPUSHER_BASE_URL` (default `https://wxpusher.zjiecode.com`). The
`MALLOWEN_*` aliases (`MALLOWEN_RESEND_API_KEY`, `MALLOWEN_EMAIL_FROM`, etc.)
are accepted too.

Delivery notes:

- `wrangler.toml` runs two cron triggers: `* * * * *` processes due reminder
  deliveries (up to 10 per tick to stay inside Workers subrequest limits) and
  `17 * * * *` performs maintenance, backup export and another delivery pass.
- Transient errors (network, 408/425/429/5xx) retry up to five attempts with
  backoff (1m, 5m, 15m, 1h); permanent provider errors fail immediately.
- Email sends pass the delivery ID as `Idempotency-Key`. WxPusher responses
  only expose `spt_configured` and a short hint; the SPT token is never
  returned by the API.
- `WXPUSHER=false` disables the channel (`server_ready: false`); leaving
  `RESEND_API_KEY` unset disables email (`server_ready: false`).

## Backups

D1 and R2 are managed by Cloudflare, but you should still keep your own
backups. Set `BACKUP_PREFIX` in `wrangler.toml` to have the hourly cron write
D1 NDJSON exports under that R2 prefix, and configure a separate R2 backup or
export job if you need point-in-time recovery. See §9 of
`docs/cloudflare-relay.md` for the backup and restore plan.

## Differences from the Go relay

- Email reminders use Resend only (no SMTP transport in Workers).
- There is no `/admin` operations panel; reminder status can be checked with
  `GET /v1/email/deliveries` and `/metrics`.
- Rate limits and backup runs use D1 tables and Cron Triggers instead of
  in-memory state.
- Attachments and snapshots live in R2; D1 stores metadata, ops, reminder
  schedules/deliveries and keys.
- Deploying a new Worker version replaces the code atomically; schema changes
  go through `migrations/` and `wrangler d1 migrations apply`.
