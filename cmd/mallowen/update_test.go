//go:build darwin || windows || linux

package main

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"

	"github.com/arkurl/Mallowen/internal/i18n"
)

func stubUpdater(t *testing.T) {
	t.Helper()
	prevInstalled := updaterInstalled
	prevCheck := updaterCheck
	prevCheckAvailable := updaterCheckAvailable
	prevEnabled := updaterEnabled
	prevAvailable := updaterAvailableVersion
	prevOnChange := updaterOnChange
	prevSetAuto := updaterSetAutomaticChecks
	t.Cleanup(func() {
		updaterInstalled = prevInstalled
		updaterCheck = prevCheck
		updaterCheckAvailable = prevCheckAvailable
		updaterEnabled = prevEnabled
		updaterAvailableVersion = prevAvailable
		updaterOnChange = prevOnChange
		updaterSetAutomaticChecks = prevSetAuto
	})
	updaterInstalled = true
	updaterCheck = func() {}
	updaterCheckAvailable = func(context.Context) (*mygo.Update, error) { return nil, nil }
	updaterEnabled = func() bool { return true }
	updaterAvailableVersion = func() string { return "" }
	updaterOnChange = func(func()) func() { return func() {} }
	updaterSetAutomaticChecks = func(bool) {}
}

func TestSettingsAboutShowsUpdaterControls(t *testing.T) {
	stubUpdater(t)
	u := previewUI(t)
	u.settingsSection = "about"
	tt := ui.NewTester(u.settingsView, 980, 700)
	styleTester(tt)
	tt.Frame()
	for _, key := range []string{"settings.check_updates", "settings.auto_check_updates"} {
		if !tt.HasText(u.t(key)) {
			t.Fatalf("about page missing %q: %q", key, tt.Texts())
		}
	}
	if !tt.HasText(appVersion()) {
		t.Fatalf("about page missing version %q: %q", appVersion(), tt.Texts())
	}
	u.updateVersion = "0.2.0"
	tt.Frame()
	if !tt.HasText(u.tf("settings.update_available", "0.2.0")) {
		t.Fatalf("about page missing available update: %q", tt.Texts())
	}

	u.app.Language = i18n.EN
	tt.Frame()
	if !tt.HasText("Automatically check for updates") {
		t.Fatalf("English updater setting missing: %q", tt.Texts())
	}
	u.app.Language = i18n.ZH
}

func TestSettingsAboutCheckUpdatesButton(t *testing.T) {
	stubUpdater(t)
	checks := 0
	updaterCheck = func() { checks++ }
	u := previewUI(t)
	u.settingsSection = "about"
	tt := ui.NewTester(u.settingsView, 980, 700)
	styleTester(tt)
	tt.Frame()
	if err := tt.Click(u.t("settings.check")); err != nil {
		t.Fatalf("click check updates: %v", err)
	}
	tt.Frame()
	if checks != 1 {
		t.Fatalf("check for updates calls = %d, want 1", checks)
	}
}

func TestSettingsAboutAutomaticChecksSwitch(t *testing.T) {
	stubUpdater(t)
	u := previewUI(t)
	u.settingsSection = "about"
	if !u.app.Settings.AutoCheckUpdates {
		t.Fatal("automatic checks should default on")
	}
	tt := ui.NewTester(u.settingsView, 980, 700)
	styleTester(tt)
	tt.Frame()
	label, ok := tt.Find(u.t("settings.auto_check_updates"))
	if !ok {
		t.Fatal("automatic checks label not found")
	}
	// The switch is the trailing control of the settings row.
	tt.ClickAt(920, label.Y+label.H/2)
	tt.Frame()
	if u.app.Settings.AutoCheckUpdates {
		t.Fatal("clicking the switch did not turn automatic checks off")
	}
	tt.ClickAt(920, label.Y+label.H/2)
	tt.Frame()
	if !u.app.Settings.AutoCheckUpdates {
		t.Fatal("clicking the switch did not turn automatic checks back on")
	}
}

func TestSettingsAboutFeedbackOpensIssue(t *testing.T) {
	stubUpdater(t)
	u := previewUI(t)
	u.settingsSection = "about"
	tt := ui.NewTester(u.settingsView, 980, 700)
	styleTester(tt)
	tt.Frame()
	if err := tt.Click(u.t("settings.open_github")); err != nil {
		t.Fatalf("click feedback: %v", err)
	}
	tt.Frame()
	got := tt.OpenedURLs()
	if len(got) != 1 || got[0] != feedbackIssueURL {
		t.Fatalf("opened URLs = %q, want [%s]", got, feedbackIssueURL)
	}
}

func TestUpdateIconAppearsAndOpensUpdater(t *testing.T) {
	stubUpdater(t)
	checks := 0
	updaterCheck = func() { checks++ }
	u := previewUI(t)
	label := u.tf("app.update_available", "0.2.0")
	view := func(c *ui.Context) {
		c.SetTheme(u.palette(c))
		u.leftLeadingHeader(c)
	}
	tt := ui.NewTester(view, 200, 60)
	styleTester(tt)
	tt.Frame()
	if _, ok := tt.Find(label); ok {
		t.Fatal("update icon shown without an available update")
	}

	u.updateVersion = "0.2.0"
	tt.Frame()
	if _, ok := tt.Find(label); !ok {
		t.Fatalf("update icon missing: %q", tt.Texts())
	}
	if err := tt.Click(label); err != nil {
		t.Fatalf("click update icon: %v", err)
	}
	tt.Frame()
	if checks != 1 {
		t.Fatalf("update window calls = %d, want 1", checks)
	}
}

func TestCheckAvailableUpdateOnlyChecks(t *testing.T) {
	stubUpdater(t)
	windowChecks := 0
	updaterCheck = func() { windowChecks++ }
	updaterCheckAvailable = func(context.Context) (*mygo.Update, error) {
		return &mygo.Update{Version: "0.2.0"}, nil
	}
	version, err := checkAvailableUpdate(context.Background())
	if err != nil || version != "0.2.0" {
		t.Fatalf("available update = %q, %v", version, err)
	}
	if windowChecks != 0 {
		t.Fatalf("background check opened the update window %d times", windowChecks)
	}

	updaterCheckAvailable = func(context.Context) (*mygo.Update, error) {
		return nil, errors.New("offline")
	}
	if version, err := checkAvailableUpdate(context.Background()); err == nil || version != "" {
		t.Fatalf("offline check = %q, %v", version, err)
	}
}

func TestSyncPluginUpdateMirrorsAvailableVersion(t *testing.T) {
	stubUpdater(t)
	u := previewUI(t)
	updaterAvailableVersion = func() string { return "0.2.0" }
	u.syncPluginUpdate()
	if u.updateVersion != "0.2.0" {
		t.Fatalf("update version = %q, want 0.2.0", u.updateVersion)
	}
	updaterAvailableVersion = func() string { return "" }
	u.syncPluginUpdate()
	if u.updateVersion != "" {
		t.Fatalf("update version stayed %q after plugin cleared it", u.updateVersion)
	}
}

func TestNextUpdateCheckDelay(t *testing.T) {
	now := time.Date(2026, 12, 23, 10, 0, 0, 0, time.Local)
	if got := nextUpdateCheckDelay(time.Time{}, now); got != updateCheckDelay {
		t.Fatalf("no previous check = %v, want %v", got, updateCheckDelay)
	}
	if got := nextUpdateCheckDelay(now.Add(-8*24*time.Hour), now); got != updateCheckDelay {
		t.Fatalf("old check = %v, want %v", got, updateCheckDelay)
	}
	if got := nextUpdateCheckDelay(now.Add(-updateCheckInterval), now); got != updateCheckDelay {
		t.Fatalf("expired check = %v, want %v", got, updateCheckDelay)
	}
	want := updateCheckInterval - 24*time.Hour
	if got := nextUpdateCheckDelay(now.Add(-24*time.Hour), now); got != want {
		t.Fatalf("recent check = %v, want %v", got, want)
	}
}
