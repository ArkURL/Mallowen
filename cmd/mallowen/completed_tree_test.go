//go:build darwin || windows || linux

package main

import (
	"context"
	"testing"

	"github.com/egoist/mygo/ui"

	"github.com/arkurl/Mallowen/internal/app"
)

func TestCompletedViewKeepsHierarchy(t *testing.T) {
	u := previewUI(t)
	ctx := context.Background()
	parent, err := u.app.AddTodo(ctx, "已完成父任务", "")
	if err != nil {
		t.Fatal(err)
	}
	child, err := u.app.AddTodo(ctx, "已完成子任务", parent)
	if err != nil {
		t.Fatal(err)
	}
	grand, err := u.app.AddTodo(ctx, "已完成孙任务", child)
	if err != nil {
		t.Fatal(err)
	}
	_ = grand
	if err := u.app.SetDone(ctx, parent, true); err != nil {
		t.Fatal(err)
	}
	if err := u.app.OpenView(ctx, app.ViewCompleted); err != nil {
		t.Fatal(err)
	}
	tt := ui.NewTester(u.previewView, 1340, 840)
	styleTester(tt)
	tt.Frame()
	if !tt.HasText("已完成父任务") {
		t.Fatalf("completed parent missing: %q", tt.Texts())
	}
	if tt.HasText("已完成子任务") {
		t.Fatalf("collapsed completed child shown: %q", tt.Texts())
	}

	u.outline.Open.Add(parent)
	u.outline.Open.Add(child)
	tt.Frame()
	pr, ok := tt.Find("已完成父任务")
	if !ok {
		t.Fatalf("parent row missing: %q", tt.Texts())
	}
	cr, ok := tt.Find("已完成子任务")
	if !ok {
		t.Fatalf("child row missing: %q", tt.Texts())
	}
	gr, ok := tt.Find("已完成孙任务")
	if !ok {
		t.Fatalf("grandchild row missing: %q", tt.Texts())
	}
	if !(pr.Y < cr.Y && cr.Y < gr.Y) {
		t.Fatalf("rows not in tree order: parent %v child %v grand %v", pr.Y, cr.Y, gr.Y)
	}
	if !(pr.X < cr.X && cr.X < gr.X) {
		t.Fatalf("completed children not indented: parent %v child %v grand %v", pr.X, cr.X, gr.X)
	}

	u.outline.Open.Remove(parent)
	tt.Frame()
	if tt.HasText("已完成子任务") || tt.HasText("已完成孙任务") {
		t.Fatalf("collapsed completed subtree still shown: %q", tt.Texts())
	}
}
