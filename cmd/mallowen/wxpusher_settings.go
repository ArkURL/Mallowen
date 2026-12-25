package main

import (
	"context"
	"errors"
	"strings"

	"github.com/egoist/mygo/ui"
	"github.com/oneo-me/onevra/source/components"

	protocol "github.com/arkurl/mallowen-protocol"

	"github.com/arkurl/Mallowen/internal/syncer"
)

func (u *uiApp) wxPusherErrorText(err error) string {
	var api *syncer.APIError
	if errors.As(err, &api) {
		switch api.Code {
		case "wxpusher_not_configured":
			return u.t("settings.wxpusher_err_configured")
		case "wxpusher_disabled":
			return u.t("settings.wxpusher_err_disabled")
		case "wxpusher_unavailable":
			return u.t("settings.wxpusher_err_unavailable")
		case "rate_limited":
			return u.t("settings.wxpusher_err_rate_limited")
		}
	}
	return u.errorText(err)
}

func isWxPusherUnsupported(err error) bool {
	var api *syncer.APIError
	if !errors.As(err, &api) {
		return false
	}
	return api.StatusCode == 404 || api.StatusCode == 405
}

func (u *uiApp) applyWxPusherConfig(cfg protocol.WxPusherConfig) {
	u.wxLoaded = true
	u.wxEnabled = cfg.Enabled
	u.wxServerReady = cfg.ServerReady
	u.wxSPTConfigured = cfg.SPTConfigured
	u.wxSPTHint = cfg.SPTHint
	u.wxContentMode = cfg.ContentMode
	if u.wxContentMode == "" {
		u.wxContentMode = protocol.EmailContentGeneric
	}
}

func (u *uiApp) loadWxPusherConfig() {
	if u.wxLoading || !u.syncConfigured() {
		return
	}
	u.wxLoading = true
	u.wxError = ""
	u.invalidateSettings()
	u.pairingGo(func() {
		ctx := context.Background()
		client, err := u.emailClient()
		var cfg protocol.WxPusherConfig
		if err == nil {
			cfg, err = client.WxPusherConfig(ctx)
		}
		u.updateUI(func() {
			u.wxLoading = false
			if err != nil {
				if isWxPusherUnsupported(err) {
					u.wxError = u.t("settings.wxpusher_unsupported")
				} else {
					u.wxError = u.wxPusherErrorText(err)
				}
			} else {
				u.applyWxPusherConfig(cfg)
			}
			u.invalidateSettings()
		})
	})
}

func (u *uiApp) saveWxPusherConfig() {
	if u.wxSaving {
		return
	}
	enabled := u.wxEnabled
	spt := strings.TrimSpace(u.wxSPT)
	mode := u.wxContentMode
	if enabled && !u.wxSPTConfigured && spt == "" {
		u.wxError = u.t("settings.wxpusher_err_configured")
		u.invalidateSettings()
		return
	}
	u.wxSaving = true
	u.wxError = ""
	u.wxNotice = ""
	u.invalidateSettings()
	u.pairingGo(func() {
		ctx := context.Background()
		client, err := u.emailClient()
		var cfg protocol.WxPusherConfig
		if err == nil {
			cfg, err = client.PutWxPusherConfig(ctx, protocol.WxPusherConfigUpdate{
				Enabled: enabled, SPT: spt, ContentMode: mode,
			})
		}
		u.updateUI(func() {
			u.wxSaving = false
			if err != nil {
				u.wxError = u.wxPusherErrorText(err)
			} else {
				u.applyWxPusherConfig(cfg)
				u.wxSPT = ""
				if cfg.Enabled && cfg.SPTConfigured {
					u.syncEmailReminders()
				}
			}
			u.invalidateSettings()
		})
	})
}

func (u *uiApp) testWxPusher() {
	if u.wxTesting {
		return
	}
	u.wxTesting = true
	u.wxError = ""
	u.wxNotice = ""
	u.invalidateSettings()
	u.pairingGo(func() {
		ctx := context.Background()
		client, err := u.emailClient()
		if err == nil {
			err = client.WxPusherTest(ctx)
		}
		u.updateUI(func() {
			u.wxTesting = false
			if err != nil {
				u.wxError = u.wxPusherErrorText(err)
			} else {
				u.wxNotice = u.t("settings.wxpusher_test_sent")
			}
			u.invalidateSettings()
		})
	})
}

func (u *uiApp) wxpusherSettings(c *ui.Context) {
	if !u.syncConfigured() {
		u.settingsGroup(c, u.t("settings.wxpusher"), func() {
			u.settingsRow(c, u.t("settings.wxpusher"), u.t("settings.wxpusher_requires_sync"), func() {})
		})
		return
	}
	if !u.wxLoaded && !u.wxLoading && u.win != nil {
		u.loadWxPusherConfig()
	}
	u.settingsGroup(c, u.t("settings.wxpusher"), func() {
		if u.wxLoading && !u.wxLoaded {
			row := ui.Row(c).AlignSelf(ui.Stretch).Padding(13, 10).Gap(7).AlignItems(ui.Center)
			row.Children(func() {
				components.Spinner(c, components.SpinnerRing).Size(12, 12)
				ui.Text(c, u.t("settings.wxpusher_loading")).FontSize(10.5).TextColor(c.Theme().TextMuted)
			})
			return
		}
		if u.wxError != "" && !u.wxLoaded {
			u.settingsRow(c, u.t("settings.wxpusher"), u.wxError, func() {
				if ui.Button(c, u.t("settings.wxpusher_retry")).Clicked() {
					u.loadWxPusherConfig()
				}
			})
			return
		}

		enableDesc := u.t("settings.wxpusher_enable_desc")
		if !u.wxServerReady {
			enableDesc = u.t("settings.wxpusher_server_unavailable")
		}
		u.settingsRow(c, u.t("settings.wxpusher_enable"), enableDesc, func() {
			on := u.wxEnabled
			sw := ui.Switch(c, &on)
			if !u.wxServerReady || u.wxSaving {
				sw = sw.Disabled(true)
			}
			if sw.Changed() {
				u.wxEnabled = on
				u.saveWxPusherConfig()
			}
		})

		sptDesc := u.t("settings.wxpusher_spt_desc")
		if u.wxSPTConfigured && u.wxSPTHint != "" {
			sptDesc = u.tf("settings.wxpusher_spt_configured", u.wxSPTHint)
		}
		u.settingsRow(c, u.t("settings.wxpusher_spt"), sptDesc, func() {
			ui.Row(c).Gap(6).AlignItems(ui.Center).Children(func() {
				in := ui.TextInput(c, &u.wxSPT).Password().Width(230).Height(28).
					Label(u.t("settings.wxpusher_spt")).Placeholder("SPT_...")
				if u.wxSaving {
					in = in.Disabled(true)
				}
				in.OnSubmit(u.saveWxPusherConfig)
				if ui.Button(c, u.t("settings.wxpusher_save")).Disabled(u.wxSaving).Clicked() {
					u.saveWxPusherConfig()
				}
			})
		})

		genericLabel := u.t("settings.wxpusher_mode_generic")
		fullLabel := u.t("settings.wxpusher_mode_full")
		selected := genericLabel
		if u.wxContentMode == protocol.EmailContentFull {
			selected = fullLabel
		}
		u.settingsRow(c, u.t("settings.wxpusher_content"), u.t("settings.wxpusher_content_desc"), func() {
			sel := ui.Select(c, &selected, []string{genericLabel, fullLabel}).Width(230)
			if u.wxSaving {
				sel = sel.Disabled(true)
			}
			if sel.Changed() {
				mode := protocol.EmailContentGeneric
				if selected == fullLabel {
					mode = protocol.EmailContentFull
				}
				if mode != u.wxContentMode {
					u.wxContentMode = mode
					u.saveWxPusherConfig()
				}
			}
		})

		u.settingsRow(c, u.t("settings.wxpusher_test_title"), "", func() {
			if ui.Button(c, u.t("settings.wxpusher_send_test")).
				Disabled(u.wxTesting || !u.wxEnabled || !u.wxSPTConfigured || !u.wxServerReady).
				Clicked() {
				u.testWxPusher()
			}
		})

		if u.wxError != "" {
			ui.Text(c, u.wxError).FontSize(10.5).TextColor(c.Theme().Danger).Padding(13, 4, 13, 8)
		}
		if u.wxNotice != "" {
			ui.Text(c, u.wxNotice).FontSize(10.5).TextColor(c.Theme().Accent).Padding(13, 4, 13, 8)
		}
	})
}
