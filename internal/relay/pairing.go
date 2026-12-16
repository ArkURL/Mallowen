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
	// ErrInvalidPublicKey means a device sent a malformed X25519 public key.
	ErrInvalidPublicKey = errors.New("relay: invalid public key")
	// ErrMissingKeyEnvelope means a confirmed pairing has no key envelope
	// although the joining device supplied a public key.
	ErrMissingKeyEnvelope = errors.New("relay: pairing key envelope is required")
	// ErrInvalidKeyEnvelope means a key envelope exceeds the size limit.
	ErrInvalidKeyEnvelope = errors.New("relay: key envelope is too large")
)

// maxKeyEnvelopeSize bounds a sealed keyring envelope stored by the relay.
const maxKeyEnvelopeSize = 16 << 10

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
	PublicKey  string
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

// validPublicKey accepts an empty key (legacy plaintext pairing) or a
// base64url-encoded 32-byte X25519 public key.
func validPublicKey(key string) bool {
	if key == "" {
		return true
	}
	raw, err := base64.RawURLEncoding.DecodeString(key)
	return err == nil && len(raw) == 32
}

func validPairingCode(code string) bool {
	code = strings.ToUpper(strings.TrimSpace(code))
	if len(code) != 8 {
		return false
	}
	for i := 0; i < len(code); i++ {
		if !strings.ContainsRune(pairingAlphabet, rune(code[i])) {
			return false
		}
	}
	return true
}

// CreatePairing starts a session for the authenticated device and returns
// the code the other device types in. Only the code hash is stored.
func (s *Store) CreatePairing(ctx context.Context, device Device, publicKey string) (Pairing, string, error) {
	publicKey = strings.TrimSpace(publicKey)
	if !validPublicKey(publicKey) {
		return Pairing{}, "", ErrInvalidPublicKey
	}
	if publicKey != "" {
		if _, err := s.db.Execute(ctx,
			"UPDATE device SET public_key = ? WHERE id = ? AND workspace_id = ?",
			publicKey, device.ID, device.WorkspaceID); err != nil {
			return Pairing{}, "", err
		}
	}
	now := time.Now().UnixMicro()
	// Expired sessions are short-lived; prune old rows opportunistically so
	// the pairing table does not grow without bound.
	_, _ = s.db.Execute(ctx, "DELETE FROM pairing WHERE expires_at < ?", now-int64(24*time.Hour/time.Microsecond))
	// Only one active pairing session per initiating device: a new code
	// supersedes any earlier pending/claimed/confirmed session.
	if _, err := s.db.Execute(ctx,
		"UPDATE pairing SET status = 'cancelled' WHERE workspace_id = ? AND initiator_device = ? AND status IN ('pending', 'claimed', 'confirmed')",
		device.WorkspaceID, device.ID); err != nil {
		return Pairing{}, "", err
	}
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
	if !validPairingCode(code) {
		return Pairing{}, "", ErrNotFound
	}
	publicKey = strings.TrimSpace(publicKey)
	if !validPublicKey(publicKey) {
		return Pairing{}, "", ErrInvalidPublicKey
	}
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
	if strings.TrimSpace(keyEnvelope) == "" && p.ClaimerPublic != "" {
		return ErrMissingKeyEnvelope
	}
	if len(keyEnvelope) > maxKeyEnvelopeSize {
		return ErrInvalidKeyEnvelope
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

// CompletePairing creates the joining device and returns its bearer token
// and sealed keyring envelope.
func (s *Store) CompletePairing(ctx context.Context, claimToken string) (Device, string, string, error) {
	if strings.TrimSpace(claimToken) == "" {
		return Device{}, "", "", ErrUnauthorized
	}
	sum := sha256.Sum256([]byte(claimToken))
	rows, err := s.db.Query(ctx,
		"SELECT id, workspace_id, initiator_device, initiator_public_key, claimer_name, claimer_platform, claimer_public_key, status, key_envelope, expires_at, confirmed_at, completed_at FROM pairing WHERE claim_token_hash = ?",
		sum[:])
	if err != nil {
		return Device{}, "", "", err
	}
	if len(rows.Values) == 0 {
		return Device{}, "", "", ErrUnauthorized
	}
	p := pairingFromRow(rows.Values[0])
	now := time.Now().UnixMicro()
	if p.Status == "completed" {
		return Device{}, "", "", ErrPairingConflict
	}
	if p.ExpiresAt <= now {
		return Device{}, "", "", ErrPairingExpired
	}
	if p.Status != "confirmed" {
		return Device{}, "", "", ErrPairingConflict
	}
	token, err := randomSecret(32)
	if err != nil {
		return Device{}, "", "", err
	}
	deviceID := domain.NewID()
	tokenHash := sha256.Sum256([]byte(token))
	stmts := []mysqlite.Statement{
		{
			SQL:  "INSERT INTO device(id, workspace_id, name, platform, public_key, key_envelope, token_hash, created_at, last_seen_at, revoked_at) SELECT ?, workspace_id, ?, ?, claimer_public_key, key_envelope, ?, ?, ?, 0 FROM pairing WHERE id = ? AND status = 'confirmed' AND expires_at > ?",
			Args: []any{deviceID, p.ClaimerName, p.ClaimerPlatform, tokenHash[:], now, now, p.ID, now},
		},
		{
			SQL:  "UPDATE pairing SET status = 'completed', completed_at = ? WHERE id = ? AND status = 'confirmed'",
			Args: []any{now, p.ID},
		},
	}
	results, err := s.db.Transaction(ctx, stmts)
	if err != nil {
		return Device{}, "", "", err
	}
	if len(results) == 0 || results[0].Changes == 0 {
		if time.Now().UnixMicro() >= p.ExpiresAt {
			return Device{}, "", "", ErrPairingExpired
		}
		return Device{}, "", "", ErrPairingConflict
	}
	return Device{ID: deviceID, WorkspaceID: p.workspaceID, Name: p.ClaimerName, Platform: p.ClaimerPlatform}, token, p.KeyEnvelope, nil
}

// Devices lists the workspace's devices.
func (s *Store) Devices(ctx context.Context) ([]DeviceInfo, error) {
	rows, err := s.db.Query(ctx,
		"SELECT id, name, platform, public_key, created_at, last_seen_at, revoked_at FROM device WHERE workspace_id = ? ORDER BY created_at, id",
		s.workspace)
	if err != nil {
		return nil, err
	}
	out := make([]DeviceInfo, 0, len(rows.Values))
	for _, r := range rows.Values {
		out = append(out, DeviceInfo{
			ID: asString(r[0]), Name: asString(r[1]), Platform: asString(r[2]), PublicKey: asString(r[3]),
			CreatedAt: asInt(r[4]), LastSeenAt: asInt(r[5]), RevokedAt: asInt(r[6]),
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
