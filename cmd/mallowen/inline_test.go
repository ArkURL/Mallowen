//go:build darwin || windows || linux

package main

import (
	"context"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"github.com/arkurl/Mallowen/internal/app"
)

func TestInlineInputsCancelOnEscape(t *testing.T) {
	u := previewUI(t)
	tt := ui.NewTester(u.previewView, 1340, 840)
	styleTester(tt)
	tt.Frame()

	if err := tt.Click("新建项目"); err != nil {
		t.Fatalf("open project input: %v", err)
	}
	tt.Frame()
	if !u.newProjectOpen {
		t.Fatal("project input did not open")
	}
	tt.Key(0, ui.KeyEscape)
	tt.Frame()
	if u.newProjectOpen || u.newProject != "" {
		t.Fatal("Esc did not cancel the project input")
	}

	if err := tt.Click("添加标签"); err != nil {
		t.Fatalf("open tag menu: %v", err)
	}
	tt.Frame()
	if err := tt.ChooseMenuItem("新建标签…"); err != nil {
		t.Fatalf("new tag item: %v", err)
	}
	tt.Frame()
	if !u.tagOpen {
		t.Fatal("tag input did not open")
	}
	tt.Key(0, ui.KeyEscape)
	tt.Frame()
	if u.tagOpen || u.tagDraft != "" {
		t.Fatal("Esc did not cancel the tag input")
	}

	if err := tt.Click("添加子任务"); err != nil {
		t.Fatalf("open subtask input: %v", err)
	}
	tt.Frame()
	if !u.subtaskOpen {
		t.Fatal("subtask input did not open")
	}
	tt.Key(0, ui.KeyEscape)
	tt.Frame()
	if u.subtaskOpen || u.newChild != "" {
		t.Fatal("Esc did not cancel the subtask input")
	}
}

func TestSubtaskComposerKeepsParent(t *testing.T) {
	u := previewUI(t)
	tt := ui.NewTester(u.previewView, 1340, 840)
	styleTester(tt)
	tt.Frame()

	parent := u.app.SelectedTodo
	if parent == "" {
		t.Fatal("preview has no selection")
	}
	if err := tt.Click("添加子任务"); err != nil {
		t.Fatalf("open subtask input: %v", err)
	}
	tt.Frame()
	tt.Type("子任务 A")
	tt.Key(0, ui.KeyEnter)
	tt.Frame()

	if u.app.SelectedTodo != parent {
		t.Fatalf("adding a subtask moved selection to %q", u.app.SelectedTodo)
	}
	if !u.subtaskOpen {
		t.Fatal("composer closed after adding a subtask")
	}
	found := false
	for _, todo := range u.app.AllTodos {
		if todo.ParentID == parent && todo.Title == "子任务 A" {
			found = true
		}
	}
	if !found {
		t.Fatal("subtask was not created")
	}
}
func TestCompletedViewSettingAndFilters(t *testing.T) {
	u := previewUI(t)
	tt := ui.NewTester(u.previewView, 1340, 840)
	styleTester(tt)
	tt.Frame()
	if tt.HasText("已完成") {
		t.Fatal("Completed view shows without the setting")
	}
	u.app.Settings.ShowCompletedView = true
	tt.Frame()
	if !tt.HasText("已完成") {
		t.Fatal("Completed view is missing after enabling it")
	}

	if err := u.app.OpenView(context.Background(), app.ViewCompleted); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	now := time.Now()
	u.completedRange = 1
	for _, todo := range u.completedFiltered() {
		if todo.CompletedAt == 0 || !sameDay(time.UnixMicro(todo.CompletedAt), now) {
			t.Fatalf("today filter kept %+v", todo)
		}
	}

	u.completedRange = 0
	u.completedProject = u.app.Projects[len(u.app.Projects)-1].ID
	for _, todo := range u.completedFiltered() {
		if todo.ProjectID != u.completedProject {
			t.Fatalf("project filter kept %+v", todo)
		}
	}
}
func TestShortcutRebinding(t *testing.T) {
	u := previewUI(t)
	u.settingsSection = "shortcuts"
	st := ui.NewTester(u.settingsView, 980, 700)
	styleTester(st)
	st.Frame()
	if err := st.Click("快速添加任务"); err != nil {
		t.Fatalf("start recording: %v", err)
	}
	st.Frame()
	if u.recordingShortcut != "add" {
		t.Fatalf("recording = %q", u.recordingShortcut)
	}
	st.Key(0, ui.KeyJ)
	st.Frame()
	if u.recordingShortcut == "" {
		t.Fatal("a key without a modifier stopped the recorder")
	}
	if u.shortcutPending != "" {
		t.Fatalf("plain key was recorded: %q", u.shortcutPending)
	}
	st.KeyRepeat(ui.Cmd, ui.KeyJ)
	st.Frame()
	st.KeyUp(ui.KeyJ)
	if u.recordingShortcut != "add" {
		t.Fatal("the recorder ended before the user confirmed it")
	}
	if u.shortcutPending != "cmd+j" {
		t.Fatalf("pending = %q", u.shortcutPending)
	}
	if got := u.app.Settings.Shortcuts["add"]; got != "cmd+n" {
		t.Fatalf("binding changed before confirmation: %q", got)
	}
	if err := st.Click("完成"); err != nil {
		t.Fatalf("confirm: %v", err)
	}
	st.Frame()
	if got := u.app.Settings.Shortcuts["add"]; got != "cmd+j" {
		t.Fatalf("binding = %q", got)
	}
	if u.recordingShortcut != "" || u.shortcutPending != "" {
		t.Fatalf("recorder = %q pending = %q", u.recordingShortcut, u.shortcutPending)
	}

	if err := st.Click("快速添加任务"); err != nil {
		t.Fatalf("start recording again: %v", err)
	}
	st.Frame()
	st.KeyRepeat(ui.Cmd, ui.KeyK)
	st.Frame()
	st.KeyUp(ui.KeyK)
	if u.shortcutPending != "cmd+k" {
		t.Fatalf("pending before Escape = %q", u.shortcutPending)
	}
	st.Key(0, ui.KeyEscape)
	st.Frame()
	if u.recordingShortcut != "" || u.shortcutPending != "" {
		t.Fatalf("Escape left recorder = %q pending = %q", u.recordingShortcut, u.shortcutPending)
	}
	if got := u.app.Settings.Shortcuts["add"]; got != "cmd+j" {
		t.Fatalf("Escape changed the binding to %q", got)
	}

	if err := st.Click("恢复默认"); err != nil {
		t.Fatalf("reset: %v", err)
	}
	st.Frame()
	if got := u.app.Settings.Shortcuts["add"]; got != "cmd+n" {
		t.Fatalf("reset binding = %q", got)
	}
}
func TestSwipeDeleteAction(t *testing.T) {
	u := previewUI(t)
	u.app.Settings.ConfirmDelete = false
	tt := ui.NewTester(u.previewView, 1340, 840)
	styleTester(tt)
	tt.Frame()
	if len(u.app.Todos) == 0 {
		t.Fatal("no todos")
	}
	before := len(u.app.Todos)
	id := u.app.Todos[0].ID
	u.deleteFromSwipe(id)
	if got := len(u.app.Todos); got != before-1 {
		t.Fatalf("todos = %d, want %d", got, before-1)
	}
}
func TestTagPickerReusesExistingTag(t *testing.T) {
	u := previewUI(t)
	tt := ui.NewTester(u.previewView, 1340, 840)
	styleTester(tt)
	tt.Frame()
	if err := tt.Click("添加标签"); err != nil {
		t.Fatalf("open tag menu: %v", err)
	}
	tt.Frame()
	if err := tt.ChooseMenuItem("设置"); err != nil {
		t.Fatalf("choose tag: %v", err)
	}
	tt.Frame()
	todo := u.app.Todo(u.app.SelectedTodo)
	if todo == nil {
		t.Fatal("selection lost")
	}
	found := false
	for _, tag := range strings.Split(todo.Tags, ",") {
		if tag == "设置" {
			found = true
		}
	}
	if !found {
		t.Fatalf("tags = %q, want 设置", todo.Tags)
	}
}
func TestManageViewRenders(t *testing.T) {
	u := previewUI(t)
	tt := ui.NewTester(u.manageView, 640, 700)
	styleTester(tt)
	if !tt.HasText("管理") || !tt.HasText("产品发布") {
		t.Fatalf("manage project view: %q", tt.Texts())
	}
	u.manageTab = 1
	tt.Frame()
	if !tt.HasText("设计") {
		t.Fatalf("manage tag view: %q", tt.Texts())
	}
}
func TestProjectDragReorder(t *testing.T) {
	u := previewUI(t)
	tt := ui.NewTester(u.previewView, 1340, 840)
	styleTester(tt)
	tt.Frame()
	first, ok := tt.Find("产品发布")
	if !ok {
		t.Fatal("first project not found")
	}
	second, ok := tt.Find("个人")
	if !ok {
		t.Fatal("second project not found")
	}
	x := second.X + second.W/2
	y := second.Y + second.H/2
	tt.Move(x, y)
	tt.Press(x, y)
	time.Sleep(20 * time.Millisecond)
	tt.Move(x, y-6)
	time.Sleep(20 * time.Millisecond)
	tt.Move(x, first.Y+3)
	time.Sleep(20 * time.Millisecond)
	tt.Release(x, first.Y+3)
	tt.Frame()

	names := make([]string, 0)
	for _, p := range u.app.Projects {
		if p.Name != "Inbox" {
			names = append(names, p.Name)
		}
	}
	if len(names) < 2 || names[0] != "个人" {
		t.Fatalf("order after drag = %v", names)
	}
}
func TestProjectDragAutoScroll(t *testing.T) {
	u := previewUI(t)
	ctx := context.Background()
	for i := 0; i < 24; i++ {
		if err := u.app.AddProject(ctx, fmt.Sprintf("P%02d", i)); err != nil {
			t.Fatal(err)
		}
	}
	tt := ui.NewTester(u.previewView, 1340, 840)
	styleTester(tt)
	tt.Frame()
	first, ok := tt.Find("产品发布")
	if !ok {
		t.Fatal("first project not found")
	}
	x := first.X + first.W/2
	y := first.Y + first.H/2
	tt.Move(x, y)
	tt.Press(x, y)
	time.Sleep(20 * time.Millisecond)
	tt.Move(x, y+8)
	// Hold past the list's bottom; it should scroll to reveal the end.
	tt.Move(x, 730)
	for i := 0; i < 12; i++ {
		time.Sleep(25 * time.Millisecond)
		tt.Frame()
	}
	tail, ok := tt.Find("P23")
	if !ok || tail.Y > 710 {
		t.Fatalf("auto-scroll did not reveal the end: %+v", tail)
	}
	tt.Release(x, 730)
	tt.Frame()
}
