package app

import (
	"context"
	"testing"

	"github.com/arkurl/Mallowen/internal/domain"
)

func countInboxes(a *App) int {
	n := 0
	for _, p := range a.Projects {
		if isInboxName(p.Name) {
			n++
		}
	}
	return n
}

func TestMergeInboxesKeepTodos(t *testing.T) {
	ctx := context.Background()
	a := newTestApp(t)
	winner := a.inboxID()
	if winner == "" {
		t.Fatal("no inbox")
	}
	first, err := a.AddTodo(ctx, "first inbox task", "")
	if err != nil {
		t.Fatal(err)
	}
	loser, err := a.store.CreateProject(ctx, "Inbox")
	if err != nil {
		t.Fatal(err)
	}
	second, err := a.store.CreateTodo(ctx, loser.ID, "", "second inbox task")
	if err != nil {
		t.Fatal(err)
	}
	if err := a.Reload(ctx); err != nil {
		t.Fatal(err)
	}
	if countInboxes(a) != 2 {
		t.Fatalf("inboxes before merge = %d", countInboxes(a))
	}

	if err := a.MergeInboxes(ctx); err != nil {
		t.Fatal(err)
	}
	if got := countInboxes(a); got != 1 {
		t.Fatalf("inboxes after merge = %d", got)
	}
	for _, id := range []string{first, second.ID} {
		var todo *domain.Todo
		for i := range a.AllTodos {
			if a.AllTodos[i].ID == id {
				todo = &a.AllTodos[i]
				break
			}
		}
		if todo == nil {
			t.Fatalf("todo %s disappeared", id)
		}
		if todo.ProjectID != winner {
			t.Fatalf("todo %s project = %q, want %q", id, todo.ProjectID, winner)
		}
	}
}
