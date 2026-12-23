package sidebar

import (
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
)

// Collapsing the sidebar disables its content, but must not dim the sidebar's
// opaque background and let the window material show through.
func TestLeftSidebarBackgroundStaysOpaqueWhileCollapsing(t *testing.T) {
	panel := ui.Hex("#f0eee8")
	s := newShell(ShellOptions{
		LeftWidth: 220,
		Left: func(c *ui.Context) {
			ui.Column(c).Fill().Background(panel)
		},
		Content: func(c *ui.Context) {
			ui.Column(c).Fill().Background(ui.Hex("#ffffff"))
		},
	})
	tt := ui.NewTester(s.view, 1000, 600)
	tt.SetVibrancy(true)
	tt.Frame()
	img := tt.Image()
	before := img.RGBAAt(20, 300)

	if err := tt.Click("Toggle sidebar"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	tt.Advance(60 * time.Millisecond)
	tt.Frame()
	img = tt.Image()
	during := img.RGBAAt(20, 300)
	if during != before {
		t.Fatalf("sidebar background changed while collapsing: %v -> %v", before, during)
	}
	tt.Advance(sidebarDuration)
	tt.Frame()
}
