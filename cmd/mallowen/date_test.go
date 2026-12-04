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
