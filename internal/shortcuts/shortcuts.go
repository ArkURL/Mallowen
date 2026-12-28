// Package shortcuts parses and formats the key bindings the app's settings
// store, such as "cmd+shift+n".
package shortcuts

import (
	"strings"

	"github.com/egoist/mygo/ui"
)

// Defaults are the bindings a new install starts with.
func Defaults() map[string]string {
	return map[string]string{
		"add":      "cmd+n",
		"undo":     "cmd+z",
		"search":   "cmd+k",
		"settings": "cmd+,",
		"sidebar":  "cmd+b",
		"activity": "cmd+l",
		"complete": "cmd+enter",
		"reminder": "cmd+r",
		"delete":   "cmd+backspace",
		"back":     "cmd+[",
		"forward":  "cmd+]",
	}
}

// Parse turns a binding into the modifiers and key the window handles. It
// requires at least one modifier, so a plain letter never becomes a global
// shortcut.
func Parse(binding string) (ui.Modifiers, ui.Key, bool) {
	s := strings.ToLower(strings.TrimSpace(binding))
	if s == "" {
		return 0, 0, false
	}
	var mods ui.Modifiers
	key := ui.KeyUnknown
	for _, part := range strings.Split(s, "+") {
		switch part {
		case "cmd", "command", "super":
			mods |= ui.Cmd
		case "shift":
			mods |= ui.Shift
		case "alt", "opt", "option":
			mods |= ui.Alt
		case "ctrl", "control":
			mods |= ui.Ctrl
		default:
			if key != ui.KeyUnknown {
				return 0, 0, false
			}
			key = keyFromName(part)
			if key == ui.KeyUnknown {
				return 0, 0, false
			}
		}
	}
	if key == ui.KeyUnknown || mods == 0 {
		return 0, 0, false
	}
	return mods, key, true
}

// From formats modifiers and a key the way Parse reads them, or "" for a
// key with no modifier or one the settings do not show.
func From(mods ui.Modifiers, key ui.Key) string {
	name := keyName(key)
	if name == "" || mods == 0 {
		return ""
	}
	parts := make([]string, 0, 5)
	if mods&ui.Ctrl != 0 {
		parts = append(parts, "ctrl")
	}
	if mods&ui.Alt != 0 {
		parts = append(parts, "alt")
	}
	if mods&ui.Shift != 0 {
		parts = append(parts, "shift")
	}
	if mods&ui.Cmd != 0 {
		parts = append(parts, "cmd")
	}
	parts = append(parts, name)
	return strings.Join(parts, "+")
}

// Accelerator formats a binding as a mygo menu accelerator, such as
// "Cmd+Shift+N" or "Cmd+Enter", or "" when the binding is not a shortcut.
func Accelerator(binding string) string {
	mods, key, ok := Parse(binding)
	if !ok {
		return ""
	}
	name := keyName(key)
	if name == "" {
		return ""
	}
	switch key {
	case ui.KeyEnter:
		name = "Enter"
	case ui.KeyBackspace:
		name = "Backspace"
	case ui.KeyTab:
		name = "Tab"
	case ui.KeySpace:
		name = "Space"
	case ui.KeyEscape:
		name = "Escape"
	case ui.KeyDelete:
		name = "Delete"
	case ui.KeyLeft:
		name = "Left"
	case ui.KeyRight:
		name = "Right"
	case ui.KeyUp:
		name = "Up"
	case ui.KeyDown:
		name = "Down"
	case ui.KeyHome:
		name = "Home"
	case ui.KeyEnd:
		name = "End"
	case ui.KeyPageUp:
		name = "PageUp"
	case ui.KeyPageDown:
		name = "PageDown"
	case ui.KeyComma:
		name = ","
	case ui.KeyPeriod:
		name = "."
	case ui.KeySlash:
		name = "/"
	case ui.KeyMinus:
		name = "-"
	case ui.KeyEqual:
		name = "="
	case ui.KeySemicolon:
		name = ";"
	case ui.KeyQuote:
		name = "'"
	case ui.KeyBracketLeft:
		name = "["
	case ui.KeyBracketRight:
		name = "]"
	case ui.KeyBackslash:
		name = "\\"
	case ui.KeyBackquote:
		name = "`"
	}
	if key >= ui.KeyA && key <= ui.KeyZ {
		name = strings.ToUpper(name)
	}
	parts := make([]string, 0, 5)
	if mods&ui.Cmd != 0 {
		parts = append(parts, "Cmd")
	}
	if mods&ui.Ctrl != 0 {
		parts = append(parts, "Ctrl")
	}
	if mods&ui.Alt != 0 {
		parts = append(parts, "Alt")
	}
	if mods&ui.Shift != 0 {
		parts = append(parts, "Shift")
	}
	parts = append(parts, name)
	return strings.Join(parts, "+")
}

// Caps shows a binding as keycaps, as "⇧⌘N" is three, or none.
func Caps(binding string) []string {
	mods, key, ok := Parse(binding)
	if !ok {
		return nil
	}
	out := make([]string, 0, 5)
	if mods&ui.Ctrl != 0 {
		out = append(out, "⌃")
	}
	if mods&ui.Alt != 0 {
		out = append(out, "⌥")
	}
	if mods&ui.Shift != 0 {
		out = append(out, "⇧")
	}
	if mods&ui.Cmd != 0 {
		out = append(out, "⌘")
	}
	return append(out, keyLabel(key))
}

// Label shows a binding as the keys a menu shows, as "⇧⌘N", or "".
func Label(binding string) string {
	return strings.Join(Caps(binding), "")
}

var keyNames = map[ui.Key]string{
	ui.KeyEnter: "enter", ui.KeyBackspace: "backspace", ui.KeyTab: "tab",
	ui.KeySpace: "space", ui.KeyEscape: "escape", ui.KeyDelete: "delete",
	ui.KeyHome: "home", ui.KeyEnd: "end", ui.KeyPageUp: "pageup", ui.KeyPageDown: "pagedown",
	ui.KeyLeft: "left", ui.KeyRight: "right", ui.KeyUp: "up", ui.KeyDown: "down",
	ui.KeyMinus: "minus", ui.KeyEqual: "equal", ui.KeyComma: "comma", ui.KeyPeriod: "period",
	ui.KeySlash: "slash", ui.KeySemicolon: "semicolon", ui.KeyQuote: "quote",
	ui.KeyBracketLeft: "bracketleft", ui.KeyBracketRight: "bracketright",
	ui.KeyBackslash: "backslash", ui.KeyBackquote: "backquote",
	ui.Key0: "0", ui.Key1: "1", ui.Key2: "2", ui.Key3: "3", ui.Key4: "4",
	ui.Key5: "5", ui.Key6: "6", ui.Key7: "7", ui.Key8: "8", ui.Key9: "9",
	ui.KeyA: "a", ui.KeyB: "b", ui.KeyC: "c", ui.KeyD: "d", ui.KeyE: "e",
	ui.KeyF: "f", ui.KeyG: "g", ui.KeyH: "h", ui.KeyI: "i", ui.KeyJ: "j",
	ui.KeyK: "k", ui.KeyL: "l", ui.KeyM: "m", ui.KeyN: "n", ui.KeyO: "o",
	ui.KeyP: "p", ui.KeyQ: "q", ui.KeyR: "r", ui.KeyS: "s", ui.KeyT: "t",
	ui.KeyU: "u", ui.KeyV: "v", ui.KeyW: "w", ui.KeyX: "x", ui.KeyY: "y",
	ui.KeyZ:  "z",
	ui.KeyF1: "f1", ui.KeyF2: "f2", ui.KeyF3: "f3", ui.KeyF4: "f4",
	ui.KeyF5: "f5", ui.KeyF6: "f6", ui.KeyF7: "f7", ui.KeyF8: "f8",
	ui.KeyF9: "f9", ui.KeyF10: "f10", ui.KeyF11: "f11", ui.KeyF12: "f12",
}

func keyFromName(name string) ui.Key {
	switch name {
	case "[":
		return ui.KeyBracketLeft
	case "]":
		return ui.KeyBracketRight
	case ",":
		return ui.KeyComma
	case ".":
		return ui.KeyPeriod
	case "/":
		return ui.KeySlash
	case "-":
		return ui.KeyMinus
	case "=":
		return ui.KeyEqual
	case ";":
		return ui.KeySemicolon
	case "'":
		return ui.KeyQuote
	case "\\":
		return ui.KeyBackslash
	case "`":
		return ui.KeyBackquote
	}
	for key, n := range keyNames {
		if n == name {
			return key
		}
	}
	return ui.KeyUnknown
}

func keyName(key ui.Key) string { return keyNames[key] }

func keyLabel(key ui.Key) string {
	if key >= ui.KeyA && key <= ui.KeyZ {
		return strings.ToUpper(keyNames[key])
	}
	switch key {
	case ui.KeyEnter:
		return "↩"
	case ui.KeyBackspace:
		return "⌫"
	case ui.KeyTab:
		return "⇥"
	case ui.KeySpace:
		return "Space"
	case ui.KeyEscape:
		return "⎋"
	case ui.KeyDelete:
		return "⌦"
	case ui.KeyLeft:
		return "←"
	case ui.KeyRight:
		return "→"
	case ui.KeyUp:
		return "↑"
	case ui.KeyDown:
		return "↓"
	case ui.KeyHome:
		return "↖"
	case ui.KeyEnd:
		return "↘"
	case ui.KeyPageUp:
		return "⇞"
	case ui.KeyPageDown:
		return "⇟"
	}
	switch key {
	case ui.KeyComma:
		return ","
	case ui.KeyPeriod:
		return "."
	case ui.KeySlash:
		return "/"
	case ui.KeyMinus:
		return "-"
	case ui.KeyEqual:
		return "="
	case ui.KeySemicolon:
		return ";"
	case ui.KeyQuote:
		return "'"
	case ui.KeyBracketLeft:
		return "["
	case ui.KeyBracketRight:
		return "]"
	case ui.KeyBackslash:
		return "\\"
	case ui.KeyBackquote:
		return "`"
	}
	return keyNames[key]
}
