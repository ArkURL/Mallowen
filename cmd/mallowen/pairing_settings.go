//go:build darwin || windows || linux

package main

import (
	"context"
	"errors"
	"image"
	"image/color"
	"net/http"
	"net/url"
	"os"
	"runtime"
	"strings"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/oneo-me/onevra/source/components"
	qrcode "github.com/skip2/go-qrcode"

	"github.com/arkurl/Mallowen/internal/e2ee"
	"github.com/arkurl/Mallowen/internal/syncer"
	protocol "github.com/arkurl/mallowen-protocol"
)

func pairingDevice() (string, string) {
	name, err := os.Hostname()
	if err != nil || name == "" {
		name = "Mallowen"
	}
	return name, runtime.GOOS
}

// pairingURI is the link encoded in the pairing QR code.
func pairingURI(serverURL, code, name string) string {
	v := url.Values{}
	v.Set("url", serverURL)
	v.Set("code", code)
	v.Set("name", name)
	return "mallowen://pair?" + v.Encode()
}

// pairingQR renders a QR code as a crisp black-and-white bitmap.
func pairingQR(text string) *ui.Bitmap {
	qr, err := qrcode.New(text, qrcode.Medium)
	if err != nil {
		return nil
	}
	bits := qr.Bitmap()
	const scale = 5
	size := len(bits) * scale
	img := image.NewGray(image.Rect(0, 0, size, size))
	for i := range img.Pix {
		img.Pix[i] = 0xff
	}
	for y, row := range bits {
		for x, dark := range row {
			if !dark {
				continue
			}
			for dy := 0; dy < scale; dy++ {
				for dx := 0; dx < scale; dx++ {
					img.SetGray(x*scale+dx, y*scale+dy, color.Gray{Y: 0})
				}
			}
		}
	}
	return ui.NewBitmap(img).Pixelated()
}

func (u *uiApp) refreshPairQR() {
	if u.pairCode == "" || u.pairURL == "" {
		u.pairQR = nil
		u.pairQRKey = ""
		return
	}
	name, _ := pairingDevice()
	uri := pairingURI(u.pairURL, u.pairCode, name)
	if uri == u.pairQRKey && u.pairQR != nil {
		return
	}
	u.pairQR = pairingQR(uri)
	u.pairQRKey = uri
}

func (u *uiApp) updateUI(fn func()) {
	if u.win == nil {
		fn()
		return
	}
	win := u.win
	win.Update(func() {
		if u.win == win {
			fn()
		}
	})
}

// pairingGo runs a network call away from the UI thread, or inline in a
// headless app such as tests.
func (u *uiApp) pairingGo(fn func()) {
	if u.win == nil {
		fn()
		return
	}
	go fn()
}

func (u *uiApp) clearPairing() {
	u.pairURL = ""
	u.pairID = ""
	u.pairCode = ""
	u.pairPublic = ""
	u.pairClaimToken = ""
	u.pairExpires = time.Time{}
	u.pairStatus = ""
	u.pairClaimer = ""
	u.pairClaimerOS = ""
	u.pairClaimerKey = ""
	u.pairFrozen = false
	u.pairSAS = ""
	u.pairError = ""
	u.pairQR = nil
	u.pairQRKey = ""
}

func (u *uiApp) resetPairing() {
	u.pairGen++
	u.pairMode = ""
	u.pairBusy = false
	u.pairJoinCode = ""
	u.clearPairing()
}

func (u *uiApp) pairingFailed(err error) {
	u.pairBusy = false
	var api *syncer.APIError
	switch {
	case errors.As(err, &api) && api.StatusCode == http.StatusGone:
		u.pairError = u.t("settings.pairing_expired")
	case errors.As(err, &api) && api.StatusCode == http.StatusNotFound:
		u.pairError = u.t("settings.pairing_bad_code")
	case errors.As(err, &api) && (api.StatusCode == http.StatusUnauthorized || api.StatusCode == http.StatusForbidden):
		u.pairError = u.t("settings.pairing_auth")
	default:
		u.pairError = u.errorText(err)
	}
}

func (u *uiApp) startPairingHost() {
	if u.pairBusy {
		return
	}
	if !u.syncConfigured() {
		u.pairError = u.t("settings.pairing_need_sync")
		return
	}
	url := strings.TrimSpace(u.app.Settings.SyncURL)
	client, err := syncer.NewClient(url, u.syncToken)
	if err != nil {
		u.pairError = u.errorText(err)
		return
	}
	dk, err := u.deviceKey()
	if err != nil {
		u.pairError = u.errorText(err)
		return
	}
	if _, err := u.ensureKeyring(); err != nil {
		u.pairError = u.errorText(err)
		return
	}
	key := dk.Public
	name, platform := pairingDevice()
	u.pairGen++
	gen := u.pairGen
	u.clearPairing()
	u.pairMode = "host"
	u.pairURL = url
	u.pairPublic = key
	u.pairBusy = true
	u.pairingGo(func() {
		created, err := client.CreatePairing(context.Background(), protocol.PairingRequest{
			DeviceName: name, Platform: platform, PublicKey: key,
		})
		u.updateUI(func() {
			if u.pairGen != gen || u.pairMode != "host" {
				return
			}
			u.pairBusy = false
			if err != nil {
				u.pairingFailed(err)
				return
			}
			u.pairID = created.PairingID
			u.pairCode = created.Code
			u.pairExpires = time.UnixMicro(created.ExpiresAt)
			u.pairStatus = "waiting"
			u.refreshPairQR()
			u.pollPairingHost(gen, client, created.PairingID)
		})
	})
}

func (u *uiApp) pollPairingHost(gen int, client *syncer.Client, id string) {
	delay := u.pairPoll
	if delay <= 0 {
		delay = time.Second
	}
	time.AfterFunc(delay, func() {
		status, err := client.PairingStatus(context.Background(), id)
		u.updateUI(func() {
			if u.pairGen != gen || u.pairMode != "host" {
				return
			}
			if err != nil {
				u.pairingFailed(err)
				return
			}
			u.applyHostStatus(gen, client, status)
		})
	})
}

func (u *uiApp) applyHostStatus(gen int, client *syncer.Client, status protocol.PairingStatus) {
	u.pairStatus = status.Status
	switch status.Status {
	case "pending":
		u.pollPairingHost(gen, client, u.pairID)
	case "claimed":
		// Freeze the claimer's identity and public key the first time we see
		// them. A relay that swaps the key after the user checked the SAS
		// must not be able to change what the envelope is sealed to.
		if !u.pairFrozen {
			u.pairFrozen = true
			u.pairClaimer = status.ClaimerName
			u.pairClaimerOS = status.ClaimerPlatform
			u.pairClaimerKey = status.ClaimerPublicKey
			if status.ClaimerPublicKey != "" {
				u.pairSAS = syncer.SAS(u.pairCode, u.pairPublic, status.ClaimerPublicKey)
			}
		} else if status.ClaimerPublicKey != u.pairClaimerKey {
			u.pairBusy = false
			u.pairStatus = "failed"
			u.pairError = u.t("settings.pairing_key_changed")
			return
		}
		u.pollPairingHost(gen, client, u.pairID)
	case "confirmed":
		u.pollPairingHost(gen, client, u.pairID)
	case "completed":
		u.pairBusy = false
		u.devicesLoaded = false
	case "expired":
		u.pairError = u.t("settings.pairing_expired")
	case "cancelled":
		u.pairError = u.t("settings.pairing_cancelled")
	}
}

// cancelPairingHost refuses a claimed device before closing the panel, so
// the joining device stops waiting instead of polling until expiry.
func (u *uiApp) cancelPairingHost() {
	id, status := u.pairID, u.pairStatus
	client, err := syncer.NewClient(strings.TrimSpace(u.app.Settings.SyncURL), u.syncToken)
	u.resetPairing()
	if err != nil || id == "" || status != "claimed" {
		return
	}
	go func() {
		_ = client.ConfirmPairing(context.Background(), id, protocol.PairingConfirm{SASOK: false})
	}()
}

func (u *uiApp) confirmPairingHost() {
	if u.pairBusy || u.pairID == "" || u.pairMode != "host" || u.pairStatus != "claimed" || u.pairError != "" || u.pairSAS == "" {
		return
	}
	client, err := syncer.NewClient(strings.TrimSpace(u.app.Settings.SyncURL), u.syncToken)
	if err != nil {
		u.pairError = u.errorText(err)
		return
	}
	ring, err := u.loadKeyring()
	if err != nil {
		u.pairError = u.errorText(err)
		return
	}
	if ring == nil {
		u.pairError = u.t("settings.sync_unsupported")
		return
	}
	var envelope string
	if u.pairClaimerKey != "" {
		envelope, err = ring.Seal(u.pairClaimerKey)
		if err != nil {
			u.pairError = u.errorText(err)
			return
		}
	}
	gen := u.pairGen
	id := u.pairID
	u.pairBusy = true
	u.pairingGo(func() {
		err := client.ConfirmPairing(context.Background(), id, protocol.PairingConfirm{SASOK: true, KeyEnvelope: envelope})
		u.updateUI(func() {
			if u.pairGen != gen || u.pairMode != "host" {
				return
			}
			u.pairBusy = false
			if err != nil {
				u.pairingFailed(err)
				return
			}
			if u.pairStatus == "failed" {
				return
			}
			u.pairStatus = "confirmed"
			u.pollPairingHost(gen, client, u.pairID)
		})
	})
}

func (u *uiApp) startPairingJoin() {
	if u.pairBusy {
		return
	}
	url := strings.TrimSpace(u.syncURLDraft)
	if url == "" {
		url = strings.TrimSpace(u.app.Settings.SyncURL)
	}
	if url == "" {
		u.pairError = u.t("settings.pairing_need_server")
		return
	}
	code := strings.ToUpper(strings.TrimSpace(u.pairJoinCode))
	if code == "" {
		u.pairError = u.t("settings.pairing_need_code")
		return
	}
	client, err := syncer.NewClient(url, "")
	if err != nil {
		u.pairError = u.errorText(err)
		return
	}
	dk, err := u.deviceKey()
	if err != nil {
		u.pairError = u.errorText(err)
		return
	}
	key := dk.Public
	name, platform := pairingDevice()
	u.pairGen++
	gen := u.pairGen
	u.clearPairing()
	u.pairMode = "join"
	u.pairURL = url
	u.pairCode = code
	u.pairPublic = key
	u.pairBusy = true
	u.pairingGo(func() {
		joined, err := client.ClaimPairing(context.Background(), code, protocol.PairingClaim{
			DeviceName: name, Platform: platform, PublicKey: key,
		})
		u.updateUI(func() {
			if u.pairGen != gen || u.pairMode != "join" {
				return
			}
			u.pairBusy = false
			if err != nil {
				u.pairingFailed(err)
				return
			}
			u.pairID = joined.PairingID
			u.pairClaimToken = joined.ClaimToken
			u.pairExpires = time.UnixMicro(joined.ExpiresAt)
			u.pairSAS = syncer.SAS(code, joined.InitiatorPublicKey, key)
			u.pairStatus = "waiting"
			u.app.Settings.SyncURL = url
			u.syncURLDraft = url
			u.syncDraftLoaded = true
			u.saveSettings()
			u.pollPairingJoin(gen, client, joined.PairingID, joined.ClaimToken)
		})
	})
}

func (u *uiApp) pollPairingJoin(gen int, client *syncer.Client, id, claimToken string) {
	delay := u.pairPoll
	if delay <= 0 {
		delay = time.Second
	}
	time.AfterFunc(delay, func() {
		done, err := client.CompletePairing(context.Background(), id, claimToken)
		u.updateUI(func() {
			if u.pairGen != gen || u.pairMode != "join" {
				return
			}
			if err == nil {
				if !u.applyPairingCompleted(done) {
					return
				}
				u.syncNow()
				return
			}
			var api *syncer.APIError
			if errors.As(err, &api) && api.StatusCode == http.StatusConflict {
				if !u.pairExpires.IsZero() && time.Now().After(u.pairExpires) {
					u.pairError = u.t("settings.pairing_expired")
					return
				}
				u.pollPairingJoin(gen, client, id, claimToken)
				return
			}
			u.pairingFailed(err)
		})
	})
}

// applyPairingCompleted stores the token and workspace keyring from a
// completed pairing. A response without a key envelope is rejected so a
// relay cannot downgrade a new device to plaintext.
func (u *uiApp) applyPairingCompleted(done protocol.PairingCompleted) bool {
	if u.secrets == nil {
		u.pairError = u.t("settings.sync_unsupported")
		return false
	}
	if done.KeyEnvelope == "" {
		u.pairError = u.t("settings.pairing_key_missing")
		return false
	}
	dk, err := u.deviceKey()
	if err != nil {
		u.pairError = u.errorText(err)
		return false
	}
	ring, err := e2ee.OpenKeyring(done.KeyEnvelope, dk.Private)
	if err != nil {
		u.pairError = u.errorText(err)
		return false
	}
	if err := u.saveKeyring(ring); err != nil {
		u.pairError = u.errorText(err)
		return false
	}
	if err := u.secrets.Set(syncTokenKey, done.Token); err != nil {
		u.pairError = u.errorText(err)
		return false
	}
	u.syncToken = done.Token
	u.app.Settings.SyncURL = u.pairURL
	u.syncURLDraft = u.pairURL
	u.syncDraftLoaded = true
	u.syncAuth = false
	u.syncFailures = 0
	u.syncError = ""
	u.saveSettings()
	u.pairStatus = "completed"
	u.devicesLoaded = false
	return true
}

func sasText(s string) string {
	if len(s) == 6 {
		return s[:3] + " " + s[3:]
	}
	return s
}

func (u *uiApp) pairingGroup(c *ui.Context) {
	u.settingsGroup(c, u.t("settings.pairing"), func() {
		if u.pairMode == "" {
			ui.Text(c, u.t("settings.pairing_desc")).FontSize(10.5).TextColor(c.Theme().TextMuted).Padding(13, 9)
			row := ui.Row(c).AlignSelf(ui.Stretch).Padding(13, 0, 13, 10).Gap(8)
			row.Children(func() {
				if u.syncConfigured() {
					if ui.Button(c, u.t("settings.pairing_show")).Disabled(u.pairBusy).Clicked() {
						u.startPairingHost()
					}
				}
				if ui.Button(c, u.t("settings.pairing_join")).Disabled(u.pairBusy).Clicked() {
					u.pairMode = "join"
					u.pairError = ""
				}
			})
			return
		}
		u.pairingPanel(c)
	})
}

func (u *uiApp) pairingPanel(c *ui.Context) {
	card := ui.Column(c).AlignSelf(ui.Stretch).Padding(14, 11).Gap(8)
	card.Children(func() {
		if u.pairMode == "host" {
			u.hostPairing(c)
		} else {
			u.joinPairing(c)
		}
		if u.pairError != "" {
			ui.Text(c, u.pairError).FontSize(10.5).TextColor(c.Theme().Danger)
		}
	})
}

func (u *uiApp) hostPairing(c *ui.Context) {
	head := ui.Row(c).AlignSelf(ui.Stretch).Gap(8)
	head.Children(func() {
		ui.Text(c, u.t("settings.pairing_code")).FontSize(10).Bold().TextColor(c.Theme().TextMuted)
		ui.Spacer(c)
		if u.pairBusy || u.pairStatus == "waiting" || u.pairStatus == "confirmed" {
			components.Spinner(c, components.SpinnerRing).Size(12, 12)
		}
	})
	if u.pairCode != "" && u.pairStatus != "completed" {
		code := ui.Row(c).AlignSelf(ui.Stretch).Height(44).Center().Radius(8).
			Background(c.Theme().Surface).Border(1, c.Theme().Border)
		code.Children(func() {
			ui.Text(c, u.pairCode).FontSize(22).Bold()
		})
		if u.pairQR != nil {
			qrRow := ui.Row(c).AlignSelf(ui.Stretch).Center().Padding(4, 8)
			qrRow.Children(func() {
				ui.Image(c, u.pairQR).Width(150).Height(150)
			})
		}
		ui.Text(c, u.t("settings.pairing_code_hint")).FontSize(10).TextColor(c.Theme().TextMuted)
		if !u.pairExpires.IsZero() {
			ui.Text(c, u.tf("settings.pairing_expires", u.reminderLabel(u.pairExpires))).FontSize(10).TextColor(c.Theme().TextMuted)
		}
		if u.pairQR != nil {
			ui.Text(c, u.t("settings.pairing_qr_hint")).FontSize(10).TextColor(c.Theme().TextMuted)
		}
	}
	switch u.pairStatus {
	case "claimed":
		ui.Text(c, u.tf("settings.pairing_claimed", u.pairClaimer, platformLabel(u.pairClaimerOS))).FontSize(11)
		u.sasRow(c)
		row := ui.Row(c).Gap(8)
		row.Children(func() {
			if ui.PrimaryButton(c, u.t("settings.pairing_confirm")).Disabled(u.pairBusy || u.pairSAS == "").Clicked() {
				u.confirmPairingHost()
			}
			if ui.Button(c, u.t("settings.pairing_cancel")).Disabled(u.pairBusy).Clicked() {
				u.cancelPairingHost()
			}
		})
	case "confirmed":
		ui.Text(c, u.t("settings.pairing_confirmed")).FontSize(11)
		row := ui.Row(c)
		row.Children(func() {
			if ui.Button(c, u.t("settings.pairing_cancel")).Disabled(u.pairBusy).Clicked() {
				u.resetPairing()
			}
		})
	case "completed":
		ui.Text(c, u.t("settings.pairing_completed")).FontSize(11).TextColor(c.Theme().Accent)
		row := ui.Row(c)
		row.Children(func() {
			if ui.Button(c, u.t("settings.pairing_close")).Clicked() {
				u.resetPairing()
			}
		})
	case "failed":
		row := ui.Row(c)
		row.Children(func() {
			if ui.Button(c, u.t("settings.pairing_close")).Clicked() {
				u.resetPairing()
			}
		})
	default:
		if u.pairCode != "" {
			ui.Text(c, u.t("settings.pairing_waiting")).FontSize(11).TextColor(c.Theme().TextMuted)
		}
		if ui.Button(c, u.t("settings.pairing_cancel")).Disabled(u.pairBusy).Clicked() {
			u.cancelPairingHost()
		}
	}
}

func (u *uiApp) joinPairing(c *ui.Context) {
	if u.pairID == "" {
		ui.Text(c, u.t("settings.pairing_join_hint")).FontSize(10.5).TextColor(c.Theme().TextMuted)
		ui.Text(c, u.t("settings.sync_url")).FontSize(10).Bold().TextColor(c.Theme().TextMuted)
		ui.TextInput(c, &u.syncURLDraft).AlignSelf(ui.Stretch).Height(28).
			Label(u.t("settings.sync_url")).Placeholder("https://sync.example.com")
		ui.Text(c, u.t("settings.pairing_code")).FontSize(10).Bold().TextColor(c.Theme().TextMuted)
		row := ui.Row(c).AlignSelf(ui.Stretch).Gap(8)
		row.Children(func() {
			in := ui.TextInput(c, &u.pairJoinCode).Height(28).Grow(1).
				Label(u.t("settings.pairing_code")).Placeholder(u.t("settings.pairing_code"))
			in.OnSubmit(func() { u.startPairingJoin() })
			if ui.PrimaryButton(c, u.t("settings.pairing_join_action")).Disabled(u.pairBusy).Clicked() {
				u.startPairingJoin()
			}
			if ui.Button(c, u.t("settings.pairing_cancel")).Disabled(u.pairBusy).Clicked() {
				u.resetPairing()
			}
		})
		if u.pairBusy {
			components.Spinner(c, components.SpinnerRing).Size(12, 12)
		}
		return
	}
	if u.pairStatus == "completed" {
		ui.Text(c, u.t("settings.pairing_completed")).FontSize(11).TextColor(c.Theme().Accent)
		row := ui.Row(c)
		row.Children(func() {
			if ui.Button(c, u.t("settings.pairing_close")).Clicked() {
				u.resetPairing()
			}
		})
		return
	}
	ui.Text(c, u.t("settings.pairing_wait_confirm")).FontSize(11)
	u.sasRow(c)
	row := ui.Row(c)
	row.Children(func() {
		if ui.Button(c, u.t("settings.pairing_cancel")).Clicked() {
			u.resetPairing()
		}
	})
}

func (u *uiApp) sasRow(c *ui.Context) {
	if u.pairSAS == "" {
		return
	}
	ui.Text(c, u.t("settings.pairing_sas")).FontSize(10).Bold().TextColor(c.Theme().TextMuted)
	sas := ui.Row(c).AlignSelf(ui.Stretch).Height(40).Center().Radius(8).
		Background(c.Theme().Accent.Alpha(0.10)).Border(1, c.Theme().Accent.Alpha(0.25))
	sas.Children(func() {
		ui.Text(c, sasText(u.pairSAS)).FontSize(22).Bold().TextColor(c.Theme().Accent)
	})
	ui.Text(c, u.t("settings.pairing_sas_hint")).FontSize(10).TextColor(c.Theme().TextMuted)
}
