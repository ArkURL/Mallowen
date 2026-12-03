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
	"github.com/oneo-me/onevra/source/shells/sidebar"
	"github.com/oneo-me/onevra/source/theme"

	"github.com/arkurl/Mallowen/internal/app"
	"github.com/arkurl/Mallowen/internal/attachments"
	"github.com/arkurl/Mallowen/internal/i18n"
	"github.com/arkurl/Mallowen/internal/reminders"
	"github.com/arkurl/Mallowen/internal/reminders/localnotify"
	"github.com/arkurl/Mallowen/internal/store/sqlite"
)

type uiApp struct {
	app         *app.App
	attachments *attachments.Service
	outline     ui.OutlineState[string]
	md          markdown.Options
	win         *mygo.Window
	closer      io.Closer

	bitsMu sync.Mutex
	bits   map[string]*ui.Bitmap

	newProject     string
	newProjectOpen bool
	newTodo        string
	newChild       string
	subtaskOpen    bool
	confirmDelete  bool
	menuOpen       bool
	imageMenuOpen  bool

	draftTitle string
	draftFor   string
	due        time.Time
	reminderOn bool
	reminderAt time.Time
	titleTimer *time.Timer

	doc    *richtext.Document
	docFor string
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
		u.reminderAt = u.due.Add(time.Hour)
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

func (u *uiApp) left(c *ui.Context) {
	ctx := context.Background()
	top := sidebar.HeaderHeight(c) + 12
	ui.Column(c).Fill().Padding(top, 14, 14, 14).Gap(6).Children(func() {
		ui.Row(c).Children(func() {
			ui.Text(c, "Mallowen").FontSize(20).Bold()
			ui.Spacer(c)
			if ui.Button(c, "+").Width(26).Clicked() {
				u.newProjectOpen = !u.newProjectOpen
			}
		})
		if u.newProjectOpen {
			ui.Row(c).Gap(6).Children(func() {
				in := ui.TextInput(c, &u.newProject).Height(28).Grow(1)
				in.OnSubmit(u.addProject)
				if ui.Button(c, u.t("app.add")).Clicked() {
					u.addProject()
				}
			})
		}
		ui.Text(c, u.t("app.projects")).FontSize(11).TextColor(c.Theme().TextMuted).Padding(4, 2, 0, 2)
		for _, p := range u.app.Projects {
			item := ui.Row(c).AlignSelf(ui.Stretch).Padding(6, 8).Radius(6)
			if p.ID == u.app.SelectedProject {
				item.Background(c.Theme().Accent.Alpha(0.12))
			}
			item.Children(func() {
				if p.ID == u.app.SelectedProject {
					ui.Text(c, p.Name).Bold()
				} else {
					ui.Text(c, p.Name)
				}
			})
			item.OnClick(func() {
				if err := u.app.SelectProject(ctx, p.ID); err != nil {
					u.fail(err)
				}
				u.draftFor = ""
			})
		}
		ui.Spacer(c)
		ui.Text(c, u.t("app.switch_language")).FontSize(12).TextColor(c.Theme().Accent).OnClick(u.switchLanguage)
	})
}

func (u *uiApp) content(c *ui.Context) {
	top := sidebar.HeaderHeight(c) + 12
	ui.Column(c).Fill().Padding(top, 20, 20, 20).Gap(8).Children(func() {
		ui.Row(c).Children(func() {
			name := u.t("app.all_todos")
			if p := u.app.Project(u.app.SelectedProject); p != nil {
				name = p.Name
			}
			ui.Text(c, name).FontSize(24).Bold()
			ui.Spacer(c)
			ui.Text(c, u.tf("app.open_count", u.openCount())).TextColor(c.Theme().TextMuted)
		})
		ui.Text(c, u.t("app.add_task_hint")).FontSize(11).TextColor(c.Theme().TextMuted)
		in := ui.TextInput(c, &u.newTodo).Height(34).AlignSelf(ui.Stretch)
		in.OnSubmit(u.addRootTodo)
		if len(u.app.Todos) == 0 {
			ui.Text(c, u.t("app.no_tasks")).TextColor(c.Theme().TextMuted).Padding(12)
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
	row := ui.Row(c).AlignSelf(ui.Stretch).Padding(4, 6).Radius(6).Gap(8)
	if id == u.app.SelectedTodo {
		row.Background(c.Theme().Accent.Alpha(0.08))
	}
	row.Children(func() {
		if ui.Checkbox(c, &done, "").Changed() {
			if err := u.app.SetDone(ctx, id, done); err != nil {
				u.fail(err)
			}
			return
		}
		title := t.Title
		if title == "" {
			title = "—"
		}
		text := ui.Text(c, title).OnClick(func() {
			if err := u.app.SelectTodo(ctx, id); err != nil {
				u.fail(err)
			}
			u.outline.Open.Add(id)
		})
		if t.Done() {
			text.TextColor(c.Theme().TextMuted)
		}
		if t.DueAt > 0 {
			ui.Spacer(c)
			ui.Text(c, i18n.Date(u.app.Language, time.UnixMicro(t.DueAt))).FontSize(11).TextColor(c.Theme().TextMuted)
		}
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
				more := ui.Button(c, "⋯").Width(28)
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
							u.confirmDelete = true
						}
					})
				})
			})

			ui.Text(c, u.t("app.due")).FontSize(11).TextColor(c.Theme().TextMuted)
			changed := ui.DateInput(c, &u.due).Changed()
			changed = ui.TimeInput(c, &u.due).Changed() || changed
			if changed {
				u.saveDue(t.ID)
			}

			on := u.reminderOn
			if ui.Checkbox(c, &on, u.t("app.reminder")).Changed() {
				u.setReminder(t.ID, on)
			}
			if u.reminderOn {
				rchanged := ui.DateInput(c, &u.reminderAt).Changed()
				rchanged = ui.TimeInput(c, &u.reminderAt).Changed() || rchanged
				if rchanged {
					u.saveReminder(t.ID)
				}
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
					ui.Text(c, i18n.Date(u.app.Language, time.UnixMicro(cm.CreatedAt))).FontSize(10).TextColor(c.Theme().TextMuted)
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
	mygo.App.WhenReady(func() {
		ctx := context.Background()
		dir, err := mygo.App.Path(mygo.PathUserData)
		if err != nil {
			log.Fatal(err)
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
		u := &uiApp{app: a, attachments: atts, bits: map[string]*ui.Bitmap{}}
		u.md.LoadImage = u.loadImage

		shell := sidebar.NewShell(sidebar.ShellOptions{
			Title:         "Mallowen",
			Width:         1220,
			Height:        800,
			MinWidth:      900,
			MinHeight:     600,
			StateKey:      "main",
			Theme:         theme.Onevra,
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
