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
