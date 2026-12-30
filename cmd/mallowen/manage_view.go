package main

import (
	"context"
	"fmt"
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
		u.manageEditDraft = ""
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
	// Escape cancels a rename, and closes the window otherwise, unless the
	// composer holds the keyboard: there Escape takes the text away first.
	if u.manageWin != nil {
		if u.manageEditing != "" {
			c.OnWindowShortcut(0, ui.KeyEscape, u.cancelManageEdit)
		} else if !u.manageInputFocus {
			c.OnWindowShortcut(0, ui.KeyEscape, func() { u.manageWin.Close() })
		}
	}
	ui.Column(c).Fill().Background(u.panelColor(c)).Padding(22, 24, 18).Gap(14).Children(func() {
		head := ui.Row(c).AlignSelf(ui.Stretch).Gap(10)
		head.Children(func() {
			mark := ui.Column(c).Width(30).Height(30).Center().Radius(9).Background(c.Theme().Accent.Alpha(0.12))
			mark.Children(func() { components.Icon(c, lucide.FolderCog).Size(15, 15).TextColor(c.Theme().Accent) })
			ui.Text(c, u.t("app.manage")).FontSize(22).Bold()
		})
		tabs := []string{u.t("app.projects"), u.t("app.tags"), u.t("app.archived")}
		idx := u.manageTab
		if idx < 0 || idx >= len(tabs) {
			idx = 0
		}
		if ui.Segmented(c, &idx, tabs...).Changed() {
			u.manageTab = idx
			u.manageEditing = ""
			u.manageConfirm = ""
			u.manageDraft = ""
			u.manageEditDraft = ""
		}
		if u.manageTab != 2 {
			u.manageComposer(c)
		}
		card := ui.Column(c).Grow(1).AlignSelf(ui.Stretch).Background(c.Theme().Surface).Border(1, c.Theme().Border).Radius(12).Padding(4, 4)
		card.Children(func() {
			ui.Scroll(c).Grow(1).AlignSelf(ui.Stretch).Scrollbars(u.scrollBarsOn()).ScrollbarStyle(u.scrollbarStyle(c)).HandleInput(u.scrollInput).Children(func() {
				ui.Column(c).Children(func() {
					switch u.manageTab {
					case 1:
						u.manageTags(c)
					case 2:
						u.manageArchived(c)
					default:
						u.manageProjects(c)
					}
				})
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
	row := ui.Row(c).AlignSelf(ui.Stretch).Height(44).Padding(6, 6).Gap(8).Background(c.Theme().Surface).Border(1, c.Theme().Border).Radius(10)
	row.Children(func() {
		plus := ui.Button(c, "").Width(28).Height(28).Padding(0).Radius(7).Background(c.Theme().Accent.Alpha(0.12)).Label(u.t("app.add"))
		plus.Children(func() { components.Icon(c, lucide.Plus).Size(13, 13).TextColor(c.Theme().Accent) })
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
	if u.manageTab == 2 {
		return
	}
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
		if !isInboxProjectName(p.Name) && p.ArchivedAt == 0 {
			visible = append(visible, p)
		}
	}
	if len(visible) == 0 {
		ui.Column(c).AlignSelf(ui.Stretch).Center().Gap(8).Padding(36, 10).Children(func() {
			components.Icon(c, lucide.Folder).Size(24, 24).TextColor(c.Theme().TextMuted.Alpha(0.7))
			ui.Text(c, u.t("app.no_projects")).FontSize(11).TextColor(c.Theme().TextMuted)
		})
		return
	}
	for _, p := range visible {
		key := "project:" + p.ID
		if u.manageEditing == key {
			u.manageEditRow(c, key, func() { u.projectColorSwatch(c, p.ID, p.Name) })
			continue
		}
		if u.manageConfirm == key {
			u.manageConfirmRow(c, key)
			continue
		}
		row := ui.Row(c).AlignSelf(ui.Stretch).Height(44).Padding(8, 10).Gap(9).Radius(8)
		row.Key(key)
		archiving := p.ID == u.archivingProject
		if archiving {
			row.Opacity(1 - 0.75*archiveProgress(u.archivingAt))
			row.Background(c.Theme().Accent.Alpha(0.12))
		} else if row.Hovered() {
			row.Background(c.Theme().Surface)
		}
		row.Children(func() {
			u.projectColorSwatch(c, p.ID, p.Name)
			ui.Column(c).Grow(1).Gap(1).Children(func() {
				ui.Text(c, p.Name).FontSize(12.5)
				ui.Text(c, u.tf("app.task_count", u.app.ProjectCount(p.ID))).FontSize(9.5).TextColor(c.Theme().TextMuted)
			})
			if u.app.ProjectColor(p.ID) != "" {
				if u.iconButton(c, lucide.RotateCcw, u.t("app.project_color_reset")).Clicked() {
					u.resetProjectColor(p.ID)
				}
			}
			if u.iconButton(c, lucide.ChevronUp, u.t("app.move_up")).Clicked() {
				u.moveProject(p.ID, -1)
			}
			if u.iconButton(c, lucide.ChevronDown, u.t("app.move_down")).Clicked() {
				u.moveProject(p.ID, 1)
			}
			if u.iconButton(c, lucide.Pencil, u.t("app.rename")).Clicked() {
				u.startManageEdit(key, p.Name)
			}
			if u.iconButton(c, lucide.Archive, u.t("app.archive_project")).Clicked() {
				u.startArchiveProject(p.ID)
			}
			if u.iconButton(c, lucide.Trash, u.t("app.delete")).Clicked() {
				u.startManageConfirm(key)
			}
		})
		ui.Divider(c)
	}
}

func (u *uiApp) manageArchived(c *ui.Context) {
	archived := u.app.ArchivedProjects()
	ui.Row(c).AlignSelf(ui.Stretch).Padding(10, 12).Gap(8).Children(func() {
		components.Icon(c, lucide.Archive).Size(14, 14).TextColor(c.Theme().TextMuted)
		ui.Text(c, u.tf("app.archived_count", len(archived))).FontSize(11).Bold().TextColor(c.Theme().TextMuted)
	})
	if len(archived) == 0 {
		ui.Column(c).AlignSelf(ui.Stretch).Center().Gap(8).Padding(36, 10).Children(func() {
			components.Icon(c, lucide.Archive).Size(24, 24).TextColor(c.Theme().TextMuted.Alpha(0.7))
			ui.Text(c, u.t("app.archived_empty")).FontSize(11).TextColor(c.Theme().TextMuted)
		})
		return
	}
	for _, p := range archived {
		row := ui.Row(c).AlignSelf(ui.Stretch).Height(44).Padding(8, 10).Gap(9).Radius(8)
		row.Key("archived:" + p.ID)
		if row.Hovered() {
			row.Background(c.Theme().Surface)
		}
		row.Children(func() {
			u.projectColorSwatch(c, p.ID, p.Name)
			ui.Column(c).Grow(1).Gap(1).Children(func() {
				ui.Text(c, p.Name).FontSize(12.5).SingleLine()
				ui.Text(c, u.tf("app.task_count", u.app.ProjectCount(p.ID))).FontSize(9.5).TextColor(c.Theme().TextMuted)
			})
			if u.iconButton(c, lucide.FolderOpen, u.t("app.open_project")).Clicked() {
				if err := u.app.SelectProject(context.Background(), p.ID); err != nil {
					u.fail(err)
				} else {
					if u.manageWin != nil {
						u.manageWin.Close()
					}
					if u.win != nil {
						u.win.Invalidate()
					}
				}
				u.search = ""
				u.draftFor = ""
			}
			if u.iconButton(c, lucide.ArchiveRestore, u.t("app.restore_project")).Clicked() {
				u.unarchiveProject(p.ID)
			}
		})
		ui.Divider(c)
	}
}

func (u *uiApp) manageTags(c *ui.Context) {
	tags := u.app.Tags()
	if len(tags) == 0 {
		ui.Column(c).AlignSelf(ui.Stretch).Center().Gap(8).Padding(36, 10).Children(func() {
			components.Icon(c, lucide.Tag).Size(24, 24).TextColor(c.Theme().TextMuted.Alpha(0.7))
			ui.Text(c, u.t("app.no_tags")).FontSize(11).TextColor(c.Theme().TextMuted)
		})
		return
	}
	for _, tag := range tags {
		key := "tag:" + tag
		if u.manageEditing == key {
			u.manageEditRow(c, key, func() { u.tagColorSwatch(c, tag) })
			continue
		}
		if u.manageConfirm == key {
			u.manageConfirmRow(c, key)
			continue
		}
		row := ui.Row(c).AlignSelf(ui.Stretch).Height(44).Padding(8, 10).Gap(9).Radius(8)
		row.Key(key)
		if row.Hovered() {
			row.Background(c.Theme().Surface)
		}
		row.Children(func() {
			u.tagColorSwatch(c, tag)
			ui.Column(c).Grow(1).Gap(1).Children(func() {
				ui.Text(c, tag).FontSize(12.5).SingleLine()
				ui.Text(c, u.tf("app.task_count", u.app.TagCount(tag))).FontSize(9.5).TextColor(c.Theme().TextMuted)
			})
			if u.app.TagColor(tag) != "" {
				if u.iconButton(c, lucide.RotateCcw, u.t("app.tag_color_reset")).Clicked() {
					u.resetTagColor(tag)
				}
			}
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

// colorSwatch is the compact dot project and tag rows show: a wider
// invisible target around a small dot of the color, which opens the picker.
func (u *uiApp) colorSwatch(c *ui.Context, color *ui.Color, label string, save func(string) error) ui.Element {
	picker := components.ColorPicker(c, color)
	picker.Size(24, 24).Padding(8).Background(ui.Transparent).Border(0, ui.Transparent).Radius(4).Label(label)
	if picker.Changed() {
		if err := save(tagHex(*color)); err != nil {
			u.fail(err)
		} else if u.win != nil {
			// The manage window redraws for the picker itself; the main
			// window's dots and chips need the invalidation.
			u.win.Invalidate()
		}
	}
	return picker.Element
}

// tagColorSwatch edits a tag's color.
func (u *uiApp) tagColorSwatch(c *ui.Context, tag string) ui.Element {
	color := u.tagColorDraft(c, tag)
	return u.colorSwatch(c, color, u.t("app.tag_color")+": "+tag, func(hex string) error {
		return u.app.SetTagColor(context.Background(), tag, hex)
	})
}

// projectColorSwatch edits a project's color.
func (u *uiApp) projectColorSwatch(c *ui.Context, id, name string) ui.Element {
	color := u.projectColorDraft(c, id)
	return u.colorSwatch(c, color, u.t("app.project_color")+": "+name, func(hex string) error {
		return u.app.SetProjectColor(context.Background(), id, hex)
	})
}

// tagHex writes a color as the hex the settings keep.
func tagHex(color ui.Color) string {
	if color.A < 255 {
		return fmt.Sprintf("#%02x%02x%02x%02x", color.R, color.G, color.B, color.A)
	}
	return fmt.Sprintf("#%02x%02x%02x", color.R, color.G, color.B)
}

// resetTagColor returns a tag to its automatic color.
func (u *uiApp) resetTagColor(tag string) {
	delete(u.tagColorDrafts, tag)
	if err := u.app.SetTagColor(context.Background(), tag, ""); err != nil {
		u.fail(err)
		return
	}
	u.refreshManage()
}

// resetProjectColor returns a project to its automatic color.
func (u *uiApp) resetProjectColor(id string) {
	delete(u.projectColorDrafts, id)
	if err := u.app.SetProjectColor(context.Background(), id, ""); err != nil {
		u.fail(err)
		return
	}
	u.refreshManage()
}

// tagColorDraft keeps one color per tag for the picker, so an open picker
// keeps its place across frames instead of reading the saved color anew.
func (u *uiApp) tagColorDraft(c *ui.Context, tag string) *ui.Color {
	if u.tagColorDrafts == nil {
		u.tagColorDrafts = make(map[string]*ui.Color)
	}
	if color := u.tagColorDrafts[tag]; color != nil {
		return color
	}
	color := u.tagColor(c, tag)
	u.tagColorDrafts[tag] = &color
	return &color
}

// projectColorDraft keeps one color per project for the picker.
func (u *uiApp) projectColorDraft(c *ui.Context, id string) *ui.Color {
	if u.projectColorDrafts == nil {
		u.projectColorDrafts = make(map[string]*ui.Color)
	}
	if color := u.projectColorDrafts[id]; color != nil {
		return color
	}
	color := u.projectColor(c, id)
	u.projectColorDrafts[id] = &color
	return &color
}

func (u *uiApp) manageEditRow(c *ui.Context, key string, leading func()) {
	row := ui.Row(c).AlignSelf(ui.Stretch).Height(44).Padding(8, 10).Gap(9).Radius(8)
	row.Background(c.Theme().Accent.Alpha(0.05))
	row.Children(func() {
		leading()
		in := ui.TextInput(c, &u.manageEditDraft).Height(30).Grow(1)
		in.AutoFocus()
		in.OnSubmit(func() { u.saveManaged(key) })
		in.OnTextKey(func(k ui.TextKey) bool {
			if k.Key != ui.KeyEscape {
				return false
			}
			u.cancelManageEdit()
			return true
		})
	})
	ui.Divider(c)
}

func (u *uiApp) cancelManageEdit() {
	u.manageEditing = ""
	u.manageEditDraft = ""
}

func (u *uiApp) startManageEdit(key, current string) {
	u.manageEditing = key
	u.manageEditDraft = current
	u.manageConfirm = ""
}

func (u *uiApp) saveManaged(key string) {
	name := strings.TrimSpace(u.manageEditDraft)
	if name == "" {
		return
	}
	ctx := context.Background()
	var err error
	if strings.HasPrefix(key, "project:") {
		err = u.app.RenameProject(ctx, strings.TrimPrefix(key, "project:"), name)
	} else {
		old := strings.TrimPrefix(key, "tag:")
		err = u.app.RenameTag(ctx, old, name)
		if err == nil {
			delete(u.tagColorDrafts, old)
			delete(u.tagColorDrafts, name)
		}
	}
	if err != nil {
		u.fail(err)
		return
	}
	u.manageEditing = ""
	u.manageEditDraft = ""
	u.refreshManage()
}

func (u *uiApp) startManageConfirm(key string) {
	u.manageConfirm = key
	u.manageEditing = ""
	u.manageEditDraft = ""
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
		id := strings.TrimPrefix(key, "project:")
		err = u.app.DeleteProject(ctx, id)
		if err == nil {
			delete(u.projectColorDrafts, id)
		}
	} else {
		tag := strings.TrimPrefix(key, "tag:")
		err = u.app.DeleteTag(ctx, tag)
		if err == nil {
			delete(u.tagColorDrafts, tag)
		}
	}
	if err != nil {
		u.fail(err)
		return
	}
	u.manageConfirm = ""
	u.manageEditing = ""
	u.manageEditDraft = ""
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
