//go:build darwin || windows || linux

package main

import (
	"context"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
)

func TestTodoDragReorders(t *testing.T) {
	u := previewUI(t)
	ctx := context.Background()
	if err := u.app.AddProject(ctx, "排序测试"); err != nil {
		t.Fatal(err)
	}
	var project string
	for _, p := range u.app.Projects {
		if p.Name == "排序测试" {
			project = p.ID
		}
	}
	if project == "" {
		t.Fatal("project not created")
	}
	if err := u.app.SelectProject(ctx, project); err != nil {
		t.Fatal(err)
	}
	a, err := u.app.AddTodo(ctx, "Order A", "")
	if err != nil {
		t.Fatal(err)
	}
	b, err := u.app.AddTodo(ctx, "Order B", "")
	if err != nil {
		t.Fatal(err)
	}
	c, err := u.app.AddTodo(ctx, "Order C", "")
	if err != nil {
		t.Fatal(err)
	}

	tt := ui.NewTester(u.previewView, 1340, 840)
	styleTester(tt)
	tt.Frame()

	dragTo := func(from ui.Rect, x, y float32) {
		t.Helper()
		sx, sy := from.X+from.W/2, from.Y+from.H/2
		tt.Move(sx, sy)
		tt.Press(sx, sy)
		time.Sleep(20 * time.Millisecond)
		tt.Move(sx, sy+8)
		time.Sleep(20 * time.Millisecond)
		tt.Move(x, y)
		time.Sleep(20 * time.Millisecond)
		tt.Release(x, y)
		tt.Frame()
	}

	rowA, ok := tt.Find("Order A")
	if !ok {
		t.Fatal("A not found")
	}
	rowC, ok := tt.Find("Order C")
	if !ok {
		t.Fatal("C not found")
	}
	dragTo(rowC, rowA.X+rowA.W/2, rowA.Y+2)
	got := u.app.Children("")
	if len(got) != 3 || got[0] != c || got[1] != a || got[2] != b {
		t.Fatalf("order after moving C above A = %v", got)
	}

	rowA, ok = tt.Find("Order A")
	if !ok {
		t.Fatal("A not found after the first move")
	}
	rowC, ok = tt.Find("Order C")
	if !ok {
		t.Fatal("C not found after the first move")
	}
	dragTo(rowA, rowC.X+rowC.W/2, rowC.Y-4)
	got = u.app.Children("")
	if len(got) != 3 || got[0] != a || got[1] != c || got[2] != b {
		t.Fatalf("order after moving A above C = %v", got)
	}

	rowA, ok = tt.Find("Order A")
	if !ok {
		t.Fatal("A not found after the second move")
	}
	rowB, ok := tt.Find("Order B")
	if !ok {
		t.Fatal("B not found after the second move")
	}
	dragTo(rowA, rowB.X+rowB.W/2, rowB.Y+rowB.H+5)
	got = u.app.Children("")
	if len(got) != 3 || got[0] != c || got[1] != b || got[2] != a {
		t.Fatalf("order after moving A below B = %v", got)
	}
}
