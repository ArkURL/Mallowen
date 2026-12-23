PRAGMA foreign_keys = ON;

CREATE TABLE IF NOT EXISTS meta (
  key TEXT PRIMARY KEY,
  value TEXT NOT NULL
);

CREATE TABLE IF NOT EXISTS project (
  id TEXT PRIMARY KEY,
  name TEXT NOT NULL,
  color TEXT NOT NULL DEFAULT '',
  rank TEXT NOT NULL,
  archived_at INTEGER NOT NULL DEFAULT 0,
  created_at INTEGER NOT NULL,
  updated_at INTEGER NOT NULL,
  deleted_at INTEGER NOT NULL DEFAULT 0
);
CREATE INDEX IF NOT EXISTS project_rank ON project(deleted_at, rank);

CREATE TABLE IF NOT EXISTS todo (
  id TEXT PRIMARY KEY,
  project_id TEXT NOT NULL REFERENCES project(id),
  parent_id TEXT NOT NULL DEFAULT '',
  rank TEXT NOT NULL,
  title TEXT NOT NULL DEFAULT '',
  note_md TEXT NOT NULL DEFAULT '',
  tags TEXT NOT NULL DEFAULT '',
  note_format INTEGER NOT NULL DEFAULT 1,
  status INTEGER NOT NULL DEFAULT 0,
  priority INTEGER NOT NULL DEFAULT 0,
  due_at INTEGER NOT NULL DEFAULT 0,
  start_at INTEGER NOT NULL DEFAULT 0,
  completed_at INTEGER NOT NULL DEFAULT 0,
  archived_at INTEGER NOT NULL DEFAULT 0,
  created_at INTEGER NOT NULL,
  updated_at INTEGER NOT NULL,
  deleted_at INTEGER NOT NULL DEFAULT 0
);
CREATE INDEX IF NOT EXISTS todo_tree ON todo(project_id, parent_id, rank);
CREATE INDEX IF NOT EXISTS todo_due ON todo(due_at);

CREATE TABLE IF NOT EXISTS comment (
  id TEXT PRIMARY KEY,
  todo_id TEXT NOT NULL REFERENCES todo(id),
  body_md TEXT NOT NULL DEFAULT '',
  body_format INTEGER NOT NULL DEFAULT 1,
  author_device TEXT NOT NULL DEFAULT '',
  pinned_at INTEGER NOT NULL DEFAULT 0,
  created_at INTEGER NOT NULL,
  updated_at INTEGER NOT NULL,
  deleted_at INTEGER NOT NULL DEFAULT 0
);
CREATE INDEX IF NOT EXISTS comment_todo ON comment(todo_id, created_at);

CREATE TABLE IF NOT EXISTS attachment (
  id TEXT PRIMARY KEY,
  sha256 TEXT NOT NULL,
  mime TEXT NOT NULL DEFAULT '',
  bytes INTEGER NOT NULL DEFAULT 0,
  width INTEGER NOT NULL DEFAULT 0,
  height INTEGER NOT NULL DEFAULT 0,
  filename TEXT NOT NULL DEFAULT '',
  created_at INTEGER NOT NULL,
  deleted_at INTEGER NOT NULL DEFAULT 0
);
CREATE INDEX IF NOT EXISTS attachment_sha ON attachment(sha256);

CREATE TABLE IF NOT EXISTS reminder (
  id TEXT PRIMARY KEY,
  todo_id TEXT NOT NULL REFERENCES todo(id),
  fire_at INTEGER NOT NULL,
  timezone TEXT NOT NULL DEFAULT '',
  rrule TEXT NOT NULL DEFAULT '',
  channels TEXT NOT NULL DEFAULT '',
  snooze_until INTEGER NOT NULL DEFAULT 0,
  last_fired_at INTEGER NOT NULL DEFAULT 0,
  enabled INTEGER NOT NULL DEFAULT 1,
  created_at INTEGER NOT NULL,
  updated_at INTEGER NOT NULL,
  deleted_at INTEGER NOT NULL DEFAULT 0
);
CREATE INDEX IF NOT EXISTS reminder_fire ON reminder(fire_at);

CREATE TABLE IF NOT EXISTS op (
  id TEXT PRIMARY KEY,
  device_id TEXT NOT NULL,
  entity TEXT NOT NULL,
  entity_id TEXT NOT NULL,
  field TEXT NOT NULL,
  value TEXT NOT NULL DEFAULT '',
	hlc TEXT NOT NULL,
	server_seq INTEGER NOT NULL DEFAULT 0,
	remote INTEGER NOT NULL DEFAULT 0,
	created_at INTEGER NOT NULL
);
CREATE INDEX IF NOT EXISTS op_created ON op(created_at);

CREATE TABLE IF NOT EXISTS field_clock (
  entity TEXT NOT NULL,
  entity_id TEXT NOT NULL,
  field TEXT NOT NULL,
  hlc TEXT NOT NULL,
  PRIMARY KEY (entity, entity_id, field)
);

CREATE TABLE IF NOT EXISTS conflict (
  id TEXT PRIMARY KEY,
  entity TEXT NOT NULL,
  entity_id TEXT NOT NULL,
  field TEXT NOT NULL,
  kept_value TEXT NOT NULL DEFAULT '',
  other_value TEXT NOT NULL DEFAULT '',
  kept_hlc TEXT NOT NULL DEFAULT '',
  other_hlc TEXT NOT NULL DEFAULT '',
  created_at INTEGER NOT NULL,
  dismissed_at INTEGER NOT NULL DEFAULT 0
);
CREATE UNIQUE INDEX IF NOT EXISTS conflict_pair ON conflict(entity, entity_id, field, kept_hlc, other_hlc);
CREATE INDEX IF NOT EXISTS conflict_entity ON conflict(entity, entity_id, dismissed_at);
