//go:build darwin || windows || linux

package main

import (
	"bytes"
	"context"
	"image"
	"image/color"
	"image/png"
	"os"
	"path/filepath"
	"testing"
	"time"

	mygoi18n "github.com/egoist/mygo/i18n"
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/richtext"

	"github.com/arkurl/Mallowen/internal/app"
	"github.com/arkurl/Mallowen/internal/attachments"
	"github.com/arkurl/Mallowen/internal/store/sqlite"
)

func previewUI(t *testing.T) *uiApp {
	t.Helper()
	ctx := context.Background()
	st, err := sqlite.Open(ctx, filepath.Join(t.TempDir(), "preview.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })
	a, err := app.New(ctx, st, nil)
	if err != nil {
		t.Fatal(err)
	}
	svc, err := attachments.New(st, filepath.Join(t.TempDir(), "blobs"))
	if err != nil {
		t.Fatal(err)
	}
	a.SetAttachments(svc)
	u := &uiApp{app: a, attachments: svc, bits: map[string]*ui.Bitmap{}, settingsSection: "general", secrets: &memorySecrets{}}
	u.md.LoadImage = u.loadImage
	for _, name := range []string{"产品发布", "个人"} {
		if err := a.AddProject(ctx, name); err != nil {
			t.Fatal(err)
		}
	}
	a.OpenView(ctx, app.ViewToday)
	titles := []string{
		"完成设置面板的信息架构",
		"把提醒的默认提前量写进设置",
		"确认深色模式的对比度",
		"写一篇关于 local-first 的设计说明",
	}
	var first string
	for i, title := range titles {
		id, err := a.AddTodo(ctx, title, "")
		if err != nil {
			t.Fatal(err)
		}
		if i == 0 {
			first = id
			if err := a.SetReminder(ctx, id, time.Now().Add(2*time.Hour)); err != nil {
				t.Fatal(err)
			}
		}
		due := time.Now().Add(time.Duration(i+1) * time.Hour).Truncate(time.Minute)
		if err := a.SetDue(ctx, id, due); err != nil {
			t.Fatal(err)
		}
	}
	if err := a.AddComment(ctx, first, "参考了 Arc 和 Things 的设置结构，左侧分类、右侧单页滚动。"); err != nil {
		t.Fatal(err)
	}
	overdue, err := a.AddTodo(ctx, "整理上周的会议记录", "")
	if err != nil {
		t.Fatal(err)
	}
	if err := a.SetDue(ctx, overdue, time.Now().Add(-26*time.Hour)); err != nil {
		t.Fatal(err)
	}
	finished, err := a.AddTodo(ctx, "确认这版配色", "")
	if err != nil {
		t.Fatal(err)
	}
	if err := a.SetDue(ctx, finished, time.Now()); err != nil {
		t.Fatal(err)
	}
	if err := a.SetDone(ctx, finished, true); err != nil {
		t.Fatal(err)
	}
	tagByTitle := map[string]string{
		"完成设置面板的信息架构":   "设计",
		"把提醒的默认提前量写进设置": "设置",
		"确认深色模式的对比度":    "设计",
		"准备下周的团队例会":     "会议",
		"整理阅读清单":        "阅读",
		"规划下个版本":        "规划",
	}
	for _, todo := range a.Todos {
		if tag, ok := tagByTitle[todo.Title]; ok {
			if err := a.SetTags(ctx, todo.ID, []string{tag}); err != nil {
				t.Fatal(err)
			}
		}
	}
	for i, title := range []string{"准备下周的团队例会", "整理阅读清单", "规划下个版本"} {
		id, err := a.AddTodo(ctx, title, "")
		if err != nil {
			t.Fatal(err)
		}
		if err := a.SetDue(ctx, id, defaultDueToday().AddDate(0, 0, i*2+1)); err != nil {
			t.Fatal(err)
		}
	}
	if err := a.SelectTodo(ctx, first); err != nil {
		t.Fatal(err)
	}
	return u
}

func (u *uiApp) previewView(c *ui.Context) {
	c.SetTheme(u.palette(c))
	th := c.Theme()
	ui.Row(c).Fill().Background(th.Background).Children(func() {
		ui.Column(c).Width(236).AlignSelf(ui.Stretch).Children(func() { u.left(c) })
		ui.Column(c).Grow(1).AlignSelf(ui.Stretch).Children(func() { u.content(c) })
		ui.Column(c).Width(360).AlignSelf(ui.Stretch).Children(func() { u.detail(c) })
	})
}

func styleTester(tt *ui.Tester) {
	tt.SetLocale("zh-Hans")
	tt.SetRegion(mygoi18n.Region{Locale: "zh-Hans", FirstWeekday: time.Monday, HourCycle: 24})
}

func savePreview(t *testing.T, tt *ui.Tester, path string) {
	t.Helper()
	img := tt.Image()
	if img == nil {
		t.Fatal("no frame")
	}
	f, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	if err := png.Encode(f, img); err != nil {
		t.Fatal(err)
	}
}

func TestPreview(t *testing.T) {
	if os.Getenv("MALLOWEN_PREVIEW") == "" {
		t.Skip("set MALLOWEN_PREVIEW=1 to write previews")
	}
	u := previewUI(t)
	tt := ui.NewTester(u.previewView, 1340, 840)
	styleTester(tt)
	savePreview(t, tt, "/tmp/mallowen-app.png")
	tt.SetDark(true)
	tt.Frame()
	savePreview(t, tt, "/tmp/mallowen-app-dark.png")

	u.settingsSection = "general"
	st := ui.NewTester(u.settingsView, 980, 700)
	styleTester(st)
	savePreview(t, st, "/tmp/mallowen-settings-go.png")
	u.app.OpenView(context.Background(), app.ViewUpcoming)
	up := ui.NewTester(u.previewView, 1340, 840)
	styleTester(up)
	savePreview(t, up, "/tmp/mallowen-upcoming.png")
	up.SetDark(true)
	up.Frame()
	savePreview(t, up, "/tmp/mallowen-upcoming-dark.png")

	u.upcomingDay = 2
	u.app.QuickDue = dayDue(u.upcomingDays()[1])
	upd := ui.NewTester(u.previewView, 1340, 840)
	styleTester(upd)
	savePreview(t, upd, "/tmp/mallowen-upcoming-day.png")

	u.app.OpenView(context.Background(), app.ViewToday)
	u.upcomingDay = 0
	u.app.QuickDue = time.Time{}

	st.SetDark(true)
	st.Frame()
	savePreview(t, st, "/tmp/mallowen-settings-dark.png")

	u.loadActivity()
	av := ui.NewTester(u.activityView, 560, 660)
	styleTester(av)
	savePreview(t, av, "/tmp/mallowen-activity.png")
	av.SetDark(true)
	av.Frame()
	savePreview(t, av, "/tmp/mallowen-activity-dark.png")

	u.app.OpenView(context.Background(), app.ViewInbox)
	u.groupByTag = true
	bt := ui.NewTester(u.previewView, 1340, 840)
	styleTester(bt)
	savePreview(t, bt, "/tmp/mallowen-board.png")
	u.groupByTag = false
	ib := ui.NewTester(u.previewView, 1340, 840)
	styleTester(ib)
	savePreview(t, ib, "/tmp/mallowen-inbox.png")

	u.app.OpenView(context.Background(), app.ViewToday)
	if len(u.app.Todos) > 0 {
		if err := u.app.SelectTodo(context.Background(), u.app.Todos[0].ID); err != nil {
			t.Fatal(err)
		}
	}
	dc := ui.NewTester(u.previewView, 1340, 840)
	styleTester(dc)
	dc.Frame()
	u.confirmDelete = true
	dc.Frame()
	savePreview(t, dc, "/tmp/mallowen-delete-confirm.png")
	dc.SetDark(true)
	dc.Frame()
	savePreview(t, dc, "/tmp/mallowen-delete-confirm-dark.png")
	dc.SetDark(false)
	u.confirmDelete = false

	if len(u.app.Todos) > 0 {
		rect, ok := dc.Find(u.app.Todos[0].Title)
		if ok {
			dc.RightClickAt(rect.X+rect.W/2, rect.Y+rect.H/2)
			dc.Frame()
			savePreview(t, dc, "/tmp/mallowen-row-menu.png")
			dc.CloseMenu()
		}
	}

	pg := previewUI(t)
	pgt := ui.NewTester(pg.previewView, 1340, 840)
	styleTester(pgt)
	pgt.Frame()
	pg.spotlight.open = true
	pg.spotlight.query = "设计"
	pg.spotlight.dirty = true
	pgt.Frame()
	savePreview(t, pgt, "/tmp/mallowen-palette.png")

	uc := previewUI(t)
	cp := ui.NewTester(uc.previewView, 1340, 840)
	styleTester(cp)
	cp.Frame()
	if len(uc.app.Comments) > 0 {
		uc.startCommentEdit(uc.app.Comments[0])
	}
	cp.Frame()
	savePreview(t, cp, "/tmp/mallowen-comment-edit.png")

	umi := previewUI(t)
	mi := ui.NewTester(umi.previewView, 1340, 840)
	styleTester(mi)
	mi.Frame()
	img := image.NewRGBA(image.Rect(0, 0, 240, 120))
	for y := 0; y < 120; y++ {
		for x := 0; x < 240; x++ {
			img.Set(x, y, color.RGBA{R: 240, G: 140, B: 60, A: 255})
		}
	}
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err == nil {
		umi.syncDrafts()
		if umi.insertImage(umi.doc, buf.Bytes(), "粘贴的图片") {
			md := umi.doc.Text().Markdown()
			umi.doc = richtext.NewDocument(richtext.ParseMarkdown("接到安排：https://example.com" + md + "转发给同事处理。"))
			umi.submitComment(umi.app.SelectedTodo)
			mi.Frame()
			mi.Frame()
			savePreview(t, mi, "/tmp/mallowen-comment-mixed.png")
		}
	}

	u.settingsSection = "shortcuts"
	sh := ui.NewTester(u.settingsView, 980, 700)
	styleTester(sh)
	savePreview(t, sh, "/tmp/mallowen-settings-shortcuts.png")

	tu := previewUI(t)
	tm := ui.NewTester(tu.previewView, 1340, 840)
	styleTester(tm)
	tm.Frame()
	if err := tm.Click("添加标签"); err == nil {
		tm.Frame()
		savePreview(t, tm, "/tmp/mallowen-tag-menu.png")
		tm.CloseMenu()
	}

	u.settingsSection = "appearance"
	sa := ui.NewTester(u.settingsView, 980, 700)
	styleTester(sa)
	savePreview(t, sa, "/tmp/mallowen-settings-appearance.png")

	u.settingsSection = "data"
	sd := ui.NewTester(u.settingsView, 980, 700)
	styleTester(sd)
	savePreview(t, sd, "/tmp/mallowen-settings-data.png")

	u.settingsSection = "notifications"
	sn := ui.NewTester(u.settingsView, 980, 700)
	styleTester(sn)
	savePreview(t, sn, "/tmp/mallowen-settings-notifications.png")

	u.settingsSection = "behavior"
	sb := ui.NewTester(u.settingsView, 980, 700)
	styleTester(sb)
	savePreview(t, sb, "/tmp/mallowen-settings-behavior.png")

	if err := u.app.Search(context.Background(), "设置"); err != nil {
		t.Fatal(err)
	}
	u.search = "设置"
	stt := ui.NewTester(u.previewView, 1340, 840)
	styleTester(stt)
	savePreview(t, stt, "/tmp/mallowen-search.png")

	ctx := context.Background()
	est, err := sqlite.Open(ctx, filepath.Join(t.TempDir(), "empty.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer est.Close()
	ea, err := app.New(ctx, est, nil)
	if err != nil {
		t.Fatal(err)
	}
	eu := &uiApp{app: ea, bits: map[string]*ui.Bitmap{}}
	et := ui.NewTester(eu.previewView, 1340, 840)
	styleTester(et)
	savePreview(t, et, "/tmp/mallowen-empty.png")

	if err := ea.OpenView(ctx, app.ViewInbox); err != nil {
		t.Fatal(err)
	}
	ei := ui.NewTester(eu.previewView, 1340, 840)
	styleTester(ei)
	savePreview(t, ei, "/tmp/mallowen-inbox-empty.png")

	u3 := previewUI(t)
	u3.newProjectOpen = true
	u3.newProject = "新项目"
	np := ui.NewTester(u3.previewView, 1340, 840)
	styleTester(np)
	savePreview(t, np, "/tmp/mallowen-newproject.png")

	np.Frame()
	u3.tagOpen = true
	u3.tagDraft = "设计"
	np.Frame()
	savePreview(t, np, "/tmp/mallowen-taginput.png")

	u4 := previewUI(t)
	u4.newProjectOpen = true
	npe := ui.NewTester(u4.previewView, 1340, 840)
	styleTester(npe)
	savePreview(t, npe, "/tmp/mallowen-newproject-empty.png")

	u5 := previewUI(t)
	u5.app.Settings.ShowCompletedView = true
	if err := u5.app.OpenView(ctx, app.ViewCompleted); err != nil {
		t.Fatal(err)
	}
	cv := ui.NewTester(u5.previewView, 1340, 840)
	styleTester(cv)
	savePreview(t, cv, "/tmp/mallowen-completed.png")

	um := previewUI(t)
	mp := ui.NewTester(um.manageView, 640, 700)
	styleTester(mp)
	savePreview(t, mp, "/tmp/mallowen-manage-projects.png")
	um.manageTab = 1
	mp.Frame()
	savePreview(t, mp, "/tmp/mallowen-manage-tags.png")

	u6 := previewUI(t)
	sv := ui.NewTester(u6.previewView, 1340, 840)
	styleTester(sv)
	sv.Frame()
	u6.subtaskOpen = true
	sv.Frame()
	savePreview(t, sv, "/tmp/mallowen-subtask.png")

	u7 := previewUI(t)
	co := ui.NewTester(u7.previewView, 1340, 840)
	styleTester(co)
	co.Frame()
	if len(u7.app.Todos) > 0 {
		u7.completingID = u7.app.Todos[0].ID
		u7.completingAt = time.Now().Add(-completeDuration / 2)
		co.Frame()
		savePreview(t, co, "/tmp/mallowen-completing.png")
	}
}
