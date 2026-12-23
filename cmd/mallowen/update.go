//go:build darwin || windows || linux

package main

import (
	"context"
	"strings"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/plugins/updater"
	"github.com/egoist/mygo/plugins/updater/native"
	"github.com/egoist/mygo/ui"
	"github.com/oneo-me/onevra/source/components"
	"github.com/oneo-me/onevra/source/icons/lucide"
)

const (
	updateCheckDelay    = 10 * time.Second
	updateCheckInterval = 7 * 24 * time.Hour
	updateCheckTimeout  = 30 * time.Second
)

// The updater plugin is installed only by main, after the app's WhenReady
// hook has been registered so its state uses the resolved user data directory.
// Tests can replace these hooks without starting a real updater.
var (
	updaterInstalled          bool
	updaterCheck              = func() { updater.CheckForUpdates() }
	updaterCheckAvailable     = func(ctx context.Context) (*mygo.Update, error) { return mygo.Updater.Check(ctx) }
	updaterEnabled            = func() bool { return mygo.Updater.Enabled() }
	updaterAvailableVersion   = func() string { return updater.AvailableVersion() }
	updaterOnChange           = func(fn func()) func() { return updater.OnChange(fn) }
	updaterSetAutomaticChecks = func(on bool) { updater.SetAutomaticChecks(on) }
)

// installUpdater enables mygo's native update window. The plugin's own
// background checks are disabled because the app schedules its own checks and
// shows an update icon instead of opening a window unprompted.
func installUpdater() {
	mygo.Use(native.New(updater.Options{DisableAutomaticChecks: true}))
	updaterInstalled = true
}

// disableUpdaterAutoChecks makes sure a previously saved plugin preference
// cannot start the plugin's background checks.
func disableUpdaterAutoChecks() {
	if updaterInstalled {
		updaterSetAutomaticChecks(false)
	}
}

// checkForUpdates opens the native update window to check for a newer release.
func checkForUpdates() {
	if updaterInstalled {
		updaterCheck()
	}
}

func availableUpdateVersion() string {
	if !updaterInstalled {
		return ""
	}
	return updaterAvailableVersion()
}

func onUpdaterChange(fn func()) func() {
	if !updaterInstalled {
		return func() {}
	}
	return updaterOnChange(fn)
}

// checkAvailableUpdate only reads the release manifest; it never downloads or
// installs an update.
func checkAvailableUpdate(ctx context.Context) (string, error) {
	up, err := updaterCheckAvailable(ctx)
	if err != nil || up == nil {
		return "", err
	}
	return up.Version, nil
}

// setUpdateAvailable updates the update icon and open settings views.
func (u *uiApp) setUpdateAvailable(version string) {
	version = strings.TrimSpace(version)
	if u.updateVersion == version {
		return
	}
	u.updateVersion = version
	if u.win != nil {
		u.win.Invalidate()
	}
	if u.settingsWin != nil {
		u.settingsWin.Invalidate()
	}
}

// syncPluginUpdate mirrors the native update window's state into the icon.
func (u *uiApp) syncPluginUpdate() {
	if v := availableUpdateVersion(); v != "" {
		u.setUpdateAvailable(v)
	} else if u.updateVersion != "" {
		u.setUpdateAvailable("")
	}
}

// nextUpdateCheckDelay returns how long to wait before the next automatic
// check, given the last check time. A check within the interval waits for the
// remainder; otherwise it runs after the startup delay.
func nextUpdateCheckDelay(last, now time.Time) time.Duration {
	if last.IsZero() {
		return updateCheckDelay
	}
	if remaining := last.Add(updateCheckInterval).Sub(now); remaining > 0 {
		return remaining
	}
	return updateCheckDelay
}

// scheduleUpdateCheck arms the next background check. Turning automatic checks
// off stops the timer.
func (u *uiApp) scheduleUpdateCheck(delay time.Duration) {
	if u.updateTimer != nil {
		u.updateTimer.Stop()
		u.updateTimer = nil
	}
	if u.win == nil || !u.app.Settings.AutoCheckUpdates || !updaterEnabled() {
		return
	}
	win := u.win
	u.updateTimer = time.AfterFunc(delay, func() {
		if u.win != win {
			return
		}
		win.Update(func() {
			if u.win != win {
				return
			}
			u.autoCheckForUpdates()
		})
	})
}

// autoCheckForUpdates asks the feed for a newer version and marks the icon. It
// never downloads or installs anything; installation only starts after the
// user confirms in the update window.
func (u *uiApp) autoCheckForUpdates() {
	if !u.app.Settings.AutoCheckUpdates || !updaterEnabled() {
		return
	}
	if u.updateVersion != "" {
		u.scheduleUpdateCheck(updateCheckInterval)
		return
	}
	win := u.win
	if win == nil {
		return
	}
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), updateCheckTimeout)
		defer cancel()
		version, err := checkAvailableUpdate(ctx)
		win.Update(func() {
			if u.win != win {
				return
			}
			if err == nil {
				u.setUpdateAvailable(version)
			}
			u.app.Settings.LastUpdateCheck = time.Now().UnixMicro()
			u.saveSettings()
			u.scheduleUpdateCheck(updateCheckInterval)
		})
	}()
}

func (u *uiApp) stopUpdateCheck() {
	if u.updateTimer != nil {
		u.updateTimer.Stop()
		u.updateTimer = nil
	}
}

// leftLeadingHeader draws the update icon beside the sidebar toggle and
// returns the space it took so the header title stays aligned.
func (u *uiApp) leftLeadingHeader(c *ui.Context) float32 {
	if u.updateVersion == "" {
		return 0
	}
	label := u.tf("app.update_available", u.updateVersion)
	row := ui.Row(c).Width(32).Height(32).Shrink(0).AlignItems(ui.Center).Padding(0, 0, 0, 4)
	row.Children(func() {
		update := ui.Column(c).Width(28).Height(28).Center().Radius(8).
			Background(c.Theme().Accent.Alpha(0.12)).Cursor(ui.CursorPointer).Label(label)
		update.Children(func() {
			components.Icon(c, lucide.Download).Size(14, 14).TextColor(c.Theme().Accent)
		})
		components.Tooltip(c, update, label)
		if update.Clicked() {
			checkForUpdates()
		}
	})
	return 32
}

// appVersion returns the packaged app version, falling back to the configured
// version when running as a plain test binary.
func appVersion() string {
	if v := strings.TrimSpace(mygo.App.Version()); v != "" {
		return v
	}
	return "0.1.0"
}
