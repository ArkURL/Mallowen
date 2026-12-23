//go:build darwin || windows || linux

package main

import (
	"context"
	"testing"

	"github.com/egoist/mygo/ui"

	"github.com/arkurl/Mallowen/internal/app"
)

func TestOutlineArrowInsideRow(t *testing.T) {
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
	parent, err := u.app.AddTodo(ctx, "带子任务的父任务", "")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := u.app.AddTodo(ctx, "被折叠的子任务", parent); err != nil {
		t.Fatal(err)
	}
	if err := u.app.OpenView(ctx, app.ViewToday); err != nil {
		t.Fatal(err)
	}
	if err := u.app.SelectProject(ctx, project); err != nil {
		t.Fatal(err)
	}
	before := u.app.SelectedTodo

	tt := ui.NewTester(u.previewView, 1340, 840)
	styleTester(tt)
	tt.Frame()
	if u.outline.Open.Has(parent) {
		t.Fatal("the parent starts open")
	}
	if err := tt.Click("展开或收起子任务"); err != nil {
		t.Fatalf("click arrow: %v", err)
	}
	tt.Frame()
	if !u.outline.Open.Has(parent) {
		t.Fatal("the arrow did not open the parent")
	}
	if u.app.SelectedTodo != before {
		t.Fatal("clicking the arrow opened the todo")
	}
	if _, ok := tt.Find("被折叠的子任务"); !ok {
		t.Fatalf("the child is not shown: %q", tt.Texts())
	}
}

func TestSpaceTogglesSelectedTodoExpanded(t *testing.T) {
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
	parent, err := u.app.AddTodo(ctx, "空格折叠父任务", "")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := u.app.AddTodo(ctx, "空格折叠子任务", parent); err != nil {
		t.Fatal(err)
	}
	if err := u.app.SelectTodo(ctx, parent); err != nil {
		t.Fatal(err)
	}
	tt := ui.NewTester(u.previewView, 1340, 840)
	styleTester(tt)
	tt.Frame()
	if u.outline.Open.Has(parent) {
		t.Fatal("the parent starts open")
	}
	if tt.HasText("空格折叠子任务") {
		t.Fatal("the collapsed child is shown")
	}

	tt.Key(0, ui.KeySpace)
	tt.Frame()
	if !u.outline.Open.Has(parent) {
		t.Fatal("Space did not open the selected todo")
	}
	if !tt.HasText("空格折叠子任务") {
		t.Fatalf("the child is not shown after Space: %q", tt.Texts())
	}

	tt.Key(0, ui.KeySpace)
	tt.Frame()
	if u.outline.Open.Has(parent) {
		t.Fatal("Space did not close the selected todo")
	}
	if tt.HasText("空格折叠子任务") {
		t.Fatalf("the child is still shown after Space: %q", tt.Texts())
	}
}

func TestSpaceInTextInputDoesNotToggleOutline(t *testing.T) {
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
	parent, err := u.app.AddTodo(ctx, "输入空格父任务", "")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := u.app.AddTodo(ctx, "输入空格子任务", parent); err != nil {
		t.Fatal(err)
	}
	if err := u.app.SelectTodo(ctx, parent); err != nil {
		t.Fatal(err)
	}
	tt := ui.NewTester(u.previewView, 1340, 840)
	styleTester(tt)
	tt.Frame()
	hint, ok := tt.Find("Enter")
	if !ok {
		t.Fatal("quick add hint not found")
	}
	tt.ClickAt(hint.X-100, hint.Y+hint.H/2)
	tt.Frame()
	tt.TypeKey(0, ui.KeySpace, " ")
	tt.Frame()
	if u.outline.Open.Has(parent) {
		t.Fatal("Space typed into the quick add toggled the outline")
	}
	if u.newTodo != " " {
		t.Fatalf("quick add text = %q, want a space", u.newTodo)
	}
}

func TestEnterCompletesSelectedTodo(t *testing.T) {
	u := previewUI(t)
	ctx := context.Background()
	id := u.app.SelectedTodo
	if id == "" {
		if len(u.app.Todos) == 0 {
			t.Fatal("preview has no todo")
		}
		id = u.app.Todos[0].ID
		if err := u.app.SelectTodo(ctx, id); err != nil {
			t.Fatal(err)
		}
	}
	tt := ui.NewTester(u.previewView, 1340, 840)
	styleTester(tt)
	tt.Frame()
	if got := u.app.Todo(id); got == nil || got.Status != 0 {
		t.Fatalf("todo starts completed: %+v", got)
	}

	tt.Key(0, ui.KeyEnter)
	tt.Frame()
	for i := range u.app.AllTodos {
		if u.app.AllTodos[i].ID == id {
			if u.app.AllTodos[i].Status != 1 {
				t.Fatalf("Enter did not complete the selected todo: %+v", u.app.AllTodos[i])
			}
			return
		}
	}
	t.Fatalf("completed todo %q not found", id)
}
