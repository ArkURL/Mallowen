package app

import (
	"context"
	"testing"
	"time"
)

func projectIDByName(a *App, name string) string {
	for _, p := range a.Projects {
		if p.Name == name {
			return p.ID
		}
	}
	return ""
}

func TestArchiveProjectHidesFromActiveViews(t *testing.T) {
	ctx := context.Background()
	a := newTestApp(t)
	if err := a.AddProject(ctx, "Work"); err != nil {
		t.Fatal(err)
	}
	work := projectIDByName(a, "Work")
	if work == "" {
		t.Fatal("project missing")
	}
	todo, err := a.AddTodo(ctx, "work task", "")
	if err != nil {
		t.Fatal(err)
	}
	if err := a.SetDue(ctx, todo, time.Now()); err != nil {
		t.Fatal(err)
	}
	if err := a.OpenView(ctx, ViewToday); err != nil {
		t.Fatal(err)
	}
	if a.Todo(todo) == nil {
		t.Fatal("active project task missing from Today")
	}

	if err := a.ArchiveProject(ctx, work); err != nil {
		t.Fatal(err)
	}
	if p := a.Project(work); p == nil || p.ArchivedAt == 0 {
		t.Fatalf("project not archived: %+v", p)
	}
	if a.Todo(todo) != nil {
		t.Fatal("archived project task still visible in Today")
	}
	if n := a.Count(ViewToday); n != 0 {
		t.Fatalf("Today count = %d, want 0", n)
	}
	if got := a.ArchivedProjects(); len(got) != 1 || got[0].ID != work {
		t.Fatalf("archived projects = %+v", got)
	}

	// The archived project stays viewable when opened explicitly.
	if err := a.SelectProject(ctx, work); err != nil {
		t.Fatal(err)
	}
	if a.Todo(todo) == nil {
		t.Fatal("archived project task missing when viewing the project")
	}

	// Restoring brings its tasks back to the active views.
	if err := a.UnarchiveProject(ctx, work); err != nil {
		t.Fatal(err)
	}
	if err := a.OpenView(ctx, ViewToday); err != nil {
		t.Fatal(err)
	}
	if a.Todo(todo) == nil {
		t.Fatal("restored project task missing from Today")
	}
	if len(a.ArchivedProjects()) != 0 {
		t.Fatal("restored project still archived")
	}
}

func TestArchiveSelectedProjectSwitchesToInbox(t *testing.T) {
	ctx := context.Background()
	a := newTestApp(t)
	if err := a.AddProject(ctx, "Work"); err != nil {
		t.Fatal(err)
	}
	work := projectIDByName(a, "Work")
	if _, err := a.AddTodo(ctx, "work task", ""); err != nil {
		t.Fatal(err)
	}
	if a.View != ViewProject || a.SelectedProject != work {
		t.Fatalf("view=%s project=%s", a.View, a.SelectedProject)
	}
	if err := a.ArchiveProject(ctx, work); err != nil {
		t.Fatal(err)
	}
	if a.View != ViewInbox || a.SelectedProject == work {
		t.Fatalf("after archiving current project: view=%s project=%s", a.View, a.SelectedProject)
	}
	if a.SelectedTodo != "" {
		t.Fatal("archiving did not clear the selected todo")
	}
	if err := a.ArchiveProject(ctx, a.inboxID()); err == nil {
		t.Fatal("the Inbox was archived")
	}
}

func TestSearchSkipsArchivedProjects(t *testing.T) {
	ctx := context.Background()
	a := newTestApp(t)
	if err := a.AddProject(ctx, "Work"); err != nil {
		t.Fatal(err)
	}
	work := projectIDByName(a, "Work")
	if _, err := a.AddTodo(ctx, "archived keyword task", ""); err != nil {
		t.Fatal(err)
	}
	if err := a.ArchiveProject(ctx, work); err != nil {
		t.Fatal(err)
	}
	if err := a.Search(ctx, "archived keyword"); err != nil {
		t.Fatal(err)
	}
	if len(a.Todos) != 0 {
		t.Fatalf("search returned archived tasks: %+v", a.Todos)
	}
}
