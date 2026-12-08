package shortcuts

import (
	"testing"

	"github.com/egoist/mygo/ui"
)

func TestParseAndLabel(t *testing.T) {
	mods, key, ok := Parse("cmd+shift+n")
	if !ok || mods != ui.Cmd|ui.Shift || key != ui.KeyN {
		t.Fatalf("parse = %v %v %v", mods, key, ok)
	}
	if got := Label("cmd+shift+n"); got != "⇧⌘N" {
		t.Fatalf("label = %q", got)
	}
	if got := Label("cmd+,"); got != "⌘," {
		t.Fatalf("comma label = %q", got)
	}
	if got := Label("cmd+enter"); got != "⌘↩" {
		t.Fatalf("enter label = %q", got)
	}
	if got := Caps("cmd+shift+n"); len(got) != 3 || got[0] != "⇧" || got[1] != "⌘" || got[2] != "N" {
		t.Fatalf("caps = %v", got)
	}
	if got := From(ui.Cmd|ui.Alt, ui.KeyK); got != "alt+cmd+k" {
		t.Fatalf("from = %q", got)
	}
	if _, _, ok := Parse("n"); ok {
		t.Fatal("a plain letter parsed as a shortcut")
	}
	for action, binding := range Defaults() {
		if _, _, ok := Parse(binding); !ok {
			t.Errorf("default %s = %q does not parse", action, binding)
		}
	}
}
