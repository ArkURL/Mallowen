//go:build darwin || windows || linux

package main

import (
	"context"
	"testing"

	"github.com/egoist/mygo/ui"
)

func TestNavigationHistory(t *testing.T) {
	u := previewUI(t)
	ctx := context.Background()
	var ids []string
	for _, todo := range u.app.AllTodos {
		if todo.Status == 0 && todo.DeletedAt == 0 {
			ids = append(ids, todo.ID)
		}
	}
	if len(ids) < 3 {
		t.Fatalf("need three open todos, have %d", len(ids))
	}
	t1, t2, t3 := ids[0], ids[1], ids[2]
	if err := u.app.ClearSelection(ctx); err != nil {
		t.Fatal(err)
	}
	u.navBack, u.navForward = nil, nil

	u.openTodo(ctx, t1)
	if u.app.SelectedTodo != t1 {
		t.Fatalf("first open selected %q", u.app.SelectedTodo)
	}
	u.openTodo(ctx, t2)
	u.openTodo(ctx, t3)
	if len(u.navBack) != 2 || len(u.navForward) != 0 {
		t.Fatalf("back=%v forward=%v", u.navBack, u.navForward)
	}

	u.goBack(ctx)
	if u.app.SelectedTodo != t2 {
		t.Fatalf("after one back selected %q, want %q", u.app.SelectedTodo, t2)
	}
	u.goBack(ctx)
	if u.app.SelectedTodo != t1 {
		t.Fatalf("after two backs selected %q, want %q", u.app.SelectedTodo, t1)
	}
	if len(u.navBack) != 0 || len(u.navForward) != 2 {
		t.Fatalf("back=%v forward=%v", u.navBack, u.navForward)
	}

	u.goForward(ctx)
	if u.app.SelectedTodo != t2 {
		t.Fatalf("after one forward selected %q, want %q", u.app.SelectedTodo, t2)
	}
	u.goForward(ctx)
	if u.app.SelectedTodo != t3 {
		t.Fatalf("after two forwards selected %q, want %q", u.app.SelectedTodo, t3)
	}

	u.goBack(ctx)
	u.openTodo(ctx, t1)
	if len(u.navForward) != 0 {
		t.Fatalf("a new open kept forward history: %v", u.navForward)
	}
}

func TestRowMenu(t *testing.T) {
	u := previewUI(t)
	tt := ui.NewTester(u.previewView, 1340, 840)
	styleTester(tt)
	tt.Frame()

	title := u.app.Todos[0].Title
	rect, ok := tt.Find(title)
	if !ok {
		t.Fatalf("row %q not found", title)
	}
	tt.RightClickAt(rect.X+rect.W/2, rect.Y+rect.H/2)
	want := []string{"标记完成", "添加子任务", "复制任务", "设置提醒", "优先级", "移动到项目", "-", "删除任务"}
	got := tt.Menu()
	if len(got) != len(want) {
		t.Fatalf("menu = %v, want %v", got, want)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("menu = %v, want %v", got, want)
		}
	}
	if err := tt.ChooseMenuItem("设置提醒"); err != nil {
		t.Fatal(err)
	}
	if u.app.ReminderFor(u.app.SelectedTodo) == nil {
		// Choosing the item selects the todo first only for subtask/delete,
		// so check the todo that was right-clicked.
		if u.app.ReminderFor(u.app.Todos[0].ID) == nil {
			t.Fatal("choosing 设置提醒 did not set a reminder")
		}
	}
}
func TestDetailMoreMenu(t *testing.T) {
	u := previewUI(t)
	tt := ui.NewTester(u.previewView, 1340, 840)
	styleTester(tt)
	tt.Frame()
	if u.app.SelectedTodo == "" {
		t.Fatal("preview has no selection")
	}
	if err := tt.Click("更多"); err != nil {
		t.Fatalf("open detail menu: %v", err)
	}
	got := tt.Menu()
	want := []string{"测试提醒（5 秒）", "优先级", "移动到项目", "复制任务", "-", "删除任务"}
	if len(got) != len(want) {
		t.Fatalf("menu = %v, want %v", got, want)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("menu = %v, want %v", got, want)
		}
	}
	tt.CloseMenu()
}
func TestRowMenuMovesToProject(t *testing.T) {
	u := previewUI(t)
	tt := ui.NewTester(u.previewView, 1340, 840)
	styleTester(tt)
	tt.Frame()

	if len(u.app.Todos) == 0 {
		t.Fatal("no visible todos")
	}
	todo := u.app.Todos[0]
	var target string
	for _, p := range u.app.Projects {
		if p.ID != todo.ProjectID {
			target = p.Name
			break
		}
	}
	if target == "" {
		t.Fatal("no target project")
	}
	rect, ok := tt.Find(todo.Title)
	if !ok {
		t.Fatalf("row %q not found", todo.Title)
	}
	tt.RightClickAt(rect.X+rect.W/2, rect.Y+rect.H/2)
	id := todo.ID
	if err := tt.ChooseMenuItem("移动到项目", target); err != nil {
		t.Fatalf("move: %v", err)
	}
	moved := u.app.Todo(id)
	if moved == nil {
		t.Fatal("moved todo is missing from the view")
	}
	if got := u.app.Project(moved.ProjectID); got == nil || got.Name != target {
		t.Fatalf("project = %+v, want %q", got, target)
	}
}
func TestInlineProjectInput(t *testing.T) {
	u := previewUI(t)
	tt := ui.NewTester(u.previewView, 1340, 840)
	styleTester(tt)
	tt.Frame()
	if err := tt.Click("新建项目"); err != nil {
		t.Fatalf("click plus: %v", err)
	}
	if !u.newProjectOpen {
		t.Fatal("plus did not open the project input")
	}
	tt.Frame()
	if !tt.HasText("项目名称") {
		t.Logf("texts: %q", tt.Texts())
	}
	savePreview(t, tt, "/tmp/mallowen-clicked-project.png")
}
