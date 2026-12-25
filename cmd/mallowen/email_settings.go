package main

import (
	"context"
	"errors"
	"strings"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/oneo-me/onevra/source/components"

	protocol "github.com/arkurl/mallowen-protocol"

	"github.com/arkurl/Mallowen/internal/syncer"
)

func (u *uiApp) invalidateSettings() {
	if u.settingsWin != nil {
		u.settingsWin.Invalidate()
	}
}

func (u *uiApp) emailClient() (*syncer.Client, error) {
	url := strings.TrimSpace(u.app.Settings.SyncURL)
	if url == "" || u.syncToken == "" {
		return nil, errors.New("sync is not configured")
	}
	return u.newSyncClient(url, u.syncToken)
}

func (u *uiApp) emailErrorText(err error) string {
	var api *syncer.APIError
	if errors.As(err, &api) {
		switch api.Code {
		case "email_not_configured":
			return u.t("settings.email_err_configured")
		case "email_not_verified":
			return u.t("settings.email_err_not_verified")
		case "email_unavailable":
			return u.t("settings.email_err_unavailable")
		case "invalid_code":
			return u.t("settings.email_err_invalid_code")
		case "code_expired":
			return u.t("settings.email_err_code_expired")
		case "already_verified":
			return u.t("settings.email_err_already_verified")
		case "rate_limited":
			return u.t("settings.email_err_rate_limited")
		case "stale_schedule":
			return u.t("settings.email_err_stale")
		}
	}
	return u.errorText(err)
}

func isEmailUnsupported(err error) bool {
	var api *syncer.APIError
	if !errors.As(err, &api) {
		return false
	}
	return api.StatusCode == 404 || api.StatusCode == 405
}

func (u *uiApp) applyEmailConfig(cfg protocol.EmailConfig, syncDraft bool) {
	u.emailLoaded = true
	u.emailEnabled = cfg.Enabled
	u.emailVerified = cfg.Verified
	u.emailServerReady = cfg.ServerReady
	u.emailFrom = cfg.From
	u.emailContentMode = cfg.ContentMode
	if u.emailContentMode == "" {
		u.emailContentMode = protocol.EmailContentGeneric
	}
	if syncDraft {
		u.emailRecipient = cfg.Recipient
		u.emailSavedRecipient = cfg.Recipient
		u.emailVerifySent = false
		u.emailCode = ""
	}
}

func (u *uiApp) loadEmailConfig() {
	if u.emailLoading || !u.syncConfigured() {
		return
	}
	u.emailLoading = true
	u.emailError = ""
	u.invalidateSettings()
	u.pairingGo(func() {
		ctx := context.Background()
		client, err := u.emailClient()
		var cfg protocol.EmailConfig
		pending, next := 0, int64(0)
		if err == nil {
			cfg, err = client.EmailConfig(ctx)
		}
		if err == nil && cfg.ServerReady {
			if list, lerr := client.EmailReminders(ctx); lerr == nil {
				pending = len(list.Reminders)
				next = list.NextFireAt
			}
		}
		u.updateUI(func() {
			u.emailLoading = false
			if err != nil {
				if isEmailUnsupported(err) {
					u.emailError = u.t("settings.email_unsupported")
				} else {
					u.emailError = u.emailErrorText(err)
				}
			} else {
				u.applyEmailConfig(cfg, true)
				u.emailPending = pending
				u.emailNext = next
			}
			u.invalidateSettings()
		})
	})
}

func (u *uiApp) saveEmailConfig() {
	if u.emailSaving {
		return
	}
	enabled := u.emailEnabled
	recipient := strings.TrimSpace(u.emailRecipient)
	mode := u.emailContentMode
	if enabled && recipient == "" {
		u.emailError = u.t("settings.email_err_configured")
		u.invalidateSettings()
		return
	}
	oldRecipient := u.emailSavedRecipient
	u.emailSaving = true
	u.emailError = ""
	u.emailNotice = ""
	u.invalidateSettings()
	u.pairingGo(func() {
		ctx := context.Background()
		client, err := u.emailClient()
		var cfg protocol.EmailConfig
		if err == nil {
			cfg, err = client.PutEmailConfig(ctx, protocol.EmailConfigUpdate{
				Enabled: enabled, Recipient: recipient, ContentMode: mode,
			})
		}
		u.updateUI(func() {
			u.emailSaving = false
			if err != nil {
				u.emailError = u.emailErrorText(err)
			} else {
				u.applyEmailConfig(cfg, false)
				u.emailRecipient = cfg.Recipient
				if !strings.EqualFold(oldRecipient, cfg.Recipient) {
					u.emailVerifySent = false
					u.emailCode = ""
					u.emailPending = 0
					u.emailNext = 0
				}
				if cfg.Enabled && cfg.Verified {
					u.syncEmailReminders()
				}
			}
			u.invalidateSettings()
		})
	})
}

func (u *uiApp) sendEmailVerify() {
	if u.emailSendingCode {
		return
	}
	enabled := u.emailEnabled
	recipient := strings.TrimSpace(u.emailRecipient)
	mode := u.emailContentMode
	if recipient == "" {
		u.emailError = u.t("settings.email_err_configured")
		u.invalidateSettings()
		return
	}
	u.emailSendingCode = true
	u.emailError = ""
	u.emailNotice = ""
	u.invalidateSettings()
	u.pairingGo(func() {
		ctx := context.Background()
		client, err := u.emailClient()
		var cfg protocol.EmailConfig
		if err == nil {
			cfg, err = client.PutEmailConfig(ctx, protocol.EmailConfigUpdate{
				Enabled: enabled, Recipient: recipient, ContentMode: mode,
			})
		}
		if err == nil {
			_, err = client.EmailVerify(ctx)
		}
		u.updateUI(func() {
			u.emailSendingCode = false
			if err != nil {
				u.emailError = u.emailErrorText(err)
			} else {
				u.applyEmailConfig(cfg, false)
				u.emailRecipient = cfg.Recipient
				u.emailVerifySent = true
				u.emailCode = ""
				u.emailNotice = u.tf("settings.email_code_sent", cfg.Recipient)
			}
			u.invalidateSettings()
		})
	})
}

func (u *uiApp) confirmEmailVerify() {
	if u.emailSendingCode {
		return
	}
	code := strings.TrimSpace(u.emailCode)
	if len(code) != 6 {
		u.emailError = u.t("settings.email_err_invalid_code")
		u.invalidateSettings()
		return
	}
	u.emailSendingCode = true
	u.emailError = ""
	u.emailNotice = ""
	u.invalidateSettings()
	u.pairingGo(func() {
		ctx := context.Background()
		client, err := u.emailClient()
		var cfg protocol.EmailConfig
		if err == nil {
			cfg, err = client.EmailVerifyConfirm(ctx, code)
		}
		u.updateUI(func() {
			u.emailSendingCode = false
			if err != nil {
				u.emailError = u.emailErrorText(err)
			} else {
				u.applyEmailConfig(cfg, false)
				u.emailVerifySent = false
				u.emailCode = ""
				u.emailNotice = u.t("settings.email_verified_notice")
				u.syncEmailReminders()
			}
			u.invalidateSettings()
		})
	})
}

func (u *uiApp) testEmail() {
	if u.emailTesting {
		return
	}
	u.emailTesting = true
	u.emailError = ""
	u.emailNotice = ""
	u.invalidateSettings()
	u.pairingGo(func() {
		ctx := context.Background()
		client, err := u.emailClient()
		if err == nil {
			err = client.EmailTest(ctx)
		}
		u.updateUI(func() {
			u.emailTesting = false
			if err != nil {
				u.emailError = u.emailErrorText(err)
			} else {
				u.emailNotice = u.tf("settings.email_test_sent", u.emailRecipient)
			}
			u.invalidateSettings()
		})
	})
}

// syncEmailReminders pushes the current future reminders to the relay. It
// runs after a normal sync, so the cursor and local rows are current.
func (u *uiApp) syncEmailReminders() {
	if !u.syncConfigured() {
		return
	}
	if u.emailSyncing {
		u.emailSyncQueued = true
		return
	}
	u.emailSyncing = true
	u.pairingGo(func() {
		ctx := context.Background()
		client, err := u.emailClient()
		var result protocol.EmailScheduleResult
		if err == nil {
			result, err = u.app.SyncEmailReminders(ctx, client)
		}
		var api *syncer.APIError
		stale := errors.As(err, &api) && api.Code == "stale_schedule"
		unsupported := isEmailUnsupported(err)
		u.updateUI(func() {
			u.emailSyncing = false
			if err == nil {
				u.emailPending = result.Scheduled
				u.emailNext = result.NextFireAt
				if u.emailError != "" {
					u.emailError = ""
				}
			} else if !unsupported && !stale {
				u.emailError = u.emailErrorText(err)
			}
			if stale {
				u.scheduleSync()
			}
			if u.emailSyncQueued {
				u.emailSyncQueued = false
				u.syncEmailReminders()
			}
			u.invalidateSettings()
		})
	})
}

func (u *uiApp) emailSettings(c *ui.Context) {
	if !u.syncConfigured() {
		u.settingsGroup(c, u.t("settings.email"), func() {
			u.settingsRow(c, u.t("settings.email"), u.t("settings.email_requires_sync"), func() {})
		})
		return
	}
	if !u.emailLoaded && !u.emailLoading && u.win != nil {
		u.loadEmailConfig()
	}
	u.settingsGroup(c, u.t("settings.email"), func() {
		if u.emailLoading && !u.emailLoaded {
			row := ui.Row(c).AlignSelf(ui.Stretch).Padding(13, 10).Gap(7).AlignItems(ui.Center)
			row.Children(func() {
				components.Spinner(c, components.SpinnerRing).Size(12, 12)
				ui.Text(c, u.t("settings.email_loading")).FontSize(10.5).TextColor(c.Theme().TextMuted)
			})
			return
		}
		if u.emailError != "" && !u.emailLoaded {
			u.settingsRow(c, u.t("settings.email"), u.emailError, func() {
				if ui.Button(c, u.t("settings.email_retry")).Clicked() {
					u.loadEmailConfig()
				}
			})
			return
		}

		enableDesc := u.t("settings.email_enable_desc")
		if !u.emailServerReady {
			enableDesc = u.t("settings.email_server_unavailable")
		}
		u.settingsRow(c, u.t("settings.email_enable"), enableDesc, func() {
			on := u.emailEnabled
			sw := ui.Switch(c, &on)
			if !u.emailServerReady || u.emailSaving {
				sw = sw.Disabled(true)
			}
			if sw.Changed() {
				u.emailEnabled = on
				u.saveEmailConfig()
			}
		})

		u.settingsRow(c, u.t("settings.email_recipient"), u.t("settings.email_recipient_desc"), func() {
			ui.Row(c).Gap(6).AlignItems(ui.Center).Children(func() {
				in := ui.TextInput(c, &u.emailRecipient).Width(230).Height(28).
					Label(u.t("settings.email_recipient")).Placeholder("you@example.com")
				if u.emailSaving {
					in = in.Disabled(true)
				}
				in.OnSubmit(u.saveEmailConfig)
				if ui.Button(c, u.t("settings.email_save")).Disabled(u.emailSaving).Clicked() {
					u.saveEmailConfig()
				}
			})
		})

		statusDesc := u.t("settings.email_unverified_desc")
		if u.emailVerified {
			statusDesc = u.t("settings.email_verified_desc")
		}
		if u.emailFrom != "" {
			statusDesc = u.tf("settings.email_from", u.emailFrom) + " · " + statusDesc
		}
		u.settingsRow(c, u.t("settings.email_status"), statusDesc, func() {
			if u.emailVerified {
				ui.Row(c).Gap(5).AlignItems(ui.Center).Children(func() {
					ui.Column(c).Width(6).Height(6).Radius(3).Background(c.Theme().Accent)
					ui.Text(c, u.t("settings.email_verified")).FontSize(10.5).TextColor(c.Theme().Accent)
				})
				return
			}
			if ui.Button(c, u.t("settings.email_send_code")).
				Disabled(u.emailSendingCode || u.emailSaving || !u.emailServerReady || strings.TrimSpace(u.emailRecipient) == "").
				Clicked() {
				u.sendEmailVerify()
			}
		})

		if !u.emailVerified && u.emailVerifySent {
			u.settingsRow(c, u.t("settings.email_code"), u.t("settings.email_code_desc"), func() {
				ui.Row(c).Gap(6).AlignItems(ui.Center).Children(func() {
					in := ui.TextInput(c, &u.emailCode).Width(110).Height(28).
						Label(u.t("settings.email_code")).Placeholder("123456")
					if u.emailSendingCode {
						in = in.Disabled(true)
					}
					in.OnSubmit(u.confirmEmailVerify)
					if ui.PrimaryButton(c, u.t("settings.email_verify")).
						Disabled(u.emailSendingCode || strings.TrimSpace(u.emailCode) == "").
						Clicked() {
						u.confirmEmailVerify()
					}
				})
			})
		}

		genericLabel := u.t("settings.email_mode_generic")
		fullLabel := u.t("settings.email_mode_full")
		selected := genericLabel
		if u.emailContentMode == protocol.EmailContentFull {
			selected = fullLabel
		}
		u.settingsRow(c, u.t("settings.email_content"), u.t("settings.email_content_desc"), func() {
			sel := ui.Select(c, &selected, []string{genericLabel, fullLabel}).Width(230)
			if u.emailSaving {
				sel = sel.Disabled(true)
			}
			if sel.Changed() {
				mode := protocol.EmailContentGeneric
				if selected == fullLabel {
					mode = protocol.EmailContentFull
				}
				if mode != u.emailContentMode {
					u.emailContentMode = mode
					u.saveEmailConfig()
				}
			}
		})

		pendingDesc := u.t("settings.email_no_pending")
		if u.emailPending > 0 {
			pendingDesc = u.tf("settings.email_pending", u.emailPending)
		}
		if u.emailNext > 0 {
			pendingDesc += " · " + u.tf("settings.email_next", u.dueLabel(time.UnixMicro(u.emailNext)))
		}
		u.settingsRow(c, u.t("settings.email_test_title"), pendingDesc, func() {
			if ui.Button(c, u.t("settings.email_send_test")).
				Disabled(u.emailTesting || !u.emailEnabled || !u.emailVerified || !u.emailServerReady).
				Clicked() {
				u.testEmail()
			}
		})

		if u.emailError != "" {
			ui.Text(c, u.emailError).FontSize(10.5).TextColor(c.Theme().Danger).Padding(13, 4, 13, 8)
		}
		if u.emailNotice != "" {
			ui.Text(c, u.emailNotice).FontSize(10.5).TextColor(c.Theme().Accent).Padding(13, 4, 13, 8)
		}
	})
}
