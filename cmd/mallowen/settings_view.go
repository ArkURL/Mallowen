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

const feedbackIssueURL = "https://github.com/ArkURL/Mallowen/issues/new"

func (u *uiApp) openSettings() {
	if u.settingsSection == "sync" {
		u.prepareSyncSection()
	}
	if u.settingsWin != nil {
		u.settingsWin.Show()
		return
	}
	u.settingsLoading = !u.settingsWarm
	w := mygo.NewWindow(mygo.WindowOptions{
		Title:     u.t("settings.title"),
		Width:     1040,
		Height:    700,
		MinWidth:  760,
		MinHeight: 520,
		Content:   ui.View(u.settingsView),
	})
	u.settingsWin = w
	if u.settingsLoading {
		time.AfterFunc(120*time.Millisecond, func() {
			w.Update(func() {
				if u.settingsWin != w {
					return
				}
				u.settingsLoading = false
				u.settingsWarm = true
			})
		})
	}
	w.OnClosed(func() {
		u.settingsWin = nil
		u.settingsLoading = false
		u.recordingShortcut = ""
		u.shortcutPending = ""
		u.emailLoaded = false
		u.emailError = ""
		u.emailNotice = ""
		u.wxLoaded = false
		u.wxError = ""
		u.wxNotice = ""
	})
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

// appIconView draws the application icon, falling back to the letter mark
// if the image cannot be decoded.
func (u *uiApp) appIconView(c *ui.Context, size float32) ui.Element {
	if icon := appIcon(); icon != nil {
		return ui.Image(c, icon).Width(size).Height(size)
	}
	mark := ui.Column(c).Width(size).Height(size).Center().Radius(size / 3).Background(c.Theme().Accent)
	mark.Children(func() {
		ui.Text(c, "M").FontSize(size * 0.45).Bold().TextColor(c.Theme().AccentText)
	})
	return mark
}

func (u *uiApp) settingsLoadingView(c *ui.Context) {
	ui.Column(c).Fill().Background(u.panelColor(c)).Center().Gap(10).Children(func() {
		u.appIconView(c, 42)
		components.Spinner(c, components.SpinnerRing).Size(24, 24).Label(u.t("settings.loading"))
		ui.Text(c, u.t("settings.loading")).FontSize(10.5).TextColor(c.Theme().TextMuted)
	})
}

func (u *uiApp) settingsView(c *ui.Context) {
	c.SetTheme(u.palette(c))
	// Escape closes, unless a shortcut is being recorded, whose Escape
	// cancels the recording instead.
	closeOnEscape(c, u.settingsWin != nil && u.recordingShortcut == "", func() {
		if u.settingsWin != nil {
			u.settingsWin.Close()
		}
	})
	if u.settingsLoading {
		u.settingsLoadingView(c)
		return
	}
	ui.Row(c).Fill().Background(u.panelColor(c)).Children(func() {
		ui.Column(c).Width(210).AlignSelf(ui.Stretch).Padding(18, 14, 14, 14).Gap(3).Background(c.Theme().SurfaceHover).Children(func() {
			u.settingsNav(c, "general", lucide.Settings, u.t("settings.general"))
			u.settingsNav(c, "appearance", lucide.Palette, u.t("settings.appearance"))
			u.settingsNav(c, "notifications", lucide.Bell, u.t("settings.notifications"))
			u.settingsNav(c, "behavior", lucide.SlidersHorizontal, u.t("settings.behavior"))
			u.settingsNav(c, "sync", lucide.Cloud, u.t("settings.sync"))
			u.settingsNav(c, "agent", lucide.Bot, u.t("settings.agent"))
			u.settingsNav(c, "shortcuts", lucide.Keyboard, u.t("settings.shortcuts"))
			u.settingsNav(c, "data", lucide.Database, u.t("settings.data"))
			u.settingsNav(c, "about", lucide.Info, u.t("settings.about"))
			ui.Spacer(c)
			ui.Divider(c)
			ui.Row(c).Gap(6).Padding(0, 8).Children(func() {
				ui.Column(c).Width(5).Height(5).Radius(3).Background(c.Theme().TextMuted.Alpha(0.5))
				ui.Text(c, "Mallowen "+appVersion()).FontSize(9.5).TextColor(c.Theme().TextMuted)
			})
		})
		ui.Scroll(c).Grow(1).AlignSelf(ui.Stretch).Scrollbars(u.scrollBarsOn()).ScrollbarStyle(u.scrollbarStyle(c)).HandleInput(u.scrollInput).Children(func() {
			ui.Column(c).Padding(26, 34, 36, 34).Gap(18).Children(func() {
				switch u.settingsSection {
				case "appearance":
					u.settingsAppearance(c)
				case "notifications":
					u.settingsNotifications(c)
				case "behavior":
					u.settingsBehavior(c)
				case "sync":
					u.settingsSync(c)
				case "agent":
					u.settingsAgent(c)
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
	row := ui.Row(c).AlignSelf(ui.Stretch).Height(32).Padding(0, 9).Gap(9).Radius(7)
	if active {
		row.Background(c.Theme().Surface)
	} else if row.Hovered() {
		row.Background(c.Theme().Surface.Alpha(0.62))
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
	row.OnClick(func() {
		u.settingsSection = section
		if section == "sync" {
			u.prepareSyncSection()
		}
	})
}

func (u *uiApp) settingsHeader(c *ui.Context, title string) {
	ui.Column(c).AlignSelf(ui.Stretch).Gap(7).Children(func() {
		ui.Text(c, title).FontSize(24).Bold()
		ui.Column(c).Width(28).Height(2).Radius(1).Background(c.Theme().Accent.Alpha(0.55))
	})
}

func (u *uiApp) settingsGroup(c *ui.Context, title string, body func()) {
	ui.Column(c).AlignSelf(ui.Stretch).Gap(6).Children(func() {
		ui.Text(c, title).FontSize(9.5).Bold().TextColor(c.Theme().TextMuted)
		card := ui.Column(c).AlignSelf(ui.Stretch).Background(c.Theme().Surface).Border(1, c.Theme().Border).Radius(10).Padding(0, 4)
		card.Children(body)
	})
}

func (u *uiApp) settingsRow(c *ui.Context, label, desc string, control func()) {
	row := ui.Row(c).AlignSelf(ui.Stretch).Padding(13, 8).Gap(24)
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
	u.settingsHeader(c, u.t("settings.general"))

	u.settingsGroup(c, u.t("settings.language_region"), func() {
		langIdx := 0
		if u.app.Language == i18n.EN {
			langIdx = 1
		}
		u.settingsRow(c, u.t("settings.language"), "", func() {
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
		u.settingsRow(c, u.t("settings.start_view"), "", func() {
			u.segmented(c, startLabels, &startIdx, func() {
				u.app.Settings.StartView = startOptions[startIdx]
				u.saveSettings()
			})
		})
		names := []string{u.t("settings.none")}
		ids := []string{""}
		for _, p := range u.app.Projects {
			if p.Name == "Inbox" || p.Name == "收件箱" || p.ArchivedAt != 0 {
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
		u.settingsRow(c, u.t("settings.show_count"), "", func() {
			if ui.Switch(c, &on).Changed() {
				u.app.Settings.ShowCounts = on
				u.saveSettings()
			}
		})
	})
}

func (u *uiApp) settingsAppearance(c *ui.Context) {
	s := u.app.Settings
	dark := s.Dark(c.Theme().Dark)
	palette := s.Palette
	if palette == "" {
		palette = apptheme.DefaultPalette
	}
	u.settingsHeader(c, u.t("settings.appearance"))
	u.settingsGroup(c, u.t("settings.palette_group"), func() {
		cards := ui.Row(c).Gap(10).Padding(8)
		cards.Children(func() {
			for _, name := range apptheme.PaletteNames() {
				u.paletteCard(c, name, palette, dark)
			}
		})
	})
	u.settingsGroup(c, u.t("settings.theme_group"), func() {
		themeOptions := []string{"system", "light", "dark"}
		themeLabels := []string{u.t("settings.system"), u.t("settings.light"), u.t("settings.dark")}
		themeIdx := indexOf(themeOptions, s.Theme)
		u.settingsRow(c, u.t("settings.appearance_mode"), "", func() {
			u.segmented(c, themeLabels, &themeIdx, func() {
				u.app.Settings.Theme = themeOptions[themeIdx]
				u.saveSettings()
			})
		})
		accents := []string{"jade", "indigo", "amber", "rose"}
		u.settingsRow(c, u.t("settings.accent"), "", func() {
			ui.Row(c).Gap(8).Children(func() {
				for _, name := range accents {
					color := apptheme.Accent(palette, name, dark)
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
		u.settingsRow(c, u.t("settings.density"), "", func() {
			u.segmented(c, densityLabels, &densityIdx, func() {
				u.app.Settings.Density = densityOptions[densityIdx]
				u.saveSettings()
			})
		})
		colors := s.ShowProjectColors
		u.settingsRow(c, u.t("settings.show_project_colors"), "", func() {
			if ui.Switch(c, &colors).Changed() {
				u.app.Settings.ShowProjectColors = colors
				u.saveSettings()
			}
		})
	})
}

func (u *uiApp) paletteCard(c *ui.Context, name, selected string, dark bool) {
	p := apptheme.ColorsFor(name, dark)
	accent := apptheme.Accent(name, u.app.Settings.Accent, dark)
	chosen := name == selected
	card := ui.Column(c).Grow(1).Gap(7).Padding(8).Radius(9).Background(c.Theme().Background).Border(1, c.Theme().Border).Cursor(ui.CursorPointer)
	if chosen {
		card.Border(2, c.Theme().Accent)
	} else if card.Hovered() {
		card.Background(c.Theme().SurfaceHover)
	}
	card.Children(func() {
		preview := ui.Row(c).AlignSelf(ui.Stretch).Height(42).Padding(5).Gap(4).Radius(6).Background(p.Background)
		preview.Children(func() {
			ui.Column(c).Width(13).Height(32).Radius(3).Background(p.SurfaceHover)
			body := ui.Column(c).Grow(1).Height(32).Padding(4).Gap(3).Radius(4).Background(p.Surface)
			body.Children(func() {
				ui.Column(c).Width(24).Height(3).Radius(2).Background(p.Text.Alpha(0.58))
				ui.Column(c).Width(17).Height(2).Radius(1).Background(p.TextMuted.Alpha(0.55))
				ui.Column(c).Width(18).Height(3).Radius(2).Background(accent)
			})
		})
		label := ui.Row(c).AlignSelf(ui.Stretch).Gap(4)
		label.Children(func() {
			ui.Text(c, u.t("settings.palette_"+name)).FontSize(10).Grow(1)
			if chosen {
				components.Icon(c, lucide.Check).Size(10, 10).TextColor(c.Theme().Accent)
			}
		})
	})
	card.OnClick(func() {
		u.app.Settings.Palette = name
		u.saveSettings()
	})
}

func (u *uiApp) settingsNotifications(c *ui.Context) {
	s := u.app.Settings
	u.settingsHeader(c, u.t("settings.notifications"))
	u.settingsGroup(c, u.t("settings.reminder_group"), func() {
		on := s.Notifications
		u.settingsRow(c, u.t("settings.enable_notifications"), "", func() {
			if ui.Switch(c, &on).Changed() {
				u.app.Settings.Notifications = on
				u.saveSettings()
			}
		})
		leadNames := make([]string, len(reminderLeadOptions))
		for i, v := range reminderLeadOptions {
			leadNames[i] = u.reminderLeadLabel(v)
		}
		selected := u.reminderLeadLabel(s.ReminderLead)
		u.settingsRow(c, u.t("settings.reminder_lead"), u.t("settings.reminder_lead_desc"), func() {
			if ui.Select(c, &selected, leadNames).Changed() {
				for i, name := range leadNames {
					if name == selected {
						u.app.Settings.ReminderLead = reminderLeadOptions[i]
						break
					}
				}
				u.saveSettings()
			}
		})
	})
	u.emailSettings(c)
	u.wxpusherSettings(c)
}

func (u *uiApp) settingsBehavior(c *ui.Context) {
	s := u.app.Settings
	u.settingsHeader(c, u.t("settings.behavior"))
	u.settingsGroup(c, u.t("settings.task_group"), func() {
		parseDates := s.ParseTitleDates
		u.settingsRow(c, u.t("settings.parse_title_dates"), u.t("settings.parse_title_dates_desc"), func() {
			if ui.Switch(c, &parseDates).Changed() {
				u.app.Settings.ParseTitleDates = parseDates
				u.saveSettings()
			}
		})
		priority := s.DefaultPriority
		u.settingsRow(c, u.t("settings.default_priority"), u.t("settings.default_priority_desc"), func() {
			values := priorityValues()
			names := make([]string, len(values))
			for i, p := range values {
				names[i] = u.priorityLabel(p)
			}
			selected := u.priorityLabel(priority)
			if ui.Select(c, &selected, names).Changed() {
				for i, name := range names {
					if name != selected {
						continue
					}
					u.app.Settings.DefaultPriority = values[i]
					u.saveSettings()
					break
				}
			}
		})
		on := s.ConfirmDelete
		u.settingsRow(c, u.t("settings.confirm_delete"), "", func() {
			if ui.Switch(c, &on).Changed() {
				u.app.Settings.ConfirmDelete = on
				u.saveSettings()
			}
		})
		show := s.ShowCompleted
		u.settingsRow(c, u.t("settings.show_completed"), "", func() {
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
		u.settingsRow(c, u.t("settings.sound"), "", func() {
			if ui.Switch(c, &sound).Changed() {
				u.app.Settings.Sound = sound
				if sound {
					u.preloadAppSounds()
				}
				u.saveSettings()
			}
		})
		if u.app.Settings.Sound {
			names := make([]string, len(completeSoundPresets))
			ids := make([]string, len(completeSoundPresets))
			for i, p := range completeSoundPresets {
				names[i] = u.t(p.LabelKey)
				ids[i] = p.ID
			}
			selected := u.t(completeSoundPreset(u.app.Settings.CompleteSound).LabelKey)
			u.settingsRow(c, u.t("settings.complete_sound"), u.t("settings.complete_sound_desc"), func() {
				if ui.Select(c, &selected, names).Changed() {
					for i, name := range names {
						if name == selected {
							u.app.Settings.CompleteSound = ids[i]
							break
						}
					}
					u.saveSettings()
					u.playSound(u.completeSoundPath())
				}
			})
		}
	})
}

func (u *uiApp) shortcutRow(c *ui.Context, action, label string) {
	if u.recordingShortcut == action {
		if !u.pollShortcut(c) {
			u.shortcutRecorder(c, action, label)
			ui.Divider(c)
			return
		}
	}
	row := ui.Row(c).AlignSelf(ui.Stretch).Padding(10, 8).Gap(12).Radius(8)
	row.Cursor(ui.CursorPointer).Label(label)
	if row.Hovered() {
		row.Background(c.Theme().SurfaceHover)
	}
	row.Children(func() {
		ui.Text(c, label).FontSize(12).TextColor(c.Theme().TextMuted).Grow(1)
		caps := shortcuts.Caps(u.app.Settings.Shortcuts[action])
		if len(caps) == 0 {
			ui.Text(c, u.t("settings.unbound")).FontSize(10).TextColor(c.Theme().TextMuted)
		} else {
			ui.Row(c).Gap(3).Children(func() {
				for _, cap := range caps {
					u.shortcutKeycap(c, cap)
				}
			})
		}
		if row.Hovered() {
			components.Icon(c, lucide.Pencil).Size(11, 11).TextColor(c.Theme().TextMuted)
		}
	})
	row.OnClick(func() { u.startShortcutRecording(action) })
	ui.Divider(c)
}

func (u *uiApp) startShortcutRecording(action string) {
	u.recordingShortcut = action
	u.shortcutPending = ""
}

func (u *uiApp) cancelShortcutRecording() {
	u.recordingShortcut = ""
	u.shortcutPending = ""
}

func (u *uiApp) shortcutRecorder(c *ui.Context, action, label string) {
	caps := shortcuts.Caps(u.shortcutPending)
	if len(caps) == 0 {
		caps = shortcutHeldCaps(c.Modifiers(), c.KeysDown())
	}
	row := ui.Row(c).AlignSelf(ui.Stretch).Padding(10, 8).Gap(12).Radius(8).
		Background(c.Theme().Accent.Alpha(0.07)).Border(1, c.Theme().Accent.Alpha(0.20))
	row.Children(func() {
		ui.Text(c, label).FontSize(12).Bold().Grow(1)
		if len(caps) > 0 {
			ui.Row(c).Gap(3).Children(func() {
				for _, cap := range caps {
					u.shortcutKeycap(c, cap)
				}
			})
		} else {
			box := ui.Row(c).Height(22).Padding(0, 8).Center().Radius(5).Border(1, c.Theme().Border)
			box.Children(func() {
				ui.Text(c, u.t("settings.press_keys")).FontSize(9.5).TextColor(c.Theme().TextMuted)
			})
		}
		ui.Row(c).Gap(6).Children(func() {
			if ui.Button(c, u.t("app.cancel")).Height(24).Clicked() {
				u.cancelShortcutRecording()
			}
			if ui.Button(c, u.t("app.done")).Height(24).Disabled(u.shortcutPending == "").Clicked() {
				u.applyShortcutBinding(action, u.shortcutPending)
			}
		})
	})
}

func (u *uiApp) shortcutKeycap(c *ui.Context, label string) ui.Element {
	key := ui.Row(c).Height(20).Padding(0, 6).Center().Radius(5).
		Background(c.Theme().Background).Border(1, c.Theme().Border)
	key.Children(func() {
		ui.Text(c, label).FontSize(10).TextColor(c.Theme().TextMuted)
	})
	return key
}

func shortcutHeldCaps(mods ui.Modifiers, keys []ui.Key) []string {
	var out []string
	if mods&ui.Ctrl != 0 {
		out = append(out, "⌃")
	}
	if mods&ui.Alt != 0 {
		out = append(out, "⌥")
	}
	if mods&ui.Shift != 0 {
		out = append(out, "⇧")
	}
	if mods&ui.Cmd != 0 {
		out = append(out, "⌘")
	}
	for i := len(keys) - 1; i >= 0; i-- {
		if keys[i] == ui.KeyEscape {
			continue
		}
		if binding := shortcuts.From(mods, keys[i]); binding != "" {
			if caps := shortcuts.Caps(binding); len(caps) > 0 {
				out = append(out, caps[len(caps)-1])
				break
			}
		}
	}
	return out
}

// pollShortcut records the keys held while recording, kept as a pending
// binding until the user confirms it. It reports whether recording ended.
func (u *uiApp) pollShortcut(c *ui.Context) bool {
	if c.KeyDown(ui.KeyEscape) {
		u.cancelShortcutRecording()
		return true
	}
	mods := c.Modifiers()
	keys := c.KeysDown()
	for i := len(keys) - 1; i >= 0; i-- {
		if keys[i] == ui.KeyEscape {
			u.cancelShortcutRecording()
			return true
		}
		if mods&(ui.Cmd|ui.Ctrl|ui.Alt) == 0 {
			continue
		}
		if binding := shortcuts.From(mods, keys[i]); binding != "" {
			u.shortcutPending = binding
		}
	}
	return false
}

func (u *uiApp) applyShortcutBinding(action, binding string) {
	if binding == "" {
		return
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
	u.cancelShortcutRecording()
	u.saveSettings()
	u.installAppMenu()
}

func (u *uiApp) settingsShortcuts(c *ui.Context) {
	u.settingsHeader(c, u.t("settings.shortcuts"))
	card := ui.Column(c).AlignSelf(ui.Stretch).Background(c.Theme().Surface).Border(1, c.Theme().Border).Radius(10).Padding(0, 4)
	card.Children(func() {
		actions := []struct{ action, label string }{
			{"undo", u.t("settings.shortcut_undo")},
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
	ui.Row(c).AlignSelf(ui.Stretch).Children(func() {
		ui.Spacer(c)
		if ui.Button(c, u.t("settings.shortcut_reset")).Clicked() {
			s := u.app.Settings
			s.Shortcuts = shortcuts.Defaults()
			u.app.Settings = s
			u.cancelShortcutRecording()
			u.saveSettings()
			u.installAppMenu()
		}
	})
}

func (u *uiApp) settingsData(c *ui.Context) {
	u.settingsHeader(c, u.t("settings.data"))
	dir, _ := mygo.App.Path(mygo.PathUserData)
	u.settingsGroup(c, u.t("settings.storage_group"), func() {
		u.settingsRow(c, u.t("settings.database"), dir, func() {
			if ui.Button(c, u.t("settings.show_in_finder")).Clicked() {
				mygo.Shell.ShowItemInFolder(dir)
			}
		})
		u.settingsRow(c, u.t("settings.attachments"), "", func() {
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
		u.settingsRow(c, u.t("settings.import"), u.t("settings.import_desc"), func() {
			if ui.Button(c, u.t("settings.import_json")).Clicked() {
				u.importData()
			}
		})
		u.settingsRow(c, u.t("settings.backup"), u.t("settings.backup_desc"), func() {
			ui.Row(c).Gap(6).Children(func() {
				if ui.Button(c, u.t("settings.backup_now")).Clicked() {
					u.backupData()
				}
				if ui.Button(c, u.t("settings.restore_backup")).Clicked() {
					u.restoreData()
				}
			})
		})
	})
	if s := u.statusText(); s != "" {
		ui.Text(c, s).FontSize(10.5).TextColor(c.Theme().TextMuted)
	}
}

func (u *uiApp) settingsAbout(c *ui.Context) {
	u.settingsHeader(c, u.t("settings.about"))
	ui.Column(c).AlignSelf(ui.Stretch).Padding(18).Gap(8).Radius(12).Background(c.Theme().Surface).Border(1, c.Theme().Border).Children(func() {
		u.appIconView(c, 46)
		ui.Text(c, "Mallowen").FontSize(16).Bold()
		ui.Text(c, u.t("settings.about_body")).FontSize(11).TextColor(c.Theme().TextMuted)
		ui.Row(c).Gap(6).Children(func() {
			for _, tag := range []string{appVersion(), "macOS 13+", "MITNC-1.0"} {
				ui.Text(c, tag).FontSize(9.5).TextColor(c.Theme().TextMuted).Padding(3, 7).Radius(5).Background(c.Theme().SurfaceHover)
			}
		})
	})
	u.settingsGroup(c, u.t("settings.support_group"), func() {
		updateDesc := u.t("settings.check_updates_desc")
		if u.updateVersion != "" {
			updateDesc = u.tf("settings.update_available", u.updateVersion)
		}
		u.settingsRow(c, u.t("settings.check_updates"), updateDesc, func() {
			if ui.Button(c, u.t("settings.check")).Clicked() {
				checkForUpdates()
			}
		})
		auto := u.app.Settings.AutoCheckUpdates
		u.settingsRow(c, u.t("settings.auto_check_updates"), u.t("settings.auto_check_updates_desc"), func() {
			if ui.Switch(c, &auto).Changed() {
				u.app.Settings.AutoCheckUpdates = auto
				u.saveSettings()
				u.scheduleUpdateCheck(updateCheckDelay)
			}
		})
		u.settingsRow(c, u.t("settings.feedback"), u.t("settings.feedback_desc"), func() {
			if ui.Button(c, u.t("settings.open_github")).Clicked() {
				c.OpenURL(feedbackIssueURL)
			}
		})
	})
}
func (u *uiApp) saveDialog(title, defaultName string, filters []mygo.FileFilter) string {
	parent := u.settingsWin
	if parent == nil {
		parent = u.win
	}
	path, err := mygo.Dialog.Save(mygo.SaveDialogOptions{
		Parent:      parent,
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
	if u.settingsWin != nil {
		u.settingsWin.Invalidate()
	}
}

func (u *uiApp) openDialog(title string, filters []mygo.FileFilter) string {
	paths, err := mygo.Dialog.Open(mygo.OpenDialogOptions{
		Parent:  u.settingsWin,
		Title:   title,
		Filters: filters,
	})
	if err != nil {
		u.fail(err)
		return ""
	}
	if len(paths) == 0 {
		return ""
	}
	return paths[0]
}

func (u *uiApp) confirmReplace(title, body, action string) bool {
	result, err := mygo.Dialog.Message(mygo.MessageOptions{
		Parent:             u.settingsWin,
		Type:               mygo.MessageWarning,
		Title:              title,
		Message:            body,
		Buttons:            []string{u.t("app.cancel"), action},
		DefaultButton:      0,
		CancelButton:       0,
		DestructiveButtons: []int{1},
	})
	if err != nil {
		u.fail(err)
		return false
	}
	return result.Button == 1
}

func (u *uiApp) importData() {
	path := u.openDialog(u.t("settings.import"), []mygo.FileFilter{{
		Name:       "JSON",
		Extensions: []string{"json"},
	}})
	if path == "" {
		return
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		u.fail(err)
		return
	}
	if !u.confirmReplace(u.t("settings.import_confirm_title"), u.t("settings.import_confirm_body"), u.t("settings.import_action")) {
		return
	}
	ctx := context.Background()
	snapshot, err := u.app.ExportJSON(ctx)
	if err != nil {
		u.fail(err)
		return
	}
	backup := path + ".before-import-" + time.Now().Format("20060102-1504") + ".json"
	if err := os.WriteFile(backup, snapshot, 0o644); err != nil {
		u.fail(err)
		return
	}
	if err := u.app.ImportJSON(ctx, raw); err != nil {
		u.fail(err)
		return
	}
	u.afterDataChange()
}

func (u *uiApp) restoreData() {
	path := u.openDialog(u.t("settings.restore"), []mygo.FileFilter{{
		Name:       u.t("settings.backup_file"),
		Extensions: []string{"zip", "db"},
	}})
	if path == "" {
		return
	}
	if !u.confirmReplace(u.t("settings.restore_confirm_title"), u.t("settings.restore_confirm_body"), u.t("settings.restore_action")) {
		return
	}
	backup := path + ".before-restore-" + time.Now().Format("20060102-1504") + ".zip"
	if err := u.app.BackupArchive(context.Background(), backup); err != nil {
		u.fail(err)
		return
	}
	if err := u.app.RestoreArchive(context.Background(), path); err != nil {
		u.fail(err)
		return
	}
	u.afterDataChange()
}

func (u *uiApp) afterDataChange() {
	u.draftFor = ""
	u.docFor = ""
	u.search = ""
	u.app.SearchQuery = ""
	u.commentFollow = false
	u.cancelCommentEdit()
	u.bitsMu.Lock()
	u.bits = map[string]*ui.Bitmap{}
	u.bitsMu.Unlock()
	u.clipPreviews = nil
	u.tagColorDrafts = nil
	u.projectColorDrafts = nil
	u.detachSyncAfterDataChange()
	u.loadActivity()
	if u.win != nil {
		u.win.Invalidate()
	}
	if u.settingsWin != nil {
		u.settingsWin.Invalidate()
	}
}

func (u *uiApp) backupData() {
	name := "mallowen-backup-" + time.Now().Format("20060102-1504") + ".zip"
	path := u.saveDialog(u.t("settings.backup"), name, []mygo.FileFilter{{
		Name:       u.t("settings.backup_file"),
		Extensions: []string{"zip"},
	}})
	if path == "" {
		return
	}
	if err := u.app.BackupArchive(context.Background(), path); err != nil {
		u.fail(err)
		return
	}
	u.app.Status = "status.backup_created"
	if u.settingsWin != nil {
		u.settingsWin.Invalidate()
	}
}
