package relay

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	protocol "github.com/arkurl/mallowen-protocol"
)

func TestNewResendSenderValidation(t *testing.T) {
	cases := []struct {
		name string
		cfg  ResendConfig
	}{
		{"empty key", ResendConfig{APIKey: "", From: "Mallowen <reminders@example.com>"}},
		{"key with whitespace", ResendConfig{APIKey: "re_test key", From: "Mallowen <reminders@example.com>"}},
		{"empty from", ResendConfig{APIKey: "re_test"}},
		{"invalid from", ResendConfig{APIKey: "re_test", From: "not an address"}},
		{"from newline", ResendConfig{APIKey: "re_test", From: "a@example.com\r\nBcc: b@example.com"}},
		{"bad base url", ResendConfig{APIKey: "re_test", From: "a@example.com", BaseURL: "ftp://api.resend.com"}},
		{"relative base url", ResendConfig{APIKey: "re_test", From: "a@example.com", BaseURL: "/api"}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if _, err := NewResendSender(tc.cfg); err == nil {
				t.Fatalf("NewResendSender(%+v) succeeded, want error", tc.cfg)
			}
		})
	}
	sender, err := NewResendSender(ResendConfig{APIKey: " re_test ", From: "Mallowen <reminders@example.com>", BaseURL: "https://api.resend.com/"})
	if err != nil {
		t.Fatal(err)
	}
	if sender.From() != "Mallowen <reminders@example.com>" || sender.baseURL != "https://api.resend.com" {
		t.Fatalf("sender = %+v", sender)
	}
}

func TestResendSenderSendsThroughAPI(t *testing.T) {
	var got struct {
		method     string
		path       string
		auth       string
		content    string
		idempotent string
		ua         string
		body       resendEmailRequest
	}
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		got.method = r.Method
		got.path = r.URL.Path
		got.auth = r.Header.Get("Authorization")
		got.content = r.Header.Get("Content-Type")
		got.idempotent = r.Header.Get("Idempotency-Key")
		got.ua = r.Header.Get("User-Agent")
		raw, _ := io.ReadAll(r.Body)
		if err := json.Unmarshal(raw, &got.body); err != nil {
			t.Errorf("decode body: %v", err)
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"id":"email_123"}`))
	}))
	defer ts.Close()

	sender, err := NewResendSender(ResendConfig{
		APIKey: "re_test_key", From: "Mallowen <reminders@example.com>", BaseURL: ts.URL,
	})
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err := sender.Send(ctx, EmailMessage{
		To: "Me <me@example.com>", Subject: "提醒", Text: "hello\n", IdempotencyKey: "delivery-1",
	}); err != nil {
		t.Fatalf("Send: %v", err)
	}
	if got.method != http.MethodPost || got.path != "/emails" {
		t.Fatalf("request = %s %s", got.method, got.path)
	}
	if got.auth != "Bearer re_test_key" || got.content != "application/json" || got.idempotent != "delivery-1" || got.ua != "Mallowen-Relay" {
		t.Fatalf("headers = auth %q content %q idempotency %q ua %q", got.auth, got.content, got.idempotent, got.ua)
	}
	if got.body.From != "Mallowen <reminders@example.com>" || len(got.body.To) != 1 || got.body.To[0] != "me@example.com" {
		t.Fatalf("from/to = %+v", got.body)
	}
	if got.body.Subject != "提醒" || got.body.Text != "hello\n" {
		t.Fatalf("subject/text = %+v", got.body)
	}
}

func TestResendSenderOmitsInvalidIdempotencyKey(t *testing.T) {
	seen := make(chan string, 1)
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		seen <- r.Header.Get("Idempotency-Key")
		_, _ = w.Write([]byte(`{"id":"email_123"}`))
	}))
	defer ts.Close()
	sender, err := NewResendSender(ResendConfig{APIKey: "re_test", From: "a@example.com", BaseURL: ts.URL})
	if err != nil {
		t.Fatal(err)
	}
	for _, key := range []string{strings.Repeat("k", maxIdempotencyKeyLen+1), "bad\nkey"} {
		if err := sender.Send(context.Background(), EmailMessage{To: "me@example.com", Subject: "s", Text: "t", IdempotencyKey: key}); err != nil {
			t.Fatal(err)
		}
		if got := <-seen; got != "" {
			t.Fatalf("invalid key %q was sent as %q", key, got)
		}
	}
}

func TestResendSenderErrorClassification(t *testing.T) {
	cases := []struct {
		status    int
		body      string
		retryable bool
		code      string
		message   string
	}{
		{400, `{"statusCode":400,"name":"validation_error","message":"invalid to field"}`, false, "validation_error", "invalid to field"},
		{401, `{"statusCode":401,"name":"missing_api_key","message":"API key is invalid"}`, false, "missing_api_key", "API key is invalid"},
		{403, `{"message":"domain not verified"}`, false, "", "domain not verified"},
		{422, `{"statusCode":422,"name":"validation_error","message":"bad recipient"}`, false, "validation_error", "bad recipient"},
		{429, `{"statusCode":429,"name":"rate_limit_exceeded","message":"too many requests"}`, true, "rate_limit_exceeded", "too many requests"},
		{500, `internal error`, true, "", "internal error"},
		{503, ``, true, "", "Service Unavailable"},
	}
	for _, tc := range cases {
		err := resendAPIError(tc.status, []byte(tc.body))
		if err.StatusCode != tc.status || err.Retryable != tc.retryable || err.Code != tc.code || err.Message != tc.message {
			t.Errorf("status %d: got %+v", tc.status, err)
		}
		if !strings.Contains(err.Error(), "resend") {
			t.Errorf("status %d: error text %q missing provider", tc.status, err.Error())
		}
	}
}

func TestResendSenderSendReturnsClassifiedError(t *testing.T) {
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusUnprocessableEntity)
		_, _ = w.Write([]byte(`{"name":"validation_error","message":"recipient rejected"}`))
	}))
	defer ts.Close()
	sender, err := NewResendSender(ResendConfig{APIKey: "re_test", From: "a@example.com", BaseURL: ts.URL})
	if err != nil {
		t.Fatal(err)
	}
	err = sender.Send(context.Background(), EmailMessage{To: "me@example.com", Subject: "s", Text: "t"})
	var sendErr *EmailSendError
	if !errors.As(err, &sendErr) {
		t.Fatalf("error = %T %v, want *EmailSendError", err, err)
	}
	if sendErr.StatusCode != http.StatusUnprocessableEntity || sendErr.Code != "validation_error" || sendErr.Retryable {
		t.Fatalf("send error = %+v", sendErr)
	}
}

type failingTransport struct{}

func (failingTransport) RoundTrip(*http.Request) (*http.Response, error) {
	return nil, errors.New("dial tcp: connection refused")
}

func TestResendSenderNetworkErrorRetryable(t *testing.T) {
	sender, err := NewResendSender(ResendConfig{
		APIKey: "re_test", From: "a@example.com", Client: &http.Client{Transport: failingTransport{}},
	})
	if err != nil {
		t.Fatal(err)
	}
	err = sender.Send(context.Background(), EmailMessage{To: "me@example.com", Subject: "s", Text: "t"})
	var sendErr *EmailSendError
	if !errors.As(err, &sendErr) || !sendErr.Retryable || sendErr.StatusCode != 0 {
		t.Fatalf("network error = %#v", err)
	}

	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	err = sender.Send(ctx, EmailMessage{To: "me@example.com", Subject: "s", Text: "t"})
	if !errors.As(err, &sendErr) || sendErr.Retryable {
		t.Fatalf("canceled error = %#v", err)
	}
}

func TestProcessEmailQueuePermanentErrorNotRetried(t *testing.T) {
	ctx := context.Background()
	srv, store, sender, ts := newEmailTestRelay(t)
	configureVerifiedEmail(t, ts, sender)
	pushTestOp(t, store, "op-1")
	fire := time.Now().Add(time.Hour).UnixMicro()
	status, raw := emailDo(t, ts, http.MethodPut, "/v1/email/reminders", protocol.EmailScheduleRequest{
		BaseSeq: 1, Reminders: []protocol.EmailReminder{{ReminderID: "rem-bad", TodoID: "todo-1", FireAt: fire}},
	})
	if status != http.StatusOK {
		t.Fatalf("schedule = %d %s", status, raw)
	}
	forceEmailDue(t, store, "rem-bad")
	sender.setFail(&EmailSendError{Provider: "resend", StatusCode: http.StatusUnprocessableEntity, Code: "validation_error", Message: "recipient rejected", Retryable: false})
	sender.reset()
	if processed, err := srv.ProcessEmailQueue(ctx); err != nil || processed != 1 {
		t.Fatalf("process = %d, %v", processed, err)
	}
	if d := findDelivery(t, ts, "rem-bad"); d.Status != "failed" || d.Attempts != 1 || !strings.Contains(d.LastError, "recipient rejected") {
		t.Fatalf("permanent failure delivery = %+v", d)
	}
	forceEmailDue(t, store, "rem-bad")
	if processed, err := srv.ProcessEmailQueue(ctx); err != nil || processed != 0 {
		t.Fatalf("failed delivery retried = %d, %v", processed, err)
	}
}

func TestProcessEmailQueueUsesDeliveryIDAsIdempotencyKey(t *testing.T) {
	ctx := context.Background()
	srv, store, sender, ts := newEmailTestRelay(t)
	configureVerifiedEmail(t, ts, sender)
	pushTestOp(t, store, "op-1")
	fire := time.Now().Add(time.Hour).UnixMicro()
	status, raw := emailDo(t, ts, http.MethodPut, "/v1/email/reminders", protocol.EmailScheduleRequest{
		BaseSeq: 1, Reminders: []protocol.EmailReminder{{ReminderID: "rem-idem", TodoID: "todo-1", FireAt: fire}},
	})
	if status != http.StatusOK {
		t.Fatalf("schedule = %d %s", status, raw)
	}
	delivery := findDelivery(t, ts, "rem-idem")
	forceEmailDue(t, store, "rem-idem")
	sender.reset()
	if processed, err := srv.ProcessEmailQueue(ctx); err != nil || processed != 1 {
		t.Fatalf("process = %d, %v", processed, err)
	}
	msgs := sender.messages()
	if len(msgs) != 1 || msgs[0].IdempotencyKey != delivery.ID || msgs[0].IdempotencyKey == "" {
		t.Fatalf("messages = %+v, delivery id %q", msgs, delivery.ID)
	}
}
