package app

import (
	"context"
	"path/filepath"
	"testing"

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
