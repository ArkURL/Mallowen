//go:build darwin || windows || linux

package main

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/arkurl/Mallowen/internal/e2ee"
	"github.com/arkurl/Mallowen/internal/syncer"
	protocol "github.com/arkurl/mallowen-protocol"
)

func TestPairingKeyExchangeAndRotation(t *testing.T) {
	ctx := context.Background()
	_, ts := newSyncRelay(t)
	host := previewUI(t)
	host.app.Settings.SyncURL = ts.URL
	host.syncToken = "token"

	hostKey, err := host.deviceKey()
	if err != nil {
		t.Fatal(err)
	}
	hostRing, err := host.ensureKeyring()
	if err != nil {
		t.Fatal(err)
	}
	if again, err := host.ensureKeyring(); err != nil || again.String() != hostRing.String() {
		t.Fatalf("ensureKeyring is not stable: %+v, %v", again, err)
	}

	hostClient, err := syncer.NewClient(ts.URL, "token")
	if err != nil {
		t.Fatal(err)
	}
	created, err := hostClient.CreatePairing(ctx, protocol.PairingRequest{
		DeviceName: "Host", Platform: "macOS", PublicKey: hostKey.Public,
	})
	if err != nil {
		t.Fatal(err)
	}

	joiner := previewUI(t)
	joinKey, err := joiner.deviceKey()
	if err != nil {
		t.Fatal(err)
	}
	joinClient, err := syncer.NewClient(ts.URL, "")
	if err != nil {
		t.Fatal(err)
	}
	joined, err := joinClient.ClaimPairing(ctx, created.Code, protocol.PairingClaim{
		DeviceName: "Join", Platform: "macOS", PublicKey: joinKey.Public,
	})
	if err != nil {
		t.Fatal(err)
	}
	sealed, err := hostRing.Seal(joinKey.Public)
	if err != nil {
		t.Fatal(err)
	}
	if err := hostClient.ConfirmPairing(ctx, created.PairingID, protocol.PairingConfirm{
		SASOK: true, KeyEnvelope: sealed,
	}); err != nil {
		t.Fatal(err)
	}
	done, err := joinClient.CompletePairing(ctx, joined.PairingID, joined.ClaimToken)
	if err != nil {
		t.Fatal(err)
	}
	joinRing, err := e2ee.OpenKeyring(done.KeyEnvelope, joinKey.Private)
	if err != nil {
		t.Fatal(err)
	}
	if joinRing.String() != hostRing.String() {
		t.Fatal("joiner opened a different keyring")
	}
	if err := joiner.saveKeyring(joinRing); err != nil {
		t.Fatal(err)
	}
	joiner.syncToken = done.Token
	joiner.app.Settings.SyncURL = ts.URL

	if _, err := host.app.AddTodo(ctx, "from host", ""); err != nil {
		t.Fatal(err)
	}
	clientHost, err := host.newSyncClient(ts.URL, host.syncToken)
	if err != nil {
		t.Fatal(err)
	}
	if err := host.refreshWorkspaceKey(ctx, clientHost); err != nil {
		t.Fatal(err)
	}
	if _, err := host.app.SyncExchange(ctx, clientHost); err != nil {
		t.Fatal(err)
	}

	clientJoin, err := joiner.newSyncClient(ts.URL, done.Token)
	if err != nil {
		t.Fatal(err)
	}
	if err := joiner.refreshWorkspaceKey(ctx, clientJoin); err != nil {
		t.Fatal(err)
	}
	if _, err := joiner.app.SyncOnce(ctx, clientJoin); err != nil {
		t.Fatal(err)
	}
	found := false
	for _, todo := range joiner.app.AllTodos {
		if todo.Title == "from host" {
			found = true
		}
	}
	if !found {
		t.Fatal("joiner did not receive the encrypted todo")
	}

	rotated, err := host.rotateWorkspaceKey(ctx, clientHost)
	if err != nil || !rotated {
		t.Fatalf("rotate = %v, %v", rotated, err)
	}
	hostAfter, err := host.loadKeyring()
	if err != nil || hostAfter.Version != 2 {
		t.Fatalf("host keyring = %+v, %v", hostAfter, err)
	}
	clientJoin2, err := joiner.newSyncClient(ts.URL, done.Token)
	if err != nil {
		t.Fatal(err)
	}
	if err := joiner.refreshWorkspaceKey(ctx, clientJoin2); err != nil {
		t.Fatal(err)
	}
	joinAfter, err := joiner.loadKeyring()
	if err != nil {
		t.Fatal(err)
	}
	if joinAfter.Version != 2 || joinAfter.String() != hostAfter.String() {
		t.Fatalf("joiner keyring after rotation = %+v", joinAfter)
	}

	if _, err := joiner.app.AddTodo(ctx, "after rotation", ""); err != nil {
		t.Fatal(err)
	}
	if _, err := joiner.app.SyncExchange(ctx, clientJoin2); err != nil {
		t.Fatal(err)
	}
	if _, err := host.app.SyncOnce(ctx, clientHost); err != nil {
		t.Fatal(err)
	}
	found = false
	for _, todo := range host.app.AllTodos {
		if todo.Title == "after rotation" {
			found = true
		}
	}
	if !found {
		t.Fatal("host did not receive the todo encrypted with the rotated key")
	}
}

func TestPairingHostFreezesClaimerKey(t *testing.T) {
	u := previewUI(t)
	u.pairMode = "host"
	u.pairID = "pair-1"
	u.pairCode = "ABCD2345"
	u.pairPublic = "host-key"
	u.pairPoll = time.Hour
	client, err := syncer.NewClient("http://127.0.0.1:1", "token")
	if err != nil {
		t.Fatal(err)
	}
	keyA, keyB := "claimer-key-a", "claimer-key-b"
	u.applyHostStatus(u.pairGen, client, protocol.PairingStatus{
		Status: "claimed", ClaimerName: "Phone", ClaimerPlatform: "iOS", ClaimerPublicKey: keyA,
	})
	sas := syncer.SAS(u.pairCode, u.pairPublic, keyA)
	if !u.pairFrozen || u.pairClaimerKey != keyA || u.pairSAS != sas {
		t.Fatalf("after first claim: frozen=%v key=%q sas=%q", u.pairFrozen, u.pairClaimerKey, u.pairSAS)
	}
	// Re-polling the same claimer keeps the verified key and SAS.
	u.applyHostStatus(u.pairGen, client, protocol.PairingStatus{
		Status: "claimed", ClaimerName: "Phone", ClaimerPlatform: "iOS", ClaimerPublicKey: keyA,
	})
	if u.pairClaimerKey != keyA || u.pairSAS != sas || u.pairStatus != "claimed" || u.pairError != "" {
		t.Fatalf("after repeated claim: key=%q sas=%q status=%q err=%q", u.pairClaimerKey, u.pairSAS, u.pairStatus, u.pairError)
	}
	// A key swap after the user saw the SAS must abort pairing and never
	// change the key the envelope would be sealed to.
	u.applyHostStatus(u.pairGen, client, protocol.PairingStatus{
		Status: "claimed", ClaimerName: "Phone", ClaimerPlatform: "iOS", ClaimerPublicKey: keyB,
	})
	if u.pairStatus != "failed" || u.pairError != u.t("settings.pairing_key_changed") {
		t.Fatalf("after key swap: status=%q err=%q", u.pairStatus, u.pairError)
	}
	if u.pairClaimerKey != keyA || u.pairSAS != sas {
		t.Fatalf("key swap changed frozen state: key=%q sas=%q", u.pairClaimerKey, u.pairSAS)
	}
	u.confirmPairingHost()
	if u.pairBusy {
		t.Fatal("confirm started after key swap")
	}
}

func TestPairingJoinRejectsMissingEnvelope(t *testing.T) {
	u := previewUI(t)
	u.pairMode = "join"
	u.pairURL = "https://sync.example.com"
	if u.applyPairingCompleted(protocol.PairingCompleted{Token: "tok"}) {
		t.Fatal("pairing without key envelope was accepted")
	}
	if u.pairError != u.t("settings.pairing_key_missing") {
		t.Fatalf("pairing error = %q", u.pairError)
	}
	if u.syncToken != "" || u.pairStatus == "completed" {
		t.Fatalf("pairing state changed: token=%q status=%q", u.syncToken, u.pairStatus)
	}

	dk, err := u.deviceKey()
	if err != nil {
		t.Fatal(err)
	}
	key, err := e2ee.GenerateKey()
	if err != nil {
		t.Fatal(err)
	}
	ring := e2ee.NewKeyring(1, key)
	envelope, err := ring.Seal(dk.Public)
	if err != nil {
		t.Fatal(err)
	}
	if !u.applyPairingCompleted(protocol.PairingCompleted{Token: "tok", KeyEnvelope: envelope}) {
		t.Fatalf("valid pairing rejected: %q", u.pairError)
	}
	got, err := u.loadKeyring()
	if err != nil || got == nil || got.String() != ring.String() {
		t.Fatalf("stored keyring = %+v, %v", got, err)
	}
	if u.syncToken != "tok" || u.pairStatus != "completed" {
		t.Fatalf("pairing state = token %q status %q", u.syncToken, u.pairStatus)
	}
}

func TestRefreshWorkspaceKeyRejectsForgedRotation(t *testing.T) {
	ctx := context.Background()
	u := previewUI(t)
	dk, err := u.deviceKey()
	if err != nil {
		t.Fatal(err)
	}
	ring, err := u.ensureKeyring()
	if err != nil {
		t.Fatal(err)
	}
	forgedKey, err := e2ee.GenerateKey()
	if err != nil {
		t.Fatal(err)
	}
	forged, err := e2ee.NewKeyring(2, forgedKey).Seal(dk.Public)
	if err != nil {
		t.Fatal(err)
	}
	info := protocol.WorkspaceKey{Version: 2, KeyEnvelope: forged}
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1/key" {
			http.NotFound(w, r)
			return
		}
		_ = json.NewEncoder(w).Encode(info)
	}))
	defer ts.Close()

	client, err := syncer.NewClient(ts.URL, "token")
	if err != nil {
		t.Fatal(err)
	}
	client.Keyring = ring
	err = u.refreshWorkspaceKey(ctx, client)
	if err == nil || !strings.Contains(err.Error(), "continue") {
		t.Fatalf("forged rotation error = %v", err)
	}
	after, err := u.loadKeyring()
	if err != nil {
		t.Fatal(err)
	}
	if after.Version != 1 || after.String() != ring.String() {
		t.Fatalf("local keyring changed after forged rotation: %+v", after)
	}
	if client.Keyring == nil || client.Keyring.Version != 1 {
		t.Fatalf("client keyring = %+v", client.Keyring)
	}

	// A newer version with no envelope is rejected as well.
	info = protocol.WorkspaceKey{Version: 2}
	if err := u.refreshWorkspaceKey(ctx, client); err == nil {
		t.Fatal("missing envelope for a newer key version was accepted")
	}

	// A device with no local key cannot adopt a forged envelope.
	bare := previewUI(t)
	if _, err := bare.deviceKey(); err != nil {
		t.Fatal(err)
	}
	info = protocol.WorkspaceKey{Version: 1, KeyEnvelope: forged}
	if err := bare.refreshWorkspaceKey(ctx, client); err == nil {
		t.Fatal("device without a keyring adopted an envelope")
	}
	// A plaintext workspace (version 1, no envelope) still syncs.
	info = protocol.WorkspaceKey{Version: 1}
	if err := bare.refreshWorkspaceKey(ctx, client); err != nil {
		t.Fatalf("plaintext workspace rejected: %v", err)
	}
}
