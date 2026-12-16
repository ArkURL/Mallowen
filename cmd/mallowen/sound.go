//go:build darwin || windows || linux

package main

import "runtime"

// soundPreset is one selectable completion sound. On macOS it maps to a
// system sound file; other platforms fall back to the shell beep.
type soundPreset struct {
	ID       string
	LabelKey string
	File     string
}

var completeSoundPresets = []soundPreset{
	{ID: "tink", LabelKey: "settings.sound_tink", File: "Tink.aiff"},
	{ID: "pop", LabelKey: "settings.sound_pop", File: "Pop.aiff"},
	{ID: "glass", LabelKey: "settings.sound_glass", File: "Glass.aiff"},
	{ID: "ping", LabelKey: "settings.sound_ping", File: "Ping.aiff"},
	{ID: "hero", LabelKey: "settings.sound_hero", File: "Hero.aiff"},
	{ID: "submarine", LabelKey: "settings.sound_submarine", File: "Submarine.aiff"},
	{ID: "funk", LabelKey: "settings.sound_funk", File: "Funk.aiff"},
	{ID: "bottle", LabelKey: "settings.sound_bottle", File: "Bottle.aiff"},
}

func completeSoundPreset(id string) soundPreset {
	for _, p := range completeSoundPresets {
		if p.ID == id {
			return p
		}
	}
	return completeSoundPresets[0]
}

func (p soundPreset) path() string {
	if runtime.GOOS != "darwin" {
		return ""
	}
	return "/System/Library/Sounds/" + p.File
}

func (u *uiApp) completeSoundPath() string {
	return completeSoundPreset(u.app.Settings.CompleteSound).path()
}
