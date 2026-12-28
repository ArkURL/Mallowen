//go:build darwin || windows || linux

package main

import (
	"testing"

	"github.com/egoist/mygo/ui"
)

func TestSubtaskComposerRefocusesAfterBlurAndRightClick(t *testing.T) {
	u := previewUI(t)
	tt := ui.NewTester(u.previewView, 1340, 840)
	styleTester(tt)
	tt.Frame()

	parent := u.app.Todo(u.app.SelectedTodo)
	if parent == nil {
		t.Fatal("preview has no selected todo")
	}
	if err := tt.Click("添加子任务"); err != nil {
		t.Fatalf("open subtask input: %v", err)
	}
	tt.Frame()
	rect, ok := tt.Find(parent.Title)
	if !ok {
		t.Fatalf("parent row %q not found", parent.Title)
	}
	// Move focus out of the subtask input.
	tt.ClickAt(rect.X+rect.W/2, rect.Y+rect.H/2)
	tt.Frame()

	tt.RightClickAt(rect.X+rect.W/2, rect.Y+rect.H/2)
	tt.Frame()
	if err := tt.ChooseMenuItem("添加子任务"); err != nil {
		t.Fatalf("choose add subtask: %v", err)
	}
	tt.Frame()
	tt.Type("B")
	tt.Frame()
	if u.newChild != "B" {
		t.Fatalf("subtask input not focused after right-click: newChild = %q", u.newChild)
	}
}

func TestSubtaskComposerOpensOnAnotherTodo(t *testing.T) {
	u := previewUI(t)
	tt := ui.NewTester(u.previewView, 1340, 840)
	styleTester(tt)
	tt.Frame()

	parent := u.app.Todo(u.app.SelectedTodo)
	if parent == nil {
		t.Fatal("preview has no selected todo")
	}
	if err := tt.Click("添加子任务"); err != nil {
		t.Fatalf("open subtask input: %v", err)
	}
	tt.Frame()

	var other string
	for _, todo := range u.app.Todos {
		if todo.ID != parent.ID {
			other = todo.Title
			break
		}
	}
	if other == "" {
		t.Fatal("preview needs another todo")
	}
	rect, ok := tt.Find(other)
	if !ok {
		t.Fatalf("other row %q not found", other)
	}
	tt.RightClickAt(rect.X+rect.W/2, rect.Y+rect.H/2)
	tt.Frame()
	if err := tt.ChooseMenuItem("添加子任务"); err != nil {
		t.Fatalf("choose add subtask: %v", err)
	}
	tt.Frame()
	if !u.subtaskOpen {
		t.Fatal("subtask composer did not open for the other todo")
	}
	tt.Type("C")
	tt.Frame()
	if u.newChild != "C" {
		t.Fatalf("subtask input not focused for the other todo: newChild = %q", u.newChild)
	}
}
