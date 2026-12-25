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
	syncGuideURL    = "https://github.com/arkurl/Mallowen/blob/main/docs/sync-guide.md"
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

// watchExternalChanges reports when another process, such as
// mallowen-cli, commits to the local database, so the app can reload the
// changed data and schedule a sync.
func (u *uiApp) watchExternalChanges(stop <-chan struct{}, notify func()) {
	ctx := context.Background()
	last, err := u.app.DataVersion(ctx)
	if err != nil {
		return
	}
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
			v, err := u.app.DataVersion(ctx)
			if err != nil || v == last {
				continue
			}
			last = v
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
	client, err := u.newSyncClient(url, u.syncToken)
	if err != nil {
		u.syncError = u.errorText(err)
		return
	}
	u.syncBusy = true
	u.syncError = ""
	u.syncNotice = ""
	if u.win != nil {
		u.win.Invalidate()
	}
	u.pairingGo(func() {
		ctx := context.Background()
		if err := u.refreshWorkspaceKey(ctx, client); err != nil {
			u.updateUI(func() { u.finishSync(app.SyncResult{}, err) })
			return
		}
		result, err := u.app.SyncExchange(ctx, client)
		u.updateUI(func() { u.finishSync(result, err) })
	})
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
		u.syncNotice = ""
		u.refreshPending()
		if result.Pulled > 0 || result.Adopted {
			ctx := context.Background()
			if err := u.app.Reload(ctx); err != nil {
				u.syncError = u.errorText(err)
			} else if err := u.app.MergeInboxes(ctx); err != nil {
				u.syncError = u.errorText(err)
			}
		}
		u.syncEmailReminders()
	}
	if u.win != nil {
		u.win.Invalidate()
	}
	if u.settingsWin != nil {
		u.settingsWin.Invalidate()
	}
}

// forgetSyncToken drops a token the relay rejected, so the keychain does not
// keep credentials that no longer work.
func (u *uiApp) forgetSyncToken() {
	if u.secrets != nil {
		_ = u.secrets.Set(syncTokenKey, "")
	}
	u.syncToken = ""
	u.syncTokenDraft = ""
}

func (u *uiApp) syncFailed(err error) {
	var api *syncer.APIError
	if errors.As(err, &api) && (api.StatusCode == 401 || api.StatusCode == 403) {
		u.syncAuth = true
		u.syncError = u.t("settings.sync_auth_failed")
		u.forgetSyncToken()
		return
	}
	u.syncError = u.errorText(err)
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

// rebuildSnapshot uploads the current rows as a snapshot regardless of the
// automatic interval.
func (u *uiApp) rebuildSnapshot() {
	if u.syncBusy || !u.syncConfigured() {
		return
	}
	client, err := u.newSyncClient(strings.TrimSpace(u.app.Settings.SyncURL), u.syncToken)
	if err != nil {
		u.syncError = u.errorText(err)
		return
	}
	u.syncBusy = true
	u.syncError = ""
	u.syncNotice = ""
	if u.win != nil {
		u.win.Invalidate()
	}
	u.pairingGo(func() {
		ctx := context.Background()
		if err := u.refreshWorkspaceKey(ctx, client); err != nil {
			u.updateUI(func() {
				u.syncBusy = false
				u.syncError = u.errorText(err)
				if u.win != nil {
					u.win.Invalidate()
				}
				if u.settingsWin != nil {
					u.settingsWin.Invalidate()
				}
			})
			return
		}
		err := u.app.RebuildSnapshot(ctx, client)
		u.updateUI(func() {
			u.syncBusy = false
			if err != nil {
				u.syncError = u.errorText(err)
			} else {
				u.syncNotice = u.t("settings.sync_snapshot_done")
			}
			if u.win != nil {
				u.win.Invalidate()
			}
			if u.settingsWin != nil {
				u.settingsWin.Invalidate()
			}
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

// syncTone is how a sync state looks.
type syncTone int

const (
	syncIdle syncTone = iota
	syncOK
	syncBad
)

// syncStatus summarizes the sync state once, so the sidebar and the settings
// page never disagree about it.
type syncStatus struct {
	label   string
	detail  string
	tone    syncTone
	pending int
}

func (u *uiApp) syncStatus() syncStatus {
	url := strings.TrimSpace(u.app.Settings.SyncURL)
	pending := 0
	if u.syncConfigured() {
		pending = u.pendingOps
	}
	switch {
	case u.syncBusy:
		return syncStatus{label: u.t("settings.sync_busy"), detail: url, tone: syncOK, pending: pending}
	case u.syncAuth:
		return syncStatus{label: u.t("app.sync_revoked"), detail: u.t("settings.sync_revoked_hint"), tone: syncBad}
	case u.syncConfigured() && u.syncError != "":
		return syncStatus{label: u.t("app.sync_failed"), detail: u.syncError, tone: syncBad, pending: pending}
	case !u.syncConfigured():
		return syncStatus{label: u.t("app.local_only"), detail: u.t("settings.sync_off_hint"), tone: syncIdle}
	case u.syncLast.IsZero():
		return syncStatus{label: u.t("app.sync_connected"), detail: url, tone: syncOK, pending: pending}
	default:
		return syncStatus{label: u.tf("app.synced", u.syncAge(u.syncLast)), detail: url, tone: syncOK, pending: pending}
	}
}

func (u *uiApp) refreshPending() {
	n, err := u.app.PendingCount(context.Background())
	if err == nil {
		u.pendingOps = n
	}
}

func (u *uiApp) syncColor(c *ui.Context, tone syncTone) ui.Color {
	switch tone {
	case syncOK:
		return c.Theme().Accent
	case syncBad:
		return c.Theme().Danger
	default:
		return c.Theme().TextMuted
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
		u.syncError = u.errorText(err)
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
			u.syncError = u.errorText(err)
			return
		}
		if u.secrets != nil {
			_ = u.secrets.Set(syncKeyKey, "")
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
			u.syncError = u.errorText(err)
			return
		}
		u.syncToken = token
		u.syncTokenDraft = ""
	}
	if _, err := syncer.NewClient(url, u.syncToken); err != nil {
		u.syncError = u.errorText(err)
		return
	}
	u.app.Settings.SyncURL = url
	u.syncURLDraft = url
	u.syncDraftLoaded = true
	u.syncManual = false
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
		u.syncError = u.errorText(err)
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
		_ = u.secrets.Set(syncKeyKey, "")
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
	if u.syncConfigured() && !u.devicesLoaded && !u.devicesBusy && u.win != nil {
		u.loadDevices()
	}
	u.settingsHeader(c, u.t("settings.sync"))
	ui.Row(c).AlignSelf(ui.Stretch).Gap(6).Children(func() {
		components.Icon(c, lucide.BookOpen).Size(12, 12).TextColor(c.Theme().Accent)
		ui.Link(c, u.t("settings.sync_guide_link"), syncGuideURL).FontSize(10.5)
	})
	u.syncHero(c)
	if !u.syncConfigured() && !u.syncAuth && u.pairMode == "" && !u.syncManual {
		u.syncGuide(c)
	}
	if u.syncManual {
		u.syncManualGroup(c)
	}
	if u.syncConfigured() || u.pairMode != "" {
		u.pairingGroup(c)
	}
	if u.syncConfigured() {
		u.deviceGroup(c)
	}
}

// syncGuide explains the first-time setup when sync is not configured.
func (u *uiApp) syncGuide(c *ui.Context) {
	u.settingsGroup(c, u.t("settings.sync_guide_title"), func() {
		ui.Column(c).AlignSelf(ui.Stretch).Padding(13, 10).Gap(5).Children(func() {
			for _, key := range []string{
				"settings.sync_guide_step1",
				"settings.sync_guide_step2",
				"settings.sync_guide_step3",
			} {
				ui.Text(c, u.t(key)).FontSize(10.5).TextColor(c.Theme().TextMuted)
			}
		})
	})
}

// syncHero is the state and the primary actions of the sync page.
func (u *uiApp) syncHero(c *ui.Context) {
	status := u.syncStatus()
	tone := u.syncColor(c, status.tone)
	card := ui.Column(c).AlignSelf(ui.Stretch).Gap(9).Padding(16, 14).Radius(10).
		Background(c.Theme().Surface).Border(1, c.Theme().Border)
	card.Children(func() {
		head := ui.Row(c).AlignSelf(ui.Stretch).Gap(9).Center()
		head.Children(func() {
			if u.syncBusy {
				components.Spinner(c, components.SpinnerRing).Size(12, 12)
			} else {
				ui.Column(c).Width(8).Height(8).Radius(4).Background(tone)
			}
			ui.Text(c, status.label).FontSize(13).Bold().TextColor(tone)
		})
		if status.detail != "" {
			ui.Text(c, status.detail).FontSize(10.5).TextColor(c.Theme().TextMuted)
		}
		if u.syncError != "" && u.syncError != status.detail {
			ui.Text(c, u.syncError).FontSize(10.5).TextColor(c.Theme().Danger)
		}
		if status.pending > 0 {
			ui.Text(c, u.tf("app.pending_push", status.pending)).FontSize(10.5).TextColor(c.Theme().TextMuted)
		}
		if u.syncNotice != "" {
			ui.Text(c, u.syncNotice).FontSize(10.5).TextColor(c.Theme().Accent)
		}
		ui.Divider(c)
		ui.Row(c).AlignSelf(ui.Stretch).Gap(8).Children(func() {
			u.syncHeroActions(c)
		})
	})
}

func (u *uiApp) syncHeroActions(c *ui.Context) {
	switch {
	case u.syncAuth:
		if ui.PrimaryButton(c, u.t("settings.pairing_join")).Clicked() {
			u.pairMode = "join"
			u.pairError = ""
		}
		if ui.Button(c, u.t("settings.sync_manual")).Clicked() {
			u.syncManual = !u.syncManual
		}
	case u.syncConfigured():
		if ui.PrimaryButton(c, u.t("settings.sync_now")).Disabled(u.syncBusy).Clicked() {
			u.syncNow()
		}
		if ui.Button(c, u.t("settings.sync_snapshot")).Disabled(u.syncBusy).Clicked() {
			u.rebuildSnapshot()
		}
		if !u.syncManual && ui.Button(c, u.t("settings.sync_manual")).Clicked() {
			u.syncManual = true
		}
		if ui.Button(c, u.t("settings.sync_disconnect")).Disabled(u.syncBusy).Clicked() {
			u.disconnectSync()
		}
	default:
		if ui.PrimaryButton(c, u.t("settings.pairing_join")).Clicked() {
			u.pairMode = "join"
			u.pairError = ""
		}
		if !u.syncManual && ui.Button(c, u.t("settings.sync_manual")).Clicked() {
			u.syncManual = true
		}
	}
}

// syncManualGroup is the server URL and token form, shown only on demand.
func (u *uiApp) syncManualGroup(c *ui.Context) {
	u.settingsGroup(c, u.t("settings.sync_manual_title"), func() {
		u.settingsRow(c, u.t("settings.sync_url"), u.t("settings.sync_url_desc"), func() {
			ui.TextInput(c, &u.syncURLDraft).Width(320).Height(28).
				Label(u.t("settings.sync_url")).Placeholder("https://sync.example.com")
		})
		placeholder := u.t("settings.sync_token_placeholder")
		if u.syncToken != "" {
			placeholder = u.t("settings.sync_token_saved")
		}
		u.settingsRow(c, u.t("settings.sync_token"), u.t("settings.sync_token_desc"), func() {
			ui.TextInput(c, &u.syncTokenDraft).Width(320).Height(28).Password().
				Label(u.t("settings.sync_token")).Placeholder(placeholder)
		})
		ui.Text(c, u.t("settings.sync_manual_help")).FontSize(10).TextColor(c.Theme().TextMuted).Padding(13, 2, 13, 4)
		row := ui.Row(c).AlignSelf(ui.Stretch).Padding(13, 8).Gap(8)
		row.Children(func() {
			ui.Spacer(c)
			if u.syncAuth && ui.Button(c, u.t("settings.sync_disconnect")).Clicked() {
				u.disconnectSync()
			}
			if ui.Button(c, u.t("settings.sync_manual_hide")).Clicked() {
				u.syncManual = false
			}
			if ui.PrimaryButton(c, u.t("settings.sync_save")).Disabled(u.syncBusy).Clicked() {
				u.saveSyncConfig()
			}
		})
	})
}

// prepareSyncSection refreshes the drafts and devices when the sync settings
// open.
func (u *uiApp) prepareSyncSection() {
	u.syncDraftLoaded = false
	u.devicesLoaded = false
	if u.syncConfigured() {
		u.loadDevices()
	}
}

// syncFooter is the sidebar's short sync state. Clicking it opens the sync
// settings. It is hidden while the app is local-only, since sync is an
// optional feature and the settings page already explains it.
func (u *uiApp) syncFooter(c *ui.Context) {
	if !u.syncConfigured() && !u.syncAuth && !u.syncBusy {
		return
	}
	status := u.syncStatus()
	tone := u.syncColor(c, status.tone)
	row := ui.Row(c).Padding(0, 8, 4, 8).Gap(7).Radius(6).Cursor(ui.CursorPointer)
	row.Children(func() {
		if u.syncBusy {
			components.Spinner(c, components.SpinnerRing).Size(10, 10)
		} else {
			ui.Column(c).Width(6).Height(6).Radius(3).Background(tone)
		}
		ui.Text(c, status.label).FontSize(10).TextColor(tone)
		if status.pending > 0 {
			ui.Text(c, u.tf("app.pending_push", status.pending)).FontSize(10).TextColor(c.Theme().TextMuted)
		}
	})
	row.OnClick(func() {
		u.settingsSection = "sync"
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
