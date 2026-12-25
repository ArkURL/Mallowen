//go:build darwin || windows || linux

package main

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"

	"github.com/egoist/mygo/ui"

	protocol "github.com/arkurl/mallowen-protocol"
)

type fakeEmailAPI struct {
	mu          sync.Mutex
	cfg         protocol.EmailConfig
	code        string
	verifyCount int
	testCount   int
	schedule    protocol.EmailScheduleRequest
	scheduleSet bool
}

func (f *fakeEmailAPI) config() protocol.EmailConfig {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.cfg
}

func (f *fakeEmailAPI) lastSchedule() (protocol.EmailScheduleRequest, bool) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.schedule, f.scheduleSet
}

func (f *fakeEmailAPI) handler() http.Handler {
	write := func(w http.ResponseWriter, status int, v any) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(status)
		_ = json.NewEncoder(w).Encode(v)
	}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer test-token" {
			write(w, http.StatusUnauthorized, map[string]string{"error": "unauthorized"})
			return
		}
		switch r.URL.Path {
		case "/v1/email/config":
			f.mu.Lock()
			defer f.mu.Unlock()
			switch r.Method {
			case http.MethodGet:
				write(w, http.StatusOK, f.cfg)
			case http.MethodPut:
				var update protocol.EmailConfigUpdate
				if err := json.NewDecoder(r.Body).Decode(&update); err != nil {
					write(w, http.StatusBadRequest, map[string]string{"error": "invalid_request"})
					return
				}
				if !strings.EqualFold(f.cfg.Recipient, strings.TrimSpace(update.Recipient)) {
					f.cfg.Verified = false
				}
				f.cfg.Enabled = update.Enabled
				f.cfg.Recipient = strings.TrimSpace(update.Recipient)
				if update.ContentMode == "" {
					update.ContentMode = protocol.EmailContentGeneric
				}
				f.cfg.ContentMode = update.ContentMode
				f.cfg.UpdatedAt++
				write(w, http.StatusOK, f.cfg)
			}
		case "/v1/email/verify":
			f.mu.Lock()
			defer f.mu.Unlock()
			if f.cfg.Recipient == "" {
				write(w, http.StatusBadRequest, map[string]string{"error": "email_not_configured"})
				return
			}
			f.code = "123456"
			f.verifyCount++
			write(w, http.StatusOK, protocol.EmailVerifyResult{Sent: true, ExpiresAt: 123})
		case "/v1/email/verify/confirm":
			f.mu.Lock()
			defer f.mu.Unlock()
			var req protocol.EmailVerifyConfirm
			_ = json.NewDecoder(r.Body).Decode(&req)
			if req.Code != f.code || req.Code == "" {
				write(w, http.StatusBadRequest, map[string]string{"error": "invalid_code"})
				return
			}
			f.cfg.Verified = true
			write(w, http.StatusOK, f.cfg)
		case "/v1/email/test":
			f.mu.Lock()
			defer f.mu.Unlock()
			if !f.cfg.Enabled || !f.cfg.Verified {
				write(w, http.StatusConflict, map[string]string{"error": "email_not_verified"})
				return
			}
			f.testCount++
			write(w, http.StatusOK, protocol.EmailTestResult{Sent: true})
		case "/v1/email/reminders":
			f.mu.Lock()
			defer f.mu.Unlock()
			switch r.Method {
			case http.MethodGet:
				write(w, http.StatusOK, protocol.EmailReminderList{Reminders: []protocol.EmailReminderInfo{}, UpdatedAt: f.cfg.UpdatedAt})
			case http.MethodPut:
				var req protocol.EmailScheduleRequest
				if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
					write(w, http.StatusBadRequest, map[string]string{"error": "invalid_request"})
					return
				}
				f.schedule = req
				f.scheduleSet = true
				var next int64
				for _, rem := range req.Reminders {
					if next == 0 || rem.FireAt < next {
						next = rem.FireAt
					}
				}
				write(w, http.StatusOK, protocol.EmailScheduleResult{Scheduled: len(req.Reminders), NextFireAt: next, ServerTime: 1})
			}
		case "/v1/email/deliveries":
			write(w, http.StatusOK, protocol.EmailDeliveryList{Deliveries: []protocol.EmailDelivery{}})
		default:
			write(w, http.StatusNotFound, map[string]string{"error": "not_found"})
		}
	})
}

func TestEmailSettingsFlow(t *testing.T) {
	api := &fakeEmailAPI{cfg: protocol.EmailConfig{
		ServerReady: true, From: "Mallowen <test@example.com>", ContentMode: protocol.EmailContentGeneric,
	}}
	ts := httptest.NewServer(api.handler())
	t.Cleanup(ts.Close)

	u := previewUI(t)
	u.app.Settings.SyncURL = ts.URL
	u.syncToken = "test-token"
	u.settingsSection = "notifications"
	tt := ui.NewTester(u.settingsView, 1040, 1000)
	styleTester(tt)
	tt.Frame()
	u.loadEmailConfig()
	tt.Frame()
	if !u.emailLoaded || !u.emailServerReady || u.emailError != "" {
		t.Fatalf("loaded email state: loaded=%v ready=%v err=%q", u.emailLoaded, u.emailServerReady, u.emailError)
	}
	for _, text := range []string{u.t("settings.email_enable"), u.t("settings.email_recipient"), u.t("settings.email_status")} {
		if !tt.HasText(text) {
			t.Fatalf("email settings missing %q: %q", text, tt.Texts())
		}
	}

	u.emailRecipient = "me@example.com"
	u.emailEnabled = true
	u.saveEmailConfig()
	tt.Frame()
	if cfg := api.config(); !cfg.Enabled || cfg.Recipient != "me@example.com" || cfg.ContentMode != protocol.EmailContentGeneric {
		t.Fatalf("saved config = %+v", cfg)
	}
	if u.emailVerified {
		t.Fatal("new recipient marked verified")
	}

	if err := tt.Click(u.t("settings.email_send_code")); err != nil {
		t.Fatalf("click send code: %v", err)
	}
	tt.Frame()
	if api.verifyCount != 1 || !u.emailVerifySent || u.emailError != "" {
		t.Fatalf("after send code: count=%d sent=%v err=%q", api.verifyCount, u.emailVerifySent, u.emailError)
	}
	if !tt.HasText(u.t("settings.email_code")) {
		t.Fatalf("verification code input missing: %q", tt.Texts())
	}
	u.emailCode = "123456"
	tt.Frame()
	if err := tt.Click(u.t("settings.email_verify")); err != nil {
		t.Fatalf("click verify: %v", err)
	}
	tt.Frame()
	if !u.emailVerified || !api.config().Verified {
		t.Fatalf("after verify: ui=%v server=%+v", u.emailVerified, api.config())
	}
	req, ok := api.lastSchedule()
	if !ok || len(req.Reminders) == 0 {
		t.Fatalf("email schedule not pushed after verify: %+v", req)
	}
	if req.Reminders[0].Title != "" || req.Reminders[0].Body != "" || req.Reminders[0].Project != "" {
		t.Fatalf("generic schedule leaked content: %+v", req.Reminders[0])
	}
	if u.emailPending != len(req.Reminders) {
		t.Fatalf("pending = %d, want %d", u.emailPending, len(req.Reminders))
	}
	if !tt.HasText(u.tf("settings.email_pending", len(req.Reminders))) {
		t.Fatalf("pending count missing: %q", tt.Texts())
	}

	u.emailContentMode = protocol.EmailContentFull
	u.saveEmailConfig()
	tt.Frame()
	req, _ = api.lastSchedule()
	if len(req.Reminders) == 0 || req.Reminders[0].Title == "" {
		t.Fatalf("full schedule missing title: %+v", req.Reminders)
	}

	if err := tt.Click(u.t("settings.email_send_test")); err != nil {
		t.Fatalf("click test email: %v", err)
	}
	tt.Frame()
	if api.testCount != 1 || !strings.Contains(u.emailNotice, "me@example.com") {
		t.Fatalf("test email: count=%d notice=%q err=%q", api.testCount, u.emailNotice, u.emailError)
	}
}

func TestEmailSettingsRequiresSync(t *testing.T) {
	u := previewUI(t)
	u.settingsSection = "notifications"
	tt := ui.NewTester(u.settingsView, 1040, 1000)
	styleTester(tt)
	tt.Frame()
	if !tt.HasText(u.t("settings.email_requires_sync")) {
		t.Fatalf("email settings without sync: %q", tt.Texts())
	}
}
