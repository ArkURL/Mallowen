package relay

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	protocol "github.com/arkurl/mallowen-protocol"
)

func TestNewWxPusherSenderValidation(t *testing.T) {
	cases := []struct {
		name string
		cfg  WxPusherSenderConfig
	}{
		{"bad url", WxPusherSenderConfig{BaseURL: "ftp://wxpusher.zjiecode.com"}},
		{"relative url", WxPusherSenderConfig{BaseURL: "/api"}},
		{"unknown mode", WxPusherSenderConfig{Mode: "topic"}},
		{"app mode without token", WxPusherSenderConfig{Mode: "app"}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if _, err := NewWxPusherSender(tc.cfg); err == nil {
				t.Fatalf("NewWxPusherSender(%+v) succeeded, want error", tc.cfg)
			}
		})
	}
	sender, err := NewWxPusherSender(WxPusherSenderConfig{})
	if err != nil {
		t.Fatal(err)
	}
	if sender.Mode() != "spt" || sender.baseURL != defaultWxPusherBaseURL {
		t.Fatalf("sender = %+v", sender)
	}
}

func TestWxPusherSenderSimplePush(t *testing.T) {
	var got struct {
		method string
		path   string
		body   wxPusherPayload
	}
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		got.method = r.Method
		got.path = r.URL.Path
		raw, _ := io.ReadAll(r.Body)
		if err := json.Unmarshal(raw, &got.body); err != nil {
			t.Errorf("decode body: %v", err)
		}
		_, _ = w.Write([]byte(`{"code":1000,"msg":"处理成功","success":true,"data":[]}`))
	}))
	defer ts.Close()
	sender, err := NewWxPusherSender(WxPusherSenderConfig{BaseURL: ts.URL})
	if err != nil {
		t.Fatal(err)
	}
	if err := sender.Send(context.Background(), WxPusherMessage{
		SPT: "SPT_test_token", Summary: "提醒", Content: "hello",
	}); err != nil {
		t.Fatalf("Send: %v", err)
	}
	if got.method != http.MethodPost || got.path != "/api/send/message/simple-push" {
		t.Fatalf("request = %s %s", got.method, got.path)
	}
	if got.body.SPT != "SPT_test_token" || got.body.Summary != "提醒" || got.body.Content != "hello" || got.body.ContentType != 1 {
		t.Fatalf("body = %+v", got.body)
	}
	if got.body.AppToken != "" || len(got.body.UIDs) != 0 {
		t.Fatalf("spt payload leaked app fields: %+v", got.body)
	}
}

func TestWxPusherSenderAppModeReserved(t *testing.T) {
	var got struct {
		path string
		body wxPusherPayload
	}
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		got.path = r.URL.Path
		raw, _ := io.ReadAll(r.Body)
		_ = json.Unmarshal(raw, &got.body)
		_, _ = w.Write([]byte(`{"code":1000,"msg":"ok","success":true}`))
	}))
	defer ts.Close()
	sender, err := NewWxPusherSender(WxPusherSenderConfig{BaseURL: ts.URL, Mode: "app", AppToken: "AT_test"})
	if err != nil {
		t.Fatal(err)
	}
	if err := sender.Send(context.Background(), WxPusherMessage{UID: "UID_1", Summary: "s", Content: "c"}); err != nil {
		t.Fatalf("Send: %v", err)
	}
	if got.path != "/api/send/message" || got.body.AppToken != "AT_test" || len(got.body.UIDs) != 1 || got.body.UIDs[0] != "UID_1" || got.body.SPT != "" {
		t.Fatalf("app payload = path %s %+v", got.path, got.body)
	}
}

func TestWxPusherSenderErrors(t *testing.T) {
	// API-level rejection with HTTP 200 is not retryable.
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"code":1001,"msg":"invalid spt","success":false}`))
	}))
	defer ts.Close()
	sender, err := NewWxPusherSender(WxPusherSenderConfig{BaseURL: ts.URL})
	if err != nil {
		t.Fatal(err)
	}
	err = sender.Send(context.Background(), WxPusherMessage{SPT: "SPT_bad", Summary: "s", Content: "c"})
	var sendErr *SendError
	if !errors.As(err, &sendErr) || sendErr.Retryable || sendErr.Code != "1001" || !strings.Contains(sendErr.Message, "invalid spt") {
		t.Fatalf("api error = %#v", err)
	}

	// HTTP 5xx is retryable.
	ts2 := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusBadGateway)
		_, _ = w.Write([]byte(`{"code":500,"msg":"upstream error"}`))
	}))
	defer ts2.Close()
	sender2, err := NewWxPusherSender(WxPusherSenderConfig{BaseURL: ts2.URL})
	if err != nil {
		t.Fatal(err)
	}
	err = sender2.Send(context.Background(), WxPusherMessage{SPT: "SPT_test", Summary: "s", Content: "c"})
	if !errors.As(err, &sendErr) || !sendErr.Retryable || sendErr.StatusCode != http.StatusBadGateway {
		t.Fatalf("http error = %#v", err)
	}

	// Missing SPT / content is rejected before any request.
	if err := sender.Send(context.Background(), WxPusherMessage{Summary: "s", Content: "c"}); err == nil {
		t.Fatal("empty SPT succeeded")
	}
	if err := sender.Send(context.Background(), WxPusherMessage{SPT: "SPT_test", Summary: "s"}); err == nil {
		t.Fatal("empty content succeeded")
	}
	if err := sender.Send(context.Background(), WxPusherMessage{SPT: "SPT bad", Summary: "s", Content: "c"}); err == nil {
		t.Fatal("invalid SPT succeeded")
	}
}

type fakeWxPusherSender struct {
	mu    sync.Mutex
	msgs  []WxPusherMessage
	fail  error
	sends int
}

func (f *fakeWxPusherSender) Send(_ context.Context, msg WxPusherMessage) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.sends++
	if f.fail != nil {
		return f.fail
	}
	f.msgs = append(f.msgs, msg)
	return nil
}

func (f *fakeWxPusherSender) Mode() string { return "spt" }

func (f *fakeWxPusherSender) messages() []WxPusherMessage {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]WxPusherMessage(nil), f.msgs...)
}

func (f *fakeWxPusherSender) setFail(err error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.fail = err
}

func (f *fakeWxPusherSender) reset() {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.msgs = nil
	f.sends = 0
}

func newWxPusherTestRelay(t *testing.T) (*Server, *Store, *fakeEmailSender, *fakeWxPusherSender, *httptest.Server) {
	t.Helper()
	srv, store, emailSender, ts := newEmailTestRelay(t)
	wxSender := &fakeWxPusherSender{}
	srv.SetWxPusherSender(wxSender)
	return srv, store, emailSender, wxSender, ts
}

func findDeliveriesFor(t *testing.T, ts *httptest.Server, reminderID string) []protocol.EmailDelivery {
	t.Helper()
	status, raw := emailDo(t, ts, http.MethodGet, "/v1/email/deliveries?limit=100", nil)
	if status != http.StatusOK {
		t.Fatalf("deliveries = %d %s", status, raw)
	}
	list := emailDecode[protocol.EmailDeliveryList](t, raw)
	var out []protocol.EmailDelivery
	for _, d := range list.Deliveries {
		if d.ReminderID == reminderID {
			out = append(out, d)
		}
	}
	return out
}

func TestWxPusherConfigAndTest(t *testing.T) {
	_, _, _, wxSender, ts := newWxPusherTestRelay(t)

	status, raw := emailDo(t, ts, http.MethodGet, "/v1/wxpusher/config", nil)
	if status != http.StatusOK {
		t.Fatalf("get config = %d %s", status, raw)
	}
	cfg := emailDecode[protocol.WxPusherConfig](t, raw)
	if !cfg.ServerReady || cfg.Enabled || cfg.SPTConfigured || cfg.ContentMode != protocol.EmailContentGeneric {
		t.Fatalf("initial config = %+v", cfg)
	}
	if status, _ := emailDo(t, ts, http.MethodPut, "/v1/wxpusher/config", protocol.WxPusherConfigUpdate{Enabled: true, ContentMode: protocol.EmailContentGeneric}); status != http.StatusBadRequest {
		t.Fatalf("enable without spt status = %d", status)
	}
	if status, _ := emailDo(t, ts, http.MethodPut, "/v1/wxpusher/config", protocol.WxPusherConfigUpdate{Enabled: true, SPT: "SPT bad", ContentMode: protocol.EmailContentGeneric}); status != http.StatusBadRequest {
		t.Fatalf("invalid spt status = %d", status)
	}
	if status, _ := emailDo(t, ts, http.MethodPut, "/v1/wxpusher/config", protocol.WxPusherConfigUpdate{Enabled: true, SPT: "SPT_test_token", ContentMode: "loud"}); status != http.StatusBadRequest {
		t.Fatalf("invalid content mode status = %d", status)
	}
	status, raw = emailDo(t, ts, http.MethodPut, "/v1/wxpusher/config", protocol.WxPusherConfigUpdate{
		Enabled: true, SPT: "SPT_test_token", ContentMode: protocol.EmailContentGeneric,
	})
	if status != http.StatusOK {
		t.Fatalf("put config = %d %s", status, raw)
	}
	if strings.Contains(string(raw), "SPT_test_token") {
		t.Fatalf("config response leaked SPT: %s", raw)
	}
	cfg = emailDecode[protocol.WxPusherConfig](t, raw)
	if !cfg.Enabled || !cfg.SPTConfigured || cfg.SPTHint != "…oken" {
		t.Fatalf("config after put = %+v", cfg)
	}
	// Updating without SPT keeps the stored token.
	status, raw = emailDo(t, ts, http.MethodPut, "/v1/wxpusher/config", protocol.WxPusherConfigUpdate{
		Enabled: true, ContentMode: protocol.EmailContentFull,
	})
	if status != http.StatusOK {
		t.Fatalf("put config keep spt = %d %s", status, raw)
	}
	if cfg = emailDecode[protocol.WxPusherConfig](t, raw); !cfg.SPTConfigured || cfg.ContentMode != protocol.EmailContentFull || cfg.SPTHint != "…oken" {
		t.Fatalf("config after update = %+v", cfg)
	}
	status, raw = emailDo(t, ts, http.MethodGet, "/v1/wxpusher/config", nil)
	if status != http.StatusOK || strings.Contains(string(raw), "SPT_test_token") {
		t.Fatalf("get config leaked SPT: %d %s", status, raw)
	}

	wxSender.reset()
	status, raw = emailDo(t, ts, http.MethodPost, "/v1/wxpusher/test", nil)
	if status != http.StatusOK {
		t.Fatalf("test = %d %s", status, raw)
	}
	msgs := wxSender.messages()
	if len(msgs) != 1 || msgs[0].SPT != "SPT_test_token" || !strings.Contains(msgs[0].Content, "test message") {
		t.Fatalf("test messages = %+v", msgs)
	}

	// Disabling blocks test sends.
	status, raw = emailDo(t, ts, http.MethodPut, "/v1/wxpusher/config", protocol.WxPusherConfigUpdate{
		Enabled: false, ContentMode: protocol.EmailContentGeneric,
	})
	if status != http.StatusOK {
		t.Fatalf("disable = %d %s", status, raw)
	}
	if status, raw := emailDo(t, ts, http.MethodPost, "/v1/wxpusher/test", nil); status != http.StatusConflict || !strings.Contains(string(raw), "wxpusher_disabled") {
		t.Fatalf("test disabled = %d %s", status, raw)
	}
}

func TestWxPusherUnavailableWithoutSender(t *testing.T) {
	_, _, _, ts := newEmailTestRelay(t)
	status, raw := emailDo(t, ts, http.MethodGet, "/v1/wxpusher/config", nil)
	if status != http.StatusOK {
		t.Fatalf("get config = %d %s", status, raw)
	}
	if cfg := emailDecode[protocol.WxPusherConfig](t, raw); cfg.ServerReady {
		t.Fatalf("server_ready without sender = true")
	}
	if status, _ := emailDo(t, ts, http.MethodPut, "/v1/wxpusher/config", protocol.WxPusherConfigUpdate{Enabled: true, SPT: "SPT_test"}); status != http.StatusServiceUnavailable {
		t.Fatalf("enable without sender status = %d", status)
	}
	if status, _ := emailDo(t, ts, http.MethodPost, "/v1/wxpusher/test", nil); status != http.StatusServiceUnavailable {
		t.Fatalf("test without sender status = %d", status)
	}
}

func TestWxPusherOnlyScheduleDelivery(t *testing.T) {
	ctx := context.Background()
	srv, store, emailSender, wxSender, ts := newWxPusherTestRelay(t)
	// A WxPusher-only deployment has no email sender configured.
	srv.SetEmailSender(nil, "")
	status, raw := emailDo(t, ts, http.MethodPut, "/v1/wxpusher/config", protocol.WxPusherConfigUpdate{
		Enabled: true, SPT: "SPT_test_token", ContentMode: protocol.EmailContentGeneric,
	})
	if status != http.StatusOK {
		t.Fatalf("put config = %d %s", status, raw)
	}
	pushTestOp(t, store, "op-1")
	fire := time.Now().Add(time.Hour).UnixMicro()
	status, raw = emailDo(t, ts, http.MethodPut, "/v1/email/reminders", protocol.EmailScheduleRequest{
		BaseSeq: 1, Reminders: []protocol.EmailReminder{{
			ReminderID: "rem-wx", TodoID: "todo-1", FireAt: fire, DueAt: fire,
			Timezone: "Asia/Shanghai", Title: "Secret title", Body: "Secret body", Project: "Work",
		}},
	})
	if status != http.StatusOK {
		t.Fatalf("schedule = %d %s", status, raw)
	}
	deliveries := findDeliveriesFor(t, ts, "rem-wx")
	if len(deliveries) != 1 || deliveries[0].Channel != channelWxPusher || deliveries[0].Recipient != "…oken" {
		t.Fatalf("deliveries = %+v", deliveries)
	}
	forceEmailDue(t, store, "rem-wx")
	wxSender.reset()
	if processed, err := srv.ProcessEmailQueue(ctx); err != nil || processed != 1 {
		t.Fatalf("process = %d, %v", processed, err)
	}
	if len(emailSender.messages()) != 0 {
		t.Fatalf("email sent for wxpusher-only config: %+v", emailSender.messages())
	}
	msgs := wxSender.messages()
	if len(msgs) != 1 || msgs[0].SPT != "SPT_test_token" || msgs[0].Summary != "Mallowen reminder" {
		t.Fatalf("wx messages = %+v", msgs)
	}
	if strings.Contains(msgs[0].Content, "Secret") || !strings.Contains(msgs[0].Content, "Mallowen reminder scheduled for") {
		t.Fatalf("generic content = %q", msgs[0].Content)
	}
	if d := findDeliveriesFor(t, ts, "rem-wx"); len(d) != 1 || d[0].Status != "sent" {
		t.Fatalf("delivery after send = %+v", d)
	}
}

func TestWxPusherFullModeAndMultiChannel(t *testing.T) {
	ctx := context.Background()
	srv, store, emailSender, wxSender, ts := newWxPusherTestRelay(t)
	configureVerifiedEmail(t, ts, emailSender)
	status, raw := emailDo(t, ts, http.MethodPut, "/v1/wxpusher/config", protocol.WxPusherConfigUpdate{
		Enabled: true, SPT: "SPT_test_token", ContentMode: protocol.EmailContentFull,
	})
	if status != http.StatusOK {
		t.Fatalf("put wx config = %d %s", status, raw)
	}
	pushTestOp(t, store, "op-1")
	fire := time.Now().Add(time.Hour).UnixMicro()
	status, raw = emailDo(t, ts, http.MethodPut, "/v1/email/reminders", protocol.EmailScheduleRequest{
		BaseSeq: 1, Reminders: []protocol.EmailReminder{{
			ReminderID: "rem-both", TodoID: "todo-1", FireAt: fire, DueAt: fire,
			Timezone: "Asia/Shanghai", Title: "Full title", Body: "Full body", Project: "Work",
		}},
	})
	if status != http.StatusOK {
		t.Fatalf("schedule = %d %s", status, raw)
	}
	deliveries := findDeliveriesFor(t, ts, "rem-both")
	if len(deliveries) != 2 {
		t.Fatalf("multi-channel deliveries = %+v", deliveries)
	}
	seen := map[string]bool{}
	for _, d := range deliveries {
		seen[d.Channel] = true
	}
	if !seen[channelEmail] || !seen[channelWxPusher] {
		t.Fatalf("channels = %+v", seen)
	}
	forceEmailDue(t, store, "rem-both")
	emailSender.reset()
	wxSender.reset()
	if processed, err := srv.ProcessEmailQueue(ctx); err != nil || processed != 2 {
		t.Fatalf("process = %d, %v", processed, err)
	}
	emails := emailSender.messages()
	if len(emails) != 1 || emails[0].Subject != "Mallowen reminder" || strings.Contains(emails[0].Text, "Full title") {
		t.Fatalf("email messages = %+v", emails)
	}
	msgs := wxSender.messages()
	if len(msgs) != 1 || msgs[0].Summary != "Mallowen reminder: Full title" ||
		!strings.Contains(msgs[0].Content, "Full title") || !strings.Contains(msgs[0].Content, "Full body") ||
		!strings.Contains(msgs[0].Content, "Project: Work") {
		t.Fatalf("wx full message = %+v", msgs)
	}
	for _, d := range findDeliveriesFor(t, ts, "rem-both") {
		if d.Status != "sent" {
			t.Fatalf("delivery not sent = %+v", d)
		}
	}
}

func TestWxPusherDisableCancelsPendingAndKeepsEmail(t *testing.T) {
	ctx := context.Background()
	srv, store, emailSender, wxSender, ts := newWxPusherTestRelay(t)
	configureVerifiedEmail(t, ts, emailSender)
	status, raw := emailDo(t, ts, http.MethodPut, "/v1/wxpusher/config", protocol.WxPusherConfigUpdate{
		Enabled: true, SPT: "SPT_test_token", ContentMode: protocol.EmailContentGeneric,
	})
	if status != http.StatusOK {
		t.Fatalf("put wx config = %d %s", status, raw)
	}
	pushTestOp(t, store, "op-1")
	fire := time.Now().Add(time.Hour).UnixMicro()
	status, raw = emailDo(t, ts, http.MethodPut, "/v1/email/reminders", protocol.EmailScheduleRequest{
		BaseSeq: 1, Reminders: []protocol.EmailReminder{{ReminderID: "rem-keep", TodoID: "todo-1", FireAt: fire}},
	})
	if status != http.StatusOK {
		t.Fatalf("schedule = %d %s", status, raw)
	}
	status, raw = emailDo(t, ts, http.MethodPut, "/v1/wxpusher/config", protocol.WxPusherConfigUpdate{
		Enabled: false, ContentMode: protocol.EmailContentGeneric,
	})
	if status != http.StatusOK {
		t.Fatalf("disable wx = %d %s", status, raw)
	}
	var wxCanceled, emailPending bool
	for _, d := range findDeliveriesFor(t, ts, "rem-keep") {
		switch d.Channel {
		case channelWxPusher:
			wxCanceled = d.Status == "canceled"
		case channelEmail:
			emailPending = d.Status == "pending"
		}
	}
	if !wxCanceled || !emailPending {
		t.Fatalf("deliveries after disable = %+v", findDeliveriesFor(t, ts, "rem-keep"))
	}
	// The email delivery still sends.
	forceEmailDue(t, store, "rem-keep")
	wxSender.reset()
	emailSender.reset()
	if processed, err := srv.ProcessEmailQueue(ctx); err != nil || processed != 1 {
		t.Fatalf("process = %d, %v", processed, err)
	}
	if len(emailSender.messages()) != 1 || len(wxSender.messages()) != 0 {
		t.Fatalf("sent email=%d wx=%d", len(emailSender.messages()), len(wxSender.messages()))
	}
	// Pending reminder count reflects only the email delivery.
	status, raw = emailDo(t, ts, http.MethodGet, "/v1/email/reminders", nil)
	if status != http.StatusOK || len(emailDecode[protocol.EmailReminderList](t, raw).Reminders) != 0 {
		t.Fatalf("reminders after send = %d %s", status, raw)
	}
}

func TestAdminStatusWxPusherDoesNotLeakSPT(t *testing.T) {
	srv, _, _, _, ts := newWxPusherTestRelay(t)
	const adminToken = "admin-secret-token-123456"
	srv.SetAdminToken(adminToken)
	status, raw := emailDo(t, ts, http.MethodPut, "/v1/wxpusher/config", protocol.WxPusherConfigUpdate{
		Enabled: true, SPT: "SPT_secret_token", ContentMode: protocol.EmailContentGeneric,
	})
	if status != http.StatusOK {
		t.Fatalf("put config = %d %s", status, raw)
	}
	client, _, dashboard := adminLoginClient(t, ts, adminToken)
	if strings.Contains(dashboard, "SPT_secret_token") {
		t.Fatal("dashboard leaked SPT token")
	}
	status, raw = adminRequest(t, client, http.MethodGet, ts.URL+"/admin/api/status", "", nil)
	if status != http.StatusOK {
		t.Fatalf("status = %d %s", status, raw)
	}
	if strings.Contains(string(raw), "SPT_secret_token") || !strings.Contains(string(raw), "…oken") {
		t.Fatalf("status wxpusher = %s", raw)
	}
	var overview adminStatusResponse
	if err := json.Unmarshal(raw, &overview); err != nil {
		t.Fatal(err)
	}
	if !overview.WxPusher.ServerReady || !overview.WxPusher.Enabled || !overview.WxPusher.SPTConfigured || overview.WxPusher.SPTHint != "…oken" {
		t.Fatalf("wxpusher overview = %+v", overview.WxPusher)
	}
}

func TestWxPusherPermanentErrorNotRetried(t *testing.T) {
	ctx := context.Background()
	srv, store, _, wxSender, ts := newWxPusherTestRelay(t)
	status, raw := emailDo(t, ts, http.MethodPut, "/v1/wxpusher/config", protocol.WxPusherConfigUpdate{
		Enabled: true, SPT: "SPT_test_token", ContentMode: protocol.EmailContentGeneric,
	})
	if status != http.StatusOK {
		t.Fatalf("put config = %d %s", status, raw)
	}
	pushTestOp(t, store, "op-1")
	fire := time.Now().Add(time.Hour).UnixMicro()
	status, raw = emailDo(t, ts, http.MethodPut, "/v1/email/reminders", protocol.EmailScheduleRequest{
		BaseSeq: 1, Reminders: []protocol.EmailReminder{{ReminderID: "rem-bad", TodoID: "todo-1", FireAt: fire}},
	})
	if status != http.StatusOK {
		t.Fatalf("schedule = %d %s", status, raw)
	}
	wxSender.setFail(&SendError{Provider: "wxpusher", StatusCode: http.StatusOK, Code: "1001", Message: "invalid spt", Retryable: false})
	forceEmailDue(t, store, "rem-bad")
	if processed, err := srv.ProcessEmailQueue(ctx); err != nil || processed != 1 {
		t.Fatalf("process = %d, %v", processed, err)
	}
	d := findDeliveriesFor(t, ts, "rem-bad")
	if len(d) != 1 || d[0].Status != "failed" || d[0].Attempts != 1 || !strings.Contains(d[0].LastError, "invalid spt") {
		t.Fatalf("permanent failure = %+v", d)
	}
	forceEmailDue(t, store, "rem-bad")
	if processed, err := srv.ProcessEmailQueue(ctx); err != nil || processed != 0 {
		t.Fatalf("retry after permanent failure = %d, %v", processed, err)
	}
}
