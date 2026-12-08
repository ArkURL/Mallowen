package theme

import (
	"testing"

	"github.com/egoist/mygo/ui"
)

func TestPalettes(t *testing.T) {
	names := PaletteNames()
	if len(names) != 5 || names[0] != DefaultPalette {
		t.Fatalf("palettes = %v", names)
	}
	light := ColorsFor("mallow", false)
	mist := ColorsFor("mist", false)
	if light.Background == mist.Background || light.Panel == mist.Panel {
		t.Fatal("mist and mallow share the same base")
	}
	if Accent("mallow", "jade", false) == Accent("mist", "jade", false) {
		t.Fatal("mist and mallow share the same jade accent")
	}
	if got := ColorsFor("unknown", false); got != light {
		t.Fatal("unknown palette did not fall back to mallow")
	}
	if got := Accent("unknown", "unknown", false); got != Accent(DefaultPalette, DefaultAccent, false) {
		t.Fatal("unknown accent did not fall back")
	}
	for _, name := range names {
		for _, accent := range []string{"jade", "indigo", "amber", "rose"} {
			if c := Accent(name, accent, false); c.A != 255 {
				t.Fatalf("%s/%s light accent is transparent", name, accent)
			}
			if c := Accent(name, accent, true); c.A != 255 {
				t.Fatalf("%s/%s dark accent is transparent", name, accent)
			}
		}
	}
	th := For("sage", false, "jade", "comfortable")
	if th.Background != ColorsFor("sage", false).Background || th.Accent != Accent("sage", "jade", false) {
		t.Fatalf("For did not use the palette: %+v", th)
	}
	if th.Background == ui.Hex("#f8f7f3") {
		t.Fatal("sage kept mallow's background")
	}
}
