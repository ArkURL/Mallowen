package relay

import (
	"bytes"
	"context"
	"strings"
	"testing"

	"github.com/arkurl/Mallowen/internal/e2ee"
	protocol "github.com/arkurl/mallowen-protocol"
)

func TestPairingEnvelopeAndKeyRotation(t *testing.T) {
	ctx := context.Background()
	_, _, ts, _ := newTestRelay(t, 0)
	host := testClient(t, ts.URL, "test-token")
	hostPub := testPublicKey(t)
	joinPub := testPublicKey(t)
	created, err := host.CreatePairing(ctx, protocol.PairingRequest{
		DeviceName: "Mac", Platform: "macOS", PublicKey: hostPub,
	})
	if err != nil {
		t.Fatal(err)
	}
	joiner := testClient(t, ts.URL, "")
	joined, err := joiner.ClaimPairing(ctx, created.Code, protocol.PairingClaim{
		DeviceName: "Phone", Platform: "iOS", PublicKey: joinPub,
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := host.ConfirmPairing(ctx, created.PairingID, protocol.PairingConfirm{
		SASOK: true, KeyEnvelope: "sealed-for-joiner",
	}); err != nil {
		t.Fatal(err)
	}
	status, err := host.PairingStatus(ctx, created.PairingID)
	if err != nil {
		t.Fatal(err)
	}
	if status.KeyEnvelope != "sealed-for-joiner" {
		t.Fatalf("status envelope = %q", status.KeyEnvelope)
	}
	done, err := joiner.CompletePairing(ctx, joined.PairingID, joined.ClaimToken)
	if err != nil {
		t.Fatal(err)
	}
	if done.KeyEnvelope != "sealed-for-joiner" {
		t.Fatalf("complete envelope = %q", done.KeyEnvelope)
	}
	joinClient := testClient(t, ts.URL, done.Token)
	info, err := joinClient.WorkspaceKey(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if info.Version != 1 || info.KeyEnvelope != "sealed-for-joiner" {
		t.Fatalf("joiner key = %+v", info)
	}
	info, err = host.WorkspaceKey(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if info.Version != 1 || info.KeyEnvelope != "" {
		t.Fatalf("host key = %+v", info)
	}
	list, err := host.Devices(ctx)
	if err != nil {
		t.Fatal(err)
	}
	var hostID string
	for _, d := range list.Devices {
		if d.Current {
			hostID = d.ID
		}
	}
	if hostID == "" || len(list.Devices) != 2 {
		t.Fatalf("devices = %+v", list.Devices)
	}
	for _, d := range list.Devices {
		if d.PublicKey == "" {
			t.Fatalf("device has no public key: %+v", d)
		}
	}

	// The next version must be current+1 and cover every active device.
	if err := host.UpdateWorkspaceKey(ctx, protocol.WorkspaceKeyUpdate{
		Version: 1, Envelopes: []protocol.DeviceEnvelope{
			{DeviceID: hostID, KeyEnvelope: "h1"}, {DeviceID: done.DeviceID, KeyEnvelope: "j1"},
		},
	}); !apiCode(err, 409, "key_version_conflict") {
		t.Fatalf("stale version error = %v", err)
	}
	if err := host.UpdateWorkspaceKey(ctx, protocol.WorkspaceKeyUpdate{
		Version: 2, Envelopes: []protocol.DeviceEnvelope{{DeviceID: hostID, KeyEnvelope: "h2"}},
	}); !apiCode(err, 400, "invalid_request") {
		t.Fatalf("missing envelope error = %v", err)
	}
	if err := host.UpdateWorkspaceKey(ctx, protocol.WorkspaceKeyUpdate{
		Version: 2, Envelopes: []protocol.DeviceEnvelope{
			{DeviceID: hostID, KeyEnvelope: strings.Repeat("x", maxKeyEnvelopeSize+1)},
			{DeviceID: done.DeviceID, KeyEnvelope: "j2"},
		},
	}); !apiCode(err, 400, "invalid_request") {
		t.Fatalf("oversized envelope error = %v", err)
	}
	if err := host.UpdateWorkspaceKey(ctx, protocol.WorkspaceKeyUpdate{
		Version: 2, Envelopes: []protocol.DeviceEnvelope{
			{DeviceID: hostID, KeyEnvelope: "h2"}, {DeviceID: done.DeviceID, KeyEnvelope: "j2"},
		},
	}); err != nil {
		t.Fatal(err)
	}
	info, err = joinClient.WorkspaceKey(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if info.Version != 2 || info.KeyEnvelope != "j2" {
		t.Fatalf("joiner rotated key = %+v", info)
	}

	// Revoking a device drops it from the rotation requirement.
	if err := host.RevokeDevice(ctx, done.DeviceID); err != nil {
		t.Fatal(err)
	}
	if err := host.UpdateWorkspaceKey(ctx, protocol.WorkspaceKeyUpdate{
		Version: 3, Envelopes: []protocol.DeviceEnvelope{{DeviceID: hostID, KeyEnvelope: "h3"}},
	}); err != nil {
		t.Fatal(err)
	}
	info, err = host.WorkspaceKey(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if info.Version != 3 || info.KeyEnvelope != "h3" {
		t.Fatalf("host rotated key = %+v", info)
	}
	if _, err := joinClient.WorkspaceKey(ctx); !apiStatus(err, 403) {
		t.Fatalf("revoked device key error = %v", err)
	}
}

func TestEncryptedBlobSkipsContentHashCheck(t *testing.T) {
	ctx := context.Background()
	_, _, ts, _ := newTestRelay(t, 0)
	key, err := e2ee.GenerateKey()
	if err != nil {
		t.Fatal(err)
	}
	ring := e2ee.NewKeyring(1, key)
	enc := testClient(t, ts.URL, "test-token")
	enc.Keyring = ring
	plain := testClient(t, ts.URL, "test-token")

	image := []byte("a private attachment")
	sha := blobHash(image)
	if err := enc.PutBlob(ctx, sha, image); err != nil {
		t.Fatal(err)
	}
	if ok, err := enc.HasBlob(ctx, sha); err != nil || !ok {
		t.Fatalf("encrypted blob present = %v, %v", ok, err)
	}
	got, err := enc.GetBlob(ctx, sha)
	if err != nil || !bytes.Equal(got, image) {
		t.Fatalf("encrypted blob = %q, %v", got, err)
	}
	if _, err := plain.GetBlob(ctx, sha); err == nil {
		t.Fatal("relay served the encrypted blob under the plaintext hash")
	}
	if err := plain.PutBlob(ctx, blobHash([]byte("a")), []byte("b")); !apiCode(err, 400, "blob_hash_mismatch") {
		t.Fatalf("plaintext mismatch error = %v", err)
	}
}
