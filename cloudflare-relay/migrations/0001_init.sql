-- Cloudflare relay schema (v1). Mirrors internal/relay migrations v1 + v2
-- with hex TEXT hashes for D1 bindings.

CREATE TABLE IF NOT EXISTS workspace (
  id TEXT PRIMARY KEY,
  created_at INTEGER NOT NULL,
  key_version INTEGER NOT NULL DEFAULT 1
);

CREATE TABLE IF NOT EXISTS device (
  id TEXT PRIMARY KEY,
  workspace_id TEXT NOT NULL,
  name TEXT NOT NULL,
  platform TEXT NOT NULL,
  token_hash TEXT NOT NULL UNIQUE,
  public_key TEXT NOT NULL DEFAULT '',
  key_envelope TEXT NOT NULL DEFAULT '',
  created_at INTEGER NOT NULL,
  last_seen_at INTEGER NOT NULL,
  revoked_at INTEGER NOT NULL DEFAULT 0
);
CREATE INDEX IF NOT EXISTS device_workspace ON device(workspace_id);

CREATE TABLE IF NOT EXISTS op (
  seq INTEGER PRIMARY KEY AUTOINCREMENT,
  workspace_id TEXT NOT NULL,
  op_id TEXT NOT NULL,
  device_id TEXT NOT NULL,
  entity TEXT NOT NULL,
  entity_id TEXT NOT NULL,
  field TEXT NOT NULL,
  value TEXT NOT NULL,
  hlc TEXT NOT NULL,
  created_at INTEGER NOT NULL,
  UNIQUE(workspace_id, op_id)
);
CREATE INDEX IF NOT EXISTS op_workspace_seq ON op(workspace_id, seq);

CREATE TABLE IF NOT EXISTS blob (
  sha256 TEXT PRIMARY KEY,
  bytes INTEGER NOT NULL,
  created_at INTEGER NOT NULL
);

CREATE TABLE IF NOT EXISTS blob_ref (
  device_id TEXT NOT NULL,
  sha256 TEXT NOT NULL,
  updated_at INTEGER NOT NULL,
  PRIMARY KEY(device_id, sha256)
);
CREATE INDEX IF NOT EXISTS blob_ref_sha ON blob_ref(sha256);

CREATE TABLE IF NOT EXISTS snapshot (
  id TEXT PRIMARY KEY,
  workspace_id TEXT NOT NULL,
  seq INTEGER NOT NULL,
  r2_key TEXT NOT NULL,
  created_at INTEGER NOT NULL
);
CREATE INDEX IF NOT EXISTS snapshot_workspace_seq ON snapshot(workspace_id, seq DESC);

CREATE TABLE IF NOT EXISTS pairing (
  id TEXT PRIMARY KEY,
  workspace_id TEXT NOT NULL,
  code_hash TEXT NOT NULL UNIQUE,
  initiator_device TEXT NOT NULL,
  initiator_public_key TEXT NOT NULL DEFAULT '',
  claimer_name TEXT NOT NULL DEFAULT '',
  claimer_platform TEXT NOT NULL DEFAULT '',
  claimer_public_key TEXT NOT NULL DEFAULT '',
  claim_token_hash TEXT,
  status TEXT NOT NULL,
  key_envelope TEXT NOT NULL DEFAULT '',
  expires_at INTEGER NOT NULL,
  confirmed_at INTEGER NOT NULL DEFAULT 0,
  completed_at INTEGER NOT NULL DEFAULT 0
);
CREATE INDEX IF NOT EXISTS pairing_claim ON pairing(claim_token_hash);
CREATE INDEX IF NOT EXISTS pairing_expires ON pairing(expires_at);

CREATE TABLE IF NOT EXISTS rate_limit (
  bucket TEXT PRIMARY KEY,
  window_start INTEGER NOT NULL,
  count INTEGER NOT NULL
);
