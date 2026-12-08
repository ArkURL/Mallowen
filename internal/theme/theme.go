package theme

import "github.com/egoist/mygo/ui"

// The palettes the appearance settings offer. Mallow is the warm paper the
// app started with; the others shift the neutrals and keep every accent
// tuned for that base.
const (
	DefaultPalette = "mallow"
	DefaultAccent  = "jade"
)

// Colors are a palette's neutral colors, the ones the accent does not own.
type Colors struct {
	Background     ui.Color
	Surface        ui.Color
	SurfaceHover   ui.Color
	SurfacePressed ui.Color
	Border         ui.Color
	Text           ui.Color
	TextMuted      ui.Color
	Panel          ui.Color
}

type palette struct {
	light, dark Colors
	accents     map[string][2]string // name: light, dark
}

var paletteOrder = []string{"mallow", "mist", "sage", "rose", "graphite"}

var palettes = map[string]palette{
	"mallow": {
		light: Colors{
			Background: ui.Hex("#f8f7f3"), Surface: ui.Hex("#ffffff"),
			SurfaceHover: ui.Hex("#f4f2ec"), SurfacePressed: ui.Hex("#eae7df"),
			Border: ui.Hex("#e6e2da"), Text: ui.Hex("#201f1b"),
			TextMuted: ui.Hex("#8e8a80"), Panel: ui.Hex("#f0eee8"),
		},
		dark: Colors{
			Background: ui.Hex("#161714"), Surface: ui.Hex("#1d1e1a"),
			SurfaceHover: ui.Hex("#232420"), SurfacePressed: ui.Hex("#2a2b26"),
			Border: ui.Hex("#2b2c27"), Text: ui.Hex("#f1efe8"),
			TextMuted: ui.Hex("#8d897f"), Panel: ui.Hex("#1a1b17"),
		},
		accents: map[string][2]string{
			"jade":   {"#2f6f5e", "#74b7a1"},
			"indigo": {"#4d5f9c", "#9aa9e6"},
			"amber":  {"#b07923", "#d8b06a"},
			"rose":   {"#a34f68", "#d995ac"},
		},
	},
	"mist": {
		light: Colors{
			Background: ui.Hex("#f4f6f8"), Surface: ui.Hex("#ffffff"),
			SurfaceHover: ui.Hex("#edf2f6"), SurfacePressed: ui.Hex("#e2e9ef"),
			Border: ui.Hex("#dbe3ea"), Text: ui.Hex("#1c232b"),
			TextMuted: ui.Hex("#7d8994"), Panel: ui.Hex("#e9eef3"),
		},
		dark: Colors{
			Background: ui.Hex("#12161b"), Surface: ui.Hex("#181e24"),
			SurfaceHover: ui.Hex("#1f262e"), SurfacePressed: ui.Hex("#262f38"),
			Border: ui.Hex("#2a343e"), Text: ui.Hex("#e9eff5"),
			TextMuted: ui.Hex("#8794a1"), Panel: ui.Hex("#161c22"),
		},
		accents: map[string][2]string{
			"jade":   {"#2f6f7a", "#79b8c4"},
			"indigo": {"#4b6a94", "#8fb4d9"},
			"amber":  {"#a9782f", "#d9b876"},
			"rose":   {"#9a5a72", "#d6a0b4"},
		},
	},
	"sage": {
		light: Colors{
			Background: ui.Hex("#f5f7f2"), Surface: ui.Hex("#fdfffb"),
			SurfaceHover: ui.Hex("#eef3e9"), SurfacePressed: ui.Hex("#e3eadc"),
			Border: ui.Hex("#dbe4d4"), Text: ui.Hex("#1f261f"),
			TextMuted: ui.Hex("#7e8a7a"), Panel: ui.Hex("#eaf0e4"),
		},
		dark: Colors{
			Background: ui.Hex("#141811"), Surface: ui.Hex("#1b2018"),
			SurfaceHover: ui.Hex("#222a1e"), SurfacePressed: ui.Hex("#2a3325"),
			Border: ui.Hex("#2d3828"), Text: ui.Hex("#eef3e8"),
			TextMuted: ui.Hex("#8b9684"), Panel: ui.Hex("#181d15"),
		},
		accents: map[string][2]string{
			"jade":   {"#4f7a4a", "#8fbd87"},
			"indigo": {"#4f6b7a", "#8fb3c2"},
			"amber":  {"#a37a3f", "#d9b676"},
			"rose":   {"#9a5f6f", "#d6a0b0"},
		},
	},
	"rose": {
		light: Colors{
			Background: ui.Hex("#fbf6f4"), Surface: ui.Hex("#fffdfc"),
			SurfaceHover: ui.Hex("#f7eeeb"), SurfacePressed: ui.Hex("#f0e2dd"),
			Border: ui.Hex("#eadbd6"), Text: ui.Hex("#2a1f1e"),
			TextMuted: ui.Hex("#8e7b78"), Panel: ui.Hex("#f6ebe7"),
		},
		dark: Colors{
			Background: ui.Hex("#181211"), Surface: ui.Hex("#211917"),
			SurfaceHover: ui.Hex("#2a201e"), SurfacePressed: ui.Hex("#332825"),
			Border: ui.Hex("#3a2c29"), Text: ui.Hex("#f5ece8"),
			TextMuted: ui.Hex("#9c8984"), Panel: ui.Hex("#1d1513"),
		},
		accents: map[string][2]string{
			"jade":   {"#5f7a5a", "#a1bd99"},
			"indigo": {"#6f5f8f", "#b9a0d8"},
			"amber":  {"#b07923", "#d8b06a"},
			"rose":   {"#a34f68", "#d995ac"},
		},
	},
	"graphite": {
		light: Colors{
			Background: ui.Hex("#f5f5f7"), Surface: ui.Hex("#ffffff"),
			SurfaceHover: ui.Hex("#eeeef1"), SurfacePressed: ui.Hex("#e3e3e8"),
			Border: ui.Hex("#dcdce2"), Text: ui.Hex("#1b1b20"),
			TextMuted: ui.Hex("#85858f"), Panel: ui.Hex("#ebebee"),
		},
		dark: Colors{
			Background: ui.Hex("#131316"), Surface: ui.Hex("#1a1a1e"),
			SurfaceHover: ui.Hex("#222227"), SurfacePressed: ui.Hex("#2a2a30"),
			Border: ui.Hex("#2f2f35"), Text: ui.Hex("#f0f0f3"),
			TextMuted: ui.Hex("#8d8d98"), Panel: ui.Hex("#17171a"),
		},
		accents: map[string][2]string{
			"jade":   {"#4f7a6a", "#8fbdb0"},
			"indigo": {"#4d6f9c", "#79a8d6"},
			"amber":  {"#a36a4f", "#d9a088"},
			"rose":   {"#8f5f6f", "#cfa3b1"},
		},
	},
}

// PaletteNames are the palettes in the order the settings show them.
func PaletteNames() []string {
	out := make([]string, len(paletteOrder))
	copy(out, paletteOrder)
	return out
}

func paletteFor(name string) palette {
	p, ok := palettes[name]
	if !ok {
		p = palettes[DefaultPalette]
	}
	return p
}

// ColorsFor returns the neutral colors of a palette for the appearance.
func ColorsFor(name string, dark bool) Colors {
	p := paletteFor(name)
	if dark {
		return p.dark
	}
	return p.light
}

// Accent returns one of a palette's curated accent colors.
func Accent(palette, name string, dark bool) ui.Color {
	p := paletteFor(palette)
	pair, ok := p.accents[name]
	if !ok {
		pair = p.accents[DefaultAccent]
	}
	if dark {
		return ui.Hex(pair[1])
	}
	return ui.Hex(pair[0])
}

// For returns the app's palette for the appearance, palette, accent and
// density.
func For(palette string, dark bool, accent, density string) *ui.Theme {
	var t *ui.Theme
	if dark {
		t = ui.DarkTheme()
	} else {
		t = ui.LightTheme()
	}
	c := ColorsFor(palette, dark)
	t.Background = c.Background
	t.Surface = c.Surface
	t.SurfaceHover = c.SurfaceHover
	t.SurfacePressed = c.SurfacePressed
	t.Border = c.Border
	t.Text = c.Text
	t.TextMuted = c.TextMuted
	t.Inverse = c.Text
	t.InverseText = c.Background
	t = t.WithAccent(Accent(palette, accent, dark))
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
