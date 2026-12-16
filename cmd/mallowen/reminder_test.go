//go:build darwin || windows || linux

package main

import (
	"context"
	"path/filepath"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"github.com/arkurl/Mallowen/internal/app"
	"github.com/arkurl/Mallowen/internal/domain"
	"github.com/arkurl/Mallowen/internal/store/sqlite"
)

func TestReminderFireAtEdgeCases(t *testing.T) {
	now := time.Date(2026, 12, 16, 10, 0, 0, 0, time.Local)
	fallback := now.Add(time.Hour)

	// A lead that lands exactly on now is already past.
	due := now.Add(5 * time.Minute)
	if got := reminderFireAt(due, 5, now); !got.Equal(fallback) {
		t.Fatalf("reminder exactly now = %s, want %s", got, fallback)
	}
	// On time with a future due date fires at the due time.
	due = now.Add(30 * time.Minute)
	if got := reminderFireAt(due, 0, now); !got.Equal(due) {
		t.Fatalf("on-time reminder = %s, want %s", got, due)
	}
	// A task without a due date ignores the lead.
	if got := reminderFireAt(time.Time{}, 1440, now); !got.Equal(fallback) {
		t.Fatalf("no due reminder with a day lead = %s, want %s", got, fallback)
	}
}

func TestDefaultReminderLead(t *testing.T) {
	u := newTestUI(t)
	for _, lead := range reminderLeadOptions {
		u.app.Settings.ReminderLead = lead
		if got := u.defaultReminderLead(); got != lead {
			t.Fatalf("configured lead %d = %d", lead, got)
		}
	}
	for _, lead := range []int{-5, 7, 999} {
		u.app.Settings.ReminderLead = lead
		if got := u.defaultReminderLead(); got != 10 {
			t.Fatalf("unknown lead %d = %d, want default 10", lead, got)
		}
	}
}

func TestReminderLeadFor(t *testing.T) {
	u := newTestUI(t)
	u.app.Settings.ReminderLead = 30
	due := time.Date(2026, 12, 16, 15, 0, 0, 0, time.Local)
	todo := &domain.Todo{ID: "t1", DueAt: due.UnixMicro()}

	for _, lead := range reminderLeadOptions {
		fire := due.Add(-time.Duration(lead) * time.Minute)
		r := &domain.Reminder{TodoID: todo.ID, FireAt: fire.UnixMicro()}
		if got := u.reminderLeadFor(todo, r); got != lead {
			t.Fatalf("stored lead %d read back as %d", lead, got)
		}
	}
	// Stored reminders within half a minute of an option still match it.
	near := due.Add(-time.Hour + 20*time.Second)
	if got := u.reminderLeadFor(todo, &domain.Reminder{FireAt: near.UnixMicro()}); got != 60 {
		t.Fatalf("near option lead = %d, want 60", got)
	}
	// A legacy custom reminder time falls back to the configured default.
	custom := due.Add(-7 * time.Minute)
	if got := u.reminderLeadFor(todo, &domain.Reminder{FireAt: custom.UnixMicro()}); got != 30 {
		t.Fatalf("custom lead = %d, want configured 30", got)
	}
	// A task without a due date or a missing reminder uses the default.
	if got := u.reminderLeadFor(&domain.Todo{ID: "t2"}, &domain.Reminder{}); got != 30 {
		t.Fatalf("no-due lead = %d, want configured 30", got)
	}
	if got := u.reminderLeadFor(todo, nil); got != 30 {
		t.Fatalf("nil reminder lead = %d, want configured 30", got)
	}
	if got := u.reminderLeadFor(nil, &domain.Reminder{}); got != 30 {
		t.Fatalf("nil todo lead = %d, want configured 30", got)
	}
}

func TestSetAndSaveReminder(t *testing.T) {
	ctx := context.Background()
	u := newTestUI(t)
	id, err := u.app.AddTodo(ctx, "due task", "")
	if err != nil {
		t.Fatal(err)
	}
	due := time.Now().Add(5 * time.Hour).Truncate(time.Minute)
	if err := u.app.SetDue(ctx, id, due); err != nil {
		t.Fatal(err)
	}

	u.reminderLead = 60
	u.setReminder(id, true)
	if !u.reminderOn {
		t.Fatal("reminder switch stayed off")
	}
	r := u.app.ReminderFor(id)
	if r == nil {
		t.Fatal("reminder was not stored")
	}
	if got, want := time.UnixMicro(r.FireAt), due.Add(-time.Hour); !got.Equal(want) {
		t.Fatalf("fire at = %s, want %s", got, want)
	}

	u.reminderLead = 10
	u.saveReminder(id)
	r = u.app.ReminderFor(id)
	if got, want := time.UnixMicro(r.FireAt), due.Add(-10*time.Minute); !got.Equal(want) {
		t.Fatalf("updated fire at = %s, want %s", got, want)
	}

	u.setReminder(id, false)
	if u.reminderOn {
		t.Fatal("reminder switch stayed on")
	}
	if u.app.ReminderFor(id) != nil {
		t.Fatal("reminder was not cleared")
	}
}

func TestSetReminderWithoutDueFallsBackToOneHour(t *testing.T) {
	ctx := context.Background()
	u := newTestUI(t)
	id, err := u.app.AddTodo(ctx, "no due task", "")
	if err != nil {
		t.Fatal(err)
	}
	if err := u.app.SetDue(ctx, id, time.Time{}); err != nil {
		t.Fatal(err)
	}

	start := time.Now().Add(time.Hour).Truncate(time.Minute)
	u.reminderLead = 1440
	u.setReminder(id, true)
	end := time.Now().Add(time.Hour).Truncate(time.Minute)

	r := u.app.ReminderFor(id)
	if r == nil {
		t.Fatal("reminder was not stored")
	}
	got := time.UnixMicro(r.FireAt)
	if got.Before(start) || got.After(end) {
		t.Fatalf("no-due reminder = %s, want between %s and %s", got, start, end)
	}
}

func TestSaveDueRecalculatesAndClearingDueResetsReminder(t *testing.T) {
	ctx := context.Background()
	u := newTestUI(t)
	id, err := u.app.AddTodo(ctx, "task", "")
	if err != nil {
		t.Fatal(err)
	}
	due := time.Now().Add(5 * time.Hour).Truncate(time.Minute)
	if err := u.app.SetDue(ctx, id, due); err != nil {
		t.Fatal(err)
	}

	u.reminderLead = 60
	u.setReminder(id, true)
	u.due = time.Now().Add(8 * time.Hour).Truncate(time.Minute)
	u.saveDue(id)
	r := u.app.ReminderFor(id)
	if r == nil {
		t.Fatal("reminder disappeared after moving the due date")
	}
	if got, want := time.UnixMicro(r.FireAt), u.due.Add(-time.Hour); !got.Equal(want) {
		t.Fatalf("moved due reminder = %s, want %s", got, want)
	}

	u.due = time.Time{}
	u.saveDue(id)
	r = u.app.ReminderFor(id)
	if r == nil {
		t.Fatal("reminder disappeared after clearing the due date")
	}
	got := time.UnixMicro(r.FireAt)
	if !got.After(time.Now()) || got.After(time.Now().Add(time.Hour+time.Minute)) {
		t.Fatalf("cleared due reminder = %s, want about an hour from now", got)
	}
}

func TestReminderForUsesSelectedLead(t *testing.T) {
	ctx := context.Background()
	u := newTestUI(t)
	aID, err := u.app.AddTodo(ctx, "selected task", "")
	if err != nil {
		t.Fatal(err)
	}
	bID, err := u.app.AddTodo(ctx, "other task", "")
	if err != nil {
		t.Fatal(err)
	}
	dueA := time.Now().Add(5 * time.Hour).Truncate(time.Minute)
	dueB := time.Now().Add(6 * time.Hour).Truncate(time.Minute)
	if err := u.app.SetDue(ctx, aID, dueA); err != nil {
		t.Fatal(err)
	}
	if err := u.app.SetDue(ctx, bID, dueB); err != nil {
		t.Fatal(err)
	}
	if err := u.app.SelectTodo(ctx, aID); err != nil {
		t.Fatal(err)
	}
	u.app.Settings.ReminderLead = 30
	u.reminderLead = 60

	if got, want := u.reminderFor(aID), dueA.Add(-time.Hour); !got.Equal(want) {
		t.Fatalf("selected reminder = %s, want %s", got, want)
	}
	if got, want := u.reminderFor(bID), dueB.Add(-30*time.Minute); !got.Equal(want) {
		t.Fatalf("unselected reminder = %s, want %s", got, want)
	}
}

func TestReminderWriteFailures(t *testing.T) {
	ctx := context.Background()
	st, err := sqlite.Open(ctx, filepath.Join(t.TempDir(), "fail.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })
	a, err := app.New(ctx, st, nil)
	if err != nil {
		t.Fatal(err)
	}
	u := &uiApp{app: a, bits: map[string]*ui.Bitmap{}, settingsSection: "general"}
	id, err := a.AddTodo(ctx, "task", "")
	if err != nil {
		t.Fatal(err)
	}
	if err := a.SetDue(ctx, id, time.Now().Add(5*time.Hour)); err != nil {
		t.Fatal(err)
	}
	if err := st.Close(); err != nil {
		t.Fatal(err)
	}

	u.reminderOn = false
	u.setReminder(id, true)
	if u.reminderOn {
		t.Fatal("failed set turned the reminder switch on")
	}
	if u.app.Status == "" || u.app.Status == "status.reminder_set" {
		t.Fatalf("status after failed set = %q", u.app.Status)
	}

	u.app.Status = ""
	u.reminderOn = true
	u.saveReminder(id)
	if u.app.Status == "" || u.app.Status == "status.reminder_set" {
		t.Fatalf("status after failed save = %q", u.app.Status)
	}

	u.app.Status = ""
	u.setReminder(id, false)
	if !u.reminderOn {
		t.Fatal("failed clear turned the reminder switch off")
	}
	if u.app.Status == "" || u.app.Status == "status.reminder_cleared" {
		t.Fatalf("status after failed clear = %q", u.app.Status)
	}

	// Saving while the switch is off is a no-op.
	u.app.Status = ""
	u.reminderOn = false
	u.saveReminder(id)
	if u.app.Status != "" {
		t.Fatalf("off save set status %q", u.app.Status)
	}
}

func TestSettingsReminderLeadUsesTaskOptions(t *testing.T) {
	u := previewUI(t)
	u.settingsSection = "notifications"
	u.app.Settings.ReminderLead = 10
	tt := ui.NewTester(u.settingsView, 980, 700)
	styleTester(tt)
	tt.Frame()
	if err := tt.Click(u.t("app.reminder_lead_10")); err != nil {
		t.Fatalf("open lead select: %v", err)
	}
	tt.Frame()
	if err := tt.Click(u.t("app.reminder_lead_30")); err != nil {
		t.Fatalf("choose lead 30: %v", err)
	}
	tt.Frame()
	if got := u.app.Settings.ReminderLead; got != 30 {
		t.Fatalf("settings reminder lead = %d, want 30", got)
	}
}
