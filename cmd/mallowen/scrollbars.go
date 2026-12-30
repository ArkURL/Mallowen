//go:build darwin || windows || linux

package main

import (
	"sync"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
)

// scrollBarHideDelay is how long scroll bars stay fully visible after the
// last scroll before fading out.
var scrollBarHideDelay = 400 * time.Millisecond

const (
	scrollBarFadeIn  = 120 * time.Millisecond
	scrollBarFadeOut = 180 * time.Millisecond
)

// scrollState tracks when the app last scrolled, so scroll bars fade in on
// scroll and fade out after a short idle time.
type scrollState struct {
	mu    sync.Mutex
	start time.Time // when the fade-in began
	until time.Time // when the fade-out begins
	end   time.Time // when the fade-out ends
	timer *time.Timer
}

// scrollInput is attached to scroll containers: any scroll wakes the bars.
func (u *uiApp) scrollInput(ev ui.InputEvent) bool {
	if ev.Kind == ui.InputScroll {
		u.noteScroll()
	}
	return false
}

// scrollBarOpacityAt returns the scroll bars' opacity at now: fading in,
// fully visible, fading out, or hidden.
func scrollBarOpacityAt(now, start, until, end time.Time) float32 {
	if start.IsZero() || now.Before(start) || !now.Before(end) {
		return 0
	}
	if now.Before(start.Add(scrollBarFadeIn)) {
		return float32(now.Sub(start)) / float32(scrollBarFadeIn)
	}
	if now.Before(until) {
		return 1
	}
	if until.IsZero() {
		return 1
	}
	p := float32(now.Sub(until)) / float32(scrollBarFadeOut)
	if p < 0 {
		p = 0
	}
	if p > 1 {
		p = 1
	}
	return 1 - p
}

// scrollBarOpacity reports the current scroll bars' opacity.
func (u *uiApp) scrollBarOpacity() float32 {
	u.scroll.mu.Lock()
	start, until, end := u.scroll.start, u.scroll.until, u.scroll.end
	u.scroll.mu.Unlock()
	return scrollBarOpacityAt(time.Now(), start, until, end)
}

// scrollBarsOn reports whether the scroll bars may show right now.
func (u *uiApp) scrollBarsOn() bool {
	u.scroll.mu.Lock()
	end := u.scroll.end
	u.scroll.mu.Unlock()
	return !end.IsZero() && time.Now().Before(end)
}

// scrollbarStyle fades the scroll bars' colors while they appear or fade out.
func (u *uiApp) scrollbarStyle(c *ui.Context) ui.ScrollbarStyle {
	opacity := u.scrollBarOpacity()
	if opacity >= 1 || opacity <= 0 {
		return ui.ScrollbarStyle{}
	}
	th := c.Theme()
	st := th.ScrollbarStyle.Resolve(th)
	scale := func(col ui.Color) ui.Color {
		col.A = uint8(float32(col.A) * opacity)
		return col
	}
	return ui.ScrollbarStyle{
		Track:  scale(st.Track),
		Thumb:  scale(st.Thumb),
		Hover:  scale(st.Hover),
		Active: scale(st.Active),
	}
}

// noteScroll starts or extends the scroll bars' visibility and schedules the
// frames needed for the fade animation.
func (u *uiApp) noteScroll() {
	now := time.Now()
	u.scroll.mu.Lock()
	if u.scroll.end.IsZero() || !now.Before(u.scroll.end) {
		u.scroll.start = now
	}
	u.scroll.until = now.Add(scrollBarHideDelay)
	u.scroll.end = u.scroll.until.Add(scrollBarFadeOut)
	u.scheduleScrollBarsLocked(now)
	u.scroll.mu.Unlock()
	u.invalidateAllWindows()
}

// scheduleScrollBarsLocked sets the timer for the next fade frame or phase
// change; the caller holds u.scroll.mu.
func (u *uiApp) scheduleScrollBarsLocked(now time.Time) {
	s := &u.scroll
	if s.end.IsZero() || !now.Before(s.end) {
		return
	}
	var delay time.Duration
	switch {
	case now.Before(s.start.Add(scrollBarFadeIn)):
		delay = 16 * time.Millisecond
	case now.Before(s.until):
		delay = s.until.Sub(now)
	default:
		delay = 16 * time.Millisecond
	}
	if delay <= 0 {
		delay = time.Millisecond
	}
	if s.timer == nil {
		s.timer = time.AfterFunc(delay, u.scrollBarsExpired)
	} else {
		s.timer.Reset(delay)
	}
}

// scrollBarsExpired is the timer callback: redraw the fade frame and
// schedule the next one until the bars are fully hidden.
func (u *uiApp) scrollBarsExpired() {
	now := time.Now()
	u.scroll.mu.Lock()
	if u.scroll.end.IsZero() || !now.Before(u.scroll.end) {
		u.scroll.timer = nil
		u.scroll.mu.Unlock()
		u.updateAllWindows()
		return
	}
	u.scheduleScrollBarsLocked(now)
	u.scroll.mu.Unlock()
	u.updateAllWindows()
}

func (u *uiApp) updateAllWindows() {
	for _, w := range []*mygo.Window{u.win, u.settingsWin, u.manageWin, u.activityWin} {
		if w != nil {
			w.Update(func() {})
		}
	}
}

func (u *uiApp) invalidateAllWindows() {
	for _, w := range []*mygo.Window{u.win, u.settingsWin, u.manageWin, u.activityWin} {
		if w != nil {
			w.Invalidate()
		}
	}
}
