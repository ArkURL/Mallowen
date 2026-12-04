package app

import (
	"context"
	"testing"
	"time"
)

func TestActivityLog(t *testing.T) {
	ctx := context.Background()
	a := newTestApp(t)

	id, err := a.AddTodo(ctx, "Alpha", "")
	if err != nil {
		t.Fatal(err)
	}
	if err := a.SetDone(ctx, id, true); err != nil {
		t.Fatal(err)
	}
	if err := a.SetTitle(ctx, id, "Alpha done"); err != nil {
		t.Fatal(err)
	}
	if err := a.AddComment(ctx, id, "a note"); err != nil {
		t.Fatal(err)
	}
	if err := a.SetReminder(ctx, id, time.Now().Add(time.Hour)); err != nil {
		t.Fatal(err)
	}

	log, err := a.ActivityLog(ctx, 50)
	if err != nil {
		t.Fatal(err)
	}
	counts := map[string]int{}
	for _, item := range log {
		counts[item.Kind]++
	}
	if counts[ActivityCreate] != 1 {
		t.Errorf("create entries = %d", counts[ActivityCreate])
	}
	if counts[ActivityComplete] != 1 {
		t.Errorf("complete entries = %d, want one despite completed_at", counts[ActivityComplete])
	}
	if counts[ActivityRename] != 1 {
		t.Errorf("rename entries = %d", counts[ActivityRename])
	}
	if counts[ActivityComment] != 1 {
		t.Errorf("comment entries = %d", counts[ActivityComment])
	}
	if counts[ActivityReminder] != 1 {
		t.Errorf("reminder entries = %d", counts[ActivityReminder])
	}
	if len(log) == 0 || log[0].Kind != ActivityReminder {
		t.Fatalf("newest entry = %+v, want reminder", log)
	}
	for _, item := range log {
		if item.Kind == ActivityComment && item.Title != "Alpha done" {
			t.Errorf("comment title = %q", item.Title)
		}
	}
}

func TestUpcomingQuickDue(t *testing.T) {
	ctx := context.Background()
	a := newTestApp(t)
	if err := a.OpenView(ctx, ViewUpcoming); err != nil {
		t.Fatal(err)
	}
	day := time.Now().AddDate(0, 0, 3)
	a.QuickDue = time.Date(day.Year(), day.Month(), day.Day(), 23, 59, 59, 0, time.Local)
	id, err := a.AddTodo(ctx, "scheduled", "")
	if err != nil {
		t.Fatal(err)
	}
	todo := a.Todo(id)
	if todo == nil {
		t.Fatal("todo not visible in Upcoming")
	}
	due := time.UnixMicro(todo.DueAt)
	if due.Year() != day.Year() || due.Month() != day.Month() || due.Day() != day.Day() {
		t.Fatalf("due = %s, want %s", due, day)
	}
}
