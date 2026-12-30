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
	ui.Column(c).Fill().Background(u.panelColor(c)).Padding(22, 24, 18).Gap(12).Children(func() {
		head := ui.Row(c).AlignSelf(ui.Stretch).Gap(10)
		head.Children(func() {
			mark := ui.Column(c).Width(30).Height(30).Center().Radius(9).Background(c.Theme().Accent.Alpha(0.12))
			mark.Children(func() { components.Icon(c, lucide.FileClock).Size(15, 15).TextColor(c.Theme().Accent) })
			ui.Text(c, u.t("app.activity")).FontSize(22).Bold()
			ui.Spacer(c)
			if u.iconButton(c, lucide.RefreshCw, u.t("app.refresh")).Clicked() {
				u.loadActivity()
			}
		})

		toolbar := ui.Row(c).AlignSelf(ui.Stretch).Padding(8).Gap(8).Background(c.Theme().Surface).Border(1, c.Theme().Border).Radius(10)
		toolbar.Children(func() {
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
				if p.ArchivedAt != 0 {
					continue
				}
				names = append(names, u.projectLabel(p))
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
			card := ui.Column(c).Grow(1).AlignSelf(ui.Stretch).Background(c.Theme().Surface).Border(1, c.Theme().Border).Radius(12)
			card.Children(func() {
				ui.Column(c).Grow(1).Center().Gap(8).Children(func() {
					bubble := ui.Column(c).Width(38).Height(38).Center().Radius(19).Background(c.Theme().SurfaceHover)
					bubble.Children(func() { components.Icon(c, lucide.FileClock).Size(18, 18).TextColor(c.Theme().TextMuted.Alpha(0.7)) })
					empty := u.t("app.activity_empty")
					if u.activityToday || u.activityProject != "" {
						empty = u.t("app.activity_empty_filter")
					}
					ui.Text(c, empty).FontSize(12).TextColor(c.Theme().TextMuted)
				})
			})
			return
		}
		card := ui.Column(c).Grow(1).AlignSelf(ui.Stretch).Background(c.Theme().Surface).Border(1, c.Theme().Border).Radius(12).Padding(4, 4)
		card.Children(func() {
			ui.Scroll(c).Grow(1).AlignSelf(ui.Stretch).Scrollbars(u.scrollBarsOn()).ScrollbarStyle(u.scrollbarStyle(c)).HandleInput(u.scrollInput).Children(func() {
				ui.Column(c).Padding(2).Children(func() {
					lastDay := ""
					for _, item := range items {
						at := time.UnixMicro(item.At).Local()
						day := at.Format("2006-01-02")
						if day != lastDay {
							if lastDay != "" {
								ui.Divider(c)
							}
							ui.Text(c, u.activityDay(at)).FontSize(9.5).Bold().TextColor(c.Theme().TextMuted).Padding(12, 8, 4, 8)
							lastDay = day
						}
						u.activityRow(c, item)
					}
				})
			})
		})
	})
}

func (u *uiApp) activityDay(t time.Time) string {
	now := time.Now()
	switch {
	case sameDay(t, now):
		return u.t("app.today")
	case sameDay(t, now.AddDate(0, 0, -1)):
		return u.t("app.yesterday")
	default:
		return u.dateOnly(t)
	}
}

func (u *uiApp) activityRow(c *ui.Context, item app.Activity) {
	row := ui.Row(c).AlignSelf(ui.Stretch).Padding(8, 8).Gap(10).Radius(8)
	if row.Hovered() {
		row.Background(c.Theme().SurfaceHover)
	}
	color := u.activityColor(c, item.Kind)
	row.Children(func() {
		bubble := ui.Column(c).Width(26).Height(26).Center().Radius(13).Background(color.Alpha(0.10)).Border(1, color.Alpha(0.18))
		bubble.Children(func() {
			components.Icon(c, u.activityIcon(item.Kind)).Size(13, 13).TextColor(color)
		})
		ui.Column(c).Grow(1).Gap(2).Children(func() {
			ui.Text(c, u.activityText(item.Kind)).FontSize(12)
			line := item.Title
			if line == "" {
				line = u.t("act.unknown")
			}
			if (item.Kind == app.ActivityProject || item.Kind == app.ActivityProjectDelete) && isInboxProjectName(line) {
				line = u.t("app.inbox")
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
}

func (u *uiApp) activityColor(c *ui.Context, kind string) ui.Color {
	switch kind {
	case app.ActivityDelete, app.ActivityProjectDelete, app.ActivityCommentDelete:
		return c.Theme().Danger
	case app.ActivityDue, app.ActivityReminder, app.ActivityReminderClear:
		if c.Theme().Dark {
			return ui.Hex("#d3a45b")
		}
		return ui.Hex("#b07923")
	case app.ActivityComment, app.ActivityAttachment:
		if c.Theme().Dark {
			return ui.Hex("#79a8d6")
		}
		return ui.Hex("#4d6f9c")
	default:
		return c.Theme().Accent
	}
}
