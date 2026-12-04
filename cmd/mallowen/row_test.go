//go:build darwin || windows || linux

package main

import (
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"
)

func TestRowClickSelectsAndCompletesWithUndo(t *testing.T) {
	u := previewUI(t)
	tt := ui.NewTester(u.previewView, 1340, 840)
	styleTester(tt)

	title := "确认深色模式的对比度"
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
