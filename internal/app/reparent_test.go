package app

import (
	"context"
	"testing"
)

func TestReparentTodo(t *testing.T) {
	ctx := context.Background()
	a := newTestApp(t)
	if err := a.AddProject(ctx, "Drag"); err != nil {
		t.Fatal(err)
	}
	var project string
	for _, p := range a.Projects {
		if p.Name == "Drag" {
			project = p.ID
		}
	}
	if project == "" {
		t.Fatal("project not created")
	}
	if err := a.SelectProject(ctx, project); err != nil {
		t.Fatal(err)
	}
	parent, err := a.AddTodo(ctx, "A", "")
	if err != nil {
		t.Fatal(err)
	}
	child, err := a.AddTodo(ctx, "A1", parent)
	if err != nil {
		t.Fatal(err)
	}
	grand, err := a.AddTodo(ctx, "A1a", child)
	if err != nil {
		t.Fatal(err)
	}
	target, err := a.AddTodo(ctx, "B", "")
	if err != nil {
		t.Fatal(err)
	}
	first, err := a.AddTodo(ctx, "B1", target)
	if err != nil {
		t.Fatal(err)
	}

	if err := a.ReparentTodo(ctx, child, target); err != nil {
		t.Fatal(err)
	}
	if got := a.Todo(child); got == nil || got.ParentID != target {
		t.Fatalf("child = %+v", got)
	}
	if got := a.Todo(grand); got == nil || got.ParentID != child {
		t.Fatalf("grandchild = %+v", got)
	}
	children := a.Children(target)
	if len(children) != 2 || children[0] != first || children[1] != child {
		t.Fatalf("target children = %v", children)
	}

	if err := a.ReparentTodo(ctx, child, ""); err != nil {
		t.Fatal(err)
	}
	if got := a.Todo(child); got == nil || got.ParentID != "" {
		t.Fatalf("root child = %+v", got)
	}
	if got := a.Todo(grand); got == nil || got.ParentID != child {
		t.Fatalf("grandchild after root move = %+v", got)
	}

	// A todo cannot become its own ancestor.
	if err := a.ReparentTodo(ctx, child, grand); err == nil {
		t.Fatal("moved a todo under its descendant")
	}
	if got := a.Todo(child); got == nil || got.ParentID != "" {
		t.Fatalf("child changed by a refused move: %+v", got)
	}
}

func TestReparentTodoMovesProject(t *testing.T) {
	ctx := context.Background()
	a := newTestApp(t)
	if err := a.AddProject(ctx, "One"); err != nil {
		t.Fatal(err)
	}
	var one string
	for _, p := range a.Projects {
		if p.Name == "One" {
			one = p.ID
		}
	}
	if err := a.SelectProject(ctx, one); err != nil {
		t.Fatal(err)
	}
	todo, err := a.AddTodo(ctx, "Move me", "")
	if err != nil {
		t.Fatal(err)
	}
	child, err := a.AddTodo(ctx, "Child", todo)
	if err != nil {
		t.Fatal(err)
	}

	if err := a.AddProject(ctx, "Two"); err != nil {
		t.Fatal(err)
	}
	var two string
	for _, p := range a.Projects {
		if p.Name == "Two" {
			two = p.ID
		}
	}
	if err := a.SelectProject(ctx, two); err != nil {
		t.Fatal(err)
	}
	target, err := a.AddTodo(ctx, "New parent", "")
	if err != nil {
		t.Fatal(err)
	}
	if err := a.ReparentTodo(ctx, todo, target); err != nil {
		t.Fatal(err)
	}
	for _, id := range []string{todo, child} {
		got := a.Todo(id)
		if got == nil || got.ProjectID != two {
			t.Fatalf("todo %s project = %+v, want %q", id, got, two)
		}
	}
	if got := a.Todo(todo); got == nil || got.ParentID != target {
		t.Fatalf("todo = %+v", got)
	}
}
