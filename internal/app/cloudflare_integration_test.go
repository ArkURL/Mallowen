package app

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/arkurl/Mallowen/internal/domain"
	"github.com/arkurl/Mallowen/internal/e2ee"
	"github.com/arkurl/Mallowen/internal/syncer"
	protocol "github.com/arkurl/mallowen-protocol"
)

// cloudflareRelay returns the local Cloudflare relay URL and seeded device
// token from the environment. The integration test is skipped unless both are
// set, so normal `go test ./...` runs stay hermetic.
func cloudflareRelay(t *testing.T) (string, string) {
	t.Helper()
	baseURL := strings.TrimSpace(os.Getenv("MALLOWEN_CF_RELAY_URL"))
	token := strings.TrimSpace(os.Getenv("MALLOWEN_CF_RELAY_TOKEN"))
	if baseURL == "" || token == "" {
		t.Skip("set MALLOWEN_CF_RELAY_URL and MALLOWEN_CF_RELAY_TOKEN to run the Cloudflare relay integration test")
	}
	return strings.TrimRight(baseURL, "/"), token
}

func rawGetBlob(t *testing.T, baseURL, token, path string) (int, []byte) {
	t.Helper()
	req, err := http.NewRequest(http.MethodGet, baseURL+"/v1/blobs/"+url.PathEscape(path), nil)
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Authorization", "Bearer "+token)
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(resp.Body)
	if err != nil {
		t.Fatal(err)
	}
	return resp.StatusCode, body
}

func findTodo(a *App, title string) *domain.Todo {
	for i := range a.AllTodos {
		if a.AllTodos[i].Title == title {
			return &a.AllTodos[i]
		}
	}
	return nil
}

func TestCloudflareRelayIntegration(t *testing.T) {
	ctx := context.Background()
	baseURL, hostToken := cloudflareRelay(t)

	// The suite assumes a fresh workspace (the local integration script resets
	// D1 and R2 before starting the Worker).
	plain, err := syncer.NewClient(baseURL, hostToken)
	if err != nil {
		t.Fatal(err)
	}
	if seq, err := plain.SnapshotSeq(ctx); err == nil && seq != 0 {
		t.Fatalf("relay already has a snapshot at seq %d; reset local state before running", seq)
	}
	if pulled, err := plain.PullOps(ctx, 0, 1); err != nil {
		t.Fatal(err)
	} else if len(pulled.Ops) != 0 {
		t.Fatalf("relay already has %d ops; reset local state before running", len(pulled.Ops))
	}
	wsKey, err := plain.WorkspaceKey(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if wsKey.Version != 1 || wsKey.KeyEnvelope != "" {
		t.Fatalf("workspace key = %+v, want fresh version 1 without envelope", wsKey)
	}

	_, hostPub, err := e2ee.GenerateKeypair()
	if err != nil {
		t.Fatal(err)
	}
	hostKey, err := e2ee.GenerateKey()
	if err != nil {
		t.Fatal(err)
	}
	hostRing := e2ee.NewKeyring(1, hostKey)

	var joinToken, joinDeviceID, joinPriv, joinPub string
	var hostClient, joinClient *syncer.Client

	t.Run("pairing with SAS and key envelope", func(t *testing.T) {
		created, err := plain.CreatePairing(ctx, protocol.PairingRequest{
			DeviceName: "Host", Platform: "macOS", PublicKey: hostPub,
		})
		if err != nil {
			t.Fatal(err)
		}
		joinPriv, joinPub, err = e2ee.GenerateKeypair()
		if err != nil {
			t.Fatal(err)
		}
		joiner, err := syncer.NewClient(baseURL, "")
		if err != nil {
			t.Fatal(err)
		}
		joined, err := joiner.ClaimPairing(ctx, created.Code, protocol.PairingClaim{
			DeviceName: "Joiner", Platform: "macOS", PublicKey: joinPub,
		})
		if err != nil {
			t.Fatal(err)
		}
		if joined.InitiatorPublicKey != hostPub {
			t.Fatalf("initiator public key = %q, want %q", joined.InitiatorPublicKey, hostPub)
		}
		hostSAS := syncer.SAS(created.Code, hostPub, joinPub)
		joinSAS := syncer.SAS(created.Code, joinPub, hostPub)
		if hostSAS != joinSAS || len(hostSAS) != 6 {
			t.Fatalf("SAS mismatch: host=%q joiner=%q", hostSAS, joinSAS)
		}
		status, err := plain.PairingStatus(ctx, created.PairingID)
		if err != nil {
			t.Fatal(err)
		}
		if status.Status != "claimed" || status.ClaimerPublicKey != joinPub {
			t.Fatalf("pairing status = %+v", status)
		}
		sealed, err := hostRing.Seal(joinPub)
		if err != nil {
			t.Fatal(err)
		}
		if err := plain.ConfirmPairing(ctx, created.PairingID, protocol.PairingConfirm{
			SASOK: true, KeyEnvelope: sealed,
		}); err != nil {
			t.Fatal(err)
		}
		done, err := joiner.CompletePairing(ctx, joined.PairingID, joined.ClaimToken)
		if err != nil {
			t.Fatal(err)
		}
		joinToken, joinDeviceID = done.Token, done.DeviceID
		joinedRing, err := e2ee.OpenKeyring(done.KeyEnvelope, joinPriv)
		if err != nil {
			t.Fatal(err)
		}
		if joinedRing.String() != hostRing.String() {
			t.Fatal("joiner opened a different keyring")
		}

		hostClient, err = syncer.NewClient(baseURL, hostToken)
		if err != nil {
			t.Fatal(err)
		}
		hostClient.Keyring = hostRing
		joinClient, err = syncer.NewClient(baseURL, joinToken)
		if err != nil {
			t.Fatal(err)
		}
		joinClient.Keyring = joinedRing
	})

	t.Run("E2EE ops, attachment and snapshot round trip", func(t *testing.T) {
		a, asvc := newTestAppWithAttachments(t)
		const titleA = "cf-secret-alpha"
		todo, err := a.AddTodo(ctx, titleA, "")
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
		if _, err := a.SyncExchange(ctx, hostClient); err != nil {
			t.Fatal(err)
		}

		// The relay stores the snapshot as ciphertext.
		snap, err := plain.Snapshot(ctx)
		if err != nil {
			t.Fatal(err)
		}
		if !e2ee.IsEncrypted(snap.Data) || bytes.Contains(snap.Data, []byte(titleA)) {
			t.Fatal("snapshot on the relay is not encrypted")
		}
		if _, err := hostRing.Decrypt(snap.Data); err != nil {
			t.Fatalf("keyring could not decrypt snapshot: %v", err)
		}
		snapSeq := snap.Seq

		// The blob is stored under its keyed path with ciphertext bytes, and
		// the plaintext hash is not served.
		if _, err := plain.GetBlob(ctx, att.Sha256); err == nil {
			t.Fatal("relay served the blob under its plaintext hash")
		}
		blobKey, err := hostRing.BlobKey(att.Sha256)
		if err != nil {
			t.Fatal(err)
		}
		status, rawBlob := rawGetBlob(t, baseURL, hostToken, blobKey)
		if status != http.StatusOK {
			t.Fatalf("keyed blob status = %d", status)
		}
		if !e2ee.IsEncrypted(rawBlob) || bytes.Contains(rawBlob, image) {
			t.Fatal("relay stored the blob in plaintext")
		}

		// A second device bootstraps from the snapshot and downloads the blob.
		b, bsvc := newTestAppWithAttachments(t)
		result, err := b.SyncOnce(ctx, joinClient)
		if err != nil {
			t.Fatal(err)
		}
		if !result.Adopted {
			t.Fatal("joiner did not bootstrap from the snapshot")
		}
		if got := findTodo(b, titleA); got == nil {
			t.Fatalf("joiner missing todo %q after bootstrap", titleA)
		}
		_, downloaded, err := bsvc.Get(ctx, att.ID)
		if err != nil {
			t.Fatal(err)
		}
		if !bytes.Equal(downloaded, image) {
			t.Fatalf("joiner downloaded blob = %q", downloaded)
		}

		// A new edit after the snapshot stays sealed in the op log.
		const titleB = "cf-secret-beta"
		if _, err := b.AddTodo(ctx, titleB, ""); err != nil {
			t.Fatal(err)
		}
		if _, err := b.SyncExchange(ctx, joinClient); err != nil {
			t.Fatal(err)
		}
		pulled, err := plain.PullOps(ctx, snapSeq, 500)
		if err != nil {
			t.Fatal(err)
		}
		if len(pulled.Ops) == 0 {
			t.Fatal("no ops reached the relay")
		}
		for _, op := range pulled.Ops {
			if strings.Contains(op.Value, "cf-secret") {
				t.Fatalf("relay saw plaintext op value: %+v", op)
			}
			if !strings.HasPrefix(op.Value, `{"e2ee":"`) {
				t.Fatalf("op value is not an E2EE wrapper: %+v", op)
			}
		}
		if _, err := a.SyncOnce(ctx, hostClient); err != nil {
			t.Fatal(err)
		}
		if got := findTodo(a, titleB); got == nil {
			t.Fatalf("host missing todo %q after pull", titleB)
		}
	})

	t.Run("recovers from a compacted log with 410 snapshot_required", func(t *testing.T) {
		oldInterval := snapshotInterval
		snapshotInterval = 1
		defer func() { snapshotInterval = oldInterval }()

		a := newTestApp(t)
		const firstTitle = "cf-recover-first"
		if _, err := a.AddTodo(ctx, firstTitle, ""); err != nil {
			t.Fatal(err)
		}
		if _, err := a.SyncOnce(ctx, hostClient); err != nil {
			t.Fatal(err)
		}
		snapSeq, err := hostClient.SnapshotSeq(ctx)
		if err != nil {
			t.Fatal(err)
		}

		b := newTestApp(t)
		if _, err := b.SyncOnce(ctx, joinClient); err != nil {
			t.Fatal(err)
		}
		const offlineTitle = "cf-recover-offline"
		if _, err := b.AddTodo(ctx, offlineTitle, ""); err != nil {
			t.Fatal(err)
		}

		// Host writes again and uploads a snapshot past the joiner's cursor.
		const secondTitle = "cf-recover-second"
		if _, err := a.AddTodo(ctx, secondTitle, ""); err != nil {
			t.Fatal(err)
		}
		if _, err := a.SyncOnce(ctx, hostClient); err != nil {
			t.Fatal(err)
		}
		newSnapSeq, err := hostClient.SnapshotSeq(ctx)
		if err != nil {
			t.Fatal(err)
		}
		if newSnapSeq <= snapSeq {
			t.Fatalf("snapshot did not advance: %d -> %d", snapSeq, newSnapSeq)
		}

		result, err := b.SyncOnce(ctx, joinClient)
		if err != nil {
			t.Fatal(err)
		}
		if !result.Adopted {
			t.Fatal("joiner did not recover from the compacted log")
		}
		for _, title := range []string{firstTitle, secondTitle, offlineTitle} {
			if findTodo(b, title) == nil {
				t.Fatalf("todo %q missing after recovery: %+v", title, b.AllTodos)
			}
		}
	})

	t.Run("rotates workspace key and revokes a device", func(t *testing.T) {
		nextRing, err := hostRing.Rotate(hostRing.Version + 1)
		if err != nil {
			t.Fatal(err)
		}
		list, err := hostClient.Devices(ctx)
		if err != nil {
			t.Fatal(err)
		}
		envelopes := make([]protocol.DeviceEnvelope, 0, len(list.Devices))
		for _, d := range list.Devices {
			if d.RevokedAt != 0 || d.PublicKey == "" {
				continue
			}
			sealed, err := nextRing.Seal(d.PublicKey)
			if err != nil {
				t.Fatal(err)
			}
			envelopes = append(envelopes, protocol.DeviceEnvelope{DeviceID: d.ID, KeyEnvelope: sealed})
		}
		if len(envelopes) < 2 {
			t.Fatalf("active envelopes = %d, want host and joiner", len(envelopes))
		}
		if err := hostClient.UpdateWorkspaceKey(ctx, protocol.WorkspaceKeyUpdate{
			Version: nextRing.Version, Envelopes: envelopes,
		}); err != nil {
			t.Fatal(err)
		}
		hostClient.Keyring = nextRing

		info, err := joinClient.WorkspaceKey(ctx)
		if err != nil {
			t.Fatal(err)
		}
		if info.Version != nextRing.Version || info.KeyEnvelope == "" {
			t.Fatalf("joiner workspace key = %+v", info)
		}
		adopted, err := e2ee.OpenKeyring(info.KeyEnvelope, joinPriv)
		if err != nil {
			t.Fatal(err)
		}
		if err := adopted.VerifyRotation(joinClient.Keyring); err != nil {
			t.Fatal(err)
		}
		joinClient.Keyring = adopted

		// Both devices sync with the rotated key.
		a := newTestApp(t)
		if _, err := a.SyncOnce(ctx, hostClient); err != nil {
			t.Fatal(err)
		}
		b := newTestApp(t)
		if _, err := b.SyncOnce(ctx, joinClient); err != nil {
			t.Fatal(err)
		}
		const rotatedTitle = "cf-after-rotation"
		if _, err := b.AddTodo(ctx, rotatedTitle, ""); err != nil {
			t.Fatal(err)
		}
		if _, err := b.SyncExchange(ctx, joinClient); err != nil {
			t.Fatal(err)
		}
		if _, err := a.SyncOnce(ctx, hostClient); err != nil {
			t.Fatal(err)
		}
		if findTodo(a, rotatedTitle) == nil {
			t.Fatal("host did not receive the todo encrypted with the rotated key")
		}

		// Revoking the joiner blocks its token and removes it from rotation.
		if err := hostClient.RevokeDevice(ctx, joinDeviceID); err != nil {
			t.Fatal(err)
		}
		_, err = joinClient.PullOps(ctx, 0, 1)
		var api *syncer.APIError
		if !errors.As(err, &api) || api.StatusCode != http.StatusForbidden {
			t.Fatalf("revoked device error = %v, want 403", err)
		}

		ring3, err := hostClient.Keyring.Rotate(hostClient.Keyring.Version + 1)
		if err != nil {
			t.Fatal(err)
		}
		list, err = hostClient.Devices(ctx)
		if err != nil {
			t.Fatal(err)
		}
		envelopes = envelopes[:0]
		for _, d := range list.Devices {
			if d.RevokedAt != 0 || d.PublicKey == "" {
				continue
			}
			sealed, err := ring3.Seal(d.PublicKey)
			if err != nil {
				t.Fatal(err)
			}
			envelopes = append(envelopes, protocol.DeviceEnvelope{DeviceID: d.ID, KeyEnvelope: sealed})
		}
		if err := hostClient.UpdateWorkspaceKey(ctx, protocol.WorkspaceKeyUpdate{
			Version: ring3.Version, Envelopes: envelopes,
		}); err != nil {
			t.Fatal(err)
		}
		hostClient.Keyring = ring3
		info, err = plain.WorkspaceKey(ctx)
		if err != nil {
			t.Fatal(err)
		}
		if info.Version != ring3.Version {
			t.Fatalf("workspace key version = %d, want %d", info.Version, ring3.Version)
		}
	})

	t.Run("concurrent pushes of the same ops are idempotent", func(t *testing.T) {
		now := time.Now().Unix()
		ops := []domain.Op{{
			ID: fmt.Sprintf("cf-concurrent-%d", now), DeviceID: "host",
			Entity: "todo", EntityID: "cf-concurrent-todo",
			Field: "title", Value: `"concurrent"`, HLC: "9000.0.cf", CreatedAt: now,
		}}
		const workers = 4
		results := make([]protocol.PushResult, workers)
		errs := make([]error, workers)
		var wg sync.WaitGroup
		for i := 0; i < workers; i++ {
			wg.Add(1)
			go func(i int) {
				defer wg.Done()
				results[i], errs[i] = hostClient.PushOps(ctx, ops)
			}(i)
		}
		wg.Wait()
		for i := 0; i < workers; i++ {
			if errs[i] != nil {
				t.Fatalf("push %d: %v", i, errs[i])
			}
			if len(results[i].Accepted) != 1 || results[i].Accepted[0].ID != ops[0].ID {
				t.Fatalf("push %d accepted = %+v", i, results[i])
			}
			if results[i].Accepted[0].Seq != results[0].Accepted[0].Seq {
				t.Fatalf("push %d seq = %d, want %d", i, results[i].Accepted[0].Seq, results[0].Accepted[0].Seq)
			}
		}
	})
}
