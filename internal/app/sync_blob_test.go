package app

import (
	"bytes"
	"context"
	"net/http/httptest"
	"path/filepath"
	"testing"

	"github.com/arkurl/Mallowen/internal/relay"
	"github.com/arkurl/Mallowen/internal/syncer"
)

func TestSyncExchangeSyncsAttachmentBlobs(t *testing.T) {
	ctx := context.Background()
	a, svc := newTestAppWithAttachments(t)
	todo, err := a.AddTodo(ctx, "with picture", "")
	if err != nil {
		t.Fatal(err)
	}
	image := []byte("a shared picture")
	att, err := svc.Add(ctx, "shot.png", "image/png", image, 10, 20)
	if err != nil {
		t.Fatal(err)
	}
	if err := a.AddComment(ctx, todo, "![shot](mallowen://attachment/"+att.ID+")"); err != nil {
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

	if _, err := a.SyncExchange(ctx, client); err != nil {
		t.Fatal(err)
	}
	uploaded, err := client.GetBlob(ctx, att.Sha256)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(uploaded, image) {
		t.Fatalf("uploaded blob = %q", uploaded)
	}

	b, bsvc := newTestAppWithAttachments(t)
	if _, err := b.SyncExchange(ctx, client); err != nil {
		t.Fatal(err)
	}
	_, downloaded, err := bsvc.Get(ctx, att.ID)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(downloaded, image) {
		t.Fatalf("downloaded blob = %q", downloaded)
	}
}
