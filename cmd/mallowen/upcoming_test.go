//go:build darwin || windows || linux

package main

import (
	"context"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"github.com/arkurl/Mallowen/internal/app"
)

func TestUpcomingRowsAreFlatAndLeftAligned(t *testing.T) {
	u := previewUI(t)
	ctx := context.Background()
	if err := u.app.OpenView(ctx, app.ViewUpcoming); err != nil {
		t.Fatal(err)
	}
	day := dayDue(time.Now().AddDate(0, 0, 3))
	u.app.QuickDue = day
	parent, err := u.app.AddTodo(ctx, "日历父任务", "")
	if err != nil {
		t.Fatal(err)
	}
	u.app.QuickDue = day
	if _, err := u.app.AddTodo(ctx, "日历子任务", parent); err != nil {
		t.Fatal(err)
	}

	tt := ui.NewTester(u.previewView, 1340, 840)
	styleTester(tt)
	parentRect, ok := tt.Find("日历父任务")
	if !ok {
		t.Fatalf("parent row missing: %q", tt.Texts())
	}
	childRect, ok := tt.Find("日历子任务")
	if !ok {
		t.Fatalf("child row missing: %q", tt.Texts())
	}
	if diff := childRect.X - parentRect.X; diff < -0.5 || diff > 0.5 {
		t.Fatalf("child is indented in calendar view: parent x=%.1f child x=%.1f", parentRect.X, childRect.X)
	}
}

func TestUpcomingDayShowsHourlyTimeline(t *testing.T) {
	u := previewUI(t)
	ctx := context.Background()
	if err := u.app.OpenView(ctx, app.ViewUpcoming); err != nil {
		t.Fatal(err)
	}
	day := time.Now().AddDate(0, 0, 2)
	at := func(h, m int) time.Time {
		return time.Date(day.Year(), day.Month(), day.Day(), h, m, 0, 0, day.Location())
	}
	u.app.QuickDue = at(9, 30)
	first, err := u.app.AddTodo(ctx, "早间评审", "")
	if err != nil {
		t.Fatal(err)
	}
	u.app.QuickDue = at(14, 0)
	second, err := u.app.AddTodo(ctx, "下午同步", "")
	if err != nil {
		t.Fatal(err)
	}
	u.app.QuickDue = dayDue(day)
	allDay, err := u.app.AddTodo(ctx, "全天整理", "")
	if err != nil {
		t.Fatal(err)
	}
	_ = first
	_ = second
	_ = allDay

	tt := ui.NewTester(u.previewView, 1340, 840)
	styleTester(tt)
	tt.Frame()
	if !tt.HasText(u.t("app.all_day")) {
		t.Fatalf("all-day label missing: %q", tt.Texts())
	}
	for _, want := range []string{"早间评审", "下午同步", "全天整理", "09:00", "14:00"} {
		if !tt.HasText(want) {
			t.Fatalf("timeline missing %q: %q", want, tt.Texts())
		}
	}
	// Empty hours between the two timed tasks appear on the timeline.
	if !tt.HasText("12:00") {
		t.Fatalf("timeline does not show intervening hours: %q", tt.Texts())
	}
}
