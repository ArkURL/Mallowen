//go:build darwin || windows || linux

package main

import (
	"testing"

	"github.com/egoist/mygo/ui"
)

func TestManageTagColorPicker(t *testing.T) {
	u := previewUI(t)
	u.manageTab = 1
	tt := ui.NewTester(u.manageView, 640, 700)
	styleTester(tt)
	tt.Frame()

	label := u.t("app.tag_color") + ": 设计"
	if err := tt.Click(label); err != nil {
		t.Fatalf("click color swatch: %v", err)
	}
	tt.Frame()
	if _, ok := tt.Find("RGBA"); !ok {
		t.Fatal("color picker did not open")
	}

	if err := tt.Click("十六进制颜色"); err != nil {
		t.Fatalf("click hex field: %v", err)
	}
	tt.Frame()
	tt.Key(shortcutMod(), ui.KeyA)
	tt.Type("ff0000")
	tt.Key(0, ui.KeyEnter)
	tt.Frame()
	if got := u.app.TagColor("设计"); got != "#ff0000" {
		t.Fatalf("tag color = %q", got)
	}
}

func TestManageProjectColorPicker(t *testing.T) {
	u := previewUI(t)
	tt := ui.NewTester(u.manageView, 640, 700)
	styleTester(tt)
	tt.Frame()

	var id string
	for _, p := range u.app.Projects {
		if p.Name == "产品发布" {
			id = p.ID
		}
	}
	if id == "" {
		t.Fatal("project missing")
	}
	label := u.t("app.project_color") + ": 产品发布"
	if err := tt.Click(label); err != nil {
		t.Fatalf("click color swatch: %v", err)
	}
	tt.Frame()
	if _, ok := tt.Find("RGBA"); !ok {
		t.Fatal("color picker did not open")
	}

	if err := tt.Click("十六进制颜色"); err != nil {
		t.Fatalf("click hex field: %v", err)
	}
	tt.Frame()
	tt.Key(shortcutMod(), ui.KeyA)
	tt.Type("00ff00")
	tt.Key(0, ui.KeyEnter)
	tt.Frame()
	if got := u.app.ProjectColor(id); got != "#00ff00" {
		t.Fatalf("project color = %q", got)
	}
}
