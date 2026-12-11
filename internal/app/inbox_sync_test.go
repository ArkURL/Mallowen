package app

import (
	"context"
	"net/http/httptest"
	"path/filepath"
	"testing"

	"github.com/arkurl/Mallowen/internal/relay"
	"github.com/arkurl/Mallowen/internal/syncer"
)

func TestSyncMergesInboxesAcrossDevices(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	store, err := relay.OpenStore(ctx, filepath.Join(dir, "relay.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	if _, err := store.AddDevice(ctx, "test", "macOS", "token"); err != nil {
		t.Fatal(err)
	}
	server, err := relay.New(store, filepath.Join(dir, "blobs"), 0, nil)
	if err != nil {
		t.Fatal(err)
	}
	ts := httptest.NewServer(server.Handler())
	defer ts.Close()
	client, err := syncer.NewClient(ts.URL, "token")
	if err != nil {
		t.Fatal(err)
	}

	a := newTestApp(t)
	b := newTestApp(t)
	if _, err := a.SyncOnce(ctx, client); err != nil {
		t.Fatal(err)
	}
	if _, err := b.SyncOnce(ctx, client); err != nil {
		t.Fatal(err)
	}
	if got := countInboxes(b); got != 1 {
		t.Fatalf("B inboxes after first pull = %d", got)
	}
	if _, err := b.SyncOnce(ctx, client); err != nil {
		t.Fatal(err)
	}
	if _, err := a.SyncOnce(ctx, client); err != nil {
		t.Fatal(err)
	}
	if got := countInboxes(a); got != 1 {
		t.Fatalf("A inboxes after merge pull = %d", got)
	}
	if got := countInboxes(b); got != 1 {
		t.Fatalf("B inboxes after merge pull = %d", got)
	}
}
