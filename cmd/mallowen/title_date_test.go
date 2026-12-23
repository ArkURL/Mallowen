//go:build darwin || windows || linux

package main

import (
	"context"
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
		if u.app.AllTodos[i].Title == title {
			found = &u.app.AllTodos[i]
			break
		}
	}
	if found == nil {
		t.Fatalf("todo %q was not added", title)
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

	u.saveTitleNow(id, "12月28日 写报告")
	todo := u.locateTodo(id)
	want := titleDateAt(2026, 12, 28, 23, 59, 59)
	if todo == nil || todo.DueAt != want.UnixMicro() {
		t.Fatalf("due after title edit = %+v, want %s", todo, want)
	}

	manual := titleDateAt(2026, 12, 30, 10, 0, 0)
	if err := u.app.SetDue(ctx, id, manual); err != nil {
		t.Fatal(err)
	}
	u.saveTitleNow(id, "12月28日 写报告（改）")
	todo = u.locateTodo(id)
	if todo == nil || todo.DueAt != manual.UnixMicro() {
		t.Fatalf("manual due overwritten by unchanged title date: %+v", todo)
	}

	u.saveTitleNow(id, "12月29日 写报告（改）")
	todo = u.locateTodo(id)
	want = titleDateAt(2026, 12, 29, 23, 59, 59)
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
