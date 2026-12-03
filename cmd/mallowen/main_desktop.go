//go:build darwin || windows || linux

package main

import (
	"context"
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

	newProject string
	newTodo    string
	newChild   string

	draftTitle  string
	draftFor    string
	due         time.Time
	reminderAt  time.Time
	reminderFor string

	doc    *richtext.Document
	docFor string
}

func (u *uiApp) syncDrafts() {
	sel := u.app.SelectedTodo
	if u.draftFor == sel {
		return
	}
	u.draftFor = sel
	u.docFor = sel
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
	u.reminderFor = sel
	if r := u.app.ReminderFor(sel); r != nil {
		u.reminderAt = time.UnixMicro(r.FireAt)
	} else {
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
		u.app.Status = "Image: " + err.Error()
		return
	}
	a, err := u.attachments.Add(context.Background(), name, "image/jpeg", encoded, w, h)
	if err != nil {
		u.app.Status = "Image: " + err.Error()
		return
	}
	bm, err := ui.DecodeBitmap(encoded)
	if err != nil {
		u.app.Status = "Image: " + err.Error()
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
	u.app.Status = "Image added to comment"
}

func (u *uiApp) pickImage() {
	paths, err := mygo.Dialog.Open(mygo.OpenDialogOptions{
		Parent: u.win,
		Title:  "Add image",
		Filters: []mygo.FileFilter{{
			Name:       "Images",
			Extensions: []string{"png", "jpg", "jpeg", "gif", "webp", "bmp"},
		}},
	})
	if err != nil {
		u.app.Status = err.Error()
		return
	}
	if len(paths) == 0 {
		return
	}
	data, err := os.ReadFile(paths[0])
	if err != nil {
		u.app.Status = err.Error()
		return
	}
	u.insertImage(data, filepath.Base(paths[0]))
}

func (u *uiApp) pasteImage() {
	data := mygo.Clipboard.ReadImage()
	if len(data) == 0 {
		u.app.Status = "No image on the clipboard"
		return
	}
	u.insertImage(data, "Pasted image")
}

func (u *uiApp) left(c *ui.Context) {
	ctx := context.Background()
	top := sidebar.HeaderHeight(c) + 12
	ui.Column(c).Fill().Padding(top, 14, 14, 14).Gap(8).Children(func() {
		ui.Text(c, "Mallowen").FontSize(20).Bold()
		ui.Text(c, "Projects").TextColor(c.Theme().TextMuted).Padding(4, 0, 0, 0)
		for _, p := range u.app.Projects {
			label := p.Name
			if p.ID == u.app.SelectedProject {
				label = "• " + label
			}
			if ui.Button(c, label).Clicked() {
				if err := u.app.SelectProject(ctx, p.ID); err != nil {
					u.app.Status = err.Error()
				}
				u.draftFor = ""
			}
		}
		ui.Spacer(c)
		ui.TextInput(c, &u.newProject).Grow(1)
		if ui.Button(c, "New project").Clicked() && u.newProject != "" {
			if err := u.app.AddProject(ctx, u.newProject); err != nil {
				u.app.Status = err.Error()
			} else {
				u.newProject = ""
				u.draftFor = ""
			}
		}
		if u.app.Status != "" {
			ui.Text(c, u.app.Status).TextColor(c.Theme().TextMuted).FontSize(11)
		}
	})
}

func (u *uiApp) content(c *ui.Context) {
	ctx := context.Background()
	top := sidebar.HeaderHeight(c) + 12
	ui.Column(c).Fill().Padding(top, 20, 20, 20).Gap(10).Children(func() {
		ui.Row(c).Gap(8).Children(func() {
			name := "All todos"
			if p := u.app.Project(u.app.SelectedProject); p != nil {
				name = p.Name
			}
			ui.Text(c, name).FontSize(24).Bold()
			ui.Spacer(c)
			ui.Text(c, fmt.Sprintf("%d open", u.openCount())).TextColor(c.Theme().TextMuted)
		})
		ui.Row(c).Gap(8).Children(func() {
			ui.TextInput(c, &u.newTodo).Grow(1)
			if ui.PrimaryButton(c, "Add todo").Clicked() && u.newTodo != "" {
				if _, err := u.app.AddTodo(ctx, u.newTodo, ""); err != nil {
					u.app.Status = err.Error()
				} else {
					u.newTodo = ""
					u.draftFor = ""
				}
			}
		})
		if len(u.app.Todos) == 0 {
			ui.Text(c, "No todos yet. Add one above.").TextColor(c.Theme().TextMuted).Padding(12)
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
	ui.Row(c).Gap(8).Children(func() {
		if ui.Checkbox(c, &done, "").Changed() {
			if err := u.app.SetDone(ctx, id, done); err != nil {
				u.app.Status = err.Error()
			}
			return
		}
		title := t.Title
		if t.Done() {
			title = "✓ " + title
		}
		if ui.Button(c, title).Clicked() {
			if err := u.app.SelectTodo(ctx, id); err != nil {
				u.app.Status = err.Error()
			}
			u.outline.Open.Add(id)
		}
		if t.DueAt > 0 {
			ui.Text(c, time.UnixMicro(t.DueAt).Format("Jan 2 15:04")).TextColor(c.Theme().TextMuted).FontSize(11)
		}
		if id == u.app.SelectedTodo {
			ui.Text(c, "•").TextColor(c.Theme().Accent)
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
	ui.Scroll(c).Fill().Children(func() {
		ui.Column(c).Padding(top, 16, 16, 16).Gap(10).Children(func() {
			ui.Text(c, "Details").FontSize(18).Bold()
			t := u.app.Todo(u.app.SelectedTodo)
			if t == nil {
				ui.Text(c, "Select a todo to edit it.").TextColor(c.Theme().TextMuted)
				return
			}
			ui.Field(c, "Title", func() { ui.TextInput(c, &u.draftTitle) })
			if ui.Button(c, "Save title").Clicked() {
				if err := u.app.SetTitle(ctx, t.ID, u.draftTitle); err != nil {
					u.app.Status = err.Error()
				}
			}
			ui.Field(c, "Due", func() {
				ui.Row(c).Gap(8).Children(func() {
					ui.DateInput(c, &u.due)
					ui.TimeInput(c, &u.due)
				})
			})
			if ui.Button(c, "Save due date").Clicked() {
				if err := u.app.SetDue(ctx, t.ID, u.due); err != nil {
					u.app.Status = err.Error()
				}
			}

			ui.Divider(c)
			ui.Text(c, "Reminder").Bold()
			if r := u.app.ReminderFor(t.ID); r != nil {
				ui.Text(c, "Scheduled for "+time.UnixMicro(r.FireAt).Format("Jan 2 15:04")).TextColor(c.Theme().TextMuted)
				if ui.Button(c, "Clear reminder").Clicked() {
					if err := u.app.ClearReminder(ctx, t.ID); err != nil {
						u.app.Status = err.Error()
					}
					u.draftFor = ""
				}
			} else {
				ui.Text(c, "No reminder scheduled.").TextColor(c.Theme().TextMuted)
			}
			ui.Field(c, "Remind at", func() {
				ui.Row(c).Gap(8).Children(func() {
					ui.DateInput(c, &u.reminderAt)
					ui.TimeInput(c, &u.reminderAt)
				})
			})
			ui.Row(c).Gap(8).Children(func() {
				if ui.PrimaryButton(c, "Set reminder").Clicked() {
					if err := u.app.SetReminder(ctx, t.ID, u.reminderAt); err != nil {
						u.app.Status = err.Error()
					}
					u.draftFor = ""
				}
				if ui.Button(c, "Test (5s)").Clicked() {
					if err := u.app.TestReminder(ctx, t.ID); err != nil {
						u.app.Status = err.Error()
					} else {
						u.app.Status = "Test notification in 5 seconds"
					}
				}
			})

			ui.Divider(c)
			ui.Text(c, "Add a subtask").Bold()
			ui.Row(c).Gap(8).Children(func() {
				ui.TextInput(c, &u.newChild).Grow(1)
				if ui.Button(c, "Add").Clicked() && u.newChild != "" {
					if _, err := u.app.AddTodo(ctx, u.newChild, t.ID); err != nil {
						u.app.Status = err.Error()
					} else {
						u.newChild = ""
						u.draftFor = ""
					}
				}
			})
			if ui.Button(c, "Delete todo").Clicked() {
				if err := u.app.DeleteTodo(ctx, t.ID); err != nil {
					u.app.Status = err.Error()
				}
				u.draftFor = ""
				return
			}

			ui.Divider(c)
			ui.Text(c, fmt.Sprintf("Comments (%d)", len(u.app.Comments))).Bold()
			for _, cm := range u.app.Comments {
				ui.Column(c).Padding(8).Gap(4).Background(c.Theme().Surface).Radius(8).Children(func() {
					ui.Text(c, time.UnixMicro(cm.CreatedAt).Format("Jan 2 15:04")).FontSize(11).TextColor(c.Theme().TextMuted)
					markdown.View(c, cm.BodyMD, &u.md)
					if ui.Button(c, "Delete").Clicked() {
						if err := u.app.DeleteComment(ctx, cm.ID); err != nil {
							u.app.Status = err.Error()
						}
					}
				})
			}
			ui.Text(c, "New comment").Bold()
			ui.Row(c).Gap(8).Children(func() {
				if ui.Button(c, "Add image").Clicked() {
					u.pickImage()
				}
				if ui.Button(c, "Paste image").Clicked() {
					u.pasteImage()
				}
			})
			richtext.Editor(c, u.doc, richtext.EditorOptions{
				Placeholder: "Write a comment…",
			}).MinHeight(120)
			if ui.PrimaryButton(c, "Add comment").Clicked() {
				body := u.doc.Text().Markdown()
				if err := u.app.AddComment(ctx, t.ID, body); err != nil {
					u.app.Status = err.Error()
				} else {
					u.doc = richtext.NewDocument(richtext.NewText(""))
				}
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
