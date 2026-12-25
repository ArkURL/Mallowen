package relay

import (
	"crypto/subtle"
	"embed"
	"encoding/json"
	"errors"
	"html/template"
	"net/http"
	"runtime"
	"strconv"
	"strings"
	"time"

	protocol "github.com/arkurl/mallowen-protocol"
)

const (
	adminCookieName = "mallowen_admin"
	adminSessionTTL = 12 * time.Hour
)

//go:embed admin.html
var adminFiles embed.FS

var adminDashboardTmpl = template.Must(template.ParseFS(adminFiles, "admin.html"))

const adminLoginHTML = `<!doctype html>
<html lang="zh-CN">
<head>
<meta charset="utf-8">
<meta name="viewport" content="width=device-width, initial-scale=1">
<title>Mallowen Relay · 登录</title>
<style>
:root{color-scheme:light dark;--bg:#f5f6f8;--card:#fff;--text:#1c2430;--muted:#6b7785;--border:#dfe4ea;--accent:#2f6f5e;--danger:#b42318}
@media (prefers-color-scheme:dark){:root{--bg:#11161d;--card:#1a212b;--text:#e8edf2;--muted:#98a4b3;--border:#2c3643;--accent:#68b59e;--danger:#ff7b72}}
*{box-sizing:border-box}body{margin:0;min-height:100vh;display:grid;place-items:center;background:var(--bg);color:var(--text);font:14px/1.5 -apple-system,BlinkMacSystemFont,"Segoe UI",sans-serif}
form{width:min(360px,calc(100vw - 32px));background:var(--card);border:1px solid var(--border);border-radius:12px;padding:24px;display:grid;gap:12px;box-shadow:0 8px 30px rgba(0,0,0,.08)}
h1{margin:0 0 4px;font-size:18px}p{margin:0;color:var(--muted);font-size:12px}
label{display:grid;gap:6px;font-size:12px;color:var(--muted)}
input{width:100%;height:36px;border:1px solid var(--border);border-radius:8px;background:var(--bg);color:var(--text);padding:0 10px;font-size:14px}
button{height:36px;border:0;border-radius:8px;background:var(--accent);color:#fff;font-size:14px;font-weight:600;cursor:pointer}
.err{color:var(--danger);font-size:12px}
</style>
</head>
<body>
<form method="post" action="/admin/login">
  <div><h1>Mallowen Relay</h1><p>输入管理员令牌进入运维面板</p></div>
  {{if .Error}}<div class="err">{{.Error}}</div>{{end}}
  <label>管理员令牌<input type="password" name="token" autofocus autocomplete="current-password" required></label>
  <button type="submit">登录</button>
</form>
</body>
</html>`

var adminLoginTmpl = template.Must(template.New("admin-login").Parse(adminLoginHTML))

type adminSession struct {
	CSRF    string
	Expires time.Time
}

// SetAdminToken enables the /admin panel with token. Empty disables it.
func (s *Server) SetAdminToken(token string) {
	token = strings.TrimSpace(token)
	s.adminMu.Lock()
	defer s.adminMu.Unlock()
	s.adminToken = token
	if token == "" {
		s.adminSessions = map[string]adminSession{}
	}
}

func (s *Server) adminTokenValue() string {
	s.adminMu.Lock()
	defer s.adminMu.Unlock()
	return s.adminToken
}

func (s *Server) adminAuth(r *http.Request) (adminSession, bool) {
	if s.adminTokenValue() == "" {
		return adminSession{}, false
	}
	c, err := r.Cookie(adminCookieName)
	if err != nil || c.Value == "" {
		return adminSession{}, false
	}
	now := time.Now()
	s.adminMu.Lock()
	defer s.adminMu.Unlock()
	sess, ok := s.adminSessions[c.Value]
	if !ok || now.After(sess.Expires) {
		delete(s.adminSessions, c.Value)
		return adminSession{}, false
	}
	return sess, true
}

func (s *Server) pruneAdminSessionsLocked(now time.Time) {
	for id, sess := range s.adminSessions {
		if now.After(sess.Expires) {
			delete(s.adminSessions, id)
		}
	}
}

func (s *Server) admin(w http.ResponseWriter, r *http.Request) {
	if s.adminTokenValue() == "" {
		writeError(w, http.StatusNotFound, "not_found", "unknown endpoint")
		return
	}
	path := strings.TrimPrefix(r.URL.Path, "/admin")
	switch path {
	case "", "/":
		if r.Method != http.MethodGet {
			methodNotAllowed(w, "GET")
			return
		}
		sess, ok := s.adminAuth(r)
		if !ok {
			s.renderAdminLogin(w, "", http.StatusOK)
			return
		}
		s.renderAdminDashboard(w, sess.CSRF)
	case "/login":
		if r.Method == http.MethodGet {
			http.Redirect(w, r, "/admin", http.StatusSeeOther)
			return
		}
		if r.Method != http.MethodPost {
			methodNotAllowed(w, "GET, POST")
			return
		}
		s.adminLogin(w, r)
	case "/logout":
		if r.Method != http.MethodPost {
			methodNotAllowed(w, "POST")
			return
		}
		sess, ok := s.adminAuth(r)
		if !ok {
			writeAdminError(w, http.StatusUnauthorized, "unauthorized", "login required")
			return
		}
		if !adminCSRFOK(r, sess) {
			writeAdminError(w, http.StatusForbidden, "invalid_csrf", "invalid CSRF token")
			return
		}
		s.adminLogout(w, r)
	case "/api/status":
		if _, ok := s.adminAPIAuth(w, r); !ok {
			return
		}
		if r.Method != http.MethodGet {
			methodNotAllowed(w, "GET")
			return
		}
		s.adminStatus(w, r)
	case "/api/devices":
		if _, ok := s.adminAPIAuth(w, r); !ok {
			return
		}
		if r.Method != http.MethodGet {
			methodNotAllowed(w, "GET")
			return
		}
		s.adminDevices(w, r)
	case "/api/devices/revoke":
		sess, ok := s.adminAPIAuth(w, r)
		if !ok {
			return
		}
		if r.Method != http.MethodPost {
			methodNotAllowed(w, "POST")
			return
		}
		if !adminCSRFOK(r, sess) {
			writeAdminError(w, http.StatusForbidden, "invalid_csrf", "invalid CSRF token")
			return
		}
		s.adminRevokeDevice(w, r)
	case "/api/backup":
		sess, ok := s.adminAPIAuth(w, r)
		if !ok {
			return
		}
		if r.Method != http.MethodPost {
			methodNotAllowed(w, "POST")
			return
		}
		if !adminCSRFOK(r, sess) {
			writeAdminError(w, http.StatusForbidden, "invalid_csrf", "invalid CSRF token")
			return
		}
		s.adminBackup(w, r)
	case "/api/email/deliveries":
		if _, ok := s.adminAPIAuth(w, r); !ok {
			return
		}
		if r.Method != http.MethodGet {
			methodNotAllowed(w, "GET")
			return
		}
		s.adminEmailDeliveries(w, r)
	case "/api/email/test":
		sess, ok := s.adminAPIAuth(w, r)
		if !ok {
			return
		}
		if r.Method != http.MethodPost {
			methodNotAllowed(w, "POST")
			return
		}
		if !adminCSRFOK(r, sess) {
			writeAdminError(w, http.StatusForbidden, "invalid_csrf", "invalid CSRF token")
			return
		}
		s.adminEmailTest(w, r)
	default:
		if strings.HasPrefix(path, "/api/") {
			writeAdminError(w, http.StatusNotFound, "not_found", "unknown endpoint")
			return
		}
		writeError(w, http.StatusNotFound, "not_found", "unknown endpoint")
	}
}

func (s *Server) adminAPIAuth(w http.ResponseWriter, r *http.Request) (adminSession, bool) {
	sess, ok := s.adminAuth(r)
	if !ok {
		writeAdminError(w, http.StatusUnauthorized, "unauthorized", "login required")
		return adminSession{}, false
	}
	return sess, true
}

func adminCSRFOK(r *http.Request, sess adminSession) bool {
	got := strings.TrimSpace(r.Header.Get("X-Admin-CSRF"))
	return got != "" && subtle.ConstantTimeCompare([]byte(got), []byte(sess.CSRF)) == 1
}

func adminSecure(r *http.Request) bool {
	if r.TLS != nil {
		return true
	}
	return strings.EqualFold(strings.TrimSpace(r.Header.Get("X-Forwarded-Proto")), "https")
}

func (s *Server) adminLogin(w http.ResponseWriter, r *http.Request) {
	if !s.adminLimit.allow(clientKey(r)) {
		s.renderAdminLogin(w, "尝试次数过多，请稍后再试。", http.StatusTooManyRequests)
		return
	}
	_ = r.ParseForm()
	token := strings.TrimSpace(r.FormValue("token"))
	expected := s.adminTokenValue()
	if token == "" || subtle.ConstantTimeCompare([]byte(token), []byte(expected)) != 1 {
		s.renderAdminLogin(w, "管理员令牌不正确。", http.StatusUnauthorized)
		return
	}
	sessionID, err := randomSecret(32)
	if err != nil {
		s.fail(w, err)
		return
	}
	csrf, err := randomSecret(24)
	if err != nil {
		s.fail(w, err)
		return
	}
	now := time.Now()
	s.adminMu.Lock()
	s.pruneAdminSessionsLocked(now)
	s.adminSessions[sessionID] = adminSession{CSRF: csrf, Expires: now.Add(adminSessionTTL)}
	s.adminMu.Unlock()
	http.SetCookie(w, &http.Cookie{
		Name: adminCookieName, Value: sessionID, Path: "/admin",
		HttpOnly: true, SameSite: http.SameSiteStrictMode, Secure: adminSecure(r),
		MaxAge: int(adminSessionTTL / time.Second),
	})
	http.Redirect(w, r, "/admin", http.StatusSeeOther)
}

func (s *Server) adminLogout(w http.ResponseWriter, r *http.Request) {
	if c, err := r.Cookie(adminCookieName); err == nil && c.Value != "" {
		s.adminMu.Lock()
		delete(s.adminSessions, c.Value)
		s.adminMu.Unlock()
	}
	http.SetCookie(w, &http.Cookie{
		Name: adminCookieName, Value: "", Path: "/admin", HttpOnly: true,
		SameSite: http.SameSiteStrictMode, Secure: adminSecure(r), MaxAge: -1,
	})
	writeAdminJSON(w, http.StatusOK, map[string]any{"ok": true})
}

func (s *Server) adminSecurityHeaders(w http.ResponseWriter) {
	h := w.Header()
	h.Set("Content-Security-Policy", "default-src 'self'; style-src 'unsafe-inline'; script-src 'unsafe-inline'; img-src 'self' data:; frame-ancestors 'none'; base-uri 'none'; form-action 'self'")
	h.Set("X-Frame-Options", "DENY")
	h.Set("X-Content-Type-Options", "nosniff")
	h.Set("Referrer-Policy", "no-referrer")
	h.Set("Cache-Control", "no-store")
}

func (s *Server) renderAdminLogin(w http.ResponseWriter, message string, status int) {
	s.adminSecurityHeaders(w)
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.WriteHeader(status)
	_ = adminLoginTmpl.Execute(w, map[string]any{"Error": message})
}

func (s *Server) renderAdminDashboard(w http.ResponseWriter, csrf string) {
	s.adminSecurityHeaders(w)
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	if err := adminDashboardTmpl.Execute(w, map[string]any{"CSRF": csrf}); err != nil {
		s.logger.Error("admin template", "error", err)
	}
}

func writeAdminJSON(w http.ResponseWriter, status int, value any) {
	w.Header().Set("Cache-Control", "no-store")
	writeJSON(w, status, value)
}

func writeAdminError(w http.ResponseWriter, status int, code, message string) {
	w.Header().Set("Cache-Control", "no-store")
	writeError(w, status, code, message)
}

func (s *Server) adminFail(w http.ResponseWriter, err error) {
	s.logger.Error("admin error", "error", err)
	writeAdminError(w, http.StatusInternalServerError, "internal", "internal server error")
}

type adminServerStatus struct {
	UptimeSeconds       int64  `json:"uptime_seconds"`
	GoVersion           string `json:"go_version"`
	SchemaVersion       int    `json:"schema_version"`
	RequestsTotal       int64  `json:"requests_total"`
	RequestErrorsTotal  int64  `json:"request_errors_total"`
	OpsPushedTotal      int64  `json:"ops_pushed_total"`
	OpsPulledTotal      int64  `json:"ops_pulled_total"`
	BlobsUploadedTotal  int64  `json:"blobs_uploaded_total"`
	BlobsDownloaded     int64  `json:"blobs_downloaded_total"`
	EmailsSentTotal     int64  `json:"emails_sent_total"`
	EmailsFailedTotal   int64  `json:"emails_failed_total"`
	WxPusherSentTotal   int64  `json:"wxpusher_sent_total"`
	WxPusherFailedTotal int64  `json:"wxpusher_failed_total"`
}

type adminSnapshotStatus struct {
	Seq       int64 `json:"seq"`
	CreatedAt int64 `json:"created_at"`
}

type adminSyncStatus struct {
	MaxOpSeq          int64                `json:"max_op_seq"`
	Snapshot          *adminSnapshotStatus `json:"snapshot,omitempty"`
	BlobBytes         int64                `json:"blob_bytes"`
	BlobQuota         int64                `json:"blob_quota"`
	BlobCount         int                  `json:"blob_count"`
	DeviceCount       int                  `json:"device_count"`
	ActiveDeviceCount int                  `json:"active_device_count"`
}

type adminEmailStatus struct {
	ServerReady bool   `json:"server_ready"`
	Enabled     bool   `json:"enabled"`
	Recipient   string `json:"recipient"`
	ContentMode string `json:"content_mode"`
	Verified    bool   `json:"verified"`
	From        string `json:"from,omitempty"`
	Pending     int    `json:"pending"`
	NextFireAt  int64  `json:"next_fire_at,omitempty"`
}

type adminWxPusherStatus struct {
	ServerReady   bool   `json:"server_ready"`
	Enabled       bool   `json:"enabled"`
	SPTConfigured bool   `json:"spt_configured"`
	SPTHint       string `json:"spt_hint,omitempty"`
	ContentMode   string `json:"content_mode"`
	Pending       int    `json:"pending"`
	NextFireAt    int64  `json:"next_fire_at,omitempty"`
}

type adminStatusResponse struct {
	Server   adminServerStatus   `json:"server"`
	Sync     adminSyncStatus     `json:"sync"`
	Backup   BackupStatus        `json:"backup"`
	Email    adminEmailStatus    `json:"email"`
	WxPusher adminWxPusherStatus `json:"wxpusher"`
}

func (s *Server) adminStatus(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	schema, err := s.store.schemaVersion(ctx)
	if err != nil {
		s.adminFail(w, err)
		return
	}
	maxSeq, err := s.store.MaxOpSeq(ctx)
	if err != nil {
		s.adminFail(w, err)
		return
	}
	blobBytes, err := s.store.BlobBytes(ctx)
	if err != nil {
		s.adminFail(w, err)
		return
	}
	blobCount, err := s.store.BlobCount(ctx)
	if err != nil {
		s.adminFail(w, err)
		return
	}
	devices, err := s.store.Devices(ctx)
	if err != nil {
		s.adminFail(w, err)
		return
	}
	active := 0
	for _, d := range devices {
		if d.RevokedAt == 0 {
			active++
		}
	}
	syncStatus := adminSyncStatus{
		MaxOpSeq: maxSeq, BlobBytes: blobBytes, BlobQuota: s.blobQuota,
		BlobCount: blobCount, DeviceCount: len(devices), ActiveDeviceCount: active,
	}
	if snap, err := s.store.LatestSnapshot(ctx); err == nil {
		syncStatus.Snapshot = &adminSnapshotStatus{Seq: snap.Seq, CreatedAt: snap.CreatedAt}
	} else if !errors.Is(err, ErrNotFound) {
		s.adminFail(w, err)
		return
	}
	cfg, err := s.store.EmailConfig(ctx)
	if err != nil {
		s.adminFail(w, err)
		return
	}
	wxCfg, err := s.store.WxPusherConfig(ctx)
	if err != nil {
		s.adminFail(w, err)
		return
	}
	emailPending, emailNext, err := s.store.PendingDeliverySummary(ctx, channelEmail)
	if err != nil {
		s.adminFail(w, err)
		return
	}
	wxPending, wxNext, err := s.store.PendingDeliverySummary(ctx, channelWxPusher)
	if err != nil {
		s.adminFail(w, err)
		return
	}
	resp := adminStatusResponse{
		Server: adminServerStatus{
			UptimeSeconds: int64(time.Since(s.started).Seconds()), GoVersion: runtime.Version(),
			SchemaVersion: schema,
			RequestsTotal: s.metrics.requests.Load(), RequestErrorsTotal: s.metrics.errors.Load(),
			OpsPushedTotal: s.metrics.opsPushed.Load(), OpsPulledTotal: s.metrics.opsPulled.Load(),
			BlobsUploadedTotal: s.metrics.blobsUploaded.Load(), BlobsDownloaded: s.metrics.blobsDownloaded.Load(),
			EmailsSentTotal: s.metrics.emailsSent.Load(), EmailsFailedTotal: s.metrics.emailsFailed.Load(),
			WxPusherSentTotal: s.metrics.wxpusherSent.Load(), WxPusherFailedTotal: s.metrics.wxpusherFailed.Load(),
		},
		Sync:   syncStatus,
		Backup: s.BackupStatus(),
		Email: adminEmailStatus{
			ServerReady: s.emailSender != nil, Enabled: cfg.Enabled, Recipient: cfg.Recipient,
			ContentMode: cfg.ContentMode, Verified: cfg.Verified(), From: s.emailFrom,
			Pending: emailPending, NextFireAt: emailNext,
		},
		WxPusher: adminWxPusherStatus{
			ServerReady: s.wxSender != nil, Enabled: wxCfg.Enabled,
			SPTConfigured: wxCfg.Configured(), SPTHint: wxPusherSPTHint(wxCfg.SPT),
			ContentMode: wxCfg.ContentMode, Pending: wxPending, NextFireAt: wxNext,
		},
	}
	writeAdminJSON(w, http.StatusOK, resp)
}

type adminDevice struct {
	ID         string `json:"id"`
	Name       string `json:"name"`
	Platform   string `json:"platform"`
	CreatedAt  int64  `json:"created_at"`
	LastSeenAt int64  `json:"last_seen_at"`
	RevokedAt  int64  `json:"revoked_at"`
}

func (s *Server) adminDevices(w http.ResponseWriter, r *http.Request) {
	list, err := s.store.Devices(r.Context())
	if err != nil {
		s.adminFail(w, err)
		return
	}
	out := make([]adminDevice, 0, len(list))
	for _, d := range list {
		out = append(out, adminDevice{
			ID: d.ID, Name: d.Name, Platform: d.Platform,
			CreatedAt: d.CreatedAt, LastSeenAt: d.LastSeenAt, RevokedAt: d.RevokedAt,
		})
	}
	writeAdminJSON(w, http.StatusOK, map[string]any{"devices": out})
}

func (s *Server) adminRevokeDevice(w http.ResponseWriter, r *http.Request) {
	var req struct {
		ID string `json:"id"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 16<<10)).Decode(&req); err != nil {
		writeAdminError(w, http.StatusBadRequest, "invalid_request", "invalid JSON body")
		return
	}
	id := strings.TrimSpace(req.ID)
	if id == "" {
		writeAdminError(w, http.StatusBadRequest, "invalid_request", "device id is required")
		return
	}
	list, err := s.store.Devices(r.Context())
	if err != nil {
		s.adminFail(w, err)
		return
	}
	found := false
	for _, d := range list {
		if d.ID == id {
			found = true
			break
		}
	}
	if !found {
		writeAdminError(w, http.StatusNotFound, "not_found", "device not found")
		return
	}
	if err := s.store.RevokeDevice(r.Context(), id); err != nil {
		s.adminFail(w, err)
		return
	}
	writeAdminJSON(w, http.StatusOK, map[string]any{"revoked": true})
}

func (s *Server) adminBackup(w http.ResponseWriter, r *http.Request) {
	switch err := s.TriggerBackup(); {
	case err == nil:
		writeAdminJSON(w, http.StatusOK, map[string]any{"started": true})
	case errors.Is(err, ErrBackupNotConfigured):
		writeAdminError(w, http.StatusBadRequest, "backup_not_configured", "backup directory is not configured")
	case errors.Is(err, ErrBackupRunning):
		writeAdminError(w, http.StatusConflict, "backup_running", "a backup is already running")
	default:
		s.adminFail(w, err)
	}
}

func (s *Server) adminEmailDeliveries(w http.ResponseWriter, r *http.Request) {
	limit := 50
	if v := r.URL.Query().Get("limit"); v != "" {
		n, err := strconv.Atoi(v)
		if err != nil || n < 1 || n > 100 {
			writeAdminError(w, http.StatusBadRequest, "invalid_request", "limit must be between 1 and 100")
			return
		}
		limit = n
	}
	list, err := s.store.EmailDeliveries(r.Context(), limit)
	if err != nil {
		s.adminFail(w, err)
		return
	}
	writeAdminJSON(w, http.StatusOK, list)
}

func (s *Server) adminEmailTest(w http.ResponseWriter, r *http.Request) {
	if err := s.testEmail(r.Context()); err != nil {
		switch {
		case errors.Is(err, ErrEmailUnavailable):
			writeAdminError(w, http.StatusServiceUnavailable, "email_unavailable", "email service is not configured")
		case errors.Is(err, ErrEmailNotConfigured):
			writeAdminError(w, http.StatusBadRequest, "email_not_configured", "recipient email is not configured")
		case errors.Is(err, ErrEmailNotVerified):
			writeAdminError(w, http.StatusConflict, "email_not_verified", "email is disabled or recipient is not verified")
		default:
			s.adminFail(w, err)
		}
		return
	}
	writeAdminJSON(w, http.StatusOK, protocol.EmailTestResult{Sent: true})
}
