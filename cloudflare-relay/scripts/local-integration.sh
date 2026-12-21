#!/usr/bin/env bash
set -euo pipefail

# Local end-to-end check: starts wrangler dev on throwaway D1/R2 state, seeds a
# device token, and runs the Go integration test against it.
#
# Usage: scripts/local-integration.sh
# Env: PORT (default 8788), TOKEN (default cf-local-test-token),
#      PERSIST_DIR (reuse an existing state directory instead of a temp dir)

SCRIPT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
RELAY_DIR="$(cd "$SCRIPT_DIR/.." && pwd)"
REPO_DIR="$(cd "$RELAY_DIR/.." && pwd)"

PORT="${PORT:-8788}"
TOKEN="${TOKEN:-cf-local-test-token}"
if [ -n "${PERSIST_DIR:-}" ]; then
  KEEP_STATE=1
else
  PERSIST_DIR="$(mktemp -d)"
  KEEP_STATE=0
fi
LOG_FILE="$(mktemp)"

WRANGLER_PID=""
cleanup() {
  if [ -n "$WRANGLER_PID" ]; then
    kill "$WRANGLER_PID" 2>/dev/null || true
    wait "$WRANGLER_PID" 2>/dev/null || true
  fi
  if [ "$KEEP_STATE" = "0" ]; then
    rm -rf "$PERSIST_DIR"
  fi
  rm -f "$LOG_FILE"
}
trap cleanup EXIT

cd "$RELAY_DIR"
export WRANGLER_SEND_METRICS=false

echo "==> Applying D1 migrations to $PERSIST_DIR"
npx wrangler d1 migrations apply mallowen-sync --local --force --persist-to "$PERSIST_DIR" >/dev/null

echo "==> Seeding device token"
node scripts/add-device.mjs --token "$TOKEN" --name "local-integration" --platform macOS --persist-to "$PERSIST_DIR" >/dev/null

echo "==> Starting wrangler dev on 127.0.0.1:$PORT"
npx wrangler dev --ip 127.0.0.1 --port "$PORT" --persist-to "$PERSIST_DIR" >"$LOG_FILE" 2>&1 &
WRANGLER_PID=$!

ready=0
for _ in $(seq 1 60); do
  if ! kill -0 "$WRANGLER_PID" 2>/dev/null; then
    echo "wrangler dev exited early:" >&2
    cat "$LOG_FILE" >&2
    exit 1
  fi
  if curl -fsS "http://127.0.0.1:$PORT/healthz" >/dev/null 2>&1; then
    ready=1
    break
  fi
  sleep 0.5
done
if [ "$ready" != "1" ]; then
  echo "wrangler dev did not become ready:" >&2
  cat "$LOG_FILE" >&2
  exit 1
fi

echo "==> Running Go integration test"
cd "$REPO_DIR"
MALLOWEN_CF_RELAY_URL="http://127.0.0.1:$PORT" \
MALLOWEN_CF_RELAY_TOKEN="$TOKEN" \
  go test ./internal/app -run TestCloudflareRelayIntegration -count=1 -v
