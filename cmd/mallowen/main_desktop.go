//go:build darwin || windows || linux

package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/markdown"
	"github.com/egoist/mygo/ui/richtext"
	"github.com/oneo-me/onevra/source/components"
	"github.com/oneo-me/onevra/source/icons/lucide"
	"github.com/oneo-me/onevra/source/shells/sidebar"

	"github.com/arkurl/Mallowen/internal/app"
	"github.com/arkurl/Mallowen/internal/attachments"
	"github.com/arkurl/Mallowen/internal/i18n"
	"github.com/arkurl/Mallowen/internal/platform"
	"github.com/arkurl/Mallowen/internal/reminders"
	"github.com/arkurl/Mallowen/internal/reminders/localnotify"
	"github.com/arkurl/Mallowen/internal/store/sqlite"
	apptheme "github.com/arkurl/Mallowen/internal/theme"
)

type uiApp struct {
	app         *app.App
	attachments *attachments.Service
	outline     ui.OutlineState[string]
	list        ui.ListState
	md          markdown.Options
	win         *mygo.Window
	closer      io.Closer
	settingsWin *mygo.Window

	bitsMu sync.Mutex
	bits   map[string]*ui.Bitmap

	newProject      string
	newProjectOpen  bool
	newTodo         string
	newChild        string
	subtaskOpen     bool
	confirmDelete   bool
	menuOpen        bool
	imageMenuOpen   bool
	settingsSection string

	draftTitle string
	draftFor   string
	due        time.Time
	reminderOn bool
	reminderAt time.Time
	titleTimer *time.Timer

	doc    *richtext.Document
	docFor string
}

func (u *uiApp) palette(c *ui.Context) *ui.Theme {
	dark := u.app.Settings.Dark(c.Theme().Dark)
	return apptheme.For(dark, u.app.Settings.Accent, u.app.Settings.Density)
}

func (u *uiApp) applyTheme() {
	switch u.app.Settings.Theme {
	case "dark":
		mygo.Theme.SetSource(mygo.ThemeDark)
	case "light":
		mygo.Theme.SetSource(mygo.ThemeLight)
	default:
		mygo.Theme.SetSource(mygo.ThemeSystem)
	}
}

func (u *uiApp) date(t time.Time) string {
	t = t.Local()
	datePart := t.Format("2006年1月2日")
	if u.app.Language == i18n.EN {
		datePart = t.Format("Jan 2, 2006")
	}
	switch u.app.Settings.DateFormat {
	case "iso":
		datePart = t.Format("2006-01-02")
	case "us":
		datePart = t.Format("Jan 2, 2006")
	}
	timePart := t.Format("15:04")
	if u.app.Settings.TimeFormat == "12" {
		timePart = t.Format("3:04 PM")
	}
	return datePart + " " + timePart
}

func (u *uiApp) dateOnly(t time.Time) string {
	full := u.date(t)
	if i := strings.LastIndex(full, " "); i >= 0 {
		return full[:i]
	}
	return full
}

func (u *uiApp) t(key string) string { return i18n.T(u.app.Language, key) }
func (u *uiApp) tf(key string, args ...any) string {
	return i18n.F(u.app.Language, key, args...)
}

func (u *uiApp) statusText() string {
	s := u.app.Status
	if s == "" {
		return ""
	}
	if strings.HasPrefix(s, "status.") || strings.HasPrefix(s, "app.") {
		return i18n.T(u.app.Language, s)
	}
	return s
}

func (u *uiApp) fail(err error) {
	if err == nil {
		return
	}
	if errors.Is(err, reminders.ErrDenied) {
		u.app.Status = "app.notifications_denied"
		return
	}
	u.app.Status = err.Error()
}

func (u *uiApp) syncDrafts() {
	sel := u.app.SelectedTodo
	if u.draftFor == sel {
		return
	}
	u.draftFor = sel
	u.docFor = sel
	u.subtaskOpen = false
	u.confirmDelete = false
	u.menuOpen = false
	u.imageMenuOpen = false
	u.doc = richtext.NewDocument(richtext.NewText(""))
	if t := u.app.Todo(sel); t != nil {
		u.draftTitle = t.Title
		if t.DueAt > 0 {
			u.due = time.UnixMicro(t.DueAt)
		} else {
			u.due = time.Now().Add(24 * time.Hour).Truncate(time.Minute)
		}
	} else {
		u.draftTitle = ""
		u.due = time.Now().Add(24 * time.Hour).Truncate(time.Minute)
	}
	if r := u.app.ReminderFor(sel); r != nil {
		u.reminderOn = true
		u.reminderAt = time.UnixMicro(r.FireAt)
	} else {
		u.reminderOn = false
		lead := time.Duration(u.app.Settings.ReminderLead) * time.Minute
		u.reminderAt = u.due.Add(-lead)
		if u.reminderAt.Before(time.Now()) {
			u.reminderAt = time.Now().Add(time.Hour).Truncate(time.Minute)
		}
	}
}

const attachmentPrefix = "mallowen://attachment/"

func (u *uiApp) loadImage(url string) (ui.ImageSource, error) {
	id, ok := strings.CutPrefix(url, attachmentPrefix)
	if !ok {
		return nil, fmt.Errorf("unknown image %q", url)
	}
	u.bitsMu.Lock()
	bm := u.bits[id]
	u.bitsMu.Unlock()
	if bm != nil {
		return bm, nil
	}
	_, data, err := u.attachments.Get(context.Background(), id)
	if err != nil {
		return nil, err
	}
	bm, err = ui.DecodeBitmap(data)
	if err != nil {
		return nil, err
	}
	u.bitsMu.Lock()
	u.bits[id] = bm
	u.bitsMu.Unlock()
	return bm, nil
}

func (u *uiApp) insertImage(data []byte, name string) {
	if u.doc == nil {
		return
	}
	encoded, w, h, err := attachments.Prepare(data)
	if err != nil {
		u.fail(err)
		return
	}
	a, err := u.attachments.Add(context.Background(), name, "image/jpeg", encoded, w, h)
	if err != nil {
		u.fail(err)
		return
	}
	bm, err := ui.DecodeBitmap(encoded)
	if err != nil {
		u.fail(err)
		return
	}
	width, height := float32(w), float32(h)
	if width > 320 {
		height = height * 320 / width
		width = 320
	}
	u.doc.InsertAttachment(&richtext.Attachment{
		Image: bm, Name: name, URL: attachmentPrefix + a.ID, Width: width, Height: height,
	})
	u.app.Status = "status.image_added"
}

func (u *uiApp) pickImage() {
	paths, err := mygo.Dialog.Open(mygo.OpenDialogOptions{
		Parent: u.win,
		Title:  u.t("app.dialog_add_image"),
		Filters: []mygo.FileFilter{{
			Name:       u.t("app.dialog_images"),
			Extensions: []string{"png", "jpg", "jpeg", "gif", "webp", "bmp"},
		}},
	})
	if err != nil {
		u.fail(err)
		return
	}
	if len(paths) == 0 {
		return
	}
	data, err := os.ReadFile(paths[0])
	if err != nil {
		u.fail(err)
		return
	}
	u.insertImage(data, filepath.Base(paths[0]))
}

func (u *uiApp) pasteImage() {
	data := mygo.Clipboard.ReadImage()
	if len(data) == 0 {
		u.app.Status = "status.no_image"
		return
	}
	u.insertImage(data, u.t("app.pasted_image"))
}

func (u *uiApp) addProject() {
	name := strings.TrimSpace(u.newProject)
	if name == "" {
		return
	}
	if err := u.app.AddProject(context.Background(), name); err != nil {
		u.fail(err)
		return
	}
	u.newProject = ""
	u.newProjectOpen = false
	u.draftFor = ""
}

func (u *uiApp) addRootTodo() {
	title := strings.TrimSpace(u.newTodo)
	if title == "" {
		return
	}
	if _, err := u.app.AddTodo(context.Background(), title, ""); err != nil {
		u.fail(err)
		return
	}
	u.newTodo = ""
	u.draftFor = ""
}

func (u *uiApp) addSubtask(parent string) {
	title := strings.TrimSpace(u.newChild)
	if title == "" {
		return
	}
	if _, err := u.app.AddTodo(context.Background(), title, parent); err != nil {
		u.fail(err)
		return
	}
	u.newChild = ""
	u.subtaskOpen = false
	u.draftFor = ""
}

func (u *uiApp) saveTitleNow(id, title string) {
	if strings.TrimSpace(title) == "" {
		return
	}
	if err := u.app.SetTitle(context.Background(), id, title); err != nil {
		u.fail(err)
	}
}

func (u *uiApp) scheduleTitleSave(id, title string) {
	if u.titleTimer != nil {
		u.titleTimer.Stop()
	}
	u.titleTimer = time.AfterFunc(450*time.Millisecond, func() {
		u.win.Update(func() { u.saveTitleNow(id, title) })
	})
}

func (u *uiApp) saveDue(id string) {
	if err := u.app.SetDue(context.Background(), id, u.due); err != nil {
		u.fail(err)
	}
}

func (u *uiApp) setReminder(todoID string, on bool) {
	ctx := context.Background()
	if !on {
		if err := u.app.ClearReminder(ctx, todoID); err != nil {
			u.fail(err)
			return
		}
		u.reminderOn = false
		return
	}
	if u.reminderAt.Before(time.Now()) {
		u.reminderAt = time.Now().Add(time.Hour).Truncate(time.Minute)
	}
	if err := u.app.SetReminder(ctx, todoID, u.reminderAt); err != nil {
		u.fail(err)
		u.reminderOn = false
		return
	}
	u.reminderOn = true
}

func (u *uiApp) saveReminder(todoID string) {
	if !u.reminderOn {
		return
	}
	if u.reminderAt.Before(time.Now()) {
		u.reminderAt = time.Now().Add(time.Hour).Truncate(time.Minute)
	}
	if err := u.app.SetReminder(context.Background(), todoID, u.reminderAt); err != nil {
		u.fail(err)
	}
}

func (u *uiApp) submitComment(todoID string) {
	body := u.doc.Text().Markdown()
	if strings.TrimSpace(body) == "" {
		return
	}
	if err := u.app.AddComment(context.Background(), todoID, body); err != nil {
		u.fail(err)
		return
	}
	u.doc = richtext.NewDocument(richtext.NewText(""))
}

func (u *uiApp) switchLanguage() {
	lang := i18n.EN
	if u.app.Language == i18n.EN {
		lang = i18n.ZH
	}
	if err := u.app.SetLanguage(context.Background(), lang); err != nil {
		u.fail(err)
		return
	}
	mygo.App.SetLocale(i18n.LocaleTag(lang))
}

func (u *uiApp) navItem(c *ui.Context, view app.ViewMode, icon func() *ui.SVG, label string, count int) {
	active := u.app.View == view
	if !u.app.Settings.ShowCounts {
		count = 0
	}
	row := ui.Row(c).AlignSelf(ui.Stretch).Height(30).Padding(0, 8).Gap(9).Radius(7)
	if active {
		row.Background(c.Theme().Surface)
	}
	row.Children(func() {
		ic := components.Icon(c, icon).Size(15, 15)
		if active {
			ic.TextColor(c.Theme().Accent)
		} else {
			ic.TextColor(c.Theme().TextMuted)
		}
		if active {
			ui.Text(c, label).FontSize(12.5).Bold()
		} else {
			ui.Text(c, label).FontSize(12.5)
		}
		ui.Spacer(c)
		if count > 0 {
			ui.Text(c, fmt.Sprint(count)).FontSize(10).TextColor(c.Theme().TextMuted)
		}
	})
	row.OnClick(func() {
		if err := u.app.OpenView(context.Background(), view); err != nil {
			u.fail(err)
		}
		u.draftFor = ""
	})
}

func projectDot(c *ui.Context, i int) ui.Element {
	colors := []ui.Color{
		c.Theme().Accent,
		ui.Hex("#b07923"),
		ui.Hex("#4d6f9c"),
		ui.Hex("#a34f68"),
		c.Theme().TextMuted,
	}
	return ui.Column(c).Width(7).Height(7).Radius(4).Background(colors[i%len(colors)])
}

func (u *uiApp) chip(c *ui.Context, icon func() *ui.SVG, text string, accent bool) ui.Element {
	row := ui.Row(c).Height(20).Padding(0, 6).Gap(4).Radius(5).Background(c.Theme().Surface)
	if accent {
		row.Background(c.Theme().Accent.Alpha(0.12))
	}
	row.Children(func() {
		if icon != nil {
			ic := components.Icon(c, icon).Size(10, 10).TextColor(c.Theme().TextMuted)
			if accent {
				ic.TextColor(c.Theme().Accent)
			}
		}
		ui.Text(c, text).FontSize(9.5).TextColor(c.Theme().TextMuted)
	})
	return row
}

func (u *uiApp) iconButton(c *ui.Context, icon func() *ui.SVG, label string) ui.Element {
	e := ui.Button(c, "").Width(28).Height(28).Padding(0).Radius(7).Label(label)
	e.Children(func() {
		components.Icon(c, icon).Size(14, 14).TextColor(c.Theme().TextMuted)
	})
	return e
}

func (u *uiApp) left(c *ui.Context) {
	top := sidebar.HeaderHeight(c) + 12
	ui.Column(c).Fill().Padding(top, 12, 12, 12).Gap(4).Children(func() {
		ui.Row(c).Gap(9).Padding(0, 6, 10, 6).Children(func() {
			mark := ui.Column(c).Width(28).Height(28).Center().Radius(8).Background(c.Theme().Accent)
			mark.Children(func() {
				ui.Text(c, "M").FontSize(13).Bold().TextColor(c.Theme().AccentText)
			})
			ui.Column(c).Gap(1).Children(func() {
				ui.Text(c, "Mallowen").FontSize(14).Bold()
				ui.Text(c, "LOCAL-FIRST").FontSize(8.5).TextColor(c.Theme().TextMuted)
			})
		})
		search := ui.Row(c).AlignSelf(ui.Stretch).Height(30).Padding(0, 9).Gap(8).Radius(8).Background(c.Theme().Surface)
		search.Children(func() {
			components.Icon(c, lucide.Search).Size(13, 13).TextColor(c.Theme().TextMuted)
			ui.Text(c, u.t("app.search")).FontSize(11.5).TextColor(c.Theme().TextMuted)
		})
		search.Padding(0, 9)

		ui.Column(c).Gap(2).Padding(8, 0, 0, 0).Children(func() {
			u.navItem(c, app.ViewToday, lucide.CalendarDays, u.t("app.today"), u.app.Count(app.ViewToday))
			u.navItem(c, app.ViewUpcoming, lucide.CalendarRange, u.t("app.upcoming"), u.app.Count(app.ViewUpcoming))
			u.navItem(c, app.ViewInbox, lucide.Inbox, u.t("app.inbox"), u.app.Count(app.ViewInbox))
		})

		section := ui.Row(c).AlignSelf(ui.Stretch).Padding(16, 8, 4, 8)
		section.Children(func() {
			ui.Text(c, u.t("app.projects")).FontSize(9.5).Bold().TextColor(c.Theme().TextMuted)
			ui.Spacer(c)
			plus := ui.Button(c, "").Width(20).Height(20).Padding(0).Radius(5)
			plus.Children(func() { components.Icon(c, lucide.Plus).Size(12, 12).TextColor(c.Theme().TextMuted) })
			if plus.Clicked() {
				u.newProjectOpen = !u.newProjectOpen
			}
		})
		if u.newProjectOpen {
			ui.Row(c).Gap(6).Padding(0, 4, 6, 4).Children(func() {
				in := ui.TextInput(c, &u.newProject).Height(28).Grow(1)
				in.OnSubmit(u.addProject)
				if ui.Button(c, u.t("app.add")).Clicked() {
					u.addProject()
				}
			})
		}
		visibleProjects := 0
		for _, p := range u.app.Projects {
			if p.Name != "Inbox" && p.Name != "收件箱" {
				visibleProjects++
			}
		}
		if visibleProjects == 0 {
			ui.Text(c, u.t("app.no_projects")).FontSize(11).TextColor(c.Theme().TextMuted).Padding(0, 8)
		}
		for i, p := range u.app.Projects {
			if p.Name == "Inbox" || p.Name == "收件箱" {
				continue
			}
			item := ui.Row(c).AlignSelf(ui.Stretch).Height(28).Padding(0, 8).Gap(9).Radius(7)
			if p.ID == u.app.SelectedProject && u.app.View == app.ViewProject {
				item.Background(c.Theme().Accent.Alpha(0.10))
			}
			item.Children(func() {
				if u.app.Settings.ShowProjectColors {
					projectDot(c, i)
				}
				if p.ID == u.app.SelectedProject && u.app.View == app.ViewProject {
					ui.Text(c, p.Name).FontSize(12).Bold()
				} else {
					ui.Text(c, p.Name).FontSize(12)
				}
				ui.Spacer(c)
				if n := u.app.ProjectCount(p.ID); u.app.Settings.ShowCounts && n > 0 {
					ui.Text(c, fmt.Sprint(n)).FontSize(10).TextColor(c.Theme().TextMuted)
				}
			})
			item.OnClick(func() {
				if err := u.app.SelectProject(context.Background(), p.ID); err != nil {
					u.fail(err)
				}
				u.draftFor = ""
			})
		}

		ui.Spacer(c)
		sync := ui.Row(c).Padding(0, 8, 6, 8).Gap(7).Children(func() {
			ui.Column(c).Width(6).Height(6).Radius(3).Background(c.Theme().Accent)
			ui.Text(c, u.t("app.local_only")).FontSize(10).TextColor(c.Theme().TextMuted)
		})
		_ = sync
		settings := ui.Row(c).AlignSelf(ui.Stretch).Height(30).Padding(0, 8).Gap(8).Radius(7)
		settings.Children(func() {
			components.Icon(c, lucide.Settings).Size(14, 14).TextColor(c.Theme().TextMuted)
			ui.Text(c, u.t("app.settings")).FontSize(12)
		})
		settings.OnClick(u.openSettings)
		me := ui.Row(c).Padding(0, 8, 7, 8).Gap(8).Children(func() {
			avatar := ui.Column(c).Width(24).Height(24).Center().Radius(12).Background(c.Theme().SurfacePressed)
			avatar.Children(func() { ui.Text(c, "M").FontSize(9).Bold().TextColor(c.Theme().TextMuted) })
			ui.Text(c, u.t("app.me")).FontSize(12)
		})
		_ = me
	})
}

func (u *uiApp) viewTitle() string {
	switch u.app.View {
	case app.ViewToday:
		return u.t("app.today")
	case app.ViewUpcoming:
		return u.t("app.upcoming")
	case app.ViewInbox:
		return u.t("app.inbox")
	default:
		if p := u.app.Project(u.app.SelectedProject); p != nil {
			return p.Name
		}
		return u.t("app.all_todos")
	}
}

func (u *uiApp) viewSub() string {
	switch u.app.View {
	case app.ViewToday:
		return u.t("app.today_sub")
	case app.ViewUpcoming:
		return u.t("app.upcoming_sub")
	case app.ViewInbox:
		return u.t("app.inbox_sub")
	default:
		return u.t("app.project_sub")
	}
}

func (u *uiApp) content(c *ui.Context) {
	top := sidebar.HeaderHeight(c) + 12
	ui.Column(c).Fill().Padding(top, 24, 0, 24).Gap(12).Children(func() {
		header := ui.Row(c).AlignSelf(ui.Stretch).Gap(12)
		header.Children(func() {
			ui.Column(c).Gap(2).Children(func() {
				ui.Text(c, u.dateOnly(time.Now())).FontSize(9.5).Bold().TextColor(c.Theme().TextMuted)
				ui.Text(c, u.viewTitle()).FontSize(26).Bold()
				ui.Text(c, u.viewSub()).FontSize(11).TextColor(c.Theme().TextMuted)
			})
			ui.Spacer(c)
			u.iconButton(c, lucide.Search, u.t("app.search"))
		})
		summary := ui.Row(c).Gap(7).AlignSelf(ui.Stretch)
		summary.Children(func() {
			ui.Row(c).Height(22).Padding(0, 8).Gap(5).Radius(11).Background(c.Theme().Surface).Children(func() {
				ui.Text(c, u.tf("app.open_count", u.openCount())).FontSize(10).TextColor(c.Theme().TextMuted)
			})
			if n := u.overdueCount(); n > 0 {
				ui.Row(c).Height(22).Padding(0, 8).Gap(5).Radius(11).Background(ui.Hex("#a96f1c").Alpha(0.12)).Children(func() {
					ui.Text(c, u.tf("app.overdue_count", n)).FontSize(10).TextColor(ui.Hex("#a96f1c"))
				})
			}
		})
		quick := ui.Row(c).AlignSelf(ui.Stretch).Height(44).Padding(0, 12).Gap(10).Radius(11).Border(1, c.Theme().Border).Background(c.Theme().Surface)
		quick.Children(func() {
			plus := ui.Column(c).Width(22).Height(22).Center().Radius(6).Background(c.Theme().Accent.Alpha(0.12))
			plus.Children(func() { components.Icon(c, lucide.Plus).Size(12, 12).TextColor(c.Theme().Accent) })
			if u.newTodo == "" {
				ui.Text(c, u.t("app.add_task_hint")).FontSize(12).TextColor(c.Theme().TextMuted)
			}
			in := ui.TextInputBase(c, &u.newTodo).FontSize(12.5).Grow(1)
			in.OnSubmit(u.addRootTodo)
			ui.Text(c, "Enter").FontSize(9).TextColor(c.Theme().TextMuted)
		})
		if len(u.app.Todos) == 0 {
			ui.Text(c, u.t("app.no_tasks")).TextColor(c.Theme().TextMuted).Padding(12)
			return
		}
		if u.app.View.Flat() {
			u.list.Key = func(i int) any { return u.app.Todos[i].ID }
			ui.List(c, &u.list, len(u.app.Todos), func(i int) {
				u.row(c, u.app.Todos[i].ID)
			}).Grow(1)
		} else {
			ui.Outline(c, &u.outline, u.app.Roots(), u.app.Children, func(id string) {
				u.row(c, id)
			}).Grow(1)
		}
	})
}

func (u *uiApp) row(c *ui.Context, id string) {
	ctx := context.Background()
	t := u.app.Todo(id)
	if t == nil {
		return
	}
	done := t.Done()
	row := ui.Row(c).AlignSelf(ui.Stretch).Padding(7, 8).Radius(8).Gap(9)
	if id == u.app.SelectedTodo {
		row.Background(c.Theme().Accent.Alpha(0.10))
	}
	row.ContextMenu(func(m *ui.Menu) {
		if m.Item(u.t("app.add_subtask")).Chosen() {
			_ = u.app.SelectTodo(ctx, id)
			u.subtaskOpen = true
			u.draftFor = ""
		}
		if m.Item(u.t("app.delete_task")).Chosen() {
			if u.app.Settings.ConfirmDelete {
				u.confirmDelete = true
				_ = u.app.SelectTodo(ctx, id)
				u.draftFor = ""
			} else {
				_ = u.app.DeleteTodo(ctx, id)
			}
		}
	})
	row.Children(func() {
		box := ui.Button(c, "").Width(18).Height(18).Padding(0).Radius(9).Border(1.5, c.Theme().TextMuted.Alpha(0.55))
		if done {
			box.Background(c.Theme().Accent).Border(0, c.Theme().Accent)
			box.Children(func() {
				components.Icon(c, lucide.Check).Size(10, 10).TextColor(c.Theme().AccentText)
			})
		} else {
			box.Background(ui.RGBA(0, 0, 0, 0))
		}
		if box.Clicked() {
			if err := u.app.SetDone(ctx, id, !done); err != nil {
				u.fail(err)
			}
			return
		}
		ui.Column(c).Gap(4).Children(func() {
			title := t.Title
			if title == "" {
				title = "—"
			}
			text := ui.Text(c, title).FontSize(12.8).OnClick(func() {
				if err := u.app.SelectTodo(ctx, id); err != nil {
					u.fail(err)
				}
				u.outline.Open.Add(id)
			})
			if done {
				text.TextColor(c.Theme().TextMuted)
			}
			meta := ui.Row(c).Gap(4)
			meta.Children(func() {
				if t.DueAt > 0 {
					u.chip(c, lucide.Clock, u.date(time.UnixMicro(t.DueAt)), false)
				}
				if r := u.app.ReminderFor(id); r != nil {
					u.chip(c, lucide.Bell, u.date(time.UnixMicro(r.FireAt)), true)
				}
				if u.app.View.Flat() {
					if p := u.app.Project(t.ProjectID); p != nil && p.Name != "Inbox" && p.Name != "收件箱" {
						u.chip(c, lucide.Folder, p.Name, false)
					}
				}
			})
		})
	})
}

func (u *uiApp) openCount() int {
	n := 0
	for _, t := range u.app.Todos {
		if t.Status == 0 {
			n++
		}
	}
	return n
}

func (u *uiApp) overdueCount() int {
	n := 0
	now := time.Now()
	for _, t := range u.app.Todos {
		if t.Status == 0 && t.DueAt > 0 && time.UnixMicro(t.DueAt).Before(now) {
			n++
		}
	}
	return n
}

func (u *uiApp) detail(c *ui.Context) {
	u.syncDrafts()
	ctx := context.Background()
	top := sidebar.HeaderHeight(c) + 12
	t := u.app.Todo(u.app.SelectedTodo)
	ui.Scroll(c).Fill().Children(func() {
		ui.Column(c).Padding(top, 16, 16, 16).Gap(10).Children(func() {
			if t == nil {
				ui.Text(c, u.t("app.select_task")).TextColor(c.Theme().TextMuted)
				return
			}

			ui.Row(c).Gap(6).Children(func() {
				title := ui.TextInputBase(c, &u.draftTitle).FontSize(20).Bold().Grow(1)
				if title.Changed() {
					u.scheduleTitleSave(t.ID, u.draftTitle)
				}
				title.OnSubmit(func() {
					if u.titleTimer != nil {
						u.titleTimer.Stop()
					}
					u.saveTitleNow(t.ID, u.draftTitle)
				})
				more := u.iconButton(c, lucide.Ellipsis, u.t("app.more"))
				if more.Clicked() {
					u.menuOpen = !u.menuOpen
				}
				ui.Popover(c, more, &u.menuOpen, func() {
					ui.Column(c).Padding(6).Gap(2).Children(func() {
						if ui.Button(c, u.t("app.test_reminder")).Clicked() {
							u.menuOpen = false
							if err := u.app.TestReminder(ctx, t.ID); err != nil {
								u.fail(err)
							} else {
								u.app.Status = "status.test_sent"
							}
						}
						if ui.Button(c, u.t("app.delete_task")).Clicked() {
							u.menuOpen = false
							if u.app.Settings.ConfirmDelete {
								u.confirmDelete = true
							} else {
								if err := u.app.DeleteTodo(ctx, t.ID); err != nil {
									u.fail(err)
								}
								u.draftFor = ""
							}
						}
					})
				})
			})

			ui.Text(c, u.t("app.due")).FontSize(11).TextColor(c.Theme().TextMuted)
			ui.Row(c).Gap(6).AlignSelf(ui.Stretch).Children(func() {
				date := ui.DateInput(c, &u.due).Grow(1)
				timeInput := ui.TimeInput(c, &u.due).Grow(1)
				if date.Changed() || timeInput.Changed() {
					u.saveDue(t.ID)
				}
			})

			on := u.reminderOn
			if ui.Checkbox(c, &on, u.t("app.reminder")).Changed() {
				u.setReminder(t.ID, on)
			}
			if u.reminderOn {
				ui.Row(c).Gap(6).AlignSelf(ui.Stretch).Children(func() {
					date := ui.DateInput(c, &u.reminderAt).Grow(1)
					timeInput := ui.TimeInput(c, &u.reminderAt).Grow(1)
					if date.Changed() || timeInput.Changed() {
						u.saveReminder(t.ID)
					}
				})
			}

			ui.Divider(c)
			ui.Text(c, "+ "+u.t("app.add_subtask")).FontSize(12).TextColor(c.Theme().Accent).OnClick(func() {
				u.subtaskOpen = !u.subtaskOpen
			})
			if u.subtaskOpen {
				in := ui.TextInput(c, &u.newChild).Height(28).AlignSelf(ui.Stretch)
				in.OnSubmit(func() { u.addSubtask(t.ID) })
			}
			if u.confirmDelete {
				ui.Text(c, u.t("app.confirm_delete")).FontSize(12)
				ui.Row(c).Gap(6).Children(func() {
					if ui.Button(c, u.t("app.delete_task")).Clicked() {
						u.confirmDelete = false
						if err := u.app.DeleteTodo(ctx, t.ID); err != nil {
							u.fail(err)
						}
						u.draftFor = ""
					}
					if ui.Button(c, u.t("app.cancel")).Clicked() {
						u.confirmDelete = false
					}
				})
			}

			ui.Divider(c)
			ui.Text(c, fmt.Sprintf("%s (%d)", u.t("app.comments"), len(u.app.Comments))).Bold()
			if len(u.app.Comments) == 0 {
				ui.Text(c, u.t("app.no_comments")).FontSize(12).TextColor(c.Theme().TextMuted)
			}
			for _, cm := range u.app.Comments {
				card := ui.Column(c).AlignSelf(ui.Stretch).Padding(8).Gap(4).Background(c.Theme().Surface).Radius(8)
				card.ContextMenu(func(m *ui.Menu) {
					if m.Item(u.t("app.delete_comment")).Chosen() {
						if err := u.app.DeleteComment(ctx, cm.ID); err != nil {
							u.fail(err)
						}
					}
				})
				card.Children(func() {
					ui.Text(c, u.date(time.UnixMicro(cm.CreatedAt))).FontSize(10).TextColor(c.Theme().TextMuted)
					markdown.View(c, cm.BodyMD, &u.md)
				})
			}

			richtext.Editor(c, u.doc, richtext.EditorOptions{
				Placeholder: u.t("app.comment_hint"),
			}).MinHeight(100).AlignSelf(ui.Stretch)
			ui.Row(c).Gap(6).Children(func() {
				image := ui.Button(c, u.t("app.image"))
				if image.Clicked() {
					u.imageMenuOpen = !u.imageMenuOpen
				}
				ui.Popover(c, image, &u.imageMenuOpen, func() {
					ui.Column(c).Padding(6).Gap(2).Children(func() {
						if ui.Button(c, u.t("app.choose_image")).Clicked() {
							u.imageMenuOpen = false
							u.pickImage()
						}
						if ui.Button(c, u.t("app.paste_image")).Clicked() {
							u.imageMenuOpen = false
							u.pasteImage()
						}
					})
				})
				ui.Spacer(c)
				if ui.Button(c, u.t("app.send")).Clicked() {
					u.submitComment(t.ID)
				}
			})
			if s := u.statusText(); s != "" {
				ui.Text(c, s).FontSize(11).TextColor(c.Theme().TextMuted)
			}
		})
	})
}

func main() {
	envHome := os.Getenv("HOME")
	realHome := platform.RealHome()

	mygo.App.WhenReady(func() {
		ctx := context.Background()
		mygoDir, err := mygo.App.Path(mygo.PathUserData)
		if err != nil {
			log.Fatal(err)
		}
		base := filepath.Base(mygoDir)
		dir := mygoDir
		if realDir, derr := platform.UserDataDir(base); derr == nil {
			dir = realDir
			mygo.App.SetPath(mygo.PathHome, realHome)
			mygo.App.SetPath(mygo.PathAppData, filepath.Join(realHome, "Library", "Application Support"))
			mygo.App.SetPath(mygo.PathUserData, realDir)
			mygo.App.SetPath(mygo.PathCache, filepath.Join(realHome, "Library", "Caches", base))
			mygo.App.SetPath(mygo.PathLogs, filepath.Join(realHome, "Library", "Logs", base))
		}
		if envHome != "" && realHome != "" && envHome != realHome {
			oldDir := filepath.Join(envHome, "Library", "Application Support", base)
			if merr := platform.Migrate(oldDir, dir); merr != nil {
				log.Printf("data migration: %v", merr)
				if _, statErr := os.Stat(filepath.Join(dir, "mallowen.db")); statErr != nil {
					if _, oldErr := os.Stat(filepath.Join(oldDir, "mallowen.db")); oldErr == nil {
						dir = oldDir
					}
				}
			}
		}
		st, err := sqlite.Open(ctx, filepath.Join(dir, "mallowen.db"))
		if err != nil {
			log.Fatal(err)
		}

		var win *mygo.Window
		notify := func(it reminders.Item) {
			n := mygo.NewNotification(mygo.NotificationOptions{Title: it.Title, Body: it.Body})
			if win != nil {
				win.Update(func() { _ = n.Show() })
			} else {
				_ = n.Show()
			}
		}
		var native reminders.Native
		if sched, nerr := localnotify.NewScheduler(); nerr == nil {
			native = sched
		} else {
			log.Println("local notifications:", nerr)
		}
		svc := reminders.NewService(native, reminders.New(notify))
		a, err := app.New(ctx, st, svc)
		if err != nil {
			log.Fatal(err)
		}
		mygo.App.SetLocale(i18n.LocaleTag(a.Language))

		atts, err := attachments.New(st, filepath.Join(dir, "blobs"))
		if err != nil {
			log.Fatal(err)
		}
		u := &uiApp{app: a, attachments: atts, bits: map[string]*ui.Bitmap{}, settingsSection: "general"}
		u.md.LoadImage = u.loadImage
		u.applyTheme()

		shell := sidebar.NewShell(sidebar.ShellOptions{
			Title:         "Mallowen",
			Width:         1220,
			Height:        800,
			MinWidth:      900,
			MinHeight:     600,
			StateKey:      "main",
			Theme:         u.palette,
			LeftWidth:     236,
			LeftMinWidth:  210,
			LeftMaxWidth:  280,
			Left:          u.left,
			Content:       u.content,
			Right:         u.detail,
			RightWidth:    360,
			RightMinWidth: 280,
			RightMaxWidth: 520,
		})
		win = shell.Window()
		u.win = win
		u.closer = svc.OnOpen(func(todoID string) {
			win.Update(func() { _ = a.OpenTodo(context.Background(), todoID) })
		})
		if todo, _ := a.PendingNotification(ctx); todo != "" {
			_ = a.OpenTodo(ctx, todo)
		}
		win.OnClosed(func() {
			_ = st.Close()
			mygo.App.Quit()
		})
	})
	if err := mygo.App.Run(); err != nil {
		log.Fatal(err)
	}
}
