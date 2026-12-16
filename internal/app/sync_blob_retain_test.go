package app

import (
	"context"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"github.com/arkurl/Mallowen/internal/relay"
	"github.com/arkurl/Mallowen/internal/syncer"
)

// countingTransport counts attachment uploads and retain calls.
type countingTransport struct {
	base    http.RoundTripper
	mu      sync.Mutex
	puts    int
	retains int
	heads   int
}

func (t *countingTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	t.mu.Lock()
	if req.Method == http.MethodPut && strings.HasPrefix(req.URL.Path, "/v1/blobs/") {
		t.puts++
	}
	if req.Method == http.MethodHead && strings.HasPrefix(req.URL.Path, "/v1/blobs/") {
		t.heads++
	}
	if req.Method == http.MethodPost && req.URL.Path == "/v1/blobs/retain" {
		t.retains++
	}
	t.mu.Unlock()
	return t.base.RoundTrip(req)
}

func TestSyncSkipsStoredBlobUploads(t *testing.T) {
	ctx := context.Background()
	a, svc := newTestAppWithAttachments(t)
	if _, err := a.AddTodo(ctx, "with picture", ""); err != nil {
		t.Fatal(err)
	}
	image := []byte("a shared picture")
	if _, err := svc.Add(ctx, "shot.png", "image/png", image, 10, 20); err != nil {
		t.Fatal(err)
	}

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
	counter := &countingTransport{base: http.DefaultTransport}
	client.HTTP.Transport = counter

	if _, err := a.SyncOnce(ctx, client); err != nil {
		t.Fatal(err)
	}
	if counter.puts != 1 {
		t.Fatalf("first sync uploads = %d", counter.puts)
	}
	if counter.retains == 0 {
		t.Fatal("the first sync did not retain its attachments")
	}

	if _, err := a.SyncOnce(ctx, client); err != nil {
		t.Fatal(err)
	}
	if counter.puts != 1 {
		t.Fatalf("second sync re-uploaded blobs: %d", counter.puts)
	}
	if counter.heads != 1 {
		t.Fatalf("blob HEAD requests = %d, want 1 (cached after first check)", counter.heads)
	}
}
