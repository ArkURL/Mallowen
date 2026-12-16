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
