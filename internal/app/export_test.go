package app

import (
	"context"
	"encoding/json"
	"path/filepath"
	"strings"
	"testing"

	"github.com/arkurl/Mallowen/internal/store/sqlite"
)

func newTestApp(t *testing.T) *App {
	t.Helper()
	ctx := context.Background()
	st, err := sqlite.Open(ctx, filepath.Join(t.TempDir(), "test.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })
	a, err := New(ctx, st, nil)
	if err != nil {
		t.Fatal(err)
	}
	return a
}

func TestSearchAcrossFields(t *testing.T) {
	ctx := context.Background()
	a := newTestApp(t)

	id, err := a.AddTodo(ctx, "Write design notes", "")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := a.AddTodo(ctx, "Buy milk", ""); err != nil {
		t.Fatal(err)
	}
	if err := a.AddComment(ctx, id, "mention the **sync** engine"); err != nil {
		t.Fatal(err)
	}

	if err := a.Search(ctx, "design"); err != nil {
		t.Fatal(err)
	}
	if a.View != ViewSearch || len(a.Todos) != 1 || a.Todos[0].ID != id {
		t.Fatalf("title search: view=%q todos=%+v", a.View, a.Todos)
	}

	if err := a.Search(ctx, "sync"); err != nil {
		t.Fatal(err)
	}
	if len(a.Todos) != 1 || a.Todos[0].ID != id {
		t.Fatalf("comment search: %+v", a.Todos)
	}

	if err := a.Search(ctx, "nothing-here"); err != nil {
		t.Fatal(err)
	}
	if len(a.Todos) != 0 {
		t.Fatalf("unexpected matches: %+v", a.Todos)
	}

	if err := a.Search(ctx, ""); err != nil {
		t.Fatal(err)
	}
	if a.View != ViewToday {
		t.Fatalf("empty query returned to %q", a.View)
	}
}

func TestExportJSONAndMarkdown(t *testing.T) {
	ctx := context.Background()
	a := newTestApp(t)

	parent, err := a.AddTodo(ctx, "Parent task", "")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := a.AddTodo(ctx, "Child task", parent); err != nil {
		t.Fatal(err)
	}
	if err := a.AddComment(ctx, parent, "a comment"); err != nil {
		t.Fatal(err)
	}

	raw, err := a.ExportJSON(ctx)
	if err != nil {
		t.Fatal(err)
	}
	var file exportFile
	if err := json.Unmarshal(raw, &file); err != nil {
		t.Fatalf("invalid JSON: %v", err)
	}
	if file.Version != ExportVersion || len(file.Todos) != 2 || len(file.Comments) != 1 {
		t.Fatalf("export = %+v", file)
	}

	md, err := a.ExportMarkdown(ctx)
	if err != nil {
		t.Fatal(err)
	}
	text := string(md)
	for _, want := range []string{"# Mallowen", "Parent task", "Child task", "> a comment"} {
		if !strings.Contains(text, want) {
			t.Fatalf("markdown missing %q:\n%s", want, text)
		}
	}
}

func TestBackup(t *testing.T) {
	ctx := context.Background()
	a := newTestApp(t)
	if _, err := a.AddTodo(ctx, "backup me", ""); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(t.TempDir(), "backup.db")
	if err := a.Backup(ctx, path); err != nil {
		t.Fatal(err)
	}
	st, err := sqlite.Open(ctx, path)
	if err != nil {
		t.Fatalf("backup is not a database: %v", err)
	}
	defer st.Close()
	todos, err := st.ListAllTodos(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if len(todos) != 1 || todos[0].Title != "backup me" {
		t.Fatalf("backup todos = %+v", todos)
	}
}
