package app

import (
	"bytes"
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"path/filepath"
	"strings"
	"testing"

	"github.com/arkurl/Mallowen/internal/e2ee"
	"github.com/arkurl/Mallowen/internal/relay"
	"github.com/arkurl/Mallowen/internal/syncer"
)

func newE2EERelay(t *testing.T) (*relay.Store, *httptest.Server) {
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
	return store, ts
}

func testKeyring(t *testing.T) *e2ee.Keyring {
	t.Helper()
	key, err := e2ee.GenerateKey()
	if err != nil {
		t.Fatal(err)
	}
	return e2ee.NewKeyring(1, key)
}

func TestE2EESyncEncryptsOpsBlobsAndSnapshots(t *testing.T) {
	ctx := context.Background()
	store, ts := newE2EERelay(t)
	ring := testKeyring(t)

	a, asvc := newTestAppWithAttachments(t)
	todo, err := a.AddTodo(ctx, "secret alpha plan", "")
	if err != nil {
		t.Fatal(err)
	}
	image := []byte("a private picture")
	att, err := asvc.Add(ctx, "shot.png", "image/png", image, 10, 20)
	if err != nil {
		t.Fatal(err)
	}
	if err := a.AddComment(ctx, todo, "![shot](mallowen://attachment/"+att.ID+")"); err != nil {
		t.Fatal(err)
	}

	clientA, err := syncer.NewClient(ts.URL, "token")
	if err != nil {
		t.Fatal(err)
	}
	clientA.Keyring = ring
	if _, err := a.SyncExchange(ctx, clientA); err != nil {
		t.Fatal(err)
	}

	plain, err := syncer.NewClient(ts.URL, "token")
	if err != nil {
		t.Fatal(err)
	}
	// The first sync uploads a snapshot, which the relay stores as ciphertext.
	info, err := store.LatestSnapshot(ctx)
	if err != nil {
		t.Fatal(err)
	}
	snap, err := plain.Snapshot(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if !e2ee.IsEncrypted(snap.Data) || bytes.Contains(snap.Data, []byte("secret alpha")) {
		t.Fatal("snapshot on the relay is not encrypted")
	}
	if _, err := ring.Decrypt(snap.Data); err != nil {
		t.Fatalf("keyring could not decrypt snapshot: %v", err)
	}

	// A new edit after the snapshot stays in the operation log as a sealed
	// value, so the relay never sees the title.
	if _, err := a.AddTodo(ctx, "secret beta plan", ""); err != nil {
		t.Fatal(err)
	}
	if _, err := a.SyncExchange(ctx, clientA); err != nil {
		t.Fatal(err)
	}
	pulled, err := plain.PullOps(ctx, info.Seq, 500)
	if err != nil {
		t.Fatal(err)
	}
	if len(pulled.Ops) == 0 {
		t.Fatal("no ops reached the relay")
	}
	for _, op := range pulled.Ops {
		if strings.Contains(op.Value, "secret beta") {
			t.Fatalf("relay saw plaintext op value: %+v", op)
		}
		if !strings.HasPrefix(op.Value, `{"e2ee":"`) {
			t.Fatalf("op value is not an E2EE wrapper: %+v", op)
		}
	}

	// Blobs are stored under keyed names with encrypted bytes.
	blobKey, err := ring.BlobKey(att.Sha256)
	if err != nil {
		t.Fatal(err)
	}
	req, err := http.NewRequest(http.MethodGet, ts.URL+"/v1/blobs/"+url.PathEscape(blobKey), nil)
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Authorization", "Bearer token")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	rawBlob, err := io.ReadAll(resp.Body)
	_ = resp.Body.Close()
	if err != nil {
		t.Fatal(err)
	}
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("blob status = %d", resp.StatusCode)
	}
	if bytes.Equal(rawBlob, image) || bytes.Contains(rawBlob, image) || !e2ee.IsEncrypted(rawBlob) {
		t.Fatal("relay stored the blob in plaintext")
	}
	if _, err := plain.GetBlob(ctx, att.Sha256); err == nil {
		t.Fatal("relay still serves the blob under its plaintext hash")
	}

	// A second device with the same keyring converges, including the blob.
	b, bsvc := newTestAppWithAttachments(t)
	clientB, err := syncer.NewClient(ts.URL, "token")
	if err != nil {
		t.Fatal(err)
	}
	clientB.Keyring = ring
	if _, err := b.SyncOnce(ctx, clientB); err != nil {
		t.Fatal(err)
	}
	if got := b.Todo(todo); got == nil || got.Title != "secret alpha plan" {
		t.Fatalf("B todo = %+v", got)
	}
	foundBeta := false
	for _, got := range b.AllTodos {
		if got.Title == "secret beta plan" {
			foundBeta = true
		}
	}
	if !foundBeta {
		t.Fatal("B missed the op pulled after the snapshot")
	}
	_, downloaded, err := bsvc.Get(ctx, att.ID)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(downloaded, image) {
		t.Fatalf("B downloaded blob = %q", downloaded)
	}

	// A manually rebuilt snapshot is encrypted too.
	if err := a.RebuildSnapshot(ctx, clientA); err != nil {
		t.Fatal(err)
	}
	snap, err = plain.Snapshot(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if !e2ee.IsEncrypted(snap.Data) || bytes.Contains(snap.Data, []byte("secret beta")) {
		t.Fatal("rebuilt snapshot on the relay is not encrypted")
	}
}

func TestE2EERejectsWrongKey(t *testing.T) {
	ctx := context.Background()
	_, ts := newE2EERelay(t)
	ring := testKeyring(t)
	a := newTestApp(t)
	if _, err := a.AddTodo(ctx, "secret", ""); err != nil {
		t.Fatal(err)
	}
	clientA, err := syncer.NewClient(ts.URL, "token")
	if err != nil {
		t.Fatal(err)
	}
	clientA.Keyring = ring
	if _, err := a.SyncExchange(ctx, clientA); err != nil {
		t.Fatal(err)
	}

	b := newTestApp(t)
	wrong, err := syncer.NewClient(ts.URL, "token")
	if err != nil {
		t.Fatal(err)
	}
	wrong.Keyring = testKeyring(t)
	if _, err := b.SyncOnce(ctx, wrong); err == nil {
		t.Fatal("a device with the wrong key decrypted the workspace")
	}
}
