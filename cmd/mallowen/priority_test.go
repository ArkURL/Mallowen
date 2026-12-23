//go:build darwin || windows || linux

package main

import (
	"context"
	"testing"

	"github.com/egoist/mygo/ui"
)

func TestPriorityChipShownInTodoRow(t *testing.T) {
	u := previewUI(t)
	tt := ui.NewTester(u.previewView, 1340, 840)
	styleTester(tt)
	tt.Frame()
	if tt.HasText(u.t("app.priority_high")) {
		t.Fatalf("row shows a priority before one is set: %q", tt.Texts())
	}
	if err := u.app.SetPriority(context.Background(), u.app.SelectedTodo, priorityHigh); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if !tt.HasText(u.t("app.priority_high")) {
		t.Fatalf("priority chip missing: %q", tt.Texts())
	}
	if got := u.priorityLabel(priorityMedium); got != "中" {
		t.Fatalf("zh medium label = %q", got)
	}
}
