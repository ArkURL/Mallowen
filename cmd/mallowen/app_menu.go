//go:build darwin || windows || linux

package main

import (
	"context"
	"fmt"
	"runtime"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"

	"github.com/arkurl/Mallowen/internal/app"
	"github.com/arkurl/Mallowen/internal/shortcuts"
)

// installAppMenu builds and installs the native application menu. Only macOS
// gets the menu; the other desktop platforms keep the in-window shortcuts.
func (u *uiApp) installAppMenu() {
	if runtime.GOOS != "darwin" {
		return
	}
	u.menu = u.buildAppMenu()
	mygo.App.SetMenu(u.menu)
	u.syncAppMenu()
}

func (u *uiApp) menuItem(id, labelKey string, click func()) *mygo.MenuItem {
	it := &mygo.MenuItem{
		ID:    id,
		Label: u.t(labelKey),
		Click: func(*mygo.MenuItem, *mygo.Window) {
			click()
			u.syncAppMenu()
			u.invalidateMain()
		},
	}
	u.menuItems[id] = it
	u.menuLabels[id] = it.Label
	return it
}

func (u *uiApp) menuRadio(id, labelKey string, click func()) *mygo.MenuItem {
	it := u.menuItem(id, labelKey, click)
	it.Type = mygo.MenuItemRadio
	return it
}

func (u *uiApp) menuCheckbox(id, labelKey string, click func()) *mygo.MenuItem {
	it := u.menuItem(id, labelKey, click)
	it.Type = mygo.MenuItemCheckbox
	return it
}

func (u *uiApp) menuAccel(action string) string {
	return shortcuts.Accelerator(u.app.Settings.Shortcuts[action])
}

func (u *uiApp) buildAppMenu() *mygo.Menu {
	u.menuItems = map[string]*mygo.MenuItem{}
	u.menuLabels = map[string]string{}
	u.menuEnabled = map[string]bool{}
	u.menuChecked = map[string]bool{}

	checkUpdates := u.menuItem("check_updates", "menu.check_updates", checkForUpdates)
	settings := u.menuItem("settings", "menu.settings", u.openSettings)
	settings.Accelerator = u.menuAccel("settings")
	appMenu := &mygo.MenuItem{Role: mygo.RoleAppMenu, Submenu: []*mygo.MenuItem{
		{Role: mygo.RoleAbout},
		checkUpdates,
		mygo.Separator(),
		settings,
		mygo.Separator(),
		{Role: mygo.RoleServices},
		mygo.Separator(),
		{Role: mygo.RoleHide},
		{Role: mygo.RoleHideOthers},
		{Role: mygo.RoleUnhide},
		mygo.Separator(),
		{Role: mygo.RoleQuit},
	}}

	newTodo := u.menuItem("new_todo", "menu.new_todo", func() { u.openQuickAddDialog() })
	newTodo.Accelerator = u.menuAccel("add")
	// Search, complete, sidebar and back/forward keep their window-level
	// shortcuts instead of menu accelerators: the rich text editor uses
	// Cmd+K, Cmd+Enter, Cmd+B and Cmd+[/] for link, submit, bold and
	// indent/outdent, and native menu accelerators would intercept them first.
	search := u.menuItem("search", "menu.search", func() { u.openSearchPalette() })
	manage := u.menuItem("manage", "menu.manage", u.openManage)
	activity := u.menuItem("activity", "menu.activity", u.openActivity)
	activity.Accelerator = u.menuAccel("activity")
	exportMD := u.menuItem("export_md", "menu.export_md", func() { u.exportData("md") })
	exportJSON := u.menuItem("export_json", "menu.export_json", func() { u.exportData("json") })
	backup := u.menuItem("backup", "menu.backup", u.backupData)
	fileMenu := &mygo.MenuItem{Label: u.t("menu.file"), Submenu: []*mygo.MenuItem{
		newTodo,
		search,
		mygo.Separator(),
		manage,
		activity,
		mygo.Separator(),
		exportMD,
		exportJSON,
		backup,
		mygo.Separator(),
		{Role: mygo.RoleClose},
	}}

	editMenu := &mygo.MenuItem{Role: mygo.RoleEditMenu, Submenu: []*mygo.MenuItem{
		{Role: mygo.RoleUndo},
		{Role: mygo.RoleRedo},
		mygo.Separator(),
		{Role: mygo.RoleCut},
		{Role: mygo.RoleCopy},
		{Role: mygo.RolePaste},
		{Role: mygo.RolePasteAndMatchStyle},
		{Role: mygo.RoleDelete},
		{Role: mygo.RoleSelectAll},
	}}

	complete := u.menuItem("complete", "menu.complete", u.menuToggleDone)
	reminder := u.menuItem("reminder", "menu.set_reminder", u.toggleSelectedReminder)
	reminder.Accelerator = u.menuAccel("reminder")
	prioritySubmenu := make([]*mygo.MenuItem, 0, 4)
	for _, p := range []struct {
		value int
		key   string
	}{
		{priorityNone, "menu.priority_none"},
		{priorityLow, "menu.priority_low"},
		{priorityMedium, "menu.priority_medium"},
		{priorityHigh, "menu.priority_high"},
	} {
		p := p
		prioritySubmenu = append(prioritySubmenu, u.menuRadio(
			fmt.Sprintf("priority_%d", p.value),
			p.key,
			func() { u.menuSetPriority(p.value) },
		))
	}
	priority := &mygo.MenuItem{ID: "priority", Label: u.t("menu.priority"), Submenu: prioritySubmenu}
	expand := u.menuItem("expand", "menu.expand", func() { u.toggleSelectedExpanded() })
	// Delete intentionally has no accelerator: Cmd+Backspace must stay the
	// text editor's own delete behavior while typing in a comment or title.
	deleteTodo := u.menuItem("delete_todo", "menu.delete_todo", u.menuDeleteSelected)
	todoMenu := &mygo.MenuItem{Label: u.t("menu.todo"), Submenu: []*mygo.MenuItem{
		complete,
		reminder,
		priority,
		mygo.Separator(),
		expand,
		deleteTodo,
	}}

	today := u.menuRadio("view_today", "menu.today", func() { u.menuOpenView(app.ViewToday) })
	today.Accelerator = "Cmd+1"
	inbox := u.menuRadio("view_inbox", "menu.inbox", func() { u.menuOpenView(app.ViewInbox) })
	inbox.Accelerator = "Cmd+2"
	upcoming := u.menuRadio("view_upcoming", "menu.upcoming", func() { u.menuOpenView(app.ViewUpcoming) })
	upcoming.Accelerator = "Cmd+3"
	completed := u.menuRadio("view_completed", "menu.completed", func() { u.menuOpenView(app.ViewCompleted) })
	completed.Accelerator = "Cmd+4"
	sidebar := u.menuItem("toggle_sidebar", "menu.show_sidebar", u.menuToggleSidebar)
	group := u.menuCheckbox("group_by_tag", "menu.group_by_tag", u.menuToggleGroupByTag)
	back := u.menuItem("back", "menu.back", u.menuBack)
	forward := u.menuItem("forward", "menu.forward", u.menuForward)
	viewMenu := &mygo.MenuItem{Label: u.t("menu.view"), Submenu: []*mygo.MenuItem{
		today,
		inbox,
		upcoming,
		completed,
		mygo.Separator(),
		sidebar,
		group,
		mygo.Separator(),
		back,
		forward,
		mygo.Separator(),
		{Role: mygo.RoleToggleFullScreen},
	}}

	feedback := u.menuItem("feedback", "menu.feedback", u.menuFeedback)
	shortcutsItem := u.menuItem("shortcuts", "menu.shortcuts", func() { u.openSettingsSection("shortcuts") })
	helpMenu := &mygo.MenuItem{Role: mygo.RoleHelp, Label: u.t("menu.help"), Submenu: []*mygo.MenuItem{
		feedback,
		shortcutsItem,
	}}

	return mygo.NewMenu([]*mygo.MenuItem{
		appMenu,
		fileMenu,
		editMenu,
		todoMenu,
		viewMenu,
		{Role: mygo.RoleWindowMenu},
		helpMenu,
	})
}

func (u *uiApp) syncAppMenu() {
	if u.menu == nil {
		return
	}
	sel := u.locateTodo(u.app.SelectedTodo)
	hasSel := sel != nil

	if it := u.menuItems["complete"]; it != nil {
		label := u.t("menu.complete")
		if hasSel && sel.Done() {
			label = u.t("menu.uncomplete")
		}
		u.setMenuLabel("complete", it, label)
		u.setMenuEnabled("complete", it, hasSel)
	}
	if it := u.menuItems["reminder"]; it != nil {
		label := u.t("menu.set_reminder")
		if hasSel && u.app.ReminderFor(sel.ID) != nil {
			label = u.t("menu.clear_reminder")
		}
		u.setMenuLabel("reminder", it, label)
		u.setMenuEnabled("reminder", it, hasSel)
	}
	for _, p := range []struct {
		key   string
		value int
	}{
		{"priority_0", priorityNone},
		{"priority_1", priorityLow},
		{"priority_2", priorityMedium},
		{"priority_3", priorityHigh},
	} {
		if it := u.menuItems[p.key]; it != nil {
			u.setMenuEnabled(p.key, it, hasSel)
			u.setMenuChecked(p.key, it, hasSel && sel.Priority == p.value)
		}
	}
	if it := u.menuItems["expand"]; it != nil {
		u.setMenuEnabled("expand", it, hasSel && u.canReparentTodos())
	}
	if it := u.menuItems["delete_todo"]; it != nil {
		u.setMenuEnabled("delete_todo", it, hasSel)
	}
	for key, view := range map[string]app.ViewMode{
		"view_today":     app.ViewToday,
		"view_inbox":     app.ViewInbox,
		"view_upcoming":  app.ViewUpcoming,
		"view_completed": app.ViewCompleted,
	} {
		if it := u.menuItems[key]; it != nil {
			u.setMenuChecked(key, it, u.app.View == view)
		}
	}
	if it := u.menuItems["toggle_sidebar"]; it != nil {
		expanded := u.shell != nil && u.shell.LeftExpanded()
		label := u.t("menu.show_sidebar")
		if expanded {
			label = u.t("menu.hide_sidebar")
		}
		u.setMenuLabel("toggle_sidebar", it, label)
		u.setMenuEnabled("toggle_sidebar", it, u.shell != nil)
	}
	if it := u.menuItems["group_by_tag"]; it != nil {
		u.setMenuEnabled("group_by_tag", it, u.app.View == app.ViewProject || u.app.View == app.ViewInbox)
		u.setMenuChecked("group_by_tag", it, u.groupByTag)
	}
	if it := u.menuItems["back"]; it != nil {
		u.setMenuEnabled("back", it, len(u.navBack) > 0)
	}
	if it := u.menuItems["forward"]; it != nil {
		u.setMenuEnabled("forward", it, len(u.navForward) > 0)
	}
}

func (u *uiApp) setMenuLabel(key string, it *mygo.MenuItem, label string) {
	if u.menuLabels[key] == label {
		return
	}
	u.menuLabels[key] = label
	it.SetLabel(label)
}

func (u *uiApp) setMenuEnabled(key string, it *mygo.MenuItem, enabled bool) {
	if v, ok := u.menuEnabled[key]; ok && v == enabled {
		return
	}
	u.menuEnabled[key] = enabled
	it.SetEnabled(enabled)
}

func (u *uiApp) setMenuChecked(key string, it *mygo.MenuItem, checked bool) {
	if v, ok := u.menuChecked[key]; ok && v == checked {
		return
	}
	u.menuChecked[key] = checked
	it.SetChecked(checked)
}

func (u *uiApp) invalidateMain() {
	if u.win != nil {
		u.win.Invalidate()
	}
}

func (u *uiApp) toggleSelectedReminder() {
	ctx := context.Background()
	t := u.app.Todo(u.app.SelectedTodo)
	if t == nil {
		return
	}
	if u.app.ReminderFor(t.ID) != nil {
		if err := u.app.ClearReminder(ctx, t.ID); err != nil {
			u.fail(err)
		}
		u.draftFor = ""
		return
	}
	if err := u.app.SetReminder(ctx, t.ID, u.reminderFor(t.ID)); err != nil {
		u.fail(err)
	}
	u.draftFor = ""
}

func (u *uiApp) menuToggleDone() {
	id := u.app.SelectedTodo
	if id == "" {
		return
	}
	t := u.locateTodo(id)
	if t == nil {
		return
	}
	if t.Done() {
		if err := u.app.SetDone(context.Background(), id, false); err != nil {
			u.fail(err)
			return
		}
		u.draftFor = ""
		u.playSound(soundUndo)
		if u.activityWin != nil {
			u.loadActivity()
		}
		return
	}
	title := t.Title
	if u.win == nil {
		u.commitComplete(context.Background(), id)
		return
	}
	u.pendingUI = func(c *ui.Context) { u.startComplete(c, id, title) }
}

func (u *uiApp) menuSetPriority(priority int) {
	id := u.app.SelectedTodo
	if id == "" {
		return
	}
	if err := u.app.SetPriority(context.Background(), id, priority); err != nil {
		u.fail(err)
	}
}

func (u *uiApp) menuDeleteSelected() {
	id := u.app.SelectedTodo
	if id == "" || u.locateTodo(id) == nil {
		return
	}
	u.requestDeleteTodo(id)
}

func (u *uiApp) menuOpenView(view app.ViewMode) {
	if err := u.app.OpenView(context.Background(), view); err != nil {
		u.fail(err)
		return
	}
	u.search = ""
	u.draftFor = ""
	u.upcomingDay = 0
	u.app.QuickDue = time.Time{}
}

func (u *uiApp) menuToggleSidebar() {
	if u.shell != nil {
		u.shell.SetLeftExpanded(!u.shell.LeftExpanded())
	}
}

func (u *uiApp) menuToggleGroupByTag() {
	u.groupByTag = !u.groupByTag
}

func (u *uiApp) menuBack() {
	u.goBack(context.Background())
}

func (u *uiApp) menuForward() {
	u.goForward(context.Background())
}

func (u *uiApp) menuFeedback() {
	if err := mygo.Shell.OpenExternal(feedbackIssueURL); err != nil {
		u.fail(err)
	}
}

func (u *uiApp) openSettingsSection(section string) {
	u.settingsSection = section
	u.openSettings()
	u.invalidateSettings()
}
