package app

import (
	"context"
	"testing"
	"time"

	"github.com/arkurl/Mallowen/internal/domain"
)

func TestDuplicateTodoCopiesSubtreeFieldsAndComments(t *testing.T) {
	ctx := context.Background()
	a := newTestApp(t)
	parent, err := a.AddTodo(ctx, "Parent", "")
	if err != nil {
		t.Fatal(err)
	}
	child, err := a.AddTodo(ctx, "Child", parent)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := a.AddTodo(ctx, "Grandchild", child); err != nil {
		t.Fatal(err)
	}
	if err := a.store.UpdateTodo(ctx, parent, "note_md", "parent note"); err != nil {
		t.Fatal(err)
	}
	if err := a.SetTags(ctx, parent, []string{"work", "urgent"}); err != nil {
		t.Fatal(err)
	}
	if err := a.SetPriority(ctx, parent, 3); err != nil {
		t.Fatal(err)
	}
	due := time.Now().Add(24 * time.Hour).Truncate(time.Second)
	if err := a.SetDue(ctx, parent, due); err != nil {
		t.Fatal(err)
	}
	if err := a.SetReminder(ctx, parent, time.Now().Add(2*time.Hour)); err != nil {
		t.Fatal(err)
	}
	if err := a.AddComment(ctx, parent, "parent comment"); err != nil {
		t.Fatal(err)
	}
	if err := a.AddComment(ctx, child, "child comment"); err != nil {
		t.Fatal(err)
	}
	if err := a.SetCommentPinned(ctx, a.Comments[0].ID, true); err != nil {
		t.Fatal(err)
	}
	// Completed tasks duplicate as open tasks.
	if err := a.SetDone(ctx, parent, true); err != nil {
		t.Fatal(err)
	}

	copyID, err := a.DuplicateTodo(ctx, parent)
	if err != nil {
		t.Fatal(err)
	}
	if copyID == "" || copyID == parent {
		t.Fatalf("duplicate id = %q", copyID)
	}
	if a.SelectedTodo != copyID {
		t.Fatalf("selected = %q, want copy %q", a.SelectedTodo, copyID)
	}

	byID := make(map[string]domain.Todo, len(a.AllTodos))
	for _, todo := range a.AllTodos {
		byID[todo.ID] = todo
	}
	dup, ok := byID[copyID]
	if !ok {
		t.Fatalf("copy %q not found", copyID)
	}
	orig := byID[parent]
	if dup.Title != "Parent" || dup.NoteMD != "parent note" || dup.Tags != orig.Tags ||
		dup.Priority != 3 || dup.DueAt != due.UnixMicro() {
		t.Fatalf("copy fields = %+v", dup)
	}
	if dup.Status != 0 || dup.CompletedAt != 0 {
		t.Fatalf("copy should start open: status=%d completed_at=%d", dup.Status, dup.CompletedAt)
	}
	if dup.ParentID != orig.ParentID || dup.ProjectID != orig.ProjectID {
		t.Fatalf("copy placement = parent %q project %q", dup.ParentID, dup.ProjectID)
	}

	// The copy sits directly after the original among siblings.
	var siblings []string
	for _, todo := range a.AllTodos {
		if todo.ProjectID == orig.ProjectID && todo.ParentID == orig.ParentID {
			siblings = append(siblings, todo.ID)
		}
	}
	// AllTodos sorts by due_at, rank; both have the same due_at.
	origAt, copyAt := -1, -1
	for i, id := range siblings {
		if id == parent {
			origAt = i
		}
		if id == copyID {
			copyAt = i
		}
	}
	if origAt < 0 || copyAt != origAt+1 {
		t.Fatalf("copy not placed after original: siblings=%v orig=%d copy=%d", siblings, origAt, copyAt)
	}

	// Subtree copied recursively with copied comments.
	comments, err := a.store.ListComments(ctx, copyID)
	if err != nil {
		t.Fatal(err)
	}
	if len(comments) != 1 || comments[0].BodyMD != "parent comment" || comments[0].PinnedAt == 0 {
		t.Fatalf("copied parent comments = %+v", comments)
	}
	var copyChild, copyGrand string
	for _, todo := range a.AllTodos {
		if todo.ParentID == copyID {
			copyChild = todo.ID
			if todo.Title != "Child" {
				t.Fatalf("copied child title = %q", todo.Title)
			}
		}
		if copyChild != "" && todo.ParentID == copyChild {
			copyGrand = todo.ID
			if todo.Title != "Grandchild" {
				t.Fatalf("copied grandchild title = %q", todo.Title)
			}
		}
	}
	if copyChild == "" || copyGrand == "" {
		t.Fatalf("copied subtree incomplete: child=%q grand=%q", copyChild, copyGrand)
	}
	childComments, err := a.store.ListComments(ctx, copyChild)
	if err != nil {
		t.Fatal(err)
	}
	if len(childComments) != 1 || childComments[0].BodyMD != "child comment" {
		t.Fatalf("copied child comments = %+v", childComments)
	}

	// Reminders are not duplicated.
	if r := a.ReminderFor(copyID); r != nil {
		t.Fatalf("copy got a reminder: %+v", r)
	}
	if r := a.ReminderFor(parent); r == nil {
		t.Fatal("original reminder disappeared")
	}
	// Original comments are untouched.
	origComments, err := a.store.ListComments(ctx, parent)
	if err != nil {
		t.Fatal(err)
	}
	if len(origComments) != 1 || origComments[0].BodyMD != "parent comment" {
		t.Fatalf("original comments changed: %+v", origComments)
	}
}
