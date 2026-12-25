package app

import (
	"context"
	"testing"
	"time"

	protocol "github.com/arkurl/mallowen-protocol"
)

func TestEmailReminderJobs(t *testing.T) {
	ctx := context.Background()
	a := newTestApp(t)
	if err := a.AddProject(ctx, "Work"); err != nil {
		t.Fatal(err)
	}
	project := a.SelectedProject
	openID, err := a.AddTodo(ctx, "Write report", "")
	if err != nil {
		t.Fatal(err)
	}
	if err := a.SetTitle(ctx, openID, "Write report"); err != nil {
		t.Fatal(err)
	}
	// Put the todo in the project and give it a note.
	if err := a.MoveToProject(ctx, openID, project); err != nil {
		t.Fatal(err)
	}
	if err := a.store.UpdateTodo(ctx, openID, "note_md", "Details"); err != nil {
		t.Fatal(err)
	}
	if err := a.Reload(ctx); err != nil {
		t.Fatal(err)
	}
	future := time.Now().Add(time.Hour)
	if err := a.SetReminder(ctx, openID, future); err != nil {
		t.Fatal(err)
	}
	doneID, err := a.AddTodo(ctx, "Done task", "")
	if err != nil {
		t.Fatal(err)
	}
	if err := a.SetReminder(ctx, doneID, future); err != nil {
		t.Fatal(err)
	}
	if err := a.SetDone(ctx, doneID, true); err != nil {
		t.Fatal(err)
	}

	generic := a.EmailReminderJobs(protocol.EmailContentGeneric)
	if len(generic) != 1 {
		t.Fatalf("generic jobs = %+v", generic)
	}
	if generic[0].TodoID != openID || generic[0].Title != "" || generic[0].Body != "" || generic[0].Project != "" {
		t.Fatalf("generic job leaked content: %+v", generic[0])
	}
	full := a.EmailReminderJobs(protocol.EmailContentFull)
	if len(full) != 1 || full[0].Title != "Write report" || full[0].Body != "Details" || full[0].Project != "Work" {
		t.Fatalf("full jobs = %+v", full)
	}
}
