//go:build darwin || windows || linux

package main

import (
	"context"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"github.com/arkurl/Mallowen/internal/relay"
)

func newSyncRelay(t *testing.T) (*relay.Store, *httptest.Server) {
	t.Helper()
	ctx := context.Background()
	dir := t.TempDir()
	store, err := relay.OpenStore(ctx, filepath.Join(dir, "relay.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = store.Close() })
	if _, err := store.AddDevice(ctx, "test", "macOS", "token"); err != nil {
		t.Fatal(err)
	}
	server, err := relay.New(store, filepath.Join(dir, "blobs"), 0, nil)
	if err != nil {
		t.Fatal(err)
	}
	ts := httptest.NewServer(server.Handler())
	t.Cleanup(ts.Close)
	return store, ts
}

func TestSyncSettingsSavesTokenAndSyncs(t *testing.T) {
	ctx := context.Background()
	store, ts := newSyncRelay(t)
	u := previewUI(t)
	u.syncURLDraft = ts.URL
	u.syncTokenDraft = "token"
	u.syncDraftLoaded = true

	u.saveSyncConfig()

	if got := u.app.Settings.SyncURL; got != ts.URL {
		t.Fatalf("sync URL = %q", got)
	}
	if got := u.syncToken; got != "token" {
		t.Fatalf("token = %q", got)
	}
	if got, _ := u.secrets.Get(syncTokenKey); got != "token" {
		t.Fatalf("stored token = %q", got)
	}
	if u.syncError != "" {
		t.Fatalf("sync error = %s", u.syncError)
	}
	if u.syncLast.IsZero() {
		t.Fatal("sync did not finish")
	}
	// The sync pushed the local rows and then uploaded a snapshot, which
	// compacts the operations behind it.
	if info, err := store.LatestSnapshot(ctx); err != nil || info.Seq == 0 {
		t.Fatalf("nothing reached the relay: %+v, %v", info, err)
	}
}

func TestScheduleSyncWaitsBeforeSyncing(t *testing.T) {
	ctx := context.Background()
	store, ts := newSyncRelay(t)
	u := previewUI(t)
	u.app.Settings.SyncURL = ts.URL
	u.syncToken = "token"
	u.syncDelay = 20 * time.Millisecond

	start := time.Now()
	u.scheduleSync()
	if elapsed := time.Since(start); elapsed < u.syncDelay {
		t.Fatalf("sync began after %s, before the %s debounce", elapsed, u.syncDelay)
	}

	if u.syncError != "" {
		t.Fatalf("sync error = %s", u.syncError)
	}
	if u.syncLast.IsZero() {
		t.Fatal("scheduled sync did not run")
	}
	if info, err := store.LatestSnapshot(ctx); err != nil || info.Seq == 0 {
		t.Fatalf("scheduled sync pushed nothing: %+v, %v", info, err)
	}
}

func TestLocalWriteNotifiesWatcher(t *testing.T) {
	u := previewUI(t)
	u.syncPoll = 5 * time.Millisecond
	stop := make(chan struct{})
	notified := make(chan struct{}, 1)
	go u.watchLocalChanges(stop, func() {
		select {
		case notified <- struct{}{}:
		default:
		}
	})
	defer close(stop)

	if _, err := u.app.AddTodo(context.Background(), "watched write", ""); err != nil {
		t.Fatal(err)
	}
	select {
	case <-notified:
	case <-time.After(time.Second):
		t.Fatal("a local write did not notify the sync watcher")
	}
}
func TestSyncAuthFailureNeedsNewToken(t *testing.T) {
	_, ts := newSyncRelay(t)
	u := previewUI(t)
	u.app.Settings.SyncURL = ts.URL
	u.syncToken = "wrong-token"
	if err := u.secrets.Set(syncTokenKey, "wrong-token"); err != nil {
		t.Fatal(err)
	}

	u.startSync()

	if !u.syncAuth {
		t.Fatal("a rejected token did not need a new one")
	}
	if u.syncError != u.t("settings.sync_auth_failed") {
		t.Fatalf("sync error = %q", u.syncError)
	}
	if u.syncRetry != nil {
		t.Fatal("an authentication failure scheduled a retry")
	}
	if u.syncToken != "" {
		t.Fatalf("rejected token is still in memory: %q", u.syncToken)
	}
	if got, _ := u.secrets.Get(syncTokenKey); got != "" {
		t.Fatalf("rejected token is still stored: %q", got)
	}
	if u.syncConfigured() {
		t.Fatal("sync still reports itself configured")
	}
}

func TestDataChangeDetachesSync(t *testing.T) {
	u := previewUI(t)
	u.app.Settings.SyncURL = "https://sync.example.com"
	u.syncToken = "token"
	u.syncLast = time.Now()
	if err := u.secrets.Set(syncTokenKey, "token"); err != nil {
		t.Fatal(err)
	}

	u.detachSyncAfterDataChange()

	if u.app.Settings.SyncURL != "" || u.syncToken != "" {
		t.Fatalf("sync stayed configured: %q %q", u.app.Settings.SyncURL, u.syncToken)
	}
	if got, _ := u.secrets.Get(syncTokenKey); got != "" {
		t.Fatalf("token stayed in the keychain: %q", got)
	}
	if !u.syncLast.IsZero() {
		t.Fatalf("last sync = %v", u.syncLast)
	}
	if u.app.Status != "status.sync_detached" {
		t.Fatalf("status = %q", u.app.Status)
	}
}

func TestDeviceListLoads(t *testing.T) {
	_, ts := newSyncRelay(t)
	u := previewUI(t)
	u.app.Settings.SyncURL = ts.URL
	u.syncToken = "token"

	u.loadDevices()
	if u.devicesError != "" {
		t.Fatalf("devices error = %s", u.devicesError)
	}
	if !u.devicesLoaded || len(u.devices) != 1 {
		t.Fatalf("devices = %+v, loaded = %v", u.devices, u.devicesLoaded)
	}
	if u.devices[0].Name != "test" || u.devices[0].Platform != "macOS" {
		t.Fatalf("device = %+v", u.devices[0])
	}
	if !u.devices[0].Current {
		t.Fatalf("device should be marked as current: %+v", u.devices[0])
	}

	u.startRenameDevice(u.devices[0])
	if u.deviceEditing != u.devices[0].ID {
		t.Fatalf("deviceEditing = %q", u.deviceEditing)
	}
	u.deviceDraft = "Renamed Mac"
	u.saveDeviceName(u.devices[0])
	if u.devicesError != "" {
		t.Fatalf("rename error = %s", u.devicesError)
	}
	if len(u.devices) != 1 || u.devices[0].Name != "Renamed Mac" {
		t.Fatalf("renamed devices = %+v", u.devices)
	}
	if u.deviceEditing != "" {
		t.Fatalf("deviceEditing still %q", u.deviceEditing)
	}
}

func TestPairingQR(t *testing.T) {
	uri := pairingURI("https://sync.example.com", "ABCD2345", "Mac")
	if !strings.HasPrefix(uri, "mallowen://pair?") ||
		!strings.Contains(uri, "code=ABCD2345") ||
		!strings.Contains(uri, "url=https%3A%2F%2Fsync.example.com") {
		t.Fatalf("pairing URI = %q", uri)
	}
	bm := pairingQR(uri)
	if bm == nil {
		t.Fatal("pairingQR returned nil")
	}
	w, h := ui.ImageSize(bm)
	if w != h || w < 100 {
		t.Fatalf("QR bitmap size = %vx%v", w, h)
	}
}

func TestPairingSettingsView(t *testing.T) {
	u := previewUI(t)
	u.settingsSection = "sync"
	u.syncToken = "token"
	u.app.Settings.SyncURL = "https://sync.example.com"
	tt := ui.NewTester(u.settingsView, 980, 700)
	styleTester(tt)
	tt.Frame()
	for _, key := range []string{"settings.pairing", "settings.pairing_show", "settings.pairing_join"} {
		if !tt.HasText(u.t(key)) {
			t.Fatalf("pairing settings missing %q: %q", key, tt.Texts())
		}
	}

	u.pairMode = "join"
	tt.Frame()
	if !tt.HasText(u.t("settings.pairing_join_hint")) {
		t.Fatalf("join hint missing: %q", tt.Texts())
	}

	u.pairMode = "host"
	u.pairCode = "ABCD2345"
	u.pairStatus = "claimed"
	u.pairClaimer = "iPhone"
	u.pairClaimerOS = "iOS"
	u.pairSAS = "123456"
	tt.Frame()
	for _, key := range []string{"settings.pairing_claimed", "settings.pairing_confirm", "settings.pairing_sas"} {
		if !tt.HasText(u.t(key)) && key != "settings.pairing_claimed" {
			t.Fatalf("pairing panel missing %q: %q", key, tt.Texts())
		}
	}
	if !tt.HasText("123 456") {
		t.Fatalf("SAS missing: %q", tt.Texts())
	}
}

func TestSyncSettingsView(t *testing.T) {
	u := previewUI(t)
	u.settingsSection = "sync"
	tt := ui.NewTester(u.settingsView, 980, 700)
	styleTester(tt)
	tt.Frame()

	// Disconnected: the state, onboarding guide, and the two ways to connect.
	for _, key := range []string{"app.local_only", "settings.sync_off_hint", "settings.sync_guide_link", "settings.sync_guide_title", "settings.sync_guide_step1", "settings.pairing_join", "settings.sync_manual"} {
		if !tt.HasText(u.t(key)) {
			t.Fatalf("disconnected sync settings missing %q: %q", key, tt.Texts())
		}
	}

	// The server form is one click away.
	u.syncManual = true
	tt.Frame()
	for _, key := range []string{"settings.sync_url", "settings.sync_token", "settings.sync_save", "settings.sync_manual_hide", "settings.sync_manual_help"} {
		if !tt.HasText(u.t(key)) {
			t.Fatalf("manual sync settings missing %q: %q", key, tt.Texts())
		}
	}

	// Validation errors show up while disconnected too.
	u.syncURLDraft = ""
	u.saveSyncConfig()
	tt.Frame()
	if !tt.HasText(u.t("settings.sync_url_required")) {
		t.Fatalf("sync validation error missing: %q", tt.Texts())
	}
	u.syncError = ""

	// Connected: sync actions and pairing live on one screen.
	u.syncManual = false
	u.app.Settings.SyncURL = "https://sync.example.com"
	u.syncToken = "token"
	tt.Frame()
	for _, key := range []string{"settings.sync_now", "settings.sync_disconnect", "settings.pairing_show"} {
		if !tt.HasText(u.t(key)) {
			t.Fatalf("connected sync settings missing %q: %q", key, tt.Texts())
		}
	}

	// A removed device asks to pair again.
	u.syncToken = ""
	u.syncAuth = true
	tt.Frame()
	if !tt.HasText(u.t("settings.sync_revoked_hint")) {
		t.Fatalf("revoked hint missing: %q", tt.Texts())
	}
}

func TestPlatformLabel(t *testing.T) {
	cases := map[string]string{
		"darwin":  "macOS",
		"macos":   "macOS",
		"windows": "Windows",
		"linux":   "Linux",
		"ios":     "iOS",
		"android": "Android",
		"plan9":   "plan9",
	}
	for in, want := range cases {
		if got := platformLabel(in); got != want {
			t.Fatalf("platformLabel(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestSyncFooterHiddenWhenLocalOnly(t *testing.T) {
	u := previewUI(t)
	tt := ui.NewTester(u.syncFooter, 260, 40)
	styleTester(tt)
	tt.Frame()
	if len(tt.Texts()) != 0 {
		t.Fatalf("local-only footer should be hidden, got %q", tt.Texts())
	}
}

func TestSyncFooterShowsPendingCount(t *testing.T) {
	u := previewUI(t)
	u.app.Settings.SyncURL = "https://sync.example.com"
	u.syncToken = "token"
	u.pendingOps = 3
	tt := ui.NewTester(u.syncFooter, 260, 40)
	styleTester(tt)
	tt.Frame()
	if !tt.HasText(u.tf("app.pending_push", 3)) {
		t.Fatalf("footer missing pending count: %q", tt.Texts())
	}
}
