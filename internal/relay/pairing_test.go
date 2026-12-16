package relay

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/arkurl/Mallowen/internal/e2ee"
	"github.com/arkurl/Mallowen/internal/syncer"
	protocol "github.com/arkurl/mallowen-protocol"
)

func testPublicKey(t *testing.T) string {
	t.Helper()
	_, pub, err := e2ee.GenerateKeypair()
	if err != nil {
		t.Fatal(err)
	}
	return pub
}

func TestPairingFlowAndDeviceRevoke(t *testing.T) {
	ctx := context.Background()
	_, _, ts, _ := newTestRelay(t, 0)
	do := func(method, path, auth string, body, out any) int {
		t.Helper()
		var reader *bytes.Reader
		if body == nil {
			reader = bytes.NewReader(nil)
		} else {
			raw, err := json.Marshal(body)
			if err != nil {
				t.Fatal(err)
			}
			reader = bytes.NewReader(raw)
		}
		req, err := http.NewRequest(method, ts.URL+path, reader)
		if err != nil {
			t.Fatal(err)
		}
		req.Header.Set("Content-Type", "application/json")
		if auth != "" {
			req.Header.Set("Authorization", auth)
		}
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		if out != nil {
			if err := json.NewDecoder(resp.Body).Decode(out); err != nil {
				t.Fatalf("decode %s: %v", path, err)
			}
		}
		return resp.StatusCode
	}

	hostPub := testPublicKey(t)
	claimerPub := testPublicKey(t)
	var created protocol.PairingCreated
	if status := do(http.MethodPost, "/v1/pairings", "Bearer test-token", protocol.PairingRequest{DeviceName: "Mac", Platform: "macOS", PublicKey: hostPub}, &created); status != http.StatusOK {
		t.Fatalf("create status = %d", status)
	}
	if len(created.Code) != 8 || created.PairingID == "" || created.ExpiresAt == 0 {
		t.Fatalf("created = %+v", created)
	}
	var joined protocol.PairingJoined
	if status := do(http.MethodPost, "/v1/pairings/"+created.Code+"/claim", "", protocol.PairingClaim{DeviceName: "iPhone", Platform: "iOS", PublicKey: claimerPub}, &joined); status != http.StatusOK {
		t.Fatalf("claim status = %d", status)
	}
	if joined.ClaimToken == "" || joined.PairingID != created.PairingID || joined.InitiatorPublicKey != hostPub {
		t.Fatalf("joined = %+v", joined)
	}

	var status protocol.PairingStatus
	if code := do(http.MethodGet, "/v1/pairings/"+created.PairingID, "Bearer test-token", nil, &status); code != http.StatusOK {
		t.Fatalf("status code = %d", code)
	}
	if status.Status != "claimed" || status.ClaimerName != "iPhone" || status.ClaimerPublicKey != claimerPub {
		t.Fatalf("status = %+v", status)
	}

	if code := do(http.MethodPost, "/v1/pairings/"+created.PairingID+"/confirm", "Bearer test-token", protocol.PairingConfirm{SASOK: true, KeyEnvelope: "sealed"}, nil); code != http.StatusNoContent {
		t.Fatalf("confirm code = %d", code)
	}
	var completed protocol.PairingCompleted
	if code := do(http.MethodPost, "/v1/pairings/"+created.PairingID+"/complete", "Pairing "+joined.ClaimToken, nil, &completed); code != http.StatusOK {
		t.Fatalf("complete code = %d", code)
	}
	if completed.Token == "" || completed.DeviceID == "" || completed.WorkspaceID == "" {
		t.Fatalf("completed = %+v", completed)
	}

	var list protocol.DeviceList
	if code := do(http.MethodGet, "/v1/devices", "Bearer "+completed.Token, nil, &list); code != http.StatusOK {
		t.Fatalf("devices code = %d", code)
	}
	if len(list.Devices) != 2 {
		t.Fatalf("devices = %+v", list.Devices)
	}

	if code := do(http.MethodDelete, "/v1/devices/"+completed.DeviceID, "Bearer test-token", nil, nil); code != http.StatusNoContent {
		t.Fatalf("revoke code = %d", code)
	}
	if code := do(http.MethodGet, "/v1/devices", "Bearer "+completed.Token, nil, nil); code != http.StatusForbidden {
		t.Fatalf("revoked device code = %d", code)
	}
	_ = ctx
}

func TestPairingClientFlow(t *testing.T) {
	ctx := context.Background()
	_, _, ts, _ := newTestRelay(t, 0)
	host, err := syncer.NewClient(ts.URL, "test-token")
	if err != nil {
		t.Fatal(err)
	}
	hostPub := testPublicKey(t)
	joinPub := testPublicKey(t)
	created, err := host.CreatePairing(ctx, protocol.PairingRequest{DeviceName: "Mac", Platform: "macOS", PublicKey: hostPub})
	if err != nil {
		t.Fatal(err)
	}
	joiner, err := syncer.NewClient(ts.URL, "")
	if err != nil {
		t.Fatal(err)
	}
	joined, err := joiner.ClaimPairing(ctx, created.Code, protocol.PairingClaim{DeviceName: "Phone", Platform: "iOS", PublicKey: joinPub})
	if err != nil {
		t.Fatal(err)
	}
	status, err := host.PairingStatus(ctx, created.PairingID)
	if err != nil {
		t.Fatal(err)
	}
	if status.Status != "claimed" || status.ClaimerPublicKey != joinPub {
		t.Fatalf("status = %+v", status)
	}
	if err := host.ConfirmPairing(ctx, created.PairingID, protocol.PairingConfirm{SASOK: true, KeyEnvelope: "sealed"}); err != nil {
		t.Fatal(err)
	}
	done, err := joiner.CompletePairing(ctx, joined.PairingID, joined.ClaimToken)
	if err != nil {
		t.Fatal(err)
	}
	if done.Token == "" {
		t.Fatal("no device token")
	}
	devices, err := host.Devices(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if len(devices.Devices) != 2 {
		t.Fatalf("devices = %+v", devices.Devices)
	}
	if err := host.RevokeDevice(ctx, done.DeviceID); err != nil {
		t.Fatal(err)
	}
}

func TestPairingRejectsReuseAndExpiry(t *testing.T) {
	ctx := context.Background()
	store, _, ts, _ := newTestRelay(t, 0)
	post := func(path, auth string, body any, out any) int {
		t.Helper()
		raw, _ := json.Marshal(body)
		req, err := http.NewRequest(http.MethodPost, ts.URL+path, bytes.NewReader(raw))
		if err != nil {
			t.Fatal(err)
		}
		req.Header.Set("Content-Type", "application/json")
		if auth != "" {
			req.Header.Set("Authorization", auth)
		}
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		if out != nil {
			if err := json.NewDecoder(resp.Body).Decode(out); err != nil {
				t.Fatal(err)
			}
		}
		return resp.StatusCode
	}

	var created protocol.PairingCreated
	if code := post("/v1/pairings", "Bearer test-token", protocol.PairingRequest{}, &created); code != http.StatusOK {
		t.Fatalf("create code = %d", code)
	}
	claim := protocol.PairingClaim{DeviceName: "iPhone", Platform: "iOS"}
	var joined protocol.PairingJoined
	if code := post("/v1/pairings/"+created.Code+"/claim", "", claim, &joined); code != http.StatusOK {
		t.Fatalf("claim code = %d", code)
	}
	if code := post("/v1/pairings/"+created.Code+"/claim", "", claim, nil); code != http.StatusConflict {
		t.Fatalf("second claim code = %d", code)
	}
	if code := post("/v1/pairings/"+created.PairingID+"/confirm", "Bearer test-token", protocol.PairingConfirm{SASOK: false}, nil); code != http.StatusConflict {
		t.Fatalf("SAS rejection code = %d", code)
	}
	if code := post("/v1/pairings/"+created.PairingID+"/complete", "Pairing "+joined.ClaimToken, nil, nil); code != http.StatusConflict {
		t.Fatalf("complete after cancel code = %d", code)
	}
	if code := post("/v1/pairings/unknown/claim", "", claim, nil); code != http.StatusNotFound {
		t.Fatalf("unknown code = %d", code)
	}

	var expiring protocol.PairingCreated
	if code := post("/v1/pairings", "Bearer test-token", protocol.PairingRequest{}, &expiring); code != http.StatusOK {
		t.Fatalf("create expiring code = %d", code)
	}
	if _, err := store.db.Execute(ctx, "UPDATE pairing SET expires_at = ? WHERE id = ?", time.Now().Add(-time.Minute).UnixMicro(), expiring.PairingID); err != nil {
		t.Fatal(err)
	}
	if code := post("/v1/pairings/"+expiring.Code+"/claim", "", claim, nil); code != http.StatusGone {
		t.Fatalf("expired claim code = %d", code)
	}
}

func TestPairingRejectsInvalidPublicKeyAndMissingEnvelope(t *testing.T) {
	ctx := context.Background()
	_, _, ts, _ := newTestRelay(t, 0)
	host := testClient(t, ts.URL, "test-token")

	if _, err := host.CreatePairing(ctx, protocol.PairingRequest{
		DeviceName: "Mac", Platform: "macOS", PublicKey: "not-a-key",
	}); !apiCode(err, http.StatusBadRequest, "invalid_request") {
		t.Fatalf("invalid host key error = %v", err)
	}
	created, err := host.CreatePairing(ctx, protocol.PairingRequest{
		DeviceName: "Mac", Platform: "macOS", PublicKey: testPublicKey(t),
	})
	if err != nil {
		t.Fatal(err)
	}
	joiner := testClient(t, ts.URL, "")
	if _, err := joiner.ClaimPairing(ctx, created.Code, protocol.PairingClaim{
		DeviceName: "Phone", Platform: "iOS", PublicKey: "not-a-key",
	}); !apiCode(err, http.StatusBadRequest, "invalid_request") {
		t.Fatalf("invalid claimer key error = %v", err)
	}
	joined, err := joiner.ClaimPairing(ctx, created.Code, protocol.PairingClaim{
		DeviceName: "Phone", Platform: "iOS", PublicKey: testPublicKey(t),
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := host.ConfirmPairing(ctx, created.PairingID, protocol.PairingConfirm{SASOK: true}); !apiCode(err, http.StatusBadRequest, "invalid_request") {
		t.Fatalf("missing envelope error = %v", err)
	}
	if err := host.ConfirmPairing(ctx, created.PairingID, protocol.PairingConfirm{SASOK: true, KeyEnvelope: "sealed"}); err != nil {
		t.Fatalf("valid confirm failed: %v", err)
	}
	if _, err := joiner.CompletePairing(ctx, joined.PairingID, joined.ClaimToken); err != nil {
		t.Fatal(err)
	}
}

func TestPairingSupersedesPreviousSession(t *testing.T) {
	ctx := context.Background()
	_, _, ts, _ := newTestRelay(t, 0)
	host := testClient(t, ts.URL, "test-token")
	first, err := host.CreatePairing(ctx, protocol.PairingRequest{
		DeviceName: "Mac", Platform: "macOS", PublicKey: testPublicKey(t),
	})
	if err != nil {
		t.Fatal(err)
	}
	second, err := host.CreatePairing(ctx, protocol.PairingRequest{
		DeviceName: "Mac", Platform: "macOS", PublicKey: testPublicKey(t),
	})
	if err != nil {
		t.Fatal(err)
	}
	joiner := testClient(t, ts.URL, "")
	claim := protocol.PairingClaim{DeviceName: "Phone", Platform: "iOS", PublicKey: testPublicKey(t)}
	if _, err := joiner.ClaimPairing(ctx, first.Code, claim); !apiStatus(err, http.StatusConflict) {
		t.Fatalf("old code claim error = %v", err)
	}
	status, err := host.PairingStatus(ctx, first.PairingID)
	if err != nil {
		t.Fatal(err)
	}
	if status.Status != "cancelled" {
		t.Fatalf("old pairing status = %q", status.Status)
	}
	if _, err := joiner.ClaimPairing(ctx, second.Code, claim); err != nil {
		t.Fatalf("new code claim failed: %v", err)
	}
}

func TestPairingRejectsOversizedMetadataAndEnvelope(t *testing.T) {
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
	if _, err := joiner.ClaimPairing(ctx, created.Code, protocol.PairingClaim{
		DeviceName: strings.Repeat("a", maxDeviceName+1), Platform: "iOS", PublicKey: testPublicKey(t),
	}); !apiCode(err, http.StatusBadRequest, "invalid_request") {
		t.Fatalf("long name error = %v", err)
	}
	if _, err := joiner.ClaimPairing(ctx, created.Code, protocol.PairingClaim{
		DeviceName: "Phone", Platform: strings.Repeat("a", maxDevicePlatform+1), PublicKey: testPublicKey(t),
	}); !apiCode(err, http.StatusBadRequest, "invalid_request") {
		t.Fatalf("long platform error = %v", err)
	}
	joined, err := joiner.ClaimPairing(ctx, created.Code, protocol.PairingClaim{
		DeviceName: "Phone", Platform: "iOS", PublicKey: testPublicKey(t),
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := host.ConfirmPairing(ctx, created.PairingID, protocol.PairingConfirm{
		SASOK: true, KeyEnvelope: strings.Repeat("x", maxKeyEnvelopeSize+1),
	}); !apiCode(err, http.StatusBadRequest, "invalid_request") {
		t.Fatalf("oversized envelope error = %v", err)
	}
	if err := host.ConfirmPairing(ctx, created.PairingID, protocol.PairingConfirm{
		SASOK: true, KeyEnvelope: "sealed",
	}); err != nil {
		t.Fatalf("valid confirm failed: %v", err)
	}
	done, err := joiner.CompletePairing(ctx, joined.PairingID, joined.ClaimToken)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := joiner.CompletePairing(ctx, joined.PairingID, joined.ClaimToken); !apiStatus(err, http.StatusConflict) {
		t.Fatalf("second complete error = %v", err)
	}
	if _, err := joiner.CompletePairing(ctx, joined.PairingID, "wrong-token"); !apiStatus(err, http.StatusUnauthorized) {
		t.Fatalf("wrong claim token error = %v", err)
	}
	if done.Token == "" {
		t.Fatal("completed pairing returned no token")
	}
}

func TestPairingRejectsMalformedCode(t *testing.T) {
	ctx := context.Background()
	_, _, ts, _ := newTestRelay(t, 0)
	joiner := testClient(t, ts.URL, "")
	claim := protocol.PairingClaim{DeviceName: "Phone", Platform: "iOS", PublicKey: testPublicKey(t)}
	for _, code := range []string{"short", "ABCD234", "ABCDEFGH"} {
		if _, err := joiner.ClaimPairing(ctx, code, claim); !apiStatus(err, http.StatusNotFound) {
			t.Fatalf("malformed code %q error = %v", code, err)
		}
	}
}

func TestExpiredPairingsArePruned(t *testing.T) {
	ctx := context.Background()
	store, _, ts, _ := newTestRelay(t, 0)
	host := testClient(t, ts.URL, "test-token")
	created, err := host.CreatePairing(ctx, protocol.PairingRequest{PublicKey: testPublicKey(t)})
	if err != nil {
		t.Fatal(err)
	}
	old := time.Now().Add(-48 * time.Hour).UnixMicro()
	if _, err := store.db.Execute(ctx, "UPDATE pairing SET expires_at = ? WHERE id = ?", old, created.PairingID); err != nil {
		t.Fatal(err)
	}
	if _, err := host.CreatePairing(ctx, protocol.PairingRequest{PublicKey: testPublicKey(t)}); err != nil {
		t.Fatal(err)
	}
	rows, err := store.db.Query(ctx, "SELECT id FROM pairing WHERE id = ?", created.PairingID)
	if err != nil {
		t.Fatal(err)
	}
	if len(rows.Values) != 0 {
		t.Fatal("expired pairing was not pruned")
	}
}
