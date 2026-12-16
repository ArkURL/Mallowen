package relay

import (
	"context"
	"path/filepath"
	"strings"
	"testing"

	mysqlite "github.com/egoist/mygo/plugins/sqlite"
)

func TestSchemaVersionAndMigration(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "relay.db")
	s, err := OpenStore(ctx, path)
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
	if err := s.Close(); err != nil {
		t.Fatal(err)
	}

	// A database created before versioning (user_version 0, tables present)
	// migrates without losing its workspace.
	legacyPath := filepath.Join(t.TempDir(), "legacy.db")
	db, err := mysqlite.Open(ctx, legacyPath, mysqlite.OpenOptions{})
	if err != nil {
		t.Fatal(err)
	}
	for _, stmt := range []string{
		"CREATE TABLE workspace (id TEXT PRIMARY KEY, created_at INTEGER NOT NULL)",
		"INSERT INTO workspace(id, created_at) VALUES('legacy-ws', 1)",
	} {
		if _, err := db.Execute(ctx, stmt); err != nil {
			t.Fatal(err)
		}
	}
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}
	legacy, err := OpenStore(ctx, legacyPath)
	if err != nil {
		t.Fatal(err)
	}
	if legacy.WorkspaceID() != "legacy-ws" {
		t.Fatalf("legacy workspace = %q", legacy.WorkspaceID())
	}
	version, err = legacy.schemaVersion(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if version != latestSchemaVersion() {
		t.Fatalf("legacy schema version = %d, want %d", version, latestSchemaVersion())
	}
	_ = legacy.Close()

	// A database from a newer build is refused instead of silently misused.
	futurePath := filepath.Join(t.TempDir(), "future.db")
	db, err = mysqlite.Open(ctx, futurePath, mysqlite.OpenOptions{})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := db.Execute(ctx, "PRAGMA user_version = 999"); err != nil {
		t.Fatal(err)
	}
	_ = db.Close()
	if _, err := OpenStore(ctx, futurePath); err == nil || !strings.Contains(err.Error(), "newer than supported") {
		t.Fatalf("future schema error = %v", err)
	}
}
