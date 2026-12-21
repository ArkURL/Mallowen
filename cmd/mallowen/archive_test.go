//go:build darwin || windows || linux

package main

import (
	"context"
	"testing"

	"github.com/egoist/mygo/ui"

	"github.com/arkurl/Mallowen/internal/app"
)

func uiProjectID(u *uiApp, name string) string {
	for _, p := range u.app.Projects {
		if p.Name == name {
			return p.ID
		}
	}
	return ""
}

func TestSidebarProjectMenuArchives(t *testing.T) {
	u := previewUI(t)
	pid := uiProjectID(u, "产品发布")
	if pid == "" {
		t.Fatal("preview project missing")
	}
	tt := ui.NewTester(u.previewView, 1340, 840)
	styleTester(tt)
	tt.Frame()
	rect, ok := tt.Find("产品发布")
	if !ok {
		t.Fatal("project row not found")
	}
	tt.RightClickAt(rect.X+rect.W/2, rect.Y+rect.H/2)
	tt.Frame()
	if err := tt.ChooseMenuItem("归档项目"); err != nil {
		t.Fatalf("archive menu: %v", err)
	}
	tt.Frame()
	if p := u.app.Project(pid); p == nil || p.ArchivedAt == 0 {
		t.Fatalf("project not archived: %+v", p)
	}
	if tt.HasText("产品发布") {
		t.Fatalf("archived project still in sidebar: %q", tt.Texts())
	}
}

func TestArchiveProjectRemovesFromSidebarAndRestores(t *testing.T) {
	ctx := context.Background()
	u := previewUI(t)
	pid := uiProjectID(u, "产品发布")
	if pid == "" {
		t.Fatal("preview project missing")
	}
	tt := ui.NewTester(u.previewView, 1340, 840)
	styleTester(tt)
	tt.Frame()
	if !tt.HasText("产品发布") {
		t.Fatal("project missing from sidebar before archiving")
	}

	if err := u.app.ArchiveProject(ctx, pid); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if tt.HasText("产品发布") {
		t.Fatalf("archived project still in sidebar: %q", tt.Texts())
	}
	if tt.HasText("已归档") {
		t.Fatalf("archived entry should only live in manage, not the sidebar: %q", tt.Texts())
	}

	u.manageTab = 2
	mt := ui.NewTester(u.manageView, 640, 700)
	styleTester(mt)
	mt.Frame()
	if !mt.HasText("已归档项目（1）") {
		t.Fatalf("archived count missing from manage view: %q", mt.Texts())
	}
	if !mt.HasText("产品发布") {
		t.Fatalf("archived project missing from manage view: %q", mt.Texts())
	}
	if err := mt.Click("恢复项目"); err != nil {
		t.Fatalf("restore action: %v", err)
	}
	mt.Frame()
	tt.Frame()
	if p := u.app.Project(pid); p == nil || p.ArchivedAt != 0 {
		t.Fatalf("project still archived after restore: %+v", p)
	}
	if !tt.HasText("产品发布") {
		t.Fatalf("restored project missing from sidebar: %q", tt.Texts())
	}
	if !mt.HasText("已归档项目（0）") {
		t.Fatalf("archived count did not update after restore: %q", mt.Texts())
	}
}

func TestSearchPaletteScopeTabs(t *testing.T) {
	ctx := context.Background()
	u := previewUI(t)
	pid := uiProjectID(u, "产品发布")
	if pid == "" {
		t.Fatal("preview project missing")
	}
	if err := u.app.SelectProject(ctx, pid); err != nil {
		t.Fatal(err)
	}
	if _, err := u.app.AddTodo(ctx, "范围词 项目任务", ""); err != nil {
		t.Fatal(err)
	}
	if err := u.app.OpenView(ctx, app.ViewInbox); err != nil {
		t.Fatal(err)
	}
	if _, err := u.app.AddTodo(ctx, "范围词 全局任务", ""); err != nil {
		t.Fatal(err)
	}
	if err := u.app.SelectProject(ctx, pid); err != nil {
		t.Fatal(err)
	}

	tt := ui.NewTester(u.previewView, 1340, 840)
	styleTester(tt)
	tt.Frame()
	tt.Key(shortcutMod(), ui.KeyK)
	tt.Frame()
	if !tt.HasText("本项目") || !tt.HasText("全局") {
		t.Fatalf("scope toggle missing from palette: %q", tt.Texts())
	}
	tt.Type("范围词")
	tt.Frame()
	if u.spotlight.projectOnly || len(u.spotlight.results) != 2 {
		t.Fatalf("default global results: projectOnly=%v results=%d", u.spotlight.projectOnly, len(u.spotlight.results))
	}

	tt.Key(0, ui.KeyTab)
	tt.Frame()
	if !u.spotlight.projectOnly {
		t.Fatal("Tab did not switch to project scope")
	}
	if len(u.spotlight.results) != 1 || u.spotlight.results[0].Title != "范围词 项目任务" {
		t.Fatalf("project scope results = %+v", u.spotlight.results)
	}

	tt.Key(0, ui.KeyTab)
	tt.Frame()
	if u.spotlight.projectOnly || len(u.spotlight.results) != 2 {
		t.Fatalf("Tab back to global: projectOnly=%v results=%d", u.spotlight.projectOnly, len(u.spotlight.results))
	}
}

func TestSearchScopeSkipsArchivedProjectsGlobally(t *testing.T) {
	ctx := context.Background()
	u := previewUI(t)
	pid := uiProjectID(u, "产品发布")
	if pid == "" {
		t.Fatal("preview project missing")
	}
	if err := u.app.SelectProject(ctx, pid); err != nil {
		t.Fatal(err)
	}
	if _, err := u.app.AddTodo(ctx, "归档搜索词 项目任务", ""); err != nil {
		t.Fatal(err)
	}
	if err := u.app.ArchiveProject(ctx, pid); err != nil {
		t.Fatal(err)
	}

	tt := ui.NewTester(u.previewView, 1340, 840)
	styleTester(tt)
	tt.Frame()
	tt.Key(shortcutMod(), ui.KeyK)
	tt.Frame()
	tt.Type("归档搜索词")
	tt.Frame()
	if len(u.spotlight.results) != 0 {
		t.Fatalf("global search found archived task: %+v", u.spotlight.results)
	}

	// Opening the archived project and switching to project scope finds it.
	tt.Key(0, ui.KeyEscape)
	tt.Frame()
	if err := u.app.SelectProject(ctx, pid); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	tt.Key(shortcutMod(), ui.KeyK)
	tt.Frame()
	tt.Key(0, ui.KeyTab)
	tt.Frame()
	tt.Type("归档搜索词")
	tt.Frame()
	if len(u.spotlight.results) != 1 {
		t.Fatalf("project scope results = %+v", u.spotlight.results)
	}
}
