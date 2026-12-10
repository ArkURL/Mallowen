package app

import (
	"context"
	"testing"
)

func TestMoveTodoBeside(t *testing.T) {
	ctx := context.Background()
	a := newTestApp(t)
	if err := a.AddProject(ctx, "Order"); err != nil {
		t.Fatal(err)
	}
	var project string
	for _, p := range a.Projects {
		if p.Name == "Order" {
			project = p.ID
		}
	}
	if err := a.SelectProject(ctx, project); err != nil {
		t.Fatal(err)
	}
	todoA, err := a.AddTodo(ctx, "A", "")
	if err != nil {
		t.Fatal(err)
	}
	todoB, err := a.AddTodo(ctx, "B", "")
	if err != nil {
		t.Fatal(err)
	}
	todoC, err := a.AddTodo(ctx, "C", "")
	if err != nil {
		t.Fatal(err)
	}
	order := func() []string { return a.Children("") }
	if got := order(); len(got) != 3 || got[0] != todoA || got[1] != todoB || got[2] != todoC {
		t.Fatalf("initial order = %v", got)
	}

	if err := a.MoveTodoBeside(ctx, todoC, todoA, false); err != nil {
		t.Fatal(err)
	}
	if got := order(); len(got) != 3 || got[0] != todoC || got[1] != todoA || got[2] != todoB {
		t.Fatalf("after moving C before A = %v", got)
	}
	if err := a.MoveTodoBeside(ctx, todoA, todoB, true); err != nil {
		t.Fatal(err)
	}
	if got := order(); len(got) != 3 || got[0] != todoC || got[1] != todoB || got[2] != todoA {
		t.Fatalf("after moving A after B = %v", got)
	}

	child, err := a.AddTodo(ctx, "A1", todoA)
	if err != nil {
		t.Fatal(err)
	}
	if err := a.MoveTodoBeside(ctx, todoA, child, false); err == nil {
		t.Fatal("moved a todo beside its descendant")
	}
	if err := a.MoveTodoBeside(ctx, child, todoB, true); err != nil {
		t.Fatal(err)
	}
	if got := a.Todo(child); got == nil || got.ParentID != "" {
		t.Fatalf("child after moving to the root = %+v", got)
	}
	if got := order(); len(got) != 4 || got[0] != todoC || got[1] != todoB || got[2] != child || got[3] != todoA {
		t.Fatalf("after moving A1 after B = %v", got)
	}
}
