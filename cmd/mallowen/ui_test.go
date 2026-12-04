//go:build darwin || windows || linux

package main

import (
	"context"
	"path/filepath"
	"testing"

	"github.com/egoist/mygo/ui"

	"github.com/arkurl/Mallowen/internal/app"
	"github.com/arkurl/Mallowen/internal/store/sqlite"
)

func newTestUI(t *testing.T) *uiApp {
	t.Helper()
	ctx := context.Background()
	st, err := sqlite.Open(ctx, filepath.Join(t.TempDir(), "test.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })
	a, err := app.New(ctx, st, nil)
	if err != nil {
		t.Fatal(err)
	}
	return &uiApp{app: a, bits: map[string]*ui.Bitmap{}, settingsSection: "general"}
}

func TestSettingsPanelsRender(t *testing.T) {
	for _, section := range []string{"general", "appearance", "notifications", "behavior", "shortcuts"} {
		u := newTestUI(t)
		u.settingsSection = section
		tt := ui.NewTester(u.settingsView, 980, 700)
		if len(tt.Texts()) == 0 {
			t.Fatalf("%s rendered no text", section)
		}
	}
}

func TestMainContentRenders(t *testing.T) {
	u := newTestUI(t)
	tt := ui.NewTester(u.content, 760, 700)
	if !tt.HasText("今天") {
		t.Fatalf("main content texts: %q", tt.Texts())
	}
}
func TestUpcomingAndActivityRender(t *testing.T) {
	u := previewUI(t)
	if err := u.app.OpenView(context.Background(), app.ViewUpcoming); err != nil {
		t.Fatal(err)
	}
	tt := ui.NewTester(u.previewView, 1340, 840)
	styleTester(tt)
	if !tt.HasText("即将到来") || !tt.HasText("明天") {
		t.Fatalf("upcoming texts: %q", tt.Texts())
	}

	u.loadActivity()
	if len(u.activity) == 0 {
		t.Fatal("no activity recorded")
	}
	at := ui.NewTester(u.activityView, 560, 660)
	styleTester(at)
	if !at.HasText("日志") {
		t.Fatalf("activity texts: %q", at.Texts())
	}
}
func TestTagBoardRenders(t *testing.T) {
	u := previewUI(t)
	if err := u.app.OpenView(context.Background(), app.ViewInbox); err != nil {
		t.Fatal(err)
	}
	u.groupByTag = true
	tt := ui.NewTester(u.previewView, 1340, 840)
	styleTester(tt)
	for _, text := range []string{"收件箱", "分组", "设计", "未分组"} {
		if !tt.HasText(text) {
			t.Fatalf("board missing %q in %q", text, tt.Texts())
		}
	}
}
