package sqlite

import (
	"context"
	"path/filepath"
	"testing"
)

func TestStoreCRUD(t *testing.T) {
	ctx := context.Background()
	s, err := Open(ctx, filepath.Join(t.TempDir(), "test.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()

	p, err := s.CreateProject(ctx, "Work")
	if err != nil {
		t.Fatal(err)
	}
	root, err := s.CreateTodo(ctx, p.ID, "", "Root")
	if err != nil {
		t.Fatal(err)
	}
	child, err := s.CreateTodo(ctx, p.ID, root.ID, "Child")
	if err != nil {
		t.Fatal(err)
	}
	todos, err := s.ListTodos(ctx, p.ID)
	if err != nil {
		t.Fatal(err)
	}
	if len(todos) != 2 {
		t.Fatalf("got %d todos", len(todos))
	}
	if child.ParentID != root.ID {
		t.Fatal("child parent not saved")
	}
	if err := s.UpdateTodo(ctx, child.ID, "title", "Renamed"); err != nil {
		t.Fatal(err)
	}
	if _, err := s.SetReminder(ctx, root.ID, 4102444800000000, "Asia/Shanghai", "local"); err != nil {
		t.Fatal(err)
	}
	if _, err := s.SetReminder(ctx, root.ID, 4102444800000000, "Asia/Shanghai", "local"); err != nil {
		t.Fatal(err)
	}
	reminders, err := s.ListReminders(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if len(reminders) != 1 {
		t.Fatalf("got %d reminders, want 1", len(reminders))
	}
	if _, err := s.AddComment(ctx, root.ID, "**hello**"); err != nil {
		t.Fatal(err)
	}
	comments, err := s.ListComments(ctx, root.ID)
	if err != nil {
		t.Fatal(err)
	}
	if len(comments) != 1 || comments[0].BodyMD != "**hello**" {
		t.Fatalf("comments: %+v", comments)
	}
	if err := s.DeleteTodo(ctx, root.ID); err != nil {
		t.Fatal(err)
	}
	todos, err = s.ListTodos(ctx, p.ID)
	if err != nil {
		t.Fatal(err)
	}
	if len(todos) != 0 {
		t.Fatalf("subtree not deleted: %+v", todos)
	}
	reminders, err = s.ListReminders(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if len(reminders) != 0 {
		t.Fatalf("reminders not deleted: %+v", reminders)
	}
	rows, err := s.db.Query(ctx, "SELECT COUNT(*) FROM op")
	if err != nil {
		t.Fatal(err)
	}
	if got := asInt(rows.Values[0][0]); got == 0 {
		t.Fatal("no operations recorded")
	}
}
