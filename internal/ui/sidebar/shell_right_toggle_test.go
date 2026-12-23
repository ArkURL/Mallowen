package sidebar

import (
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
)

// The right sidebar toggle stays anchored at the window's trailing edge while
// the sidebar animates closed or open, instead of jumping to the sidebar's
// moving left edge.
func TestRightToggleStaysAnchoredWhileAnimating(t *testing.T) {
	s := newShell(ShellOptions{
		RightWidth: 300,
		Content:    func(c *ui.Context) { ui.Box(c).Fill() },
		Right:      func(c *ui.Context) { ui.Box(c).Fill() },
	})
	tt := ui.NewTester(s.view, 1000, 600)
	tt.Frame()
	before, ok := tt.Find("Toggle right sidebar")
	if !ok {
		t.Fatal("toggle missing while open")
	}
	if before.X+before.W > 1000-7 {
		t.Fatalf("toggle not at the window edge: %+v", before)
	}

	clickAndCheck := func(label string) {
		t.Helper()
		if err := tt.Click("Toggle right sidebar"); err != nil {
			t.Fatalf("%s: %v", label, err)
		}
		tt.Frame()
		for _, step := range []time.Duration{55 * time.Millisecond, 55 * time.Millisecond, 55 * time.Millisecond} {
			tt.Advance(step)
			tt.Frame()
			got, ok := tt.Find("Toggle right sidebar")
			if !ok {
				t.Fatalf("%s: toggle disappeared mid-animation", label)
			}
			if d := got.X - before.X; d < -0.5 || d > 0.5 {
				t.Fatalf("%s: toggle jumped from x=%.1f to x=%.1f mid-animation", label, before.X, got.X)
			}
		}
		tt.Advance(sidebarDuration)
		tt.Frame()
		got, ok := tt.Find("Toggle right sidebar")
		if !ok {
			t.Fatalf("%s: toggle missing after animation", label)
		}
		if d := got.X - before.X; d < -0.5 || d > 0.5 {
			t.Fatalf("%s: toggle moved from x=%.1f to x=%.1f after animation", label, before.X, got.X)
		}
	}

	clickAndCheck("collapse")
	clickAndCheck("expand")
}
