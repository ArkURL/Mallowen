package app

import (
	"context"
	"path/filepath"
	"testing"
	"time"

	"github.com/arkurl/Mallowen/internal/store/sqlite"
)

func TestSyncLastPersists(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "sync-last.db")
	store, err := sqlite.Open(ctx, path)
	if err != nil {
		t.Fatal(err)
	}
	a, err := New(ctx, store, nil)
	if err != nil {
		t.Fatal(err)
	}
	at := time.Now().Add(-time.Minute).Truncate(time.Microsecond)
	if err := a.SetSyncedAt(ctx, at); err != nil {
		t.Fatal(err)
	}
	if err := store.Close(); err != nil {
		t.Fatal(err)
	}

	store, err = sqlite.Open(ctx, path)
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	again, err := New(ctx, store, nil)
	if err != nil {
		t.Fatal(err)
	}
	if again.SyncLast != at.UnixMicro() {
		t.Fatalf("sync last = %d, want %d", again.SyncLast, at.UnixMicro())
	}
}
