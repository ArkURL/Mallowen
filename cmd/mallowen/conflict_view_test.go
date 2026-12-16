//go:build darwin || windows || linux

package main

import (
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"

	"github.com/arkurl/Mallowen/internal/domain"
)

func TestTodoConflictBannerRenders(t *testing.T) {
	u := previewUI(t)
	id := u.app.SelectedTodo
	if id == "" {
		t.Fatal("no selected todo")
	}
	u.app.Conflicts = []domain.Conflict{{
		ID: "c1", Entity: "todo", EntityID: id, Field: "title",
		KeptValue: `"from A"`, OtherValue: `"from B"`,
	}}
	tt := ui.NewTester(u.previewView, 1340, 840)
	styleTester(tt)
	tt.Frame()
	if !tt.HasText(u.t("app.conflict_title") + " · " + u.t("app.conflict.field.title")) {
		t.Fatalf("conflict title missing: %q", tt.Texts())
	}
	if !tt.HasText(u.tf("app.conflict_kept", "from A")) ||
		!tt.HasText(u.tf("app.conflict_other", "from B")) {
		t.Fatalf("conflict values missing: %q", tt.Texts())
	}
	if !strings.Contains(strings.Join(tt.Texts(), "|"), "from A") {
		t.Fatalf("kept value missing")
	}
}
