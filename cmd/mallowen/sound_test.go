//go:build darwin || windows || linux

package main

import (
	"runtime"
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"

	"github.com/arkurl/Mallowen/internal/i18n"
)

func TestCompleteSoundPresets(t *testing.T) {
	if len(completeSoundPresets) < 2 {
		t.Fatalf("expected multiple presets, got %d", len(completeSoundPresets))
	}
	seen := map[string]bool{}
	for _, p := range completeSoundPresets {
		if p.ID == "" || p.LabelKey == "" || p.File == "" {
			t.Fatalf("incomplete preset: %+v", p)
		}
		if seen[p.ID] {
			t.Fatalf("duplicate preset id %q", p.ID)
		}
		seen[p.ID] = true
		if !strings.HasSuffix(p.File, ".aiff") {
			t.Fatalf("preset %q file = %q", p.ID, p.File)
		}
		if got := completeSoundPreset(p.ID); got.ID != p.ID {
			t.Fatalf("preset lookup %q = %+v", p.ID, got)
		}
		zh := i18n.T(i18n.ZH, p.LabelKey)
		en := i18n.T(i18n.EN, p.LabelKey)
		if zh == p.LabelKey || en == p.LabelKey {
			t.Fatalf("preset %q is missing a translation: zh=%q en=%q", p.ID, zh, en)
		}
		if zh == en {
			t.Fatalf("preset %q has identical zh/en labels %q", p.ID, zh)
		}
	}
	if got := completeSoundPreset("missing"); got.ID != "tink" {
		t.Fatalf("unknown preset fell back to %+v", got)
	}
	if runtime.GOOS == "darwin" {
		if got := completeSoundPreset("glass").path(); got != "/System/Library/Sounds/Glass.aiff" {
			t.Fatalf("glass path = %q", got)
		}
	}
}

func TestSettingsViewCompletionSoundSelector(t *testing.T) {
	u := previewUI(t)
	u.settingsSection = "behavior"
	u.app.Settings.Sound = true
	u.app.Settings.CompleteSound = "glass"
	tt := ui.NewTester(u.settingsView, 980, 700)
	styleTester(tt)
	tt.Frame()
	if !tt.HasText(u.t("settings.complete_sound")) {
		t.Fatalf("completion sound label missing: %q", tt.Texts())
	}
	if !tt.HasText(u.t("settings.sound_glass")) {
		t.Fatalf("selected preset missing: %q", tt.Texts())
	}
	u.app.Language = i18n.EN
	tt.Frame()
	if !tt.HasText(u.t("settings.complete_sound")) || !tt.HasText(u.t("settings.sound_glass")) {
		t.Fatalf("English completion sound labels missing: %q", tt.Texts())
	}
	u.app.Language = i18n.ZH

	u.app.Settings.Sound = false
	tt.Frame()
	if tt.HasText(u.t("settings.complete_sound")) {
		t.Fatalf("completion sound shown while sounds are off: %q", tt.Texts())
	}
}
