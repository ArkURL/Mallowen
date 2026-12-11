//go:build darwin || windows || linux

package main

import (
	"context"
	"errors"
	"strings"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
	"github.com/oneo-me/onevra/source/components"
	"github.com/oneo-me/onevra/source/icons/lucide"

	"github.com/arkurl/Mallowen/internal/app"
	"github.com/arkurl/Mallowen/internal/syncer"
)

const (
	syncTokenKey    = "sync-token"
	syncDebounce    = 800 * time.Millisecond
	syncPollDefault = 250 * time.Millisecond
)

// secretStore keeps the device token outside the database.
type secretStore interface {
	Get(key string) (string, error)
	Set(key, value string) error
}

type keychainSecrets struct{}

func (keychainSecrets) Get(key string) (string, error) {
	value, err := mygo.Secrets.Get(key)
	if errors.Is(err, mygo.ErrSecretNotFound) {
		return "", nil
	}
	return string(value), err
}

func (keychainSecrets) Set(key, value string) error {
	if value == "" {
		return mygo.Secrets.Delete(key)
	}
	return mygo.Secrets.Set(key, []byte(value))
}

func (u *uiApp) syncConfigured() bool {
	return strings.TrimSpace(u.app.Settings.SyncURL) != "" && u.syncToken != ""
}

func (u *uiApp) loadSyncToken() (string, error) {
	if u.secrets == nil {
		return "", nil
	}
	return u.secrets.Get(syncTokenKey)
}

// scheduleSync waits for a quiet moment after local edits, then exchanges
// with the relay. A new edit restarts the wait.
func (u *uiApp) scheduleSync() {
	if !u.syncConfigured() || u.syncAuth {
		return
	}
	if u.syncRetry != nil {
		u.syncRetry.Stop()
		u.syncRetry = nil
	}
	u.syncFailures = 0
	delay := u.syncDelay
	if delay <= 0 {
		delay = syncDebounce
	}
	u.syncGen++
	gen := u.syncGen
	if u.syncTimer != nil {
		u.syncTimer.Stop()
	}
	if u.win == nil {
		time.Sleep(delay)
		if gen == u.syncGen {
			u.syncTimer = nil
			u.startSync()
		}
		return
	}
	u.syncTimer = time.AfterFunc(delay, func() {
		win := u.win
		if win == nil {
			return
		}
		win.Update(func() {
			if gen != u.syncGen || u.win != win {
				return
			}
			u.syncTimer = nil
			if u.syncBusy {
				u.scheduleSync()
				return
			}
			u.startSync()
		})
	})
}

// watchLocalChanges reports when a local operation is recorded, so the app
// can debounce a sync. Remote operations do not count.
func (u *uiApp) watchLocalChanges(stop <-chan struct{}, notify func()) {
	last := u.app.Changes()
	interval := u.syncPoll
	if interval <= 0 {
		interval = syncPollDefault
	}
	ticker := time.NewTicker(interval)
	defer ticker.Stop()
	for {
		select {
		case <-stop:
			return
		case <-ticker.C:
			n := u.app.Changes()
			if n == last {
				continue
			}
			last = n
			notify()
		}
	}
}

// startSync exchanges with the configured relay off the UI thread and
// reloads once it is done. A headless app, as in tests, runs it inline.
func (u *uiApp) startSync() {
	if u.syncBusy {
		return
	}
	if u.syncRetry != nil {
		u.syncRetry.Stop()
		u.syncRetry = nil
	}
	url := strings.TrimSpace(u.app.Settings.SyncURL)
	if url == "" || u.syncToken == "" {
		return
	}
	client, err := syncer.NewClient(url, u.syncToken)
	if err != nil {
		u.syncError = err.Error()
		return
	}
	u.syncBusy = true
	u.syncError = ""
	if u.win == nil {
		result, err := u.app.SyncExchange(context.Background(), client)
		u.finishSync(result, err)
		return
	}
	win := u.win
	win.Invalidate()
	go func() {
		result, err := u.app.SyncExchange(context.Background(), client)
		win.Update(func() {
			if u.win != win {
				return
			}
			u.finishSync(result, err)
		})
	}()
}

func (u *uiApp) finishSync(result app.SyncResult, err error) {
	u.syncBusy = false
	if err != nil {
		u.syncFailed(err)
	} else {
		u.syncError = ""
		u.syncAuth = false
		u.syncFailures = 0
		u.syncRetry = nil
		u.syncLast = time.Now()
		_ = u.app.SetSyncedAt(context.Background(), u.syncLast)
		if result.Pulled > 0 || result.Bootstrapped {
			ctx := context.Background()
			if err := u.app.Reload(ctx); err != nil {
				u.syncError = err.Error()
			} else if err := u.app.MergeInboxes(ctx); err != nil {
				u.syncError = err.Error()
			}
		}
	}
	if u.win != nil {
		u.win.Invalidate()
	}
	if u.settingsWin != nil {
		u.settingsWin.Invalidate()
	}
}

func (u *uiApp) syncFailed(err error) {
	var api *syncer.APIError
	if errors.As(err, &api) && (api.StatusCode == 401 || api.StatusCode == 403) {
		u.syncAuth = true
		u.syncError = u.t("settings.sync_auth_failed")
		return
	}
	u.syncError = err.Error()
	u.scheduleRetry()
}

// scheduleRetry tries again after a pause that grows while the relay stays
// unreachable. Authentication failures wait for a new token instead.
func (u *uiApp) scheduleRetry() {
	if u.syncAuth || !u.syncConfigured() || u.win == nil {
		return
	}
	u.syncFailures++
	delays := []time.Duration{2 * time.Second, 5 * time.Second, 15 * time.Second, 60 * time.Second}
	i := u.syncFailures - 1
	if i >= len(delays) {
		i = len(delays) - 1
	}
	if u.syncRetry != nil {
		u.syncRetry.Stop()
	}
	u.syncRetry = time.AfterFunc(delays[i], func() {
		win := u.win
		if win == nil {
			return
		}
		win.Update(func() {
			if u.win != win || u.syncBusy || !u.syncConfigured() {
				return
			}
			u.syncRetry = nil
			u.startSync()
		})
	})
}

// syncNow is a manual attempt: it forgets earlier failures and tries at once.
func (u *uiApp) syncNow() {
	if u.syncRetry != nil {
		u.syncRetry.Stop()
		u.syncRetry = nil
	}
	u.syncFailures = 0
	u.syncAuth = false
	u.startSync()
}

func (u *uiApp) syncStatusText() string {
	switch {
	case u.syncBusy:
		return u.t("settings.sync_busy")
	case u.syncError != "":
		return u.syncError
	case !u.syncConfigured():
		return u.t("settings.sync_off")
	case u.syncLast.IsZero():
		return u.t("settings.sync_never")
	default:
		return u.tf("settings.sync_last", u.dueLabel(u.syncLast))
	}
}

// saveSyncConfig stores the server URL and token, rebasing the local
// history first when the server changes. It then starts a sync.
func (u *uiApp) saveSyncConfig() {
	if u.syncBusy {
		return
	}
	if u.pairMode != "" {
		u.resetPairing()
	}
	url := strings.TrimSpace(u.syncURLDraft)
	token := strings.TrimSpace(u.syncTokenDraft)
	if url == "" {
		u.syncError = u.t("settings.sync_url_required")
		return
	}
	if u.syncToken == "" && token == "" {
		u.syncError = u.t("settings.sync_token_required")
		return
	}
	candidate := token
	if candidate == "" {
		candidate = u.syncToken
	}
	if _, err := syncer.NewClient(url, candidate); err != nil {
		u.syncError = err.Error()
		return
	}
	oldURL := strings.TrimSpace(u.app.Settings.SyncURL)
	if oldURL != "" && oldURL != url && u.syncToken != "" {
		if token == "" {
			u.syncError = u.t("settings.sync_token_required")
			return
		}
		if !u.confirmReplace(u.t("settings.sync_change_title"), u.t("settings.sync_change_body"), u.t("settings.sync_change_action")) {
			return
		}
		if err := u.app.RebaseSync(context.Background()); err != nil {
			u.syncError = err.Error()
			return
		}
		u.syncLast = time.Time{}
		_ = u.app.SetSyncedAt(context.Background(), time.Time{})
		u.syncAuth = false
		u.syncFailures = 0
	}
	if token != "" {
		if u.secrets == nil {
			u.syncError = u.t("settings.sync_unsupported")
			return
		}
		if err := u.secrets.Set(syncTokenKey, token); err != nil {
			u.syncError = err.Error()
			return
		}
		u.syncToken = token
		u.syncTokenDraft = ""
	}
	if _, err := syncer.NewClient(url, u.syncToken); err != nil {
		u.syncError = err.Error()
		return
	}
	u.app.Settings.SyncURL = url
	u.syncURLDraft = url
	u.syncDraftLoaded = true
	u.syncError = ""
	u.syncAuth = false
	u.syncFailures = 0
	u.devices = nil
	u.devicesLoaded = false
	u.devicesError = ""
	if u.syncRetry != nil {
		u.syncRetry.Stop()
		u.syncRetry = nil
	}
	u.saveSettings()
	u.syncNow()
}

func (u *uiApp) disconnectSync() {
	if u.syncBusy {
		return
	}
	if u.pairMode != "" {
		u.resetPairing()
	}
	if !u.confirmReplace(u.t("settings.sync_disconnect_title"), u.t("settings.sync_disconnect_body"), u.t("settings.sync_disconnect_action")) {
		return
	}
	if err := u.app.RebaseSync(context.Background()); err != nil {
		u.syncError = err.Error()
		return
	}
	if u.secrets != nil {
		_ = u.secrets.Set(syncTokenKey, "")
	}
	if u.syncRetry != nil {
		u.syncRetry.Stop()
		u.syncRetry = nil
	}
	u.syncToken = ""
	u.syncTokenDraft = ""
	u.syncLast = time.Time{}
	u.syncError = ""
	u.syncAuth = false
	u.syncFailures = 0
	u.app.Settings.SyncURL = ""
	u.syncURLDraft = ""
	u.syncDraftLoaded = false
	u.devices = nil
	u.devicesLoaded = false
	u.devicesError = ""
	_ = u.app.SetSyncedAt(context.Background(), time.Time{})
	u.saveSettings()
}

// detachSyncAfterDataChange drops the sync configuration after an import
// or restore replaced the database. The imported rows become fresh local
// operations, so connecting again uploads them instead of mixing histories.
func (u *uiApp) detachSyncAfterDataChange() {
	if u.pairMode != "" {
		u.resetPairing()
	}
	if strings.TrimSpace(u.app.Settings.SyncURL) == "" && u.syncToken == "" {
		return
	}
	if u.syncRetry != nil {
		u.syncRetry.Stop()
		u.syncRetry = nil
	}
	if err := u.app.RebaseSync(context.Background()); err != nil {
		u.fail(err)
	}
	if u.secrets != nil {
		_ = u.secrets.Set(syncTokenKey, "")
	}
	u.syncToken = ""
	u.syncTokenDraft = ""
	u.syncLast = time.Time{}
	u.syncError = ""
	u.syncAuth = false
	u.syncFailures = 0
	u.syncDraftLoaded = false
	u.app.Settings.SyncURL = ""
	u.syncURLDraft = ""
	u.devices = nil
	u.devicesLoaded = false
	u.devicesError = ""
	_ = u.app.SetSyncedAt(context.Background(), time.Time{})
	u.app.Status = "status.sync_detached"
	u.saveSettings()
}

func (u *uiApp) settingsSync(c *ui.Context) {
	if !u.syncDraftLoaded {
		u.syncURLDraft = u.app.Settings.SyncURL
		u.syncDraftLoaded = true
	}
	u.settingsHeader(c, u.t("settings.sync"))
	u.settingsGroup(c, u.t("settings.sync_server"), func() {
		u.settingsRow(c, u.t("settings.sync_url"), u.t("settings.sync_url_desc"), func() {
			ui.TextInput(c, &u.syncURLDraft).Width(320).Height(28).Placeholder("https://sync.example.com")
		})
		placeholder := u.t("settings.sync_token_placeholder")
		if u.syncToken != "" {
			placeholder = u.t("settings.sync_token_saved")
		}
		u.settingsRow(c, u.t("settings.sync_token"), u.t("settings.sync_token_desc"), func() {
			ui.TextInput(c, &u.syncTokenDraft).Width(320).Height(28).Password().Placeholder(placeholder)
		})
		row := ui.Row(c).AlignSelf(ui.Stretch).Padding(13, 8).Gap(8)
		row.Children(func() {
			ui.Spacer(c)
			if ui.Button(c, u.t("settings.sync_save")).Disabled(u.syncBusy).Clicked() {
				u.saveSyncConfig()
			}
			if ui.Button(c, u.t("settings.sync_now")).Disabled(u.syncBusy || !u.syncConfigured()).Clicked() {
				u.syncNow()
			}
			if u.syncConfigured() && !u.syncBusy && ui.Button(c, u.t("settings.sync_disconnect")).Clicked() {
				u.disconnectSync()
			}
		})
	})
	u.pairingGroup(c)
	u.deviceGroup(c)
	status := u.syncStatusText()
	tone := c.Theme().TextMuted
	icon := lucide.Cloud
	if u.syncError != "" {
		tone = c.Theme().Danger
		icon = lucide.CloudOff
	}
	card := ui.Row(c).AlignSelf(ui.Stretch).Padding(12, 10).Gap(8).Radius(9).
		Background(c.Theme().Surface).Border(1, c.Theme().Border)
	card.Children(func() {
		if u.syncBusy {
			components.Spinner(c, components.SpinnerRing).Size(14, 14)
		} else {
			components.Icon(c, icon).Size(14, 14).TextColor(tone)
		}
		ui.Text(c, status).FontSize(10.5).TextColor(tone)
	})
}

// syncFooter is the sidebar's short sync state. Clicking it opens the sync
// settings, where the server and token live.
func (u *uiApp) syncFooter(c *ui.Context) {
	label := u.t("app.local_only")
	tone := c.Theme().TextMuted
	dot := c.Theme().TextMuted.Alpha(0.6)
	switch {
	case u.syncConfigured() && u.syncBusy:
		label = u.t("settings.sync_busy")
		tone = c.Theme().Accent
		dot = c.Theme().Accent
	case u.syncConfigured() && u.syncError != "":
		label = u.t("app.sync_failed")
		tone = c.Theme().Danger
		dot = c.Theme().Danger
	case u.syncConfigured() && u.syncLast.IsZero():
		label = u.t("app.sync_connected")
		tone = c.Theme().Accent
		dot = c.Theme().Accent
	case u.syncConfigured():
		label = u.tf("app.synced", u.syncAge(u.syncLast))
		tone = c.Theme().Accent
		dot = c.Theme().Accent
	}
	row := ui.Row(c).Padding(0, 8, 4, 8).Gap(7).Radius(6).Cursor(ui.CursorPointer)
	row.Children(func() {
		if u.syncBusy && u.syncConfigured() {
			components.Spinner(c, components.SpinnerRing).Size(10, 10)
		} else {
			ui.Column(c).Width(6).Height(6).Radius(3).Background(dot)
		}
		ui.Text(c, label).FontSize(10).TextColor(tone)
	})
	row.OnClick(func() {
		u.settingsSection = "sync"
		u.syncDraftLoaded = false
		u.openSettings()
	})
}

func (u *uiApp) syncAge(t time.Time) string {
	d := time.Since(t)
	switch {
	case d < time.Minute:
		return u.t("app.just_now")
	case d < time.Hour:
		return u.tf("app.minutes_ago", int(d/time.Minute))
	default:
		return u.dueLabel(t)
	}
}
