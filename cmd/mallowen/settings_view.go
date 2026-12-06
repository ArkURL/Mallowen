package main

import (
	"context"
	"os"
	"path/filepath"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
	"github.com/oneo-me/onevra/source/components"
	"github.com/oneo-me/onevra/source/icons/lucide"

	"github.com/arkurl/Mallowen/internal/app"
	"github.com/arkurl/Mallowen/internal/i18n"
	"github.com/arkurl/Mallowen/internal/shortcuts"
	apptheme "github.com/arkurl/Mallowen/internal/theme"
)

func (u *uiApp) openSettings() {
	if u.settingsWin != nil {
		u.settingsWin.Show()
		return
	}
	w := mygo.NewWindow(mygo.WindowOptions{
		Title:     u.t("settings.title"),
		Width:     980,
		Height:    700,
		MinWidth:  760,
		MinHeight: 520,
		Content:   ui.View(u.settingsView),
	})
	u.settingsWin = w
	w.OnClosed(func() { u.settingsWin = nil })
}

func (u *uiApp) saveSettings() {
	if err := u.app.UpdateSettings(context.Background(), u.app.Settings); err != nil {
		u.fail(err)
		return
	}
	if u.win == nil {
		return
	}
	u.applyTheme()
	u.win.Invalidate()
}

func indexOf(options []string, value string) int {
	for i, s := range options {
		if s == value {
			return i
		}
	}
	return 0
}

func (u *uiApp) settingsView(c *ui.Context) {
	c.SetTheme(u.palette(c))
	ui.Row(c).Fill().Children(func() {
		ui.Column(c).Width(200).AlignSelf(ui.Stretch).Padding(18, 12, 12, 12).Gap(3).Background(c.Theme().SurfaceHover).Children(func() {
			ui.Text(c, u.t("settings.title")).FontSize(13).Bold().Padding(0, 8, 14, 8)
			u.settingsNav(c, "general", lucide.Settings, u.t("settings.general"))
			u.settingsNav(c, "appearance", lucide.Palette, u.t("settings.appearance"))
			u.settingsNav(c, "notifications", lucide.Bell, u.t("settings.notifications"))
			u.settingsNav(c, "behavior", lucide.SlidersHorizontal, u.t("settings.behavior"))
			u.settingsNav(c, "shortcuts", lucide.Keyboard, u.t("settings.shortcuts"))
			u.settingsNav(c, "data", lucide.Database, u.t("settings.data"))
			u.settingsNav(c, "about", lucide.Info, u.t("settings.about"))
			ui.Spacer(c)
			ui.Divider(c)
			ui.Text(c, "Mallowen 0.1.0").FontSize(9.5).TextColor(c.Theme().TextMuted).Padding(0, 8)
		})
		ui.Scroll(c).Grow(1).AlignSelf(ui.Stretch).Children(func() {
			ui.Column(c).Padding(26, 34, 36, 34).Gap(18).Children(func() {
				switch u.settingsSection {
				case "appearance":
					u.settingsAppearance(c)
				case "notifications":
					u.settingsNotifications(c)
				case "behavior":
					u.settingsBehavior(c)
				case "shortcuts":
					u.settingsShortcuts(c)
				case "data":
					u.settingsData(c)
				case "about":
					u.settingsAbout(c)
				default:
					u.settingsGeneral(c)
				}
			})
		})
	})
}

func (u *uiApp) settingsNav(c *ui.Context, section string, icon func() *ui.SVG, label string) {
	active := u.settingsSection == section
	row := ui.Row(c).AlignSelf(ui.Stretch).Height(31).Padding(0, 9).Gap(9).Radius(7)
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
			ui.Text(c, label).FontSize(12).Bold()
		} else {
			ui.Text(c, label).FontSize(12)
		}
	})
	row.OnClick(func() { u.settingsSection = section })
}

func (u *uiApp) settingsHeader(c *ui.Context, title, desc string) {
	ui.Text(c, title).FontSize(22).Bold()
	ui.Text(c, desc).FontSize(11).TextColor(c.Theme().TextMuted)
}

func (u *uiApp) settingsGroup(c *ui.Context, title string, body func()) {
	ui.Text(c, title).FontSize(9.5).Bold().TextColor(c.Theme().TextMuted).Padding(8, 0, 2, 0)
	ui.Column(c).AlignSelf(ui.Stretch).Children(body)
}

func (u *uiApp) settingsRow(c *ui.Context, label, desc string, control func()) {
	row := ui.Row(c).AlignSelf(ui.Stretch).Padding(13, 0).Gap(24)
	row.Children(func() {
		ui.Column(c).Grow(1).Gap(3).Children(func() {
			ui.Text(c, label).FontSize(12.5)
			if desc != "" {
				ui.Text(c, desc).FontSize(10.5).TextColor(c.Theme().TextMuted)
			}
		})
		control()
	})
	ui.Divider(c)
}

func (u *uiApp) segmented(c *ui.Context, labels []string, index *int, onChange func()) {
	if ui.Segmented(c, index, labels...).Changed() {
		onChange()
	}
}

func (u *uiApp) settingsGeneral(c *ui.Context) {
	s := u.app.Settings
	u.settingsHeader(c, u.t("settings.general"), u.t("settings.general_desc"))

	u.settingsGroup(c, u.t("settings.language_region"), func() {
		langIdx := 0
		if u.app.Language == i18n.EN {
			langIdx = 1
		}
		u.settingsRow(c, u.t("settings.language"), u.t("settings.language_desc"), func() {
			u.segmented(c, []string{"中文", "English"}, &langIdx, func() {
				lang := i18n.ZH
				if langIdx == 1 {
					lang = i18n.EN
				}
				if err := u.app.SetLanguage(context.Background(), lang); err != nil {
					u.fail(err)
				} else {
					mygo.App.SetLocale(i18n.LocaleTag(lang))
				}
			})
		})
		dateOptions := []string{"long", "iso", "us"}
		dateLabels := []string{u.t("settings.long_date"), u.t("settings.iso_date"), u.t("settings.us_date")}
		dateIdx := indexOf(dateOptions, s.DateFormat)
		u.settingsRow(c, u.t("settings.date_format"), "", func() {
			u.segmented(c, dateLabels, &dateIdx, func() {
				u.app.Settings.DateFormat = dateOptions[dateIdx]
				u.saveSettings()
			})
		})
		timeOptions := []string{"24", "12"}
		timeLabels := []string{u.t("settings.24h"), u.t("settings.12h")}
		timeIdx := indexOf(timeOptions, s.TimeFormat)
		u.settingsRow(c, u.t("settings.time_format"), "", func() {
			u.segmented(c, timeLabels, &timeIdx, func() {
				u.app.Settings.TimeFormat = timeOptions[timeIdx]
				u.saveSettings()
			})
		})
	})
	u.settingsGroup(c, u.t("settings.startup"), func() {
		startOptions := []string{"today", "inbox", "last"}
		startLabels := []string{u.t("settings.today"), u.t("settings.inbox"), u.t("settings.last")}
		startIdx := indexOf(startOptions, s.StartView)
		u.settingsRow(c, u.t("settings.start_view"), u.t("settings.start_view_desc"), func() {
			u.segmented(c, startLabels, &startIdx, func() {
				u.app.Settings.StartView = startOptions[startIdx]
				u.saveSettings()
			})
		})
		names := []string{u.t("settings.none")}
		ids := []string{""}
		for _, p := range u.app.Projects {
			if p.Name == "Inbox" || p.Name == "收件箱" {
				continue
			}
			names = append(names, p.Name)
			ids = append(ids, p.ID)
		}
		selected := names[0]
		for i := range ids {
			if ids[i] == s.DefaultProject {
				selected = names[i]
			}
		}
		u.settingsRow(c, u.t("settings.default_project"), u.t("settings.default_project_desc"), func() {
			if ui.Select(c, &selected, names).Changed() {
				for i, name := range names {
					if name == selected {
						u.app.Settings.DefaultProject = ids[i]
					}
				}
				u.saveSettings()
			}
		})
		on := s.ShowCounts
		u.settingsRow(c, u.t("settings.show_count"), u.t("settings.show_count_desc"), func() {
			if ui.Switch(c, &on).Changed() {
				u.app.Settings.ShowCounts = on
				u.saveSettings()
			}
		})
	})
}

func (u *uiApp) settingsAppearance(c *ui.Context) {
	s := u.app.Settings
	u.settingsHeader(c, u.t("settings.appearance"), u.t("settings.appearance_desc"))
	u.settingsGroup(c, u.t("settings.theme_group"), func() {
		themeOptions := []string{"system", "light", "dark"}
		themeLabels := []string{u.t("settings.system"), u.t("settings.light"), u.t("settings.dark")}
		themeIdx := indexOf(themeOptions, s.Theme)
		u.settingsRow(c, u.t("settings.theme"), u.t("settings.theme_desc"), func() {
			u.segmented(c, themeLabels, &themeIdx, func() {
				u.app.Settings.Theme = themeOptions[themeIdx]
				u.saveSettings()
			})
		})
		accents := []string{"jade", "indigo", "amber", "rose"}
		u.settingsRow(c, u.t("settings.accent"), u.t("settings.accent_desc"), func() {
			ui.Row(c).Gap(8).Children(func() {
				for _, name := range accents {
					color := apptheme.Accent(name, c.Theme().Dark)
					ring := ui.Column(c).Width(26).Height(26).Center().Radius(13).Label(name).Cursor(ui.CursorPointer)
					if s.Accent == name {
						ring.Border(2, c.Theme().Text)
					}
					ring.Children(func() {
						ui.Column(c).Width(18).Height(18).Radius(9).Background(color)
					})
					ring.OnClick(func() {
						u.app.Settings.Accent = name
						u.saveSettings()
					})
				}
			})
		})
		densityOptions := []string{"comfortable", "compact"}
		densityLabels := []string{u.t("settings.comfortable"), u.t("settings.compact")}
		densityIdx := indexOf(densityOptions, s.Density)
		u.settingsRow(c, u.t("settings.density"), u.t("settings.density_desc"), func() {
			u.segmented(c, densityLabels, &densityIdx, func() {
				u.app.Settings.Density = densityOptions[densityIdx]
				u.saveSettings()
			})
		})
		colors := s.ShowProjectColors
		u.settingsRow(c, u.t("settings.show_project_colors"), u.t("settings.show_project_colors_desc"), func() {
			if ui.Switch(c, &colors).Changed() {
				u.app.Settings.ShowProjectColors = colors
				u.saveSettings()
			}
		})
	})
}

func (u *uiApp) settingsNotifications(c *ui.Context) {
	s := u.app.Settings
	u.settingsHeader(c, u.t("settings.notifications"), u.t("settings.notifications_desc"))
	u.settingsGroup(c, u.t("settings.reminder_group"), func() {
		on := s.Notifications
		u.settingsRow(c, u.t("settings.enable_notifications"), u.t("settings.enable_notifications_desc"), func() {
			if ui.Switch(c, &on).Changed() {
				u.app.Settings.Notifications = on
				u.saveSettings()
			}
		})
		leadOptions := []int{0, 10, 60, 1440}
		leadLabels := []string{u.t("settings.lead_0"), u.t("settings.lead_10"), u.t("settings.lead_60"), u.t("settings.lead_1440")}
		leadIdx := 1
		for i, v := range leadOptions {
			if v == s.ReminderLead {
				leadIdx = i
			}
		}
		u.settingsRow(c, u.t("settings.reminder_lead"), u.t("settings.reminder_lead_desc"), func() {
			u.segmented(c, leadLabels, &leadIdx, func() {
				u.app.Settings.ReminderLead = leadOptions[leadIdx]
				u.saveSettings()
			})
		})
		u.settingsRow(c, u.t("settings.email"), u.t("settings.email_desc"), func() {
			ui.Text(c, u.t("settings.coming_soon")).FontSize(10.5).TextColor(c.Theme().TextMuted)
		})
	})
}

func (u *uiApp) settingsBehavior(c *ui.Context) {
	s := u.app.Settings
	u.settingsHeader(c, u.t("settings.behavior"), u.t("settings.behavior_desc"))
	u.settingsGroup(c, u.t("settings.task_group"), func() {
		on := s.ConfirmDelete
		u.settingsRow(c, u.t("settings.confirm_delete"), u.t("settings.confirm_delete_desc"), func() {
			if ui.Switch(c, &on).Changed() {
				u.app.Settings.ConfirmDelete = on
				u.saveSettings()
			}
		})
		show := s.ShowCompleted
		u.settingsRow(c, u.t("settings.show_completed"), u.t("settings.show_completed_desc"), func() {
			if ui.Switch(c, &show).Changed() {
				u.app.Settings.ShowCompleted = show
				u.saveSettings()
			}
		})
		showView := s.ShowCompletedView
		u.settingsRow(c, u.t("settings.show_completed_view"), u.t("settings.show_completed_view_desc"), func() {
			if ui.Switch(c, &showView).Changed() {
				u.app.Settings.ShowCompletedView = showView
				if !showView && u.app.View == app.ViewCompleted {
					if err := u.app.OpenView(context.Background(), app.ViewToday); err != nil {
						u.fail(err)
					}
				}
				u.saveSettings()
			}
		})
		sound := s.Sound
		u.settingsRow(c, u.t("settings.sound"), u.t("settings.sound_desc"), func() {
			if ui.Switch(c, &sound).Changed() {
				u.app.Settings.Sound = sound
				u.saveSettings()
			}
		})
	})
}

func (u *uiApp) shortcutRow(c *ui.Context, action, label string) {
	row := ui.Row(c).AlignSelf(ui.Stretch).Padding(10, 0).Gap(12)
	if u.recordingShortcut == action {
		row.Background(c.Theme().Accent.Alpha(0.06))
		row.Children(func() {
			ui.Text(c, label).FontSize(11.5).Grow(1)
			in := ui.TextInput(c, &u.shortcutDraft).Height(26).Width(170).Placeholder(u.t("settings.press_keys"))
			in.AutoFocus()
			in.OnTextKey(func(k ui.TextKey) bool {
				return u.captureShortcut(k, action)
			})
		})
	} else {
		row.Cursor(ui.CursorPointer).Label(label)
		row.Children(func() {
			ui.Text(c, label).FontSize(11.5).TextColor(c.Theme().TextMuted).Grow(1)
			if text := shortcuts.Label(u.app.Settings.Shortcuts[action]); text != "" {
				k := ui.Text(c, text).FontSize(9.5).TextColor(c.Theme().TextMuted)
				k.Padding(0, 6).Height(20).Radius(4).Background(c.Theme().Surface)
				k.Border(1, c.Theme().Border)
			} else {
				ui.Text(c, u.t("settings.unbound")).FontSize(10).TextColor(c.Theme().TextMuted)
			}
		})
		row.OnClick(func() {
			u.recordingShortcut = action
			u.shortcutDraft = ""
		})
	}
	ui.Divider(c)
}

func (u *uiApp) captureShortcut(k ui.TextKey, action string) bool {
	if k.Key == ui.KeyEscape {
		u.recordingShortcut = ""
		u.shortcutDraft = ""
		return true
	}
	if k.Mods&(ui.Cmd|ui.Ctrl|ui.Alt) == 0 {
		return true
	}
	binding := shortcuts.From(k.Mods, k.Key)
	if binding == "" {
		return true
	}
	s := u.app.Settings
	old := s.Shortcuts[action]
	for other, b := range s.Shortcuts {
		if other != action && b == binding {
			s.Shortcuts[other] = old
		}
	}
	s.Shortcuts[action] = binding
	u.app.Settings = s
	u.recordingShortcut = ""
	u.shortcutDraft = ""
	u.saveSettings()
	return true
}

func (u *uiApp) settingsShortcuts(c *ui.Context) {
	u.settingsHeader(c, u.t("settings.shortcuts"), u.t("settings.shortcuts_desc"))
	u.settingsGroup(c, u.t("settings.shortcuts"), func() {
		actions := []struct{ action, label string }{
			{"add", u.t("settings.shortcut_add")},
			{"search", u.t("settings.shortcut_search")},
			{"settings", u.t("settings.shortcut_settings")},
			{"sidebar", u.t("settings.shortcut_sidebar")},
			{"activity", u.t("settings.shortcut_activity")},
			{"complete", u.t("settings.shortcut_complete")},
			{"reminder", u.t("settings.shortcut_reminder")},
			{"delete", u.t("settings.shortcut_delete")},
			{"back", u.t("settings.shortcut_back")},
			{"forward", u.t("settings.shortcut_forward")},
		}
		for _, a := range actions {
			u.shortcutRow(c, a.action, a.label)
		}
	})
	ui.Text(c, u.t("settings.shortcuts_hint")).FontSize(10).TextColor(c.Theme().TextMuted)
	ui.Row(c).AlignSelf(ui.Stretch).Children(func() {
		ui.Spacer(c)
		if ui.Button(c, u.t("settings.shortcut_reset")).Clicked() {
			s := u.app.Settings
			s.Shortcuts = shortcuts.Defaults()
			u.app.Settings = s
			u.recordingShortcut = ""
			u.saveSettings()
		}
	})
}

func (u *uiApp) settingsData(c *ui.Context) {
	u.settingsHeader(c, u.t("settings.data"), u.t("settings.data_desc"))
	dir, _ := mygo.App.Path(mygo.PathUserData)
	u.settingsGroup(c, u.t("settings.storage_group"), func() {
		u.settingsRow(c, u.t("settings.database"), dir, func() {
			if ui.Button(c, u.t("settings.show_in_finder")).Clicked() {
				mygo.Shell.ShowItemInFolder(dir)
			}
		})
		u.settingsRow(c, u.t("settings.attachments"), u.t("settings.attachments_desc"), func() {
			if ui.Button(c, u.t("settings.open_attachments")).Clicked() {
				mygo.Shell.OpenPath(filepath.Join(dir, "blobs"))
			}
		})
		u.settingsRow(c, u.t("settings.export"), u.t("settings.export_desc"), func() {
			ui.Row(c).Gap(6).Children(func() {
				if ui.Button(c, "JSON").Clicked() {
					u.exportData("json")
				}
				if ui.Button(c, "Markdown").Clicked() {
					u.exportData("md")
				}
			})
		})
		u.settingsRow(c, u.t("settings.backup"), u.t("settings.backup_desc"), func() {
			if ui.Button(c, u.t("settings.backup_now")).Clicked() {
				u.backupData()
			}
		})
	})
	if s := u.statusText(); s != "" {
		ui.Text(c, s).FontSize(10.5).TextColor(c.Theme().TextMuted)
	}
}

func (u *uiApp) settingsAbout(c *ui.Context) {
	u.settingsHeader(c, u.t("settings.about"), u.t("settings.about_desc"))
	ui.Column(c).AlignSelf(ui.Stretch).Padding(18).Gap(8).Radius(12).Background(c.Theme().Surface).Border(1, c.Theme().Border).Children(func() {
		mark := ui.Column(c).Width(42).Height(42).Center().Radius(11).Background(c.Theme().Accent)
		mark.Children(func() { ui.Text(c, "M").FontSize(19).Bold().TextColor(c.Theme().AccentText) })
		ui.Text(c, "Mallowen").FontSize(16).Bold()
		ui.Text(c, u.t("settings.about_body")).FontSize(11).TextColor(c.Theme().TextMuted)
		ui.Row(c).Gap(6).Children(func() {
			for _, tag := range []string{"0.1.0", "macOS 13+", "MIT"} {
				ui.Text(c, tag).FontSize(9.5).TextColor(c.Theme().TextMuted).Padding(3, 7).Radius(5).Background(c.Theme().SurfaceHover)
			}
		})
	})
	u.settingsGroup(c, u.t("settings.support_group"), func() {
		u.settingsRow(c, u.t("settings.check_updates"), u.t("settings.check_updates_desc"), func() {
			ui.Button(c, u.t("settings.check"))
		})
		u.settingsRow(c, u.t("settings.feedback"), u.t("settings.feedback_desc"), func() {
			ui.Button(c, u.t("settings.open_github"))
		})
	})
}
func (u *uiApp) saveDialog(title, defaultName string, filters []mygo.FileFilter) string {
	path, err := mygo.Dialog.Save(mygo.SaveDialogOptions{
		Parent:      u.settingsWin,
		Title:       title,
		DefaultPath: defaultName,
		Filters:     filters,
	})
	if err != nil {
		u.fail(err)
		return ""
	}
	return path
}

func (u *uiApp) exportData(format string) {
	ctx := context.Background()
	var (
		data []byte
		err  error
	)
	if format == "md" {
		data, err = u.app.ExportMarkdown(ctx)
	} else {
		data, err = u.app.ExportJSON(ctx)
	}
	if err != nil {
		u.fail(err)
		return
	}
	name := app.DefaultExportName(format, time.Now())
	path := u.saveDialog(u.t("settings.export"), name, nil)
	if path == "" {
		return
	}
	if err := os.WriteFile(path, data, 0o644); err != nil {
		u.fail(err)
		return
	}
	u.app.Status = "status.exported"
}

func (u *uiApp) backupData() {
	name := "mallowen-backup-" + time.Now().Format("20060102-1504") + ".db"
	path := u.saveDialog(u.t("settings.backup"), name, []mygo.FileFilter{{
		Name:       "SQLite",
		Extensions: []string{"db"},
	}})
	if path == "" {
		return
	}
	if err := u.app.Backup(context.Background(), path); err != nil {
		u.fail(err)
		return
	}
	u.app.Status = "status.backup_created"
}
