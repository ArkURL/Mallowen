# AGENTS.md

This file provides guidance to CodeBuddy Code when working with code in this repository.

## Project overview

Mallowen is a local-first macOS Todo app written in Go. The UI is drawn natively by [mygo](https://github.com/egoist/mygo) with components from [onevra](https://github.com/oneo-me/onevra) (no webview). Data lives in local SQLite; every write appends a field-level op to an op log for multi-device sync. Sync is client-driven against a self-hosted relay (`cmd/mallowen-sync` + `internal/relay`).

- Desktop app entry: `cmd/mallowen` (declared as `main` in `mygo.json`)
- Sync server entry: `cmd/mallowen-sync`
- Shared wire protocol module: `protocol/` (`github.com/arkurl/mallowen-protocol`, local `replace` from root `go.mod`)
- Wire contract: `docs/sync-server-v1.md` (update it when changing the protocol)
- Relay operations: `docs/sync-server.md`
- Cloudflare relay (Workers + D1 + R2, TypeScript, implemented; deployment guide in `cloudflare-relay/README.md`, reminder channels included; `/admin` panel not ported): `cloudflare-relay/`, design in `docs/cloudflare-relay.md`
- Architecture decisions: `docs/adr/` (0001 native UI, 0002 local-first op-log sync, 0003 rich-text comments, 0004 device pairing)
- `docs/handoff.md` has a detailed code map, sync internals, and test helpers.

## Commands

Always run `go`, `python`, and other commands that use user-level caches/tools with the real user home as `HOME` (not an agent/session directory), so dependencies and tools stay in the standard user cache instead of being downloaded again into another directory. If `AGENTS.local.md` exists in the repo root, read it for machine-specific setup; it is git-excluded.

```sh
go tool mygo dev                                         # run dev app (downloads deps, builds Swift native module)
go test ./...                                            # all root module tests
(cd protocol && go test ./...)                           # nested protocol module tests
go test ./internal/app ./internal/relay ./cmd/mallowen -count=1
go test ./internal/app -run TestSyncOnceConvergesTwoApps -v   # single test
go vet ./...
gofmt -w .
go tool mygo native check internal/reminders/localnotify # check native Swift module without opening app
go build ./...
go tool mygo build -platform darwin/arm64 -skip-dmg      # build app to dist/darwin-arm64/Mallowen.app
go build -o /tmp/mallowen-sync ./cmd/mallowen-sync       # build relay
(cd cloudflare-relay && npm run typecheck)              # Cloudflare relay typecheck
(cd cloudflare-relay && npm test)                       # Cloudflare relay Vitest
cloudflare-relay/scripts/local-integration.sh          # wrangler dev + Go client integration test
```

Go 1.27.3+, macOS 13+ required. Many `cmd/mallowen` files carry `//go:build darwin || windows || linux`.

### Running the relay

The relay loads MyGo's SQLite module, a native shared library (`libSqlitecore.so` on Linux, `.dylib` on macOS), not cgo. It must sit next to the binary or be pointed to by `MYGO_NATIVE_SQLITECORE`. Docker build downloads it (URLs/hashes in `Dockerfile` must match the mygo version in `go.mod`).

```sh
go build -o /tmp/relay/mallowen-sync ./cmd/mallowen-sync
# copy libSqlitecore.* beside it, or set MYGO_NATIVE_SQLITECORE
/tmp/relay/mallowen-sync -addr 127.0.0.1:8787 -db ./mallowen-sync.db -blobs ./blobs
```

First run creates one workspace/device and prints a device token once. Other flags: `-add-device`, `-backup`, `-restore [-force]`, `-backup-dir/-backup-every/-backup-keep`, `-max-blob`, `-blob-quota`, `-cert/-key`. Deployment assets: `Dockerfile`, `docker-compose.yml`, `deploy/` (systemd, Caddy, nginx).

## Architecture

### Data flow

`cmd/mallowen` (UI) → `internal/app` (`App`, the only writer to the store) → `internal/store/sqlite` (SQLite + append-only op log). Every local write updates a row and appends a field-level op (`entity`, `entity_id`, `field`, `value`, HLC) in the same transaction. Deletes are soft (`deleted_at`); a subtree delete writes tombstones per descendant.

- `internal/domain`: entities (Project, Todo, Comment, Reminder, Attachment), IDs, fractional rank ordering, tags, op types.
- `internal/op`: hybrid logical clock (HLC) — wall.counter.device; comparison breaks ties by device id.
- `internal/e2ee`: XChaCha20-Poly1305 data encryption, X25519 key envelopes (ephemeral ECDH + HKDF-SHA256), workspace `Keyring` (current + rotated keys), keyed blob paths.
- `internal/store/sqlite`: `schema.sql` (embedded), versioned migrations in `store.go` (`PRAGMA user_version`, append-only `migrations` slice; v2 adds local `conflict` log), CRUD, op log, `ApplyRemoteOps` (field-level LWW using `field_clock` table; stale ops ignored; differing values on visible fields recorded in `conflict`; one transaction per batch).
- `internal/app`: use cases, in-memory view copies (`Projects`, `Todos`, `Comments`, `Reminders`, `AllTodos`), `Reload`, `MergeInboxes`, reparent/reorder logic, import/export/backup, and sync orchestration (`sync.go`, `snapshot.go`). `App` is UI-independent and tested headlessly.
- `internal/attachments`: image downscale/re-encode, content-addressed blobs (`sha256` filenames) in `blobs/`, metadata in SQLite; comments reference `mallowen://attachment/<id>`.
- `internal/reminders`: `Service` syncs future reminders to a `Native` interface (macOS `localnotify`, a Swift/UserNotifications native module) or falls back to in-process timers (`Scheduler`).
- `internal/settings`, `internal/theme`, `internal/shortcuts`, `internal/i18n`: persisted settings (meta table), themes, rebindable shortcuts, zh/en strings.
- `internal/platform`: paths for dev vs release data directories.

### Sync

Client side (`internal/app/sync.go`, `internal/app/snapshot.go`):

1. `SyncExchange(ctx, client)` is the core and touches no visible App state, so it can run off the UI thread. `SyncOnce` calls it and reloads visible data when `Pulled > 0 || Adopted`.
2. Bootstrap from snapshot when cursor is 0 and local data is only the auto-created empty Inbox.
3. Push pending ops in batches of 200, mark each with `server_seq`. Pull from cursor in batches of 500 and apply via `ApplyRemoteOps`. On `410 snapshot_required`, push local ops first, then adopt the server snapshot and pull the tail (max 3 recoveries per sync).
4. Sync blobs (HEAD skip using an in-memory cache of confirmed hashes, PUT/GET, then `POST /v1/blobs/retain` with this device's referenced hashes).
5. Upload a new snapshot (client-generated gzip JSON, `snapshotPayload` version 1) when none exists or `snapshotInterval` (default 2000) ops behind. The relay never parses snapshot contents; it validates seq/size and deletes ops `<= snapshot seq`.

E2EE (`internal/e2ee`, `internal/syncer/crypto.go`): when `syncer.Client.Keyring` is set, op values go on the wire as `{"e2ee":"<base64url ciphertext>"}`, blobs are stored under `HMAC-SHA256(key, "mallowen-blob-v1:"+plaintextSHA)` with ciphertext bytes and `X-Mallowen-Encrypted: 1` (relay skips the plaintext hash check), and snapshots are encrypted client-side. A nil Keyring keeps plaintext mode (manual token connections); a non-nil Keyring is fail-closed and rejects plaintext ops, snapshots and blobs. Downloaded blobs are verified against the requested SHA-256 after decryption (and in plaintext mode), and `attachments.PutBlob` verifies the content hash before writing. Pairing transfers the keyring in the confirm `key_envelope` sealed to the joiner's X25519 public key; the joiner opens it on complete and rejects a missing envelope. Keys live in the OS keychain (`sync-key`, `device-key` via `cmd/mallowen/sync_keys.go`). Revoking another device rotates the keyring and publishes envelopes for active devices via `PUT /v1/key`; devices adopt newer envelopes on their next sync via `GET /v1/key`, but only after `Keyring.VerifyRotation` confirms the version matches and the new keyring still contains the previous current key (so a forged keyring is rejected).

Server side (`internal/relay`): HTTP handlers in `server.go`, store in `store.go` (workspace/device/op/blob/blob_ref/snapshot/pairing tables), pairing state machine in `pairing.go`, backup archive/restore in `backup.go`, in-memory token-bucket rate limits in `ratelimit.go`. Server assigns monotonic per-workspace `seq` and stores ops; it is a relay and snapshot store, not an authority on todo semantics. Ops carry `remote=1` locally and are never pushed back.

Pairing (ADR-004): trusted device creates 8-char 5-minute code (stored hashed); joining device claims it; both compute a 6-digit SAS via HKDF-SHA256 over the code and sorted public keys; initiator confirms; joiner completes with a claim token to get a device bearer token. The relay validates non-empty X25519 public keys, requires a bounded key envelope on confirm when the claimer has a public key, keeps one active pairing per initiator, validates code format and device metadata, prunes expired pairing rows, and redacts pairing codes/ids from access logs. Tokens live only in the OS keychain (`mygo.Secrets`); server stores SHA-256 hashes. 401/403 clears the token and shows "sync invalid · re-pair".

Cloudflare relay (`cloudflare-relay/`): a TypeScript Worker implementing the same v1 wire contract on Cloudflare Workers + D1 (`DB`) + R2 (`BLOBS`), with D1 migration `migrations/0001_init.sql` (workspace/device/op/blob/blob_ref/snapshot/pairing/rate_limit, hex TEXT hashes), handlers in `src/` (`index.ts` router, `ops.ts`, `snapshot.ts`, `blobs.ts`, `pairings.ts`, `devices.ts`, `key.ts`, `auth.ts`, `ratelimit.ts` fixed-window D1 limits, `scheduled.ts` cron prune/optional backup, `metrics.ts`), `wrangler.toml`, and offline bootstrap `scripts/add-device.mjs`. Design decisions and API mapping are in `docs/cloudflare-relay.md`. Status: `npm run typecheck`, Vitest tests (`tests/`, 66 cases), and local `wrangler dev` + Go client integration (`scripts/local-integration.sh`) pass; deployment README and commit still pending. Client code stays unchanged (base URL pointing at the Worker).

UI sync plumbing lives in `cmd/mallowen/sync_settings.go` (config, scheduling, debounced sync after local writes, retry backoff, sidebar footer), `pairing_settings.go`, and `device_settings.go`.

### UI

`cmd/mallowen/main_desktop.go` holds the main window, sidebar, virtualized `ui.Outline` todo tree, and most UI state on `uiApp`. Separate windows: settings (`settings_view.go`), activity/log (`activity_view.go`), manage projects/tags (`manage_view.go`). Drag-and-drop reparent/reorder is in `todo_drag.go`; comment clipboard handling in `comment_clipboard.go`. Rich-text comments use `mygo/ui/richtext` and store Markdown (`body_md`, format 1).

Note: ADR-001 describes a future `internal/ui/kit*` split; current code imports onevra directly from `cmd/mallowen`.

## Conventions and pitfalls

- **No side effects during render**: don't do network or DB writes in view code unless guarded for headless tests (`u.win != nil` guards, as in sync settings device auto-load).
- **Native module generated files**: in `internal/reminders/localnotify`, only `localnotify.go` (interfaces/contract) and `swift/` package sources are hand-written; `localnotify_native.go` and `Localnotify.mygo.swift` are generated by `mygo dev`. See `internal/reminders/localnotify/AGENTS.md`.
- **i18n**: add new strings to both Chinese and English maps in `internal/i18n/i18n.go` and `internal/i18n/settings.go`; avoid duplicate keys.
- **Sync status text**: derive from `syncStatus()` only; sidebar footer and settings share it.
- **Snapshots**: keep new fields backward compatible and bump `snapshotVersion` if layout changes; relay doesn't parse them. `snapshotInterval` is a package-level var tests lower temporarily.
- **SQLite plugin**: no cgo; uses the MyGo native library. It rejects `VACUUM INTO` (SQLITE_AUTH); backups checkpoint WAL and copy files.
- **Relay migrations**: schema is versioned with `PRAGMA user_version` and an append-only `migrations` slice in `internal/relay/store.go` (current version 2 adds device `public_key`/`key_envelope` and workspace `key_version`); never edit a released migration, append a new version, and opening a newer database fails.
- **Relay in-memory state**: rate limiters and blob GC last-run time are process-local; single-instance assumption.
- **Schema migrations**: local store also uses `PRAGMA user_version` with an append-only `migrations` slice in `store.go`; migration 1 holds the historical `PRAGMA table_info` column checks and is idempotent for fresh databases.
- **Shared protocol module**: `protocol/` has its own `go.mod` and is wired into the root module with `replace github.com/arkurl/mallowen-protocol => ./protocol`. It only depends on the standard library and holds wire structs/constants. Relay runtime imports `protocol` directly (not `internal/syncer`); Dockerfile copies `protocol/` before `go mod download`. Root `go test ./...` does not include nested modules, so run `(cd protocol && go test ./...)` separately.
- **Reference material**: `reference/` is read-only reference material (gitignored and excluded from Docker). Never copy code from it into this repository.
- **Don't commit**: `dist/`, `.mygo/`, `reference/`, the root `mallowen` binary.
- **Commit style**: Conventional Commits (`feat:`, `fix:`) with `-` bullet body.

## Testing notes

- App tests: `newTestApp(t)` (`internal/app/export_test.go`); sync convergence/compaction/blob tests in `internal/app/sync_e2e_test.go`, `snapshot_test.go`, `inbox_sync_test.go`, `sync_blob_retain_test.go`; E2EE tests in `internal/app/e2ee_test.go`, `internal/e2ee/e2ee_test.go`, `internal/relay/key_test.go`, `cmd/mallowen/sync_keys_test.go`.
- Relay helpers: `newTestRelay(t, maxBlob)` (`internal/relay/server_test.go`) and variants in `cmd/mallowen/sync_settings_test.go`.
- Cloudflare relay tests: `cloudflare-relay/` uses Vitest with `@cloudflare/vitest-plugin` (vitest ^4.1.0). Tests live in `cloudflare-relay/tests/` (`npm test`, 66 cases); `cloudflare-relay/scripts/local-integration.sh` runs the Go integration test (`internal/app/cloudflare_integration_test.go`, env-gated) against local `wrangler dev`.
- UI tests use mygo headless testers: `newTestUI(t)` (`cmd/mallowen/ui_test.go`), `previewUI(t)` + `ui.NewTester(...)` for rendering; keychain tests use `memorySecrets` (`cmd/mallowen/sync_test_helpers_test.go`).
