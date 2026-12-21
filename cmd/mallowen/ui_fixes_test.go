//go:build darwin || windows || linux

package main

import (
	"context"
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"
)

func TestCommentAreaEmptyStateHasNoExtraText(t *testing.T) {
	ctx := context.Background()
	u := previewUI(t)
	var target string
	for _, todo := range u.app.Todos {
		if todo.ID != u.app.SelectedTodo {
			target = todo.ID
			break
		}
	}
	if target == "" {
		t.Fatal("preview has no second todo")
	}
	if err := u.app.SelectTodo(ctx, target); err != nil {
		t.Fatal(err)
	}
	tt := ui.NewTester(u.previewView, 1340, 840)
	styleTester(tt)
	tt.Frame()
	for _, text := range []string{"还没有评论", "No comments yet", "任务已添加", "Task added", "评论已添加", "Comment added", "图片已添加到评论", "Image added to comment"} {
		if tt.HasText(text) {
			t.Fatalf("comment area shows %q: %q", text, tt.Texts())
		}
	}

	if err := u.app.AddComment(ctx, target, "hello"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if tt.HasText("评论已添加") || tt.HasText("Comment added") {
		t.Fatalf("comment area shows a success message: %q", tt.Texts())
	}
	if u.app.Status != "" {
		t.Fatalf("status after adding a comment = %q", u.app.Status)
	}
	if _, err := u.app.AddTodo(ctx, "another task", ""); err != nil {
		t.Fatal(err)
	}
	if u.app.Status != "" {
		t.Fatalf("status after adding a task = %q", u.app.Status)
	}
}

func TestQuickAddEnterDoesNotCompleteSelectedTodo(t *testing.T) {
	for _, tc := range []struct {
		name string
		mods ui.Modifiers
	}{
		{"enter", 0},
		{"cmd-enter", shortcutMod()},
	} {
		t.Run(tc.name, func(t *testing.T) {
			u := previewUI(t)
			tt := ui.NewTester(u.previewView, 1340, 840)
			styleTester(tt)
			tt.Frame()
			selected := u.app.SelectedTodo
			before := len(u.app.AllTodos)

			hint, ok := tt.Find("Enter")
			if !ok {
				t.Fatal("quick add hint not found")
			}
			tt.ClickAt(hint.X-150, hint.Y+hint.H/2)
			tt.Frame()
			tt.Type("quick add task")
			tt.Key(tc.mods, ui.KeyEnter)
			tt.Frame()

			if got := u.app.Todo(selected); got == nil || got.Status != 0 {
				t.Fatalf("selected todo after %s = %+v", tc.name, got)
			}
			if len(u.app.AllTodos) != before+1 {
				t.Fatalf("todos after %s = %d, want %d", tc.name, len(u.app.AllTodos), before+1)
			}
			if u.app.Status != "" {
				t.Fatalf("status after %s = %q", tc.name, u.app.Status)
			}
		})
	}
}

func TestTitleEditEnterSavesWithoutCompleting(t *testing.T) {
	for _, tc := range []struct {
		name string
		mods ui.Modifiers
	}{
		{"enter", 0},
		{"cmd-enter", shortcutMod()},
	} {
		t.Run(tc.name, func(t *testing.T) {
			u := previewUI(t)
			tt := ui.NewTester(u.previewView, 1340, 840)
			styleTester(tt)
			tt.Frame()
			selected := u.app.SelectedTodo
			original := u.app.Todo(selected).Title

			header, ok := tt.Find("任务详情")
			if !ok {
				t.Fatal("detail header not found")
			}
			tt.ClickAt(header.X+150, header.Y+40)
			tt.Frame()
			tt.Type("x")
			tt.Key(tc.mods, ui.KeyEnter)
			tt.Frame()

			got := u.app.Todo(selected)
			if got == nil || got.Status != 0 {
				t.Fatalf("selected todo after %s = %+v", tc.name, got)
			}
			if strings.Contains(got.Title, "\n") {
				t.Fatalf("title has a newline: %q", got.Title)
			}
			if got.Title == original {
				t.Fatalf("title was not saved after %s: %q", tc.name, got.Title)
			}
		})
	}
}

func TestLongTitleStaysWithinPanels(t *testing.T) {
	ctx := context.Background()
	u := previewUI(t)
	long := strings.Repeat("非常长的任务标题", 8)
	id, err := u.app.AddTodo(ctx, long, "")
	if err != nil {
		t.Fatal(err)
	}
	u.app.SelectedTodo = id
	tt := ui.NewTester(u.previewView, 1340, 840)
	styleTester(tt)
	tt.Frame()

	rect, ok := tt.Find(long)
	if !ok {
		t.Fatal("long title not found in the list")
	}
	if rect.X+rect.W > 1340-360 {
		t.Fatalf("long title overflows into the detail panel: %+v", rect)
	}
	if u.draftTitle != long {
		t.Fatalf("detail title = %q", u.draftTitle)
	}
}
