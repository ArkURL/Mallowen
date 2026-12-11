package relay

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"errors"
	"strings"
	"time"

	mysqlite "github.com/egoist/mygo/plugins/sqlite"

	"github.com/arkurl/Mallowen/internal/domain"
)

var (
	// ErrPairingExpired means the code or pairing session is past its time.
	ErrPairingExpired = errors.New("relay: pairing expired")
	// ErrPairingConflict means the code or pairing is in another state.
	ErrPairingConflict = errors.New("relay: pairing conflict")
	// ErrSASMismatch means the initiator rejected the pairing.
	ErrSASMismatch = errors.New("relay: sas mismatch")
)

// Pairing is one short-lived device pairing session.
type Pairing struct {
	ID              string
	workspaceID     string
	InitiatorDevice string
	InitiatorPublic string
	ClaimerName     string
	ClaimerPlatform string
	ClaimerPublic   string
	Status          string
	KeyEnvelope     string
	ExpiresAt       int64
	ConfirmedAt     int64
	CompletedAt     int64
}

// DeviceInfo is a device as the settings list shows it.
type DeviceInfo struct {
	ID         string
	Name       string
	Platform   string
	CreatedAt  int64
	LastSeenAt int64
	RevokedAt  int64
}

const pairingAlphabet = "23456789ABCDEFGHJKLMNPQRSTUVWXYZ"

func pairingCode() (string, error) {
	var raw [8]byte
	if _, err := rand.Read(raw[:]); err != nil {
		return "", err
	}
	out := make([]byte, len(raw))
	for i, b := range raw {
		out[i] = pairingAlphabet[int(b)%len(pairingAlphabet)]
	}
	return string(out), nil
}

func pairingHash(code string) []byte {
	sum := sha256.Sum256([]byte(strings.ToUpper(strings.TrimSpace(code))))
	return sum[:]
}

func randomSecret(n int) (string, error) {
	raw := make([]byte, n)
	if _, err := rand.Read(raw); err != nil {
		return "", err
	}
	return base64.RawURLEncoding.EncodeToString(raw), nil
}

// CreatePairing starts a session for the authenticated device and returns
// the code the other device types in. Only the code hash is stored.
func (s *Store) CreatePairing(ctx context.Context, device Device, publicKey string) (Pairing, string, error) {
	now := time.Now().UnixMicro()
	for attempt := 0; attempt < 5; attempt++ {
		code, err := pairingCode()
		if err != nil {
			return Pairing{}, "", err
		}
		id := domain.NewID()
		expires := now + int64(5*time.Minute/time.Microsecond)
		if _, err := s.db.Execute(ctx,
			"INSERT INTO pairing(id, workspace_id, code_hash, initiator_device, initiator_public_key, status, expires_at) VALUES(?, ?, ?, ?, ?, 'pending', ?)",
			id, device.WorkspaceID, pairingHash(code), device.ID, publicKey, expires); err != nil {
			continue
		}
		return Pairing{
			ID: id, InitiatorDevice: device.ID, InitiatorPublic: publicKey,
			Status: "pending", ExpiresAt: expires,
		}, code, nil
	}
	return Pairing{}, "", errors.New("relay: could not allocate a pairing code")
}

// ClaimPairing joins a session with its code and returns the pairing plus
// the one-time claim token.
func (s *Store) ClaimPairing(ctx context.Context, code, name, platform, publicKey string) (Pairing, string, error) {
	rows, err := s.db.Query(ctx,
		"SELECT id, workspace_id, initiator_device, initiator_public_key, claimer_name, claimer_platform, claimer_public_key, status, key_envelope, expires_at, confirmed_at, completed_at FROM pairing WHERE code_hash = ?",
		pairingHash(code))
	if err != nil {
		return Pairing{}, "", err
	}
	if len(rows.Values) == 0 {
		return Pairing{}, "", ErrNotFound
	}
	p := pairingFromRow(rows.Values[0])
	now := time.Now().UnixMicro()
	if p.ExpiresAt <= now {
		return Pairing{}, "", ErrPairingExpired
	}
	if p.Status != "pending" {
		return Pairing{}, "", ErrPairingConflict
	}
	claimToken, err := randomSecret(32)
	if err != nil {
		return Pairing{}, "", err
	}
	sum := sha256.Sum256([]byte(claimToken))
	res, err := s.db.Execute(ctx,
		"UPDATE pairing SET claimer_name = ?, claimer_platform = ?, claimer_public_key = ?, claim_token_hash = ?, status = 'claimed' WHERE id = ? AND status = 'pending' AND expires_at > ?",
		name, platform, publicKey, sum[:], p.ID, now)
	if err != nil {
		return Pairing{}, "", err
	}
	if res.Changes == 0 {
		return Pairing{}, "", ErrPairingConflict
	}
	p.ClaimerName, p.ClaimerPlatform, p.ClaimerPublic = name, platform, publicKey
	p.Status = "claimed"
	return p, claimToken, nil
}

// Pairing returns a session its initiating device owns.
func (s *Store) Pairing(ctx context.Context, deviceID, id string) (Pairing, error) {
	rows, err := s.db.Query(ctx,
		"SELECT id, workspace_id, initiator_device, initiator_public_key, claimer_name, claimer_platform, claimer_public_key, status, key_envelope, expires_at, confirmed_at, completed_at FROM pairing WHERE id = ? AND initiator_device = ?",
		id, deviceID)
	if err != nil {
		return Pairing{}, err
	}
	if len(rows.Values) == 0 {
		return Pairing{}, ErrNotFound
	}
	p := pairingFromRow(rows.Values[0])
	if p.ExpiresAt <= time.Now().UnixMicro() && p.Status != "completed" && p.Status != "cancelled" {
		p.Status = "expired"
	}
	return p, nil
}

// ConfirmPairing accepts or refuses a claimed session. Refusing cancels it.
func (s *Store) ConfirmPairing(ctx context.Context, deviceID, id string, sasOK bool, keyEnvelope string) error {
	p, err := s.Pairing(ctx, deviceID, id)
	if err != nil {
		return err
	}
	now := time.Now().UnixMicro()
	if p.ExpiresAt <= now {
		return ErrPairingExpired
	}
	if p.Status != "claimed" {
		return ErrPairingConflict
	}
	if !sasOK {
		_, err := s.db.Execute(ctx, "UPDATE pairing SET status = 'cancelled' WHERE id = ? AND status = 'claimed'", id)
		if err != nil {
			return err
		}
		return ErrSASMismatch
	}
	res, err := s.db.Execute(ctx,
		"UPDATE pairing SET status = 'confirmed', key_envelope = ?, confirmed_at = ? WHERE id = ? AND status = 'claimed' AND expires_at > ?",
		keyEnvelope, now, id, now)
	if err != nil {
		return err
	}
	if res.Changes == 0 {
		return ErrPairingConflict
	}
	return nil
}

// CompletePairing creates the joining device and returns its bearer token.
func (s *Store) CompletePairing(ctx context.Context, claimToken string) (Device, string, error) {
	if strings.TrimSpace(claimToken) == "" {
		return Device{}, "", ErrUnauthorized
	}
	sum := sha256.Sum256([]byte(claimToken))
	rows, err := s.db.Query(ctx,
		"SELECT id, workspace_id, initiator_device, initiator_public_key, claimer_name, claimer_platform, claimer_public_key, status, key_envelope, expires_at, confirmed_at, completed_at FROM pairing WHERE claim_token_hash = ?",
		sum[:])
	if err != nil {
		return Device{}, "", err
	}
	if len(rows.Values) == 0 {
		return Device{}, "", ErrUnauthorized
	}
	p := pairingFromRow(rows.Values[0])
	now := time.Now().UnixMicro()
	if p.Status == "completed" {
		return Device{}, "", ErrPairingConflict
	}
	if p.ExpiresAt <= now {
		return Device{}, "", ErrPairingExpired
	}
	if p.Status != "confirmed" {
		return Device{}, "", ErrPairingConflict
	}
	token, err := randomSecret(32)
	if err != nil {
		return Device{}, "", err
	}
	deviceID := domain.NewID()
	tokenHash := sha256.Sum256([]byte(token))
	stmts := []mysqlite.Statement{
		{
			SQL:  "INSERT INTO device(id, workspace_id, name, platform, token_hash, created_at, last_seen_at, revoked_at) SELECT ?, workspace_id, ?, ?, ?, ?, ?, 0 FROM pairing WHERE id = ? AND status = 'confirmed' AND expires_at > ?",
			Args: []any{deviceID, p.ClaimerName, p.ClaimerPlatform, tokenHash[:], now, now, p.ID, now},
		},
		{
			SQL:  "UPDATE pairing SET status = 'completed', completed_at = ? WHERE id = ? AND status = 'confirmed'",
			Args: []any{now, p.ID},
		},
	}
	results, err := s.db.Transaction(ctx, stmts)
	if err != nil {
		return Device{}, "", err
	}
	if len(results) == 0 || results[0].Changes == 0 {
		if time.Now().UnixMicro() >= p.ExpiresAt {
			return Device{}, "", ErrPairingExpired
		}
		return Device{}, "", ErrPairingConflict
	}
	return Device{ID: deviceID, WorkspaceID: p.workspaceID, Name: p.ClaimerName, Platform: p.ClaimerPlatform}, token, nil
}

// Devices lists the workspace's devices.
func (s *Store) Devices(ctx context.Context) ([]DeviceInfo, error) {
	rows, err := s.db.Query(ctx,
		"SELECT id, name, platform, created_at, last_seen_at, revoked_at FROM device WHERE workspace_id = ? ORDER BY created_at, id",
		s.workspace)
	if err != nil {
		return nil, err
	}
	out := make([]DeviceInfo, 0, len(rows.Values))
	for _, r := range rows.Values {
		out = append(out, DeviceInfo{
			ID: asString(r[0]), Name: asString(r[1]), Platform: asString(r[2]),
			CreatedAt: asInt(r[3]), LastSeenAt: asInt(r[4]), RevokedAt: asInt(r[5]),
		})
	}
	return out, nil
}

func pairingFromRow(r []any) Pairing {
	p := Pairing{
		ID: asString(r[0]), workspaceID: asString(r[1]), InitiatorDevice: asString(r[2]), InitiatorPublic: asString(r[3]),
		ClaimerName: asString(r[4]), ClaimerPlatform: asString(r[5]), ClaimerPublic: asString(r[6]),
		Status: asString(r[7]), KeyEnvelope: asString(r[8]), ExpiresAt: asInt(r[9]),
		ConfirmedAt: asInt(r[10]), CompletedAt: asInt(r[11]),
	}
	return p
}
