package protocol

import (
	"encoding/json"
	"testing"
)

func TestWxPusherWireFieldNames(t *testing.T) {
	raw, err := json.Marshal(WxPusherConfig{
		Enabled: true, SPTConfigured: true, SPTHint: "…abcd",
		ContentMode: EmailContentFull, ServerReady: true, UpdatedAt: 10,
	})
	if err != nil {
		t.Fatal(err)
	}
	want := `{"enabled":true,"spt_configured":true,"spt_hint":"…abcd","content_mode":"full","server_ready":true,"updated_at":10}`
	if string(raw) != want {
		t.Fatalf("wxpusher config JSON = %s", raw)
	}
	raw, err = json.Marshal(WxPusherConfigUpdate{Enabled: true, SPT: "SPT_abc", ContentMode: EmailContentGeneric})
	if err != nil {
		t.Fatal(err)
	}
	want = `{"enabled":true,"spt":"SPT_abc","content_mode":"generic"}`
	if string(raw) != want {
		t.Fatalf("wxpusher update JSON = %s", raw)
	}
	raw, err = json.Marshal(EmailDelivery{ID: "d1", Channel: "wxpusher", ReminderID: "r1"})
	if err != nil {
		t.Fatal(err)
	}
	want = `{"id":"d1","channel":"wxpusher","reminder_id":"r1","fire_at":0,"recipient":"","status":"","attempts":0}`
	if string(raw) != want {
		t.Fatalf("delivery JSON = %s", raw)
	}
}
