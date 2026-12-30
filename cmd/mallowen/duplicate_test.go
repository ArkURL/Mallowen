//go:build darwin || windows || linux

package main

import (
	"testing"

	"github.com/egoist/mygo/ui"

	"github.com/arkurl/Mallowen/internal/domain"
)

func TestRowMenuDuplicateCopiesTodoAndComments(t *testing.T) {
	u := previewUI(t)
	if len(u.app.Todos) == 0 {
		t.Fatal("no visible todos")
	}
	var target domain.Todo
	foundTarget := false
	for _, todo := range u.app.Todos {
		if todo.Title == "完成设置面板的信息架构" {
			target = todo
			foundTarget = true
			break
		}
	}
	if !foundTarget {
		t.Fatal("preview todo with comment not found")
	}
	before := len(u.app.AllTodos)
	tt := ui.NewTester(u.previewView, 1340, 840)
	styleTester(tt)
	tt.Frame()
	rect, ok := tt.Find(target.Title)
	if !ok {
		t.Fatalf("row %q not found", target.Title)
	}
	tt.RightClickAt(rect.X+rect.W/2, rect.Y+rect.H/2)
	if err := tt.ChooseMenuItem("复制任务"); err != nil {
		t.Fatalf("choose duplicate: %v", err)
	}
	tt.Frame()
	if len(u.app.AllTodos) != before+1 {
		t.Fatalf("todo count = %d, want %d", len(u.app.AllTodos), before+1)
	}
	var copyID string
	for _, todo := range u.app.AllTodos {
		if todo.ID != target.ID && todo.Title == target.Title {
			copyID = todo.ID
			break
		}
	}
	if copyID == "" {
		t.Fatalf("duplicated todo not found: %v", todoTitles(u.app.AllTodos))
	}
	if u.app.SelectedTodo != copyID {
		t.Fatalf("selected = %q, want copy %q", u.app.SelectedTodo, copyID)
	}
	if len(u.app.Comments) == 0 {
		t.Fatal("duplicated todo did not copy comments")
	}
	if u.app.ReminderFor(copyID) != nil {
		t.Fatal("duplicated todo copied the reminder")
	}
	if !tt.HasText(target.Title) {
		t.Fatalf("duplicated row not rendered: %q", tt.Texts())
	}
}
