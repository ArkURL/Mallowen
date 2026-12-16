//go:build darwin || windows || linux

package main

import (
	"testing"
	"time"

	"github.com/arkurl/Mallowen/internal/app"
	"github.com/arkurl/Mallowen/internal/i18n"
	"github.com/arkurl/Mallowen/internal/settings"
)

func TestDueLabel(t *testing.T) {
	u := &uiApp{app: &app.App{Language: i18n.ZH, Settings: settings.Default()}}
	now := time.Now()
	eod := time.Date(now.Year(), now.Month(), now.Day(), 23, 59, 59, 0, time.Local)
	at := time.Date(now.Year(), now.Month(), now.Day(), 15, 4, 0, 0, time.Local)

	cases := []struct {
		name string
		at   time.Time
		want string
	}{
		{"today all day", eod, "今天"},
		{"tomorrow all day", eod.AddDate(0, 0, 1), "明天"},
		{"yesterday all day", eod.AddDate(0, 0, -1), "昨天"},
		{"today with time", at, "今天 15:04"},
	}
	for _, tc := range cases {
		if got := u.dueLabel(tc.at); got != tc.want {
			t.Errorf("%s: got %q, want %q", tc.name, got, tc.want)
		}
	}

	u.app.Language = i18n.EN
	if got := u.dueLabel(eod); got != "Today" {
		t.Errorf("english all day: got %q", got)
	}
	u.app.Settings.TimeFormat = "12"
	if got := u.dueLabel(at); got != "Today 3:04 PM" {
		t.Errorf("12-hour: got %q", got)
	}
}

func TestDueOnDateDefaultsToEightAM(t *testing.T) {
	day := time.Date(2026, 12, 20, 0, 0, 0, 0, time.Local)
	legacy := time.Date(2026, 12, 16, 23, 59, 0, 0, time.Local)
	got := dueOnDate(legacy, legacy.AddDate(0, 0, 4))
	if got.Hour() != 8 || got.Minute() != 0 || !sameDay(got, day) {
		t.Fatalf("legacy all-day moved to %s, want %s 08:00", got, day.Format("2006-01-02"))
	}
	explicit := time.Date(2026, 12, 16, 15, 4, 0, 0, time.Local)
	got = dueOnDate(explicit, explicit.AddDate(0, 0, 4))
	if got.Hour() != 15 || got.Minute() != 4 || !sameDay(got, day) {
		t.Fatalf("explicit time changed to %s", got)
	}
}

func TestReminderFireAt(t *testing.T) {
	now := time.Date(2026, 12, 16, 10, 0, 0, 0, time.Local)
	if got := reminderFireAt(time.Time{}, 10, now); !got.Equal(now.Add(time.Hour)) {
		t.Fatalf("no due reminder = %s, want one hour from now", got)
	}
	due := time.Date(2026, 12, 16, 15, 0, 0, 0, time.Local)
	if got := reminderFireAt(due, 60, now); !got.Equal(due.Add(-time.Hour)) {
		t.Fatalf("due reminder = %s, want one hour before due", got)
	}
	past := time.Date(2026, 12, 16, 10, 0, 0, 0, time.Local)
	if got := reminderFireAt(past, 5, now); !got.Equal(now.Add(time.Hour)) {
		t.Fatalf("past reminder = %s, want one hour from now", got)
	}
}
