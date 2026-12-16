package relay

import (
	"bytes"
	"context"
	"encoding/json"
	"log"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"

	"github.com/arkurl/Mallowen/internal/domain"
	protocol "github.com/arkurl/mallowen-protocol"
)

func TestRequestIDAndStructuredLogs(t *testing.T) {
	ctx := context.Background()
	store, err := OpenStore(ctx, filepath.Join(t.TempDir(), "relay.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = store.Close() })
	if _, err := store.AddDevice(ctx, "test", "macOS", "test-token"); err != nil {
		t.Fatal(err)
	}
	var buf bytes.Buffer
	server, err := New(store, filepath.Join(t.TempDir(), "blobs"), 0, log.New(&buf, "", 0))
	if err != nil {
		t.Fatal(err)
	}
	h := server.Handler()

	req := httptest.NewRequest(http.MethodGet, "/healthz", nil)
	req.Header.Set("X-Request-Id", "trace-123")
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if got := rec.Header().Get("X-Request-Id"); got != "trace-123" {
		t.Fatalf("X-Request-Id = %q, want trace-123", got)
	}

	req = httptest.NewRequest(http.MethodGet, "/healthz", nil)
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if got := rec.Header().Get("X-Request-Id"); len(got) != 16 {
		t.Fatalf("generated X-Request-Id = %q, want 16 hex chars", got)
	}

	lines := strings.Split(strings.TrimSpace(buf.String()), "\n")
	if len(lines) < 2 {
		t.Fatalf("log lines = %q", lines)
	}
	var entry map[string]any
	if err := json.Unmarshal([]byte(lines[0]), &entry); err != nil {
		t.Fatalf("log is not JSON: %v (%q)", err, lines[0])
	}
	if entry["msg"] != "request" || entry["request_id"] != "trace-123" || entry["status"] != float64(200) || entry["path"] != "/healthz" {
		t.Fatalf("log entry = %v", entry)
	}
}

func TestLogsRedactPairingSecrets(t *testing.T) {
	ctx := context.Background()
	store, err := OpenStore(ctx, filepath.Join(t.TempDir(), "relay.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = store.Close() })
	if _, err := store.AddDevice(ctx, "test", "macOS", "test-token"); err != nil {
		t.Fatal(err)
	}
	var buf bytes.Buffer
	server, err := New(store, filepath.Join(t.TempDir(), "blobs"), 0, log.New(&buf, "", 0))
	if err != nil {
		t.Fatal(err)
	}
	ts := httptest.NewServer(server.Handler())
	t.Cleanup(ts.Close)

	host := testClient(t, ts.URL, "test-token")
	created, err := host.CreatePairing(ctx, protocol.PairingRequest{
		DeviceName: "Mac", Platform: "macOS", PublicKey: testPublicKey(t),
	})
	if err != nil {
		t.Fatal(err)
	}
	joiner := testClient(t, ts.URL, "")
	if _, err := joiner.ClaimPairing(ctx, created.Code, protocol.PairingClaim{
		DeviceName: "Phone", Platform: "iOS", PublicKey: testPublicKey(t),
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := host.PairingStatus(ctx, created.PairingID); err != nil {
		t.Fatal(err)
	}
	logs := buf.String()
	if strings.Contains(logs, created.Code) {
		t.Fatalf("pairing code leaked in logs: %s", logs)
	}
	if strings.Contains(logs, created.PairingID) {
		t.Fatalf("pairing id leaked in logs: %s", logs)
	}
	for _, want := range []string{"/v1/pairings/{code}/claim", "/v1/pairings/{id}"} {
		if !strings.Contains(logs, want) {
			t.Fatalf("redacted path %q missing from logs: %s", want, logs)
		}
	}
}

func TestMetricsEndpoint(t *testing.T) {
	ctx := context.Background()
	store, err := OpenStore(ctx, filepath.Join(t.TempDir(), "relay.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = store.Close() })
	if _, err := store.AddDevice(ctx, "test", "macOS", "test-token"); err != nil {
		t.Fatal(err)
	}
	server, err := New(store, filepath.Join(t.TempDir(), "blobs"), 0, nil)
	if err != nil {
		t.Fatal(err)
	}
	ts := httptest.NewServer(server.Handler())
	t.Cleanup(ts.Close)
	client := testClient(t, ts.URL, "test-token")
	if _, err := client.PushOps(ctx, []domain.Op{todoOp("m1", "1000.0.mac")}); err != nil {
		t.Fatal(err)
	}
	if _, err := client.PullOps(ctx, 0, 10); err != nil {
		t.Fatal(err)
	}

	resp, err := http.Get(ts.URL + "/metrics")
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("metrics status = %d", resp.StatusCode)
	}
	var body bytes.Buffer
	if _, err := body.ReadFrom(resp.Body); err != nil {
		t.Fatal(err)
	}
	text := body.String()
	for _, want := range []string{
		"mallowen_relay_requests_total ",
		"mallowen_relay_ops_pushed_total 1",
		"mallowen_relay_ops_pulled_total 1",
		"mallowen_relay_up_seconds ",
	} {
		if !strings.Contains(text, want) {
			t.Fatalf("metrics missing %q:\n%s", want, text)
		}
	}
}
