//go:build darwin || windows || linux

package main

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"github.com/egoist/mygo/ui"

	"github.com/arkurl/Mallowen/internal/domain"
)

func (u *uiApp) todoConflicts(todoID string) []domain.Conflict {
	if len(u.app.Conflicts) == 0 {
		return nil
	}
	comments := make(map[string]bool)
	for _, c := range u.app.Comments {
		if c.TodoID == todoID {
			comments[c.ID] = true
		}
	}
	var out []domain.Conflict
	for _, cf := range u.app.Conflicts {
		if (cf.Entity == "todo" && cf.EntityID == todoID) ||
			(cf.Entity == "comment" && comments[cf.EntityID]) {
			out = append(out, cf)
		}
	}
	return out
}

func (u *uiApp) conflictBanner(c *ui.Context, todoID string) {
	conflicts := u.todoConflicts(todoID)
	if len(conflicts) == 0 {
		return
	}
	for _, cf := range conflicts {
		cf := cf
		card := ui.Column(c).AlignSelf(ui.Stretch).Padding(9).Gap(4).Radius(8).
			Background(c.Theme().Danger.Alpha(0.06)).Border(1, c.Theme().Danger.Alpha(0.20))
		card.Children(func() {
			row := ui.Row(c).AlignSelf(ui.Stretch).Gap(6)
			row.Children(func() {
				ui.Text(c, u.t("app.conflict_title")+" · "+u.t("app.conflict.field."+cf.Field)).
					FontSize(11).Bold().TextColor(c.Theme().Danger)
				ui.Spacer(c)
				if ui.Button(c, u.t("app.conflict_dismiss")).Clicked() {
					if err := u.app.DismissConflict(context.Background(), cf.ID); err != nil {
						u.fail(err)
					}
				}
			})
			ui.Text(c, u.tf("app.conflict_kept", u.conflictValue(cf.Field, cf.KeptValue))).FontSize(10.5)
			ui.Text(c, u.tf("app.conflict_other", u.conflictValue(cf.Field, cf.OtherValue))).FontSize(10.5).TextColor(c.Theme().TextMuted)
			ui.Text(c, u.t("app.conflict_hint")).FontSize(9.5).TextColor(c.Theme().TextMuted)
		})
	}
}

func (u *uiApp) conflictValue(field, raw string) string {
	switch field {
	case "status":
		var n int
		if json.Unmarshal([]byte(raw), &n) == nil {
			switch n {
			case 1:
				return u.t("app.conflict.status_done")
			case 2:
				return u.t("app.conflict.status_canceled")
			default:
				return u.t("app.conflict.status_open")
			}
		}
	case "due_at", "start_at", "fire_at":
		var n int64
		if json.Unmarshal([]byte(raw), &n) == nil {
			if n == 0 {
				return "—"
			}
			return u.date(time.UnixMicro(n))
		}
	case "priority":
		var n int64
		if json.Unmarshal([]byte(raw), &n) == nil {
			if n >= 0 && n <= 3 {
				return u.priorityLabel(int(n))
			}
			return fmt.Sprint(n)
		}
	}
	var text string
	if json.Unmarshal([]byte(raw), &text) == nil {
		text = strings.ReplaceAll(text, "\n", " ")
		return truncateRunes(text, 80)
	}
	return truncateRunes(raw, 80)
}

func truncateRunes(s string, max int) string {
	r := []rune(s)
	if len(r) <= max {
		return s
	}
	return string(r[:max]) + "…"
}
