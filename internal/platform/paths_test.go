package platform

import (
	"os"
	"path/filepath"
	"testing"
)

func TestUserDataDirOverride(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "data")
	t.Setenv("MALLOWEN_DATA_DIR", dir)
	got, err := UserDataDir("Mallowen")
	if err != nil {
		t.Fatal(err)
	}
	if got != dir {
		t.Fatalf("got %q, want %q", got, dir)
	}
	if _, err := os.Stat(dir); err != nil {
		t.Fatal(err)
	}
}

func TestMigrateOnlyWhenNewIsEmpty(t *testing.T) {
	oldDir := filepath.Join(t.TempDir(), "old")
	newDir := filepath.Join(t.TempDir(), "new")
	if err := os.MkdirAll(oldDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(oldDir, "mallowen.db"), []byte("data"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := Migrate(oldDir, newDir); err != nil {
		t.Fatal(err)
	}
	got, err := os.ReadFile(filepath.Join(newDir, "mallowen.db"))
	if err != nil || string(got) != "data" {
		t.Fatalf("migrated db = %q, %v", got, err)
	}
	if err := os.WriteFile(filepath.Join(newDir, "mallowen.db"), []byte("new"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := Migrate(oldDir, newDir); err != nil {
		t.Fatal(err)
	}
	got, _ = os.ReadFile(filepath.Join(newDir, "mallowen.db"))
	if string(got) != "new" {
		t.Fatalf("migrate overwrote existing db: %q", got)
	}
}
