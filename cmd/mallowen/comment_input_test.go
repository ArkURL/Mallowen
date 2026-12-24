//go:build darwin || windows || linux

package main

import (
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"
)

func TestDeleteShortcutInCommentEditorsDeletesText(t *testing.T) {
	u := previewUI(t)
	u.syncDrafts()
	tt := openCommentEditor(t, u)
	tt.Type("hello world")
	tt.Frame()
	tt.Key(shortcutMod(), ui.KeyBackspace)
	tt.Frame()
	if got := u.doc.Text().Markdown(); got != "" {
		t.Fatalf("Cmd+Backspace left %q, want the line deleted", got)
	}
	if u.confirmDelete {
		t.Fatal("Cmd+Backspace in the comment box asked to delete the todo")
	}
	if u.locateTodo(u.app.SelectedTodo) == nil {
		t.Fatal("Cmd+Backspace in the comment box deleted the todo")
	}

	if err := tt.Click(u.t("app.edit_comment")); err != nil {
		t.Fatalf("start comment edit: %v", err)
	}
	tt.Frame()
	if u.commentEditID == "" {
		t.Fatal("comment editor did not open")
	}
	before := u.commentEditDoc.Text().Markdown()
	tt.Key(shortcutMod(), ui.KeyBackspace)
	tt.Frame()
	if after := u.commentEditDoc.Text().Markdown(); after == before {
		t.Fatalf("Cmd+Backspace did not edit the comment text: %q", after)
	}
	if u.confirmDelete {
		t.Fatal("Cmd+Backspace in the comment editor asked to delete the todo")
	}
	if u.locateTodo(u.app.SelectedTodo) == nil {
		t.Fatal("Cmd+Backspace in the comment editor deleted the todo")
	}
}

func TestEscapeInCommentInputFocusesTodo(t *testing.T) {
	u := previewUI(t)
	u.syncDrafts()
	tt := openCommentEditor(t, u)
	tt.Type("draft stays")
	tt.Frame()
	tt.Key(0, ui.KeyEscape)
	tt.Frame()
	todo := u.app.Todo(u.app.SelectedTodo)
	if todo == nil || !tt.Focused(todo.Title) {
		t.Fatalf("Esc in the comment box did not focus the todo: %q", tt.Texts())
	}
	if !strings.Contains(u.doc.Text().Markdown(), "draft stays") {
		t.Fatal("Esc discarded the comment draft")
	}
	before := u.app.SelectedTodo
	tt.Key(0, ui.KeyDown)
	tt.Frame()
	if u.app.SelectedTodo == before {
		t.Fatal("keyboard focus did not return to the todo list after Esc")
	}

	// The comment editor's Esc cancels the edit and also focuses the todo.
	u2 := previewUI(t)
	u2.syncDrafts()
	tt2 := ui.NewTester(u2.previewView, 1340, 840)
	styleTester(tt2)
	tt2.Frame()
	if err := tt2.Click(u2.t("app.edit_comment")); err != nil {
		t.Fatalf("start comment edit: %v", err)
	}
	tt2.Frame()
	tt2.Key(0, ui.KeyEscape)
	tt2.Frame()
	if u2.commentEditID != "" {
		t.Fatal("Esc did not cancel the comment edit")
	}
	todo2 := u2.app.Todo(u2.app.SelectedTodo)
	if todo2 == nil || !tt2.Focused(todo2.Title) {
		t.Fatalf("Esc in the comment editor did not focus the todo: %q", tt2.Texts())
	}
}
