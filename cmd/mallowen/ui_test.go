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
