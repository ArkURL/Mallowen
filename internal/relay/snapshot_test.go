package relay

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"testing"

	"github.com/arkurl/Mallowen/internal/domain"
)

func TestSnapshotRoundTrip(t *testing.T) {
	ctx := context.Background()
	store, _, ts, dir := newTestRelay(t, 0)
	client := testClient(t, ts.URL, "test-token")

	if _, err := client.SnapshotSeq(ctx); !apiStatus(err, 404) {
		t.Fatalf("empty snapshot error = %v", err)
	}
	// A snapshot cannot cover operations the relay has not received.
	if err := client.PutSnapshot(ctx, 1, []byte("rows")); !apiCode(err, 409, "snapshot_ahead") {
		t.Fatalf("ahead snapshot error = %v", err)
	}

	ops := make([]domain.Op, 0, 5)
	for i := 0; i < 5; i++ {
		ops = append(ops, todoOp(string(rune('a'+i)), "1000."+string(rune('0'+i))+".mac"))
	}
	if _, err := client.PushOps(ctx, ops); err != nil {
		t.Fatal(err)
	}
	want := []byte("gzipped rows")
	if err := client.PutSnapshot(ctx, 3, want); err != nil {
		t.Fatal(err)
	}
	seq, err := client.SnapshotSeq(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if seq != 3 {
		t.Fatalf("snapshot seq = %d", seq)
	}
	got, err := client.Snapshot(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if got.Seq != 3 || !bytes.Equal(got.Data, want) {
		t.Fatalf("snapshot = %d %q", got.Seq, got.Data)
	}

	// The covered operations are compacted, so an older cursor needs the
	// snapshot instead of a replay.
	if _, err := client.PullOps(ctx, 0, 100); !apiCode(err, 410, "snapshot_required") {
		t.Fatalf("pull before the snapshot error = %v", err)
	}
	pulled, err := client.PullOps(ctx, 3, 100)
	if err != nil {
		t.Fatal(err)
	}
	if len(pulled.Ops) != 2 || pulled.Next != 5 {
		t.Fatalf("tail = %d ops, next %d", len(pulled.Ops), pulled.Next)
	}
	if max, err := store.MaxOpSeq(ctx); err != nil || max != 5 {
		t.Fatalf("newest operation = %d, %v", max, err)
	}

	// An older upload cannot roll the workspace back.
	if err := client.PutSnapshot(ctx, 2, []byte("old rows")); !apiCode(err, 409, "snapshot_stale") {
		t.Fatalf("stale snapshot error = %v", err)
	}
	again, err := client.Snapshot(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if again.Seq != 3 || !bytes.Equal(again.Data, want) {
		t.Fatalf("snapshot after a stale upload = %d %q", again.Seq, again.Data)
	}
	// Only the newest file is kept.
	entries, err := os.ReadDir(filepath.Join(dir, "blobs", "snapshots"))
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 1 {
		t.Fatalf("snapshot files = %d", len(entries))
	}
}

func TestSnapshotRejectsBadRequests(t *testing.T) {
	ctx := context.Background()
	_, _, ts, _ := newTestRelay(t, 0)
	client := testClient(t, ts.URL, "test-token")
	if _, err := client.PushOps(ctx, []domain.Op{todoOp("a", "1000.0.mac")}); err != nil {
		t.Fatal(err)
	}

	if err := client.PutSnapshot(ctx, 0, []byte("rows")); err == nil {
		t.Fatal("accepted a snapshot without a sequence")
	}
	if err := client.PutSnapshot(ctx, 1, nil); err == nil {
		t.Fatal("accepted an empty snapshot")
	}
	anonymous := testClient(t, ts.URL, "")
	if err := anonymous.PutSnapshot(ctx, 1, []byte("rows")); !apiStatus(err, 401) {
		t.Fatalf("anonymous upload error = %v", err)
	}
	if _, err := anonymous.SnapshotSeq(ctx); !apiStatus(err, 401) {
		t.Fatalf("anonymous head error = %v", err)
	}
}
