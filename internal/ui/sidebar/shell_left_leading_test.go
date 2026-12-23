package sidebar

import (
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/oneo-me/onevra/source/icons/lucide"
)

// LeftLeading actions stay right beside the leading sidebar toggle, including
// while the sidebar is collapsed or animating.
func TestLeftLeadingStaysBesideToggle(t *testing.T) {
	clicks := 0
	s := newShell(ShellOptions{
		LeftWidth: 220,
		LeftLeading: func(c *ui.Context) float32 {
			IconButton(c, lucide.Download(), "Update").OnClick(func() { clicks++ })
			return 32
		},
		ContentTitle: func(c *ui.Context) { ui.Text(c, "Document") },
	})
	tt := ui.NewTester(s.view, 980, 820)
	tt.SetTitleBar(ui.TitleBar{Height: 48, Left: 80})
	tt.SetPreferences(ui.Preferences{ReduceMotion: true})
	tt.Frame()
	toggle, ok := tt.Find("Toggle sidebar")
	if !ok {
		t.Fatal("toggle missing")
	}
	update, ok := tt.Find("Update")
	if !ok || update.X < toggle.X+toggle.W || update.Y != toggle.Y {
		t.Fatalf("update action not beside toggle: toggle %+v update %+v", toggle, update)
	}
	if err := tt.Click("Update"); err != nil {
		t.Fatal(err)
	}
	if clicks != 1 {
		t.Fatal("update action did not receive the click")
	}
	if err := tt.Click("Toggle sidebar"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if s.LeftExpanded() {
		t.Fatal("sidebar did not collapse")
	}
	toggle, _ = tt.Find("Toggle sidebar")
	update, ok = tt.Find("Update")
	if !ok || update.X < toggle.X+toggle.W || update.Y != toggle.Y {
		t.Fatalf("collapsed sidebar lost or moved update action: toggle %+v update %+v", toggle, update)
	}
	tt.SetPreferences(ui.Preferences{})
	s.SetLeftExpanded(true)
	tt.Frame()
	tt.Advance(55 * time.Millisecond)
	tt.Frame()
	toggle, _ = tt.Find("Toggle sidebar")
	update, ok = tt.Find("Update")
	if !ok || update.X < toggle.X+toggle.W || update.Y != toggle.Y {
		t.Fatalf("animating sidebar moved update action: toggle %+v update %+v", toggle, update)
	}
}
