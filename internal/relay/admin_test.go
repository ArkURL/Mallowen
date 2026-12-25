package relay

import (
	"bytes"
	"context"
	"encoding/json"
	"log"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"
)

func TestAdminDisabledWithoutToken(t *testing.T) {
	_, _, _, ts := newEmailTestRelay(t)
	for _, path := range []string{"/admin", "/admin/api/status"} {
		resp, err := http.Get(ts.URL + path)
		if err != nil {
			t.Fatal(err)
		}
		resp.Body.Close()
		if resp.StatusCode != http.StatusNotFound {
			t.Fatalf("%s status = %d, want 404", path, resp.StatusCode)
		}
	}
}

func adminLoginClient(t *testing.T, ts *httptest.Server, token string) (*http.Client, string, string) {
	t.Helper()
	jar, err := cookiejar.New(nil)
	if err != nil {
		t.Fatal(err)
	}
	client := &http.Client{Jar: jar}
	resp, err := client.PostForm(ts.URL+"/admin/login", url.Values{"token": {token}})
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	var buf bytes.Buffer
	_, _ = buf.ReadFrom(resp.Body)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("login status = %d body=%s", resp.StatusCode, buf.String())
	}
	csrf := regexp.MustCompile(`window\.__ADMIN_CSRF__ = "([^"]+)"`).FindStringSubmatch(buf.String())
	if len(csrf) != 2 {
		t.Fatalf("csrf missing from dashboard: %s", buf.String())
	}
	return client, csrf[1], buf.String()
}

func adminRequest(t *testing.T, client *http.Client, method, url, csrf string, body any) (int, []byte) {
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
	req, err := http.NewRequest(method, url, reader)
	if err != nil {
		t.Fatal(err)
	}
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	if csrf != "" {
		req.Header.Set("X-Admin-CSRF", csrf)
	}
	resp, err := client.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	var buf bytes.Buffer
	_, _ = buf.ReadFrom(resp.Body)
	return resp.StatusCode, buf.Bytes()
}

func TestAdminAuthStatusDevicesBackupEmail(t *testing.T) {
	srv, store, sender, ts := newEmailTestRelay(t)
	const adminToken = "admin-secret-token-123456"
	backupDir := t.TempDir()
	srv.SetAdminToken(adminToken)
	srv.SetBackupConfig(backupDir, time.Hour, 3)

	// Unauthenticated API calls are rejected.
	if status, _ := adminRequest(t, ts.Client(), http.MethodGet, ts.URL+"/admin/api/status", "", nil); status != http.StatusUnauthorized {
		t.Fatalf("unauthenticated status = %d", status)
	}
	if status, _ := adminRequest(t, ts.Client(), http.MethodPost, ts.URL+"/admin/api/backup", "", nil); status != http.StatusUnauthorized {
		t.Fatalf("unauthenticated backup = %d", status)
	}
	// Login page does not contain the token or dashboard data.
	resp, err := http.Get(ts.URL + "/admin")
	if err != nil {
		t.Fatal(err)
	}
	var loginBody bytes.Buffer
	_, _ = loginBody.ReadFrom(resp.Body)
	resp.Body.Close()
	if resp.StatusCode != http.StatusOK || !strings.Contains(loginBody.String(), `name="token"`) {
		t.Fatalf("login page = %d %s", resp.StatusCode, loginBody.String())
	}
	if strings.Contains(loginBody.String(), adminToken) || strings.Contains(loginBody.String(), "api/status") {
		t.Fatal("login page leaked admin data")
	}
	// Wrong token is rejected.
	badResp, err := http.PostForm(ts.URL+"/admin/login", url.Values{"token": {"wrong"}})
	if err != nil {
		t.Fatal(err)
	}
	var badBody bytes.Buffer
	_, _ = badBody.ReadFrom(badResp.Body)
	badResp.Body.Close()
	if badResp.StatusCode != http.StatusUnauthorized || !strings.Contains(badBody.String(), "管理员令牌不正确") {
		t.Fatalf("wrong login = %d %s", badResp.StatusCode, badBody.String())
	}

	client, csrf, dashboard := adminLoginClient(t, ts, adminToken)
	if strings.Contains(dashboard, adminToken) {
		t.Fatal("dashboard leaked admin token")
	}

	// Status overview.
	status, raw := adminRequest(t, client, http.MethodGet, ts.URL+"/admin/api/status", "", nil)
	if status != http.StatusOK {
		t.Fatalf("status = %d %s", status, raw)
	}
	if strings.Contains(string(raw), adminToken) || strings.Contains(string(raw), "test-token") {
		t.Fatal("status leaked secrets")
	}
	var overview adminStatusResponse
	if err := json.Unmarshal(raw, &overview); err != nil {
		t.Fatal(err)
	}
	if overview.Server.SchemaVersion != latestSchemaVersion() || overview.Server.UptimeSeconds < 0 {
		t.Fatalf("server overview = %+v", overview.Server)
	}
	if overview.Sync.DeviceCount != 1 || overview.Sync.ActiveDeviceCount != 1 {
		t.Fatalf("sync overview = %+v", overview.Sync)
	}
	if !overview.Backup.Configured || overview.Backup.Directory != backupDir || overview.Backup.Keep != 3 {
		t.Fatalf("backup overview = %+v", overview.Backup)
	}
	if !overview.Email.ServerReady || overview.Email.Enabled {
		t.Fatalf("email overview = %+v", overview.Email)
	}
	if overview.WxPusher.ServerReady || overview.WxPusher.Enabled || overview.WxPusher.SPTConfigured {
		t.Fatalf("wxpusher overview = %+v", overview.WxPusher)
	}

	// Devices list and revoke.
	ctx := context.Background()
	extra, err := store.AddDevice(ctx, "iPad", "iOS", "other-token")
	if err != nil {
		t.Fatal(err)
	}
	status, raw = adminRequest(t, client, http.MethodGet, ts.URL+"/admin/api/devices", "", nil)
	if status != http.StatusOK || strings.Contains(string(raw), "public_key") || strings.Contains(string(raw), "other-token") {
		t.Fatalf("devices = %d %s", status, raw)
	}
	if status, _ := adminRequest(t, client, http.MethodPost, ts.URL+"/admin/api/devices/revoke", "", map[string]string{"id": extra.ID}); status != http.StatusForbidden {
		t.Fatalf("revoke without csrf = %d", status)
	}
	status, raw = adminRequest(t, client, http.MethodPost, ts.URL+"/admin/api/devices/revoke", csrf, map[string]string{"id": extra.ID})
	if status != http.StatusOK {
		t.Fatalf("revoke = %d %s", status, raw)
	}
	list, err := store.Devices(ctx)
	if err != nil {
		t.Fatal(err)
	}
	for _, d := range list {
		if d.ID == extra.ID && d.RevokedAt == 0 {
			t.Fatal("device was not revoked")
		}
	}

	// Email test via admin panel.
	configureVerifiedEmail(t, ts, sender)
	sender.reset()
	if status, _ := adminRequest(t, client, http.MethodPost, ts.URL+"/admin/api/email/test", "", nil); status != http.StatusForbidden {
		t.Fatalf("email test without csrf = %d", status)
	}
	status, raw = adminRequest(t, client, http.MethodPost, ts.URL+"/admin/api/email/test", csrf, nil)
	if status != http.StatusOK {
		t.Fatalf("admin email test = %d %s", status, raw)
	}
	if msgs := sender.messages(); len(msgs) != 1 || msgs[0].To != "me@example.com" {
		t.Fatalf("admin test emails = %+v", msgs)
	}
	status, raw = adminRequest(t, client, http.MethodGet, ts.URL+"/admin/api/email/deliveries?limit=10", "", nil)
	if status != http.StatusOK {
		t.Fatalf("deliveries = %d %s", status, raw)
	}
	if !strings.Contains(string(raw), `"deliveries"`) {
		t.Fatalf("deliveries body = %s", raw)
	}

	// Trigger backup and wait for it to finish.
	if status, _ := adminRequest(t, client, http.MethodPost, ts.URL+"/admin/api/backup", "", nil); status != http.StatusForbidden {
		t.Fatalf("backup without csrf = %d", status)
	}
	status, raw = adminRequest(t, client, http.MethodPost, ts.URL+"/admin/api/backup", csrf, nil)
	if status != http.StatusOK {
		t.Fatalf("backup = %d %s", status, raw)
	}
	deadline := time.Now().Add(3 * time.Second)
	for {
		bs := srv.BackupStatus()
		if bs.LastBackupFile != "" && !bs.Running {
			if _, err := os.Stat(filepath.Join(backupDir, bs.LastBackupFile)); err != nil {
				t.Fatalf("backup file missing: %v", err)
			}
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("backup did not finish: %+v", bs)
		}
		time.Sleep(25 * time.Millisecond)
	}

	// Logout invalidates the session.
	if status, _ := adminRequest(t, client, http.MethodPost, ts.URL+"/admin/logout", "", nil); status != http.StatusForbidden {
		t.Fatalf("logout without csrf = %d", status)
	}
	if status, _ := adminRequest(t, client, http.MethodPost, ts.URL+"/admin/logout", csrf, nil); status != http.StatusOK {
		t.Fatalf("logout = %d", status)
	}
	if status, _ := adminRequest(t, client, http.MethodGet, ts.URL+"/admin/api/status", "", nil); status != http.StatusUnauthorized {
		t.Fatalf("status after logout = %d", status)
	}
}

func TestAdminBackupNotConfigured(t *testing.T) {
	srv, _, _, ts := newEmailTestRelay(t)
	srv.SetAdminToken("admin-secret-token-123456")
	client, csrf, _ := adminLoginClient(t, ts, "admin-secret-token-123456")
	status, raw := adminRequest(t, client, http.MethodPost, ts.URL+"/admin/api/backup", csrf, nil)
	if status != http.StatusBadRequest || !strings.Contains(string(raw), "backup_not_configured") {
		t.Fatalf("backup not configured = %d %s", status, raw)
	}
}

func TestAdminLogsDoNotLeakToken(t *testing.T) {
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
	var buf bytes.Buffer
	srv, err := New(store, filepath.Join(dir, "blobs"), 0, log.New(&buf, "", 0))
	if err != nil {
		t.Fatal(err)
	}
	const adminToken = "admin-secret-token-123456"
	srv.SetAdminToken(adminToken)
	ts := httptest.NewServer(srv.Handler())
	t.Cleanup(ts.Close)
	client, _, _ := adminLoginClient(t, ts, adminToken)
	if status, _ := adminRequest(t, client, http.MethodGet, ts.URL+"/admin/api/status", "", nil); status != http.StatusOK {
		t.Fatalf("status = %d", status)
	}
	if strings.Contains(buf.String(), adminToken) {
		t.Fatalf("admin token leaked in logs: %s", buf.String())
	}
}
