//go:build darwin || windows || linux

package main

import (
	"testing"

	"github.com/egoist/mygo/ui"
)

func TestManageTagEditKeepsComposerDraft(t *testing.T) {
	u := previewUI(t)
	u.manageTab = 1
	tt := ui.NewTester(u.manageView, 640, 700)
	styleTester(tt)
	tt.Frame()

	u.manageDraft = "还没添加的新标签"
	tt.Frame()
	if err := tt.Click("重命名"); err != nil {
		t.Fatalf("click rename: %v", err)
	}
	tt.Frame()
	if u.manageEditing == "" {
		t.Fatal("rename did not start editing")
	}
	tt.Type("新")
	tt.Frame()
	if u.manageDraft != "还没添加的新标签" {
		t.Fatalf("composer draft = %q after editing a tag", u.manageDraft)
	}
	if u.manageEditDraft != "设计新" {
		t.Fatalf("edit draft = %q", u.manageEditDraft)
	}

	tt.Key(0, ui.KeyEscape)
	tt.Frame()
	if u.manageEditing != "" {
		t.Fatalf("editing = %q after Escape", u.manageEditing)
	}
	if u.manageEditDraft != "" {
		t.Fatalf("edit draft = %q after Escape", u.manageEditDraft)
	}
	if u.manageDraft != "还没添加的新标签" {
		t.Fatalf("composer draft = %q after Escape", u.manageDraft)
	}
}
