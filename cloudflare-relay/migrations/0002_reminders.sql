-- Cloudflare relay schema (v2). Mirrors internal/relay migrations v3 + v4:
-- email reminders, WxPusher channel and per-channel deliveries.

CREATE TABLE IF NOT EXISTS email_config (
  workspace_id TEXT PRIMARY KEY,
  enabled INTEGER NOT NULL DEFAULT 0,
  recipient TEXT NOT NULL DEFAULT '',
  content_mode TEXT NOT NULL DEFAULT 'generic',
  verified_at INTEGER NOT NULL DEFAULT 0,
  verify_hash TEXT,
  verify_expires_at INTEGER NOT NULL DEFAULT 0,
  updated_at INTEGER NOT NULL DEFAULT 0
);

CREATE TABLE IF NOT EXISTS wxpusher_config (
  workspace_id TEXT PRIMARY KEY,
  enabled INTEGER NOT NULL DEFAULT 0,
  spt TEXT NOT NULL DEFAULT '',
  content_mode TEXT NOT NULL DEFAULT 'generic',
  updated_at INTEGER NOT NULL DEFAULT 0
);

CREATE TABLE IF NOT EXISTS email_reminder (
  workspace_id TEXT NOT NULL,
  reminder_id TEXT NOT NULL,
  todo_id TEXT NOT NULL,
  fire_at INTEGER NOT NULL,
  due_at INTEGER NOT NULL DEFAULT 0,
  timezone TEXT NOT NULL DEFAULT '',
  title TEXT NOT NULL DEFAULT '',
  body TEXT NOT NULL DEFAULT '',
  project TEXT NOT NULL DEFAULT '',
  status TEXT NOT NULL DEFAULT 'pending',
  updated_at INTEGER NOT NULL,
  PRIMARY KEY (workspace_id, reminder_id)
);
CREATE INDEX IF NOT EXISTS email_reminder_due ON email_reminder(workspace_id, status, fire_at);

CREATE TABLE IF NOT EXISTS email_delivery (
  id TEXT PRIMARY KEY,
  workspace_id TEXT NOT NULL,
  channel TEXT NOT NULL DEFAULT 'email',
  reminder_id TEXT NOT NULL,
  fire_at INTEGER NOT NULL,
  recipient TEXT NOT NULL,
  content_mode TEXT NOT NULL,
  title TEXT NOT NULL DEFAULT '',
  body TEXT NOT NULL DEFAULT '',
  project TEXT NOT NULL DEFAULT '',
  due_at INTEGER NOT NULL DEFAULT 0,
  timezone TEXT NOT NULL DEFAULT '',
  status TEXT NOT NULL DEFAULT 'pending',
  attempts INTEGER NOT NULL DEFAULT 0,
  last_error TEXT NOT NULL DEFAULT '',
  next_attempt_at INTEGER NOT NULL DEFAULT 0,
  created_at INTEGER NOT NULL,
  sent_at INTEGER NOT NULL DEFAULT 0,
  UNIQUE(workspace_id, reminder_id, fire_at, channel)
);
CREATE INDEX IF NOT EXISTS email_delivery_due ON email_delivery(workspace_id, status, next_attempt_at);
