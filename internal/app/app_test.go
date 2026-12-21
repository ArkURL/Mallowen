package app

import (
	"context"
	"path/filepath"
	"testing"
	"time"

	"github.com/arkurl/Mallowen/internal/settings"
	"github.com/arkurl/Mallowen/internal/store/sqlite"
)

func TestSmartViews(t *testing.T) {
	ctx := context.Background()
	st, err := sqlite.Open(ctx, filepath.Join(t.TempDir(), "test.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	a, err := New(ctx, st, nil)
	if err != nil {
		t.Fatal(err)
	}
	if a.View != ViewToday {
		t.Fatalf("start view = %q", a.View)
	}

	today, err := a.AddTodo(ctx, "today task", "")
	if err != nil {
		t.Fatal(err)
	}
	if len(a.Todos) != 1 || a.Todos[0].DueAt == 0 {
		t.Fatalf("today todos: %+v", a.Todos)
	}

	if err := a.OpenView(ctx, ViewUpcoming); err != nil {
		t.Fatal(err)
	}
	if _, err := a.AddTodo(ctx, "tomorrow task", ""); err != nil {
		t.Fatal(err)
	}
	if len(a.Todos) != 1 {
		t.Fatalf("upcoming todos: %d", len(a.Todos))
	}

	if err := a.SetDone(ctx, today, true); err != nil {
		t.Fatal(err)
	}
	if err := a.OpenView(ctx, ViewToday); err != nil {
		t.Fatal(err)
	}
	if len(a.Todos) != 0 {
		t.Fatalf("completed task still visible: %d", len(a.Todos))
	}

	s := a.Settings
	s.ShowCompleted = true
	if err := a.UpdateSettings(ctx, s); err != nil {
		t.Fatal(err)
	}
	if len(a.Todos) != 1 {
		t.Fatalf("completed task not shown: %d", len(a.Todos))
	}
	if a.Count(ViewToday) != 0 {
		t.Fatalf("count includes completed: %d", a.Count(ViewToday))
	}

	s = settings.Default()
	s.StartView = "inbox"
	if err := a.UpdateSettings(ctx, s); err != nil {
		t.Fatal(err)
	}
	if a.inboxID() == "" {
		t.Fatal("no inbox project")
	}
}
func TestQuickAddUsesDefaultProject(t *testing.T) {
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
	s := a.Settings
	s.DefaultProject = work
	if err := a.UpdateSettings(ctx, s); err != nil {
		t.Fatal(err)
	}
	if err := a.OpenView(ctx, ViewToday); err != nil {
		t.Fatal(err)
	}
	id, err := a.AddTodo(ctx, "quick task", "")
	if err != nil {
		t.Fatal(err)
	}
	todo := a.Todo(id)
	if todo == nil || todo.ProjectID != work {
		t.Fatalf("todo project = %+v, want %q", todo, work)
	}
}

func TestQuickAddDefaultDueIsOneHourAhead(t *testing.T) {
	ctx := context.Background()
	a := newTestApp(t)
	if err := a.OpenView(ctx, ViewToday); err != nil {
		t.Fatal(err)
	}
	before := time.Now()
	id, err := a.AddTodo(ctx, "today task", "")
	if err != nil {
		t.Fatal(err)
	}
	after := time.Now()
	due := time.UnixMicro(a.Todo(id).DueAt)
	wantMin := defaultTodayDue(before).Add(-time.Second)
	wantMax := defaultTodayDue(after).Add(time.Second)
	if due.Before(wantMin) || due.After(wantMax) {
		t.Fatalf("today due = %s, want about one hour from now (%s..%s)", due, wantMin, wantMax)
	}
	if due.Before(before) {
		t.Fatalf("new today task is already overdue: due %s, now %s", due, before)
	}
	if err := a.OpenView(ctx, ViewUpcoming); err != nil {
		t.Fatal(err)
	}
	a.QuickDue = time.Time{}
	id, err = a.AddTodo(ctx, "tomorrow task", "")
	if err != nil {
		t.Fatal(err)
	}
	due = time.UnixMicro(a.Todo(id).DueAt)
	tomorrow := after.AddDate(0, 0, 1)
	if !sameLocalDay(due, tomorrow) || due.Hour() != 8 || due.Minute() != 0 {
		t.Fatalf("upcoming due = %s, want tomorrow 08:00", due)
	}
}

func TestDefaultTodayDueCapsAtEndOfDay(t *testing.T) {
	now := time.Date(2026, 12, 21, 15, 0, 0, 0, time.Local)
	if got := defaultTodayDue(now); !got.Equal(now.Add(time.Hour)) {
		t.Fatalf("afternoon due = %s, want %s", got, now.Add(time.Hour))
	}
	late := time.Date(2026, 12, 21, 23, 30, 0, 0, time.Local)
	got := defaultTodayDue(late)
	if !sameLocalDay(got, late) || !got.After(late) || got.After(endOfDay(late)) {
		t.Fatalf("late due = %s, want capped at end of day after %s", got, late)
	}
}

func sameLocalDay(a, b time.Time) bool {
	ay, am, ad := a.Local().Date()
	by, bm, bd := b.Local().Date()
	return ay == by && am == bm && ad == bd
}
