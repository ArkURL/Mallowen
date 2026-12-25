package relay

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"testing"
	"time"

	protocol "github.com/arkurl/mallowen-protocol"
)

type fakeEmailSender struct {
	mu    sync.Mutex
	msgs  []EmailMessage
	fail  error
	sends int
}

func (f *fakeEmailSender) Send(_ context.Context, msg EmailMessage) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.sends++
	if f.fail != nil {
		return f.fail
	}
	f.msgs = append(f.msgs, msg)
	return nil
}

func (f *fakeEmailSender) setFail(err error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.fail = err
}

func (f *fakeEmailSender) messages() []EmailMessage {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]EmailMessage(nil), f.msgs...)
}

func (f *fakeEmailSender) reset() {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.msgs = nil
	f.sends = 0
}

func newEmailTestRelay(t *testing.T) (*Server, *Store, *fakeEmailSender, *httptest.Server) {
	t.Helper()
	ctx := context.Background()
	dir := t.TempDir()
	store, err := OpenStore(ctx, filepath.Join(dir, "relay.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = store.Close() })
	if _, err := store.AddDevice(ctx, "test", "macOS", "test-token"); err != nil {
		t.Fatal(err)
	}
	srv, err := New(store, filepath.Join(dir, "blobs"), 0, nil)
	if err != nil {
		t.Fatal(err)
	}
	sender := &fakeEmailSender{}
	srv.SetEmailSender(sender, "Mallowen <reminders@example.com>")
	// Most tests are not about rate limits; keep the buckets wide open.
	srv.emailMinute = newRateLimiter(1000, 1000)
	srv.emailHour = newRateLimiter(1000, 1000)
	srv.emailConfirm = newRateLimiter(1000, 1000)
	ts := httptest.NewServer(srv.Handler())
	t.Cleanup(ts.Close)
	return srv, store, sender, ts
}

func emailDo(t *testing.T, ts *httptest.Server, method, path string, body any) (int, []byte) {
	t.Helper()
	var reader *bytes.Reader
	if body != nil {
		raw, err := json.Marshal(body)
		if err != nil {
			t.Fatal(err)
		}
		reader = bytes.NewReader(raw)
	} else {
		reader = bytes.NewReader(nil)
	}
	req, err := http.NewRequest(method, ts.URL+path, reader)
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Authorization", "Bearer test-token")
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	var buf bytes.Buffer
	_, _ = buf.ReadFrom(resp.Body)
	return resp.StatusCode, buf.Bytes()
}

func emailDecode[T any](t *testing.T, raw []byte) T {
	t.Helper()
	var v T
	if err := json.Unmarshal(raw, &v); err != nil {
		t.Fatalf("decode %s: %v", raw, err)
	}
	return v
}

var emailCodePattern = regexp.MustCompile(`\b\d{6}\b`)

func configureVerifiedEmail(t *testing.T, ts *httptest.Server, sender *fakeEmailSender) {
	t.Helper()
	status, raw := emailDo(t, ts, http.MethodPut, "/v1/email/config", protocol.EmailConfigUpdate{
		Enabled: true, Recipient: "me@example.com", ContentMode: protocol.EmailContentGeneric,
	})
	if status != http.StatusOK {
		t.Fatalf("put config = %d %s", status, raw)
	}
	sender.reset()
	status, raw = emailDo(t, ts, http.MethodPost, "/v1/email/verify", nil)
	if status != http.StatusOK {
		t.Fatalf("verify = %d %s", status, raw)
	}
	msgs := sender.messages()
	if len(msgs) != 1 {
		t.Fatalf("verification emails = %d", len(msgs))
	}
	code := emailCodePattern.FindString(msgs[0].Text)
	if len(code) != 6 {
		t.Fatalf("verification code missing from %q", msgs[0].Text)
	}
	status, raw = emailDo(t, ts, http.MethodPost, "/v1/email/verify/confirm", protocol.EmailVerifyConfirm{Code: code})
	if status != http.StatusOK {
		t.Fatalf("confirm = %d %s", status, raw)
	}
	cfg := emailDecode[protocol.EmailConfig](t, raw)
	if !cfg.Verified {
		t.Fatalf("config after confirm = %+v", cfg)
	}
	sender.reset()
}

func TestEmailConfigVerificationAndTest(t *testing.T) {
	_, _, sender, ts := newEmailTestRelay(t)

	status, raw := emailDo(t, ts, http.MethodGet, "/v1/email/config", nil)
	if status != http.StatusOK {
		t.Fatalf("get config = %d %s", status, raw)
	}
	cfg := emailDecode[protocol.EmailConfig](t, raw)
	if !cfg.ServerReady || cfg.Enabled || cfg.Verified || cfg.ContentMode != protocol.EmailContentGeneric || cfg.From != "Mallowen <reminders@example.com>" {
		t.Fatalf("initial config = %+v", cfg)
	}

	// Invalid values.
	if status, _ := emailDo(t, ts, http.MethodPut, "/v1/email/config", protocol.EmailConfigUpdate{Enabled: true, Recipient: "", ContentMode: "generic"}); status != http.StatusBadRequest {
		t.Fatalf("enabled without recipient status = %d", status)
	}
	if status, _ := emailDo(t, ts, http.MethodPut, "/v1/email/config", protocol.EmailConfigUpdate{Enabled: true, Recipient: "not-an-email", ContentMode: "generic"}); status != http.StatusBadRequest {
		t.Fatalf("invalid recipient status = %d", status)
	}
	if status, _ := emailDo(t, ts, http.MethodPut, "/v1/email/config", protocol.EmailConfigUpdate{Enabled: true, Recipient: "me@example.com", ContentMode: "loud"}); status != http.StatusBadRequest {
		t.Fatalf("invalid content mode status = %d", status)
	}

	status, raw = emailDo(t, ts, http.MethodPut, "/v1/email/config", protocol.EmailConfigUpdate{
		Enabled: true, Recipient: "me@example.com", ContentMode: protocol.EmailContentGeneric,
	})
	if status != http.StatusOK {
		t.Fatalf("put config = %d %s", status, raw)
	}
	cfg = emailDecode[protocol.EmailConfig](t, raw)
	if !cfg.Enabled || cfg.Recipient != "me@example.com" || cfg.Verified {
		t.Fatalf("config after put = %+v", cfg)
	}
	// Sending a test email needs a verified recipient.
	if status, _ := emailDo(t, ts, http.MethodPost, "/v1/email/test", nil); status != http.StatusConflict {
		t.Fatalf("test before verify status = %d", status)
	}

	sender.reset()
	status, raw = emailDo(t, ts, http.MethodPost, "/v1/email/verify", nil)
	if status != http.StatusOK {
		t.Fatalf("verify = %d %s", status, raw)
	}
	res := emailDecode[protocol.EmailVerifyResult](t, raw)
	if !res.Sent || res.ExpiresAt == 0 {
		t.Fatalf("verify result = %+v", res)
	}
	msgs := sender.messages()
	if len(msgs) != 1 || msgs[0].To != "me@example.com" || !strings.Contains(msgs[0].Subject, "verification") {
		t.Fatalf("verification message = %+v", msgs)
	}
	code := emailCodePattern.FindString(msgs[0].Text)
	if status, _ := emailDo(t, ts, http.MethodPost, "/v1/email/verify/confirm", protocol.EmailVerifyConfirm{Code: "000000"}); status != http.StatusBadRequest && code != "000000" {
		t.Fatalf("wrong code status = %d", status)
	}
	status, raw = emailDo(t, ts, http.MethodPost, "/v1/email/verify/confirm", protocol.EmailVerifyConfirm{Code: code})
	if status != http.StatusOK {
		t.Fatalf("confirm = %d %s", status, raw)
	}
	if cfg = emailDecode[protocol.EmailConfig](t, raw); !cfg.Verified {
		t.Fatalf("config after confirm = %+v", cfg)
	}
	if status, _ := emailDo(t, ts, http.MethodPost, "/v1/email/verify/confirm", protocol.EmailVerifyConfirm{Code: code}); status != http.StatusConflict {
		t.Fatalf("confirm twice status = %d", status)
	}

	sender.reset()
	status, raw = emailDo(t, ts, http.MethodPost, "/v1/email/test", nil)
	if status != http.StatusOK {
		t.Fatalf("test email = %d %s", status, raw)
	}
	if msgs = sender.messages(); len(msgs) != 1 || msgs[0].To != "me@example.com" || !strings.Contains(msgs[0].Subject, "test") {
		t.Fatalf("test message = %+v", msgs)
	}

	// Changing the recipient resets verification.
	status, raw = emailDo(t, ts, http.MethodPut, "/v1/email/config", protocol.EmailConfigUpdate{
		Enabled: true, Recipient: "other@example.com", ContentMode: protocol.EmailContentGeneric,
	})
	if status != http.StatusOK {
		t.Fatalf("put config new recipient = %d %s", status, raw)
	}
	if cfg = emailDecode[protocol.EmailConfig](t, raw); cfg.Verified || cfg.Recipient != "other@example.com" {
		t.Fatalf("config after recipient change = %+v", cfg)
	}
}

func TestEmailUnavailableWithoutSender(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	store, err := OpenStore(ctx, filepath.Join(dir, "relay.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = store.Close() })
	if _, err := store.AddDevice(ctx, "test", "macOS", "test-token"); err != nil {
		t.Fatal(err)
	}
	srv, err := New(store, filepath.Join(dir, "blobs"), 0, nil)
	if err != nil {
		t.Fatal(err)
	}
	ts := httptest.NewServer(srv.Handler())
	t.Cleanup(ts.Close)

	status, raw := emailDo(t, ts, http.MethodGet, "/v1/email/config", nil)
	if status != http.StatusOK {
		t.Fatalf("get config = %d %s", status, raw)
	}
	if cfg := emailDecode[protocol.EmailConfig](t, raw); cfg.ServerReady {
		t.Fatalf("server_ready without sender = true")
	}
	if status, _ := emailDo(t, ts, http.MethodPut, "/v1/email/config", protocol.EmailConfigUpdate{Enabled: true, Recipient: "me@example.com"}); status != http.StatusServiceUnavailable {
		t.Fatalf("enable without sender status = %d", status)
	}
	if status, _ := emailDo(t, ts, http.MethodPost, "/v1/email/verify", nil); status != http.StatusServiceUnavailable {
		t.Fatalf("verify without sender status = %d", status)
	}
	if status, _ := emailDo(t, ts, http.MethodPost, "/v1/email/test", nil); status != http.StatusServiceUnavailable {
		t.Fatalf("test without sender status = %d", status)
	}
}

func TestEmailVerifyRateLimit(t *testing.T) {
	srv, _, sender, ts := newEmailTestRelay(t)
	srv.emailMinute = newRateLimiter(1.0/60.0, 1)
	srv.emailHour = newRateLimiter(1.0/60.0, 1)
	status, raw := emailDo(t, ts, http.MethodPut, "/v1/email/config", protocol.EmailConfigUpdate{
		Enabled: true, Recipient: "me@example.com", ContentMode: protocol.EmailContentGeneric,
	})
	if status != http.StatusOK {
		t.Fatalf("put config = %d %s", status, raw)
	}
	sender.reset()
	if status, raw := emailDo(t, ts, http.MethodPost, "/v1/email/verify", nil); status != http.StatusOK {
		t.Fatalf("first verify = %d %s", status, raw)
	}
	status, raw = emailDo(t, ts, http.MethodPost, "/v1/email/verify", nil)
	if status != http.StatusTooManyRequests || !strings.Contains(string(raw), "rate_limited") {
		t.Fatalf("second verify = %d %s", status, raw)
	}
}

func pushTestOp(t *testing.T, store *Store, id string) {
	t.Helper()
	ctx := context.Background()
	device, err := store.Authenticate(ctx, "test-token")
	if err != nil {
		t.Fatal(err)
	}
	result, err := store.PushOps(ctx, device, []protocol.Op{{
		ID: id, DeviceID: device.ID, Entity: "todo", EntityID: "todo-1", Field: "title",
		Value: "\"task\"", HLC: "1000.0.mac", CreatedAt: 10,
	}})
	if err != nil {
		t.Fatal(err)
	}
	if len(result.Accepted) != 1 {
		t.Fatalf("push op = %+v", result)
	}
}

func forceEmailDue(t *testing.T, store *Store, reminderID string) {
	t.Helper()
	ctx := context.Background()
	_, err := store.db.Execute(ctx,
		"UPDATE email_delivery SET next_attempt_at = ? WHERE workspace_id = ? AND reminder_id = ? AND status = 'pending'",
		time.Now().Add(-time.Second).UnixMicro(), store.WorkspaceID(), reminderID)
	if err != nil {
		t.Fatal(err)
	}
}

func findDelivery(t *testing.T, ts *httptest.Server, reminderID string) protocol.EmailDelivery {
	t.Helper()
	status, raw := emailDo(t, ts, http.MethodGet, "/v1/email/deliveries?limit=100", nil)
	if status != http.StatusOK {
		t.Fatalf("deliveries = %d %s", status, raw)
	}
	list := emailDecode[protocol.EmailDeliveryList](t, raw)
	for _, d := range list.Deliveries {
		if d.ReminderID == reminderID {
			return d
		}
	}
	t.Fatalf("delivery for %s missing from %+v", reminderID, list.Deliveries)
	return protocol.EmailDelivery{}
}

func TestEmailReminderScheduleDeliveryAndRetry(t *testing.T) {
	ctx := context.Background()
	srv, store, sender, ts := newEmailTestRelay(t)
	configureVerifiedEmail(t, ts, sender)
	pushTestOp(t, store, "op-1")
	now := time.Now()
	future := now.Add(time.Hour).UnixMicro()

	// A schedule based on an older sequence is rejected with the latest seq.
	status, raw := emailDo(t, ts, http.MethodPut, "/v1/email/reminders", protocol.EmailScheduleRequest{
		BaseSeq: 0, Reminders: []protocol.EmailReminder{{ReminderID: "rem-1", TodoID: "todo-1", FireAt: future}},
	})
	if status != http.StatusConflict || !strings.Contains(string(raw), "stale_schedule") {
		t.Fatalf("stale schedule = %d %s", status, raw)
	}
	var staleErr struct {
		Details map[string]any `json:"details"`
	}
	if err := json.Unmarshal(raw, &staleErr); err != nil || staleErr.Details["latest_seq"] != float64(1) {
		t.Fatalf("stale error details = %s", raw)
	}

	// Generic mode stores no task content and skips past reminders.
	status, raw = emailDo(t, ts, http.MethodPut, "/v1/email/reminders", protocol.EmailScheduleRequest{
		BaseSeq: 1,
		Reminders: []protocol.EmailReminder{
			{ReminderID: "rem-1", TodoID: "todo-1", FireAt: future, DueAt: future + 1000, Timezone: "Asia/Shanghai", Title: "Secret title", Body: "Secret body", Project: "Work"},
			{ReminderID: "rem-past", TodoID: "todo-2", FireAt: now.Add(-time.Hour).UnixMicro()},
		},
	})
	if status != http.StatusOK {
		t.Fatalf("schedule = %d %s", status, raw)
	}
	result := emailDecode[protocol.EmailScheduleResult](t, raw)
	if result.Scheduled != 1 || result.SkippedPast != 1 || result.NextFireAt != future || result.ServerTime == 0 {
		t.Fatalf("schedule result = %+v", result)
	}
	status, raw = emailDo(t, ts, http.MethodGet, "/v1/email/reminders", nil)
	if status != http.StatusOK {
		t.Fatalf("list reminders = %d %s", status, raw)
	}
	reminders := emailDecode[protocol.EmailReminderList](t, raw)
	if len(reminders.Reminders) != 1 || reminders.Reminders[0].ReminderID != "rem-1" || reminders.Reminders[0].Title != "" {
		t.Fatalf("reminders = %+v", reminders)
	}
	if d := findDelivery(t, ts, "rem-1"); d.Status != "pending" || d.Recipient != "me@example.com" {
		t.Fatalf("pending delivery = %+v", d)
	}

	forceEmailDue(t, store, "rem-1")
	sender.reset()
	processed, err := srv.ProcessEmailQueue(ctx)
	if err != nil || processed != 1 {
		t.Fatalf("process queue = %d, %v", processed, err)
	}
	msgs := sender.messages()
	if len(msgs) != 1 || msgs[0].To != "me@example.com" {
		t.Fatalf("sent messages = %+v", msgs)
	}
	if msgs[0].Subject != "Mallowen reminder" || strings.Contains(msgs[0].Text, "Secret") || !strings.Contains(msgs[0].Text, "Mallowen reminder scheduled for") {
		t.Fatalf("generic message = %+v", msgs[0])
	}
	if d := findDelivery(t, ts, "rem-1"); d.Status != "sent" || d.Attempts != 1 || d.SentAt == 0 {
		t.Fatalf("sent delivery = %+v", d)
	}
	status, raw = emailDo(t, ts, http.MethodGet, "/v1/email/reminders", nil)
	if status != http.StatusOK || len(emailDecode[protocol.EmailReminderList](t, raw).Reminders) != 0 {
		t.Fatalf("pending reminders after send = %d %s", status, raw)
	}
	// Re-submitting the same future schedule does not send it twice.
	status, raw = emailDo(t, ts, http.MethodPut, "/v1/email/reminders", protocol.EmailScheduleRequest{
		BaseSeq: 1, Reminders: []protocol.EmailReminder{{ReminderID: "rem-1", TodoID: "todo-1", FireAt: future}},
	})
	if status != http.StatusOK {
		t.Fatalf("resubmit = %d %s", status, raw)
	}
	forceEmailDue(t, store, "rem-1")
	if processed, err := srv.ProcessEmailQueue(ctx); err != nil || processed != 0 {
		t.Fatalf("duplicate send processed = %d, %v", processed, err)
	}
	if len(sender.messages()) != 1 {
		t.Fatalf("resubmitted schedule sent again: %d", len(sender.messages()))
	}

	// Full content mode includes the title, note, and project.
	status, raw = emailDo(t, ts, http.MethodPut, "/v1/email/config", protocol.EmailConfigUpdate{
		Enabled: true, Recipient: "me@example.com", ContentMode: protocol.EmailContentFull,
	})
	if status != http.StatusOK || !emailDecode[protocol.EmailConfig](t, raw).Verified {
		t.Fatalf("switch to full = %d %s", status, raw)
	}
	fullFire := future + 3600*int64(time.Second/time.Microsecond)
	status, raw = emailDo(t, ts, http.MethodPut, "/v1/email/reminders", protocol.EmailScheduleRequest{
		BaseSeq: 1,
		Reminders: []protocol.EmailReminder{{
			ReminderID: "rem-full", TodoID: "todo-1", FireAt: fullFire, DueAt: fullFire,
			Timezone: "Asia/Shanghai", Title: "Full title", Body: "Full body", Project: "Work",
		}},
	})
	if status != http.StatusOK {
		t.Fatalf("full schedule = %d %s", status, raw)
	}
	forceEmailDue(t, store, "rem-full")
	sender.reset()
	if processed, err := srv.ProcessEmailQueue(ctx); err != nil || processed != 1 {
		t.Fatalf("full process = %d, %v", processed, err)
	}
	msgs = sender.messages()
	if len(msgs) != 1 || !strings.Contains(msgs[0].Subject, "Full title") ||
		!strings.Contains(msgs[0].Text, "Full title") || !strings.Contains(msgs[0].Text, "Full body") ||
		!strings.Contains(msgs[0].Text, "Project: Work") {
		t.Fatalf("full message = %+v", msgs)
	}

	// Replacing the schedule cancels pending reminders that are left out.
	status, raw = emailDo(t, ts, http.MethodPut, "/v1/email/reminders", protocol.EmailScheduleRequest{
		BaseSeq: 1,
		Reminders: []protocol.EmailReminder{
			{ReminderID: "rem-keep", TodoID: "todo-1", FireAt: future + 2*3600*int64(time.Second/time.Microsecond)},
			{ReminderID: "rem-drop", TodoID: "todo-1", FireAt: future + 3*3600*int64(time.Second/time.Microsecond)},
		},
	})
	if status != http.StatusOK {
		t.Fatalf("schedule cancel = %d %s", status, raw)
	}
	status, raw = emailDo(t, ts, http.MethodPut, "/v1/email/reminders", protocol.EmailScheduleRequest{
		BaseSeq: 1,
		Reminders: []protocol.EmailReminder{
			{ReminderID: "rem-keep", TodoID: "todo-1", FireAt: future + 2*3600*int64(time.Second/time.Microsecond)},
		},
	})
	if status != http.StatusOK {
		t.Fatalf("schedule replace = %d %s", status, raw)
	}
	result = emailDecode[protocol.EmailScheduleResult](t, raw)
	if result.Scheduled != 1 || result.Cancelled != 1 {
		t.Fatalf("cancel result = %+v", result)
	}
	if d := findDelivery(t, ts, "rem-drop"); d.Status != "canceled" {
		t.Fatalf("dropped delivery = %+v", d)
	}

	// A failed send is retried with backoff and eventually succeeds.
	fire := future + 4*3600*int64(time.Second/time.Microsecond)
	status, raw = emailDo(t, ts, http.MethodPut, "/v1/email/reminders", protocol.EmailScheduleRequest{
		BaseSeq: 1, Reminders: []protocol.EmailReminder{{ReminderID: "rem-retry", TodoID: "todo-1", FireAt: fire}},
	})
	if status != http.StatusOK {
		t.Fatalf("retry schedule = %d %s", status, raw)
	}
	forceEmailDue(t, store, "rem-retry")
	sender.setFail(errors.New("smtp down"))
	sender.reset()
	if processed, err := srv.ProcessEmailQueue(ctx); err != nil || processed != 1 {
		t.Fatalf("failed process = %d, %v", processed, err)
	}
	if d := findDelivery(t, ts, "rem-retry"); d.Status != "pending" || d.Attempts != 1 || !strings.Contains(d.LastError, "smtp down") {
		t.Fatalf("retry delivery = %+v", d)
	}
	sender.setFail(nil)
	forceEmailDue(t, store, "rem-retry")
	if processed, err := srv.ProcessEmailQueue(ctx); err != nil || processed != 1 {
		t.Fatalf("retry success = %d, %v", processed, err)
	}
	if d := findDelivery(t, ts, "rem-retry"); d.Status != "sent" || d.Attempts != 2 {
		t.Fatalf("sent after retry = %+v", d)
	}

	// Five failed attempts mark the delivery failed.
	fire = future + 5*3600*int64(time.Second/time.Microsecond)
	status, raw = emailDo(t, ts, http.MethodPut, "/v1/email/reminders", protocol.EmailScheduleRequest{
		BaseSeq: 1, Reminders: []protocol.EmailReminder{{ReminderID: "rem-fail", TodoID: "todo-1", FireAt: fire}},
	})
	if status != http.StatusOK {
		t.Fatalf("fail schedule = %d %s", status, raw)
	}
	sender.setFail(errors.New("permanent failure"))
	for i := 0; i < maxEmailAttempts; i++ {
		forceEmailDue(t, store, "rem-fail")
		if _, err := srv.ProcessEmailQueue(ctx); err != nil {
			t.Fatal(err)
		}
	}
	if d := findDelivery(t, ts, "rem-fail"); d.Status != "failed" || d.Attempts != maxEmailAttempts {
		t.Fatalf("failed delivery = %+v", d)
	}
	forceEmailDue(t, store, "rem-fail")
	if processed, err := srv.ProcessEmailQueue(ctx); err != nil || processed != 0 {
		t.Fatalf("failed delivery processed again = %d, %v", processed, err)
	}

	// Validation errors.
	if status, raw := emailDo(t, ts, http.MethodPut, "/v1/email/reminders", protocol.EmailScheduleRequest{
		BaseSeq: 1, Reminders: []protocol.EmailReminder{
			{ReminderID: "dup", TodoID: "t", FireAt: future}, {ReminderID: "dup", TodoID: "t", FireAt: future + 1},
		},
	}); status != http.StatusBadRequest || !strings.Contains(string(raw), "duplicate") {
		t.Fatalf("duplicate reminder = %d %s", status, raw)
	}
	if status, _ := emailDo(t, ts, http.MethodPut, "/v1/email/reminders", protocol.EmailScheduleRequest{
		BaseSeq: 1, Reminders: []protocol.EmailReminder{{ReminderID: "tz", TodoID: "t", FireAt: future, Timezone: "Mars/Olympus"}},
	}); status != http.StatusBadRequest {
		t.Fatalf("bad timezone status = %d", status)
	}
	many := make([]protocol.EmailReminder, maxEmailReminders+1)
	for i := range many {
		many[i] = protocol.EmailReminder{ReminderID: fmt.Sprintf("many-%d", i), TodoID: "t", FireAt: future + int64(i)}
	}
	if status, raw := emailDo(t, ts, http.MethodPut, "/v1/email/reminders", protocol.EmailScheduleRequest{
		BaseSeq: 1, Reminders: many,
	}); status != http.StatusBadRequest || !strings.Contains(string(raw), "too_many_reminders") {
		t.Fatalf("too many reminders = %d %s", status, raw)
	}
	if status, _ := emailDo(t, ts, http.MethodGet, "/v1/email/deliveries?limit=0", nil); status != http.StatusBadRequest {
		t.Fatalf("bad deliveries limit status = %d", status)
	}
}

func TestEmailScheduleRequiresVerifiedConfig(t *testing.T) {
	_, store, sender, ts := newEmailTestRelay(t)
	pushTestOp(t, store, "op-1")
	future := time.Now().Add(time.Hour).UnixMicro()

	if status, raw := emailDo(t, ts, http.MethodPut, "/v1/email/reminders", protocol.EmailScheduleRequest{
		BaseSeq: 1, Reminders: []protocol.EmailReminder{{ReminderID: "rem-1", TodoID: "t", FireAt: future}},
	}); status != http.StatusBadRequest || !strings.Contains(string(raw), "email_not_configured") {
		t.Fatalf("unconfigured schedule = %d %s", status, raw)
	}
	status, raw := emailDo(t, ts, http.MethodPut, "/v1/email/config", protocol.EmailConfigUpdate{
		Enabled: true, Recipient: "me@example.com", ContentMode: protocol.EmailContentGeneric,
	})
	if status != http.StatusOK {
		t.Fatalf("put config = %d %s", status, raw)
	}
	if status, raw := emailDo(t, ts, http.MethodPut, "/v1/email/reminders", protocol.EmailScheduleRequest{
		BaseSeq: 1, Reminders: []protocol.EmailReminder{{ReminderID: "rem-1", TodoID: "t", FireAt: future}},
	}); status != http.StatusConflict || !strings.Contains(string(raw), "email_not_verified") {
		t.Fatalf("unverified schedule = %d %s", status, raw)
	}
	// An empty schedule can still clear reminders while disabled.
	if status, raw := emailDo(t, ts, http.MethodPut, "/v1/email/reminders", protocol.EmailScheduleRequest{BaseSeq: 1}); status != http.StatusOK {
		t.Fatalf("empty schedule = %d %s", status, raw)
	}
	// Disabling cancels pending reminders.
	configureVerifiedEmail(t, ts, sender)
	status, raw = emailDo(t, ts, http.MethodPut, "/v1/email/reminders", protocol.EmailScheduleRequest{
		BaseSeq: 1, Reminders: []protocol.EmailReminder{{ReminderID: "rem-1", TodoID: "t", FireAt: future}},
	})
	if status != http.StatusOK {
		t.Fatalf("schedule = %d %s", status, raw)
	}
	status, raw = emailDo(t, ts, http.MethodPut, "/v1/email/config", protocol.EmailConfigUpdate{
		Enabled: false, Recipient: "me@example.com", ContentMode: protocol.EmailContentGeneric,
	})
	if status != http.StatusOK {
		t.Fatalf("disable config = %d %s", status, raw)
	}
	if d := findDelivery(t, ts, "rem-1"); d.Status != "canceled" {
		t.Fatalf("delivery after disable = %+v", d)
	}
}
