//go:build darwin || windows || linux

package main

import (
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"
)

func TestSearchPaletteOpensAndFinds(t *testing.T) {
	u := previewUI(t)
	tt := ui.NewTester(u.previewView, 1340, 840)
	styleTester(tt)
	tt.Frame()

	tt.Key(shortcutMod(), ui.KeyK)
	tt.Frame()
	if !u.paletteState.Open {
		t.Fatal("the search shortcut did not open the palette")
	}
	tt.Type("会议")
	tt.Frame()
	tt.Key(0, ui.KeyEnter)
	tt.Frame()
	if u.paletteState.Open {
		t.Fatal("choosing a result left the palette open")
	}
	todo := u.app.Todo(u.app.SelectedTodo)
	if todo == nil || !strings.Contains(todo.Title, "会议") {
		t.Fatalf("chosen todo = %+v", todo)
	}
	if todo.Status != 0 {
		t.Fatalf("a finished todo was offered: %+v", todo)
	}
}

func TestSearchPaletteSkipsCompleted(t *testing.T) {
	u := previewUI(t)
	tt := ui.NewTester(u.previewView, 1340, 840)
	styleTester(tt)
	tt.Frame()
	before := u.app.SelectedTodo
	tt.Key(shortcutMod(), ui.KeyK)
	tt.Frame()
	tt.Type("确认这版配色")
	tt.Frame()
	// The only match is completed, so Enter chooses nothing.
	tt.Key(0, ui.KeyEnter)
	tt.Frame()
	if u.app.SelectedTodo != before {
		t.Fatalf("the palette chose %q for a completed-only query", u.app.SelectedTodo)
	}
}

func TestCommentEditAndDelete(t *testing.T) {
	u := previewUI(t)
	tt := ui.NewTester(u.previewView, 1340, 840)
	styleTester(tt)
	tt.Frame()
	if len(u.app.Comments) == 0 {
		t.Fatal("no comment to edit")
	}
	id := u.app.Comments[0].ID

	if err := tt.Click("编辑评论"); err != nil {
		t.Fatalf("edit action: %v", err)
	}
	tt.Frame()
	if u.commentEditID != id {
		t.Fatalf("editing = %q", u.commentEditID)
	}
	tt.Type("补充：")
	tt.Frame()
	tt.Key(shortcutMod(), ui.KeyEnter)
	tt.Frame()
	if u.commentEditID != "" {
		t.Fatal("saving left the comment in edit mode")
	}
	body := ""
	for _, c := range u.app.Comments {
		if c.ID == id {
			body = c.BodyMD
		}
	}
	if !strings.Contains(body, "补充：") {
		t.Fatalf("comment body after edit = %q", body)
	}

	if err := tt.Click("删除评论"); err != nil {
		t.Fatalf("delete action: %v", err)
	}
	tt.Frame()
	for _, c := range u.app.Comments {
		if c.ID == id {
			t.Fatal("the comment was not deleted")
		}
	}
}
