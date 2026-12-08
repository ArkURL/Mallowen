package app

import (
	"context"
	"testing"
)

func TestProjectManagement(t *testing.T) {
	ctx := context.Background()
	a := newTestApp(t)
	if err := a.AddProject(ctx, "Alpha"); err != nil {
		t.Fatal(err)
	}
	if err := a.AddProject(ctx, "Beta"); err != nil {
		t.Fatal(err)
	}
	var alpha, beta string
	for _, p := range a.Projects {
		switch p.Name {
		case "Alpha":
			alpha = p.ID
		case "Beta":
			beta = p.ID
		}
	}
	if err := a.SelectProject(ctx, beta); err != nil {
		t.Fatal(err)
	}
	if _, err := a.AddTodo(ctx, "Work", ""); err != nil {
		t.Fatal(err)
	}

	if err := a.RenameProject(ctx, alpha, "Alpha 2"); err != nil {
		t.Fatal(err)
	}
	if err := a.MoveProject(ctx, alpha, 1); err != nil {
		t.Fatal(err)
	}
	visible := make([]string, 0, 2)
	for _, p := range a.Projects {
		if p.Name != "Inbox" {
			visible = append(visible, p.Name)
		}
	}
	if len(visible) != 2 || visible[0] != "Beta" || visible[1] != "Alpha 2" {
		t.Fatalf("project order = %v", visible)
	}

	if err := a.DeleteProject(ctx, beta); err != nil {
		t.Fatal(err)
	}
	if a.Project(beta) != nil {
		t.Fatal("deleted project is still loaded")
	}
	var inbox string
	for _, p := range a.Projects {
		if p.Name == "Inbox" {
			inbox = p.ID
		}
	}
	found := false
	for _, todo := range a.AllTodos {
		if todo.Title == "Work" {
			found = true
			if todo.ProjectID != inbox {
				t.Fatalf("moved todo project = %q, want Inbox %q", todo.ProjectID, inbox)
			}
		}
	}
	if !found {
		t.Fatal("deleting a project lost its todo")
	}

	if err := a.DeleteProject(ctx, inbox); err == nil {
		t.Fatal("the Inbox was deleted")
	}
	if err := a.RenameProject(ctx, inbox, "X"); err == nil {
		t.Fatal("the Inbox was renamed")
	}
	if err := a.AddProject(ctx, "Inbox"); err == nil {
		t.Fatal("a reserved project name was accepted")
	}
}

func TestProjectColors(t *testing.T) {
	ctx := context.Background()
	a := newTestApp(t)
	if err := a.AddProject(ctx, "Alpha"); err != nil {
		t.Fatal(err)
	}
	var id string
	for _, p := range a.Projects {
		if p.Name == "Alpha" {
			id = p.ID
		}
	}
	if id == "" {
		t.Fatal("project missing")
	}
	if err := a.SetProjectColor(ctx, id, "#4D6F9C"); err != nil {
		t.Fatal(err)
	}
	if got := a.ProjectColor(id); got != "#4d6f9c" {
		t.Fatalf("color = %q", got)
	}
	if err := a.SetProjectColor(ctx, id, "blue"); err == nil {
		t.Fatal("an invalid color was accepted")
	}
	if err := a.DeleteProject(ctx, id); err != nil {
		t.Fatal(err)
	}
	if got := a.ProjectColor(id); got != "" {
		t.Fatalf("deleted project color = %q", got)
	}
}

func TestTagManagement(t *testing.T) {
	ctx := context.Background()
	a := newTestApp(t)
	if err := a.OpenView(ctx, ViewToday); err != nil {
		t.Fatal(err)
	}
	id, err := a.AddTodo(ctx, "Task", "")
	if err != nil {
		t.Fatal(err)
	}
	if err := a.SetTags(ctx, id, []string{"alpha", "beta"}); err != nil {
		t.Fatal(err)
	}
	if err := a.AddTag(ctx, "gamma"); err != nil {
		t.Fatal(err)
	}
	want := []string{"alpha", "beta", "gamma"}
	if got := a.Tags(); !equal(got, want) {
		t.Fatalf("tags = %v, want %v", got, want)
	}

	if err := a.RenameTag(ctx, "alpha", "omega"); err != nil {
		t.Fatal(err)
	}
	if got := a.Tags(); !equal(got, []string{"omega", "beta", "gamma"}) {
		t.Fatalf("after rename = %v", got)
	}
	todo := a.Todo(id)
	if todo == nil || todo.Tags != "omega,beta" {
		t.Fatalf("todo tags = %+v", todo)
	}

	if err := a.MoveTag(ctx, "gamma", -1); err != nil {
		t.Fatal(err)
	}
	if got := a.Tags(); !equal(got, []string{"omega", "gamma", "beta"}) {
		t.Fatalf("after move = %v", got)
	}

	if err := a.DeleteTag(ctx, "beta"); err != nil {
		t.Fatal(err)
	}
	if got := a.Tags(); !equal(got, []string{"omega", "gamma"}) {
		t.Fatalf("after delete = %v", got)
	}
	if a.TagCount("gamma") != 0 {
		t.Fatal("unused tag count is not zero")
	}
	todo = a.Todo(id)
	if todo == nil || todo.Tags != "omega" {
		t.Fatalf("todo tags after delete = %+v", todo)
	}
}

func equal(a, b []string) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}
func TestReorderProjects(t *testing.T) {
	ctx := context.Background()
	a := newTestApp(t)
	for _, name := range []string{"Alpha", "Beta", "Gamma"} {
		if err := a.AddProject(ctx, name); err != nil {
			t.Fatal(err)
		}
	}
	visible := func() []string {
		out := make([]string, 0, len(a.Projects))
		for _, p := range a.Projects {
			if p.Name != "Inbox" {
				out = append(out, p.Name)
			}
		}
		return out
	}
	if got := visible(); !equal(got, []string{"Alpha", "Beta", "Gamma"}) {
		t.Fatalf("initial order = %v", got)
	}
	if err := a.ReorderProjects(ctx, []int{2}, 0); err != nil {
		t.Fatal(err)
	}
	if got := visible(); !equal(got, []string{"Gamma", "Alpha", "Beta"}) {
		t.Fatalf("after move to start = %v", got)
	}
	if err := a.ReorderProjects(ctx, []int{0}, 3); err != nil {
		t.Fatal(err)
	}
	if got := visible(); !equal(got, []string{"Alpha", "Beta", "Gamma"}) {
		t.Fatalf("after move to end = %v", got)
	}
}
