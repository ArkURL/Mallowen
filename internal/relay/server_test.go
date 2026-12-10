package relay

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/arkurl/Mallowen/internal/domain"
	"github.com/arkurl/Mallowen/internal/syncer"
)

func newTestRelay(t *testing.T, maxBlob int64) (*Store, Device, *httptest.Server, string) {
	t.Helper()
	ctx := context.Background()
	dir := t.TempDir()
	store, err := OpenStore(ctx, filepath.Join(dir, "relay.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = store.Close() })
	device, err := store.AddDevice(ctx, "test", "macOS", "test-token")
	if err != nil {
		t.Fatal(err)
	}
	server, err := New(store, filepath.Join(dir, "blobs"), maxBlob, nil)
	if err != nil {
		t.Fatal(err)
	}
	ts := httptest.NewServer(server.Handler())
	t.Cleanup(ts.Close)
	return store, device, ts, dir
}

func testClient(t *testing.T, url, token string) *syncer.Client {
	t.Helper()
	client, err := syncer.NewClient(url, token)
	if err != nil {
		t.Fatal(err)
	}
	return client
}

func todoOp(id, hlc string) domain.Op {
	return domain.Op{
		ID: id, DeviceID: "client", Entity: "todo", EntityID: "t1",
		Field: "title", Value: "\"task\"", HLC: hlc, CreatedAt: 10,
	}
}

func TestPushPullAndRetry(t *testing.T) {
	ctx := context.Background()
	store, _, ts, _ := newTestRelay(t, 0)
	client := testClient(t, ts.URL, "test-token")

	ops := []domain.Op{todoOp("a", "1000.0.mac"), todoOp("b", "1000.1.mac")}
	result, err := client.PushOps(ctx, ops)
	if err != nil {
		t.Fatal(err)
	}
	if len(result.Accepted) != 2 || result.Accepted[0].Seq != 1 || result.Accepted[1].Seq != 2 {
		t.Fatalf("accepted = %+v", result.Accepted)
	}
	// Retrying the same push is safe and returns the same sequences.
	again, err := client.PushOps(ctx, ops)
	if err != nil {
		t.Fatal(err)
	}
	if len(again.Accepted) != 2 || again.Accepted[0].Seq != 1 || again.Accepted[1].Seq != 2 {
		t.Fatalf("retry accepted = %+v", again.Accepted)
	}

	pulled, err := client.PullOps(ctx, 0, 10)
	if err != nil {
		t.Fatal(err)
	}
	if len(pulled.Ops) != 2 || pulled.Next != 2 || pulled.HasMore {
		t.Fatalf("pull = %+v", pulled)
	}
	if pulled.Ops[0].ID != "a" || pulled.Ops[0].ServerSeq != 1 || pulled.Ops[1].ID != "b" {
		t.Fatalf("ops = %+v", pulled.Ops)
	}
	device, err := store.Authenticate(ctx, "test-token")
	if err != nil {
		t.Fatal(err)
	}
	if pulled.Ops[0].DeviceID != device.ID {
		t.Fatalf("device = %q, want %q", pulled.Ops[0].DeviceID, device.ID)
	}
	empty, err := client.PullOps(ctx, 2, 10)
	if err != nil {
		t.Fatal(err)
	}
	if len(empty.Ops) != 0 || empty.Next != 2 || empty.HasMore {
		t.Fatalf("empty pull = %+v", empty)
	}
}

func TestPushRejectsInvalidOps(t *testing.T) {
	ctx := context.Background()
	_, _, ts, _ := newTestRelay(t, 0)
	client := testClient(t, ts.URL, "test-token")

	bad := []domain.Op{
		todoOp("bad-hlc", "not-a-hlc"),
		{ID: "bad-entity", Entity: "bogus", EntityID: "t1", Field: "title", Value: "\"x\"", HLC: "1000.0.mac"},
		{ID: "", Entity: "todo", EntityID: "t1", Field: "title", Value: "\"x\"", HLC: "1000.0.mac"},
		{ID: "bad-value", Entity: "todo", EntityID: "t1", Field: "title", Value: "not json", HLC: "1000.0.mac"},
	}
	ops := append([]domain.Op{todoOp("good", "1001.0.mac")}, bad...)
	result, err := client.PushOps(ctx, ops)
	if err != nil {
		t.Fatal(err)
	}
	if len(result.Accepted) != 1 || result.Accepted[0].ID != "good" || len(result.Rejected) != len(bad) {
		t.Fatalf("result = %+v", result)
	}
	pulled, err := client.PullOps(ctx, 0, 10)
	if err != nil {
		t.Fatal(err)
	}
	if len(pulled.Ops) != 1 || pulled.Ops[0].ID != "good" {
		t.Fatalf("pulled = %+v", pulled.Ops)
	}
}

func TestPullPagination(t *testing.T) {
	ctx := context.Background()
	_, _, ts, _ := newTestRelay(t, 0)
	client := testClient(t, ts.URL, "test-token")
	ops := make([]domain.Op, 0, 5)
	for i, id := range []string{"a", "b", "c", "d", "e"} {
		ops = append(ops, todoOp(id, "2000."+string(rune('0'+i))+".mac"))
	}
	if _, err := client.PushOps(ctx, ops); err != nil {
		t.Fatal(err)
	}
	first, err := client.PullOps(ctx, 0, 2)
	if err != nil {
		t.Fatal(err)
	}
	if len(first.Ops) != 2 || !first.HasMore || first.Next != 2 {
		t.Fatalf("first = %+v", first)
	}
	second, err := client.PullOps(ctx, first.Next, 2)
	if err != nil {
		t.Fatal(err)
	}
	if len(second.Ops) != 2 || !second.HasMore || second.Next != 4 {
		t.Fatalf("second = %+v", second)
	}
	last, err := client.PullOps(ctx, second.Next, 2)
	if err != nil {
		t.Fatal(err)
	}
	if len(last.Ops) != 1 || last.HasMore || last.Next != 5 {
		t.Fatalf("last = %+v", last)
	}
}

func TestAuth(t *testing.T) {
	ctx := context.Background()
	store, device, ts, _ := newTestRelay(t, 0)
	op := []domain.Op{todoOp("a", "3000.0.mac")}

	noToken := testClient(t, ts.URL, "")
	if _, err := noToken.PushOps(ctx, op); !apiStatus(err, http.StatusUnauthorized) {
		t.Fatalf("missing token error = %v", err)
	}
	badToken := testClient(t, ts.URL, "wrong")
	if _, err := badToken.PullOps(ctx, 0, 10); !apiStatus(err, http.StatusUnauthorized) {
		t.Fatalf("bad token error = %v", err)
	}
	if err := store.RevokeDevice(ctx, device.ID); err != nil {
		t.Fatal(err)
	}
	revoked := testClient(t, ts.URL, "test-token")
	if _, err := revoked.PullOps(ctx, 0, 10); !apiStatus(err, http.StatusForbidden) {
		t.Fatalf("revoked error = %v", err)
	}
}

func TestBlobPutGetAndLimits(t *testing.T) {
	ctx := context.Background()
	_, _, ts, dir := newTestRelay(t, 8)
	client := testClient(t, ts.URL, "test-token")

	data := []byte("picture")
	sha := blobHash(data)
	if err := client.PutBlob(ctx, sha, data); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(dir, "blobs", sha[:2], sha)
	if got, err := os.ReadFile(path); err != nil || string(got) != string(data) {
		t.Fatalf("stored blob = %q, %v", got, err)
	}
	got, err := client.GetBlob(ctx, sha)
	if err != nil {
		t.Fatal(err)
	}
	if string(got) != string(data) {
		t.Fatalf("downloaded blob = %q", got)
	}
	// Uploading the same bytes again is idempotent.
	if err := client.PutBlob(ctx, sha, data); err != nil {
		t.Fatal(err)
	}

	wrong := strings.Repeat("0", 64)
	if err := client.PutBlob(ctx, wrong, data); !apiCode(err, http.StatusBadRequest, "blob_hash_mismatch") {
		t.Fatalf("wrong hash error = %v", err)
	}
	large := []byte("123456789")
	if err := client.PutBlob(ctx, blobHash(large), large); !apiCode(err, http.StatusRequestEntityTooLarge, "payload_too_large") {
		t.Fatalf("large blob error = %v", err)
	}
	if _, err := client.GetBlob(ctx, strings.Repeat("a", 64)); !apiStatus(err, http.StatusNotFound) {
		t.Fatalf("missing blob error = %v", err)
	}
}

func TestSnapshotUnavailable(t *testing.T) {
	ctx := context.Background()
	_, _, ts, _ := newTestRelay(t, 0)
	client := testClient(t, ts.URL, "test-token")
	if _, err := client.Snapshot(ctx); !apiCode(err, http.StatusNotFound, "not_found") {
		t.Fatalf("snapshot error = %v", err)
	}
}

func TestHealthAndUnknownPath(t *testing.T) {
	_, _, ts, _ := newTestRelay(t, 0)
	resp, err := http.Get(ts.URL + "/healthz")
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("health status = %d", resp.StatusCode)
	}
	resp2, err := http.Get(ts.URL + "/nope")
	if err != nil {
		t.Fatal(err)
	}
	defer resp2.Body.Close()
	if resp2.StatusCode != http.StatusNotFound || resp2.Header.Get("Content-Type") != "application/json" {
		t.Fatalf("unknown path = %d %q", resp2.StatusCode, resp2.Header.Get("Content-Type"))
	}
}

func TestPushBodyLimit(t *testing.T) {
	ctx := context.Background()
	_, _, ts, _ := newTestRelay(t, 0)
	client := testClient(t, ts.URL, "test-token")
	ops := make([]domain.Op, 0, 501)
	for i := 0; i < 501; i++ {
		ops = append(ops, todoOp(string(rune('a'+i%26))+"-"+string(rune('0'+i/26)), "4000."+string(rune('0'+i%10))+".mac"))
	}
	if _, err := client.PushOps(ctx, ops); !apiCode(err, http.StatusBadRequest, "invalid_request") {
		t.Fatalf("too many ops error = %v", err)
	}
}

func TestStoreKeepsWorkspace(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "relay.db")
	store, err := OpenStore(ctx, path)
	if err != nil {
		t.Fatal(err)
	}
	want := store.WorkspaceID()
	if err := store.Close(); err != nil {
		t.Fatal(err)
	}
	store, err = OpenStore(ctx, path)
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	if got := store.WorkspaceID(); got != want {
		t.Fatalf("workspace = %q, want %q", got, want)
	}
}

func apiStatus(err error, status int) bool {
	var api *syncer.APIError
	return errors.As(err, &api) && api.StatusCode == status
}

func apiCode(err error, status int, code string) bool {
	var api *syncer.APIError
	return errors.As(err, &api) && api.StatusCode == status && api.Code == code
}
