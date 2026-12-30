//go:build darwin || windows || linux

package main

import (
	"context"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"github.com/arkurl/Mallowen/internal/app"
)

func TestTodayTimelineToggleShowsFullDay(t *testing.T) {
	u := previewUI(t)
	ctx := context.Background()
	id, err := u.app.AddTodo(ctx, "全天任务", "")
	if err != nil {
		t.Fatal(err)
	}
	if err := u.app.SetDue(ctx, id, dayDue(time.Now())); err != nil {
		t.Fatal(err)
	}
	tt := ui.NewTester(u.previewView, 1340, 840)
	styleTester(tt)
	tt.Frame()
	if err := tt.Click("时间线"); err != nil {
		t.Fatalf("click timeline toggle: %v", err)
	}
	tt.Frame()
	if !u.todayTimeline {
		t.Fatal("timeline toggle did not enable the timeline view")
	}
	for _, want := range []string{"00:00", "23:00", "24:00", u.t("app.all_day"), "全天任务", u.t("app.overdue")} {
		if !tt.HasText(want) {
			t.Fatalf("today timeline missing %q: %q", want, tt.Texts())
		}
	}
	if err := tt.Click("列表"); err != nil {
		t.Fatalf("click list toggle: %v", err)
	}
	tt.Frame()
	if u.todayTimeline {
		t.Fatal("list toggle did not switch back")
	}
}

func TestUpcomingSelectedDayShowsFullTimeline(t *testing.T) {
	u := previewUI(t)
	ctx := context.Background()
	if err := u.app.OpenView(ctx, app.ViewUpcoming); err != nil {
		t.Fatal(err)
	}
	day := time.Now().AddDate(0, 0, 2)
	u.app.QuickDue = time.Date(day.Year(), day.Month(), day.Day(), 14, 0, 0, 0, day.Location())
	if _, err := u.app.AddTodo(ctx, "时间线任务", ""); err != nil {
		t.Fatal(err)
	}
	u.upcomingDay = 3 // tomorrow is index 1, so day+2 is index 3
	u.upcomingTimelinePending = true
	tt := ui.NewTester(u.previewView, 1340, 840)
	styleTester(tt)
	tt.Frame()
	tt.Frame()
	for _, want := range []string{"00:00", "23:00", "24:00", "14:00", "时间线任务"} {
		if !tt.HasText(want) {
			t.Fatalf("upcoming day timeline missing %q: %q", want, tt.Texts())
		}
	}
}
