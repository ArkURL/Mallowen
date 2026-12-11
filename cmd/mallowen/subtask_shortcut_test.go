//go:build darwin || windows || linux

package main

import (
	"testing"

	"github.com/egoist/mygo/ui"
)

func TestSubtaskComposerCmdEnterKeepsParent(t *testing.T) {
	u := previewUI(t)
	tt := ui.NewTester(u.previewView, 1340, 840)
	styleTester(tt)
	tt.Frame()

	parent := u.app.SelectedTodo
	if parent == "" {
		t.Fatal("preview has no selection")
	}
	if err := tt.Click("添加子任务"); err != nil {
		t.Fatalf("open subtask input: %v", err)
	}
	tt.Frame()
	tt.Type("Cmd 子任务")
	tt.Key(ui.Cmd, ui.KeyEnter)
	tt.Frame()

	got := u.app.Todo(parent)
	if got == nil || got.Status != 0 {
		t.Fatalf("parent status after Cmd+Enter = %+v", got)
	}
	if u.app.SelectedTodo != parent {
		t.Fatalf("selection moved to %q", u.app.SelectedTodo)
	}
	if !u.subtaskOpen {
		t.Fatal("composer closed after Cmd+Enter")
	}
	found := false
	for _, todo := range u.app.AllTodos {
		if todo.ParentID == parent && todo.Title == "Cmd 子任务" {
			found = true
		}
	}
	if !found {
		t.Fatal("Cmd+Enter did not add the subtask")
	}
}
