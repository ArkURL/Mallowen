package app

import (
	"context"
	"testing"
)

func TestMoveTodoToProject(t *testing.T) {
	ctx := context.Background()
	a := newTestApp(t)
	if err := a.AddProject(ctx, "Work"); err != nil {
		t.Fatal(err)
	}
	var work string
	for _, p := range a.Projects {
		if p.Name == "Work" {
			work = p.ID
		}
	}
	if work == "" {
		t.Fatal("project not created")
	}
	if err := a.OpenView(ctx, ViewToday); err != nil {
		t.Fatal(err)
	}
	parent, err := a.AddTodo(ctx, "Capture me", "")
	if err != nil {
		t.Fatal(err)
	}
	child, err := a.AddTodo(ctx, "Child task", parent)
	if err != nil {
		t.Fatal(err)
	}
	if err := a.MoveToProject(ctx, parent, work); err != nil {
		t.Fatal(err)
	}
	byID := map[string]struct {
		project, parent string
	}{}
	for _, todo := range a.AllTodos {
		byID[todo.ID] = struct {
			project, parent string
		}{todo.ProjectID, todo.ParentID}
	}
	if got := byID[parent]; got.project != work || got.parent != "" {
		t.Fatalf("parent = %+v, want project %q and no parent", got, work)
	}
	if got := byID[child]; got.project != work || got.parent != parent {
		t.Fatalf("child = %+v, want project %q under %q", got, work, parent)
	}

	if err := a.OpenView(ctx, ViewInbox); err != nil {
		t.Fatal(err)
	}
	for _, todo := range a.Todos {
		if todo.ID == parent {
			t.Fatal("moved todo still shows in Inbox")
		}
	}
	if err := a.SelectProject(ctx, work); err != nil {
		t.Fatal(err)
	}
	found := false
	for _, todo := range a.Todos {
		if todo.ID == parent {
			found = true
		}
	}
	if !found {
		t.Fatal("moved todo is missing from its project")
	}
}
