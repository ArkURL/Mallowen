package relay

import (
	"context"
	"net/http/httptest"
	"path/filepath"
	"testing"

	"github.com/arkurl/Mallowen/internal/syncer"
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
	claim := syncer.PairingClaim{DeviceName: "phone", Platform: "iOS"}

	for i := 0; i < 2; i++ {
		if _, err := client.ClaimPairing(context.Background(), "UNKNOWN1", claim); !apiStatus(err, 404) {
			t.Fatalf("claim %d error = %v", i+1, err)
		}
	}
	if _, err := client.ClaimPairing(context.Background(), "UNKNOWN1", claim); !apiCode(err, 429, "rate_limited") {
		t.Fatalf("third claim error = %v", err)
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
