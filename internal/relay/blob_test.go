package relay

import (
	"context"
	"net/http/httptest"
	"path/filepath"
	"testing"
	"time"
)

func newBlobRelay(t *testing.T, quota int64, grace time.Duration) (*Server, *httptest.Server) {
	t.Helper()
	ctx := context.Background()
	dir := t.TempDir()
	store, err := OpenStore(ctx, filepath.Join(dir, "relay.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = store.Close() })
	if _, err := store.AddDevice(ctx, "test", "macOS", "test-token"); err != nil {
		t.Fatal(err)
	}
	server, err := New(store, filepath.Join(dir, "blobs"), 0, nil)
	if err != nil {
		t.Fatal(err)
	}
	server.SetBlobQuota(quota)
	server.gcGrace = grace
	ts := httptest.NewServer(server.Handler())
	t.Cleanup(ts.Close)
	return server, ts
}

func TestBlobQuotaAndHead(t *testing.T) {
	ctx := context.Background()
	_, ts := newBlobRelay(t, 10, time.Hour)
	client := testClient(t, ts.URL, "test-token")

	first := []byte("123456")
	if err := client.PutBlob(ctx, blobHash(first), first); err != nil {
		t.Fatal(err)
	}
	if ok, err := client.HasBlob(ctx, blobHash(first)); err != nil || !ok {
		t.Fatalf("stored blob = %v, %v", ok, err)
	}
	if ok, err := client.HasBlob(ctx, blobHash([]byte("missing"))); err != nil || ok {
		t.Fatalf("missing blob = %v, %v", ok, err)
	}

	second := []byte("abcdef")
	if err := client.PutBlob(ctx, blobHash(second), second); !apiCode(err, 413, "quota_exceeded") {
		t.Fatalf("over-quota upload error = %v", err)
	}
	// Re-uploading a stored blob stays allowed when the quota is full.
	if err := client.PutBlob(ctx, blobHash(first), first); err != nil {
		t.Fatalf("repeat upload error = %v", err)
	}
}

func TestRetainPrunesUnusedBlobs(t *testing.T) {
	ctx := context.Background()
	server, ts := newBlobRelay(t, 0, time.Millisecond)
	client := testClient(t, ts.URL, "test-token")

	kept, dropped := []byte("kept"), []byte("dropped")
	keptSHA, droppedSHA := blobHash(kept), blobHash(dropped)
	if err := client.PutBlob(ctx, keptSHA, kept); err != nil {
		t.Fatal(err)
	}
	if err := client.PutBlob(ctx, droppedSHA, dropped); err != nil {
		t.Fatal(err)
	}
	time.Sleep(3 * time.Millisecond)

	if err := client.RetainBlobs(ctx, []string{keptSHA}); err != nil {
		t.Fatal(err)
	}
	if _, err := client.GetBlob(ctx, droppedSHA); !apiStatus(err, 404) {
		t.Fatalf("unused blob error = %v", err)
	}
	if _, err := client.GetBlob(ctx, keptSHA); err != nil {
		t.Fatalf("retained blob error = %v", err)
	}
	used, err := server.store.BlobBytes(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if used != int64(len(kept)) {
		t.Fatalf("blob bytes = %d", used)
	}
}
