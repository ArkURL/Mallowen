//go:build darwin || windows || linux

package main

import (
	"context"
	"math"
	"path/filepath"
	"testing"

	"github.com/egoist/mygo/ui"

	"github.com/arkurl/Mallowen/internal/app"
	"github.com/arkurl/Mallowen/internal/store/sqlite"
	apptheme "github.com/arkurl/Mallowen/internal/theme"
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
func TestActivityProjectFilterUsesLocalizedInbox(t *testing.T) {
	u := previewUI(t)
	var inboxID string
	for _, p := range u.app.Projects {
		if isInboxProjectName(p.Name) {
			inboxID = p.ID
			break
		}
	}
	if inboxID == "" {
		t.Fatal("preview has no Inbox project")
	}
	u.activityProject = inboxID
	u.loadActivity()
	at := ui.NewTester(u.activityView, 560, 660)
	styleTester(at)
	at.Frame()
	if !at.HasText(u.t("app.inbox")) {
		t.Fatalf("activity filter is missing the localized Inbox: %q", at.Texts())
	}
	if at.HasText("Inbox") {
		t.Fatalf("activity filter still shows raw Inbox: %q", at.Texts())
	}
}

func TestAppIconReplacesLetterMarks(t *testing.T) {
	if appIcon() == nil {
		t.Fatal("app icon failed to decode")
	}
	u := previewUI(t)
	u.settingsSection = "about"
	tt := ui.NewTester(u.settingsView, 980, 700)
	styleTester(tt)
	tt.Frame()
	for _, text := range tt.Texts() {
		if text == "M" {
			t.Fatalf("about page still shows the letter mark: %q", tt.Texts())
		}
	}
	u.settingsLoading = true
	lt := ui.NewTester(u.settingsView, 980, 700)
	styleTester(lt)
	lt.Frame()
	for _, text := range lt.Texts() {
		if text == "M" {
			t.Fatalf("loading view still shows the letter mark: %q", lt.Texts())
		}
	}
}

func TestSettingsLoadingView(t *testing.T) {
	u := previewUI(t)
	u.settingsLoading = true
	tt := ui.NewTester(u.settingsView, 980, 700)
	styleTester(tt)
	if !tt.HasText(u.t("settings.loading")) {
		t.Fatalf("loading texts: %q", tt.Texts())
	}
	u.settingsLoading = false
	tt.Frame()
	if tt.HasText(u.t("settings.loading")) {
		t.Fatal("loading view stayed after the settings were ready")
	}
}

func TestSettingsDataActions(t *testing.T) {
	u := previewUI(t)
	u.settingsSection = "data"
	tt := ui.NewTester(u.settingsView, 980, 700)
	styleTester(tt)
	tt.Frame()
	for _, key := range []string{"settings.import_json", "settings.backup_now", "settings.restore_backup"} {
		if !tt.HasText(u.t(key)) {
			t.Fatalf("settings data missing %q: %q", key, tt.Texts())
		}
	}
}

func TestPaletteCardsStayOnOneRow(t *testing.T) {
	u := previewUI(t)
	u.settingsSection = "appearance"
	for _, width := range []int{1040, 980, 760} {
		tt := ui.NewTester(u.settingsView, width, 700)
		styleTester(tt)
		tt.Frame()
		rowY := float32(-1)
		for _, name := range apptheme.PaletteNames() {
			rect, ok := tt.Find(u.t("settings.palette_" + name))
			if !ok {
				t.Fatalf("width %d: palette %s missing: %q", width, name, tt.Texts())
			}
			if rowY < 0 {
				rowY = rect.Y
			} else if math.Abs(float64(rect.Y-rowY)) > 1 {
				t.Fatalf("width %d: palette %s wrapped to y=%.1f, first row y=%.1f", width, name, rect.Y, rowY)
			}
		}
	}
}

func TestAppearanceThemeSelection(t *testing.T) {
	u := previewUI(t)
	u.settingsSection = "appearance"
	u.app.Settings.Theme = "light"
	u.app.Settings.Palette = "mallow"
	tt := ui.NewTester(u.settingsView, 980, 700)
	styleTester(tt)
	tt.Frame()
	for _, name := range []string{"mallow", "mist", "sage", "rose", "graphite"} {
		if !tt.HasText(u.t("settings.palette_" + name)) {
			t.Fatalf("theme %s is missing: %q", name, tt.Texts())
		}
	}
	if err := tt.Click(u.t("settings.palette_mist")); err != nil {
		t.Fatalf("click mist: %v", err)
	}
	tt.Frame()
	if got := u.app.Settings.Palette; got != "mist" {
		t.Fatalf("palette = %q", got)
	}
}

func TestTagBoardInheritsParentTag(t *testing.T) {
	u := newTestUI(t)
	ctx := context.Background()
	parent, err := u.app.AddTodo(ctx, "Parent", "")
	if err != nil {
		t.Fatal(err)
	}
	child, err := u.app.AddTodo(ctx, "Child", parent)
	if err != nil {
		t.Fatal(err)
	}
	grand, err := u.app.AddTodo(ctx, "Grand", child)
	if err != nil {
		t.Fatal(err)
	}
	other, err := u.app.AddTodo(ctx, "Other", parent)
	if err != nil {
		t.Fatal(err)
	}
	if err := u.app.SetTags(ctx, parent, []string{"设计"}); err != nil {
		t.Fatal(err)
	}
	if err := u.app.SetTags(ctx, other, []string{"后端"}); err != nil {
		t.Fatal(err)
	}
	if err := u.app.OpenView(ctx, app.ViewInbox); err != nil {
		t.Fatal(err)
	}

	groups := u.tagGroups()
	found := make(map[string][]string, len(groups))
	for _, group := range groups {
		found[group.tag] = group.ids
	}
	for _, id := range []string{parent, child, grand} {
		if !containsID(found["设计"], id) {
			t.Fatalf("设计 group = %v, missing %s", found["设计"], id)
		}
	}
	if !containsID(found["后端"], other) {
		t.Fatalf("后端 group = %v, missing %s", found["后端"], other)
	}
	if len(found[""]) != 0 {
		t.Fatalf("unexpected ungrouped todos: %v", found[""])
	}
}

func containsID(ids []string, id string) bool {
	for _, candidate := range ids {
		if candidate == id {
			return true
		}
	}
	return false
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
