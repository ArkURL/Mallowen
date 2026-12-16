package syncer

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/arkurl/Mallowen/internal/domain"
	protocol "github.com/arkurl/mallowen-protocol"
)

func TestPushOps(t *testing.T) {
	var got protocol.PushRequest
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost || r.URL.Path != "/v1/ops" {
			t.Errorf("request = %s %s", r.Method, r.URL.Path)
		}
		if r.Header.Get("Authorization") != "Bearer test-token" {
			t.Errorf("authorization = %q", r.Header.Get("Authorization"))
		}
		if err := json.NewDecoder(r.Body).Decode(&got); err != nil {
			t.Errorf("decode: %v", err)
		}
		_ = json.NewEncoder(w).Encode(protocol.PushResult{Accepted: []protocol.OpSeq{{ID: "a", Seq: 7}}})
	}))
	defer srv.Close()

	client, err := NewClient(srv.URL+"/", "test-token")
	if err != nil {
		t.Fatal(err)
	}
	result, err := client.PushOps(context.Background(), []domain.Op{
		{ID: "a", DeviceID: "mac", Entity: "todo", EntityID: "t1", Field: "title", Value: `"hello"`, HLC: "1.0.mac", CreatedAt: 10},
		{ID: "remote", Remote: true},
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(got.Ops) != 1 || got.Ops[0].ID != "a" || got.Ops[0].Value != `"hello"` {
		t.Fatalf("pushed = %+v", got)
	}
	if len(result.Accepted) != 1 || result.Accepted[0].Seq != 7 {
		t.Fatalf("result = %+v", result)
	}
}

func TestPullOps(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet || r.URL.Path != "/v1/ops" {
			t.Errorf("request = %s %s", r.Method, r.URL.Path)
		}
		if r.URL.Query().Get("since") != "5" || r.URL.Query().Get("limit") != "100" {
			t.Errorf("query = %q", r.URL.RawQuery)
		}
		_ = json.NewEncoder(w).Encode(protocol.PullResult{
			Ops:     []protocol.Op{{ID: "r1", Entity: "todo", EntityID: "t", Field: "title", Value: `"x"`, HLC: "2.0.other", ServerSeq: 6}},
			Next:    6,
			HasMore: false,
		})
	}))
	defer srv.Close()

	client, err := NewClient(srv.URL, "tok")
	if err != nil {
		t.Fatal(err)
	}
	result, err := client.PullOps(context.Background(), 5, 100)
	if err != nil {
		t.Fatal(err)
	}
	if result.Next != 6 || len(result.Ops) != 1 {
		t.Fatalf("result = %+v", result)
	}
	ops := DomainOps(result)
	if len(ops) != 1 || !ops[0].Remote || ops[0].ServerSeq != 6 {
		t.Fatalf("domain ops = %+v", ops)
	}
}

func TestSnapshotAndBlob(t *testing.T) {
	blob := []byte("picture")
	sum := sha256.Sum256(blob)
	blobSHA := hex.EncodeToString(sum[:])
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Method == http.MethodGet && r.URL.Path == "/v1/snapshot":
			w.Header().Set(protocol.SnapshotSeqHeader, "42")
			_, _ = w.Write([]byte("sqlite bytes"))
		case r.Method == http.MethodPut && r.URL.Path == "/v1/blobs/"+blobSHA:
			body, _ := io.ReadAll(r.Body)
			if string(body) != string(blob) {
				t.Errorf("blob body = %q", body)
			}
		case r.Method == http.MethodGet && r.URL.Path == "/v1/blobs/"+blobSHA:
			_, _ = w.Write(blob)
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()
	client, err := NewClient(srv.URL, "tok")
	if err != nil {
		t.Fatal(err)
	}
	snap, err := client.Snapshot(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if snap.Seq != 42 || string(snap.Data) != "sqlite bytes" {
		t.Fatalf("snapshot = %+v", snap)
	}
	if err := client.PutBlob(context.Background(), blobSHA, blob); err != nil {
		t.Fatal(err)
	}
	got, err := client.GetBlob(context.Background(), blobSHA)
	if err != nil {
		t.Fatal(err)
	}
	if string(got) != string(blob) {
		t.Fatalf("blob = %q", got)
	}
}

func TestAPIError(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusConflict)
		_, _ = w.Write([]byte(`{"error":"conflict","message":"op rejected"}`))
	}))
	defer srv.Close()
	client, err := NewClient(srv.URL, "tok")
	if err != nil {
		t.Fatal(err)
	}
	_, err = client.PullOps(context.Background(), 0, 1)
	api, ok := err.(*APIError)
	if !ok || api.StatusCode != http.StatusConflict || api.Code != "conflict" || !strings.Contains(err.Error(), "op rejected") {
		t.Fatalf("error = %#v", err)
	}
}

func TestNewClientRejectsBadURL(t *testing.T) {
	for _, raw := range []string{"", "example.com", "ftp://example.com"} {
		if _, err := NewClient(raw, ""); err == nil {
			t.Fatalf("accepted %q", raw)
		}
	}
}
