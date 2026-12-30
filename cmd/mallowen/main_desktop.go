//go:build darwin || windows || linux

package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/arkurl/Mallowen/internal/ui/sidebar"
	"github.com/egoist/mygo"
	_ "github.com/egoist/mygo/locales/zh-Hans"
	"github.com/egoist/mygo/transfer"
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/markdown"
	"github.com/egoist/mygo/ui/markdown/parser"
	"github.com/egoist/mygo/ui/mobile"
	"github.com/egoist/mygo/ui/richtext"
	"github.com/oneo-me/onevra/source/components"
	"github.com/oneo-me/onevra/source/icons/lucide"

	"github.com/arkurl/Mallowen/internal/app"
	"github.com/arkurl/Mallowen/internal/attachments"
	"github.com/arkurl/Mallowen/internal/domain"
	"github.com/arkurl/Mallowen/internal/i18n"
	"github.com/arkurl/Mallowen/internal/platform"
	"github.com/arkurl/Mallowen/internal/reminders"
	"github.com/arkurl/Mallowen/internal/reminders/localnotify"
	"github.com/arkurl/Mallowen/internal/shortcuts"
	"github.com/arkurl/Mallowen/internal/store/sqlite"
	apptheme "github.com/arkurl/Mallowen/internal/theme"
)

type uiApp struct {
	app               *app.App
	attachments       *attachments.Service
	outline           ui.OutlineState[string]
	list              ui.ListState
	projectList       ui.ListState
	win               *mygo.Window
	shell             *sidebar.Shell
	closer            io.Closer
	settingsWin       *mygo.Window
	settingsLoading   bool
	settingsWarm      bool
	updateVersion     string
	updateTimer       *time.Timer
	secrets           secretStore
	syncToken         string
	syncURLDraft      string
	syncTokenDraft    string
	syncDraftLoaded   bool
	syncBusy          bool
	syncError         string
	syncLast          time.Time
	syncTimer         *time.Timer
	syncRetry         *time.Timer
	syncGen           int
	syncFailures      int
	syncAuth          bool
	syncManual        bool
	syncDelay         time.Duration
	syncPoll          time.Duration
	pairMode          string
	pairURL           string
	pairID            string
	pairCode          string
	pairPublic        string
	pairClaimToken    string
	pairExpires       time.Time
	pairStatus        string
	pairClaimer       string
	pairClaimerOS     string
	pairClaimerKey    string
	pairFrozen        bool
	pairSAS           string
	pairError         string
	pairBusy          bool
	pairGen           int
	pairJoinCode      string
	pairPoll          time.Duration
	devices           []pairedDevice
	devicesBusy       bool
	devicesLoaded     bool
	devicesError      string
	deviceEditing     string
	deviceDraft       string
	pairQR            *ui.Bitmap
	pairQRKey         string
	pendingOps        int
	syncNotice        string
	activityWin       *mygo.Window
	activity          []app.Activity
	activityToday     bool
	activityProject   string
	manageWin         *mygo.Window
	manageTab         int
	manageEditing     string
	manageDraft       string
	manageEditDraft   string
	manageConfirm     string
	manageInputFocus  bool
	completedRange    int
	completedProject  string
	completedSet      map[string]bool
	completedChildren map[string][]string

	bitsMu sync.Mutex
	bits   map[string]*ui.Bitmap

	search      string
	focusSearch bool

	newProject          string
	newProjectOpen      bool
	newTodo             string
	newChild            string
	upcomingDay         int
	tagOpen             bool
	tagDraft            string
	tagColorDrafts      map[string]*ui.Color
	projectColorDrafts  map[string]*ui.Color
	groupByTag          bool
	boardMode           bool
	boardGroup          map[string]bool
	focusTodoRow        bool
	focusTodoRowScroll  bool
	subtaskOpen         bool
	confirmDelete       bool
	agentInstalling     bool
	agentInstallErr     string
	agentSkillTarget    string
	emailLoaded         bool
	emailLoading        bool
	emailSaving         bool
	emailError          string
	emailNotice         string
	emailEnabled        bool
	emailVerified       bool
	emailServerReady    bool
	emailFrom           string
	emailRecipient      string
	emailSavedRecipient string
	emailContentMode    string
	emailVerifySent     bool
	emailCode           string
	emailSendingCode    bool
	emailTesting        bool
	emailSyncing        bool
	emailSyncQueued     bool
	emailPending        int
	emailNext           int64
	wxLoaded            bool
	wxLoading           bool
	wxSaving            bool
	wxError             string
	wxNotice            string
	wxEnabled           bool
	wxServerReady       bool
	wxSPTConfigured     bool
	wxSPTHint           string
	wxSPT               string
	wxContentMode       string
	wxTesting           bool
	settingsSection     string
	navBack             []string
	navForward          []string
	menu                *mygo.Menu
	menuItems           map[string]*mygo.MenuItem
	menuLabels          map[string]string
	menuEnabled         map[string]bool
	menuChecked         map[string]bool
	pendingUI           func(*ui.Context)
	undoAction          func()
	undoGen             int
	undoToastID         string

	completingID            string
	completingAt            time.Time
	completeGen             int
	deletingID              string
	deletingAt              time.Time
	deleteGen               int
	archivingProject        string
	archivingAt             time.Time
	archiveGen              int
	focusNewProject         bool
	focusTag                bool
	focusSubtask            bool
	titleEditing            bool
	focusTitle              bool
	recordingShortcut       string
	shortcutPending         string
	spotlight               searchState
	quickAdd                quickAddState
	md                      markdown.Options
	previewImage            string
	previewImageAlt         string
	previewStarted          bool
	previewClosing          bool
	clipPreviews            map[string][]byte
	commentEditID           string
	commentEditDoc          *richtext.Document
	commentEditFocus        bool
	commentsScroll          ui.ScrollState
	scroll                  scrollState
	todayTimeline           bool
	todayTimelineScroll     ui.ScrollState
	todayTimelinePending    bool
	upcomingTimelineScroll  ui.ScrollState
	upcomingTimelinePending bool
	commentFollow           bool
	commentFollowAt         time.Time
	commentFollowMaxY       float32
	commentBounds           map[string]ui.Rect
	commentSlides           map[string]commentSlide
	commentAnimGen          int
	swipe                   map[string]*mobile.SwipeState

	draftTitle          string
	draftFor            string
	titleDateOffText    string
	titleDates          map[string]time.Time
	newTodoDateOffText  string
	newChildDateOffText string
	titleSelStart       int
	titleSelEnd         int
	newTodoSelStart     int
	newTodoSelEnd       int
	newChildSelStart    int
	newChildSelEnd      int
	due                 time.Time
	reminderOn          bool
	reminderLead        int
	titleTimer          *time.Timer

	doc    *richtext.Document
	docFor string
}

// panelColor is the quiet fill behind the sidebar and the detail panel.
func (u *uiApp) panelColor(c *ui.Context) ui.Color {
	dark := u.app.Settings.Dark(c.Theme().Dark)
	return apptheme.ColorsFor(u.app.Settings.Palette, dark).Panel
}

func (u *uiApp) palette(c *ui.Context) *ui.Theme {
	dark := u.app.Settings.Dark(c.Theme().Dark)
	return apptheme.For(u.app.Settings.Palette, dark, u.app.Settings.Accent, u.app.Settings.Density)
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

func sameDay(a, b time.Time) bool {
	ay, am, ad := a.Date()
	by, bm, bd := b.Date()
	return ay == by && am == bm && ad == bd
}

func defaultDue(day time.Time) time.Time {
	y, m, d := day.Date()
	return time.Date(y, m, d, 8, 0, 0, 0, day.Location())
}

func defaultDueToday() time.Time {
	now := time.Now()
	due := now.Add(time.Hour)
	eod := time.Date(now.Year(), now.Month(), now.Day(), 23, 59, 59, 0, now.Location())
	if due.After(eod) {
		return eod
	}
	return due
}

// allDayDue recognizes date-only due values: 08:00 is the current default,
// while 23:59 is kept for todos written before that default changed.
func allDayDue(t time.Time) bool {
	return (t.Hour() == 8 && t.Minute() == 0) || (t.Hour() == 23 && t.Minute() == 59)
}

// dueOnDate applies a new day to a due value. A date-only value keeps the
// 08:00 default on the new day; an explicit time of day is preserved.
func dueOnDate(prev, next time.Time) time.Time {
	if allDayDue(prev) {
		return defaultDue(next)
	}
	return next
}

// reminderLeadOptions are the lead choices offered for a reminder.
var reminderLeadOptions = []int{0, 5, 10, 30, 60, 1440}

// reminderFireAt returns when a reminder with lead minutes before due fires.
// A task without a due date reminds an hour from now; a lead that already
// passed also falls back to an hour from now.
func reminderFireAt(due time.Time, lead int, now time.Time) time.Time {
	if due.IsZero() {
		return now.Add(time.Hour).Truncate(time.Minute)
	}
	at := due.Add(-time.Duration(lead) * time.Minute)
	if !at.After(now) {
		return now.Add(time.Hour).Truncate(time.Minute)
	}
	return at
}

func (u *uiApp) defaultReminderLead() int {
	lead := u.app.Settings.ReminderLead
	for _, v := range reminderLeadOptions {
		if v == lead {
			return lead
		}
	}
	return 10
}

func (u *uiApp) reminderLeadFor(t *domain.Todo, r *domain.Reminder) int {
	fallback := u.defaultReminderLead()
	if t == nil || t.DueAt == 0 || r == nil {
		return fallback
	}
	diff := int(time.UnixMicro(t.DueAt).Sub(time.UnixMicro(r.FireAt)).Round(time.Minute) / time.Minute)
	for _, v := range reminderLeadOptions {
		if v == diff {
			return v
		}
	}
	return fallback
}

func (u *uiApp) reminderLeadLabel(min int) string {
	switch min {
	case 0:
		return u.t("app.reminder_lead_0")
	case 5:
		return u.t("app.reminder_lead_5")
	case 30:
		return u.t("app.reminder_lead_30")
	case 60:
		return u.t("app.reminder_lead_60")
	case 1440:
		return u.t("app.reminder_lead_1440")
	default:
		return u.t("app.reminder_lead_10")
	}
}

// clockLabel formats only the time of day for a due date.
func (u *uiApp) clockLabel(t time.Time) string {
	local := t.Local()
	if u.app.Settings.TimeFormat == "12" {
		return local.Format("3:04 PM")
	}
	return local.Format("15:04")
}

func (u *uiApp) dayLabel(t time.Time) string {
	local := t.Local()
	now := time.Now()
	switch {
	case sameDay(local, now):
		return u.t("app.today")
	case sameDay(local, now.AddDate(0, 0, 1)):
		return u.t("app.tomorrow")
	case sameDay(local, now.AddDate(0, 0, -1)):
		return u.t("app.yesterday")
	case local.Year() == now.Year():
		if u.app.Language == i18n.EN {
			return local.Format("Jan 2")
		}
		return fmt.Sprintf("%d月%d日", local.Month(), local.Day())
	default:
		return u.dateOnly(local)
	}
}

// dueLabel shows a due time relative to today, and only the day when the
// task is due by the end of it.
func (u *uiApp) dueLabel(t time.Time) string {
	local := t.Local()
	day := u.dayLabel(local)
	if allDayDue(local) {
		return day
	}
	return day + " " + u.clockLabel(local)
}

// reminderLabel always includes the time of day, since a reminder fires at
// an exact moment even when its clock time matches the all-day default.
func (u *uiApp) reminderLabel(t time.Time) string {
	local := t.Local()
	return u.dayLabel(local) + " " + u.clockLabel(local)
}

func warningColor(c *ui.Context) ui.Color {
	if c.Theme().Dark {
		return ui.Hex("#d3a45b")
	}
	return ui.Hex("#b07923")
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
	u.app.Status = u.errorText(err)
}

func (u *uiApp) todoByID(id string) *domain.Todo {
	for i := range u.app.AllTodos {
		if u.app.AllTodos[i].ID == id {
			return &u.app.AllTodos[i]
		}
	}
	return u.app.Todo(id)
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
	u.tagOpen = false
	u.tagDraft = ""
	u.focusNewProject = false
	u.focusTag = false
	u.focusSubtask = false
	u.titleEditing = false
	u.focusTitle = false
	u.titleDateOffText = ""
	u.cancelCommentEdit()
	u.commentFollow = false
	u.clearImagePreview()
	u.commentsScroll.X = 0
	u.commentsScroll.Y = 0
	u.commentBounds = nil
	u.commentSlides = nil
	u.commentAnimGen++
	u.doc = richtext.NewDocument(richtext.NewText(""))
	if t := u.todoByID(sel); t != nil {
		u.draftTitle = t.Title
		if t.DueAt > 0 {
			u.due = time.UnixMicro(t.DueAt)
		} else {
			u.due = defaultDueToday()
		}
	} else {
		u.draftTitle = ""
		u.due = defaultDueToday()
	}
	if r := u.app.ReminderFor(sel); r != nil {
		u.reminderOn = true
		u.reminderLead = u.reminderLeadFor(u.todoByID(sel), r)
	} else {
		u.reminderOn = false
		u.reminderLead = u.defaultReminderLead()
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

func (u *uiApp) insertImage(doc *richtext.Document, data []byte, name string) bool {
	if doc == nil {
		return false
	}
	encoded, w, h, err := attachments.Prepare(data)
	if err != nil {
		u.fail(err)
		return false
	}
	a, err := u.attachments.Add(context.Background(), name, "image/jpeg", encoded, w, h)
	if err != nil {
		u.fail(err)
		return false
	}
	bm, err := ui.DecodeBitmap(encoded)
	if err != nil {
		u.fail(err)
		return false
	}
	width, height := float32(w), float32(h)
	if width > 320 {
		height = height * 320 / width
		width = 320
	}
	doc.InsertAttachment(&richtext.Attachment{
		Image: bm, Name: name, URL: attachmentPrefix + a.ID, Width: width, Height: height,
	})
	u.app.Status = ""
	return true
}

// closeOnEscape makes Escape close a window, while ok says it should: a
// window whose row is being renamed or whose input holds the keyboard
// leaves Escape to that control.
func closeOnEscape(c *ui.Context, ok bool, close func()) {
	if ok && close != nil {
		c.OnWindowShortcut(0, ui.KeyEscape, close)
	}
}

// shortcutMod is the modifier that pairs with a shortcut key on this system.
func shortcutMod() ui.Modifiers {
	if runtime.GOOS == "darwin" {
		return ui.Cmd
	}
	return ui.Ctrl
}

// hydrateAttachments fills in the images of the editor's attachments that
// were pasted as a link to a stored picture, as a comment copied from the
// app carries one, so they show as pictures rather than their names.
func (u *uiApp) hydrateAttachments(doc *richtext.Document) {
	if doc == nil {
		return
	}
	type linked struct {
		start int
		url   string
	}
	var missing []linked
	txt := doc.Text()
	for i, run := range txt.Runs(0, txt.Len()) {
		at := run.Attributes.Attachment
		if at == nil || at.Image != nil || !strings.HasPrefix(at.URL, attachmentPrefix) {
			continue
		}
		missing = append(missing, linked{start: i, url: at.URL})
	}
	for _, l := range missing {
		src, err := u.loadImage(l.url)
		if err != nil {
			continue
		}
		attrs := doc.Text().AttributesAt(l.start)
		if attrs.Attachment == nil || attrs.Attachment.URL != l.url || attrs.Attachment.Image != nil {
			continue
		}
		next := *attrs.Attachment
		next.Image = src
		attrs.Attachment = &next
		start := l.start
		// Format keeps an attachment as it was, so the picture replaces the
		// object character with the same rune carrying the loaded image.
		doc.Edit(func(e *richtext.Edit) {
			e.ReplaceString(start, start+1, string(richtext.ObjectReplacement), attrs)
		})
	}
}

// cleanupAttachments removes the pictures no comment uses any more, as one
// whose only comment was just deleted.
func (u *uiApp) cleanupAttachments() {
	if u.attachments == nil {
		return
	}
	if _, _, err := u.attachments.Cleanup(context.Background()); err != nil {
		log.Println("attachments cleanup:", err)
	}
}

// pasteImage puts the clipboard's picture into doc, when it holds one.
func (u *uiApp) pasteImage(doc *richtext.Document) bool {
	data := mygo.Clipboard.ReadImage()
	if len(data) == 0 {
		return false
	}
	return u.insertImage(doc, data, u.t("app.pasted_image"))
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

// archiveProject hides a project from the active lists and clears any view
// state tied to it.
func (u *uiApp) archiveProject(id string) {
	if err := u.app.ArchiveProject(context.Background(), id); err != nil {
		u.fail(err)
		return
	}
	u.search = ""
	u.draftFor = ""
	u.upcomingDay = 0
	u.app.QuickDue = time.Time{}
	u.refreshManage()
}

// archiveProgress is how far the archive fade has run, from 0 to 1.
func archiveProgress(at time.Time) float32 {
	p := float32(time.Since(at)) / float32(archiveDuration)
	if p < 0 {
		return 0
	}
	if p > 1 {
		return 1
	}
	return p
}

// startArchiveProject fades the project row out before hiding the project.
// The sound plays at once; headless tests commit without a window.
func (u *uiApp) startArchiveProject(id string) {
	p := u.app.Project(id)
	if p == nil || isInboxProjectName(p.Name) {
		return
	}
	if u.archivingProject == id {
		return
	}
	u.playSound(u.completeSoundPath())
	if u.win == nil && u.manageWin == nil {
		u.archiveProject(id)
		return
	}
	gen := u.archiveGen + 1
	u.archiveGen = gen
	u.archivingProject = id
	u.archivingAt = time.Now()
	const steps = 10
	for i := 1; i <= steps; i++ {
		i := i
		time.AfterFunc(archiveDuration*time.Duration(i)/steps, func() {
			tick := func() {
				if u.archiveGen != gen {
					return
				}
				if i == steps {
					u.archivingProject = ""
					u.archiveProject(id)
				}
			}
			if u.win != nil {
				u.win.Update(tick)
				if u.manageWin != nil {
					u.manageWin.Invalidate()
				}
			} else if u.manageWin != nil {
				u.manageWin.Update(tick)
			}
		})
	}
}

// unarchiveProject puts an archived project back in the active lists.
func (u *uiApp) unarchiveProject(id string) {
	if err := u.app.UnarchiveProject(context.Background(), id); err != nil {
		u.fail(err)
		return
	}
	u.playSound(soundUndo)
	u.refreshManage()
}

// addTodoTitle adds a root todo to the current project, applying the
// view's due defaults and any date written in the title.
func (u *uiApp) addTodoTitle(text string, skipDate bool) error {
	title, due, hasDue := u.titleForNewTodo(text, skipDate)
	ctx := context.Background()
	id, err := u.app.AddTodo(ctx, title, "")
	if err != nil {
		return err
	}
	if hasDue {
		if err := u.app.SetDue(ctx, id, due); err != nil {
			return err
		}
	}
	u.draftFor = ""
	return nil
}

// cancelTitleDateKey handles Delete/Backspace while a date is highlighted:
// the first press cancels recognition and removes the highlight instead of
// deleting text, so the date words can stay in the title.
func (u *uiApp) cancelTitleDateKey(k ui.TextKey, text string, selStart, selEnd int, offText *string) bool {
	if k.Mods != 0 || (k.Key != ui.KeyBackspace && k.Key != ui.KeyDelete) {
		return false
	}
	start, end, ok := u.titleDateSpan(text, *offText)
	if !ok {
		return false
	}
	if selStart != selEnd || selStart != end {
		return false
	}
	runes := []rune(text)
	if start < 0 || end > len(runes) || start >= end {
		return false
	}
	*offText = string(runes[start:end])
	if u.win != nil {
		u.win.Invalidate()
	}
	return true
}

func (u *uiApp) addRootTodo() {
	title := strings.TrimSpace(u.newTodo)
	if title == "" {
		return
	}
	if err := u.addTodoTitle(u.newTodo, titleDateCancelled(u.newTodoDateOffText, title)); err != nil {
		u.fail(err)
		return
	}
	u.newTodo = ""
	u.newTodoDateOffText = ""
}

func (u *uiApp) addSubtask(parent string) {
	if strings.TrimSpace(u.newChild) == "" {
		return
	}
	skipDate := titleDateCancelled(u.newChildDateOffText, strings.TrimSpace(u.newChild))
	title, due, hasDue := u.titleForNewTodo(u.newChild, skipDate)
	ctx := context.Background()
	id, err := u.app.AddTodo(ctx, title, parent)
	if err != nil {
		u.fail(err)
		return
	}
	if hasDue {
		if err := u.app.SetDue(ctx, id, due); err != nil {
			u.fail(err)
			return
		}
	}
	u.newChild = ""
	u.newChildDateOffText = ""
	u.subtaskOpen = true
	u.focusSubtask = true
}

func (u *uiApp) saveTitleNow(id, title string) {
	trimmed := strings.TrimSpace(title)
	if trimmed == "" {
		return
	}
	skipDate := titleDateCancelled(u.titleDateOffText, trimmed)
	storedTitle, newDue, hasDue := u.titleForNewTodo(title, skipDate)
	ctx := context.Background()
	oldTitle := ""
	if t := u.locateTodo(id); t != nil {
		oldTitle = t.Title
	}
	if err := u.app.SetTitle(ctx, id, storedTitle); err != nil {
		u.fail(err)
		return
	}
	if hasDue {
		prevDue, hadPrev := u.titleDates[id]
		if !hadPrev {
			if oldDue, oldOK := parseTitleDue(oldTitle, time.Now()); oldOK {
				prevDue, hadPrev = oldDue, true
			}
		}
		if !hadPrev || !newDue.Equal(prevDue) {
			if err := u.app.SetDue(ctx, id, newDue); err != nil {
				u.fail(err)
			}
		}
		if u.titleDates == nil {
			u.titleDates = map[string]time.Time{}
		}
		u.titleDates[id] = newDue
	} else if skipDate {
		delete(u.titleDates, id)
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
		return
	}
	if u.reminderOn && u.app.ReminderFor(id) != nil {
		u.saveReminder(id)
	}
}

func (u *uiApp) reminderFireAtFor(t *domain.Todo, lead int) time.Time {
	var due time.Time
	if t != nil && t.DueAt > 0 {
		due = time.UnixMicro(t.DueAt)
	}
	return reminderFireAt(due, lead, time.Now())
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
	at := u.reminderFireAtFor(u.todoByID(todoID), u.reminderLead)
	if err := u.app.SetReminder(ctx, todoID, at); err != nil {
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
	at := u.reminderFireAtFor(u.todoByID(todoID), u.reminderLead)
	if err := u.app.SetReminder(context.Background(), todoID, at); err != nil {
		u.fail(err)
	}
}

func (u *uiApp) submitComment(todoID string) {
	body := commentMarkdown(u.doc.Text())
	if strings.TrimSpace(body) == "" {
		return
	}
	if err := u.app.AddComment(context.Background(), todoID, body); err != nil {
		u.fail(err)
		return
	}
	u.commentFollow = true
	u.commentFollowAt = time.Now().Add(time.Second)
	u.commentFollowMaxY = -1
	u.commentsScroll.ScrollTo(0, math.MaxFloat32, ui.Smooth)
	u.doc = richtext.NewDocument(richtext.NewText(""))
}

// commentEditorOptions is the composer's and an edit's editor: pasting a
// picture stores it and draws it, and other pastes stay the editor's.
func (u *uiApp) commentEditorOptions(doc *richtext.Document, placeholder string, onEscape func()) richtext.EditorOptions {
	return richtext.EditorOptions{
		Placeholder: placeholder,
		OnKey: func(key ui.Key, mods ui.Modifiers) bool {
			if key == ui.KeyEscape && mods == 0 {
				if onEscape != nil {
					onEscape()
				}
				return true
			}
			if key == ui.KeyV && (mods == shortcutMod() || mods == shortcutMod()|ui.Shift) {
				return u.pasteImage(doc)
			}
			return false
		},
		OnCommand: func(name string) bool {
			if name == "paste" && u.pasteImage(doc) {
				return true
			}
			return false
		},
	}
}

// rowHasChildren reports whether a row should show an outline arrow. In
// the grouped board only children in the same tag group count.
func (u *uiApp) rowHasChildren(id string) bool {
	if u.app.View == app.ViewCompleted {
		return len(u.completedChildren[id]) > 0
	}
	children := u.app.Children(id)
	if len(children) == 0 {
		return false
	}
	if !u.boardMode {
		return true
	}
	for _, child := range children {
		if u.boardGroup[child] {
			return true
		}
	}
	return false
}

// outlineArrow draws the open and close arrow at the start of an outline
// row, or the room for it, so rows of a level line up.
func (u *uiApp) outlineArrow(c *ui.Context, id string) {
	if !u.rowHasChildren(id) {
		return
	}
	slot := ui.Column(c).Width(16).Height(16).Center().Radius(4)
	slot.Cursor(ui.CursorPointer).Label(u.t("app.expand")).Role(ui.RoleButton)
	if slot.Hovered() {
		slot.Background(c.Theme().Border.Alpha(0.6))
	}
	open := u.outline.Open.Has(id)
	icon := lucide.ChevronRight
	if open {
		icon = lucide.ChevronDown
	}
	slot.Children(func() {
		components.Icon(c, icon).Size(11, 11).TextColor(c.Theme().TextMuted)
	})
	slot.OnClick(func() { u.toggleOutlineOpen(id) })
}

// toggleOutlineOpen opens or closes a todo's subtasks in the outline.
func (u *uiApp) toggleOutlineOpen(id string) {
	if id == "" {
		return
	}
	if u.app.View == app.ViewCompleted {
		if len(u.completedChildren[id]) == 0 {
			return
		}
	} else if u.app.Children(id) == nil {
		return
	}
	if u.outline.Open.Has(id) {
		u.outline.Open.Remove(id)
	} else {
		u.outline.Open.Add(id)
	}
	if u.win != nil {
		u.win.Invalidate()
	}
}

// toggleSelectedExpanded toggles the selected todo's subtasks in outline
// views, which Space does while a todo is selected.
func (u *uiApp) toggleSelectedExpanded() {
	if !u.canReparentTodos() && u.app.View != app.ViewCompleted {
		return
	}
	u.toggleOutlineOpen(u.app.SelectedTodo)
}

// visibleTodoIDs lists the todos shown in the current view, top to bottom,
// in the order the arrow keys move through them.
func (u *uiApp) visibleTodoIDs() []string {
	switch u.app.View {
	case app.ViewUpcoming:
		days := u.upcomingDays()
		out := make([]string, 0, len(u.app.Todos))
		for _, day := range days {
			if u.upcomingDay > 0 && !sameDay(day, days[u.upcomingDay-1]) {
				continue
			}
			out = append(out, u.dayTodoIDs(day)...)
		}
		return out
	case app.ViewCompleted:
		items := u.completedFiltered()
		roots, children, _ := completedTree(items)
		out := make([]string, 0, len(items))
		var walk func([]string)
		walk = func(ids []string) {
			for _, id := range ids {
				out = append(out, id)
				if u.outline.Open.Has(id) {
					walk(children[id])
				}
			}
		}
		walk(roots)
		return out
	case app.ViewProject, app.ViewInbox:
		if u.groupByTag {
			groups := u.tagGroups()
			out := make([]string, 0, len(u.app.Todos))
			for _, g := range groups {
				out = append(out, u.boardVisibleIDs(g.ids)...)
			}
			return out
		}
		out := make([]string, 0, len(u.app.Todos))
		var walk func([]string)
		walk = func(ids []string) {
			for _, id := range ids {
				out = append(out, id)
				if u.outline.Open.Has(id) {
					walk(u.app.Children(id))
				}
			}
		}
		walk(u.app.Roots())
		return out
	default:
		out := make([]string, 0, len(u.app.Todos))
		for _, t := range u.app.Todos {
			out = append(out, t.ID)
		}
		return out
	}
}

// focusSelectedTodoRow gives the keyboard focus back to the selected todo's
// row, so single-key shortcuts work again after leaving a comment editor.
func (u *uiApp) focusSelectedTodoRow() {
	if u.app.SelectedTodo == "" {
		return
	}
	u.focusTodoRow = true
	u.focusTodoRowScroll = false
	if u.win != nil {
		u.win.Invalidate()
	}
}

// focusTodo selects a todo for the keyboard and brings its row into view.
func (u *uiApp) focusTodo(id string) {
	if id == "" {
		return
	}
	if id != u.app.SelectedTodo {
		if err := u.app.SelectTodo(context.Background(), id); err != nil {
			u.fail(err)
			return
		}
		u.draftFor = ""
	}
	u.scrollToTodo(id)
	if u.win != nil {
		u.win.Invalidate()
	}
}

// moveTodoFocus moves the keyboard focus down or up the visible todo list.
// From no selection, Down focuses the first todo and Up the last.
func (u *uiApp) moveTodoFocus(delta int) {
	ids := u.visibleTodoIDs()
	if len(ids) == 0 {
		return
	}
	idx := -1
	for i, id := range ids {
		if id == u.app.SelectedTodo {
			idx = i
			break
		}
	}
	if idx < 0 {
		if delta < 0 {
			idx = len(ids) - 1
		} else {
			idx = 0
		}
	} else {
		idx += delta
		if idx < 0 {
			idx = 0
		}
		if idx >= len(ids) {
			idx = len(ids) - 1
		}
	}
	u.focusTodo(ids[idx])
}

// completeSelectedTodo marks the selected todo done, which Enter does while
// a todo is focused.
func (u *uiApp) completeSelectedTodo(c *ui.Context) {
	id := u.app.SelectedTodo
	if id == "" {
		return
	}
	t := u.app.Todo(id)
	if t == nil || t.Done() {
		return
	}
	u.startComplete(c, id, t.Title)
}

// todoDepth counts the parents of a todo, for an outline row's indent.
func (u *uiApp) todoDepth(id string) int {
	depth := 0
	for t := u.locateTodo(id); t != nil && t.ParentID != "" && depth < 32; depth++ {
		t = u.locateTodo(t.ParentID)
	}
	return depth
}

// todoDepthIn counts the parents of a todo that are in set, for a grouped
// column's indent relative to the group's own roots.
func (u *uiApp) todoDepthIn(id string, set map[string]bool) int {
	depth := 0
	for t := u.locateTodo(id); t != nil && t.ParentID != "" && set[t.ParentID] && depth < 32; depth++ {
		t = u.locateTodo(t.ParentID)
	}
	return depth
}

// blockImages puts each image that shares a paragraph with text on its
// own paragraph: the Markdown view shows a paragraph of images alone as
// pictures, and names one within text in brackets.
func blockImages(src string) string {
	doc := parser.Parse(src)
	if fixed, changed := breakLinkImages(src, doc); changed {
		src = fixed
		doc = parser.Parse(src)
	}
	type insert struct {
		at   int
		text string
	}
	var inserts []insert
	for i := 0; i < doc.Len(); i++ {
		// Only a paragraph of the page itself, not one of a list item or a
		// quotation, where a blank line would end the list or quote.
		if b := doc.Block(i); b.Kind != parser.Paragraph || b.Parent != 0 {
			continue
		}
		in := doc.Inlines(i)
		if len(in) == 0 || imagesAlone(in) {
			continue
		}
		for k := 0; k < len(in); k = in[k].Next {
			n := in[k]
			if n.Kind != parser.Image || n.Pending {
				continue
			}
			inserts = append(inserts, insert{at: n.Start, text: "\n\n"}, insert{at: n.End, text: "\n\n"})
		}
	}
	if len(inserts) == 0 {
		return src
	}
	sort.Slice(inserts, func(i, j int) bool { return inserts[i].at > inserts[j].at })
	out := src
	for _, in := range inserts {
		if in.at < 0 || in.at > len(out) {
			continue
		}
		out = out[:in.at] + in.text + out[in.at:]
	}
	return out
}

// separateLinkedImages keeps a picture that follows a link without a space
// from becoming part of it, leaving the rest of the text as written.
func separateLinkedImages(src string) string {
	if fixed, changed := breakLinkImages(src, parser.Parse(src)); changed {
		return fixed
	}
	return src
}

// breakLinkImages keeps a picture that follows a link without a space from
// becoming part of the link, as an extended autolink would take it: it puts
// a space between them, so the picture parses on its own.
func breakLinkImages(src string, doc *parser.Document) (string, bool) {
	var at []int
	for i := 0; i < doc.Len(); i++ {
		in := doc.Inlines(i)
		for k := 0; k < len(in); k = in[k].Next {
			n := in[k]
			if n.Kind != parser.Link || !n.Auto || n.Start < 0 || n.End > len(src) || n.Start >= n.End {
				continue
			}
			if j := strings.Index(src[n.Start:n.End], "!["); j >= 0 {
				at = append(at, n.Start+j)
			}
		}
	}
	if len(at) == 0 {
		return src, false
	}
	sort.Sort(sort.Reverse(sort.IntSlice(at)))
	for _, pos := range at {
		src = src[:pos] + " " + src[pos:]
	}
	return src, true
}

// imagesAlone reports whether the inlines are images and the spaces between
// them only.
func imagesAlone(in []parser.Inline) bool {
	n := 0
	for k := 0; k < len(in); k = in[k].Next {
		switch in[k].Kind {
		case parser.Image:
			n++
		case parser.SoftBreak, parser.LineBreak:
		case parser.Text:
			if strings.TrimSpace(in[k].Text) != "" {
				return false
			}
		default:
			return false
		}
	}
	return n > 0
}

// copyComment puts a comment's words and pictures on the clipboard.
func (u *uiApp) copyComment(c *ui.Context, cm domain.Comment) {
	html, text := u.commentClipboard(cm)
	items := []transfer.Item{transfer.NewItem(
		transfer.Bytes(transfer.HTML, []byte(html)),
		transfer.Bytes(transfer.Text, []byte(text)),
	)}
	// The pictures as well, each an item of its own, for apps that take a
	// picture rather than rich text: a rich text view reads the first item,
	// so they are no duplicates there.
	for _, img := range u.commentPictures(cm) {
		items = append(items, transfer.NewItem(transfer.Bytes(transfer.Format("image/jpeg"), img)))
	}
	err := mygo.Clipboard.Write(transfer.New(items...))
	if err != nil {
		u.fail(err)
		return
	}
	c.Toast(u.t("status.comment_copied"))
}

// commentIcon is the small quiet button a comment's actions use.
func (u *uiApp) commentIcon(c *ui.Context, icon func() *ui.SVG, label string) ui.Element {
	return u.commentActionIcon(c, icon, label, false)
}

func (u *uiApp) commentActionIcon(c *ui.Context, icon func() *ui.SVG, label string, accent bool) ui.Element {
	e := ui.Column(c).Width(22).Height(22).Center().Radius(5).Label(label).Role(ui.RoleButton).Cursor(ui.CursorPointer)
	if e.Hovered() {
		e.Background(c.Theme().Border.Alpha(0.6))
	}
	e.Children(func() {
		color := c.Theme().TextMuted
		if accent {
			color = c.Theme().Accent
		}
		components.Icon(c, icon).Size(12, 12).TextColor(color)
	})
	return e
}

func (u *uiApp) startCommentEdit(cm domain.Comment) {
	u.commentFollow = false
	u.commentEditID = cm.ID
	u.commentEditDoc = richtext.NewDocument(richtext.ParseMarkdown(separateLinkedImages(cm.BodyMD)))
	u.commentEditFocus = true
}

func (u *uiApp) cancelCommentEdit() {
	u.commentEditID = ""
	u.commentEditDoc = nil
	u.commentEditFocus = false
}

func (u *uiApp) saveCommentEdit() {
	if u.commentEditDoc == nil {
		return
	}
	body := commentMarkdown(u.commentEditDoc.Text())
	if strings.TrimSpace(body) == "" {
		return
	}
	if err := u.app.EditComment(context.Background(), u.commentEditID, body); err != nil {
		u.fail(err)
		return
	}
	u.cancelCommentEdit()
	u.cleanupAttachments()
}

// toggleCommentPin pins a comment to the top of the task's comments, or
// unpins it. The cards glide to their new places, and the pinned card
// flashes its accent as it rises.
func (u *uiApp) toggleCommentPin(c *ui.Context, cm domain.Comment) {
	pinned := cm.PinnedAt == 0
	old := u.snapshotCommentBounds()
	if err := u.app.SetCommentPinned(context.Background(), cm.ID, pinned); err != nil {
		u.fail(err)
		return
	}
	u.commentFollow = false
	if pinned {
		u.animateCommentOrder(old, cm.ID)
		u.commentsScroll.ScrollTo(0, 0, ui.Smooth)
	} else {
		u.animateCommentOrder(old, "")
	}
}

// deleteComment removes a comment and offers to take it back; its pictures
// are swept only once the undo could no longer restore it.
func (u *uiApp) deleteComment(c *ui.Context, cm domain.Comment) {
	u.commentFollow = false
	ctx := context.Background()
	if err := u.app.DeleteComment(ctx, cm.ID); err != nil {
		u.fail(err)
		return
	}
	if u.commentEditID == cm.ID {
		u.cancelCommentEdit()
	}
	u.showUndoToast(c, u.t("status.comment_deleted"), func() {
		if err := u.app.RestoreComment(context.Background(), cm.ID); err != nil {
			u.fail(err)
		}
	})
	u.sweepAttachmentsLater()
}

// sweepAttachmentsLater cleans the pictures of a deleted comment after the
// toast's undo has gone, so that an undo still finds them.
func (u *uiApp) sweepAttachmentsLater() {
	if u.win == nil {
		return
	}
	win := u.win
	time.AfterFunc(12*time.Second, func() {
		win.Update(u.cleanupAttachments)
	})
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
		u.search = ""
		u.draftFor = ""
		u.upcomingDay = 0
		u.app.QuickDue = time.Time{}
	})
}

// projectColor is the color the user chose for a project, or the automatic
// one it has.
func (u *uiApp) projectColor(c *ui.Context, id string) ui.Color {
	if color, ok := parseHexColor(u.app.ProjectColor(id)); ok {
		return color
	}
	colors := []ui.Color{
		c.Theme().Accent,
		ui.Hex("#b07923"),
		ui.Hex("#4d6f9c"),
		ui.Hex("#a34f68"),
		c.Theme().TextMuted,
	}
	sum := 0
	for _, r := range id {
		sum = (sum*31 + int(r)) % 100000
	}
	return colors[sum%len(colors)]
}

// projectDot is the small color dot beside a project.
func (u *uiApp) projectDot(c *ui.Context, id string) ui.Element {
	return ui.Column(c).Width(7).Height(7).Radius(4).Background(u.projectColor(c, id))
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

func dayStart(t time.Time) time.Time {
	y, m, d := t.Date()
	return time.Date(y, m, d, 0, 0, 0, 0, t.Location())
}

func dayDue(t time.Time) time.Time {
	return defaultDue(t)
}

func (u *uiApp) upcomingDays() []time.Time {
	now := time.Now()
	days := make([]time.Time, 7)
	for i := range days {
		days[i] = dayStart(now.AddDate(0, 0, i+1))
	}
	return days
}

func (u *uiApp) dayTodoIDs(day time.Time) []string {
	out := make([]string, 0)
	for _, t := range u.app.Todos {
		if t.DueAt > 0 && sameDay(time.UnixMicro(t.DueAt), day) {
			out = append(out, t.ID)
		}
	}
	return out
}

func (u *uiApp) dayOpenCount(day time.Time) int {
	n := 0
	for _, t := range u.app.AllTodos {
		if t.Status == 0 && t.DeletedAt == 0 && t.DueAt > 0 && sameDay(time.UnixMicro(t.DueAt), day) {
			n++
		}
	}
	return n
}

func (u *uiApp) weekdayShort(t time.Time) string {
	if u.app.Language == i18n.EN {
		return t.Format("Mon")
	}
	return [...]string{"周日", "周一", "周二", "周三", "周四", "周五", "周六"}[t.Weekday()]
}

func (u *uiApp) shortDate(t time.Time) string {
	if u.app.Language == i18n.EN {
		return t.Format("Jan 2")
	}
	return fmt.Sprintf("%d月%d日", t.Month(), t.Day())
}

func (u *uiApp) dateRange(from, to time.Time) string {
	if u.app.Language == i18n.EN {
		return from.Format("Jan 2") + " – " + to.Format("Jan 2")
	}
	return fmt.Sprintf("%d月%d日 – %d月%d日", from.Month(), from.Day(), to.Month(), to.Day())
}

func (u *uiApp) dayHeading(day time.Time) string {
	prefix := ""
	if sameDay(day, time.Now().AddDate(0, 0, 1)) {
		prefix = u.t("app.tomorrow") + " · "
	}
	return prefix + u.shortDate(day) + " " + u.weekdayShort(day)
}

func (u *uiApp) summaryOpen() int {
	if u.app.View == app.ViewUpcoming && u.upcomingDay > 0 {
		days := u.upcomingDays()
		return len(u.dayTodoIDs(days[u.upcomingDay-1]))
	}
	return u.openCount()
}

func (u *uiApp) chipWarn(c *ui.Context, icon func() *ui.SVG, text string) ui.Element {
	warn := warningColor(c)
	row := ui.Row(c).Height(20).Padding(0, 6).Gap(4).Radius(5).Background(warn.Alpha(0.12))
	row.Children(func() {
		if icon != nil {
			components.Icon(c, icon).Size(10, 10).TextColor(warn)
		}
		ui.Text(c, text).FontSize(9.5).TextColor(warn)
	})
	return row
}

func (u *uiApp) iconButton(c *ui.Context, icon func() *ui.SVG, label string) ui.Element {
	e := ui.Row(c).Width(28).Height(28).Center().Radius(7).Label(label).Role(ui.RoleButton)
	e.Children(func() {
		components.Icon(c, icon).Size(14, 14).TextColor(c.Theme().TextMuted)
	})
	return e
}

// plusBadge is the small soft plus used by the add links.
func plusBadge(c *ui.Context, size float32) ui.Element {
	box := ui.Column(c).Width(size).Height(size).Center().Radius(size / 3).Background(c.Theme().Accent.Alpha(0.12))
	box.Children(func() {
		components.Icon(c, lucide.Plus).Size(size*0.55, size*0.55).TextColor(c.Theme().Accent)
	})
	return box
}

func (u *uiApp) left(c *ui.Context) {
	ctx := context.Background()
	top := sidebar.HeaderHeight(c) + 12
	ui.Column(c).Fill().Background(u.panelColor(c)).Padding(top+4, 12, 12, 12).Gap(4).Children(func() {
		field := ui.SearchField(c, &u.search).AlignSelf(ui.Stretch).Height(30).Label(u.t("app.search")).Placeholder(u.t("app.search"))
		if u.focusSearch {
			field.AutoFocus()
			u.focusSearch = false
		}
		if field.Changed() {
			if err := u.app.Search(ctx, u.search); err != nil {
				u.fail(err)
			}
			if u.search == "" {
				u.upcomingDay = 0
				u.app.QuickDue = time.Time{}
			}
			u.draftFor = ""
		}

		ui.Column(c).Gap(2).Padding(8, 0, 0, 0).Children(func() {
			u.navItem(c, app.ViewToday, lucide.CalendarDays, u.t("app.today"), u.app.Count(app.ViewToday))
			u.navItem(c, app.ViewUpcoming, lucide.CalendarRange, u.t("app.upcoming"), u.app.Count(app.ViewUpcoming))
			u.navItem(c, app.ViewInbox, lucide.Inbox, u.t("app.inbox"), u.app.Count(app.ViewInbox))
			if u.app.Settings.ShowCompletedView {
				u.navItem(c, app.ViewCompleted, lucide.CircleCheck, u.t("app.completed"), u.app.Count(app.ViewCompleted))
			}
		})

		section := ui.Row(c).AlignSelf(ui.Stretch).Padding(16, 8, 4, 8)
		section.Children(func() {
			ui.Text(c, u.t("app.projects")).FontSize(9.5).Bold().TextColor(c.Theme().TextMuted)
			ui.Spacer(c)
			plus := ui.Button(c, "").Width(22).Height(22).Padding(0).Radius(6).Background(c.Theme().Accent.Alpha(0.12)).Label(u.t("app.new_project"))
			plus.Children(func() { components.Icon(c, lucide.Plus).Size(12, 12).TextColor(c.Theme().Accent) })
			if plus.Clicked() {
				u.newProjectOpen = !u.newProjectOpen
				u.newProject = ""
				u.focusNewProject = u.newProjectOpen
			}
		})
		if u.newProjectOpen {
			ui.Column(c).Padding(2, 6, 2, 6).Gap(3).AlignSelf(ui.Stretch).Children(func() {
				in := ui.TextInput(c, &u.newProject).Height(28).AlignSelf(ui.Stretch).Placeholder(u.t("app.project_name"))
				if u.focusNewProject {
					in.AutoFocus()
					u.focusNewProject = false
				}
				in.OnTextKey(func(k ui.TextKey) bool {
					if k.Key != ui.KeyEscape {
						return false
					}
					u.newProjectOpen = false
					u.newProject = ""
					return true
				})
				in.OnSubmit(u.addProject)
				ui.Text(c, u.t("app.composer_hint")).FontSize(9).TextColor(c.Theme().TextMuted.Alpha(0.8)).Padding(1, 0)
			})
		}
		visible := make([]domain.Project, 0, len(u.app.Projects))
		for _, p := range u.app.Projects {
			if !isInboxProjectName(p.Name) && p.ArchivedAt == 0 {
				visible = append(visible, p)
			}
		}
		if len(visible) == 0 {
			ui.Text(c, u.t("app.no_projects")).FontSize(11).TextColor(c.Theme().TextMuted).Padding(0, 8)
		}
		u.projectList.Key = func(i int) any {
			if i < 0 || i >= len(visible) {
				return nil
			}
			return visible[i].ID
		}
		u.projectList.Reorder = func(rows []int, to int) {
			if err := u.app.ReorderProjects(context.Background(), rows, to); err != nil {
				u.fail(err)
			}
			if u.win != nil {
				u.win.Invalidate()
			}
		}
		ui.List(c, &u.projectList, len(visible), func(i int) {
			if i < 0 || i >= len(visible) {
				return
			}
			p := visible[i]
			active := p.ID == u.app.SelectedProject && u.app.View == app.ViewProject
			archiving := p.ID == u.archivingProject
			item := ui.Row(c).AlignSelf(ui.Stretch).Height(28).Padding(0, 8).Gap(9).Radius(7)
			if archiving {
				item.Opacity(1 - 0.75*archiveProgress(u.archivingAt))
				item.Background(c.Theme().Accent.Alpha(0.12))
			} else if active {
				item.Background(c.Theme().Accent.Alpha(0.10))
			}
			item.Children(func() {
				if u.app.Settings.ShowProjectColors {
					u.projectDot(c, p.ID)
				}
				if active {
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
				if u.archivingProject == p.ID {
					return
				}
				if err := u.app.SelectProject(context.Background(), p.ID); err != nil {
					u.fail(err)
				}
				u.search = ""
				u.draftFor = ""
				u.upcomingDay = 0
				u.app.QuickDue = time.Time{}
			})
			item.PopoverMenu(func(m *ui.Menu) {
				if menuEntry(m, "archive", u.t("app.archive_project"), lucide.Archive).Chosen() {
					u.startArchiveProject(p.ID)
				}
			})
		}).Grow(1).Shrink(1).Scrollbars(u.scrollBarsOn()).ScrollbarStyle(u.scrollbarStyle(c)).HandleInput(u.scrollInput)

		u.syncFooter(c)
		manage := ui.Row(c).AlignSelf(ui.Stretch).Height(30).Padding(0, 8).Gap(8).Radius(7)
		manage.Children(func() {
			components.Icon(c, lucide.FolderCog).Size(14, 14).TextColor(c.Theme().TextMuted)
			ui.Text(c, u.t("app.manage")).FontSize(12)
			ui.Spacer(c)
		})
		manage.OnClick(u.openManage)
		activity := ui.Row(c).AlignSelf(ui.Stretch).Height(30).Padding(0, 8).Gap(8).Radius(7)
		activity.Children(func() {
			components.Icon(c, lucide.FileClock).Size(14, 14).TextColor(c.Theme().TextMuted)
			ui.Text(c, u.t("app.activity")).FontSize(12)
			ui.Spacer(c)
			ui.Text(c, "⌘L").FontSize(9).TextColor(c.Theme().TextMuted).Padding(1, 5).Radius(4).Background(c.Theme().Surface)
		})
		activity.OnClick(u.openActivity)
		settings := ui.Row(c).AlignSelf(ui.Stretch).Height(30).Padding(0, 8).Gap(8).Radius(7)
		settings.Children(func() {
			components.Icon(c, lucide.Settings).Size(14, 14).TextColor(c.Theme().TextMuted)
			ui.Text(c, u.t("app.settings")).FontSize(12)
			ui.Spacer(c)
			ui.Text(c, "⌘,").FontSize(9).TextColor(c.Theme().TextMuted).Padding(1, 5).Radius(4).Background(c.Theme().Surface)
		})
		settings.OnClick(u.openSettings)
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
	case app.ViewCompleted:
		return u.t("app.completed")
	case app.ViewSearch:
		return u.t("app.search_title")
	default:
		if p := u.app.Project(u.app.SelectedProject); p != nil {
			return p.Name
		}
		return u.t("app.all_todos")
	}
}

func (u *uiApp) viewSub() string {
	switch u.app.View {
	case app.ViewUpcoming:
		days := u.upcomingDays()
		return u.dateRange(days[0], days[6])
	case app.ViewInbox:
		return u.t("app.inbox_sub")
	case app.ViewSearch:
		return u.tf("app.search_count", u.app.SearchResults())
	case app.ViewProject:
		if p := u.app.Project(u.app.SelectedProject); p != nil && p.ArchivedAt != 0 {
			return u.t("app.archived")
		}
		return ""
	default:
		return ""
	}
}

func (u *uiApp) bindShortcuts(c *ui.Context) {
	ctx := context.Background()
	actions := []struct {
		action string
		fn     func()
	}{
		{"add", func() { u.openQuickAddDialog() }},
		{"search", func() { u.openSearchPalette() }},
		{"settings", func() { u.openSettings() }},
		{"activity", func() { u.openActivity() }},
		{"back", func() { u.goBack(ctx) }},
		{"forward", func() { u.goForward(ctx) }},
		{"sidebar", func() {
			if u.shell != nil {
				u.shell.SetLeftExpanded(!u.shell.LeftExpanded())
			}
		}},
		{"complete", func() {
			if u.app.SelectedTodo == "" {
				return
			}
			u.toggleDone(c, u.app.SelectedTodo)
		}},
		{"delete", func() {
			t := u.app.Todo(u.app.SelectedTodo)
			if t == nil {
				return
			}
			u.requestDeleteTodo(t.ID)
		}},
		{"reminder", func() { u.toggleSelectedReminder() }},
		{"undo", func() { u.undoCurrent() }},
	}
	for _, a := range actions {
		if (a.action == "delete" || a.action == "undo") && c.FocusTakesText() {
			// Cmd+Backspace and Cmd+Z in a text field edit text, not the app.
			continue
		}
		mods, key, ok := shortcuts.Parse(u.app.Settings.Shortcuts[a.action])
		if !ok {
			continue
		}
		c.OnWindowShortcut(mods, key, a.fn)
	}
	// Single-key shortcuts step aside while a field takes text, so Space
	// and Enter still type, insert lines and submit in editors.
	if !c.FocusTakesText() {
		c.OnWindowShortcut(0, ui.KeySpace, u.toggleSelectedExpanded)
		c.OnWindowShortcut(0, ui.KeyEnter, func() { u.completeSelectedTodo(c) })
		c.OnWindowShortcut(0, ui.KeyDown, func() { u.moveTodoFocus(1) })
		c.OnWindowShortcut(0, ui.KeyUp, func() { u.moveTodoFocus(-1) })
	}
}

func (u *uiApp) completedFiltered() []domain.Todo {
	now := time.Now()
	out := make([]domain.Todo, 0, len(u.app.Todos))
	for _, t := range u.app.Todos {
		if u.completedProject != "" && t.ProjectID != u.completedProject {
			continue
		}
		if u.completedRange > 0 {
			if t.CompletedAt == 0 {
				continue
			}
			at := time.UnixMicro(t.CompletedAt)
			switch u.completedRange {
			case 1:
				if !sameDay(at, now) {
					continue
				}
			case 2:
				if at.Before(now.AddDate(0, 0, -7)) {
					continue
				}
			case 3:
				if at.Before(now.AddDate(0, 0, -30)) {
					continue
				}
			}
		}
		out = append(out, t)
	}
	return out
}

func (u *uiApp) completedBody(c *ui.Context) {
	ranges := []string{u.t("app.range_all"), u.t("app.today"), u.t("app.range_7d"), u.t("app.range_30d")}
	idx := u.completedRange
	if idx < 0 || idx >= len(ranges) {
		idx = 0
	}
	ui.Row(c).AlignSelf(ui.Stretch).Gap(8).Children(func() {
		if ui.Segmented(c, &idx, ranges...).Changed() {
			u.completedRange = idx
		}
		names := []string{u.t("app.all_projects")}
		ids := []string{""}
		for _, p := range u.app.Projects {
			if p.ArchivedAt != 0 {
				continue
			}
			names = append(names, u.projectLabel(p))
			ids = append(ids, p.ID)
		}
		selected := names[0]
		for i, id := range ids {
			if id == u.completedProject {
				selected = names[i]
			}
		}
		if ui.Select(c, &selected, names).Grow(1).Label(u.t("app.all_projects")).Changed() {
			for i, name := range names {
				if name == selected {
					u.completedProject = ids[i]
				}
			}
		}
	})

	items := u.completedFiltered()
	if len(items) == 0 {
		u.completedSet = nil
		u.completedChildren = nil
		empty := u.t("app.completed_empty")
		hint := u.t("app.completed_empty_hint")
		if len(u.app.Todos) > 0 {
			empty = u.t("app.completed_filter_empty")
			hint = u.t("app.completed_filter_hint")
		}
		ui.Column(c).Grow(1).Center().Gap(7).Children(func() {
			components.Icon(c, lucide.CircleCheck).Size(30, 30).TextColor(c.Theme().TextMuted.Alpha(0.6))
			ui.Text(c, empty).FontSize(12).TextColor(c.Theme().TextMuted)
			ui.Text(c, hint).FontSize(10.5).TextColor(c.Theme().TextMuted.Alpha(0.8))
		})
		return
	}

	roots, children, set := completedTree(items)
	u.completedSet = set
	u.completedChildren = children
	// Completed tasks keep their parent/child hierarchy and outline styling.
	u.outline.List.MoveAnimation = &ui.Snappy
	u.outline.Prefix = func(ui.OutlineRow) {}
	u.treeBody(c, func() {
		ui.Outline(c, &u.outline, roots, func(id string) []string { return children[id] }, func(id string) {
			u.row(c, id, true)
		}).Grow(1).Padding(0, 12, 0, 0).Scrollbars(u.scrollBarsOn()).ScrollbarStyle(u.scrollbarStyle(c)).HandleInput(u.scrollInput)
	})
}

// completedTree builds the visible hierarchy of completed todos: a completed
// child whose parent is filtered out becomes a root.
func completedTree(items []domain.Todo) (roots []string, children map[string][]string, set map[string]bool) {
	set = make(map[string]bool, len(items))
	for _, t := range items {
		set[t.ID] = true
	}
	children = make(map[string][]string)
	roots = make([]string, 0, len(items))
	for _, t := range items {
		if t.ParentID != "" && t.ParentID != t.ID && set[t.ParentID] {
			children[t.ParentID] = append(children[t.ParentID], t.ID)
		} else {
			roots = append(roots, t.ID)
		}
	}
	return roots, children, set
}

func (u *uiApp) upcomingBody(c *ui.Context) {
	days := u.upcomingDays()
	th := c.Theme()
	strip := ui.Row(c).AlignSelf(ui.Stretch).Gap(8)
	strip.Children(func() {
		for i, day := range days {
			selected := u.upcomingDay == i+1
			cell := ui.Column(c).Grow(1).Height(66).Padding(8, 4).Radius(12).Gap(1).Center().Cursor(ui.CursorPointer)
			cell.Background(th.Surface).Border(1, th.Border)
			if selected {
				cell.Background(th.Accent.Alpha(0.14))
				cell.Border(1.5, th.Accent.Alpha(0.5))
			} else if cell.Hovered() {
				cell.Background(th.SurfaceHover)
			}
			cell.Children(func() {
				label := u.weekdayShort(day)
				if i == 0 {
					label = u.t("app.tomorrow")
				}
				fg := th.TextMuted
				dayFg := th.Text
				if selected {
					fg = th.Accent
					dayFg = th.Accent
				}
				ui.Text(c, label).FontSize(9.5).TextColor(fg)
				ui.Text(c, fmt.Sprint(day.Day())).FontSize(17).Bold().TextColor(dayFg)
				count := ui.Row(c).Height(16).Center()
				if n := u.dayOpenCount(day); n > 0 {
					dotColor := th.TextMuted.Alpha(0.55)
					pillBg := th.SurfaceHover
					textColor := th.TextMuted
					if selected {
						dotColor = th.Accent
						pillBg = th.Accent.Alpha(0.18)
						textColor = th.Accent
					}
					count.Children(func() {
						pill := ui.Row(c).Height(15).Padding(0, 5).Radius(8).Gap(3).Center().Background(pillBg)
						pill.Children(func() {
							ui.Column(c).Width(4).Height(4).Radius(2).Background(dotColor)
							ui.Text(c, fmt.Sprint(n)).FontSize(9).TextColor(textColor)
						})
					})
				}
			})
			cell.OnClick(func() {
				if selected {
					u.upcomingDay = 0
					u.upcomingTimelinePending = false
					u.app.QuickDue = time.Time{}
					return
				}
				u.upcomingDay = i + 1
				u.upcomingTimelinePending = true
				u.app.QuickDue = dayDue(day)
			})
		}
	})

	if u.upcomingDay > 0 && u.upcomingDay <= len(days) {
		day := days[u.upcomingDay-1]
		u.upcomingSelectedDay(c, day, u.dayTodoIDs(day))
		return
	}

	ui.Scroll(c).Grow(1).Padding(0, 12, 0, 0).Scrollbars(u.scrollBarsOn()).ScrollbarStyle(u.scrollbarStyle(c)).HandleInput(u.scrollInput).Children(func() {
		ui.Column(c).AlignSelf(ui.Stretch).Gap(8).Padding(0, 0, 12, 0).Children(func() {
			shown := 0
			for _, day := range days {
				if u.upcomingDay > 0 && !sameDay(day, days[u.upcomingDay-1]) {
					continue
				}
				ids := u.dayTodoIDs(day)
				if u.upcomingDay == 0 && len(ids) == 0 {
					continue
				}
				selected := u.upcomingDay > 0 && sameDay(day, days[u.upcomingDay-1])
				card := ui.Column(c).AlignSelf(ui.Stretch).Radius(12).Background(th.Background).Border(1, th.Border).Clip()
				card.Children(func() {
					head := ui.Row(c).AlignSelf(ui.Stretch).Padding(10, 10).Gap(8).AlignItems(ui.Center)
					head.Children(func() {
						dotColor := th.TextMuted.Alpha(0.45)
						titleColor := th.TextMuted
						if selected {
							dotColor = th.Accent
							titleColor = th.Accent
						}
						ui.Column(c).Width(6).Height(6).Radius(3).Background(dotColor)
						ui.Text(c, u.dayHeading(day)).FontSize(10.5).Bold().TextColor(titleColor)
						ui.Spacer(c)
						if len(ids) > 0 {
							pillBg := th.SurfaceHover
							pillFg := th.TextMuted
							if selected {
								pillBg = th.Accent.Alpha(0.12)
								pillFg = th.Accent
							}
							pill := ui.Row(c).Height(18).Padding(0, 7).Radius(9).Background(pillBg)
							pill.Children(func() {
								ui.Text(c, fmt.Sprint(len(ids))).FontSize(9).TextColor(pillFg)
							})
						}
					})
					ui.Divider(c)
					if len(ids) == 0 {
						ui.Row(c).AlignSelf(ui.Stretch).Padding(18, 12).Gap(8).Center().Children(func() {
							components.Icon(c, lucide.CalendarDays).Size(14, 14).TextColor(th.TextMuted.Alpha(0.55))
							ui.Text(c, u.t("app.day_empty")).FontSize(11).TextColor(th.TextMuted)
						})
					} else {
						u.upcomingDayRows(c, ids)
					}
				})
				shown += len(ids)
			}
			if shown == 0 && u.upcomingDay == 0 {
				ui.Column(c).AlignSelf(ui.Stretch).Padding(48, 0).Center().Gap(7).Children(func() {
					components.Icon(c, lucide.CalendarDays).Size(30, 30).TextColor(th.TextMuted.Alpha(0.6))
					ui.Text(c, u.t("app.upcoming_empty")).FontSize(12).TextColor(th.TextMuted)
					ui.Text(c, u.t("app.empty_hint")).FontSize(10.5).TextColor(th.TextMuted.Alpha(0.8))
				})
			}
		})
	})
}

const timelineHourBaseHeight = 28

// hourLabel24 formats a whole hour up to 24:00 for full-day timelines.
func (u *uiApp) hourLabel24(hour int) string {
	if hour == 24 && u.app.Settings.TimeFormat != "12" {
		return "24:00"
	}
	return u.hourLabel(hour % 24)
}

// todaySchedule splits Today's todos into all-day items, overdue items and
// timed items due today, grouped by hour.
func (u *uiApp) todaySchedule() (allDay, overdue []string, byHour map[int][]string) {
	byHour = make(map[int][]string)
	now := time.Now()
	todayStart := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, now.Location())
	for _, t := range u.app.Todos {
		if t.DeletedAt != 0 {
			continue
		}
		if t.DueAt == 0 {
			allDay = append(allDay, t.ID)
			continue
		}
		due := time.UnixMicro(t.DueAt).Local()
		if due.Before(todayStart) {
			overdue = append(overdue, t.ID)
			continue
		}
		if !sameDay(due, now) || allDayDue(due) {
			allDay = append(allDay, t.ID)
			continue
		}
		byHour[due.Hour()] = append(byHour[due.Hour()], t.ID)
	}
	for h := range byHour {
		sort.SliceStable(byHour[h], func(i, j int) bool {
			a, b := u.todoByID(byHour[h][i]), u.todoByID(byHour[h][j])
			if a == nil || b == nil {
				return false
			}
			return a.DueAt < b.DueAt
		})
	}
	return allDay, overdue, byHour
}

// timelineHourRow draws one hour row of a timeline, in the style of a
// calendar day grid: the hour label sits beside a horizontal rule and the
// hour's tasks appear below the rule.
func (u *uiApp) timelineHourRow(c *ui.Context, hour int, ids []string, isNow bool) {
	th := c.Theme()
	ui.Row(c).AlignSelf(ui.Stretch).AlignItems(ui.Start).Children(func() {
		label := ui.Text(c, u.hourLabel24(hour)).FontSize(10).Width(54).TextAlign(ui.End).Padding(4, 8, 4, 10)
		if isNow {
			label.Bold().TextColor(th.Accent)
		} else if len(ids) > 0 {
			label.Bold().TextColor(th.TextMuted)
		} else {
			label.TextColor(th.TextMuted.Alpha(0.7))
		}
		ui.Column(c).Grow(1).Children(func() {
			if isNow {
				ui.Row(c).AlignSelf(ui.Stretch).Height(2).Background(th.Accent)
			} else {
				ui.Row(c).AlignSelf(ui.Stretch).Height(1).Background(th.Border)
			}
			if len(ids) == 0 {
				ui.Column(c).Height(34)
				return
			}
			ui.Column(c).AlignSelf(ui.Stretch).Gap(5).Padding(6, 8, 6, 0).Children(func() {
				for _, id := range ids {
					u.timelineCard(c, id)
				}
			})
		})
	})
}

// timelineCard draws a todo as a compact event card embedded in a timeline.
func (u *uiApp) timelineCard(c *ui.Context, id string) {
	ctx := context.Background()
	t := u.app.Todo(id)
	if t == nil {
		return
	}
	th := c.Theme()
	done := t.Done()
	card := ui.Row(c).AlignSelf(ui.Stretch).Padding(7, 9).Radius(9).Gap(8).AlignItems(ui.Center).
		Cursor(ui.CursorPointer).Background(th.Surface).Border(1, th.Border)
	if id == u.app.SelectedTodo {
		card.Background(th.Accent.Alpha(0.10)).Border(1, th.Accent.Alpha(0.30))
	} else if card.Hovered() {
		card.Background(th.SurfaceHover)
	}
	card.OnClick(func() { u.openTodo(ctx, id) })
	card.Children(func() {
		boxLabel := u.tf("app.complete_label", t.Title)
		if done {
			boxLabel = u.tf("app.uncomplete_label", t.Title)
		}
		box := ui.Button(c, "").Width(16).Height(16).Padding(0).Radius(8).Border(1.5, th.TextMuted.Alpha(0.55)).Label(boxLabel)
		if done {
			box.Background(th.Accent).Border(0, th.Accent)
			box.Children(func() {
				components.Icon(c, lucide.Check).Size(9, 9).TextColor(th.AccentText)
			})
		} else {
			box.Background(ui.RGBA(0, 0, 0, 0))
		}
		if box.Clicked() {
			u.toggleDone(c, id)
			return
		}
		ui.Column(c).Gap(3).Grow(1).Children(func() {
			title := t.Title
			if title == "" {
				title = "—"
			}
			txt := ui.Text(c, title).FontSize(12.5).MaxLines(2).Ellipsis("…")
			if done {
				txt.TextColor(th.TextMuted)
			}
			meta := ui.Row(c).Gap(4)
			meta.Children(func() {
				if t.DueAt > 0 && !allDayDue(time.UnixMicro(t.DueAt)) {
					u.chip(c, lucide.Clock, u.clockLabel(time.UnixMicro(t.DueAt)), false)
				}
				if t.Priority > 0 {
					u.priorityChip(c, t.Priority)
				}
				for i, tag := range domain.SplitTags(t.Tags) {
					if i == 2 {
						u.chip(c, lucide.Tag, fmt.Sprintf("+%d", len(domain.SplitTags(t.Tags))-2), false)
						break
					}
					u.tagChip(c, tag, nil)
				}
			})
		})
	})
}

// timelineChip draws a compact todo chip for all-day or overdue rows.
func (u *uiApp) timelineChip(c *ui.Context, id string, warn bool) {
	ctx := context.Background()
	t := u.app.Todo(id)
	if t == nil {
		return
	}
	th := c.Theme()
	done := t.Done()
	fg := th.Border
	bg := th.Surface
	if warn {
		fg = warningColor(c).Alpha(0.35)
		bg = warningColor(c).Alpha(0.08)
	}
	chip := ui.Row(c).Padding(5, 8).Radius(8).Gap(6).AlignItems(ui.Center).MaxWidth(260).
		Cursor(ui.CursorPointer).Background(bg).Border(1, fg)
	if id == u.app.SelectedTodo {
		chip.Background(th.Accent.Alpha(0.10)).Border(1, th.Accent.Alpha(0.30))
	} else if chip.Hovered() {
		chip.Background(th.SurfaceHover)
	}
	chip.OnClick(func() { u.openTodo(ctx, id) })
	chip.Children(func() {
		boxLabel := u.tf("app.complete_label", t.Title)
		if done {
			boxLabel = u.tf("app.uncomplete_label", t.Title)
		}
		box := ui.Button(c, "").Width(14).Height(14).Padding(0).Radius(7).Border(1.5, th.TextMuted.Alpha(0.55)).Label(boxLabel)
		if done {
			box.Background(th.Accent).Border(0, th.Accent)
			box.Children(func() {
				components.Icon(c, lucide.Check).Size(8, 8).TextColor(th.AccentText)
			})
		} else {
			box.Background(ui.RGBA(0, 0, 0, 0))
		}
		if box.Clicked() {
			u.toggleDone(c, id)
			return
		}
		title := t.Title
		if title == "" {
			title = "—"
		}
		txt := ui.Text(c, title).FontSize(12).MaxLines(1).Ellipsis("…")
		if done {
			txt.TextColor(th.TextMuted)
		}
	})
}

// timelineChipRow draws an all-day or overdue row at the top of a timeline,
// aligned with the hour grid. It scrolls with the timeline.
func (u *uiApp) timelineChipRow(c *ui.Context, label string, ids []string, warn bool) {
	th := c.Theme()
	fg := th.TextMuted
	lineColor := th.Border
	if warn {
		fg = warningColor(c)
		lineColor = warningColor(c).Alpha(0.28)
	}
	ui.Row(c).AlignSelf(ui.Stretch).AlignItems(ui.Start).Children(func() {
		ui.Text(c, label).FontSize(10).Bold().Width(54).TextAlign(ui.End).Padding(4, 8, 4, 10).TextColor(fg)
		ui.Column(c).Grow(1).Children(func() {
			ui.Row(c).AlignSelf(ui.Stretch).Height(1).Background(lineColor)
			ui.Row(c).Wrap().Gap(5).AlignSelf(ui.Stretch).Padding(6, 8, 6, 0).Children(func() {
				for _, id := range ids {
					u.timelineChip(c, id, warn)
				}
			})
		})
	})
}

// timelineEndRow closes a full-day timeline with a 24:00 marker.
func (u *uiApp) timelineEndRow(c *ui.Context) {
	th := c.Theme()
	ui.Row(c).AlignSelf(ui.Stretch).AlignItems(ui.Start).Children(func() {
		ui.Text(c, u.hourLabel24(24)).FontSize(9.5).Width(54).TextAlign(ui.End).Padding(0, 8, 0, 10).TextColor(th.TextMuted.Alpha(0.65))
		ui.Column(c).Grow(1).Padding(0, 0, 0, 8).Children(func() {
			ui.Row(c).AlignSelf(ui.Stretch).Height(1).Background(th.Border)
		})
	})
}

// fullDayTimeline draws the 00:00-24:00 scrollable timeline for a day,
// including its all-day and overdue rows at the top.
func (u *uiApp) fullDayTimeline(c *ui.Context, scroll *ui.ScrollState, pending *bool, allDay, overdue []string, byHour map[int][]string, isToday bool) {
	if *pending && scroll.MaxY > 0 {
		target := 8
		if isToday {
			target = time.Now().Hour() - 1
		} else if len(byHour) > 0 {
			minHour := 23
			for h := range byHour {
				if h < minHour {
					minHour = h
				}
			}
			target = minHour - 1
		}
		if target < 0 {
			target = 0
		}
		y := float32(target) * timelineHourBaseHeight
		if y > scroll.MaxY {
			y = scroll.MaxY
		}
		scroll.Y = y
		*pending = false
	} else if *pending && u.win != nil {
		u.win.Invalidate()
	}
	ui.Scroll(c).Grow(1).TrackScroll(scroll).Padding(0, 12, 0, 0).
		Scrollbars(u.scrollBarsOn()).ScrollbarStyle(u.scrollbarStyle(c)).HandleInput(u.scrollInput).Children(func() {
		ui.Column(c).AlignSelf(ui.Stretch).Padding(4, 0, 8, 0).Children(func() {
			if len(overdue) > 0 {
				u.timelineChipRow(c, u.t("app.overdue"), overdue, true)
			}
			if len(allDay) > 0 {
				u.timelineChipRow(c, u.t("app.all_day"), allDay, false)
			}
			nowHour := -1
			if isToday {
				nowHour = time.Now().Hour()
			}
			for h := 0; h < 24; h++ {
				u.timelineHourRow(c, h, byHour[h], h == nowHour)
			}
			u.timelineEndRow(c)
		})
	})
}

// todayTimelineBody shows Today as a 24-hour timeline with a current-time
// marker and all-day/overdue rows at the top.
func (u *uiApp) todayTimelineBody(c *ui.Context) {
	allDay, overdue, byHour := u.todaySchedule()
	u.fullDayTimeline(c, &u.todayTimelineScroll, &u.todayTimelinePending, allDay, overdue, byHour, true)
}

// upcomingSelectedDay shows one selected upcoming day as a full 24-hour
// timeline with an all-day section above it.
func (u *uiApp) upcomingSelectedDay(c *ui.Context, day time.Time, ids []string) {
	th := c.Theme()
	allDay, byHour := u.daySchedule(ids)
	card := ui.Column(c).AlignSelf(ui.Stretch).Radius(12).Background(th.Background).Border(1, th.Border).Clip()
	card.Children(func() {
		head := ui.Row(c).AlignSelf(ui.Stretch).Padding(10, 10).Gap(8).AlignItems(ui.Center)
		head.Children(func() {
			ui.Column(c).Width(6).Height(6).Radius(3).Background(th.Accent)
			ui.Text(c, u.dayHeading(day)).FontSize(10.5).Bold().TextColor(th.Accent)
			ui.Spacer(c)
			if len(ids) > 0 {
				pill := ui.Row(c).Height(18).Padding(0, 7).Radius(9).Background(th.Accent.Alpha(0.12))
				pill.Children(func() {
					ui.Text(c, fmt.Sprint(len(ids))).FontSize(9).TextColor(th.Accent)
				})
			}
		})
	})
	u.fullDayTimeline(c, &u.upcomingTimelineScroll, &u.upcomingTimelinePending, allDay, nil, byHour, false)
}

// daySchedule splits a day's todo ids into all-day items and timed items
// grouped by their local hour.
func (u *uiApp) daySchedule(ids []string) (allDay []string, byHour map[int][]string) {
	byHour = make(map[int][]string)
	for _, id := range ids {
		t := u.todoByID(id)
		if t == nil || t.DueAt == 0 {
			allDay = append(allDay, id)
			continue
		}
		due := time.UnixMicro(t.DueAt).Local()
		if allDayDue(due) {
			allDay = append(allDay, id)
			continue
		}
		byHour[due.Hour()] = append(byHour[due.Hour()], id)
	}
	for h := range byHour {
		sort.SliceStable(byHour[h], func(i, j int) bool {
			a, b := u.todoByID(byHour[h][i]), u.todoByID(byHour[h][j])
			if a == nil || b == nil {
				return false
			}
			return a.DueAt < b.DueAt
		})
	}
	return allDay, byHour
}

// hourLabel formats a whole hour with the user's clock format.
func (u *uiApp) hourLabel(hour int) string {
	now := time.Now()
	return u.clockLabel(time.Date(now.Year(), now.Month(), now.Day(), hour, 0, 0, 0, now.Location()))
}

// upcomingDayRows draws a day's tasks as an all-day list followed by an
// hourly timeline.
func (u *uiApp) upcomingDayRows(c *ui.Context, ids []string) {
	th := c.Theme()
	allDay, byHour := u.daySchedule(ids)
	if len(allDay) > 0 {
		if len(byHour) > 0 {
			ui.Row(c).AlignSelf(ui.Stretch).Padding(6, 12, 2, 12).Children(func() {
				ui.Text(c, u.t("app.all_day")).FontSize(9.5).Bold().TextColor(th.TextMuted)
			})
		}
		ui.Column(c).AlignSelf(ui.Stretch).Gap(5).Padding(4, 8, 4, 8).Children(func() {
			for _, id := range allDay {
				u.timelineCard(c, id)
			}
		})
	}
	if len(byHour) == 0 {
		return
	}
	minHour, maxHour := 23, 0
	for h := range byHour {
		if h < minHour {
			minHour = h
		}
		if h > maxHour {
			maxHour = h
		}
	}
	startHour := minHour - 1
	if startHour < 0 {
		startHour = 0
	}
	endHour := maxHour + 1
	if endHour > 23 {
		endHour = 23
	}
	if len(allDay) > 0 {
		ui.Divider(c)
	}
	ui.Column(c).AlignSelf(ui.Stretch).Padding(2, 0, 8, 0).Children(func() {
		for h := startHour; h <= endHour; h++ {
			u.timelineHourRow(c, h, byHour[h], false)
		}
	})
}

func (u *uiApp) content(c *ui.Context) {
	if u.pendingUI != nil {
		fn := u.pendingUI
		u.pendingUI = nil
		fn(c)
	}
	defer u.syncAppMenu()
	u.bindShortcuts(c)
	defer u.deleteConfirmDialog(c)
	defer u.quickAddDialog(c)
	defer u.imagePreviewDialog(c)
	top := sidebar.HeaderHeight(c) + 12
	ui.Column(c).Fill().Padding(top, 24, 16, 24).Gap(12).Children(func() {
		header := ui.Row(c).AlignSelf(ui.Stretch).Gap(12)
		header.Children(func() {
			ui.Column(c).Gap(2).Children(func() {
				ui.Text(c, u.dateOnly(time.Now())).FontSize(9.5).Bold().TextColor(c.Theme().TextMuted)
				ui.Text(c, u.viewTitle()).FontSize(26).Bold()
				if sub := u.viewSub(); sub != "" {
					ui.Text(c, sub).FontSize(11).TextColor(c.Theme().TextMuted)
				}
			})
			ui.Spacer(c)
			if u.app.View == app.ViewToday {
				idx := 0
				if u.todayTimeline {
					idx = 1
				}
				if ui.Segmented(c, &idx, u.t("app.view_list"), u.t("app.view_timeline")).Changed() {
					u.todayTimeline = idx == 1
					if u.todayTimeline {
						u.todayTimelinePending = true
					}
				}
			}
			if (u.app.View == app.ViewProject || u.app.View == app.ViewInbox) && len(u.app.Todos) > 0 {
				group := ui.Row(c).Height(24).Padding(0, 8).Gap(4).Radius(6).Border(1, c.Theme().Border).Cursor(ui.CursorPointer).Label(u.t("app.group"))
				if u.groupByTag {
					group.Background(c.Theme().Accent.Alpha(0.12))
				}
				group.Children(func() {
					ic := components.Icon(c, lucide.Columns3).Size(11, 11)
					txt := ui.Text(c, u.t("app.group")).FontSize(10)
					if u.groupByTag {
						ic.TextColor(c.Theme().Accent)
						txt.TextColor(c.Theme().Accent)
					} else {
						ic.TextColor(c.Theme().TextMuted)
						txt.TextColor(c.Theme().TextMuted)
					}
				})
				group.OnClick(func() { u.groupByTag = !u.groupByTag })
			}
		})
		if u.app.View != app.ViewSearch && u.app.View != app.ViewCompleted {
			if len(u.app.Todos) > 0 && (u.summaryOpen() > 0 || u.overdueCount() > 0) {
				summary := ui.Row(c).Gap(7).AlignSelf(ui.Stretch)
				summary.Children(func() {
					ui.Row(c).Height(22).Padding(0, 8).Gap(5).Radius(11).Background(c.Theme().Surface).Children(func() {
						ui.Text(c, u.tf("app.open_count", u.summaryOpen())).FontSize(10).TextColor(c.Theme().TextMuted)
					})
					if n := u.overdueCount(); n > 0 {
						warn := warningColor(c)
						ui.Row(c).Height(22).Padding(0, 8).Gap(5).Radius(11).Background(warn.Alpha(0.12)).Children(func() {
							ui.Text(c, u.tf("app.overdue_count", n)).FontSize(10).TextColor(warn)
						})
					}
					if done, total := u.dayProgress(); u.app.View == app.ViewToday && total > 0 && done > 0 {
						pct := float32(done) / float32(total)
						bar := ui.Row(c).Width(88).Height(4).Radius(2).Background(c.Theme().Border).AlignSelf(ui.Center)
						width := bar.Animate("progress", 88*pct, 240*time.Millisecond)
						bar.Children(func() {
							ui.Column(c).Width(width).Height(4).Radius(2).Background(c.Theme().Accent)
						})
						ui.Text(c, fmt.Sprintf("%d%%", int(pct*100+0.5))).FontSize(9.5).TextColor(c.Theme().TextMuted)
					}
				})
			}
			quick := ui.Row(c).AlignSelf(ui.Stretch).Height(44).Padding(0, 12).Gap(10).Radius(11).Border(1, c.Theme().Border).Background(c.Theme().Surface)
			quick.Children(func() {
				plus := ui.Column(c).Width(22).Height(22).Center().Radius(6).Background(c.Theme().Accent.Alpha(0.12))
				plus.Children(func() { components.Icon(c, lucide.Plus).Size(12, 12).TextColor(c.Theme().Accent) })
				hint := u.t("app.add_task_hint")
				if u.app.View == app.ViewUpcoming && u.upcomingDay > 0 {
					hint = u.tf("app.add_to_day", u.shortDate(u.upcomingDays()[u.upcomingDay-1]))
				}
				u.clearTitleDateOff(&u.newTodoDateOffText, u.newTodo)
				titleText, selS, selE, shifted := u.separateTitleDate(u.newTodo, u.newTodoDateOffText, u.newTodoSelStart, u.newTodoSelEnd)
				if shifted {
					u.newTodo = titleText
				}
				in := ui.TextInputBase(c, &u.newTodo).FontSize(12.5).Grow(1).Placeholder(hint)
				if shifted {
					in.SetTextSelection(selS, selE)
				}
				if start, end, ok := u.titleDateSpan(u.newTodo, u.newTodoDateOffText); ok {
					in.TextRanges(ui.TextRange{Start: start, End: end, Color: c.Theme().Accent})
				}
				in = u.titleDateHighlight(c, in, u.newTodo, u.newTodoDateOffText, 12.5, 400, 0, false)
				u.newTodoSelStart, u.newTodoSelEnd = in.TextSelection()
				in.OnSubmit(u.addRootTodo)
				in.OnShortcut(shortcutMod(), ui.KeyEnter, u.addRootTodo)
				in.OnTextKey(func(k ui.TextKey) bool {
					return u.cancelTitleDateKey(k, u.newTodo, u.newTodoSelStart, u.newTodoSelEnd, &u.newTodoDateOffText)
				})
				ui.Text(c, "Enter").FontSize(9).TextColor(c.Theme().TextMuted)
			})
		}
		if u.app.View == app.ViewUpcoming {
			u.upcomingBody(c)
			return
		}
		if u.app.View == app.ViewCompleted {
			u.completedBody(c)
			return
		}
		if u.app.View == app.ViewToday && u.todayTimeline {
			u.todayTimelineBody(c)
			return
		}
		if len(u.app.Todos) == 0 {
			empty := u.t("app.no_tasks")
			hint := u.t("app.empty_hint")
			icon := lucide.Inbox
			switch u.app.View {
			case app.ViewSearch:
				empty = u.t("app.no_matches")
				hint = u.t("app.empty_search_hint")
				icon = lucide.Search
			case app.ViewToday:
				icon = lucide.CalendarDays
			case app.ViewInbox:
				empty = u.t("app.inbox_empty")
				hint = u.t("app.inbox_empty_hint")
			case app.ViewCompleted:
				empty = u.t("app.completed_empty")
				hint = u.t("app.completed_empty_hint")
				icon = lucide.CircleCheck
			}
			ui.Column(c).Grow(1).Center().Gap(7).Children(func() {
				components.Icon(c, icon).Size(30, 30).TextColor(c.Theme().TextMuted.Alpha(0.6))
				ui.Text(c, empty).FontSize(12).TextColor(c.Theme().TextMuted)
				ui.Text(c, hint).FontSize(10.5).TextColor(c.Theme().TextMuted.Alpha(0.8))
			})
			return
		}
		if (u.app.View == app.ViewProject || u.app.View == app.ViewInbox) && u.groupByTag {
			u.board(c)
			return
		}
		if u.app.View.Flat() {
			u.list.Key = func(i int) any {
				if i < 0 || i >= len(u.app.Todos) {
					return nil
				}
				return u.app.Todos[i].ID
			}
			ui.List(c, &u.list, len(u.app.Todos), func(i int) {
				if i < 0 || i >= len(u.app.Todos) {
					return
				}
				u.row(c, u.app.Todos[i].ID, false)
			}).Grow(1).Padding(0, 12, 0, 0).Scrollbars(u.scrollBarsOn()).ScrollbarStyle(u.scrollbarStyle(c)).HandleInput(u.scrollInput)
		} else {
			// The rows draw their own indent and arrow, so a row's
			// background reaches the column's edges like the quick add.
			u.outline.List.MoveAnimation = &ui.Snappy
			u.outline.Prefix = func(ui.OutlineRow) {}
			u.treeBody(c, func() {
				ui.Outline(c, &u.outline, u.app.Roots(), u.app.Children, func(id string) {
					u.row(c, id, true)
				}).Grow(1).Padding(0, 12, 0, 0).Scrollbars(u.scrollBarsOn()).ScrollbarStyle(u.scrollbarStyle(c)).HandleInput(u.scrollInput)
			})
		}
		u.searchPalette(c)
	})
}

// searchState is the ⌘K palette: what is typed, the results and the row
// chosen.
type searchState struct {
	open        bool
	query       string
	projectOnly bool
	sel         int
	results     []domain.Todo
	list        ui.ListState
	dirty       bool
	move        bool
	focus       bool
}

// openSearchPalette shows the search over every unfinished todo.
func (u *uiApp) openSearchPalette() {
	u.spotlight.open = true
	u.spotlight.query = ""
	u.spotlight.projectOnly = false
	u.spotlight.sel = 0
	u.spotlight.dirty = true
	u.spotlight.move = true
	u.spotlight.focus = true
}

// quickAddState is the ⌘N quick add dialog: one title field that adds the
// todo to the current project on Enter.
type quickAddState struct {
	open        bool
	title       string
	focus       bool
	dateOffText string
	selStart    int
	selEnd      int
}

// openQuickAddDialog shows the quick add dialog with an empty field.
func (u *uiApp) openQuickAddDialog() {
	u.quickAdd.open = true
	u.quickAdd.title = ""
	u.quickAdd.focus = true
	u.quickAdd.dateOffText = ""
}

func (u *uiApp) closeQuickAddDialog() {
	u.quickAdd.open = false
	u.quickAdd.title = ""
	u.quickAdd.focus = false
	u.quickAdd.dateOffText = ""
}

// submitQuickAddDialog adds the typed title to the current project and
// closes the dialog.
func (u *uiApp) submitQuickAddDialog() {
	title := strings.TrimSpace(u.quickAdd.title)
	if title == "" {
		return
	}
	if err := u.addTodoTitle(u.quickAdd.title, titleDateCancelled(u.quickAdd.dateOffText, title)); err != nil {
		u.fail(err)
		return
	}
	u.closeQuickAddDialog()
}

// quickAddProject is the project a todo added from the quick add dialog
// goes into, as App.AddTodo picks it.
func (u *uiApp) quickAddProject() *domain.Project {
	id := u.app.SelectedProject
	if u.app.View != app.ViewProject && u.app.Settings.DefaultProject != "" {
		id = u.app.Settings.DefaultProject
	}
	p := u.app.Project(id)
	if p == nil || p.ArchivedAt != 0 {
		return nil
	}
	return p
}

// quickAddDialog is the ⌘N dialog: one line to type a todo's title, Enter
// adds it to the current project, Escape closes it.
func (u *uiApp) quickAddDialog(c *ui.Context) {
	if !u.quickAdd.open {
		return
	}
	th := c.Theme()
	hint := u.t("app.quick_add_hint")
	if p := u.quickAddProject(); p != nil {
		hint = u.tf("app.quick_add_hint_project", u.projectLabel(*p))
	}
	ui.DialogBase(c, &u.quickAdd.open, func(backdrop, panel ui.Element) {
		backdrop.Background(ui.RGBA(0, 0, 0, 0.30))
		panel.Width(560).MaxWidthPercent(100).Padding(0).Gap(0).
			Background(th.Background).Border(1, th.Border).Radius(14).Label(u.t("app.quick_add_title"))
		ui.Row(c).AlignSelf(ui.Stretch).Height(54).Padding(0, 16).Gap(10).AlignItems(ui.Center).Children(func() {
			components.Icon(c, lucide.SquarePen).Size(16, 16).TextColor(th.TextMuted)
			u.clearTitleDateOff(&u.quickAdd.dateOffText, u.quickAdd.title)
			titleText, selS, selE, shifted := u.separateTitleDate(u.quickAdd.title, u.quickAdd.dateOffText, u.quickAdd.selStart, u.quickAdd.selEnd)
			if shifted {
				u.quickAdd.title = titleText
			}
			in := ui.TextInput(c, &u.quickAdd.title).Height(30).Grow(1).
				Placeholder(hint).Label(u.t("app.quick_add_title"))
			in.Background(ui.RGBA(0, 0, 0, 0)).Border(0, th.Border)
			if shifted {
				in.SetTextSelection(selS, selE)
			}
			if start, end, ok := u.titleDateSpan(u.quickAdd.title, u.quickAdd.dateOffText); ok {
				in.TextRanges(ui.TextRange{Start: start, End: end, Color: th.Accent})
			}
			in = u.titleDateHighlight(c, in, u.quickAdd.title, u.quickAdd.dateOffText, th.FontSize, 400, th.Space(2.5), false)
			u.quickAdd.selStart, u.quickAdd.selEnd = in.TextSelection()
			in.OnSubmit(u.submitQuickAddDialog)
			in.OnTextKey(func(k ui.TextKey) bool {
				if k.Key == ui.KeyEscape {
					u.closeQuickAddDialog()
					return true
				}
				if u.cancelTitleDateKey(k, u.quickAdd.title, u.quickAdd.selStart, u.quickAdd.selEnd, &u.quickAdd.dateOffText) {
					return true
				}
				return false
			})
			if u.quickAdd.focus {
				in.AutoFocus()
				u.quickAdd.focus = false
			}
			u.kbd(c, "esc")
		})
	})
}

// searchPalette is the Spotlight-like search: typing filters every
// unfinished todo by its title, tags and project; Enter opens the chosen
// one and Escape closes it.
func (u *uiApp) searchPalette(c *ui.Context) {
	if !u.spotlight.open {
		return
	}
	th := c.Theme()
	ui.DialogBase(c, &u.spotlight.open, func(backdrop, panel ui.Element) {
		backdrop.Background(ui.RGBA(0, 0, 0, 0.30))
		panel.Width(600).MaxWidthPercent(100).MaxHeightPercent(100).Padding(0).Gap(0).
			Background(th.Background).Border(1, th.Border).Radius(14).Label(u.t("app.search_title"))
		ui.Row(c).AlignSelf(ui.Stretch).Height(54).Padding(0, 16).Gap(10).AlignItems(ui.Center).Children(func() {
			components.Icon(c, lucide.Search).Size(16, 16).TextColor(th.TextMuted)
			in := ui.TextInput(c, &u.spotlight.query).Height(30).Grow(1).
				Placeholder(u.t("app.search_palette_hint")).Label(u.t("app.search_title"))
			in.Background(ui.RGBA(0, 0, 0, 0)).Border(0, th.Border)
			in.OnTextKey(u.searchKey)
			in.OnSubmit(u.openSelectedResult)
			if in.Changed() {
				u.spotlight.dirty = true
			}
			if u.spotlight.focus {
				in.AutoFocus()
				u.spotlight.focus = false
			}
			u.kbd(c, "esc")
		})
		if u.spotlight.dirty {
			u.spotlight.dirty = false
			u.spotlight.results = u.searchTodos(u.spotlight.query)
			u.spotlight.sel = 0
			u.spotlight.move = true
		}
		if u.spotlight.sel >= len(u.spotlight.results) {
			u.spotlight.sel = max(0, len(u.spotlight.results)-1)
		}
		ui.Divider(c)
		if len(u.spotlight.results) == 0 {
			ui.Column(c).AlignSelf(ui.Stretch).Height(132).Center().Gap(7).Children(func() {
				components.Icon(c, lucide.Search).Size(22, 22).TextColor(th.TextMuted.Alpha(0.55))
				ui.Text(c, u.t("app.search_palette_empty")).FontSize(11).TextColor(th.TextMuted)
			})
		} else {
			height := min(float32(len(u.spotlight.results))*46, 336)
			u.spotlight.list.Key = func(i int) any {
				if i < 0 || i >= len(u.spotlight.results) {
					return nil
				}
				return u.spotlight.results[i].ID
			}
			if u.spotlight.move {
				u.spotlight.list.ScrollIntoView(u.spotlight.sel)
				u.spotlight.move = false
			}
			ui.List(c, &u.spotlight.list, len(u.spotlight.results), func(i int) {
				u.searchRow(c, i)
			}).Height(height).Padding(0, 8, 0, 8).Scrollbars(u.scrollBarsOn()).ScrollbarStyle(u.scrollbarStyle(c)).HandleInput(u.scrollInput)
		}
		ui.Divider(c)
		ui.Row(c).AlignSelf(ui.Stretch).Height(38).Padding(0, 14).Gap(6).AlignItems(ui.Center).Children(func() {
			u.kbd(c, "↑↓")
			ui.Text(c, u.t("app.search_move")).FontSize(9.5).TextColor(th.TextMuted)
			u.kbd(c, "↵")
			ui.Text(c, u.t("app.search_open")).FontSize(9.5).TextColor(th.TextMuted)
			u.kbd(c, "esc")
			ui.Text(c, u.t("app.search_close")).FontSize(9.5).TextColor(th.TextMuted)
			ui.Spacer(c)
			scope := 1
			if u.spotlight.projectOnly {
				scope = 0
			}
			if ui.Segmented(c, &scope, u.t("app.search_scope_project"), u.t("app.search_scope_all")).Changed() {
				u.spotlight.projectOnly = scope == 0
				u.spotlight.dirty = true
			}
		})
	})
}

// searchTodos filters every unfinished todo by the space-separated words of
// query: a title that starts with one, then a title that holds it, then tags
// and the project.
func (u *uiApp) searchTodos(query string) []domain.Todo {
	terms := strings.Fields(strings.ToLower(query))
	type ranked struct {
		todo  domain.Todo
		score int
	}
	kept := make([]ranked, 0, len(u.app.AllTodos))
	scopeProject := u.app.SelectedProject
	for _, t := range u.app.AllTodos {
		if t.DeletedAt != 0 || t.Status != 0 {
			continue
		}
		if u.spotlight.projectOnly {
			if t.ProjectID != scopeProject {
				continue
			}
		} else if p := u.app.Project(t.ProjectID); p != nil && p.ArchivedAt != 0 {
			continue
		}
		title := strings.ToLower(t.Title)
		tags := strings.ToLower(strings.ReplaceAll(t.Tags, ",", " "))
		project := ""
		if p := u.app.Project(t.ProjectID); p != nil {
			project = strings.ToLower(u.projectLabel(*p))
		}
		score, ok := 0, true
		for _, term := range terms {
			switch {
			case strings.HasPrefix(title, term):
			case strings.Contains(title, term):
				score += 1
			case strings.Contains(tags, term):
				score += 3
			case strings.Contains(project, term):
				score += 4
			default:
				ok = false
			}
			if !ok {
				break
			}
		}
		if ok {
			kept = append(kept, ranked{todo: t, score: score})
		}
	}
	sort.SliceStable(kept, func(i, j int) bool {
		if kept[i].score != kept[j].score {
			return kept[i].score < kept[j].score
		}
		a, b := kept[i].todo, kept[j].todo
		if a.DueAt != b.DueAt {
			if a.DueAt == 0 {
				return false
			}
			if b.DueAt == 0 {
				return true
			}
			return a.DueAt < b.DueAt
		}
		return a.Rank < b.Rank
	})
	out := make([]domain.Todo, len(kept))
	for i := range kept {
		out[i] = kept[i].todo
	}
	return out
}

// searchRow is one result: its circle, title, due and project.
func (u *uiApp) searchRow(c *ui.Context, i int) {
	if i < 0 || i >= len(u.spotlight.results) {
		return
	}
	t := u.spotlight.results[i]
	th := c.Theme()
	chosen := i == u.spotlight.sel
	row := ui.Row(c).AlignSelf(ui.Stretch).Height(46).Padding(0, 10).Gap(10).Radius(8).
		Cursor(ui.CursorPointer).Label(t.Title)
	if chosen {
		row.Background(th.Accent.Alpha(0.10))
	} else if row.Hovered() {
		row.Background(th.Surface)
	}
	row.Children(func() {
		box := ui.Column(c).Width(15).Height(15).Radius(8)
		if chosen {
			box.Border(1.5, th.Accent)
		} else {
			box.Border(1.5, th.TextMuted.Alpha(0.45))
		}
		ui.Column(c).Grow(1).Gap(2).MinWidth(0).Children(func() {
			title := ui.Text(c, t.Title).FontSize(12.5).SingleLine()
			if chosen {
				title.TextColor(th.Accent)
			}
			meta := ui.Row(c).Gap(6)
			meta.Children(func() {
				if t.DueAt > 0 {
					u.chip(c, lucide.Clock, u.dueLabel(time.UnixMicro(t.DueAt)), false)
				}
				if p := u.app.Project(t.ProjectID); p != nil {
					ui.Text(c, u.projectLabel(*p)).FontSize(9.5).TextColor(th.TextMuted)
				}
			})
		})
		if chosen {
			components.Icon(c, lucide.CornerDownLeft).Size(12, 12).TextColor(th.Accent)
		}
	})
	row.OnClick(func() { u.openSearchResult(t.ID) })
}

// kbd is a key cap, as the palette's hints show one.
func (u *uiApp) kbd(c *ui.Context, label string) ui.Element {
	k := ui.Text(c, label).FontSize(9).TextColor(c.Theme().TextMuted)
	k.Height(18).Padding(0, 5).Radius(4).Background(c.Theme().Surface).Border(1, c.Theme().Border)
	return k
}

// searchKey moves the choice and closes the palette; other keys type.
func (u *uiApp) searchKey(k ui.TextKey) bool {
	last := len(u.spotlight.results) - 1
	switch k.Key {
	case ui.KeyDown:
		if u.spotlight.sel < last {
			u.spotlight.sel++
			u.spotlight.move = true
		}
		return true
	case ui.KeyUp:
		if u.spotlight.sel > 0 {
			u.spotlight.sel--
			u.spotlight.move = true
		}
		return true
	case ui.KeyPageDown:
		u.spotlight.sel = min(last, u.spotlight.sel+8)
		u.spotlight.move = true
		return true
	case ui.KeyPageUp:
		u.spotlight.sel = max(0, u.spotlight.sel-8)
		u.spotlight.move = true
		return true
	case ui.KeyTab:
		if k.Mods == 0 || k.Mods == ui.Shift {
			u.spotlight.projectOnly = !u.spotlight.projectOnly
			u.spotlight.dirty = true
			return true
		}
		return false
	case ui.KeyEscape:
		u.spotlight.open = false
		return true
	}
	return false
}

func (u *uiApp) openSelectedResult() {
	if u.spotlight.sel < 0 || u.spotlight.sel >= len(u.spotlight.results) {
		return
	}
	u.openSearchResult(u.spotlight.results[u.spotlight.sel].ID)
}

func (u *uiApp) openSearchResult(id string) {
	u.spotlight.open = false
	if !u.revealTodo(context.Background(), id) {
		u.fail(errors.New("todo not found"))
	}
}

// toggleDone completes or restores a todo. Completing shows a toast with an
// undo action, since the row leaves the list.
const navDepth = 50

// locateTodo finds a todo by id even when the current view does not list it.
func (u *uiApp) locateTodo(id string) *domain.Todo {
	for i := range u.app.AllTodos {
		if u.app.AllTodos[i].ID == id && u.app.AllTodos[i].DeletedAt == 0 {
			return &u.app.AllTodos[i]
		}
	}
	return nil
}

// revealTodo switches to a view that contains the todo, then selects it.
func (u *uiApp) revealTodo(ctx context.Context, id string) bool {
	t := u.locateTodo(id)
	if t == nil {
		return false
	}
	if u.app.Todo(id) == nil {
		if err := u.app.SelectProject(ctx, t.ProjectID); err != nil {
			u.fail(err)
			return false
		}
		if u.app.Todo(id) == nil {
			return false
		}
	}
	if err := u.app.SelectTodo(ctx, id); err != nil {
		u.fail(err)
		return false
	}
	// Open every parent, so a nested todo is on screen rather than folded
	// away under a closed row.
	for parent := t.ParentID; parent != ""; {
		u.outline.Open.Add(parent)
		p := u.locateTodo(parent)
		if p == nil {
			break
		}
		parent = p.ParentID
	}
	u.outline.Open.Add(id)
	u.draftFor = ""
	u.scrollToTodo(id)
	return true
}

// scrollToTodo brings the todo's row into view in whichever list shows it.
func (u *uiApp) scrollToTodo(id string) {
	if u.app.View == app.ViewCompleted {
		for i, tid := range u.visibleTodoIDs() {
			if tid == id {
				u.outline.List.ScrollIntoView(i)
				return
			}
		}
		return
	}
	if u.app.View.Flat() {
		for i, t := range u.app.Todos {
			if t.ID == id {
				u.list.ScrollIntoView(i)
				return
			}
		}
		return
	}
	index := 0
	var walk func(ids []string) bool
	walk = func(ids []string) bool {
		for _, rid := range ids {
			if rid == id {
				u.outline.List.ScrollIntoView(index)
				return true
			}
			index++
			if u.outline.Open.Has(rid) && walk(u.app.Children(rid)) {
				return true
			}
		}
		return false
	}
	walk(u.app.Roots())
}

// openTodo selects a todo and records the previous one, clearing any forward
// history: the user started a new path.
// reminderFor is the time the row menu sets a reminder at: the selected
// todo's chosen lead, or the default lead for another todo.
func (u *uiApp) reminderFor(id string) time.Time {
	lead := u.defaultReminderLead()
	if u.app.SelectedTodo == id {
		lead = u.reminderLead
	}
	return u.reminderFireAtFor(u.todoByID(id), lead)
}

func (u *uiApp) openTodo(ctx context.Context, id string) {
	if id == "" {
		return
	}
	if id == u.app.SelectedTodo {
		return
	}
	prev := u.app.SelectedTodo
	if !u.revealTodo(ctx, id) {
		return
	}
	if prev != "" {
		u.navBack = append(u.navBack, prev)
		if len(u.navBack) > navDepth {
			u.navBack = u.navBack[len(u.navBack)-navDepth:]
		}
	}
	u.navForward = nil
}

// goBack opens the todo visited before the current one, skipping any that
// were deleted or hidden since.
func (u *uiApp) goBack(ctx context.Context) {
	for len(u.navBack) > 0 {
		id := u.navBack[len(u.navBack)-1]
		u.navBack = u.navBack[:len(u.navBack)-1]
		if u.locateTodo(id) == nil {
			continue
		}
		cur := u.app.SelectedTodo
		if !u.revealTodo(ctx, id) {
			continue
		}
		if cur != "" && cur != id {
			u.navForward = append(u.navForward, cur)
		}
		return
	}
}

// goForward returns to the todo the last Back left, until a new todo is
// opened.
func (u *uiApp) goForward(ctx context.Context) {
	for len(u.navForward) > 0 {
		id := u.navForward[len(u.navForward)-1]
		u.navForward = u.navForward[:len(u.navForward)-1]
		if u.locateTodo(id) == nil {
			continue
		}
		cur := u.app.SelectedTodo
		if !u.revealTodo(ctx, id) {
			continue
		}
		if cur != "" && cur != id {
			u.navBack = append(u.navBack, cur)
		}
		return
	}
}

const (
	completeDuration = 170 * time.Millisecond
	archiveDuration  = 180 * time.Millisecond
	deleteDuration   = 200 * time.Millisecond
	soundUndo        = "/System/Library/Sounds/Pop.aiff"
)

// deleteProgress is how far a deleted row has faded and slid away, from 0
// to 1.
func deleteProgress(at time.Time) float32 {
	p := float32(time.Since(at)) / float32(deleteDuration)
	if p < 0 {
		return 0
	}
	if p > 1 {
		return 1
	}
	return p
}

// playSound plays a short system sound when the app window is shown and
// sounds are on; previews and tests stay quiet. Decoded sounds play in
// process at once; anything else falls back to afplay or the shell beep.
func (u *uiApp) playSound(path string) {
	if (u.win == nil && u.settingsWin == nil && u.manageWin == nil) || !u.app.Settings.Sound {
		return
	}
	if path != "" {
		if s := loadSound(path); s != nil {
			go s.Play()
			return
		}
	}
	go func() {
		if runtime.GOOS == "darwin" && path != "" {
			if err := exec.Command("/usr/bin/afplay", path).Run(); err == nil {
				return
			}
		}
		mygo.Shell.Beep()
	}()
}

func (u *uiApp) isDone(id string) bool {
	for _, t := range u.app.AllTodos {
		if t.ID == id {
			return t.Status == 1
		}
	}
	return false
}

// commitComplete marks the todo done. The fade the row plays before this
// keeps the action visible, without making the data wait on a timer.
func (u *uiApp) commitComplete(ctx context.Context, id string) {
	t := u.locateTodo(id)
	if t == nil || t.Status != 0 {
		return
	}
	if err := u.app.SetDone(ctx, id, true); err != nil {
		u.fail(err)
		return
	}
	u.draftFor = ""
	if u.activityWin != nil {
		u.loadActivity()
	}
}

// startComplete fades the row for a beat, then marks it done. The toast and
// its undo appear at once, so the feedback does not wait for the fade.
func (u *uiApp) startComplete(c *ui.Context, id, title string) {
	if u.app.SelectedTodo == id {
		u.app.SelectedTodo = ""
		u.draftFor = ""
	}
	undo := func() {
		if u.isDone(id) {
			if err := u.app.SetDone(context.Background(), id, false); err != nil {
				u.fail(err)
			}
			u.draftFor = ""
			u.playSound(soundUndo)
			if u.activityWin != nil {
				u.loadActivity()
			}
			u.revealUndoneTodo(id)
			return
		}
		if u.completingID == id {
			u.completeGen++
			u.completingID = ""
			if u.win != nil {
				u.win.Invalidate()
			}
		}
	}
	u.showUndoToast(c, u.tf("app.completed_toast", title), undo)
	u.playSound(u.completeSoundPath())

	if u.win == nil {
		u.commitComplete(context.Background(), id)
		return
	}
	gen := u.completeGen + 1
	u.completeGen = gen
	u.completingID = id
	u.completingAt = time.Now()
	const steps = 10
	for i := 1; i <= steps; i++ {
		i := i
		time.AfterFunc(completeDuration*time.Duration(i)/steps, func() {
			if u.win == nil {
				return
			}
			u.win.Update(func() {
				if u.completeGen != gen {
					return
				}
				if i == steps {
					u.completingID = ""
					u.commitComplete(context.Background(), id)
				}
			})
		})
	}
}

func (u *uiApp) toggleDone(c *ui.Context, id string) {
	ctx := context.Background()
	t := u.app.Todo(id)
	if t == nil {
		return
	}
	if t.Done() {
		if err := u.app.SetDone(ctx, id, false); err != nil {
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
	u.startComplete(c, id, t.Title)
}

// tagColor is the tag's chosen color, or the automatic one it has when
// the user has not chosen a color.
func (u *uiApp) tagColor(c *ui.Context, name string) ui.Color {
	if color, ok := parseHexColor(u.app.TagColor(name)); ok {
		return color
	}
	return automaticTagColor(c, name)
}

func parseHexColor(s string) (ui.Color, bool) {
	if (len(s) != 7 && len(s) != 9) || s[0] != '#' {
		return ui.Color{}, false
	}
	if _, err := strconv.ParseUint(s[1:], 16, 32); err != nil {
		return ui.Color{}, false
	}
	return ui.Hex(s), true
}

func automaticTagColor(c *ui.Context, name string) ui.Color {
	palette := []ui.Color{ui.Hex("#3d6d9e"), ui.Hex("#a34f68"), ui.Hex("#b07923"), ui.Hex("#2f6f5e")}
	if c.Theme().Dark {
		palette = []ui.Color{ui.Hex("#79a8d6"), ui.Hex("#d98ba2"), ui.Hex("#d3a45b"), ui.Hex("#74b7a1")}
	}
	sum := 0
	for _, r := range name {
		sum = (sum*31 + int(r)) % 100000
	}
	return palette[sum%len(palette)]
}

func (u *uiApp) allTags() []string {
	tags := u.app.Tags()
	if len(tags) > 24 {
		tags = tags[:24]
	}
	return tags
}

func (u *uiApp) toggleTag(todoID, tag string) {
	t := u.app.Todo(todoID)
	if t == nil {
		return
	}
	tags := domain.SplitTags(t.Tags)
	kept := make([]string, 0, len(tags)+1)
	removed := false
	for _, existing := range tags {
		if existing == tag {
			removed = true
			continue
		}
		kept = append(kept, existing)
	}
	if !removed {
		if len(kept) >= 4 {
			return
		}
		kept = append(kept, tag)
	}
	if err := u.app.SetTags(context.Background(), todoID, kept); err != nil {
		u.fail(err)
	}
}

func (u *uiApp) tagChip(c *ui.Context, name string, remove func()) ui.Element {
	color := u.tagColor(c, name)
	chip := ui.Row(c).Height(20).Padding(0, 5).Gap(3).Radius(5).Background(color.Alpha(0.13))
	chip.Children(func() {
		ui.Text(c, name).FontSize(9.5).TextColor(color)
		if remove != nil {
			x := ui.Row(c).Width(14).Height(14).Center().Radius(7).Label(u.tf("app.remove_tag", name)).Cursor(ui.CursorPointer)
			x.Children(func() {
				components.Icon(c, lucide.X).Size(9, 9).TextColor(color.Alpha(0.75))
			})
			x.OnClick(remove)
		}
	})
	return chip
}

func (u *uiApp) addTag(todoID string) {
	t := u.app.Todo(todoID)
	if t == nil {
		return
	}
	tags := domain.SplitTags(t.Tags)
	tags = append(tags, domain.SplitTags(u.tagDraft)...)
	if err := u.app.SetTags(context.Background(), todoID, tags); err != nil {
		u.fail(err)
		return
	}
	u.tagDraft = ""
	u.tagOpen = false
}

func (u *uiApp) removeTag(todoID, tag string) {
	t := u.app.Todo(todoID)
	if t == nil {
		return
	}
	kept := make([]string, 0, 4)
	for _, existing := range domain.SplitTags(t.Tags) {
		if existing != tag {
			kept = append(kept, existing)
		}
	}
	if err := u.app.SetTags(context.Background(), todoID, kept); err != nil {
		u.fail(err)
	}
}

type tagGroup struct {
	tag string
	ids []string
}

// groupTag is the first tag of a todo, or of the nearest ancestor that
// has one, so a parent's tag carries its untagged children into its group.
func (u *uiApp) groupTag(id string, byID map[string]domain.Todo, cache map[string]string, depth int) string {
	if tag, ok := cache[id]; ok {
		return tag
	}
	t, ok := byID[id]
	if !ok || depth > 32 {
		return ""
	}
	tag := ""
	if tags := domain.SplitTags(t.Tags); len(tags) > 0 {
		tag = tags[0]
	} else if t.ParentID != "" {
		tag = u.groupTag(t.ParentID, byID, cache, depth+1)
	}
	cache[id] = tag
	return tag
}

func (u *uiApp) tagGroups() []tagGroup {
	byID := make(map[string]domain.Todo, len(u.app.AllTodos))
	for _, t := range u.app.AllTodos {
		byID[t.ID] = t
	}
	cache := make(map[string]string, len(u.app.Todos))
	tagOf := make(map[string]string, len(u.app.Todos))
	members := make(map[string]map[string]bool)
	for _, t := range u.app.Todos {
		tag := u.groupTag(t.ID, byID, cache, 0)
		tagOf[t.ID] = tag
		if members[tag] == nil {
			members[tag] = make(map[string]bool)
		}
		members[tag][t.ID] = true
	}
	// Order each group as a tree: a todo comes after its parent in the
	// same group, with its own children below it, as in the outline.
	orderGroup := func(tag string) []string {
		set := members[tag]
		if len(set) == 0 {
			return nil
		}
		out := make([]string, 0, len(set))
		seen := make(map[string]bool, len(set))
		var walk func(id string)
		walk = func(id string) {
			if seen[id] || !set[id] {
				return
			}
			seen[id] = true
			out = append(out, id)
			for _, child := range u.app.Children(id) {
				walk(child)
			}
		}
		for _, t := range u.app.Todos {
			if tagOf[t.ID] != tag {
				continue
			}
			if t.ParentID != "" && set[t.ParentID] {
				continue
			}
			walk(t.ID)
		}
		return out
	}
	out := make([]tagGroup, 0, len(members))
	for _, tag := range u.app.Tags() {
		if ids := orderGroup(tag); len(ids) > 0 {
			out = append(out, tagGroup{tag: tag, ids: ids})
		}
	}
	if ids := orderGroup(""); len(ids) > 0 {
		out = append(out, tagGroup{tag: "", ids: ids})
	}
	return out
}

// boardVisibleIDs returns the ids of a tag group that show in its column,
// following the outline's open state.
func (u *uiApp) boardVisibleIDs(ids []string) []string {
	set := make(map[string]bool, len(ids))
	for _, id := range ids {
		set[id] = true
	}
	out := make([]string, 0, len(ids))
	var walk func(id string)
	walk = func(id string) {
		if !set[id] {
			return
		}
		out = append(out, id)
		if !u.outline.Open.Has(id) {
			return
		}
		for _, child := range u.app.Children(id) {
			walk(child)
		}
	}
	for _, id := range ids {
		t := u.locateTodo(id)
		if t == nil || t.ParentID == "" || !set[t.ParentID] {
			walk(id)
		}
	}
	return out
}

// The grouped board gives each tag a fixed-width column. Deep trees stop
// indenting after boardMaxIndentDepth so a child keeps room for its title
// instead of being squeezed out of the column.
const (
	boardColumnWidth    = 250
	boardIndentStep     = 14
	boardMaxIndentDepth = 5
)

func (u *uiApp) board(c *ui.Context) {
	u.boardMode = true
	defer func() { u.boardMode = false }()
	groups := u.tagGroups()
	ui.ScrollHorizontal(c).Grow(1).Scrollbars(u.scrollBarsOn()).ScrollbarStyle(u.scrollbarStyle(c)).HandleInput(u.scrollInput).Children(func() {
		ui.Row(c).FillHeight().AlignSelf(ui.Stretch).Gap(10).Padding(0, 0, 8, 0).Children(func() {
			for _, group := range groups {
				color := c.Theme().TextMuted
				label := u.t("app.ungrouped")
				if group.tag != "" {
					color = u.tagColor(c, group.tag)
					label = group.tag
				}
				col := ui.Column(c).Width(boardColumnWidth).FillHeight().Padding(10).Radius(10).Background(c.Theme().Surface).Border(1, c.Theme().Border).Gap(6)
				col.Children(func() {
					head := ui.Row(c).Gap(6).AlignSelf(ui.Stretch)
					head.Children(func() {
						ui.Column(c).Width(7).Height(7).Radius(4).Background(color)
						ui.Text(c, label).FontSize(11).Bold()
						ui.Spacer(c)
						ui.Text(c, fmt.Sprint(len(group.ids))).FontSize(9).TextColor(c.Theme().TextMuted)
					})
					ui.Divider(c)
					ui.Scroll(c).Grow(1).Padding(0, 12, 0, 0).Scrollbars(u.scrollBarsOn()).ScrollbarStyle(u.scrollbarStyle(c)).HandleInput(u.scrollInput).Children(func() {
						ui.Column(c).Gap(2).Children(func() {
							set := make(map[string]bool, len(group.ids))
							for _, id := range group.ids {
								set[id] = true
							}
							u.boardGroup = set
							for _, id := range u.boardVisibleIDs(group.ids) {
								u.row(c, id, false)
							}
							u.boardGroup = nil
						})
					})
				})
			}
		})
	})
}

// menuEntry adds a drawn-menu item with an icon and its label, keeping the
// label for assistive technology and the keys typed to reach it.
func menuEntry(m *ui.Menu, id, label string, icon func() *ui.SVG) *ui.MenuItem {
	it := m.Item(label).ID(id)
	it.Content(func(x ui.MenuItemContent) {
		ui.Row(x.Context).Gap(8).AlignSelf(ui.Stretch).Children(func() {
			components.Icon(x.Context, icon).Size(13, 13).TextColor(x.Text)
			ui.Text(x.Context, label).FontSize(12).TextColor(x.Text)
		})
	})
	return it
}

// projectLabel shows the Inbox project in the app's language.
func (u *uiApp) projectLabel(p domain.Project) string {
	if p.Name == "Inbox" || p.Name == "收件箱" {
		return u.t("app.inbox")
	}
	return p.Name
}

// projectSubmenu lists the projects a todo can move to, with the current
// one marked, so an Inbox capture can be filed.
func (u *uiApp) projectSubmenu(c *ui.Context, m *ui.Menu, t domain.Todo) {
	m.Submenu(u.t("app.move_to_project"), func(sub *ui.Menu) {
		for _, p := range u.app.Projects {
			if p.ArchivedAt != 0 && p.ID != t.ProjectID {
				continue
			}
			p := p
			label := u.projectLabel(p)
			if sub.Item(label).ID("move-" + p.ID).Radio(t.ProjectID == p.ID).Chosen() {
				if err := u.app.MoveToProject(context.Background(), t.ID, p.ID); err != nil {
					u.fail(err)
				} else {
					c.Toast(u.tf("status.moved_to", label))
				}
				u.draftFor = ""
			}
		}
	})
}

// swipeState keeps each row's swipe position across frames.
func (u *uiApp) swipeState(id string) *mobile.SwipeState {
	if u.swipe == nil {
		u.swipe = make(map[string]*mobile.SwipeState)
	}
	st := u.swipe[id]
	if st == nil {
		st = &mobile.SwipeState{}
		u.swipe[id] = st
	}
	return st
}

// deleteConfirmDialog shows the centered delete confirmation while
// confirmDelete is set, as a modal alert over the window.
func (u *uiApp) deleteConfirmDialog(c *ui.Context) {
	if !u.confirmDelete {
		return
	}
	id := u.app.SelectedTodo
	switch ui.AlertDialogWith(c, &u.confirmDelete,
		u.t("app.delete_confirm_title"), u.t("app.delete_confirm_sub"),
		ui.AlertButton{Label: u.t("app.cancel")},
		ui.AlertButton{Label: u.t("app.delete_forever"), Destructive: true},
	) {
	case 1:
		u.startDeleteTodo(id)
	}
}

// requestDeleteTodo selects a todo and shows the delete confirmation dialog
// when confirmations are on, or deletes it at once otherwise. The drafts
// are synced before the dialog is shown so a selection change does not
// clear the pending confirmation.
func (u *uiApp) requestDeleteTodo(id string) {
	ctx := context.Background()
	if u.app.Settings.ConfirmDelete {
		if u.app.SelectedTodo != id {
			if err := u.app.SelectTodo(ctx, id); err != nil {
				u.fail(err)
				return
			}
			u.syncDrafts()
		}
		u.confirmDelete = true
		return
	}
	u.startDeleteTodo(id)
}

// startDeleteTodo plays the eraser cue and fades the row away before it is
// deleted. Headless tests delete at once.
func (u *uiApp) startDeleteTodo(id string) {
	if id == "" || u.locateTodo(id) == nil {
		return
	}
	u.confirmDelete = false
	if u.deletingID != "" {
		prev := u.deletingID
		u.deleteGen++
		u.deletingID = ""
		u.commitDelete(prev)
	}
	u.playEraseSound()
	if u.win == nil {
		u.commitDelete(id)
		return
	}
	gen := u.deleteGen + 1
	u.deleteGen = gen
	u.deletingID = id
	u.deletingAt = time.Now()
	const steps = 12
	for i := 1; i <= steps; i++ {
		i := i
		time.AfterFunc(deleteDuration*time.Duration(i)/steps, func() {
			if u.win == nil {
				return
			}
			u.win.Update(func() {
				if u.deleteGen != gen {
					return
				}
				if i == steps {
					u.deletingID = ""
					u.commitDelete(id)
				}
			})
		})
	}
}

func (u *uiApp) commitDelete(id string) {
	delete(u.swipe, id)
	title := ""
	if t := u.locateTodo(id); t != nil {
		title = t.Title
	}
	deletedAt, err := u.app.DeleteTodoWithUndo(context.Background(), id)
	if err != nil {
		u.fail(err)
		return
	}
	u.draftFor = ""
	if deletedAt == 0 {
		return
	}
	u.pendingUI = func(c *ui.Context) {
		u.showUndoToast(c, u.tf("app.deleted_toast", title), func() {
			if err := u.app.RestoreTodo(context.Background(), deletedAt); err != nil {
				u.fail(err)
				return
			}
			u.revealUndoneTodo(id)
		})
	}
	if u.win != nil {
		u.win.Invalidate()
	}
}

func (u *uiApp) deleteFromSwipe(id string) {
	u.requestDeleteTodo(id)
}

// row wraps the row content in a swipe that reveals a delete action. Boards
// and the row fading out of a completion keep their plain look.
// applyShortcut shows the user's binding on a menu item.
func (u *uiApp) applyShortcut(it *ui.MenuItem, action string) *ui.MenuItem {
	if mods, key, ok := shortcuts.Parse(u.app.Settings.Shortcuts[action]); ok {
		it.Shortcut(mods, key)
	}
	return it
}

func (u *uiApp) row(c *ui.Context, id string, fill bool) {
	if u.boardMode || u.completingID == id {
		u.rowBody(c, id, fill)
		return
	}
	mobile.SwipeRow(c, u.swipeState(id), mobile.SwipeOptions{
		Trailing: []mobile.SwipeAction{{
			Label:       u.t("app.delete_short"),
			Destructive: true,
			OnTap:       func() { u.deleteFromSwipe(id) },
		}},
	}, func() {
		u.rowBody(c, id, true)
	})
}

func (u *uiApp) rowBody(c *ui.Context, id string, fill bool) {
	ctx := context.Background()
	t := u.app.Todo(id)
	if t == nil {
		return
	}
	done := t.Done()
	completing := id == u.completingID
	deleting := id == u.deletingID
	visualDone := done || completing
	row := ui.Row(c).AlignSelf(ui.Stretch).Padding(7, 8).Radius(8).Gap(9).Cursor(ui.CursorPointer).
		Focusable().TabStop(false).FocusRing(false)
	if u.app.View == app.ViewUpcoming && !u.boardMode {
		// Calendar rows sit flush inside their day card; the card clips the
		// outer corners, so the row background reaches the card edges.
		row.Radius(0).Padding(7, 10)
	}
	outlineRow := !u.app.View.Flat() || (u.app.View == app.ViewCompleted && u.completedSet != nil)
	depth := 0
	indentStep := float32(16 + 16 + 9)
	if outlineRow {
		if u.boardMode {
			depth = min(u.todoDepthIn(id, u.boardGroup), boardMaxIndentDepth)
			indentStep = boardIndentStep
		} else if u.app.View == app.ViewCompleted {
			depth = u.todoDepthIn(id, u.completedSet)
		} else {
			depth = u.todoDepth(id)
		}
		if depth > 0 {
			// Each level clears its parent's arrow and gap, so that a child
			// starts right of the parent's checkbox even when it has no
			// arrow of its own.
			row.Padding(7, 8, 7, float32(8)+float32(depth)*indentStep)
		}
	}
	if fill {
		row.Grow(1).FillWidth()
	}
	openRow := func() {
		if u.deletingID == id {
			return
		}
		u.openTodo(ctx, id)
	}
	if deleting {
		p := deleteProgress(u.deletingAt)
		row.Opacity(1 - p)
		row.Translate(14*p, 0)
		row.Scale(1-0.03*p, 1-0.03*p)
	} else if completing {
		p := float32(time.Since(u.completingAt)) / float32(completeDuration)
		if p < 0 {
			p = 0
		}
		if p > 1 {
			p = 1
		}
		row.Opacity(1 - 0.75*p)
		row.Background(c.Theme().Accent.Alpha(0.16))
	} else if id == u.app.SelectedTodo {
		row.Background(c.Theme().Accent.Alpha(0.10))
	} else if row.Hovered() {
		row.Background(c.Theme().Surface)
	}
	drop := todoDropNone
	if u.canReparentTodos() && !completing && !deleting {
		row.Drag(todoDrag{ID: id})
		if d, over := ui.DragOver[todoDrag](row); over && u.canDropTodo(d.ID, id) {
			drop = u.todoDropModeAt(row)
		}
	}
	if drop == todoDropInto {
		row.Background(c.Theme().Accent.Alpha(0.12))
		row.Border(1, c.Theme().Accent.Alpha(0.40))
	}
	if drop == todoDropBefore || drop == todoDropAfter {
		u.dropLine(c, row, drop == todoDropAfter)
	}
	row.PopoverMenu(func(m *ui.Menu) {
		if done {
			if u.applyShortcut(menuEntry(m, "toggle", u.t("app.mark_undone"), lucide.RotateCcw), "complete").Chosen() {
				u.toggleDone(c, id)
			}
		} else if u.applyShortcut(menuEntry(m, "toggle", u.t("app.mark_done"), lucide.Check), "complete").Chosen() {
			u.toggleDone(c, id)
		}
		if menuEntry(m, "subtask", u.t("app.add_subtask"), lucide.ListPlus).Chosen() {
			u.openTodo(ctx, id)
			u.syncDrafts()
			u.subtaskOpen = true
			u.focusSubtask = true
		}
		if menuEntry(m, "duplicate", u.t("app.duplicate_task"), lucide.Copy).Chosen() {
			u.duplicateTodo(id)
		}
		if u.app.ReminderFor(id) != nil {
			if u.applyShortcut(menuEntry(m, "reminder", u.t("app.clear_reminder"), lucide.BellOff), "reminder").Chosen() {
				if err := u.app.ClearReminder(ctx, id); err != nil {
					u.fail(err)
				}
				u.draftFor = ""
			}
		} else if u.applyShortcut(menuEntry(m, "reminder", u.t("app.add_reminder"), lucide.Bell), "reminder").Chosen() {
			if err := u.app.SetReminder(ctx, id, u.reminderFor(id)); err != nil {
				u.fail(err)
			}
			u.draftFor = ""
		}
		u.prioritySubmenu(m, *t)
		u.projectSubmenu(c, m, *t)
		m.Separator()
		if u.applyShortcut(menuEntry(m, "delete", u.t("app.delete_task"), lucide.Trash), "delete").Danger().Chosen() {
			u.requestDeleteTodo(id)
		}
	})
	row.Children(func() {
		content := ui.Row(c).Grow(1).Gap(9).AlignSelf(ui.Stretch).OnClick(openRow)
		content.Children(func() {
			if outlineRow {
				u.outlineArrow(c, id)
			}
			boxLabel := u.tf("app.complete_label", t.Title)
			if visualDone {
				boxLabel = u.tf("app.uncomplete_label", t.Title)
			}
			box := ui.Button(c, "").Width(18).Height(18).Padding(0).Radius(9).Border(1.5, c.Theme().TextMuted.Alpha(0.55)).Label(boxLabel)
			if visualDone {
				box.Background(c.Theme().Accent).Border(0, c.Theme().Accent)
				box.Children(func() {
					components.Icon(c, lucide.Check).Size(10, 10).TextColor(c.Theme().AccentText)
				})
			} else {
				box.Background(ui.RGBA(0, 0, 0, 0))
			}
			if box.Clicked() {
				if completing || deleting {
					return
				}
				u.toggleDone(c, id)
				return
			}
			ui.Column(c).Gap(4).Children(func() {
				title := t.Title
				if title == "" {
					title = "—"
				}
				text := ui.Text(c, title).FontSize(12.8).MaxLines(2).Ellipsis("…")
				if visualDone {
					text.TextColor(c.Theme().TextMuted)
				}
				meta := ui.Row(c).Gap(4)
				meta.Children(func() {
					if t.Priority > 0 {
						u.priorityChip(c, t.Priority)
					}
					if u.app.View == app.ViewCompleted && t.CompletedAt > 0 {
						u.chip(c, lucide.Check, u.dueLabel(time.UnixMicro(t.CompletedAt)), false)
					} else if t.DueAt > 0 {
						due := time.UnixMicro(t.DueAt)
						if u.app.View == app.ViewUpcoming {
							if !allDayDue(due) {
								u.chip(c, lucide.Clock, u.clockLabel(due), false)
							}
						} else {
							label := u.dueLabel(due)
							if !done && due.Before(time.Now()) {
								u.chipWarn(c, lucide.Clock, label)
							} else {
								u.chip(c, lucide.Clock, label, false)
							}
						}
					}
					if r := u.app.ReminderFor(id); r != nil {
						u.chip(c, lucide.Bell, u.reminderLabel(time.UnixMicro(r.FireAt)), true)
					}
					if !u.boardMode {
						for i, tag := range domain.SplitTags(t.Tags) {
							if i == 2 {
								u.chip(c, lucide.Tag, fmt.Sprintf("+%d", len(domain.SplitTags(t.Tags))-2), false)
								break
							}
							u.tagChip(c, tag, nil)
						}
					}
					if u.app.View.Flat() {
						if p := u.app.Project(t.ProjectID); p != nil && p.Name != "Inbox" && p.Name != "收件箱" {
							u.chip(c, lucide.Folder, p.Name, false)
						}
					}
					if drop == todoDropInto {
						pill := ui.Row(c).Height(18).Padding(0, 6).Gap(4).Radius(9).Background(c.Theme().Accent.Alpha(0.16))
						pill.Children(func() {
							components.Icon(c, lucide.CornerDownRight).Size(10, 10).TextColor(c.Theme().Accent)
							ui.Text(c, u.t("app.drop_as_subtask")).FontSize(9).TextColor(c.Theme().Accent)
						})
					}
				})
			})
		})
		if u.focusTodoRow && id == u.app.SelectedTodo {
			u.focusTodoRow = false
			if u.focusTodoRowScroll {
				u.focusTodoRowScroll = false
				row.Focus()
			} else {
				row.Focus(ui.FocusOptions{PreventScroll: true})
			}
		}
	})
	if u.canReparentTodos() && !completing && !deleting {
		if d, dropped := ui.Drop[todoDrag](row); dropped && u.canDropTodo(d.ID, id) {
			switch u.todoDropModeAt(row) {
			case todoDropBefore:
				u.moveTodoBeside(d.ID, id, false)
			case todoDropAfter:
				u.moveTodoBeside(d.ID, id, true)
			default:
				u.reparentTodo(d.ID, id)
			}
		}
	}
}

func (u *uiApp) dayProgress() (done, total int) {
	now := time.Now()
	for _, t := range u.app.AllTodos {
		if t.DueAt == 0 || t.DeletedAt != 0 {
			continue
		}
		if !sameDay(time.UnixMicro(t.DueAt), now) {
			continue
		}
		total++
		if t.Status == 1 {
			done++
		}
	}
	return done, total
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
	if u.commentFollow {
		if time.Now().After(u.commentFollowAt) {
			u.commentFollow = false
		} else if u.commentsScroll.MaxY != u.commentFollowMaxY {
			u.commentFollowMaxY = u.commentsScroll.MaxY
			u.commentFollowAt = time.Now().Add(time.Second)
			u.commentsScroll.ScrollTo(0, math.MaxFloat32, ui.Smooth)
		}
	}

	ui.Column(c).Fill().Background(u.panelColor(c)).Padding(top, 18, 18, 14).Gap(12).Children(func() {
		ui.Row(c).Gap(2).AlignSelf(ui.Stretch).Children(func() {
			ui.Text(c, u.t("app.inspector")).FontSize(9.5).Bold().TextColor(c.Theme().TextMuted)
			ui.Spacer(c)
			if t != nil {
				more := u.iconButton(c, lucide.Ellipsis, u.t("app.more"))
				more.PopoverMenuButton(func(m *ui.Menu) {
					if m.Item(u.t("app.test_reminder")).ID("test").Chosen() {
						if err := u.app.TestReminder(ctx, t.ID); err != nil {
							u.fail(err)
						} else {
							u.app.Status = "status.test_sent"
						}
					}
					u.prioritySubmenu(m, *t)
					u.projectSubmenu(c, m, *t)
					if menuEntry(m, "duplicate", u.t("app.duplicate_task"), lucide.Copy).Chosen() {
						u.duplicateTodo(t.ID)
					}
					m.Separator()
					if u.applyShortcut(m.Item(u.t("app.delete_task")).ID("delete"), "delete").Danger().Chosen() {
						u.requestDeleteTodo(t.ID)
					}
				})
			}
			if t != nil {
				if u.iconButton(c, lucide.X, u.t("app.close")).Clicked() {
					if err := u.app.ClearSelection(ctx); err != nil {
						u.fail(err)
					}
					u.draftFor = ""
				}
			}
		})
		if t == nil {
			ui.Column(c).Grow(1).Center().Gap(7).Children(func() {
				components.Icon(c, lucide.SquarePen).Size(28, 28).TextColor(c.Theme().TextMuted.Alpha(0.6))
				ui.Text(c, u.t("app.select_task")).FontSize(12).TextColor(c.Theme().TextMuted)
				ui.Text(c, u.t("app.select_hint")).FontSize(10.5).TextColor(c.Theme().TextMuted.Alpha(0.8))
			})
			return
		}

		// The right padding leaves room between the content and the
		// overlay scroll bar, which paints over the last of the column.
		// The bottom fade lets comments scroll out under the docked
		// composer instead of being cut off at the scroll edge.
		ui.Column(c).Grow(1).AlignSelf(ui.Stretch).Children(func() {
			ui.Scroll(c).Grow(1).TrackScroll(&u.commentsScroll).Padding(0, 20, 0, 0).Scrollbars(u.scrollBarsOn()).ScrollbarStyle(u.scrollbarStyle(c)).HandleInput(u.scrollInput).Children(func() {
				ui.Column(c).Gap(12).Padding(0, 0, 36, 0).Children(func() {
					ui.Row(c).AlignSelf(ui.Stretch).Children(func() {
						if u.titleEditing {
							u.clearTitleDateOff(&u.titleDateOffText, u.draftTitle)
							titleText, selS, selE, shifted := u.separateTitleDate(u.draftTitle, u.titleDateOffText, u.titleSelStart, u.titleSelEnd)
							if shifted {
								u.draftTitle = titleText
							}
							title := ui.TextAreaBase(c, &u.draftTitle).FontSize(19).Bold().Grow(1).MinHeight(0)
							if shifted {
								title.SetTextSelection(selS, selE)
								u.scheduleTitleSave(t.ID, u.draftTitle)
							}
							if start, end, ok := u.titleDateSpan(u.draftTitle, u.titleDateOffText); ok {
								title.TextRanges(ui.TextRange{Start: start, End: end, Color: c.Theme().Accent})
							}
							title = u.titleDateHighlight(c, title, u.draftTitle, u.titleDateOffText, 19, 700, 0, true)
							u.titleSelStart, u.titleSelEnd = title.TextSelection()
							if u.focusTitle {
								title.AutoFocus()
								u.focusTitle = false
							}
							if title.Changed() {
								u.scheduleTitleSave(t.ID, u.draftTitle)
							}
							saveTitle := func() {
								if u.titleTimer != nil {
									u.titleTimer.Stop()
								}
								u.saveTitleNow(t.ID, u.draftTitle)
								u.titleEditing = false
								u.titleDateOffText = ""
							}
							title.OnTextKey(func(k ui.TextKey) bool {
								if k.Key == ui.KeyEscape {
									u.titleEditing = false
									u.titleDateOffText = ""
									u.draftTitle = t.Title
									return true
								}
								if k.Key == ui.KeyEnter && (k.Mods == 0 || k.Mods == shortcutMod()) {
									saveTitle()
									return true
								}
								if u.cancelTitleDateKey(k, u.draftTitle, u.titleSelStart, u.titleSelEnd, &u.titleDateOffText) {
									if u.titleTimer != nil {
										u.titleTimer.Stop()
									}
									return true
								}
								return false
							})
							title.OnShortcut(shortcutMod(), ui.KeyEnter, saveTitle)
						} else {
							title := ui.Text(c, t.Title).FontSize(19).Bold().Grow(1).MaxLines(2).Ellipsis("…").Cursor(ui.CursorPointer)
							if title.Truncated() {
								title.Tooltip(t.Title)
							}
							if title.Clicked() {
								u.titleEditing = true
								u.focusTitle = true
								u.titleDateOffText = ""
								u.draftTitle = t.Title
							}
						}
					})

					ui.Row(c).Gap(5).AlignSelf(ui.Stretch).Children(func() {
						for _, tag := range domain.SplitTags(t.Tags) {
							tag := tag
							u.tagChip(c, tag, func() { u.removeTag(t.ID, tag) })
						}
						add := ui.Row(c).Height(20).Padding(0, 5).Gap(3).Radius(5).Background(c.Theme().Accent.Alpha(0.10)).Border(1, c.Theme().Accent.Alpha(0.16)).Cursor(ui.CursorPointer).Label(u.t("app.add_tag"))
						add.Children(func() {
							components.Icon(c, lucide.Plus).Size(9, 9).TextColor(c.Theme().Accent)
							ui.Text(c, u.t("app.tag")).FontSize(9.5).TextColor(c.Theme().Accent)
						})
						add.PopoverMenuButton(func(m *ui.Menu) {
							m.MaxWidth(220)
							existing := domain.SplitTags(t.Tags)
							tags := u.allTags()
							if len(tags) == 0 {
								m.Item(u.t("app.no_tags")).ID("none").Disabled(true)
							}
							for _, tag := range tags {
								chosen := false
								for _, name := range existing {
									if name == tag {
										chosen = true
									}
								}
								it := m.Item(tag).ID("tag-" + tag).Checked(chosen)
								if !chosen && len(existing) >= 4 {
									it.Disabled(true)
								}
								if it.Chosen() {
									u.toggleTag(t.ID, tag)
								}
							}
							m.Separator()
							if m.Item(u.t("app.new_tag")).ID("new").Chosen() {
								u.tagOpen = true
								u.focusTag = true
							}
						})
					})
					if u.tagOpen {
						ui.Column(c).Gap(3).AlignSelf(ui.Stretch).Children(func() {
							in := ui.TextInput(c, &u.tagDraft).Height(28).AlignSelf(ui.Stretch).Placeholder(u.t("app.tag_hint"))
							if u.focusTag {
								in.AutoFocus()
								u.focusTag = false
							}
							in.OnTextKey(func(k ui.TextKey) bool {
								if k.Key != ui.KeyEscape {
									return false
								}
								u.tagOpen = false
								u.tagDraft = ""
								return true
							})
							in.OnSubmit(func() { u.addTag(t.ID) })
							ui.Text(c, u.t("app.composer_hint")).FontSize(9).TextColor(c.Theme().TextMuted.Alpha(0.8)).Padding(1, 0)
						})
					}

					u.prioritySelect(c, t)

					u.conflictBanner(c, t.ID)
					ui.Divider(c)
					ui.Row(c).AlignSelf(ui.Stretch).Children(func() {
						ui.Text(c, u.t("app.schedule")).FontSize(9.5).Bold().TextColor(c.Theme().TextMuted)
						ui.Spacer(c)
						if t.DueAt > 0 {
							ui.Text(c, u.t("app.clear_date")).FontSize(9.5).TextColor(c.Theme().TextMuted).OnClick(func() {
								u.due = time.Time{}
								u.saveDue(t.ID)
								u.draftFor = ""
							})
						}
					})
					ui.Column(c).Gap(5).AlignSelf(ui.Stretch).Children(func() {
						if t.DueAt > 0 {
							ui.Row(c).Gap(6).AlignSelf(ui.Stretch).Children(func() {
								components.Icon(c, lucide.CalendarDays).Size(13, 13).TextColor(c.Theme().TextMuted)
								prevDue := u.due
								date := ui.DateInput(c, &u.due).Grow(1)
								timeInput := ui.TimeInput(c, &u.due).Grow(1)
								if date.Changed() {
									u.due = dueOnDate(prevDue, u.due)
									u.saveDue(t.ID)
								} else if timeInput.Changed() {
									u.saveDue(t.ID)
								}
							})
						} else {
							addDate := ui.Row(c).Gap(6).AlignSelf(ui.Start)
							addDate.Children(func() {
								plusBadge(c, 18)
								ui.Text(c, u.t("app.add_date")).FontSize(11).TextColor(c.Theme().Accent)
							})
							addDate.OnClick(func() {
								u.due = defaultDueToday()
								u.saveDue(t.ID)
								u.draftFor = ""
							})
						}
						ui.Row(c).Gap(6).AlignSelf(ui.Stretch).AlignItems(ui.Center).Children(func() {
							bell := components.Icon(c, lucide.Bell).Size(13, 13).TextColor(c.Theme().TextMuted)
							if u.reminderOn {
								bell.TextColor(c.Theme().Accent)
							}
							if u.reminderOn {
								if t.DueAt > 0 {
									names := make([]string, len(reminderLeadOptions))
									for i, lead := range reminderLeadOptions {
										names[i] = u.reminderLeadLabel(lead)
									}
									selected := u.reminderLeadLabel(u.reminderLead)
									ui.Column(c).Grow(1).Gap(2).Children(func() {
										sel := ui.Select(c, &selected, names).AlignSelf(ui.Stretch).Label(u.t("app.reminder"))
										if sel.Changed() {
											for i, name := range names {
												if name == selected {
													u.reminderLead = reminderLeadOptions[i]
													u.saveReminder(t.ID)
													break
												}
											}
										}
										at := reminderFireAt(time.UnixMicro(t.DueAt), u.reminderLead, time.Now())
										if r := u.app.ReminderFor(t.ID); r != nil {
											at = time.UnixMicro(r.FireAt)
										}
										ui.Text(c, u.tf("app.reminder_at", u.reminderLabel(at))).FontSize(9.5).TextColor(c.Theme().TextMuted)
									})
								} else {
									at := reminderFireAt(time.Time{}, u.reminderLead, time.Now())
									if r := u.app.ReminderFor(t.ID); r != nil {
										at = time.UnixMicro(r.FireAt)
									}
									ui.Text(c, u.tf("app.reminder_no_due_at", u.reminderLabel(at))).FontSize(11).TextColor(c.Theme().TextMuted).Grow(1)
								}
							} else {
								ui.Text(c, u.t("app.no_reminder")).FontSize(11).TextColor(c.Theme().TextMuted).Grow(1)
							}
							on := u.reminderOn
							if ui.Switch(c, &on).Label(u.t("app.reminder")).Changed() {
								u.setReminder(t.ID, on)
							}
						})
					})

					if u.subtaskOpen {
						card := ui.Column(c).AlignSelf(ui.Stretch).Padding(9).Gap(6).Radius(9).Background(c.Theme().Surface).Border(1, c.Theme().Border)
						card.Children(func() {
							ui.Row(c).Gap(7).AlignSelf(ui.Stretch).Children(func() {
								bubble := ui.Column(c).Width(20).Height(20).Center().Radius(6).Background(c.Theme().Accent.Alpha(0.12))
								bubble.Children(func() {
									components.Icon(c, lucide.CornerDownRight).Size(11, 11).TextColor(c.Theme().Accent)
								})
								u.clearTitleDateOff(&u.newChildDateOffText, u.newChild)
								titleText, selS, selE, shifted := u.separateTitleDate(u.newChild, u.newChildDateOffText, u.newChildSelStart, u.newChildSelEnd)
								if shifted {
									u.newChild = titleText
								}
								in := ui.TextInput(c, &u.newChild).Height(28).Grow(1).Placeholder(u.t("app.subtask_hint"))
								if shifted {
									in.SetTextSelection(selS, selE)
								}
								if start, end, ok := u.titleDateSpan(u.newChild, u.newChildDateOffText); ok {
									in.TextRanges(ui.TextRange{Start: start, End: end, Color: c.Theme().Accent})
								}
								in = u.titleDateHighlight(c, in, u.newChild, u.newChildDateOffText, c.Theme().FontSize, 400, 1+c.Theme().Space(2.5), false)
								u.newChildSelStart, u.newChildSelEnd = in.TextSelection()
								if u.focusSubtask {
									in.Focus()
									u.focusSubtask = false
								}
								in.OnTextKey(func(k ui.TextKey) bool {
									if k.Key == ui.KeyEscape {
										u.subtaskOpen = false
										u.newChild = ""
										u.newChildDateOffText = ""
										return true
									}
									return u.cancelTitleDateKey(k, u.newChild, u.newChildSelStart, u.newChildSelEnd, &u.newChildDateOffText)
								})
								in.OnSubmit(func() { u.addSubtask(t.ID) })
								in.OnShortcut(shortcutMod(), ui.KeyEnter, func() { u.addSubtask(t.ID) })
							})
							ui.Row(c).AlignSelf(ui.Stretch).Children(func() {
								ui.Spacer(c)
								ui.Text(c, u.t("app.composer_hint")).FontSize(9).TextColor(c.Theme().TextMuted.Alpha(0.8))
							})
						})
					} else {
						add := ui.Row(c).Gap(6).AlignSelf(ui.Start)
						add.Children(func() {
							plusBadge(c, 18)
							ui.Text(c, u.t("app.add_subtask")).FontSize(11.5).TextColor(c.Theme().Accent)
						})
						add.OnClick(func() {
							u.subtaskOpen = true
							u.focusSubtask = true
						})
					}
					ui.Divider(c)
					ui.Row(c).AlignSelf(ui.Stretch).Children(func() {
						ui.Text(c, u.t("app.comments")).FontSize(9.5).Bold().TextColor(c.Theme().TextMuted)
						ui.Spacer(c)
						ui.Text(c, fmt.Sprint(len(u.app.Comments))).FontSize(9.5).TextColor(c.Theme().TextMuted)
					})
					if len(u.app.Comments) == 0 {
						ui.Row(c).AlignSelf(ui.Stretch).Height(28).Center().Children(func() {
							components.Icon(c, lucide.Inbox).Size(18, 18).TextColor(c.Theme().TextMuted.Alpha(0.6))
						})
					}
					reorderable := len(u.pinnedComments()) > 1
					for _, cm := range u.app.Comments {
						editing := u.commentEditID == cm.ID
						card := ui.Column(c).AlignSelf(ui.Stretch).Padding(9).Gap(5).Radius(8)
						if cm.PinnedAt > 0 {
							card.Background(c.Theme().Accent.Alpha(0.05))
							card.Border(1, c.Theme().Accent.Alpha(0.30))
						} else {
							card.Background(c.Theme().Surface)
							card.Border(1, c.Theme().Border)
						}
						if offset, pulse, ok := u.commentSlideAt(cm.ID); ok {
							card.Translate(0, offset)
							if pulse > 0 {
								card.Background(c.Theme().Accent.Alpha(0.05 + 0.14*pulse))
								card.Border(1, c.Theme().Accent.Alpha(0.30+0.50*pulse))
							}
						}
						dropOver := false
						dropAfter := false
						if cm.PinnedAt > 0 && reorderable && !editing {
							if d, over := ui.DragOver[commentDrag](card); over && d.ID != cm.ID && u.commentPinned(d.ID) {
								dropOver = true
								dropAfter = u.commentDropAfter(card)
							}
						}
						if dropOver {
							card.Border(1.5, c.Theme().Accent.Alpha(0.65))
							u.dropLine(c, card, dropAfter)
						}
						card.PopoverMenu(func(m *ui.Menu) {
							if cm.PinnedAt > 0 {
								if menuEntry(m, "pin", u.t("app.unpin_comment"), lucide.PinOff).Chosen() {
									u.toggleCommentPin(c, cm)
								}
							} else if menuEntry(m, "pin", u.t("app.pin_comment"), lucide.Pin).Chosen() {
								u.toggleCommentPin(c, cm)
							}
							if menuEntry(m, "copy", u.t("app.copy_comment"), lucide.Copy).Chosen() {
								u.copyComment(c, cm)
							}
							if menuEntry(m, "edit", u.t("app.edit_comment"), lucide.Pencil).Chosen() {
								u.startCommentEdit(cm)
							}
							if menuEntry(m, "delete", u.t("app.delete_comment"), lucide.Trash).Danger().Chosen() {
								u.deleteComment(c, cm)
							}
						})
						card.Children(func() {
							head := ui.Row(c).AlignSelf(ui.Stretch).Gap(1)
							head.Children(func() {
								if cm.PinnedAt > 0 && reorderable && !editing {
									grip := ui.Column(c).Width(16).Height(18).Center().Radius(4).
										Label(u.t("app.reorder_comment")).Role(ui.RoleButton).Cursor(ui.CursorGrab)
									grip.Children(func() {
										components.Icon(c, lucide.GripVertical).Size(12, 12).TextColor(c.Theme().TextMuted.Alpha(0.75))
									})
									grip.Drag(commentDrag{ID: cm.ID})
									if grip.Dragging() {
										card.Opacity(0.45)
									}
								}
								if cm.PinnedAt > 0 {
									components.Icon(c, lucide.Pin).Size(10, 10).TextColor(c.Theme().Accent)
								}
								ui.Text(c, u.date(time.UnixMicro(cm.CreatedAt))).FontSize(9.5).TextColor(c.Theme().TextMuted)
								ui.Spacer(c)
								if !editing {
									pinIcon := lucide.Pin
									pinLabel := u.t("app.pin_comment")
									if cm.PinnedAt > 0 {
										pinIcon = lucide.PinOff
										pinLabel = u.t("app.unpin_comment")
									}
									if u.commentActionIcon(c, pinIcon, pinLabel, cm.PinnedAt > 0).Clicked() {
										u.toggleCommentPin(c, cm)
									}
									if u.commentIcon(c, lucide.Copy, u.t("app.copy_comment")).Clicked() {
										u.copyComment(c, cm)
									}
									if u.commentIcon(c, lucide.Pencil, u.t("app.edit_comment")).Clicked() {
										u.startCommentEdit(cm)
									}
									if u.commentIcon(c, lucide.Trash, u.t("app.delete_comment")).Clicked() {
										u.deleteComment(c, cm)
									}
								}
							})
							if editing {
								u.hydrateAttachments(u.commentEditDoc)
								ui.Column(c).Gap(6).AlignSelf(ui.Stretch).Children(func() {
									ed := richtext.Editor(c, u.commentEditDoc, u.commentEditorOptions(u.commentEditDoc, "", func() {
										u.cancelCommentEdit()
										u.focusSelectedTodoRow()
									})).MinHeight(56)
									if u.commentEditFocus {
										ed.AutoFocus()
										u.commentEditFocus = false
									}
									ui.Row(c).AlignSelf(ui.Stretch).Children(func() {
										ui.Text(c, u.t("app.comment_edit_hint")).FontSize(9).TextColor(c.Theme().TextMuted.Alpha(0.8))
										ui.Spacer(c)
										if u.manageButton(c, u.t("app.cancel"), false).Clicked() {
											u.cancelCommentEdit()
										}
										if ui.PrimaryButton(c, u.t("app.save")).Clicked() {
											u.saveCommentEdit()
										}
									})
								}).OnShortcut(shortcutMod(), ui.KeyEnter, u.saveCommentEdit).
									OnShortcut(0, ui.KeyEscape, func() {
										u.cancelCommentEdit()
										u.focusSelectedTodoRow()
									})
							} else {
								u.commentMarkdownView(c, cm.BodyMD)
							}
						})
						if cm.PinnedAt > 0 && reorderable && !editing {
							if d, dropped := ui.Drop[commentDrag](card); dropped && d.ID != cm.ID && u.commentPinned(d.ID) {
								u.dropPinnedComment(d.ID, cm.ID, u.commentDropAfter(card))
							}
						}
						u.recordCommentBounds(cm.ID, card)
					}
				})
			})
			panel := u.panelColor(c)
			// A smooth ease-in curve avoids a visible band where the fade
			// starts and blends into the panel above the composer.
			stops := []ui.GradientStop{
				{Color: panel.Alpha(0.00), At: 0.00},
				{Color: panel.Alpha(0.02), At: 0.18},
				{Color: panel.Alpha(0.08), At: 0.36},
				{Color: panel.Alpha(0.20), At: 0.54},
				{Color: panel.Alpha(0.38), At: 0.70},
				{Color: panel.Alpha(0.62), At: 0.84},
				{Color: panel.Alpha(0.86), At: 0.94},
				{Color: panel, At: 1.00},
			}
			ui.Box(c).Height(32).Absolute().Left(0).Right(16).Bottom(0).
				LinearGradient(ui.LinearGradient{Angle: 180, Stops: stops})
		})

		// The composer is docked at the bottom with a hairline above it.
		ui.Column(c).Gap(8).AlignSelf(ui.Stretch).Padding(10, 0, 2, 0).
			BorderWidth(1, 0, 0, 0).BorderColor(c.Theme().Border).Children(func() {
			u.hydrateAttachments(u.doc)
			richtext.Editor(c, u.doc, u.commentEditorOptions(u.doc, u.t("app.comment_hint"), u.focusSelectedTodoRow)).MinHeight(76)
			ui.Row(c).AlignSelf(ui.Stretch).Children(func() {
				ui.Text(c, u.t("app.comment_send_hint")).FontSize(9.5).TextColor(c.Theme().TextMuted.Alpha(0.8))
				ui.Spacer(c)
				if ui.PrimaryButton(c, u.t("app.send")).Clicked() {
					u.submitComment(t.ID)
				}
			})
		}).OnShortcut(shortcutMod(), ui.KeyEnter, func() {
			u.submitComment(t.ID)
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
		mygo.App.SetLanguages("zh-Hans", "en")
		mygo.App.SetLocale(i18n.LocaleTag(a.Language))

		atts, err := attachments.New(st, filepath.Join(dir, "blobs"))
		if err != nil {
			log.Fatal(err)
		}
		a.SetAttachments(atts)
		if rows, files, cerr := atts.Cleanup(ctx); cerr != nil {
			log.Println("attachments cleanup:", cerr)
		} else if rows+files > 0 {
			log.Printf("attachments cleanup: %d rows, %d files", rows, files)
		}
		u := &uiApp{app: a, attachments: atts, bits: map[string]*ui.Bitmap{}, settingsSection: "general", secrets: keychainSecrets{}}
		u.installAppMenu()
		mygo.App.OnLocaleChanged(func(string) { u.installAppMenu() })
		if a.SyncLast > 0 {
			u.syncLast = time.UnixMicro(a.SyncLast)
		}
		u.md.LoadImage = u.loadImage
		u.list.MoveAnimation = &ui.Snappy
		u.projectList.MoveAnimation = &ui.Snappy
		u.preloadAppSounds()
		u.applyTheme()
		disableUpdaterAutoChecks()
		onUpdaterChange(func() {
			u.syncPluginUpdate()
			if u.settingsWin != nil {
				u.settingsWin.Invalidate()
			}
		})

		shell := sidebar.NewShell(sidebar.ShellOptions{
			Title:         "Mallowen",
			Width:         1220,
			Height:        800,
			MinWidth:      900,
			MinHeight:     600,
			StateKey:      "main",
			Theme:         u.palette,
			Toasts:        components.ToastOptions{Placement: components.ToastBottom},
			LeftWidth:     236,
			LeftMinWidth:  210,
			LeftMaxWidth:  280,
			Left:          u.left,
			LeftLeading:   u.leftLeadingHeader,
			Content:       u.content,
			Right:         u.detail,
			RightWidth:    360,
			RightMinWidth: 280,
			RightMaxWidth: 520,
		})
		u.shell = shell
		win = shell.Window()
		u.win = win
		if mygo.IsDev() {
			if v := strings.TrimSpace(os.Getenv("MALLOWEN_UPDATE_PREVIEW")); v != "" {
				u.setUpdateAvailable(v)
			}
		}
		u.refreshPending()
		var lastCheck time.Time
		if u.app.Settings.LastUpdateCheck > 0 {
			lastCheck = time.UnixMicro(u.app.Settings.LastUpdateCheck)
		}
		u.scheduleUpdateCheck(nextUpdateCheckDelay(lastCheck, time.Now()))
		if u.app.Settings.SyncURL != "" {
			go func() {
				token, err := u.loadSyncToken()
				win.Update(func() {
					if u.win != win {
						return
					}
					if err != nil {
						u.syncError = u.errorText(err)
						return
					}
					u.syncToken = token
					if token != "" {
						u.startSync()
					}
				})
			}()
		}
		stopSyncWatch := make(chan struct{})
		go u.watchLocalChanges(stopSyncWatch, func() {
			win.Update(func() {
				if u.win != win {
					return
				}
				u.refreshPending()
				u.scheduleSync()
			})
		})
		go u.watchExternalChanges(stopSyncWatch, func() {
			win.Update(func() {
				if u.win != win {
					return
				}
				if err := u.app.Reload(context.Background()); err != nil {
					return
				}
				u.refreshPending()
				u.scheduleSync()
			})
		})
		win.OnFocus(func() {
			u.scheduleSync()
		})
		mygo.Network.OnChanged(func(status mygo.NetworkStatus) {
			if !status.Online {
				return
			}
			win.Update(func() {
				if u.win == win {
					u.scheduleSync()
				}
			})
		})
		u.closer = svc.OnOpen(func(todoID string) {
			win.Update(func() { _ = a.OpenTodo(context.Background(), todoID) })
		})
		if todo, _ := a.PendingNotification(ctx); todo != "" {
			_ = a.OpenTodo(ctx, todo)
		}
		win.OnClosed(func() {
			close(stopSyncWatch)
			u.stopUpdateCheck()
			if u.syncTimer != nil {
				u.syncTimer.Stop()
			}
			if u.syncRetry != nil {
				u.syncRetry.Stop()
			}
			_ = st.Close()
			mygo.App.Quit()
		})
	})
	installUpdater()
	if err := mygo.App.Run(); err != nil {
		log.Fatal(err)
	}
}

// duplicateTodo copies a todo with its subtree and comments, then reveals
// and focuses the copy.
func (u *uiApp) duplicateTodo(id string) {
	if id == "" {
		return
	}
	newID, err := u.app.DuplicateTodo(context.Background(), id)
	if err != nil {
		u.fail(err)
		return
	}
	u.draftFor = ""
	u.revealUndoneTodo(newID)
}

// revealUndoneTodo brings a restored todo back into view, selects it, scrolls
// its row into sight and returns keyboard focus to that row.
func (u *uiApp) revealUndoneTodo(id string) {
	if id == "" {
		return
	}
	if !u.revealTodo(context.Background(), id) {
		return
	}
	u.focusTodoRow = true
	u.focusTodoRowScroll = true
	if u.win != nil {
		u.win.Invalidate()
	}
}
