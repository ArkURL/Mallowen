package app

import (
	"context"
	"path/filepath"
	"testing"

	"github.com/arkurl/Mallowen/internal/domain"
	"github.com/arkurl/Mallowen/internal/store/sqlite"
)

func TestTagColors(t *testing.T) {
	ctx := context.Background()
	a := newTestApp(t)
	for _, tag := range []string{"alpha", "beta"} {
		if err := a.AddTag(ctx, tag); err != nil {
			t.Fatal(err)
		}
	}

	if err := a.SetTagColor(ctx, "alpha", "#3D6D9E"); err != nil {
		t.Fatal(err)
	}
	if got := a.TagColor("alpha"); got != "#3d6d9e" {
		t.Fatalf("color = %q", got)
	}
	if err := a.SetTagColor(ctx, "alpha", "blue"); err == nil {
		t.Fatal("an invalid color was accepted")
	}

	if err := a.RenameTag(ctx, "alpha", "omega"); err != nil {
		t.Fatal(err)
	}
	if got := a.TagColor("omega"); got != "#3d6d9e" {
		t.Fatalf("color after rename = %q", got)
	}
	if got := a.TagColor("alpha"); got != "" {
		t.Fatalf("old tag color = %q", got)
	}

	if err := a.SetTagColor(ctx, "beta", "#B0792380"); err != nil {
		t.Fatal(err)
	}
	if err := a.RenameTag(ctx, "omega", "beta"); err != nil {
		t.Fatal(err)
	}
	if got := a.TagColor("beta"); got != "#b0792380" {
		t.Fatalf("merged color = %q", got)
	}

	if err := a.DeleteTag(ctx, "beta"); err != nil {
		t.Fatal(err)
	}
	if got := a.TagColor("beta"); got != "" {
		t.Fatalf("deleted tag color = %q", got)
	}
}

func TestTagColorsPersist(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "test.db")
	st, err := sqlite.Open(ctx, path)
	if err != nil {
		t.Fatal(err)
	}
	a, err := New(ctx, st, nil)
	if err != nil {
		t.Fatal(err)
	}
	if err := a.AddTag(ctx, "alpha"); err != nil {
		t.Fatal(err)
	}
	if err := a.SetTagColor(ctx, "alpha", "#3d6d9e"); err != nil {
		t.Fatal(err)
	}
	if err := st.Close(); err != nil {
		t.Fatal(err)
	}

	st, err = sqlite.Open(ctx, path)
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	b, err := New(ctx, st, nil)
	if err != nil {
		t.Fatal(err)
	}
	if got := b.TagColor("alpha"); got != "#3d6d9e" {
		t.Fatalf("color after reopen = %q", got)
	}
}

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
