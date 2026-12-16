package protocol

import (
	"encoding/json"
	"testing"
)

func TestWireFieldNames(t *testing.T) {
	raw, err := json.Marshal(PushRequest{Ops: []Op{{
		ID: "op-1", DeviceID: "dev", Entity: "todo", EntityID: "t1",
		Field: "title", Value: `"hello"`, HLC: "1.0.dev", CreatedAt: 10, ServerSeq: 2,
	}}})
	if err != nil {
		t.Fatal(err)
	}
	want := `{"ops":[{"id":"op-1","device_id":"dev","entity":"todo","entity_id":"t1","field":"title","value":"\"hello\"","hlc":"1.0.dev","created_at":10,"server_seq":2}]}`
	if string(raw) != want {
		t.Fatalf("wire JSON = %s", raw)
	}
	raw, err = json.Marshal(WorkspaceKeyUpdate{
		Version:   2,
		Envelopes: []DeviceEnvelope{{DeviceID: "dev", KeyEnvelope: "sealed"}},
	})
	if err != nil {
		t.Fatal(err)
	}
	want = `{"version":2,"envelopes":[{"device_id":"dev","key_envelope":"sealed"}]}`
	if string(raw) != want {
		t.Fatalf("key update JSON = %s", raw)
	}
	if SnapshotSeqHeader != "X-Mallowen-Seq" || BlobEncryptedHeader != "X-Mallowen-Encrypted" {
		t.Fatalf("header constants = %q, %q", SnapshotSeqHeader, BlobEncryptedHeader)
	}
}
