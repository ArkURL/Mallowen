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
