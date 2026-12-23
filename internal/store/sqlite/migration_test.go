package sqlite

import (
	"context"
	"path/filepath"
	"strings"
	"testing"

	mysqlite "github.com/egoist/mygo/plugins/sqlite"
)

func TestSchemaVersionAndMigration(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "local.db")
	s, err := Open(ctx, path)
	if err != nil {
		t.Fatal(err)
	}
	version, err := s.schemaVersion(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if version != latestSchemaVersion() {
		t.Fatalf("schema version = %d, want %d", version, latestSchemaVersion())
	}
	_ = s.Close()

	// An old database missing newer columns gains them during migration.
	legacyPath := filepath.Join(t.TempDir(), "legacy.db")
	db, err := mysqlite.Open(ctx, legacyPath, mysqlite.OpenOptions{})
	if err != nil {
		t.Fatal(err)
	}
	for _, stmt := range []string{
		"CREATE TABLE meta (key TEXT PRIMARY KEY, value TEXT NOT NULL)",
		"CREATE TABLE reminder (id TEXT PRIMARY KEY, todo_id TEXT NOT NULL, fire_at INTEGER NOT NULL, timezone TEXT NOT NULL DEFAULT '', rrule TEXT NOT NULL DEFAULT '', snooze_until INTEGER NOT NULL DEFAULT 0, last_fired_at INTEGER NOT NULL DEFAULT 0, enabled INTEGER NOT NULL DEFAULT 1, created_at INTEGER NOT NULL, updated_at INTEGER NOT NULL, deleted_at INTEGER NOT NULL DEFAULT 0)",
		"CREATE TABLE todo (id TEXT PRIMARY KEY, project_id TEXT NOT NULL, parent_id TEXT NOT NULL DEFAULT '', rank TEXT NOT NULL, title TEXT NOT NULL DEFAULT '', note_md TEXT NOT NULL DEFAULT '', note_format INTEGER NOT NULL DEFAULT 1, status INTEGER NOT NULL DEFAULT 0, priority INTEGER NOT NULL DEFAULT 0, due_at INTEGER NOT NULL DEFAULT 0, start_at INTEGER NOT NULL DEFAULT 0, completed_at INTEGER NOT NULL DEFAULT 0, archived_at INTEGER NOT NULL DEFAULT 0, created_at INTEGER NOT NULL, updated_at INTEGER NOT NULL, deleted_at INTEGER NOT NULL DEFAULT 0)",
		"CREATE TABLE comment (id TEXT PRIMARY KEY, todo_id TEXT NOT NULL, body_md TEXT NOT NULL DEFAULT '', body_format INTEGER NOT NULL DEFAULT 1, author_device TEXT NOT NULL DEFAULT '', created_at INTEGER NOT NULL, updated_at INTEGER NOT NULL, deleted_at INTEGER NOT NULL DEFAULT 0)",
		"CREATE TABLE op (id TEXT PRIMARY KEY, device_id TEXT NOT NULL, entity TEXT NOT NULL, entity_id TEXT NOT NULL, field TEXT NOT NULL, value TEXT NOT NULL DEFAULT '', hlc TEXT NOT NULL, created_at INTEGER NOT NULL)",
	} {
		if _, err := db.Execute(ctx, stmt); err != nil {
			t.Fatal(err)
		}
	}
	_ = db.Close()
	legacy, err := Open(ctx, legacyPath)
	if err != nil {
		t.Fatal(err)
	}
	defer legacy.Close()
	version, err = legacy.schemaVersion(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if version != latestSchemaVersion() {
		t.Fatalf("legacy schema version = %d, want %d", version, latestSchemaVersion())
	}
	if _, err := legacy.ListComments(ctx, "none"); err != nil {
		t.Fatalf("legacy comment table missing pinned_at after migration: %v", err)
	}

	// A database from a newer build is refused.
	futurePath := filepath.Join(t.TempDir(), "future.db")
	db, err = mysqlite.Open(ctx, futurePath, mysqlite.OpenOptions{})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := db.Execute(ctx, "PRAGMA user_version = 999"); err != nil {
		t.Fatal(err)
	}
	_ = db.Close()
	if _, err := Open(ctx, futurePath); err == nil || !strings.Contains(err.Error(), "newer than supported") {
		t.Fatalf("future schema error = %v", err)
	}
}
