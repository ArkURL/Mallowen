//go:build darwin || windows || linux

package main

import (
	"context"
	"fmt"
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"

	"github.com/arkurl/Mallowen/internal/shortcuts"
)

func TestUndoShortcutUndoesCompletedToast(t *testing.T) {
	u := previewUI(t)
	if got := u.app.Settings.Shortcuts["undo"]; got != "cmd+z" {
		t.Fatalf("default undo shortcut = %q, want cmd+z", got)
	}
	tt := ui.NewTester(u.previewView, 1340, 840)
	styleTester(tt)
	tt.Frame()

	todo := u.app.Todos[0]
	if err := tt.Click("完成「" + todo.Title + "」"); err != nil {
		t.Fatalf("complete todo: %v", err)
	}
	if u.app.Todo(todo.ID) != nil {
		t.Fatal("todo still visible after completion")
	}
	if !strings.Contains(strings.Join(tt.Texts(), "\n"), "已完成「"+todo.Title+"」") {
		t.Fatalf("completion toast missing: %q", tt.Texts())
	}
	tt.Key(ui.Cmd, ui.KeyZ)
	tt.Frame()
	if restored := u.app.Todo(todo.ID); restored == nil || restored.Done() {
		t.Fatalf("Cmd+Z did not undo completion: %+v", restored)
	}
	if u.app.SelectedTodo != todo.ID || !tt.Focused(todo.Title) {
		t.Fatalf("undo did not focus the restored todo: selected=%q focused=%v", u.app.SelectedTodo, tt.Focused(todo.Title))
	}
}

func TestUndoShortcutUndoesDeletedTodo(t *testing.T) {
	u := previewUI(t)
	u.app.Settings.ConfirmDelete = false
	tt := ui.NewTester(u.previewView, 1340, 840)
	styleTester(tt)
	tt.Frame()

	todo := u.app.Todos[0]
	u.app.SelectedTodo = todo.ID
	tt.Frame()
	tt.Key(ui.Cmd, ui.KeyBackspace)
	tt.Frame()
	if u.locateTodo(todo.ID) != nil {
		t.Fatal("todo was not deleted")
	}
	texts := strings.Join(tt.Texts(), "\n")
	if !strings.Contains(texts, u.tf("app.deleted_toast", todo.Title)) {
		t.Fatalf("delete toast missing:\n%s", texts)
	}
	tt.Key(ui.Cmd, ui.KeyZ)
	tt.Frame()
	restored := u.locateTodo(todo.ID)
	if restored == nil || restored.Title != todo.Title || restored.Done() {
		t.Fatalf("Cmd+Z did not restore deleted todo: %+v", restored)
	}
	if u.app.SelectedTodo != todo.ID || !tt.Focused(todo.Title) {
		t.Fatalf("undo did not focus the restored todo: selected=%q focused=%v", u.app.SelectedTodo, tt.Focused(todo.Title))
	}
}

func TestUndoShortcutSkipsTextFields(t *testing.T) {
	u := previewUI(t)
	tt := ui.NewTester(u.previewView, 1340, 840)
	styleTester(tt)
	tt.Frame()

	todo := u.app.Todos[0]
	if err := tt.Click("完成「" + todo.Title + "」"); err != nil {
		t.Fatalf("complete todo: %v", err)
	}
	tt.Key(ui.Cmd, ui.KeyN)
	tt.Frame()
	tt.Type("draft")
	tt.Frame()
	tt.Key(ui.Cmd, ui.KeyZ)
	tt.Frame()
	if u.app.Todo(todo.ID) != nil {
		t.Fatal("Cmd+Z in a text field undid the app toast")
	}
}

func TestUndoShortcutSettingIsShown(t *testing.T) {
	u := previewUI(t)
	u.settingsSection = "shortcuts"
	tt := ui.NewTester(u.settingsView, 1040, 1000)
	styleTester(tt)
	tt.Frame()
	if !tt.HasText(u.t("settings.shortcut_undo")) {
		t.Fatalf("undo shortcut setting missing: %q", tt.Texts())
	}
	if shortcuts.Label(u.app.Settings.Shortcuts["undo"]) != "⌘Z" {
		t.Fatalf("undo shortcut label = %q", shortcuts.Label(u.app.Settings.Shortcuts["undo"]))
	}
}

func TestUndoShortcutUndoesDeletedComment(t *testing.T) {
	u := previewUI(t)
	tt := ui.NewTester(u.previewView, 1340, 840)
	styleTester(tt)
	tt.Frame()
	if len(u.app.Comments) == 0 {
		t.Fatal("no comment to delete")
	}
	id := u.app.Comments[0].ID
	if err := tt.Click("删除评论"); err != nil {
		t.Fatalf("delete comment: %v", err)
	}
	tt.Frame()
	tt.Key(ui.Cmd, ui.KeyZ)
	tt.Frame()
	for _, c := range u.app.Comments {
		if c.ID == id {
			return
		}
	}
	t.Fatal("Cmd+Z did not restore the deleted comment")
}

func TestUndoScrollsBackToTodo(t *testing.T) {
	u := previewUI(t)
	ctx := context.Background()
	for i := 0; i < 35; i++ {
		if _, err := u.app.AddTodo(ctx, fmt.Sprintf("滚动测试任务 %02d", i), ""); err != nil {
			t.Fatal(err)
		}
	}
	tt := ui.NewTester(u.previewView, 1340, 840)
	styleTester(tt)
	tt.Frame()

	todo := u.app.Todos[0]
	if err := tt.Click("完成「" + todo.Title + "」"); err != nil {
		t.Fatalf("complete todo: %v", err)
	}
	tt.Frame()
	// Scroll away from the top so the completed todo's position is off screen.
	tt.Scroll(600, 420, 0, 2400)
	tt.Frame()
	tt.Key(ui.Cmd, ui.KeyZ)
	tt.Frame()
	restored := u.app.Todo(todo.ID)
	if restored == nil || restored.Done() {
		t.Fatalf("Cmd+Z did not undo completion: %+v", restored)
	}
	if !tt.Focused(todo.Title) {
		t.Fatalf("undo did not focus the restored todo")
	}
	rect, ok := tt.Find(todo.Title)
	if !ok {
		t.Fatalf("restored todo row %q not found", todo.Title)
	}
	if rect.Y < 0 || rect.Y+rect.H > 840 {
		t.Fatalf("restored todo row not scrolled into view: %+v", rect)
	}
}
