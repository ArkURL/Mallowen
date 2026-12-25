package protocol

import (
	"encoding/json"
	"testing"
)

func TestEmailWireFieldNames(t *testing.T) {
	raw, err := json.Marshal(EmailScheduleRequest{
		BaseSeq: 7,
		Reminders: []EmailReminder{{
			ReminderID: "rem-1", TodoID: "todo-1", FireAt: 100, DueAt: 200,
			Timezone: "Asia/Shanghai", Title: "Title", Body: "Body", Project: "Work",
		}},
	})
	if err != nil {
		t.Fatal(err)
	}
	want := `{"base_seq":7,"reminders":[{"reminder_id":"rem-1","todo_id":"todo-1","fire_at":100,"due_at":200,"timezone":"Asia/Shanghai","title":"Title","body":"Body","project":"Work"}]}`
	if string(raw) != want {
		t.Fatalf("email schedule JSON = %s", raw)
	}
	raw, err = json.Marshal(EmailConfig{Enabled: true, Recipient: "me@example.com", ContentMode: EmailContentGeneric, Verified: true, ServerReady: true, From: "Mallowen <a@example.com>", UpdatedAt: 10})
	if err != nil {
		t.Fatal(err)
	}
	want = `{"enabled":true,"recipient":"me@example.com","content_mode":"generic","verified":true,"server_ready":true,"from":"Mallowen \u003ca@example.com\u003e","updated_at":10}`
	if string(raw) != want {
		t.Fatalf("email config JSON = %s", raw)
	}
}
