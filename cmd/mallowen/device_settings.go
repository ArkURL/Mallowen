//go:build darwin || windows || linux

package main

import (
	"context"
	"strings"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/oneo-me/onevra/source/components"

	"github.com/arkurl/Mallowen/internal/syncer"
)

type pairedDevice struct {
	ID         string
	Name       string
	Platform   string
	LastSeenAt int64
	RevokedAt  int64
	Current    bool
}

func (u *uiApp) loadDevices() {
	if u.devicesBusy || !u.syncConfigured() {
		return
	}
	client, err := syncer.NewClient(strings.TrimSpace(u.app.Settings.SyncURL), u.syncToken)
	if err != nil {
		u.devicesError = u.errorText(err)
		return
	}
	u.devicesBusy = true
	u.devicesError = ""
	u.pairingGo(func() {
		list, err := client.Devices(context.Background())
		u.updateUI(func() {
			u.devicesBusy = false
			if err != nil {
				u.devicesError = u.errorText(err)
				return
			}
			u.devices = make([]pairedDevice, 0, len(list.Devices))
			for _, d := range list.Devices {
				u.devices = append(u.devices, pairedDevice{
					ID: d.ID, Name: d.Name, Platform: d.Platform,
					LastSeenAt: d.LastSeenAt, RevokedAt: d.RevokedAt,
					Current: d.Current,
				})
			}
			u.devicesLoaded = true
		})
	})
}

func (u *uiApp) revokeDevice(device pairedDevice) {
	if u.devicesBusy {
		return
	}
	if !u.confirmReplace(
		u.t("settings.devices_revoke_title"),
		u.tf("settings.devices_revoke_body", device.Name),
		u.t("settings.devices_revoke_action"),
	) {
		return
	}
	client, err := syncer.NewClient(strings.TrimSpace(u.app.Settings.SyncURL), u.syncToken)
	if err != nil {
		u.devicesError = u.errorText(err)
		return
	}
	id := device.ID
	current := device.Current
	u.devicesBusy = true
	u.devicesError = ""
	u.pairingGo(func() {
		ctx := context.Background()
		err := client.RevokeDevice(ctx, id)
		rotated := false
		if err == nil && !current {
			rotated, err = u.rotateWorkspaceKey(ctx, client)
		}
		u.updateUI(func() {
			u.devicesBusy = false
			if err != nil {
				u.devicesError = u.errorText(err)
			}
			if rotated {
				u.app.ResetBlobCache()
			}
			u.loadDevices()
			if rotated {
				u.syncNow()
			}
		})
	})
}

func (u *uiApp) startRenameDevice(device pairedDevice) {
	if u.devicesBusy {
		return
	}
	u.deviceEditing = device.ID
	u.deviceDraft = device.Name
	u.devicesError = ""
}

func (u *uiApp) cancelRenameDevice() {
	u.deviceEditing = ""
	u.deviceDraft = ""
}

func (u *uiApp) saveDeviceName(device pairedDevice) {
	if u.devicesBusy {
		return
	}
	name := strings.TrimSpace(u.deviceDraft)
	if name == "" {
		u.devicesError = u.t("settings.devices_name_empty")
		return
	}
	client, err := syncer.NewClient(strings.TrimSpace(u.app.Settings.SyncURL), u.syncToken)
	if err != nil {
		u.devicesError = u.errorText(err)
		return
	}
	id := device.ID
	u.devicesBusy = true
	u.devicesError = ""
	u.pairingGo(func() {
		err := client.RenameDevice(context.Background(), id, name)
		u.updateUI(func() {
			u.devicesBusy = false
			if err != nil {
				u.devicesError = u.errorText(err)
				return
			}
			u.cancelRenameDevice()
			u.loadDevices()
		})
	})
}

func (u *uiApp) deviceSeen(at int64) string {
	if at == 0 {
		return u.t("settings.devices_never")
	}
	return u.dueLabel(time.UnixMicro(at))
}

// platformLabel shows the platform recorded by clients in a friendly form.
func platformLabel(platform string) string {
	switch strings.ToLower(strings.TrimSpace(platform)) {
	case "darwin", "macos":
		return "macOS"
	case "windows":
		return "Windows"
	case "linux":
		return "Linux"
	case "ios":
		return "iOS"
	case "android":
		return "Android"
	default:
		return platform
	}
}

func (u *uiApp) deviceMeta(device pairedDevice) string {
	seen := u.deviceSeen(device.LastSeenAt)
	if platform := platformLabel(device.Platform); platform != "" {
		return platform + " · " + seen
	}
	return seen
}

func (u *uiApp) deviceGroup(c *ui.Context) {
	u.settingsGroup(c, u.t("settings.devices"), func() {
		head := ui.Row(c).AlignSelf(ui.Stretch).Padding(13, 8).Gap(8)
		head.Children(func() {
			ui.Text(c, u.t("settings.devices_desc")).FontSize(10.5).TextColor(c.Theme().TextMuted).Grow(1)
			if u.devicesBusy {
				components.Spinner(c, components.SpinnerRing).Size(12, 12)
			}
			if ui.Button(c, u.t("settings.devices_refresh")).Disabled(u.devicesBusy || !u.syncConfigured()).Clicked() {
				u.loadDevices()
			}
		})
		if u.devicesError != "" {
			ui.Text(c, u.devicesError).FontSize(10.5).TextColor(c.Theme().Danger).Padding(13, 0, 13, 8)
		}
		if !u.devicesLoaded {
			if u.devicesBusy {
				ui.Text(c, u.t("settings.devices_loading")).FontSize(10.5).TextColor(c.Theme().TextMuted).Padding(13, 0, 13, 10)
			}
			return
		}
		if len(u.devices) == 0 {
			ui.Text(c, u.t("settings.devices_empty")).FontSize(10.5).TextColor(c.Theme().TextMuted).Padding(13, 0, 13, 10)
		}
		for _, device := range u.devices {
			row := ui.Row(c).AlignSelf(ui.Stretch).Padding(13, 7).Gap(10)
			if u.deviceEditing == device.ID {
				row.Children(func() {
					ui.Column(c).Grow(1).Gap(4).Children(func() {
						in := ui.TextInput(c, &u.deviceDraft).AlignSelf(ui.Stretch).Height(28)
						in.OnSubmit(func() { u.saveDeviceName(device) })
						meta := u.deviceMeta(device)
						ui.Text(c, meta).FontSize(9.5).TextColor(c.Theme().TextMuted)
					})
					if ui.Button(c, u.t("settings.devices_save")).Disabled(u.devicesBusy).Clicked() {
						u.saveDeviceName(device)
					}
					if ui.Button(c, u.t("settings.pairing_cancel")).Disabled(u.devicesBusy).Clicked() {
						u.cancelRenameDevice()
					}
				})
			} else {
				row.Children(func() {
					ui.Column(c).Grow(1).Gap(2).Children(func() {
						nameRow := ui.Row(c).Gap(6)
						nameRow.Children(func() {
							ui.Text(c, device.Name).FontSize(12)
							if device.Current {
								ui.Text(c, u.t("settings.devices_current")).FontSize(9.5).
									TextColor(c.Theme().Accent).Padding(2, 6).Radius(5).
									Background(c.Theme().Accent.Alpha(0.10))
							}
						})
						meta := u.deviceMeta(device)
						ui.Text(c, meta).FontSize(9.5).TextColor(c.Theme().TextMuted)
					})
					if device.RevokedAt != 0 {
						ui.Text(c, u.t("settings.devices_revoked")).FontSize(9.5).
							TextColor(c.Theme().TextMuted).Padding(2, 6).Radius(5).Background(c.Theme().Surface)
					} else {
						if ui.Button(c, u.t("settings.devices_rename")).Disabled(u.devicesBusy).Clicked() {
							u.startRenameDevice(device)
						}
						if ui.Button(c, u.t("settings.devices_revoke")).Disabled(u.devicesBusy).Clicked() {
							u.revokeDevice(device)
						}
					}
				})
			}
			ui.Divider(c)
		}
	})
}
