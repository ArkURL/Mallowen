package main

import (
	"context"
	"strings"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
	"github.com/oneo-me/onevra/source/components"
	"github.com/oneo-me/onevra/source/icons/lucide"

	"github.com/arkurl/Mallowen/internal/domain"
)

func (u *uiApp) openManage() {
	if u.manageWin != nil {
		u.manageWin.Show()
		return
	}
	w := mygo.NewWindow(mygo.WindowOptions{
		Title:     u.t("app.manage"),
		Width:     640,
		Height:    700,
		MinWidth:  520,
		MinHeight: 460,
		Content:   ui.View(u.manageView),
	})
	u.manageWin = w
	w.OnClosed(func() {
		u.manageWin = nil
		u.manageEditing = ""
		u.manageConfirm = ""
		u.manageDraft = ""
		u.manageInputFocus = false
	})
}

func (u *uiApp) refreshManage() {
	if u.manageWin != nil {
		u.manageWin.Invalidate()
	}
	if u.win != nil {
		u.win.Invalidate()
	}
}

func isInboxProjectName(name string) bool {
	return name == "Inbox" || name == "收件箱"
}

func (u *uiApp) manageView(c *ui.Context) {
	c.SetTheme(u.palette(c))
	// Escape closes, unless a row is being renamed or the composer holds the
	// keyboard: there Escape takes the text away first.
	closeOnEscape(c, u.manageWin != nil && u.manageEditing == "" && !u.manageInputFocus, func() {
		if u.manageWin != nil {
			u.manageWin.Close()
		}
	})
	ui.Column(c).Fill().Background(c.Theme().Background).Padding(22, 24, 18).Gap(14).Children(func() {
		ui.Text(c, u.t("app.manage")).FontSize(21).Bold()
		tabs := []string{u.t("app.projects"), u.t("app.tags")}
		idx := u.manageTab
		if ui.Segmented(c, &idx, tabs...).Changed() {
			u.manageTab = idx
			u.manageEditing = ""
			u.manageConfirm = ""
			u.manageDraft = ""
		}
		u.manageComposer(c)
		ui.Scroll(c).Grow(1).AlignSelf(ui.Stretch).Children(func() {
			ui.Column(c).Children(func() {
				if u.manageTab == 0 {
					u.manageProjects(c)
				} else {
					u.manageTags(c)
				}
			})
		})
		if s := u.statusText(); s != "" {
			ui.Text(c, s).FontSize(10.5).TextColor(c.Theme().TextMuted)
		}
	})
}

func (u *uiApp) manageComposer(c *ui.Context) {
	placeholder := u.t("app.project_name")
	if u.manageTab == 1 {
		placeholder = u.t("app.tag_name")
	}
	row := ui.Row(c).AlignSelf(ui.Stretch).Height(34).Gap(8)
	row.Children(func() {
		plus := ui.Button(c, "").Width(22).Height(22).Padding(0).Radius(6).Background(c.Theme().Accent.Alpha(0.12)).Label(u.t("app.add"))
		plus.Children(func() { components.Icon(c, lucide.Plus).Size(12, 12).TextColor(c.Theme().Accent) })
		if plus.Clicked() {
			u.addManaged()
		}
		in := ui.TextInput(c, &u.manageDraft).Height(30).Grow(1).Placeholder(placeholder)
		u.manageInputFocus = in.Focused()
		in.OnTextKey(func(k ui.TextKey) bool {
			if k.Key != ui.KeyEscape {
				return false
			}
			if strings.TrimSpace(u.manageDraft) == "" {
				if u.manageWin != nil {
					u.manageWin.Close()
				}
				return true
			}
			u.manageDraft = ""
			return true
		})
		in.OnSubmit(u.addManaged)
	})
}

func (u *uiApp) addManaged() {
	name := strings.TrimSpace(u.manageDraft)
	if name == "" {
		return
	}
	ctx := context.Background()
	var err error
	if u.manageTab == 0 {
		err = u.app.AddProject(ctx, name)
	} else {
		err = u.app.AddTag(ctx, name)
	}
	if err != nil {
		u.fail(err)
		return
	}
	u.manageDraft = ""
	u.refreshManage()
}

func (u *uiApp) manageProjects(c *ui.Context) {
	visible := make([]domain.Project, 0, len(u.app.Projects))
	for _, p := range u.app.Projects {
		if !isInboxProjectName(p.Name) {
			visible = append(visible, p)
		}
	}
	if len(visible) == 0 {
		ui.Text(c, u.t("app.no_projects")).FontSize(11).TextColor(c.Theme().TextMuted).Padding(10, 4)
		return
	}
	for _, p := range visible {
		key := "project:" + p.ID
		if u.manageEditing == key {
			u.manageEditRow(c, key, func() { projectDot(c, p.ID) })
			continue
		}
		if u.manageConfirm == key {
			u.manageConfirmRow(c, key)
			continue
		}
		row := ui.Row(c).AlignSelf(ui.Stretch).Height(44).Padding(8, 10).Gap(9).Radius(8)
		if row.Hovered() {
			row.Background(c.Theme().Surface)
		}
		row.Children(func() {
			projectDot(c, p.ID)
			ui.Column(c).Grow(1).Gap(1).Children(func() {
				ui.Text(c, p.Name).FontSize(12.5)
				ui.Text(c, u.tf("app.task_count", u.app.ProjectCount(p.ID))).FontSize(9.5).TextColor(c.Theme().TextMuted)
			})
			if u.iconButton(c, lucide.ChevronUp, u.t("app.move_up")).Clicked() {
				u.moveProject(p.ID, -1)
			}
			if u.iconButton(c, lucide.ChevronDown, u.t("app.move_down")).Clicked() {
				u.moveProject(p.ID, 1)
			}
			if u.iconButton(c, lucide.Pencil, u.t("app.rename")).Clicked() {
				u.startManageEdit(key, p.Name)
			}
			if u.iconButton(c, lucide.Trash, u.t("app.delete")).Clicked() {
				u.startManageConfirm(key)
			}
		})
		ui.Divider(c)
	}
}

func (u *uiApp) manageTags(c *ui.Context) {
	tags := u.app.Tags()
	if len(tags) == 0 {
		ui.Text(c, u.t("app.no_tags")).FontSize(11).TextColor(c.Theme().TextMuted).Padding(10, 4)
		return
	}
	for _, tag := range tags {
		key := "tag:" + tag
		if u.manageEditing == key {
			u.manageEditRow(c, key, func() { u.tagChip(c, tag, nil) })
			continue
		}
		if u.manageConfirm == key {
			u.manageConfirmRow(c, key)
			continue
		}
		row := ui.Row(c).AlignSelf(ui.Stretch).Height(44).Padding(8, 10).Gap(9).Radius(8)
		if row.Hovered() {
			row.Background(c.Theme().Surface)
		}
		row.Children(func() {
			u.tagChip(c, tag, nil)
			ui.Text(c, u.tf("app.task_count", u.app.TagCount(tag))).FontSize(9.5).TextColor(c.Theme().TextMuted).Grow(1)
			if u.iconButton(c, lucide.ChevronUp, u.t("app.move_up")).Clicked() {
				u.moveTag(tag, -1)
			}
			if u.iconButton(c, lucide.ChevronDown, u.t("app.move_down")).Clicked() {
				u.moveTag(tag, 1)
			}
			if u.iconButton(c, lucide.Pencil, u.t("app.rename")).Clicked() {
				u.startManageEdit(key, tag)
			}
			if u.iconButton(c, lucide.Trash, u.t("app.delete")).Clicked() {
				u.startManageConfirm(key)
			}
		})
		ui.Divider(c)
	}
}

func (u *uiApp) manageEditRow(c *ui.Context, key string, leading func()) {
	row := ui.Row(c).AlignSelf(ui.Stretch).Height(44).Padding(8, 10).Gap(9).Radius(8)
	row.Background(c.Theme().Accent.Alpha(0.05))
	row.Children(func() {
		leading()
		in := ui.TextInput(c, &u.manageDraft).Height(30).Grow(1)
		in.AutoFocus()
		in.OnSubmit(func() { u.saveManaged(key) })
		in.OnTextKey(func(k ui.TextKey) bool {
			if k.Key != ui.KeyEscape {
				return false
			}
			u.manageEditing = ""
			u.manageDraft = ""
			return true
		})
	})
	ui.Divider(c)
}

func (u *uiApp) startManageEdit(key, current string) {
	u.manageEditing = key
	u.manageDraft = current
	u.manageConfirm = ""
}

func (u *uiApp) saveManaged(key string) {
	name := strings.TrimSpace(u.manageDraft)
	if name == "" {
		return
	}
	ctx := context.Background()
	var err error
	if strings.HasPrefix(key, "project:") {
		err = u.app.RenameProject(ctx, strings.TrimPrefix(key, "project:"), name)
	} else {
		err = u.app.RenameTag(ctx, strings.TrimPrefix(key, "tag:"), name)
	}
	if err != nil {
		u.fail(err)
		return
	}
	u.manageEditing = ""
	u.manageDraft = ""
	u.refreshManage()
}

func (u *uiApp) startManageConfirm(key string) {
	u.manageConfirm = key
	u.manageEditing = ""
}

func (u *uiApp) manageConfirmRow(c *ui.Context, key string) {
	danger := c.Theme().Danger
	title := u.t("app.delete_project_title")
	body := u.t("app.delete_project_body")
	if strings.HasPrefix(key, "tag:") {
		title = u.t("app.delete_tag_title")
		body = u.t("app.delete_tag_body")
	}
	card := ui.Column(c).AlignSelf(ui.Stretch).Padding(12).Gap(9).Radius(9).Background(danger.Alpha(0.07)).Border(1, danger.Alpha(0.22))
	card.Children(func() {
		ui.Column(c).Gap(2).Children(func() {
			ui.Text(c, title).FontSize(12).Bold()
			ui.Text(c, body).FontSize(10).TextColor(c.Theme().TextMuted)
		})
		ui.Row(c).Gap(6).AlignSelf(ui.End).Children(func() {
			if u.manageButton(c, u.t("app.cancel"), false).Clicked() {
				u.manageConfirm = ""
			}
			if u.manageButton(c, u.t("app.delete"), true).Clicked() {
				u.deleteManaged(key)
			}
		})
	})
	ui.Divider(c)
}

func (u *uiApp) manageButton(c *ui.Context, label string, danger bool) ui.Element {
	btn := ui.Row(c).Height(26).Padding(0, 10).Center().Radius(6).Cursor(ui.CursorPointer).Label(label)
	if danger {
		btn.Background(c.Theme().Danger)
		btn.Children(func() {
			ui.Text(c, label).FontSize(11).TextColor(ui.Hex("#ffffff"))
		})
	} else {
		btn.Background(c.Theme().Surface).Border(1, c.Theme().Border)
		btn.Children(func() {
			ui.Text(c, label).FontSize(11)
		})
	}
	return btn
}

func (u *uiApp) deleteManaged(key string) {
	ctx := context.Background()
	var err error
	if strings.HasPrefix(key, "project:") {
		err = u.app.DeleteProject(ctx, strings.TrimPrefix(key, "project:"))
	} else {
		err = u.app.DeleteTag(ctx, strings.TrimPrefix(key, "tag:"))
	}
	if err != nil {
		u.fail(err)
		return
	}
	u.manageConfirm = ""
	u.manageEditing = ""
	u.refreshManage()
}

func (u *uiApp) moveProject(id string, delta int) {
	if err := u.app.MoveProject(context.Background(), id, delta); err != nil {
		u.fail(err)
		return
	}
	u.refreshManage()
}

func (u *uiApp) moveTag(name string, delta int) {
	if err := u.app.MoveTag(context.Background(), name, delta); err != nil {
		u.fail(err)
		return
	}
	u.refreshManage()
}
