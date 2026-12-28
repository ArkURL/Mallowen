package app

import (
	"context"
	"testing"
	"time"
)

func TestDeleteTodoWithUndoRestoresSubtreeAndReminders(t *testing.T) {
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
	future := time.Now().Add(time.Hour)
	if err := a.SetReminder(ctx, parent, future); err != nil {
		t.Fatal(err)
	}
	if err := a.SetReminder(ctx, child, future); err != nil {
		t.Fatal(err)
	}
	deletedAt, err := a.DeleteTodoWithUndo(ctx, parent)
	if err != nil {
		t.Fatal(err)
	}
	if deletedAt == 0 {
		t.Fatal("delete did not return a deletion marker")
	}
	if len(a.AllTodos) != 0 {
		t.Fatalf("todos after delete = %+v", a.AllTodos)
	}
	if len(a.Reminders) != 0 {
		t.Fatalf("reminders after delete = %+v", a.Reminders)
	}
	if err := a.RestoreTodo(ctx, deletedAt); err != nil {
		t.Fatal(err)
	}
	byID := map[string]string{}
	for _, todo := range a.AllTodos {
		byID[todo.ID] = todo.Title
	}
	if byID[parent] != "Parent" || byID[child] != "Child" {
		t.Fatalf("todos after undo = %+v", a.AllTodos)
	}
	if len(a.Reminders) != 2 {
		t.Fatalf("reminders after undo = %+v", a.Reminders)
	}
}
