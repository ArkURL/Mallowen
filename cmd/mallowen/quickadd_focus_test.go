//go:build darwin || windows || linux

package main

import (
	"context"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
)

func TestCmdNOpensQuickAddDialogAndAddsToProject(t *testing.T) {
	u := previewUI(t)
	ctx := context.Background()
	if err := u.app.AddProject(ctx, "弹窗项目"); err != nil {
		t.Fatal(err)
	}
	var pid string
	for _, p := range u.app.Projects {
		if p.Name == "弹窗项目" {
			pid = p.ID
		}
	}
	if err := u.app.SelectProject(ctx, pid); err != nil {
		t.Fatal(err)
	}
	tt := ui.NewTester(u.previewView, 1340, 840)
	styleTester(tt)
	tt.Frame()
	tt.Key(shortcutMod(), ui.KeyN)
	tt.Frame()
	if !u.quickAdd.open {
		t.Fatal("Cmd+N did not open the quick add dialog")
	}
	if active, _ := tt.TextInputActive(); !active {
		t.Fatal("Cmd+N dialog input is not focused")
	}
	title := "弹窗新任务"
	tt.Type(title)
	tt.Key(0, ui.KeyEnter)
	tt.Frame()
	if u.quickAdd.open {
		t.Fatal("Enter left the quick add dialog open")
	}
	for _, todo := range u.app.AllTodos {
		if todo.Title == title {
			if todo.ProjectID != pid {
				t.Fatalf("todo project = %q, want %q", todo.ProjectID, pid)
			}
			return
		}
	}
	t.Fatalf("todo %q was not created", title)
}

func TestCmdNQuickAddDialogEscapeCloses(t *testing.T) {
	u := previewUI(t)
	tt := ui.NewTester(u.previewView, 1340, 840)
	styleTester(tt)
	tt.Frame()
	before := len(u.app.AllTodos)
	tt.Key(shortcutMod(), ui.KeyN)
	tt.Frame()
	if !u.quickAdd.open {
		t.Fatal("Cmd+N did not open the quick add dialog")
	}
	tt.Type("不会创建")
	tt.Key(0, ui.KeyEscape)
	tt.Frame()
	if u.quickAdd.open {
		t.Fatal("Escape left the quick add dialog open")
	}
	if got := len(u.app.AllTodos); got != before {
		t.Fatalf("Escape created a todo: %d -> %d", before, got)
	}
}

func TestCmdNQuickAddDialogParsesTitleDate(t *testing.T) {
	u := previewUI(t)
	ctx := context.Background()
	if err := u.app.AddProject(ctx, "日期项目"); err != nil {
		t.Fatal(err)
	}
	var pid string
	for _, p := range u.app.Projects {
		if p.Name == "日期项目" {
			pid = p.ID
		}
	}
	if err := u.app.SelectProject(ctx, pid); err != nil {
		t.Fatal(err)
	}
	tt := ui.NewTester(u.previewView, 1340, 840)
	styleTester(tt)
	tt.Frame()
	tt.Key(shortcutMod(), ui.KeyN)
	tt.Frame()
	title := "12月28日 下午3点 弹窗任务"
	tt.Type(title)
	tt.Key(0, ui.KeyEnter)
	tt.Frame()
	var found bool
	for _, todo := range u.app.AllTodos {
		if todo.Title != "弹窗任务" {
			continue
		}
		found = true
		want, ok := parseTitleDue(title, time.Now())
		if !ok || todo.DueAt != want.UnixMicro() {
			t.Fatalf("due = %s, want %s", time.UnixMicro(todo.DueAt), want)
		}
	}
	if !found {
		t.Fatalf("stripped todo was not created: %v", todoTitles(u.app.AllTodos))
	}
}
