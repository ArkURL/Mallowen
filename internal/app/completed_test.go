package app

import (
	"context"
	"testing"
)

func TestCompletedView(t *testing.T) {
	ctx := context.Background()
	a := newTestApp(t)
	if err := a.OpenView(ctx, ViewToday); err != nil {
		t.Fatal(err)
	}
	id, err := a.AddTodo(ctx, "Done task", "")
	if err != nil {
		t.Fatal(err)
	}
	if err := a.SetDone(ctx, id, true); err != nil {
		t.Fatal(err)
	}
	a.Settings.ShowCompleted = false

	if err := a.OpenView(ctx, ViewCompleted); err != nil {
		t.Fatal(err)
	}
	if len(a.Todos) != 1 || a.Todos[0].ID != id {
		t.Fatalf("completed view = %+v, want %q", a.Todos, id)
	}
	if n := a.Count(ViewCompleted); n != 1 {
		t.Fatalf("completed count = %d", n)
	}

	if err := a.OpenView(ctx, ViewToday); err != nil {
		t.Fatal(err)
	}
	for _, todo := range a.Todos {
		if todo.ID == id {
			t.Fatal("completed task leaked into Today while ShowCompleted is off")
		}
	}
}

func TestCompletingParentCompletesDescendants(t *testing.T) {
	ctx := context.Background()
	a := newTestApp(t)
	parent, err := a.AddTodo(ctx, "Parent", "")
	if err != nil {
		t.Fatal(err)
	}
	child, err := a.AddTodo(ctx, "Child", parent)
	if err != nil {
		t.Fatal(err)
	}
	grandchild, err := a.AddTodo(ctx, "Grandchild", child)
	if err != nil {
		t.Fatal(err)
	}
	other, err := a.AddTodo(ctx, "Other", "")
	if err != nil {
		t.Fatal(err)
	}
	a.Settings.ShowCompleted = false
	if err := a.SetDone(ctx, parent, true); err != nil {
		t.Fatal(err)
	}
	for _, id := range []string{parent, child, grandchild} {
		todo := a.Todo(id)
		if todo == nil {
			// Completed todos are hidden while ShowCompleted is off; look in
			// the full list instead.
			for i := range a.AllTodos {
				if a.AllTodos[i].ID == id {
					todo = &a.AllTodos[i]
				}
			}
		}
		if todo == nil || todo.Status != 1 || todo.CompletedAt == 0 {
			t.Fatalf("%s not completed with parent: %+v", id, todo)
		}
	}
	for i := range a.AllTodos {
		if a.AllTodos[i].ID == other && a.AllTodos[i].Status != 0 {
			t.Fatalf("unrelated todo completed: %+v", a.AllTodos[i])
		}
	}
	if len(a.Todos) != 1 || a.Todos[0].ID != other {
		t.Fatalf("completed subtree leaked into the view: %+v", a.Todos)
	}

	if err := a.SetDone(ctx, parent, false); err != nil {
		t.Fatal(err)
	}
	for _, id := range []string{parent, child, grandchild} {
		for i := range a.AllTodos {
			if a.AllTodos[i].ID == id && (a.AllTodos[i].Status != 0 || a.AllTodos[i].CompletedAt != 0) {
				t.Fatalf("%s not restored with parent: %+v", id, a.AllTodos[i])
			}
		}
	}
	if len(a.Todos) != 4 {
		t.Fatalf("todos after restore = %d, want 4", len(a.Todos))
	}
}

func TestRestoringParentKeepsEarlierDoneChild(t *testing.T) {
	ctx := context.Background()
	a := newTestApp(t)
	parent, err := a.AddTodo(ctx, "Parent", "")
	if err != nil {
		t.Fatal(err)
	}
	doneChild, err := a.AddTodo(ctx, "Done child", parent)
	if err != nil {
		t.Fatal(err)
	}
	openChild, err := a.AddTodo(ctx, "Open child", parent)
	if err != nil {
		t.Fatal(err)
	}
	if err := a.SetDone(ctx, doneChild, true); err != nil {
		t.Fatal(err)
	}
	if err := a.SetDone(ctx, parent, true); err != nil {
		t.Fatal(err)
	}
	if err := a.SetDone(ctx, parent, false); err != nil {
		t.Fatal(err)
	}
	status := map[string]int{}
	for _, todo := range a.AllTodos {
		status[todo.ID] = todo.Status
	}
	if status[doneChild] != 1 {
		t.Fatalf("child completed before the parent was reopened: %v", status)
	}
	if status[parent] != 0 || status[openChild] != 0 {
		t.Fatalf("parent or open child not reopened: %v", status)
	}
}

func TestCompletingParentCompletesAllDescendants(t *testing.T) {
	ctx := context.Background()
	a := newTestApp(t)
	parent, err := a.AddTodo(ctx, "Parent", "")
	if err != nil {
		t.Fatal(err)
	}
	var ids []string
	ids = append(ids, parent)
	for i := 0; i < 5; i++ {
		child, err := a.AddTodo(ctx, "Child", parent)
		if err != nil {
			t.Fatal(err)
		}
		ids = append(ids, child)
		for j := 0; j < 2; j++ {
			grandchild, err := a.AddTodo(ctx, "Grandchild", child)
			if err != nil {
				t.Fatal(err)
			}
			ids = append(ids, grandchild)
		}
	}
	if err := a.SetDone(ctx, parent, true); err != nil {
		t.Fatal(err)
	}
	byID := make(map[string]int)
	completedAt := make(map[string]int64)
	for _, todo := range a.AllTodos {
		byID[todo.ID] = todo.Status
		completedAt[todo.ID] = todo.CompletedAt
	}
	wantCompleted := completedAt[parent]
	if wantCompleted == 0 {
		t.Fatal("parent has no completed_at")
	}
	for _, id := range ids {
		if byID[id] != 1 || completedAt[id] != wantCompleted {
			t.Fatalf("todo %s status=%d completed_at=%d, want status 1 completed_at %d", id, byID[id], completedAt[id], wantCompleted)
		}
	}
	if err := a.SetDone(ctx, parent, false); err != nil {
		t.Fatal(err)
	}
	for _, todo := range a.AllTodos {
		if todo.Status != 0 || todo.CompletedAt != 0 {
			t.Fatalf("todo %s not restored: %+v", todo.ID, todo)
		}
	}
}
