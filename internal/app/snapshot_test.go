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
	if seq == 0 {
		t.Fatal("the first sync uploaded no snapshot")
	}
	// Operations the snapshot covers are compacted on the relay.
	if max, err := store.MaxOpSeq(ctx); err != nil || max != 0 {
		t.Fatalf("operations after compaction = %d, %v", max, err)
	}

	b := newTestApp(t)
	result, err := b.SyncOnce(ctx, client)
	if err != nil {
		t.Fatal(err)
	}
	if !result.Adopted {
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
	if after, err := store.MaxOpSeq(ctx); err != nil || after != 0 {
		t.Fatalf("relay operations after bootstrap = %d, %v, want 0", after, err)
	}

	// A second pass finds the snapshot and its own cursor in step.
	again, err := b.SyncOnce(ctx, client)
	if err != nil {
		t.Fatal(err)
	}
	if again.Adopted || again.Pushed != 0 || again.Pulled != 0 {
		t.Fatalf("second sync = %+v", again)
	}
}

func TestSyncPushesLocalWorkBeforeAdopting(t *testing.T) {
	ctx := context.Background()
	store, client := newSnapshotRelay(t)

	a := newTestApp(t)
	remote, err := a.AddTodo(ctx, "from A", "")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := a.SyncOnce(ctx, client); err != nil {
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
	// The device had work of its own, so it pushed that first and only then
	// adopted the snapshot to reach the compacted tail.
	if !result.Adopted {
		t.Fatal("the device never adopted the snapshot")
	}
	if result.Pushed == 0 {
		t.Fatal("local work was not pushed")
	}
	for _, id := range []string{local, remote} {
		if got := allTodo(b, id); got == nil {
			t.Fatalf("todo %s is missing after sync", id)
		}
	}
	if after, err := store.MaxOpSeq(ctx); err != nil || after == 0 {
		t.Fatalf("local work never reached the relay: %d, %v", after, err)
	}
}

func TestSyncRecoversFromCompactedLog(t *testing.T) {
	old := snapshotInterval
	snapshotInterval = 1
	defer func() { snapshotInterval = old }()

	ctx := context.Background()
	_, client := newSnapshotRelay(t)

	a := newTestApp(t)
	if _, err := a.AddTodo(ctx, "first from A", ""); err != nil {
		t.Fatal(err)
	}
	if _, err := a.SyncOnce(ctx, client); err != nil {
		t.Fatal(err)
	}

	b := newTestApp(t)
	if _, err := b.SyncOnce(ctx, client); err != nil {
		t.Fatal(err)
	}
	offline, err := b.AddTodo(ctx, "offline on B", "")
	if err != nil {
		t.Fatal(err)
	}

	// A writes again and uploads a snapshot past B's cursor, which compacts
	// the operations B has not pulled.
	if _, err := a.AddTodo(ctx, "second from A", ""); err != nil {
		t.Fatal(err)
	}
	if _, err := a.SyncOnce(ctx, client); err != nil {
		t.Fatal(err)
	}
	snapSeq, err := client.SnapshotSeq(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if cursor, err := b.store.SyncCursor(ctx); err != nil || cursor >= snapSeq {
		t.Fatalf("B cursor = %d, snapshot = %d, %v", cursor, snapSeq, err)
	}

	result, err := b.SyncOnce(ctx, client)
	if err != nil {
		t.Fatal(err)
	}
	if !result.Adopted {
		t.Fatal("B did not recover from the compacted log")
	}
	for _, title := range []string{"first from A", "second from A", "offline on B"} {
		found := false
		for _, todo := range b.AllTodos {
			if todo.Title == title {
				found = true
			}
		}
		if !found {
			t.Fatalf("todo %q is missing after recovery: %+v", title, b.AllTodos)
		}
	}
	if got := allTodo(b, offline); got == nil || got.Title != "offline on B" {
		t.Fatalf("offline todo = %+v", got)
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

func TestRebuildSnapshotUploadsImmediately(t *testing.T) {
	ctx := context.Background()
	_, client := newSnapshotRelay(t)
	a := newTestApp(t)
	if _, err := a.AddTodo(ctx, "first", ""); err != nil {
		t.Fatal(err)
	}
	if n, err := a.PendingCount(ctx); err != nil || n == 0 {
		t.Fatalf("pending before sync = %d, %v", n, err)
	}
	if _, err := a.SyncOnce(ctx, client); err != nil {
		t.Fatal(err)
	}
	if n, err := a.PendingCount(ctx); err != nil || n != 0 {
		t.Fatalf("pending after sync = %d, %v", n, err)
	}
	first, err := client.SnapshotSeq(ctx)
	if err != nil || first == 0 {
		t.Fatalf("initial snapshot seq = %d, %v", first, err)
	}
	// One more edit and sync stays below snapshotInterval, so no snapshot
	// is written until the manual rebuild.
	if _, err := a.AddTodo(ctx, "second", ""); err != nil {
		t.Fatal(err)
	}
	if _, err := a.SyncOnce(ctx, client); err != nil {
		t.Fatal(err)
	}
	if seq, err := client.SnapshotSeq(ctx); err != nil || seq != first {
		t.Fatalf("snapshot advanced without rebuild: %d, %v", seq, err)
	}
	if err := a.RebuildSnapshot(ctx, client); err != nil {
		t.Fatal(err)
	}
	if seq, err := client.SnapshotSeq(ctx); err != nil || seq <= first {
		t.Fatalf("rebuilt snapshot seq = %d, %v (want > %d)", seq, err, first)
	}
	// Rebuilding at the same cursor again must also succeed.
	if err := a.RebuildSnapshot(ctx, client); err != nil {
		t.Fatalf("rebuild at same seq: %v", err)
	}
}
