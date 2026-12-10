package app

import (
	"context"
	"net/http/httptest"
	"path/filepath"
	"testing"

	"github.com/arkurl/Mallowen/internal/domain"
	"github.com/arkurl/Mallowen/internal/relay"
	"github.com/arkurl/Mallowen/internal/syncer"
)

func TestSyncOnceConvergesTwoApps(t *testing.T) {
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
	id, err := a.AddTodo(ctx, "from A", "")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := a.SyncOnce(ctx, client); err != nil {
		t.Fatal(err)
	}
	if _, err := b.SyncOnce(ctx, client); err != nil {
		t.Fatal(err)
	}
	if got := b.Todo(id); got == nil || got.Title != "from A" {
		t.Fatalf("B after pull = %+v", got)
	}

	if err := b.SetTitle(ctx, id, "edited on B"); err != nil {
		t.Fatal(err)
	}
	if _, err := b.SyncOnce(ctx, client); err != nil {
		t.Fatal(err)
	}
	if _, err := a.SyncOnce(ctx, client); err != nil {
		t.Fatal(err)
	}
	if got := a.Todo(id); got == nil || got.Title != "edited on B" {
		t.Fatalf("A after pull = %+v", got)
	}

	// An op with an older HLC must not overwrite the newer title.
	stale, err := client.PushOps(ctx, []domain.Op{{
		ID: "stale-title", DeviceID: "other", Entity: "todo", EntityID: id,
		Field: "title", Value: "\"stale\"", HLC: "1.0.other", CreatedAt: 1,
	}})
	if err != nil {
		t.Fatal(err)
	}
	if len(stale.Accepted) != 1 {
		t.Fatalf("stale push = %+v", stale)
	}
	if _, err := b.SyncOnce(ctx, client); err != nil {
		t.Fatal(err)
	}
	if got := b.Todo(id); got == nil || got.Title != "edited on B" {
		t.Fatalf("stale op won on B: %+v", got)
	}
}
