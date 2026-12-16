package syncer

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/arkurl/Mallowen/internal/e2ee"
	protocol "github.com/arkurl/mallowen-protocol"
)

func testKeyring(t *testing.T) *e2ee.Keyring {
	t.Helper()
	key, err := e2ee.GenerateKey()
	if err != nil {
		t.Fatal(err)
	}
	return e2ee.NewKeyring(1, key)
}

func sha256Hex(data []byte) string {
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:])
}

func TestKeyringRejectsPlaintextDowngrade(t *testing.T) {
	ring := testKeyring(t)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Method == http.MethodGet && r.URL.Path == "/v1/ops":
			_ = json.NewEncoder(w).Encode(protocol.PullResult{
				Ops: []protocol.Op{{
					ID: "r1", Entity: "todo", EntityID: "t", Field: "title",
					Value: `"plaintext title"`, HLC: "2.0.other", ServerSeq: 1,
				}},
				Next: 1,
			})
		case r.Method == http.MethodGet && r.URL.Path == "/v1/snapshot":
			w.Header().Set(protocol.SnapshotSeqHeader, "4")
			_, _ = w.Write([]byte("plaintext snapshot"))
		case r.Method == http.MethodGet && strings.HasPrefix(r.URL.Path, "/v1/blobs/"):
			_, _ = w.Write([]byte("plaintext blob"))
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	client, err := NewClient(srv.URL, "tok")
	if err != nil {
		t.Fatal(err)
	}
	client.Keyring = ring

	if _, err := client.PullOps(context.Background(), 0, 10); err == nil || !strings.Contains(err.Error(), "plaintext") {
		t.Fatalf("plaintext op accepted: %v", err)
	}
	if _, err := client.Snapshot(context.Background()); err == nil || !strings.Contains(err.Error(), "plaintext") {
		t.Fatalf("plaintext snapshot accepted: %v", err)
	}
	if _, err := client.GetBlob(context.Background(), sha256Hex([]byte("blob"))); err == nil || !strings.Contains(err.Error(), "plaintext") {
		t.Fatalf("plaintext blob accepted: %v", err)
	}
}

func TestGetBlobVerifiesPlaintextHash(t *testing.T) {
	good := []byte("good attachment")
	sha := sha256Hex(good)
	serve := func(body []byte) *httptest.Server {
		return httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			_, _ = w.Write(body)
		}))
	}

	// Plaintext clients verify the downloaded bytes too.
	bad := serve([]byte("tampered attachment"))
	defer bad.Close()
	plain, err := NewClient(bad.URL, "tok")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := plain.GetBlob(context.Background(), sha); err == nil || !strings.Contains(err.Error(), "content hash") {
		t.Fatalf("plaintext blob mismatch error = %v", err)
	}

	// Encrypted blobs are verified after decryption.
	ring := testKeyring(t)
	sealed, err := ring.Encrypt([]byte("tampered attachment"))
	if err != nil {
		t.Fatal(err)
	}
	badEncrypted := serve(sealed)
	defer badEncrypted.Close()
	enc, err := NewClient(badEncrypted.URL, "tok")
	if err != nil {
		t.Fatal(err)
	}
	enc.Keyring = ring
	if _, err := enc.GetBlob(context.Background(), sha); err == nil || !strings.Contains(err.Error(), "content hash") {
		t.Fatalf("encrypted blob mismatch error = %v", err)
	}

	// The matching bytes still succeed.
	okServer := serve(good)
	defer okServer.Close()
	ok, err := NewClient(okServer.URL, "tok")
	if err != nil {
		t.Fatal(err)
	}
	got, err := ok.GetBlob(context.Background(), sha)
	if err != nil || string(got) != string(good) {
		t.Fatalf("valid blob = %q, %v", got, err)
	}
}
