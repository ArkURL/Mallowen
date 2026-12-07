package main

import (
	"context"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
	"github.com/oneo-me/onevra/source/components"
	"github.com/oneo-me/onevra/source/icons/lucide"

	"github.com/arkurl/Mallowen/internal/app"
)

func (u *uiApp) openActivity() {
	u.loadActivity()
	if u.activityWin != nil {
		u.activityWin.Show()
		return
	}
	w := mygo.NewWindow(mygo.WindowOptions{
		Title:     u.t("app.activity"),
		Width:     560,
		Height:    660,
		MinWidth:  440,
		MinHeight: 400,
		Content:   ui.View(u.activityView),
	})
	u.activityWin = w
	w.OnClosed(func() { u.activityWin = nil })
}

func (u *uiApp) loadActivity() {
	items, err := u.app.ActivityLog(context.Background(), 100)
	if err != nil {
		u.fail(err)
		return
	}
	u.activity = items
}

func (u *uiApp) clockTime(t time.Time) string {
	if u.app.Settings.TimeFormat == "12" {
		return t.Format("3:04 PM")
	}
	return t.Format("15:04")
}

func (u *uiApp) activityTime(at int64) string {
	t := time.UnixMicro(at).Local()
	now := time.Now()
	age := now.Sub(t)
	switch {
	case age >= 0 && age < time.Minute:
		return u.t("app.just_now")
	case age >= 0 && age < time.Hour:
		return u.tf("app.minutes_ago", int(age.Minutes()))
	case sameDay(t, now):
		return u.t("app.today") + " " + u.clockTime(t)
	case sameDay(t, now.AddDate(0, 0, -1)):
		return u.t("app.yesterday") + " " + u.clockTime(t)
	default:
		return u.date(t)
	}
}

func (u *uiApp) activityText(kind string) string {
	switch kind {
	case app.ActivityCreate:
		return u.t("act.create")
	case app.ActivityComplete:
		return u.t("act.complete")
	case app.ActivityReopen:
		return u.t("act.reopen")
	case app.ActivityCancel:
		return u.t("act.cancel")
	case app.ActivityRename:
		return u.t("act.rename")
	case app.ActivityDue:
		return u.t("act.due")
	case app.ActivityDelete:
		return u.t("act.delete")
	case app.ActivityComment:
		return u.t("act.comment")
	case app.ActivityCommentDelete:
		return u.t("act.comment_delete")
	case app.ActivityReminder:
		return u.t("act.reminder")
	case app.ActivityReminderClear:
		return u.t("act.reminder_clear")
	case app.ActivityProject:
		return u.t("act.project")
	case app.ActivityProjectDelete:
		return u.t("act.project_delete")
	case app.ActivityAttachment:
		return u.t("act.attachment")
	case app.ActivityTag:
		return u.t("act.tag")
	default:
		return kind
	}
}

func (u *uiApp) activityIcon(kind string) func() *ui.SVG {
	switch kind {
	case app.ActivityCreate:
		return lucide.Plus
	case app.ActivityComplete:
		return lucide.Check
	case app.ActivityReopen, app.ActivityCancel:
		return lucide.Undo2
	case app.ActivityRename:
		return lucide.Pencil
	case app.ActivityDue:
		return lucide.CalendarDays
	case app.ActivityDelete, app.ActivityProjectDelete:
		return lucide.Trash
	case app.ActivityComment, app.ActivityCommentDelete:
		return lucide.MessageCircle
	case app.ActivityReminder, app.ActivityReminderClear:
		return lucide.Bell
	case app.ActivityProject:
		return lucide.FolderPlus
	case app.ActivityAttachment:
		return lucide.Image
	case app.ActivityTag:
		return lucide.Tag
	default:
		return lucide.Activity
	}
}

func (u *uiApp) filteredActivity() []app.Activity {
	if !u.activityToday && u.activityProject == "" {
		return u.activity
	}
	now := time.Now()
	out := make([]app.Activity, 0, len(u.activity))
	for _, item := range u.activity {
		if u.activityToday && !sameDay(time.UnixMicro(item.At), now) {
			continue
		}
		if u.activityProject != "" && item.ProjectID != u.activityProject {
			continue
		}
		out = append(out, item)
	}
	return out
}

func (u *uiApp) activityView(c *ui.Context) {
	c.SetTheme(u.palette(c))
	closeOnEscape(c, u.activityWin != nil, func() {
		if u.activityWin != nil {
			u.activityWin.Close()
		}
	})
	ui.Column(c).Fill().Background(c.Theme().Background).Padding(22, 24, 18).Gap(10).Children(func() {
		ui.Row(c).AlignSelf(ui.Stretch).Children(func() {
			ui.Text(c, u.t("app.activity")).FontSize(21).Bold()
			ui.Spacer(c)
			if u.iconButton(c, lucide.RefreshCw, u.t("app.refresh")).Clicked() {
				u.loadActivity()
			}
		})

		ui.Row(c).AlignSelf(ui.Stretch).Gap(8).Children(func() {
			idx := 0
			if u.activityToday {
				idx = 1
			}
			if ui.Segmented(c, &idx, u.t("app.all"), u.t("app.today")).Changed() {
				u.activityToday = idx == 1
			}
			names := []string{u.t("app.all_projects")}
			ids := []string{""}
			for _, p := range u.app.Projects {
				names = append(names, p.Name)
				ids = append(ids, p.ID)
			}
			selected := names[0]
			for i, id := range ids {
				if id == u.activityProject {
					selected = names[i]
				}
			}
			sel := ui.Select(c, &selected, names).Grow(1).Label(u.t("app.all_projects"))
			if sel.Changed() {
				for i, name := range names {
					if name == selected {
						u.activityProject = ids[i]
					}
				}
			}
		})

		items := u.filteredActivity()
		if len(items) == 0 {
			ui.Column(c).Grow(1).Center().Gap(7).Children(func() {
				components.Icon(c, lucide.FileClock).Size(28, 28).TextColor(c.Theme().TextMuted.Alpha(0.6))
				empty := u.t("app.activity_empty")
				if u.activityToday || u.activityProject != "" {
					empty = u.t("app.activity_empty_filter")
				}
				ui.Text(c, empty).FontSize(12).TextColor(c.Theme().TextMuted)
			})
			return
		}
		ui.Scroll(c).Grow(1).AlignSelf(ui.Stretch).Children(func() {
			ui.Column(c).Children(func() {
				for _, item := range items {
					u.activityRow(c, item)
				}
			})
		})
	})
}

func (u *uiApp) activityRow(c *ui.Context, item app.Activity) {
	row := ui.Row(c).AlignSelf(ui.Stretch).Padding(9, 0).Gap(10)
	row.Children(func() {
		bubble := ui.Column(c).Width(26).Height(26).Center().Radius(13).Background(c.Theme().Surface).Border(1, c.Theme().Border)
		bubble.Children(func() {
			components.Icon(c, u.activityIcon(item.Kind)).Size(13, 13).TextColor(c.Theme().TextMuted)
		})
		ui.Column(c).Grow(1).Gap(2).Children(func() {
			ui.Text(c, u.activityText(item.Kind)).FontSize(12)
			line := item.Title
			if line == "" {
				line = u.t("act.unknown")
			}
			if item.DetailAt > 0 {
				at := time.UnixMicro(item.DetailAt)
				if allDayDue(at) {
					line += " · " + u.shortDate(at)
				} else {
					line += " · " + u.date(at)
				}
			}
			ui.Text(c, line).FontSize(10.5).TextColor(c.Theme().TextMuted)
		})
		ui.Text(c, u.activityTime(item.At)).FontSize(9.5).TextColor(c.Theme().TextMuted)
	})
	ui.Divider(c)
}
