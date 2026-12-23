package app

import (
	"context"
	"testing"
)

func TestSetPriorityAndDefault(t *testing.T) {
	ctx := context.Background()
	a := newTestApp(t)
	a.Settings.DefaultPriority = priorityHighForTest
	id, err := a.AddTodo(ctx, "Urgent task", "")
	if err != nil {
		t.Fatal(err)
	}
	if todo := a.Todo(id); todo == nil || todo.Priority != 3 {
		t.Fatalf("new todo priority = %+v, want default 3", todo)
	}
	if err := a.SetPriority(ctx, id, 1); err != nil {
		t.Fatal(err)
	}
	if todo := a.Todo(id); todo == nil || todo.Priority != 1 {
		t.Fatalf("priority after SetPriority = %+v, want 1", todo)
	}
	if err := a.SetPriority(ctx, id, 4); err == nil {
		t.Fatal("SetPriority accepted an out-of-range priority")
	}
}

const priorityHighForTest = 3
