//go:build darwin || windows || linux

package main

import (
	"testing"

	"github.com/egoist/mygo"

	"github.com/arkurl/Mallowen/internal/app"
	"github.com/arkurl/Mallowen/internal/shortcuts"
)

func findMenuItem(items []*mygo.MenuItem, id string) *mygo.MenuItem {
	for _, it := range items {
		if it.ID == id {
			return it
		}
		if len(it.Submenu) > 0 {
			if found := findMenuItem(it.Submenu, id); found != nil {
				return found
			}
		}
	}
	return nil
}

func collectMenuRoles(items []*mygo.MenuItem, roles map[mygo.MenuRole]bool) {
	for _, it := range items {
		if it.Role != "" {
			roles[it.Role] = true
		}
		collectMenuRoles(it.Submenu, roles)
	}
}

func TestAppMenuStructureAndShortcuts(t *testing.T) {
	u := previewUI(t)
	menu := u.buildAppMenu()
	u.menu = menu
	items := menu.Items()
	if len(items) != 7 {
		t.Fatalf("top-level menus = %d, want 7", len(items))
	}
	titles := map[string]bool{}
	for _, it := range items {
		titles[it.Label] = true
	}
	for _, want := range []string{u.t("menu.file"), u.t("menu.todo"), u.t("menu.view"), u.t("menu.help")} {
		if !titles[want] {
			t.Fatalf("top-level menus %v missing %q", titles, want)
		}
	}

	for _, id := range []string{
		"check_updates", "settings",
		"new_todo", "search", "manage", "activity", "export_md", "export_json", "backup",
		"complete", "reminder", "priority_0", "priority_1", "priority_2", "priority_3", "expand", "delete_todo",
		"view_today", "view_inbox", "view_upcoming", "view_completed", "toggle_sidebar", "group_by_tag", "back", "forward",
		"feedback", "shortcuts",
	} {
		if findMenuItem(items, id) == nil {
			t.Errorf("menu item %q missing", id)
		}
	}

	roles := map[mygo.MenuRole]bool{}
	collectMenuRoles(items, roles)
	for _, role := range []mygo.MenuRole{
		mygo.RoleReload, mygo.RoleForceReload, mygo.RoleToggleDevTools,
		mygo.RoleResetZoom, mygo.RoleZoomIn, mygo.RoleZoomOut,
	} {
		if roles[role] {
			t.Errorf("webview menu role %q should not be in the app menu", role)
		}
	}

	checks := map[string]string{
		"new_todo":       shortcuts.Accelerator(u.app.Settings.Shortcuts["add"]),
		"settings":       shortcuts.Accelerator(u.app.Settings.Shortcuts["settings"]),
		"activity":       shortcuts.Accelerator(u.app.Settings.Shortcuts["activity"]),
		"reminder":       shortcuts.Accelerator(u.app.Settings.Shortcuts["reminder"]),
		"view_today":     "Cmd+1",
		"view_completed": "Cmd+4",
		// These stay window-level shortcuts so rich text editing keeps them.
		"search":         "",
		"complete":       "",
		"toggle_sidebar": "",
		"back":           "",
		"forward":        "",
		"delete_todo":    "",
	}
	for id, want := range checks {
		it := findMenuItem(items, id)
		if it == nil {
			continue
		}
		if it.Accelerator != want {
			t.Errorf("%s accelerator = %q, want %q", id, it.Accelerator, want)
		}
	}
}

func TestAppMenuStateFollowsSelectionAndView(t *testing.T) {
	u := previewUI(t)
	menu := u.buildAppMenu()
	u.menu = menu
	items := menu.Items()
	if len(u.app.AllTodos) == 0 {
		t.Fatal("preview has no todos")
	}
	todo := u.app.AllTodos[0]
	u.app.SelectedTodo = todo.ID
	u.syncAppMenu()

	complete := findMenuItem(items, "complete")
	deleteItem := findMenuItem(items, "delete_todo")
	if complete == nil || deleteItem == nil {
		t.Fatal("task menu items missing")
	}
	if complete.Disabled || deleteItem.Disabled {
		t.Fatalf("task actions disabled with a selected todo: complete=%v delete=%v", complete.Disabled, deleteItem.Disabled)
	}
	if complete.Label != u.t("menu.complete") {
		t.Fatalf("complete label = %q", complete.Label)
	}
	for p, id := range []string{"priority_0", "priority_1", "priority_2", "priority_3"} {
		it := findMenuItem(items, id)
		if it == nil {
			t.Fatalf("%s missing", id)
		}
		if it.Checked != (todo.Priority == p) {
			t.Errorf("%s checked = %v, priority = %d", id, it.Checked, todo.Priority)
		}
	}

	u.menuSetPriority(priorityHigh)
	u.syncAppMenu()
	if !findMenuItem(items, "priority_3").Checked {
		t.Fatal("high priority not checked after menu action")
	}

	u.menuOpenView(app.ViewCompleted)
	u.syncAppMenu()
	if !findMenuItem(items, "view_completed").Checked || findMenuItem(items, "view_today").Checked {
		t.Fatalf("view checks wrong: today=%v completed=%v", findMenuItem(items, "view_today").Checked, findMenuItem(items, "view_completed").Checked)
	}

	u.app.SelectedTodo = ""
	u.syncAppMenu()
	if !complete.Disabled || !deleteItem.Disabled {
		t.Fatalf("task actions enabled without selection: complete=%v delete=%v", complete.Disabled, deleteItem.Disabled)
	}

	// Completing from the menu marks the todo done and flips the label.
	u.menuOpenView(app.ViewToday)
	u.app.SelectedTodo = todo.ID
	u.menuToggleDone()
	if got := u.locateTodo(todo.ID); got == nil || !got.Done() {
		t.Fatalf("todo after menu complete = %+v", got)
	}
	u.app.SelectedTodo = todo.ID
	u.syncAppMenu()
	if complete.Label != u.t("menu.uncomplete") {
		t.Fatalf("complete label after done = %q", complete.Label)
	}
}
