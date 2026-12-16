package relay

import (
	"context"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"testing"

	protocol "github.com/arkurl/mallowen-protocol"
)

func newLimitedRelay(t *testing.T, api, pair *rateLimiter) *httptest.Server {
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
	server.apiLimit = api
	server.pairLimit = pair
	ts := httptest.NewServer(server.Handler())
	t.Cleanup(ts.Close)
	return ts
}

func TestPairingClaimsAreRateLimited(t *testing.T) {
	ts := newLimitedRelay(t, nil, newRateLimiter(0, 2))
	client := testClient(t, ts.URL, "")
	claim := protocol.PairingClaim{DeviceName: "phone", Platform: "iOS"}

	for i := 0; i < 2; i++ {
		if _, err := client.ClaimPairing(context.Background(), "UNKNOWN1", claim); !apiStatus(err, 404) {
			t.Fatalf("claim %d error = %v", i+1, err)
		}
	}
	if _, err := client.ClaimPairing(context.Background(), "UNKNOWN1", claim); !apiCode(err, 429, "rate_limited") {
		t.Fatalf("third claim error = %v", err)
	}
}

func TestPairingClaimsPerCodeAreRateLimited(t *testing.T) {
	ctx := context.Background()
	_, _, ts, _ := newTestRelay(t, 0)
	client := testClient(t, ts.URL, "")
	claim := protocol.PairingClaim{DeviceName: "phone", Platform: "iOS"}
	for i := 0; i < 5; i++ {
		if _, err := client.ClaimPairing(ctx, "UNKNOWN1", claim); !apiStatus(err, 404) {
			t.Fatalf("claim %d error = %v", i+1, err)
		}
	}
	if _, err := client.ClaimPairing(ctx, "UNKNOWN1", claim); !apiCode(err, 429, "rate_limited") {
		t.Fatalf("sixth claim on one code error = %v", err)
	}
}

func TestPairingCompletePollingIsNotRateLimited(t *testing.T) {
	ctx := context.Background()
	_, _, ts, _ := newTestRelay(t, 0)
	host := testClient(t, ts.URL, "test-token")
	created, err := host.CreatePairing(ctx, protocol.PairingRequest{
		DeviceName: "Mac", Platform: "macOS", PublicKey: testPublicKey(t),
	})
	if err != nil {
		t.Fatal(err)
	}
	joiner := testClient(t, ts.URL, "")
	joined, err := joiner.ClaimPairing(ctx, created.Code, protocol.PairingClaim{
		DeviceName: "Phone", Platform: "iOS", PublicKey: testPublicKey(t),
	})
	if err != nil {
		t.Fatal(err)
	}
	// A joining device polls complete about once a second while waiting for
	// confirmation; it must not exhaust the claim rate limit.
	for i := 0; i < 15; i++ {
		if _, err := joiner.CompletePairing(ctx, joined.PairingID, joined.ClaimToken); !apiStatus(err, http.StatusConflict) {
			t.Fatalf("complete poll %d error = %v", i+1, err)
		}
	}
}

func TestAuthenticatedRequestsAreRateLimited(t *testing.T) {
	ts := newLimitedRelay(t, newRateLimiter(0, 2), nil)
	client := testClient(t, ts.URL, "test-token")

	for i := 0; i < 2; i++ {
		if _, err := client.PullOps(context.Background(), 0, 10); err != nil {
			t.Fatalf("pull %d error = %v", i+1, err)
		}
	}
	if _, err := client.PullOps(context.Background(), 0, 10); !apiCode(err, 429, "rate_limited") {
		t.Fatalf("third pull error = %v", err)
	}
}
