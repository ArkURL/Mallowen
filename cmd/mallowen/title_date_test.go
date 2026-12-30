//go:build darwin || windows || linux

package main

import (
	"context"
	"fmt"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"github.com/arkurl/Mallowen/internal/domain"
	"github.com/arkurl/Mallowen/internal/i18n"
)

func titleDateAt(y int, m time.Month, d, h, min, sec int) time.Time {
	return time.Date(y, m, d, h, min, sec, 0, time.Local)
}

func TestParseTitleDue(t *testing.T) {
	now := titleDateAt(2026, 12, 22, 10, 0, 0) // Tuesday
	cases := []struct {
		title string
		want  time.Time
		ok    bool
	}{
		{"12月28日 买礼物", titleDateAt(2026, 12, 28, 23, 59, 59), true},
		{"12月28日 下午3点 开会", titleDateAt(2026, 12, 28, 15, 0, 0), true},
		{"12月28号下午3点半", titleDateAt(2026, 12, 28, 15, 30, 0), true},
		{"12月28日 15:30", titleDateAt(2026, 12, 28, 15, 30, 0), true},
		{"明天上午9点", titleDateAt(2026, 12, 23, 9, 0, 0), true},
		{"今天 15:30", titleDateAt(2026, 12, 22, 15, 30, 0), true},
		{"后天", titleDateAt(2026, 12, 24, 23, 59, 59), true},
		{"下周一 交报告", titleDateAt(2026, 12, 28, 23, 59, 59), true},
		{"2026年12月28日 3点", titleDateAt(2026, 12, 28, 3, 0, 0), true},
		{"2027-01-05", titleDateAt(2027, 1, 5, 23, 59, 59), true},
		{"1月5日", titleDateAt(2027, 1, 5, 23, 59, 59), true},
		{"12/28 下午3点", titleDateAt(2026, 12, 28, 15, 0, 0), true},
		{"Dec 28 3pm", titleDateAt(2026, 12, 28, 15, 0, 0), true},
		{"tomorrow 9:30", titleDateAt(2026, 12, 23, 9, 30, 0), true},
		{"28 Dec 2026", titleDateAt(2026, 12, 28, 23, 59, 59), true},
		{"下午3点", titleDateAt(2026, 12, 22, 15, 0, 0), true},
		{"没有日期", time.Time{}, false},
		{"一点建议", time.Time{}, false},
	}
	for _, tc := range cases {
		got, ok := parseTitleDue(tc.title, now)
		if ok != tc.ok {
			t.Errorf("%q: ok = %v, want %v", tc.title, ok, tc.ok)
			continue
		}
		if ok && !got.Equal(tc.want) {
			t.Errorf("%q: got %s, want %s", tc.title, got, tc.want)
		}
	}

	later := titleDateAt(2026, 12, 22, 16, 0, 0)
	got, ok := parseTitleDue("下午3点", later)
	if !ok || !got.Equal(titleDateAt(2026, 12, 23, 15, 0, 0)) {
		t.Fatalf("past time-only = %s, %v; want tomorrow 15:00", got, ok)
	}
}

func TestQuickAddParsesTitleDate(t *testing.T) {
	u := previewUI(t)
	tt := ui.NewTester(u.previewView, 1340, 840)
	styleTester(tt)
	tt.Frame()
	hint, ok := tt.Find("Enter")
	if !ok {
		t.Fatal("quick add hint not found")
	}
	tt.ClickAt(hint.X-100, hint.Y+hint.H/2)
	tt.Frame()
	title := "12月28日 下午3点 买礼物"
	tt.Type(title)
	tt.Key(0, ui.KeyEnter)
	tt.Frame()

	var found *domain.Todo
	for i := range u.app.AllTodos {
		if u.app.AllTodos[i].Title == "买礼物" {
			found = &u.app.AllTodos[i]
			break
		}
	}
	if found == nil {
		t.Fatalf("stripped todo was not added: %v", todoTitles(u.app.AllTodos))
	}
	want, ok := parseTitleDue(title, time.Now())
	if !ok {
		t.Fatal("fixture title has no date")
	}
	if found.DueAt != want.UnixMicro() {
		t.Fatalf("due = %s, want %s", time.UnixMicro(found.DueAt), want)
	}
}

func TestQuickAddTitleDateRespectsSetting(t *testing.T) {
	u := previewUI(t)
	u.app.Settings.ParseTitleDates = false
	tt := ui.NewTester(u.previewView, 1340, 840)
	styleTester(tt)
	tt.Frame()
	hint, ok := tt.Find("Enter")
	if !ok {
		t.Fatal("quick add hint not found")
	}
	tt.ClickAt(hint.X-100, hint.Y+hint.H/2)
	tt.Frame()
	title := "12月29日 不解析"
	tt.Type(title)
	tt.Key(0, ui.KeyEnter)
	tt.Frame()

	var found *domain.Todo
	for i := range u.app.AllTodos {
		if u.app.AllTodos[i].Title == title {
			found = &u.app.AllTodos[i]
			break
		}
	}
	if found == nil {
		t.Fatalf("todo %q was not added", title)
	}
	want, _ := parseTitleDue(title, time.Now())
	if found.DueAt == want.UnixMicro() {
		t.Fatal("date was parsed while the setting is off")
	}
}

func TestTitleEditParsesDate(t *testing.T) {
	u := previewUI(t)
	ctx := context.Background()
	if len(u.app.AllTodos) == 0 {
		t.Fatal("preview has no todo")
	}
	id := u.app.AllTodos[0].ID

	day := time.Now().AddDate(0, 0, 10)
	next := day.AddDate(0, 0, 1)
	dateText := func(t time.Time) string { return fmt.Sprintf("%d月%d日", t.Month(), t.Day()) }
	u.saveTitleNow(id, dateText(day)+" 写报告")
	todo := u.locateTodo(id)
	want := titleDateAt(day.Year(), day.Month(), day.Day(), 23, 59, 59)
	if todo == nil || todo.DueAt != want.UnixMicro() {
		t.Fatalf("due after title edit = %+v, want %s", todo, want)
	}
	if todo.Title != "写报告" {
		t.Fatalf("title = %q, want date stripped", todo.Title)
	}

	manual := want.AddDate(0, 0, 2).Add(10 * time.Hour)
	if err := u.app.SetDue(ctx, id, manual); err != nil {
		t.Fatal(err)
	}
	u.saveTitleNow(id, dateText(day)+" 写报告（改）")
	todo = u.locateTodo(id)
	if todo == nil || todo.DueAt != manual.UnixMicro() {
		t.Fatalf("manual due overwritten by unchanged title date: %+v", todo)
	}

	u.saveTitleNow(id, dateText(next)+" 写报告（改）")
	todo = u.locateTodo(id)
	want = titleDateAt(next.Year(), next.Month(), next.Day(), 23, 59, 59)
	if todo == nil || todo.DueAt != want.UnixMicro() {
		t.Fatalf("due after changing title date = %+v, want %s", todo, want)
	}
}

func TestSettingsShowsParseTitleDates(t *testing.T) {
	u := previewUI(t)
	u.settingsSection = "behavior"
	st := ui.NewTester(u.settingsView, 980, 700)
	styleTester(st)
	st.Frame()
	if !st.HasText(u.t("settings.parse_title_dates")) {
		t.Fatalf("parse title dates setting missing: %q", st.Texts())
	}
	u.app.Language = i18n.EN
	st.Frame()
	if !st.HasText("Parse dates from titles") {
		t.Fatalf("English parse title dates setting missing: %q", st.Texts())
	}
	u.app.Language = i18n.ZH
}

func TestQuickAddBackspaceCancelsTitleDate(t *testing.T) {
	u := previewUI(t)
	tt := ui.NewTester(u.previewView, 1340, 840)
	styleTester(tt)
	tt.Frame()
	tt.Key(shortcutMod(), ui.KeyN)
	tt.Frame()
	title := "12月29日"
	tt.Type(title)
	tt.Frame()
	if _, _, ok := u.titleDateSpan(u.quickAdd.title, u.quickAdd.dateOffText); !ok {
		t.Fatal("date was not recognized before cancelling")
	}
	tt.Key(0, ui.KeyBackspace)
	tt.Frame()
	if !u.quickAdd.open {
		t.Fatal("Backspace closed the dialog")
	}
	if u.quickAdd.title != title {
		t.Fatalf("Backspace changed the title: %q", u.quickAdd.title)
	}
	if _, _, ok := u.titleDateSpan(u.quickAdd.title, u.quickAdd.dateOffText); ok {
		t.Fatal("Backspace did not cancel date recognition")
	}
	tt.Key(0, ui.KeyEnter)
	tt.Frame()
	var found *domain.Todo
	for i := range u.app.AllTodos {
		if u.app.AllTodos[i].Title == title {
			found = &u.app.AllTodos[i]
			break
		}
	}
	if found == nil {
		t.Fatalf("todo %q was not added", title)
	}
	if want, ok := parseTitleDue(title, time.Now()); ok && found.DueAt == want.UnixMicro() {
		t.Fatalf("cancelled title date still set due: %s", time.UnixMicro(found.DueAt))
	}
}

func TestInlineAddBackspaceCancelsTitleDate(t *testing.T) {
	u := previewUI(t)
	tt := ui.NewTester(u.previewView, 1340, 840)
	styleTester(tt)
	tt.Frame()
	hint, ok := tt.Find("Enter")
	if !ok {
		t.Fatal("inline add hint not found")
	}
	tt.ClickAt(hint.X-100, hint.Y+hint.H/2)
	tt.Frame()
	title := "12月30日"
	tt.Type(title)
	tt.Frame()
	tt.Key(0, ui.KeyBackspace)
	tt.Frame()
	if u.newTodo != title {
		t.Fatalf("Backspace changed the input instead of cancelling the date: %q", u.newTodo)
	}
	if _, _, ok := u.titleDateSpan(u.newTodo, u.newTodoDateOffText); ok {
		t.Fatal("Backspace did not cancel date recognition")
	}
	tt.Key(0, ui.KeyEnter)
	tt.Frame()
	var found *domain.Todo
	for i := range u.app.AllTodos {
		if u.app.AllTodos[i].Title == title {
			found = &u.app.AllTodos[i]
			break
		}
	}
	if found == nil {
		t.Fatalf("todo %q was not added", title)
	}
	if want, ok := parseTitleDue(title, time.Now()); ok && found.DueAt == want.UnixMicro() {
		t.Fatalf("cancelled title date still set due: %s", time.UnixMicro(found.DueAt))
	}
}

func TestTitleDueSpan(t *testing.T) {
	now := titleDateAt(2026, 12, 22, 10, 0, 0)
	cases := []struct {
		title      string
		start, end int
	}{
		{"12月28日 下午3点 开会", 0, 11},
		{"开会 明天 上午9点", 3, 10},
		{"no date here", 0, 0},
	}
	for _, tc := range cases {
		start, end, _, ok := titleDueSpan(tc.title, now)
		if tc.start == 0 && tc.end == 0 {
			if ok {
				t.Errorf("%q: unexpected span %d-%d", tc.title, start, end)
			}
			continue
		}
		if !ok || start != tc.start || end != tc.end {
			t.Errorf("%q: span = %d-%d, ok=%v; want %d-%d", tc.title, start, end, ok, tc.start, tc.end)
		}
	}
}

func TestTitleDateBackspaceOnlyCancelsRightAfterDate(t *testing.T) {
	u := previewUI(t)
	tt := ui.NewTester(u.previewView, 1340, 840)
	styleTester(tt)
	tt.Frame()
	tt.Key(shortcutMod(), ui.KeyN)
	tt.Frame()
	tt.Type("下周一 开会")
	tt.Frame()
	if _, _, ok := u.titleDateSpan(u.quickAdd.title, u.quickAdd.dateOffText); !ok {
		t.Fatal("date was not recognized")
	}
	// The caret is after "开会", not right after the date: Backspace deletes text.
	tt.Key(0, ui.KeyBackspace)
	tt.Frame()
	if u.quickAdd.title != "下周一 开" {
		t.Fatalf("Backspace did not delete text: %q", u.quickAdd.title)
	}
	if u.quickAdd.dateOffText != "" {
		t.Fatal("Backspace away from the date cancelled recognition")
	}
	if _, _, ok := u.titleDateSpan(u.quickAdd.title, u.quickAdd.dateOffText); !ok {
		t.Fatal("date recognition was lost after editing later text")
	}
}

func TestTitleDateCancelPersistsWhileTyping(t *testing.T) {
	u := previewUI(t)
	tt := ui.NewTester(u.previewView, 1340, 840)
	styleTester(tt)
	tt.Frame()
	tt.Key(shortcutMod(), ui.KeyN)
	tt.Frame()
	tt.Type("下周一")
	tt.Frame()
	// The caret is right after the date: Backspace cancels recognition.
	tt.Key(0, ui.KeyBackspace)
	tt.Frame()
	if u.quickAdd.title != "下周一" {
		t.Fatalf("Backspace changed the title: %q", u.quickAdd.title)
	}
	if _, _, ok := u.titleDateSpan(u.quickAdd.title, u.quickAdd.dateOffText); ok {
		t.Fatal("date was not cancelled")
	}
	// Typing after the cancelled date keeps it cancelled.
	tt.Type(" 开会")
	tt.Frame()
	if _, _, ok := u.titleDateSpan(u.quickAdd.title, u.quickAdd.dateOffText); ok {
		t.Fatal("typing after the cancelled date restored recognition")
	}
	tt.Key(0, ui.KeyEnter)
	tt.Frame()
	var found *domain.Todo
	for i := range u.app.AllTodos {
		if u.app.AllTodos[i].Title == "下周一 开会" {
			found = &u.app.AllTodos[i]
			break
		}
	}
	if found == nil {
		t.Fatalf("todo keeping date as title was not added: %v", todoTitles(u.app.AllTodos))
	}
	if want, ok := parseTitleDue("下周一 开会", time.Now()); ok && found.DueAt == want.UnixMicro() {
		t.Fatalf("cancelled date still set due: %s", time.UnixMicro(found.DueAt))
	}
}

func TestTitleDateRecognizedAfterDeletingAndRetyping(t *testing.T) {
	u := previewUI(t)
	tt := ui.NewTester(u.previewView, 1340, 840)
	styleTester(tt)
	tt.Frame()
	tt.Key(shortcutMod(), ui.KeyN)
	tt.Frame()
	tt.Type("下周一")
	tt.Frame()
	tt.Key(0, ui.KeyBackspace)
	tt.Frame()
	if _, _, ok := u.titleDateSpan(u.quickAdd.title, u.quickAdd.dateOffText); ok {
		t.Fatal("date was not cancelled")
	}
	// Deleting the cancelled date drops the cancellation.
	tt.Key(0, ui.KeyBackspace)
	tt.Frame()
	if u.quickAdd.title != "下周" {
		t.Fatalf("title after deleting date = %q, want %q", u.quickAdd.title, "下周")
	}
	// Typing the date again recognizes it.
	tt.Type("一")
	tt.Frame()
	if _, _, ok := u.titleDateSpan(u.quickAdd.title, u.quickAdd.dateOffText); !ok {
		t.Fatal("retyped date was not recognized")
	}
	if u.quickAdd.dateOffText != "" {
		t.Fatalf("date cancellation was not cleared: %q", u.quickAdd.dateOffText)
	}
}

func TestTitleDateSeparatesFollowingText(t *testing.T) {
	u := previewUI(t)
	tt := ui.NewTester(u.previewView, 1340, 840)
	styleTester(tt)
	tt.Frame()
	tt.Key(shortcutMod(), ui.KeyN)
	tt.Frame()
	tt.Type("明天开会")
	tt.Frame()
	if u.quickAdd.title != "明天 开会" {
		t.Fatalf("title = %q, want %q", u.quickAdd.title, "明天 开会")
	}
	tt.Type("议")
	tt.Frame()
	if u.quickAdd.title != "明天 开会议" {
		t.Fatalf("typing after separation = %q, want %q", u.quickAdd.title, "明天 开会议")
	}
	tt.Key(0, ui.KeyEnter)
	tt.Frame()
	var found *domain.Todo
	for i := range u.app.AllTodos {
		if u.app.AllTodos[i].Title == "开会议" {
			found = &u.app.AllTodos[i]
			break
		}
	}
	if found == nil {
		t.Fatalf("stripped todo was not added: %v", todoTitles(u.app.AllTodos))
	}
	want, ok := parseTitleDue("明天 开会议", time.Now())
	if !ok || found.DueAt != want.UnixMicro() {
		t.Fatalf("due = %s, want %s", time.UnixMicro(found.DueAt), want)
	}
}

func todoTitles(todos []domain.Todo) []string {
	out := make([]string, 0, len(todos))
	for _, todo := range todos {
		out = append(out, todo.Title)
	}
	return out
}
