//go:build darwin || windows || linux

package main

import (
	"context"
	"testing"

	"github.com/egoist/mygo/ui"
)

func TestArrowKeysFocusTodos(t *testing.T) {
	u := previewUI(t)
	ctx := context.Background()
	if err := u.app.ClearSelection(ctx); err != nil {
		t.Fatal(err)
	}
	tt := ui.NewTester(u.previewView, 1340, 840)
	styleTester(tt)
	tt.Frame()
	ids := u.visibleTodoIDs()
	if len(ids) < 2 {
		t.Fatalf("preview needs two visible todos, got %d", len(ids))
	}

	tt.Key(0, ui.KeyDown)
	tt.Frame()
	if u.app.SelectedTodo != ids[0] {
		t.Fatalf("Down from no selection = %q, want %q", u.app.SelectedTodo, ids[0])
	}
	tt.Key(0, ui.KeyDown)
	tt.Frame()
	if u.app.SelectedTodo != ids[1] {
		t.Fatalf("Down = %q, want %q", u.app.SelectedTodo, ids[1])
	}
	tt.Key(0, ui.KeyUp)
	tt.Frame()
	if u.app.SelectedTodo != ids[0] {
		t.Fatalf("Up = %q, want %q", u.app.SelectedTodo, ids[0])
	}
	tt.Key(0, ui.KeyUp)
	tt.Frame()
	if u.app.SelectedTodo != ids[0] {
		t.Fatalf("Up at the top = %q, want %q", u.app.SelectedTodo, ids[0])
	}
}

func TestArrowKeysSkipFoldedOutlineChildren(t *testing.T) {
	u := previewUI(t)
	ctx := context.Background()
	var project string
	for _, p := range u.app.Projects {
		if p.Name == "产品发布" {
			project = p.ID
		}
	}
	if project == "" {
		t.Fatal("preview project missing")
	}
	if err := u.app.SelectProject(ctx, project); err != nil {
		t.Fatal(err)
	}
	first, err := u.app.AddTodo(ctx, "箭头父任务", "")
	if err != nil {
		t.Fatal(err)
	}
	child, err := u.app.AddTodo(ctx, "箭头子任务", first)
	if err != nil {
		t.Fatal(err)
	}
	if err := u.app.ClearSelection(ctx); err != nil {
		t.Fatal(err)
	}
	tt := ui.NewTester(u.previewView, 1340, 840)
	styleTester(tt)
	tt.Frame()
	tt.Key(0, ui.KeyDown)
	tt.Frame()
	if u.app.SelectedTodo != first {
		t.Fatalf("Down selected %q, want parent %q", u.app.SelectedTodo, first)
	}
	tt.Key(0, ui.KeySpace)
	tt.Frame()
	tt.Key(0, ui.KeyDown)
	tt.Frame()
	if u.app.SelectedTodo != child {
		t.Fatalf("Down after expanding selected %q, want child %q", u.app.SelectedTodo, child)
	}
}

func TestArrowKeysInTextInputDoNotMoveTodoFocus(t *testing.T) {
	u := previewUI(t)
	tt := ui.NewTester(u.previewView, 1340, 840)
	styleTester(tt)
	tt.Frame()
	before := u.app.SelectedTodo
	hint, ok := tt.Find("Enter")
	if !ok {
		t.Fatal("quick add hint not found")
	}
	tt.ClickAt(hint.X-100, hint.Y+hint.H/2)
	tt.Frame()
	tt.Key(0, ui.KeyDown)
	tt.Frame()
	if u.app.SelectedTodo != before {
		t.Fatalf("Down in quick add moved selection to %q", u.app.SelectedTodo)
	}
}
