package app

import (
	"context"
	"testing"

	"github.com/arkurl/Mallowen/internal/domain"
)

func TestTagsSaveAndSearch(t *testing.T) {
	ctx := context.Background()
	a := newTestApp(t)
	id, err := a.AddTodo(ctx, "Alpha", "")
	if err != nil {
		t.Fatal(err)
	}
	if err := a.SetTags(ctx, id, []string{"设计", "后端", "设计"}); err != nil {
		t.Fatal(err)
	}
	todo := a.Todo(id)
	if todo == nil {
		t.Fatal("todo missing")
	}
	tags := domain.SplitTags(todo.Tags)
	if len(tags) != 2 || tags[0] != "设计" || tags[1] != "后端" {
		t.Fatalf("tags = %v", tags)
	}
	if err := a.Search(ctx, "后端"); err != nil {
		t.Fatal(err)
	}
	if len(a.Todos) != 1 || a.Todos[0].ID != id {
		t.Fatalf("search by tag = %+v", a.Todos)
	}
}
