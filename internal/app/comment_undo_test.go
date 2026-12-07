package app

import (
	"context"
	"testing"
)

func TestDeleteAndRestoreComment(t *testing.T) {
	ctx := context.Background()
	a := newTestApp(t)
	if err := a.OpenView(ctx, ViewToday); err != nil {
		t.Fatal(err)
	}
	id, err := a.AddTodo(ctx, "Task", "")
	if err != nil {
		t.Fatal(err)
	}
	if err := a.AddComment(ctx, id, "a comment with words and a picture"); err != nil {
		t.Fatal(err)
	}
	if len(a.Comments) != 1 {
		t.Fatalf("comments = %d", len(a.Comments))
	}
	comment := a.Comments[0]

	if err := a.DeleteComment(ctx, comment.ID); err != nil {
		t.Fatal(err)
	}
	if len(a.Comments) != 0 {
		t.Fatalf("comments after delete = %d", len(a.Comments))
	}

	if err := a.RestoreComment(ctx, comment.ID); err != nil {
		t.Fatal(err)
	}
	if len(a.Comments) != 1 {
		t.Fatalf("comments after restore = %d", len(a.Comments))
	}
	if a.Comments[0].ID != comment.ID || a.Comments[0].BodyMD != comment.BodyMD {
		t.Fatalf("restored comment = %+v", a.Comments[0])
	}
	if a.Status != "status.comment_restored" {
		t.Fatalf("status = %q", a.Status)
	}
}
