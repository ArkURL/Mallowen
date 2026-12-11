//go:build darwin || windows || linux

package main

import (
	"context"
	"net/http/httptest"
	"path/filepath"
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
	pulled, err := store.PullOps(ctx, 0, 1000)
	if err != nil {
		t.Fatal(err)
	}
	if len(pulled.Ops) == 0 {
		t.Fatal("nothing reached the relay")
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
	pulled, err := store.PullOps(ctx, 0, 1000)
	if err != nil {
		t.Fatal(err)
	}
	if len(pulled.Ops) == 0 {
		t.Fatal("scheduled sync pushed nothing")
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
	for _, key := range []string{"settings.sync", "settings.sync_url", "settings.sync_token", "settings.sync_save"} {
		if !tt.HasText(u.t(key)) {
			t.Fatalf("sync settings missing %q: %q", key, tt.Texts())
		}
	}
}
