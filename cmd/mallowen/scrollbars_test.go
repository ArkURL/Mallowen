//go:build darwin || windows || linux

package main

import (
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
)

func TestScrollBarsHideAfterIdle(t *testing.T) {
	u := previewUI(t)
	if u.scrollBarsOn() {
		t.Fatal("scroll bars are visible before any scroll")
	}
	tt := ui.NewTester(u.previewView, 1340, 840)
	styleTester(tt)
	tt.Frame()
	tt.Wheel(700, 420, 0, -120)
	if !u.scrollBarsOn() {
		t.Fatal("scrolling did not show the scroll bars")
	}

	now := time.Now()
	until := now.Add(scrollBarHideDelay)
	end := until.Add(scrollBarFadeOut)
	if got := scrollBarOpacityAt(now.Add(-time.Second), now, until, end); got != 0 {
		t.Fatalf("opacity before start = %v, want 0", got)
	}
	if got := scrollBarOpacityAt(now.Add(scrollBarFadeIn/2), now, until, end); got < 0.3 || got > 0.7 {
		t.Fatalf("opacity fading in = %v, want about 0.5", got)
	}
	if got := scrollBarOpacityAt(now.Add(scrollBarFadeIn), now, until, end); got != 1 {
		t.Fatalf("opacity fully shown = %v, want 1", got)
	}
	if got := scrollBarOpacityAt(until.Add(scrollBarFadeOut/2), now, until, end); got < 0.3 || got > 0.7 {
		t.Fatalf("opacity fading out = %v, want about 0.5", got)
	}
	if got := scrollBarOpacityAt(end, now, until, end); got != 0 {
		t.Fatalf("opacity after end = %v, want 0", got)
	}

	// Expire the idle state immediately instead of waiting.
	u.scroll.mu.Lock()
	past := time.Now().Add(-time.Second)
	u.scroll.start, u.scroll.until, u.scroll.end = past, past, past
	if u.scroll.timer != nil {
		u.scroll.timer.Stop()
		u.scroll.timer = nil
	}
	u.scroll.mu.Unlock()
	u.scrollBarsExpired()
	if u.scrollBarsOn() {
		t.Fatal("scroll bars stayed visible after scrolling stopped")
	}
	if got := u.scrollBarOpacity(); got != 0 {
		t.Fatalf("opacity after idle = %v, want 0", got)
	}
}
