package app

import (
	"context"
	"net/http/httptest"
	"path/filepath"
	"testing"

	"github.com/arkurl/Mallowen/internal/relay"
	"github.com/arkurl/Mallowen/internal/syncer"
)

func TestConcurrentEditsRecordConflict(t *testing.T) {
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
	id, err := a.AddTodo(ctx, "shared", "")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := a.SyncOnce(ctx, client); err != nil {
		t.Fatal(err)
	}
	if _, err := b.SyncOnce(ctx, client); err != nil {
		t.Fatal(err)
	}

	// Both devices change the title while offline.
	if err := a.SetTitle(ctx, id, "from A"); err != nil {
		t.Fatal(err)
	}
	if err := b.SetTitle(ctx, id, "from B"); err != nil {
		t.Fatal(err)
	}
	if _, err := a.SyncOnce(ctx, client); err != nil {
		t.Fatal(err)
	}
	if _, err := b.SyncOnce(ctx, client); err != nil {
		t.Fatal(err)
	}
	if _, err := a.SyncOnce(ctx, client); err != nil {
		t.Fatal(err)
	}

	titleA, titleB := a.Todo(id).Title, b.Todo(id).Title
	if titleA != titleB {
		t.Fatalf("titles diverged: A=%q B=%q", titleA, titleB)
	}
	if len(a.Conflicts) == 0 || len(b.Conflicts) == 0 {
		t.Fatalf("conflicts A=%+v B=%+v", a.Conflicts, b.Conflicts)
	}
	for _, side := range []*App{a, b} {
		found := false
		for _, c := range side.Conflicts {
			if c.Entity == "todo" && c.EntityID == id && c.Field == "title" {
				found = true
				if c.KeptValue == c.OtherValue {
					t.Fatalf("conflict kept and other are equal: %+v", c)
				}
				if err := side.DismissConflict(ctx, c.ID); err != nil {
					t.Fatal(err)
				}
			}
		}
		if !found {
			t.Fatalf("title conflict missing: %+v", side.Conflicts)
		}
	}
	if len(a.Conflicts) != 0 || len(b.Conflicts) != 0 {
		t.Fatalf("conflicts remained after dismiss: A=%+v B=%+v", a.Conflicts, b.Conflicts)
	}
}
