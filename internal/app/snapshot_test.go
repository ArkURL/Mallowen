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

func newSnapshotRelay(t *testing.T) (*relay.Store, *syncer.Client) {
	t.Helper()
	ctx := context.Background()
	dir := t.TempDir()
	store, err := relay.OpenStore(ctx, filepath.Join(dir, "relay.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = store.Close() })
	if _, err := store.AddDevice(ctx, "test", "macOS", "token"); err != nil {
		t.Fatal(err)
	}
	server, err := relay.New(store, filepath.Join(dir, "blobs"), 0, nil)
	if err != nil {
		t.Fatal(err)
	}
	ts := httptest.NewServer(server.Handler())
	t.Cleanup(ts.Close)
	client, err := syncer.NewClient(ts.URL, "token")
	if err != nil {
		t.Fatal(err)
	}
	return store, client
}

func allTodo(a *App, id string) *domain.Todo {
	for i := range a.AllTodos {
		if a.AllTodos[i].ID == id {
			return &a.AllTodos[i]
		}
	}
	return nil
}

func TestSyncBootstrapsFromSnapshot(t *testing.T) {
	ctx := context.Background()
	store, client := newSnapshotRelay(t)

	a := newTestApp(t)
	project := a.Projects[0]
	parent, err := a.AddTodo(ctx, "parent task", "")
	if err != nil {
		t.Fatal(err)
	}
	child, err := a.AddTodo(ctx, "child task", parent)
	if err != nil {
		t.Fatal(err)
	}
	if err := a.AddComment(ctx, parent, "a comment"); err != nil {
		t.Fatal(err)
	}
	if _, err := a.SyncOnce(ctx, client); err != nil {
		t.Fatal(err)
	}

	seq, err := client.SnapshotSeq(ctx)
	if err != nil {
		t.Fatal(err)
	}
	maxSeq, err := store.MaxOpSeq(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if seq == 0 || seq != maxSeq {
		t.Fatalf("snapshot seq = %d, operations = %d", seq, maxSeq)
	}

	b := newTestApp(t)
	result, err := b.SyncOnce(ctx, client)
	if err != nil {
		t.Fatal(err)
	}
	if !result.Bootstrapped {
		t.Fatal("the empty device did not bootstrap")
	}
	if result.Pushed != 0 {
		t.Fatalf("bootstrapped device pushed %d operations", result.Pushed)
	}
	if got := allTodo(b, child); got == nil || got.ParentID != parent {
		t.Fatalf("child after bootstrap = %+v", got)
	}
	if got := allTodo(b, parent); got == nil || got.Title != "parent task" {
		t.Fatalf("parent after bootstrap = %+v", got)
	}
	if b.Project(project.ID) == nil {
		t.Fatalf("project %q is missing after bootstrap", project.ID)
	}
	if got := countInboxes(b); got != 1 {
		t.Fatalf("inboxes after bootstrap = %d", got)
	}
	if cursor, err := b.store.SyncCursor(ctx); err != nil || cursor != seq {
		t.Fatalf("cursor after bootstrap = %d, %v", cursor, err)
	}
	if after, err := store.MaxOpSeq(ctx); err != nil || after != maxSeq {
		t.Fatalf("relay operations after bootstrap = %d, %v, want %d", after, err, maxSeq)
	}

	// A second pass finds the snapshot and its own cursor in step.
	again, err := b.SyncOnce(ctx, client)
	if err != nil {
		t.Fatal(err)
	}
	if again.Bootstrapped || again.Pushed != 0 || again.Pulled != 0 {
		t.Fatalf("second sync = %+v", again)
	}
}

func TestSyncKeepsLocalDataInsteadOfBootstrapping(t *testing.T) {
	ctx := context.Background()
	store, client := newSnapshotRelay(t)

	a := newTestApp(t)
	if _, err := a.AddTodo(ctx, "from A", ""); err != nil {
		t.Fatal(err)
	}
	if _, err := a.SyncOnce(ctx, client); err != nil {
		t.Fatal(err)
	}
	before, err := store.MaxOpSeq(ctx)
	if err != nil {
		t.Fatal(err)
	}

	b := newTestApp(t)
	local, err := b.AddTodo(ctx, "from B", "")
	if err != nil {
		t.Fatal(err)
	}
	result, err := b.SyncOnce(ctx, client)
	if err != nil {
		t.Fatal(err)
	}
	if result.Bootstrapped {
		t.Fatal("a device with local work adopted the snapshot")
	}
	if got := allTodo(b, local); got == nil || got.Title != "from B" {
		t.Fatalf("local todo after sync = %+v", got)
	}
	after, err := store.MaxOpSeq(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if after <= before {
		t.Fatalf("local work never reached the relay: %d -> %d", before, after)
	}
}

func TestDecodeSnapshotRejectsMismatch(t *testing.T) {
	data, err := encodeSnapshot(snapshotPayload{
		Version: snapshotVersion, Seq: 4,
		Projects: []domain.Project{{ID: "p1", Name: "Inbox"}},
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := decodeSnapshot(data, 5); err == nil {
		t.Fatal("accepted a snapshot whose sequence does not match")
	}
	if _, err := decodeSnapshot([]byte("not gzip"), 4); err == nil {
		t.Fatal("accepted a snapshot that is not compressed JSON")
	}
	empty, err := encodeSnapshot(snapshotPayload{Version: snapshotVersion, Seq: 4})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := decodeSnapshot(empty, 4); err == nil {
		t.Fatal("accepted a snapshot with no projects")
	}
}
