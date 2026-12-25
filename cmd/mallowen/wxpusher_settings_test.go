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

type fakeWxPusherAPI struct {
	mu          sync.Mutex
	cfg         protocol.WxPusherConfig
	emailCfg    protocol.EmailConfig
	spt         string
	testCount   int
	schedule    protocol.EmailScheduleRequest
	scheduleSet bool
}

func (f *fakeWxPusherAPI) config() protocol.WxPusherConfig {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.cfg
}

func (f *fakeWxPusherAPI) lastSchedule() (protocol.EmailScheduleRequest, bool) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.schedule, f.scheduleSet
}

func (f *fakeWxPusherAPI) handler() http.Handler {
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
		case "/v1/wxpusher/config":
			f.mu.Lock()
			defer f.mu.Unlock()
			switch r.Method {
			case http.MethodGet:
				write(w, http.StatusOK, f.cfg)
			case http.MethodPut:
				var update protocol.WxPusherConfigUpdate
				if err := json.NewDecoder(r.Body).Decode(&update); err != nil {
					write(w, http.StatusBadRequest, map[string]string{"error": "invalid_request"})
					return
				}
				if spt := strings.TrimSpace(update.SPT); spt != "" {
					f.spt = spt
					f.cfg.SPTConfigured = true
					if len(spt) > 4 {
						f.cfg.SPTHint = "…" + spt[len(spt)-4:]
					} else {
						f.cfg.SPTHint = "••••"
					}
				}
				if update.Enabled && !f.cfg.SPTConfigured {
					write(w, http.StatusBadRequest, map[string]string{"error": "wxpusher_not_configured"})
					return
				}
				f.cfg.Enabled = update.Enabled
				f.cfg.ContentMode = update.ContentMode
				if f.cfg.ContentMode == "" {
					f.cfg.ContentMode = protocol.EmailContentGeneric
				}
				f.cfg.UpdatedAt++
				write(w, http.StatusOK, f.cfg)
			}
		case "/v1/wxpusher/test":
			f.mu.Lock()
			defer f.mu.Unlock()
			if !f.cfg.Enabled {
				write(w, http.StatusConflict, map[string]string{"error": "wxpusher_disabled"})
				return
			}
			f.testCount++
			write(w, http.StatusOK, protocol.WxPusherTestResult{Sent: true})
		case "/v1/email/config":
			f.mu.Lock()
			defer f.mu.Unlock()
			write(w, http.StatusOK, f.emailCfg)
		case "/v1/email/reminders":
			f.mu.Lock()
			defer f.mu.Unlock()
			if r.Method != http.MethodPut {
				write(w, http.StatusOK, protocol.EmailReminderList{Reminders: []protocol.EmailReminderInfo{}})
				return
			}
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
		default:
			write(w, http.StatusNotFound, map[string]string{"error": "not_found"})
		}
	})
}

func TestWxPusherSettingsFlow(t *testing.T) {
	api := &fakeWxPusherAPI{cfg: protocol.WxPusherConfig{
		ServerReady: true, ContentMode: protocol.EmailContentGeneric,
	}}
	ts := httptest.NewServer(api.handler())
	t.Cleanup(ts.Close)

	u := previewUI(t)
	u.app.Settings.SyncURL = ts.URL
	u.syncToken = "test-token"
	u.settingsSection = "notifications"
	tt := ui.NewTester(u.settingsView, 1040, 1200)
	styleTester(tt)
	tt.Frame()
	u.loadWxPusherConfig()
	tt.Frame()
	if !u.wxLoaded || !u.wxServerReady || u.wxError != "" {
		t.Fatalf("loaded wx state: loaded=%v ready=%v err=%q", u.wxLoaded, u.wxServerReady, u.wxError)
	}
	for _, text := range []string{u.t("settings.wxpusher_enable"), u.t("settings.wxpusher_spt"), u.t("settings.wxpusher_content")} {
		if !tt.HasText(text) {
			t.Fatalf("wx settings missing %q: %q", text, tt.Texts())
		}
	}

	// Enabling without a token is rejected locally.
	u.wxEnabled = true
	u.saveWxPusherConfig()
	tt.Frame()
	if u.wxError != u.t("settings.wxpusher_err_configured") {
		t.Fatalf("missing spt error = %q", u.wxError)
	}

	u.wxSPT = "SPT_test_token"
	u.saveWxPusherConfig()
	tt.Frame()
	cfg := api.config()
	if !cfg.Enabled || !cfg.SPTConfigured || u.wxError != "" || u.wxSPT != "" || u.wxSPTHint != "…oken" {
		t.Fatalf("saved wx config: cfg=%+v ui enabled=%v hint=%q err=%q", cfg, u.wxEnabled, u.wxSPTHint, u.wxError)
	}
	req, ok := api.lastSchedule()
	if !ok || len(req.Reminders) == 0 {
		t.Fatalf("wxpusher schedule not pushed: %+v", req)
	}
	if req.Reminders[0].Title != "" || req.Reminders[0].Body != "" || req.Reminders[0].Project != "" {
		t.Fatalf("generic wx schedule leaked content: %+v", req.Reminders[0])
	}
	if !tt.HasText(u.tf("settings.wxpusher_spt_configured", "…oken")) {
		t.Fatalf("configured hint missing: %q", tt.Texts())
	}

	u.wxContentMode = protocol.EmailContentFull
	u.saveWxPusherConfig()
	tt.Frame()
	req, _ = api.lastSchedule()
	if len(req.Reminders) == 0 || req.Reminders[0].Title == "" {
		t.Fatalf("full wx schedule missing title: %+v", req.Reminders)
	}

	if err := tt.Click(u.t("settings.wxpusher_send_test")); err != nil {
		t.Fatalf("click send test: %v", err)
	}
	tt.Frame()
	if api.testCount != 1 || u.wxNotice != u.t("settings.wxpusher_test_sent") || u.wxError != "" {
		t.Fatalf("test push: count=%d notice=%q err=%q", api.testCount, u.wxNotice, u.wxError)
	}
}

func TestWxPusherSettingsRequiresSync(t *testing.T) {
	u := previewUI(t)
	u.settingsSection = "notifications"
	tt := ui.NewTester(u.settingsView, 1040, 1200)
	styleTester(tt)
	tt.Frame()
	if !tt.HasText(u.t("settings.wxpusher_requires_sync")) {
		t.Fatalf("wxpusher settings without sync: %q", tt.Texts())
	}
}
