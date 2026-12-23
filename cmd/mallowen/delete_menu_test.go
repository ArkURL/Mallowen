//go:build darwin || windows || linux

package main

import (
	"testing"

	"github.com/egoist/mygo/ui"
)

func TestRowMenuDeleteShowsConfirmation(t *testing.T) {
	u := previewUI(t)
	if len(u.app.Todos) < 2 {
		t.Fatal("preview needs two todos")
	}
	target := u.app.Todos[0]
	if target.ID == u.app.SelectedTodo {
		target = u.app.Todos[1]
	}
	tt := ui.NewTester(u.previewView, 1340, 840)
	styleTester(tt)
	tt.Frame()
	rect, ok := tt.Find(target.Title)
	if !ok {
		t.Fatalf("row %q not found", target.Title)
	}
	tt.RightClickAt(rect.X+rect.W/2, rect.Y+rect.H/2)
	if err := tt.ChooseMenuItem("删除任务"); err != nil {
		t.Fatalf("choose delete: %v", err)
	}
	tt.Frame()
	if u.app.SelectedTodo != target.ID {
		t.Fatalf("selected = %q, want %q", u.app.SelectedTodo, target.ID)
	}
	if !u.confirmDelete {
		t.Fatal("delete confirmation was cleared")
	}
	if !tt.HasText(u.t("app.delete_confirm_title")) {
		t.Fatalf("confirmation card not shown: %q", tt.Texts())
	}
	if err := tt.Click(u.t("app.delete_forever")); err != nil {
		t.Fatalf("confirm delete: %v", err)
	}
	tt.Frame()
	if u.locateTodo(target.ID) != nil {
		t.Fatalf("todo %q was not deleted", target.ID)
	}
	if u.confirmDelete {
		t.Fatal("confirmation stayed open after deleting")
	}
}

func TestDeleteShortcutShowsConfirmation(t *testing.T) {
	u := previewUI(t)
	if u.app.SelectedTodo == "" {
		t.Fatal("preview has no selection")
	}
	tt := ui.NewTester(u.previewView, 1340, 840)
	styleTester(tt)
	tt.Frame()
	tt.Key(shortcutMod(), ui.KeyBackspace)
	tt.Frame()
	if !u.confirmDelete {
		t.Fatal("delete shortcut did not show confirmation")
	}
	if !tt.HasText(u.t("app.delete_confirm_title")) {
		t.Fatalf("confirmation card not shown: %q", tt.Texts())
	}
}
