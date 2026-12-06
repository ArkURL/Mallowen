package app

import (
	"context"
	"testing"
)

func TestChildrenNilForLeaf(t *testing.T) {
	ctx := context.Background()
	a := newTestApp(t)
	if err := a.AddProject(ctx, "Work"); err != nil {
		t.Fatal(err)
	}
	parent, err := a.AddTodo(ctx, "Parent", "")
	if err != nil {
		t.Fatal(err)
	}
	child, err := a.AddTodo(ctx, "Child", parent)
	if err != nil {
		t.Fatal(err)
	}
	if got := a.Children(child); got != nil {
		t.Fatalf("leaf children = %v, want nil", got)
	}
	got := a.Children(parent)
	if len(got) != 1 || got[0] != child {
		t.Fatalf("parent children = %v, want [%s]", got, child)
	}
}
