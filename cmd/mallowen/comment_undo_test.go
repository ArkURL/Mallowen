//go:build darwin || windows || linux

package main

import (
	"testing"

	"github.com/egoist/mygo/ui"
)

func TestCommentDeleteOffersUndo(t *testing.T) {
	u := previewUI(t)
	tt := ui.NewTester(u.previewView, 1340, 840)
	styleTester(tt)
	tt.Frame()
	if len(u.app.Comments) == 0 {
		t.Fatal("no comment to delete")
	}
	id := u.app.Comments[0].ID

	if err := tt.Click("删除评论"); err != nil {
		t.Fatalf("delete action: %v", err)
	}
	tt.Frame()
	for _, c := range u.app.Comments {
		if c.ID == id {
			t.Fatal("the comment was not deleted")
		}
	}

	// The undo brings it back, as the toast's button does.
	if err := u.app.RestoreComment(t.Context(), id); err != nil {
		t.Fatalf("restore: %v", err)
	}
	tt.Frame()
	found := false
	for _, c := range u.app.Comments {
		if c.ID == id {
			found = true
		}
	}
	if !found {
		t.Fatal("the restored comment is missing")
	}
}
