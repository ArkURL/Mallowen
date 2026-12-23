//go:build darwin || windows || linux

package main

import (
	"encoding/binary"
	"math"
	"runtime"
	"strings"
	"testing"
	"time"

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

func encodeExtended80(v float64) []byte {
	b := make([]byte, 10)
	if v == 0 {
		return b
	}
	f, e := math.Frexp(v)
	m := uint64(f * math.Ldexp(1, 64))
	exp := uint16(e - 1 + 16383)
	binary.BigEndian.PutUint16(b[0:2], exp)
	binary.BigEndian.PutUint64(b[2:10], m)
	return b
}

func buildAIFF(channels int, rate int, bits int, pcm []byte) []byte {
	comm := make([]byte, 18)
	binary.BigEndian.PutUint16(comm[0:2], uint16(channels))
	frames := len(pcm) / (channels * bits / 8)
	binary.BigEndian.PutUint32(comm[2:6], uint32(frames))
	binary.BigEndian.PutUint16(comm[6:8], uint16(bits))
	copy(comm[8:18], encodeExtended80(float64(rate)))
	ssnd := make([]byte, 8+len(pcm))
	copy(ssnd[8:], pcm)
	out := []byte("FORM\x00\x00\x00\x00AIFF")
	out = appendChunk(out, "COMM", comm)
	out = appendChunk(out, "SSND", ssnd)
	binary.BigEndian.PutUint32(out[4:8], uint32(len(out)-8))
	return out
}

func appendChunk(out []byte, id string, data []byte) []byte {
	out = append(out, id...)
	var n [4]byte
	binary.BigEndian.PutUint32(n[:], uint32(len(data)))
	out = append(out, n[:]...)
	out = append(out, data...)
	if len(data)%2 == 1 {
		out = append(out, 0)
	}
	return out
}

func TestDecodeAIFF(t *testing.T) {
	pcm := []byte{0x40, 0x00, 0xC0, 0x00}
	s, err := decodeAIFF(buildAIFF(1, 8000, 16, pcm))
	if err != nil {
		t.Fatal(err)
	}
	if got, want := s.Duration(), 250*time.Microsecond; got != want {
		t.Fatalf("duration = %v, want %v", got, want)
	}

	// 24-bit stereo, as macOS system sounds are.
	pcm24 := []byte{
		0x7F, 0xFF, 0xFF, 0x80, 0x00, 0x00,
		0x00, 0x00, 0x00, 0xFF, 0xFF, 0xFF,
	}
	s24, err := decodeAIFF(buildAIFF(2, 48000, 24, pcm24))
	if err != nil {
		t.Fatal(err)
	}
	if got, want := s24.Duration(), 2*time.Second/48000; got != want {
		t.Fatalf("24-bit duration = %v, want %v", got, want)
	}

	if runtime.GOOS == "darwin" {
		real := decodeSoundFile(completeSoundPreset("glass").path())
		if real == nil || real.Duration() <= 0 {
			t.Fatalf("system sound did not decode: %v", real)
		}
	}
}

func TestEraseCue(t *testing.T) {
	s := eraseCue()
	if s == nil {
		t.Fatal("erase cue was not generated")
	}
	if d := s.Duration(); d < 100*time.Millisecond || d > time.Second {
		t.Fatalf("erase cue duration = %v", d)
	}
}
