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
	_, _, ts, dir := newTestRelay(t, 0)
	client := testClient(t, ts.URL, "test-token")

	if _, err := client.SnapshotSeq(ctx); !apiStatus(err, 404) {
		t.Fatalf("empty snapshot error = %v", err)
	}
	// A snapshot cannot cover operations the relay has not received.
	if err := client.PutSnapshot(ctx, 1, []byte("rows")); !apiCode(err, 409, "snapshot_ahead") {
		t.Fatalf("ahead snapshot error = %v", err)
	}

	if _, err := client.PushOps(ctx, []domain.Op{todoOp("a", "1000.0.mac"), todoOp("b", "1000.1.mac")}); err != nil {
		t.Fatal(err)
	}
	want := []byte("gzipped rows")
	if err := client.PutSnapshot(ctx, 2, want); err != nil {
		t.Fatal(err)
	}
	seq, err := client.SnapshotSeq(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if seq != 2 {
		t.Fatalf("snapshot seq = %d", seq)
	}
	got, err := client.Snapshot(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if got.Seq != 2 || !bytes.Equal(got.Data, want) {
		t.Fatalf("snapshot = %d %q", got.Seq, got.Data)
	}

	// An older upload cannot roll the workspace back.
	if err := client.PutSnapshot(ctx, 1, []byte("old rows")); !apiCode(err, 409, "snapshot_stale") {
		t.Fatalf("stale snapshot error = %v", err)
	}
	again, err := client.Snapshot(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if again.Seq != 2 || !bytes.Equal(again.Data, want) {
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
