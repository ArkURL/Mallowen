//go:build darwin || windows || linux

package main

import (
	"context"
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"

	"github.com/arkurl/Mallowen/internal/app"
)

func TestRowClickSelectsAndCompletesWithUndo(t *testing.T) {
	u := previewUI(t)
	tt := ui.NewTester(u.previewView, 1340, 840)
	styleTester(tt)

	if len(u.app.Todos) == 0 {
		t.Fatal("no visible todos")
	}
	title := u.app.Todos[0].Title
	rect, ok := tt.Find(title)
	if !ok {
		t.Fatalf("row %q not found", title)
	}
	tt.ClickAt(rect.X+rect.W/2, rect.Y+rect.H/2)
	if u.app.SelectedTodo == "" {
		t.Fatal("clicking the row did not select the todo")
	}
	selected := u.app.Todo(u.app.SelectedTodo)
	if selected == nil || selected.Title != title {
		t.Fatalf("selected = %+v, want %q", selected, title)
	}
	id := selected.ID

	if err := tt.Click("完成「" + title + "」"); err != nil {
		t.Fatalf("click checkbox: %v", err)
	}
	if u.app.SelectedTodo == id {
		t.Fatal("completing did not clear the detail selection")
	}
	if u.app.Todo(id) != nil {
		t.Fatal("completed todo is still visible")
	}
	texts := strings.Join(tt.Texts(), "\n")
	if !strings.Contains(texts, "已完成「"+title+"」") {
		t.Fatalf("completion toast missing:\n%s", texts)
	}

	if err := tt.Click("撤销"); err != nil {
		t.Fatalf("click undo: %v", err)
	}
	restored := u.app.Todo(id)
	if restored == nil || restored.Done() {
		t.Fatalf("undo did not restore the todo: %+v", restored)
	}
}
func TestInboxRowSelectsAnywhere(t *testing.T) {
	u := previewUI(t)
	if err := u.app.OpenView(context.Background(), app.ViewInbox); err != nil {
		t.Fatal(err)
	}
	tt := ui.NewTester(u.previewView, 1340, 840)
	styleTester(tt)

	title := "准备下周的团队例会"
	rect, ok := tt.Find(title)
	if !ok {
		t.Fatalf("row %q not found", title)
	}
	tt.ClickAt(900, rect.Y+rect.H/2)
	if u.app.SelectedTodo == "" {
		t.Fatal("clicking the empty part of an Inbox row did not select it")
	}
	if got := u.app.Todo(u.app.SelectedTodo); got == nil || got.Title != title {
		t.Fatalf("selected = %+v, want %q", got, title)
	}
}
