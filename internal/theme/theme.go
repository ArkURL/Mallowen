package theme

import "github.com/egoist/mygo/ui"

// Accents are the accent colors the settings offer.
func Accent(name string, dark bool) ui.Color {
	if dark {
		switch name {
		case "indigo":
			return ui.Hex("#9aa9e6")
		case "amber":
			return ui.Hex("#d8b06a")
		case "rose":
			return ui.Hex("#d995ac")
		default:
			return ui.Hex("#74b7a1")
		}
	}
	switch name {
	case "indigo":
		return ui.Hex("#4d5f9c")
	case "amber":
		return ui.Hex("#b07923")
	case "rose":
		return ui.Hex("#a34f68")
	default:
		return ui.Hex("#2f6f5e")
	}
}

// For returns the app's palette for the appearance, accent and density.
func For(dark bool, accent, density string) *ui.Theme {
	var t *ui.Theme
	if dark {
		t = ui.DarkTheme()
		t.Background = ui.Hex("#161714")
		t.Surface = ui.Hex("#1d1e1a")
		t.SurfaceHover = ui.Hex("#232420")
		t.SurfacePressed = ui.Hex("#2a2b26")
		t.Border = ui.Hex("#2b2c27")
		t.Text = ui.Hex("#f1efe8")
		t.TextMuted = ui.Hex("#8d897f")
		t.Inverse = ui.Hex("#f1efe8")
		t.InverseText = ui.Hex("#161714")
	} else {
		t = ui.LightTheme()
		t.Background = ui.Hex("#f8f7f3")
		t.Surface = ui.Hex("#ffffff")
		t.SurfaceHover = ui.Hex("#f4f2ec")
		t.SurfacePressed = ui.Hex("#eae7df")
		t.Border = ui.Hex("#e6e2da")
		t.Text = ui.Hex("#201f1b")
		t.TextMuted = ui.Hex("#8e8a80")
		t.Inverse = ui.Hex("#201f1b")
		t.InverseText = ui.Hex("#f8f7f3")
	}
	t = t.WithAccent(Accent(accent, dark))
	t.Radius = 8
	t.FontSize = 13
	if density == "compact" {
		t.Spacing = 3
		t.FontSize = 12.5
	} else {
		t.Spacing = 4
	}
	t.Scrollbar = t.TextMuted.Alpha(0.45)
	t.Selection = t.Accent.Alpha(0.22)
	t.Focus = t.Accent
	t.FocusRingWidth = 2
	t.FocusRingOffset = 1
	return t
}
