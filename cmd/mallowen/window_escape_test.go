//go:build darwin || windows || linux

package main

import (
	"testing"

	"github.com/egoist/mygo/ui"
)

func TestCloseOnEscape(t *testing.T) {
	closed := 0
	tt := ui.NewTester(func(c *ui.Context) {
		closeOnEscape(c, true, func() { closed++ })
	}, 200, 100)
	tt.Frame()
	tt.Key(0, ui.KeyEscape)
	tt.Frame()
	if closed != 1 {
		t.Fatalf("Escape closed %d times, want 1", closed)
	}

	closed = 0
	tt2 := ui.NewTester(func(c *ui.Context) {
		closeOnEscape(c, false, func() { closed++ })
	}, 200, 100)
	tt2.Frame()
	tt2.Key(0, ui.KeyEscape)
	tt2.Frame()
	if closed != 0 {
		t.Fatal("a disabled Escape closed the window")
	}
}

func TestCloseOnEscapeYieldsToAnInput(t *testing.T) {
	closed, cleared := 0, 0
	draft := "name"
	tt := ui.NewTester(func(c *ui.Context) {
		// As a window that keeps Escape for its input does.
		closeOnEscape(c, false, func() { closed++ })
		in := ui.TextInput(c, &draft).AutoFocus()
		in.OnTextKey(func(k ui.TextKey) bool {
			if k.Key != ui.KeyEscape {
				return false
			}
			draft, cleared = "", cleared+1
			return true
		})
	}, 300, 120)
	tt.Frame()
	tt.Frame()
	tt.Key(0, ui.KeyEscape)
	tt.Frame()
	if cleared != 1 || draft != "" {
		t.Fatalf("the input did not take Escape: cleared %d, draft %q", cleared, draft)
	}
	if closed != 0 {
		t.Fatal("Escape closed the window while the input was editing")
	}
}
