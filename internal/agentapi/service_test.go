package agentapi

import (
	"context"
	"strings"
	"testing"
	"time"
)

func newTestService(t *testing.T) *Service {
	t.Helper()
	svc, err := Open(context.Background(), t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = svc.Close() })
	return svc
}

func TestTodoLifecycle(t *testing.T) {
	ctx := context.Background()
	svc := newTestService(t)
	project, err := svc.AddProject(ctx, "Work")
	if err != nil {
		t.Fatal(err)
	}
	due := time.Date(2026, 12, 25, 8, 0, 0, 0, time.Local)
	todo, err := svc.AddTodo(ctx, AddTodoInput{
		Title: "Write report", Project: "Work", Due: &due, Priority: "high", Tags: []string{"work", "report"},
	})
	if err != nil {
		t.Fatal(err)
	}
	if todo.ProjectID != project.ID || todo.Priority != "high" || todo.DueAt == nil {
		t.Fatalf("added todo = %+v", todo)
	}
	child, err := svc.AddTodo(ctx, AddTodoInput{Title: "Collect data", Parent: todo.ID})
	if err != nil {
		t.Fatal(err)
	}
	if child.ProjectID != project.ID {
		t.Fatalf("subtask project = %q, want %q", child.ProjectID, project.ID)
	}
	if _, err := svc.AddComment(ctx, todo.ID, "First **note**"); err != nil {
		t.Fatal(err)
	}
	detail, err := svc.GetTodo(ctx, todo.ID)
	if err != nil {
		t.Fatal(err)
	}
	if len(detail.Comments) != 1 || len(detail.Children) != 1 {
		t.Fatalf("detail = %+v", detail)
	}
	low := "low"
	title := "Write final report"
	updated, err := svc.UpdateTodo(ctx, UpdateTodoInput{ID: todo.ID, Title: &title, Priority: &low, ClearDue: true})
	if err != nil {
		t.Fatal(err)
	}
	if updated.Title != title || updated.Priority != "low" || updated.DueAt != nil {
		t.Fatalf("updated todo = %+v", updated)
	}
	if err := svc.DeleteTodo(ctx, child.ID); err != nil {
		t.Fatal(err)
	}
	all, err := svc.ListTodos(ctx, ListOptions{View: "all", Project: "Work"})
	if err != nil {
		t.Fatal(err)
	}
	if len(all) != 1 || all[0].ID != todo.ID {
		t.Fatalf("all after delete = %+v", all)
	}
	done, err := svc.SetDone(ctx, todo.ID, true)
	if err != nil {
		t.Fatal(err)
	}
	if done.Status != "done" {
		t.Fatalf("done status = %q", done.Status)
	}
	open, err := svc.ListTodos(ctx, ListOptions{})
	if err != nil {
		t.Fatal(err)
	}
	if len(open) != 0 {
		t.Fatalf("open list after completion = %+v", open)
	}
	completed, err := svc.ListTodos(ctx, ListOptions{View: "completed"})
	if err != nil {
		t.Fatal(err)
	}
	if len(completed) != 1 || completed[0].ID != todo.ID {
		t.Fatalf("completed list = %+v", completed)
	}
	found, err := svc.SearchTodos(ctx, "note")
	if err != nil {
		t.Fatal(err)
	}
	if len(found) != 1 || found[0].ID != todo.ID {
		t.Fatalf("search = %+v", found)
	}
}

func TestParseDueAndPriority(t *testing.T) {
	now := time.Date(2026, 12, 23, 16, 0, 0, 0, time.Local)
	at, err := ParseDue("2026-12-25", now)
	if err != nil {
		t.Fatal(err)
	}
	if at.Hour() != 8 || at.Day() != 25 {
		t.Fatalf("date-only due = %v", at)
	}
	at, err = ParseDue("tomorrow", now)
	if err != nil {
		t.Fatal(err)
	}
	if at.Day() != 24 {
		t.Fatalf("tomorrow = %v", at)
	}
	at, err = ParseDue("2026-12-25 18:30", now)
	if err != nil {
		t.Fatal(err)
	}
	if at.Hour() != 18 || at.Minute() != 30 {
		t.Fatalf("date-time due = %v", at)
	}
	for _, tc := range []struct {
		in   string
		want int
	}{{"none", 0}, {"low", 1}, {"medium", 2}, {"high", 3}, {"2", 2}} {
		got, err := ParsePriority(tc.in)
		if err != nil || got != tc.want {
			t.Fatalf("ParsePriority(%q) = %d, %v", tc.in, got, err)
		}
	}
	if _, err := ParsePriority("urgent"); err == nil {
		t.Fatal("ParsePriority accepted unknown value")
	}
}

func TestInspect(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	svc, err := Open(ctx, dir)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := svc.AddTodo(ctx, AddTodoInput{Title: "One"}); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.AddComment(ctx, "One", "hello"); err == nil {
		t.Fatal("comment with a title instead of an id should fail")
	}
	_ = svc.Close()
	info, err := Inspect(ctx, dir)
	if err != nil {
		t.Fatal(err)
	}
	if !info.DBExists || info.Todos != 1 || info.OpenTodos != 1 || info.Projects < 1 {
		t.Fatalf("inspect = %+v", info)
	}
	empty, err := Inspect(ctx, t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	if empty.DBExists || !strings.Contains(empty.DBPath, "mallowen.db") {
		t.Fatalf("empty inspect = %+v", empty)
	}
}
