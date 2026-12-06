//go:build darwin || windows || linux

package main

import (
	"testing"

	"github.com/egoist/mygo/ui"
)

func TestInlineInputsCancelOnEscape(t *testing.T) {
	u := previewUI(t)
	tt := ui.NewTester(u.previewView, 1340, 840)
	styleTester(tt)
	tt.Frame()

	if err := tt.Click("新建项目"); err != nil {
		t.Fatalf("open project input: %v", err)
	}
	tt.Frame()
	if !u.newProjectOpen {
		t.Fatal("project input did not open")
	}
	tt.Key(0, ui.KeyEscape)
	tt.Frame()
	if u.newProjectOpen || u.newProject != "" {
		t.Fatal("Esc did not cancel the project input")
	}

	if err := tt.Click("添加标签"); err != nil {
		t.Fatalf("open tag input: %v", err)
	}
	tt.Frame()
	if !u.tagOpen {
		t.Fatal("tag input did not open")
	}
	tt.Key(0, ui.KeyEscape)
	tt.Frame()
	if u.tagOpen || u.tagDraft != "" {
		t.Fatal("Esc did not cancel the tag input")
	}

	if err := tt.Click("添加子任务"); err != nil {
		t.Fatalf("open subtask input: %v", err)
	}
	tt.Frame()
	if !u.subtaskOpen {
		t.Fatal("subtask input did not open")
	}
	tt.Key(0, ui.KeyEscape)
	tt.Frame()
	if u.subtaskOpen || u.newChild != "" {
		t.Fatal("Esc did not cancel the subtask input")
	}
}

func TestSubtaskComposerKeepsParent(t *testing.T) {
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
	tt.Type("子任务 A")
	tt.Key(0, ui.KeyEnter)
	tt.Frame()

	if u.app.SelectedTodo != parent {
		t.Fatalf("adding a subtask moved selection to %q", u.app.SelectedTodo)
	}
	if !u.subtaskOpen {
		t.Fatal("composer closed after adding a subtask")
	}
	found := false
	for _, todo := range u.app.AllTodos {
		if todo.ParentID == parent && todo.Title == "子任务 A" {
			found = true
		}
	}
	if !found {
		t.Fatal("subtask was not created")
	}
}
