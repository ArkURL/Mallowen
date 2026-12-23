//go:build darwin || windows || linux

package main

import (
	"encoding/binary"
	"errors"
	"math"
	"os"
	"runtime"
	"sync"

	"github.com/egoist/mygo/audio"
)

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

// soundCache keeps system sounds decoded in memory, so playing one starts
// at once instead of spawning afplay and decoding the file again.
var soundCache = struct {
	mu     sync.Mutex
	sounds map[string]*audio.Sound
	failed map[string]bool
}{
	sounds: make(map[string]*audio.Sound),
	failed: make(map[string]bool),
}

// preloadSounds decodes the given sound files in the background. Files that
// cannot be read or decoded stay out of the cache and fall back to afplay.
func preloadSounds(paths ...string) {
	go func() {
		for _, path := range paths {
			if path != "" {
				loadSound(path)
			}
		}
	}()
}

func loadSound(path string) *audio.Sound {
	soundCache.mu.Lock()
	if s, ok := soundCache.sounds[path]; ok {
		soundCache.mu.Unlock()
		return s
	}
	if soundCache.failed[path] {
		soundCache.mu.Unlock()
		return nil
	}
	soundCache.mu.Unlock()

	s := decodeSoundFile(path)

	soundCache.mu.Lock()
	if s != nil {
		soundCache.sounds[path] = s
	} else {
		soundCache.failed[path] = true
	}
	soundCache.mu.Unlock()
	return s
}

func decodeSoundFile(path string) *audio.Sound {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil
	}
	s, err := decodeAIFF(data)
	if err != nil {
		return nil
	}
	return s
}

// decodeAIFF decodes a plain PCM AIFF file, like the macOS system sounds,
// into samples the audio package plays in memory.
func decodeAIFF(data []byte) (*audio.Sound, error) {
	if len(data) < 12 || string(data[0:4]) != "FORM" || string(data[8:12]) != "AIFF" {
		return nil, errors.New("sound: not an AIFF file")
	}
	var (
		channels int
		frames   int
		bits     int
		rate     int
		pcm      []byte
		haveComm bool
	)
	for off := 12; off+8 <= len(data); {
		id := string(data[off : off+4])
		size := int(binary.BigEndian.Uint32(data[off+4 : off+8]))
		off += 8
		if size < 0 || off+size > len(data) {
			break
		}
		chunk := data[off : off+size]
		switch id {
		case "COMM":
			if len(chunk) < 18 {
				return nil, errors.New("sound: short AIFF COMM chunk")
			}
			channels = int(binary.BigEndian.Uint16(chunk[0:2]))
			frames = int(binary.BigEndian.Uint32(chunk[2:6]))
			bits = int(binary.BigEndian.Uint16(chunk[6:8]))
			rate = int(extendedFloat80(chunk[8:18]))
			haveComm = true
		case "SSND":
			if len(chunk) < 8 {
				return nil, errors.New("sound: short AIFF SSND chunk")
			}
			skip := int(binary.BigEndian.Uint32(chunk[0:4]))
			if skip > len(chunk)-8 {
				return nil, errors.New("sound: bad AIFF SSND offset")
			}
			pcm = chunk[8+skip:]
		}
		off += size
		if size%2 == 1 {
			off++
		}
		if haveComm && pcm != nil {
			break
		}
	}
	if !haveComm || pcm == nil {
		return nil, errors.New("sound: incomplete AIFF file")
	}
	if channels < 1 || channels > 2 {
		return nil, errors.New("sound: unsupported AIFF channel count")
	}
	switch bits {
	case 8, 16, 24, 32:
	default:
		return nil, errors.New("sound: unsupported AIFF sample size")
	}
	if rate <= 0 {
		return nil, errors.New("sound: invalid AIFF sample rate")
	}
	frameBytes := channels * bits / 8
	n := len(pcm) / frameBytes
	if frames > 0 && frames < n {
		n = frames
	}
	samples := make([]float32, n*channels)
	scale := float32(math.Ldexp(1, bits-1))
	for i := 0; i < n; i++ {
		frame := pcm[i*frameBytes:]
		for c := 0; c < channels; c++ {
			b := frame[c*(bits/8):]
			var v int32
			switch bits {
			case 8:
				v = int32(int8(b[0]))
			case 16:
				v = int32(int16(binary.BigEndian.Uint16(b)))
			case 24:
				v = int32(b[0])<<16 | int32(b[1])<<8 | int32(b[2])
				if v&0x800000 != 0 {
					v |= ^0xffffff
				}
			case 32:
				v = int32(binary.BigEndian.Uint32(b))
			}
			samples[i*channels+c] = float32(v) / scale
		}
	}
	return audio.NewSound(rate, channels, samples), nil
}

// extendedFloat80 reads an 80-bit IEEE extended float, the sample rate
// encoding AIFF uses.
func extendedFloat80(b []byte) float64 {
	exp := int(binary.BigEndian.Uint16(b[0:2]) & 0x7fff)
	mant := binary.BigEndian.Uint64(b[2:10])
	if exp == 0 && mant == 0 {
		return 0
	}
	v := math.Ldexp(float64(mant), exp-16383-63)
	if b[0]&0x80 != 0 {
		return -v
	}
	return v
}

var (
	eraseOnce  sync.Once
	eraseSound *audio.Sound
)

// eraseCue builds the soft paper-crumple puff that plays as a deleted row
// is wiped away, like macOS's emptying-the-Trash sound: low-passed noise
// with a short airy decay and gentle crinkle grains.
func eraseCue() *audio.Sound {
	eraseOnce.Do(func() {
		const rate = 48000
		const dur = 0.42
		n := int(rate * dur)
		samples := make([]float32, n)
		var seed uint32 = 0x51f15e
		nextNoise := func() float64 {
			seed = seed*1664525 + 1013904223
			return float64(int32(seed)) / math.MaxInt32
		}
		lp1, lp2 := 0.0, 0.0
		crinkle := 0.0
		nextGrain := 0
		grainDecay := math.Exp(-1.0 / (0.010 * rate))
		for i := range samples {
			t := float64(i) / rate
			p := t / dur
			// Soft puff: quick attack, longer decay and a clean tail.
			env := (1 - math.Exp(-t/0.018)) * math.Exp(-t/0.13)
			if p > 0.85 {
				env *= (1 - p) / 0.15
			}
			noise := nextNoise()
			// Warm low-pass sweeping down from 2.2 kHz to 500 Hz.
			cutoff := 500 + 1700*math.Exp(-p*2.4)
			a := 1 - math.Exp(-2*math.Pi*cutoff/rate)
			lp1 += a * (noise - lp1)
			lp2 += a * (lp1 - lp2)
			// Paper crinkles: short random grains over the puff.
			if i >= nextGrain {
				nextGrain = i + int(rate*(0.014+0.022*math.Abs(nextNoise())))
				if g := math.Abs(nextNoise()); g > 0.35 {
					crinkle = g * (0.5 + 0.5*math.Abs(nextNoise()))
				}
			}
			crinkle *= grainDecay
			v := (lp2*(0.45+0.55*crinkle) + lp1*0.15*crinkle) * env * 0.55
			if v > 1 {
				v = 1
			} else if v < -1 {
				v = -1
			}
			samples[i] = float32(v)
		}
		eraseSound = audio.NewSound(rate, 1, samples)
	})
	return eraseSound
}

// playEraseSound plays the generated eraser cue when sounds are on.
func (u *uiApp) playEraseSound() {
	if (u.win == nil && u.settingsWin == nil && u.manageWin == nil) || !u.app.Settings.Sound {
		return
	}
	go eraseCue().Play()
}

// preloadAppSounds decodes every completion sound and the undo cue ahead of
// time while the app starts, so the first completion is not delayed by disk
// and AIFF decoding.
func (u *uiApp) preloadAppSounds() {
	if runtime.GOOS != "darwin" {
		return
	}
	paths := make([]string, 0, len(completeSoundPresets)+1)
	for _, p := range completeSoundPresets {
		paths = append(paths, p.path())
	}
	paths = append(paths, soundUndo)
	preloadSounds(paths...)
}
