//go:build darwin || windows || linux

package main

import (
	"context"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
)

func TestTodoDragReparents(t *testing.T) {
	u := previewUI(t)
	ctx := context.Background()
	if err := u.app.AddProject(ctx, "拖动测试"); err != nil {
		t.Fatal(err)
	}
	var project string
	for _, p := range u.app.Projects {
		if p.Name == "拖动测试" {
			project = p.ID
		}
	}
	if project == "" {
		t.Fatal("project not created")
	}
	if err := u.app.SelectProject(ctx, project); err != nil {
		t.Fatal(err)
	}
	a, err := u.app.AddTodo(ctx, "Drag A", "")
	if err != nil {
		t.Fatal(err)
	}
	a1, err := u.app.AddTodo(ctx, "Drag A1", a)
	if err != nil {
		t.Fatal(err)
	}
	b, err := u.app.AddTodo(ctx, "Drag B", "")
	if err != nil {
		t.Fatal(err)
	}
	b1, err := u.app.AddTodo(ctx, "Drag B1", b)
	if err != nil {
		t.Fatal(err)
	}
	u.outline.Open.Add(a)
	u.outline.Open.Add(b)

	tt := ui.NewTester(u.previewView, 1340, 840)
	styleTester(tt)
	tt.Frame()
	if u.outline.List.MoveAnimation == nil {
		t.Fatal("outline rows do not animate")
	}

	drag := func(from, to ui.Rect) {
		t.Helper()
		x, y := from.X+from.W/2, from.Y+from.H/2
		tx, ty := to.X+to.W/2, to.Y+to.H/2
		tt.Move(x, y)
		tt.Press(x, y)
		time.Sleep(20 * time.Millisecond)
		tt.Move(x, y+8)
		time.Sleep(20 * time.Millisecond)
		tt.Move(tx, ty)
		time.Sleep(20 * time.Millisecond)
		tt.Release(tx, ty)
		tt.Frame()
	}

	child, ok := tt.Find("Drag A1")
	if !ok {
		t.Fatal("child row not found")
	}
	target, ok := tt.Find("Drag B")
	if !ok {
		t.Fatal("target row not found")
	}
	drag(child, target)
	if got := u.app.Todo(a1); got == nil || got.ParentID != b {
		t.Fatalf("after drop on B: %+v", got)
	}
	children := u.app.Children(b)
	if len(children) != 2 || children[0] != b1 || children[1] != a1 {
		t.Fatalf("B children after drop = %v", children)
	}

	child, ok = tt.Find("Drag A1")
	if !ok {
		t.Fatal("moved row not found")
	}
	drag(child, ui.Rect{X: 600, Y: 790, W: 1, H: 1})
	if got := u.app.Todo(a1); got == nil || got.ParentID != "" {
		t.Fatalf("after drop on the root: %+v", got)
	}
}
