package relay

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"testing"
	"time"

	"github.com/arkurl/Mallowen/internal/syncer"
)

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

	var created syncer.PairingCreated
	if status := do(http.MethodPost, "/v1/pairings", "Bearer test-token", syncer.PairingRequest{DeviceName: "Mac", Platform: "macOS", PublicKey: "initiator-key"}, &created); status != http.StatusOK {
		t.Fatalf("create status = %d", status)
	}
	if len(created.Code) != 8 || created.PairingID == "" || created.ExpiresAt == 0 {
		t.Fatalf("created = %+v", created)
	}
	var joined syncer.PairingJoined
	if status := do(http.MethodPost, "/v1/pairings/"+created.Code+"/claim", "", syncer.PairingClaim{DeviceName: "iPhone", Platform: "iOS", PublicKey: "claimer-key"}, &joined); status != http.StatusOK {
		t.Fatalf("claim status = %d", status)
	}
	if joined.ClaimToken == "" || joined.PairingID != created.PairingID || joined.InitiatorPublicKey != "initiator-key" {
		t.Fatalf("joined = %+v", joined)
	}

	var status syncer.PairingStatus
	if code := do(http.MethodGet, "/v1/pairings/"+created.PairingID, "Bearer test-token", nil, &status); code != http.StatusOK {
		t.Fatalf("status code = %d", code)
	}
	if status.Status != "claimed" || status.ClaimerName != "iPhone" || status.ClaimerPublicKey != "claimer-key" {
		t.Fatalf("status = %+v", status)
	}

	if code := do(http.MethodPost, "/v1/pairings/"+created.PairingID+"/confirm", "Bearer test-token", syncer.PairingConfirm{SASOK: true}, nil); code != http.StatusNoContent {
		t.Fatalf("confirm code = %d", code)
	}
	var completed syncer.PairingCompleted
	if code := do(http.MethodPost, "/v1/pairings/"+created.PairingID+"/complete", "Pairing "+joined.ClaimToken, nil, &completed); code != http.StatusOK {
		t.Fatalf("complete code = %d", code)
	}
	if completed.Token == "" || completed.DeviceID == "" || completed.WorkspaceID == "" {
		t.Fatalf("completed = %+v", completed)
	}

	var list syncer.DeviceList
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
	created, err := host.CreatePairing(ctx, syncer.PairingRequest{DeviceName: "Mac", Platform: "macOS", PublicKey: "host-key"})
	if err != nil {
		t.Fatal(err)
	}
	joiner, err := syncer.NewClient(ts.URL, "")
	if err != nil {
		t.Fatal(err)
	}
	joined, err := joiner.ClaimPairing(ctx, created.Code, syncer.PairingClaim{DeviceName: "Phone", Platform: "iOS", PublicKey: "join-key"})
	if err != nil {
		t.Fatal(err)
	}
	status, err := host.PairingStatus(ctx, created.PairingID)
	if err != nil {
		t.Fatal(err)
	}
	if status.Status != "claimed" || status.ClaimerPublicKey != "join-key" {
		t.Fatalf("status = %+v", status)
	}
	if err := host.ConfirmPairing(ctx, created.PairingID, syncer.PairingConfirm{SASOK: true}); err != nil {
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

	var created syncer.PairingCreated
	if code := post("/v1/pairings", "Bearer test-token", syncer.PairingRequest{}, &created); code != http.StatusOK {
		t.Fatalf("create code = %d", code)
	}
	claim := syncer.PairingClaim{DeviceName: "iPhone", Platform: "iOS"}
	var joined syncer.PairingJoined
	if code := post("/v1/pairings/"+created.Code+"/claim", "", claim, &joined); code != http.StatusOK {
		t.Fatalf("claim code = %d", code)
	}
	if code := post("/v1/pairings/"+created.Code+"/claim", "", claim, nil); code != http.StatusConflict {
		t.Fatalf("second claim code = %d", code)
	}
	if code := post("/v1/pairings/"+created.PairingID+"/confirm", "Bearer test-token", syncer.PairingConfirm{SASOK: false}, nil); code != http.StatusConflict {
		t.Fatalf("SAS rejection code = %d", code)
	}
	if code := post("/v1/pairings/"+created.PairingID+"/complete", "Pairing "+joined.ClaimToken, nil, nil); code != http.StatusConflict {
		t.Fatalf("complete after cancel code = %d", code)
	}
	if code := post("/v1/pairings/unknown/claim", "", claim, nil); code != http.StatusNotFound {
		t.Fatalf("unknown code = %d", code)
	}

	var expiring syncer.PairingCreated
	if code := post("/v1/pairings", "Bearer test-token", syncer.PairingRequest{}, &expiring); code != http.StatusOK {
		t.Fatalf("create expiring code = %d", code)
	}
	if _, err := store.db.Execute(ctx, "UPDATE pairing SET expires_at = ? WHERE id = ?", time.Now().Add(-time.Minute).UnixMicro(), expiring.PairingID); err != nil {
		t.Fatal(err)
	}
	if code := post("/v1/pairings/"+expiring.Code+"/claim", "", claim, nil); code != http.StatusGone {
		t.Fatalf("expired claim code = %d", code)
	}
}
