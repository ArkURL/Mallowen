//go:build darwin || windows || linux

package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strings"

	"github.com/arkurl/Mallowen/internal/e2ee"
	"github.com/arkurl/Mallowen/internal/syncer"
	protocol "github.com/arkurl/mallowen-protocol"
)

const (
	syncKeyKey   = "sync-key"
	deviceKeyKey = "device-key"
)

// deviceKey is this device's long-lived X25519 keypair. The private half stays
// in the OS keychain and opens key envelopes addressed to this device.
type deviceKey struct {
	Private string `json:"private"`
	Public  string `json:"public"`
}

// deviceKey loads or creates this device's X25519 keypair.
func (u *uiApp) deviceKey() (deviceKey, error) {
	if u.secrets == nil {
		return deviceKey{}, errors.New("keychain is unavailable")
	}
	raw, err := u.secrets.Get(deviceKeyKey)
	if err != nil {
		return deviceKey{}, err
	}
	if strings.TrimSpace(raw) != "" {
		var dk deviceKey
		if json.Unmarshal([]byte(raw), &dk) == nil && dk.Private != "" && dk.Public != "" {
			return dk, nil
		}
	}
	priv, pub, err := e2ee.GenerateKeypair()
	if err != nil {
		return deviceKey{}, err
	}
	dk := deviceKey{Private: priv, Public: pub}
	encoded, err := json.Marshal(dk)
	if err != nil {
		return deviceKey{}, err
	}
	if err := u.secrets.Set(deviceKeyKey, string(encoded)); err != nil {
		return deviceKey{}, err
	}
	return dk, nil
}

// loadKeyring reads the workspace keyring, or nil when the workspace is not
// using E2EE (a manual token connection).
func (u *uiApp) loadKeyring() (*e2ee.Keyring, error) {
	if u.secrets == nil {
		return nil, nil
	}
	raw, err := u.secrets.Get(syncKeyKey)
	if err != nil {
		return nil, err
	}
	if strings.TrimSpace(raw) == "" {
		return nil, nil
	}
	return e2ee.ParseKeyring(raw)
}

func (u *uiApp) saveKeyring(ring *e2ee.Keyring) error {
	if u.secrets == nil {
		return errors.New("keychain is unavailable")
	}
	if ring == nil {
		return u.secrets.Set(syncKeyKey, "")
	}
	return u.secrets.Set(syncKeyKey, ring.String())
}

// ensureKeyring loads the workspace keyring or starts a new version 1 one.
func (u *uiApp) ensureKeyring() (*e2ee.Keyring, error) {
	ring, err := u.loadKeyring()
	if err != nil || ring != nil {
		return ring, err
	}
	key, err := e2ee.GenerateKey()
	if err != nil {
		return nil, err
	}
	ring = e2ee.NewKeyring(1, key)
	if err := u.saveKeyring(ring); err != nil {
		return nil, err
	}
	return ring, nil
}

// newSyncClient builds a client with the stored workspace keyring attached,
// so ops, blobs and snapshots are encrypted on the wire when E2EE is active.
func (u *uiApp) newSyncClient(url, token string) (*syncer.Client, error) {
	client, err := syncer.NewClient(url, token)
	if err != nil {
		return nil, err
	}
	ring, err := u.loadKeyring()
	if err != nil {
		return nil, err
	}
	client.Keyring = ring
	return client, nil
}

// refreshWorkspaceKey adopts a rotated keyring envelope addressed to this
// device. A relay without the key endpoint or a plaintext workspace is left
// untouched.
func (u *uiApp) refreshWorkspaceKey(ctx context.Context, client *syncer.Client) error {
	info, err := client.WorkspaceKey(ctx)
	if err != nil {
		var api *syncer.APIError
		if errors.As(err, &api) && api.StatusCode == http.StatusNotFound {
			return nil
		}
		return err
	}
	if info.Version <= 0 {
		return nil
	}
	ring, err := u.loadKeyring()
	if err != nil {
		return err
	}
	if ring != nil && info.Version <= ring.Version {
		client.Keyring = ring
		return nil
	}
	if ring == nil {
		// A version 1 workspace with no envelope is plaintext (manual token).
		if info.Version == 1 && info.KeyEnvelope == "" {
			return nil
		}
		return errors.New("e2ee: workspace key is missing; pair this device again")
	}
	if info.KeyEnvelope == "" {
		return fmt.Errorf("e2ee: missing key envelope for workspace key version %d", info.Version)
	}
	dk, err := u.deviceKey()
	if err != nil {
		return err
	}
	next, err := e2ee.OpenKeyring(info.KeyEnvelope, dk.Private)
	if err != nil {
		return err
	}
	if next.Version != info.Version {
		return fmt.Errorf("e2ee: key envelope version %d does not match workspace version %d", next.Version, info.Version)
	}
	if err := next.VerifyRotation(ring); err != nil {
		return err
	}
	if err := u.saveKeyring(next); err != nil {
		return err
	}
	client.Keyring = next
	return nil
}

// rotateWorkspaceKey mints a new workspace key after another device was
// revoked and wraps the keyring for every remaining device. It reports
// whether a rotation happened; plaintext workspaces are left alone.
func (u *uiApp) rotateWorkspaceKey(ctx context.Context, client *syncer.Client) (bool, error) {
	ring, err := u.loadKeyring()
	if err != nil || ring == nil {
		return false, err
	}
	next, err := ring.Rotate(ring.Version + 1)
	if err != nil {
		return false, err
	}
	list, err := client.Devices(ctx)
	if err != nil {
		return false, err
	}
	envelopes := make([]protocol.DeviceEnvelope, 0, len(list.Devices))
	for _, d := range list.Devices {
		if d.RevokedAt != 0 || d.PublicKey == "" {
			continue
		}
		sealed, err := next.Seal(d.PublicKey)
		if err != nil {
			return false, err
		}
		envelopes = append(envelopes, protocol.DeviceEnvelope{DeviceID: d.ID, KeyEnvelope: sealed})
	}
	if len(envelopes) == 0 {
		return false, errors.New("no device public keys available for key rotation")
	}
	if err := client.UpdateWorkspaceKey(ctx, protocol.WorkspaceKeyUpdate{
		Version: next.Version, Envelopes: envelopes,
	}); err != nil {
		return false, err
	}
	if err := u.saveKeyring(next); err != nil {
		return false, err
	}
	client.Keyring = next
	return true, nil
}
