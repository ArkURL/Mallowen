package relay

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"strconv"
	"strings"
	"sync"
	"time"

	mysqlite "github.com/egoist/mygo/plugins/sqlite"

	"github.com/arkurl/Mallowen/internal/domain"
	protocol "github.com/arkurl/mallowen-protocol"
)

var (
	ErrUnauthorized = errors.New("relay: unauthorized")
	ErrForbidden    = errors.New("relay: forbidden")
	ErrNotFound     = errors.New("relay: not found")
	// ErrSnapshotStale means an upload is older than the stored snapshot.
	ErrSnapshotStale = errors.New("relay: snapshot is older than the stored one")
	// ErrKeyVersion means a key rotation did not carry the next version.
	ErrKeyVersion = errors.New("relay: key version conflict")
	// ErrInvalidKeyUpdate means a key rotation is missing or has an unknown
	// device envelope.
	ErrInvalidKeyUpdate = errors.New("relay: invalid key update")
)

// Device is an authenticated sync client.
type Device struct {
	ID          string
	WorkspaceID string
	Name        string
	Platform    string
}

// Store is the relay's SQLite database. One store serves one workspace.
type Store struct {
	db        *mysqlite.DB
	workspace string
	path      string
	// seqMu serializes operation pushes and email schedule updates so a
	// schedule's base_seq check stays consistent with the newest sequence.
	seqMu sync.Mutex
}

// migration upgrades the relay schema to a version. Versions are recorded in
// SQLite's user_version pragma, so each upgrade runs once in order.
type migration struct {
	version    int
	statements []string
}

// migrations is append-only: add new versions at the end and never edit a
// released one. Version 1 is the baseline schema; existing databases without
// a user_version pass through it harmlessly because every statement is
// idempotent.
var migrations = []migration{
	{version: 1, statements: []string{
		"CREATE TABLE IF NOT EXISTS workspace (id TEXT PRIMARY KEY, created_at INTEGER NOT NULL)",
		"CREATE TABLE IF NOT EXISTS device (id TEXT PRIMARY KEY, workspace_id TEXT NOT NULL, name TEXT NOT NULL, platform TEXT NOT NULL, token_hash BLOB NOT NULL UNIQUE, created_at INTEGER NOT NULL, last_seen_at INTEGER NOT NULL, revoked_at INTEGER NOT NULL DEFAULT 0)",
		"CREATE TABLE IF NOT EXISTS op (seq INTEGER PRIMARY KEY AUTOINCREMENT, workspace_id TEXT NOT NULL, op_id TEXT NOT NULL, device_id TEXT NOT NULL, entity TEXT NOT NULL, entity_id TEXT NOT NULL, field TEXT NOT NULL, value TEXT NOT NULL, hlc TEXT NOT NULL, created_at INTEGER NOT NULL, UNIQUE(workspace_id, op_id))",
		"CREATE INDEX IF NOT EXISTS op_workspace_seq ON op(workspace_id, seq)",
		"CREATE TABLE IF NOT EXISTS blob (sha256 TEXT PRIMARY KEY, bytes INTEGER NOT NULL, created_at INTEGER NOT NULL)",
		"CREATE TABLE IF NOT EXISTS blob_ref (device_id TEXT NOT NULL, sha256 TEXT NOT NULL, updated_at INTEGER NOT NULL, PRIMARY KEY(device_id, sha256))",
		"CREATE INDEX IF NOT EXISTS blob_ref_sha ON blob_ref(sha256)",
		"CREATE TABLE IF NOT EXISTS snapshot (id TEXT PRIMARY KEY, workspace_id TEXT NOT NULL, seq INTEGER NOT NULL, blob_path TEXT NOT NULL, created_at INTEGER NOT NULL)",
		"CREATE TABLE IF NOT EXISTS pairing (id TEXT PRIMARY KEY, workspace_id TEXT NOT NULL, code_hash BLOB NOT NULL UNIQUE, initiator_device TEXT NOT NULL, initiator_public_key TEXT NOT NULL DEFAULT '', claimer_name TEXT NOT NULL DEFAULT '', claimer_platform TEXT NOT NULL DEFAULT '', claimer_public_key TEXT NOT NULL DEFAULT '', claim_token_hash BLOB, status TEXT NOT NULL, key_envelope TEXT NOT NULL DEFAULT '', expires_at INTEGER NOT NULL, confirmed_at INTEGER NOT NULL DEFAULT 0, completed_at INTEGER NOT NULL DEFAULT 0)",
		"CREATE INDEX IF NOT EXISTS pairing_code ON pairing(code_hash)",
		"CREATE INDEX IF NOT EXISTS pairing_claim ON pairing(claim_token_hash)",
	}},
	{version: 2, statements: []string{
		"ALTER TABLE device ADD COLUMN public_key TEXT NOT NULL DEFAULT ''",
		"ALTER TABLE device ADD COLUMN key_envelope TEXT NOT NULL DEFAULT ''",
		"ALTER TABLE workspace ADD COLUMN key_version INTEGER NOT NULL DEFAULT 1",
	}},
	{version: 3, statements: []string{
		"CREATE TABLE IF NOT EXISTS email_config (workspace_id TEXT PRIMARY KEY, enabled INTEGER NOT NULL DEFAULT 0, recipient TEXT NOT NULL DEFAULT '', content_mode TEXT NOT NULL DEFAULT 'generic', verified_at INTEGER NOT NULL DEFAULT 0, verify_hash BLOB, verify_expires_at INTEGER NOT NULL DEFAULT 0, updated_at INTEGER NOT NULL DEFAULT 0)",
		"CREATE TABLE IF NOT EXISTS email_reminder (workspace_id TEXT NOT NULL, reminder_id TEXT NOT NULL, todo_id TEXT NOT NULL, fire_at INTEGER NOT NULL, due_at INTEGER NOT NULL DEFAULT 0, timezone TEXT NOT NULL DEFAULT '', title TEXT NOT NULL DEFAULT '', body TEXT NOT NULL DEFAULT '', project TEXT NOT NULL DEFAULT '', status TEXT NOT NULL DEFAULT 'pending', updated_at INTEGER NOT NULL, PRIMARY KEY(workspace_id, reminder_id))",
		"CREATE INDEX IF NOT EXISTS email_reminder_due ON email_reminder(workspace_id, status, fire_at)",
		"CREATE TABLE IF NOT EXISTS email_delivery (id TEXT PRIMARY KEY, workspace_id TEXT NOT NULL, reminder_id TEXT NOT NULL, fire_at INTEGER NOT NULL, recipient TEXT NOT NULL, content_mode TEXT NOT NULL, title TEXT NOT NULL DEFAULT '', body TEXT NOT NULL DEFAULT '', project TEXT NOT NULL DEFAULT '', due_at INTEGER NOT NULL DEFAULT 0, timezone TEXT NOT NULL DEFAULT '', status TEXT NOT NULL DEFAULT 'pending', attempts INTEGER NOT NULL DEFAULT 0, last_error TEXT NOT NULL DEFAULT '', next_attempt_at INTEGER NOT NULL DEFAULT 0, created_at INTEGER NOT NULL, sent_at INTEGER NOT NULL DEFAULT 0, UNIQUE(workspace_id, reminder_id, fire_at))",
		"CREATE INDEX IF NOT EXISTS email_delivery_due ON email_delivery(workspace_id, status, next_attempt_at)",
	}},
	{version: 4, statements: []string{
		"CREATE TABLE IF NOT EXISTS wxpusher_config (workspace_id TEXT PRIMARY KEY, enabled INTEGER NOT NULL DEFAULT 0, spt TEXT NOT NULL DEFAULT '', content_mode TEXT NOT NULL DEFAULT 'generic', updated_at INTEGER NOT NULL DEFAULT 0)",
		"CREATE TABLE email_delivery_v4 (id TEXT PRIMARY KEY, workspace_id TEXT NOT NULL, channel TEXT NOT NULL DEFAULT 'email', reminder_id TEXT NOT NULL, fire_at INTEGER NOT NULL, recipient TEXT NOT NULL, content_mode TEXT NOT NULL, title TEXT NOT NULL DEFAULT '', body TEXT NOT NULL DEFAULT '', project TEXT NOT NULL DEFAULT '', due_at INTEGER NOT NULL DEFAULT 0, timezone TEXT NOT NULL DEFAULT '', status TEXT NOT NULL DEFAULT 'pending', attempts INTEGER NOT NULL DEFAULT 0, last_error TEXT NOT NULL DEFAULT '', next_attempt_at INTEGER NOT NULL DEFAULT 0, created_at INTEGER NOT NULL, sent_at INTEGER NOT NULL DEFAULT 0, UNIQUE(workspace_id, reminder_id, fire_at, channel))",
		"INSERT INTO email_delivery_v4(id, workspace_id, channel, reminder_id, fire_at, recipient, content_mode, title, body, project, due_at, timezone, status, attempts, last_error, next_attempt_at, created_at, sent_at) SELECT id, workspace_id, 'email', reminder_id, fire_at, recipient, content_mode, title, body, project, due_at, timezone, status, attempts, last_error, next_attempt_at, created_at, sent_at FROM email_delivery",
		"DROP TABLE email_delivery",
		"ALTER TABLE email_delivery_v4 RENAME TO email_delivery",
		"CREATE INDEX IF NOT EXISTS email_delivery_due ON email_delivery(workspace_id, status, next_attempt_at)",
	}},
}

func latestSchemaVersion() int {
	return migrations[len(migrations)-1].version
}

func (s *Store) schemaVersion(ctx context.Context) (int, error) {
	rows, err := s.db.Query(ctx, "PRAGMA user_version")
	if err != nil {
		return 0, err
	}
	if len(rows.Values) == 0 || len(rows.Values[0]) == 0 {
		return 0, nil
	}
	return int(asInt(rows.Values[0][0])), nil
}

// migrate upgrades the schema to the latest version and refuses databases
// written by a newer build.
func (s *Store) migrate(ctx context.Context) error {
	current, err := s.schemaVersion(ctx)
	if err != nil {
		return err
	}
	latest := latestSchemaVersion()
	if current > latest {
		return fmt.Errorf("relay: database schema version %d is newer than supported version %d", current, latest)
	}
	for _, m := range migrations {
		if m.version <= current {
			continue
		}
		stmts := make([]mysqlite.Statement, 0, len(m.statements)+1)
		for _, stmt := range m.statements {
			stmts = append(stmts, mysqlite.Statement{SQL: stmt})
		}
		stmts = append(stmts, mysqlite.Statement{SQL: fmt.Sprintf("PRAGMA user_version = %d", m.version)})
		if _, err := s.db.Transaction(ctx, stmts); err != nil {
			return fmt.Errorf("relay: migrate schema to version %d: %w", m.version, err)
		}
	}
	return nil
}

// OpenStore opens the relay database, migrates its schema and creates the
// single workspace when missing.
func OpenStore(ctx context.Context, path string) (*Store, error) {
	db, err := mysqlite.Open(ctx, path, mysqlite.OpenOptions{})
	if err != nil {
		return nil, err
	}
	s := &Store{db: db, path: path}
	if err := s.migrate(ctx); err != nil {
		_ = db.Close()
		return nil, err
	}
	rows, err := db.Query(ctx, "SELECT id FROM workspace LIMIT 1")
	if err != nil {
		_ = db.Close()
		return nil, err
	}
	if len(rows.Values) == 1 && len(rows.Values[0]) == 1 {
		s.workspace = asString(rows.Values[0][0])
		return s, nil
	}
	s.workspace = domain.NewID()
	if _, err := db.Execute(ctx, "INSERT INTO workspace(id, created_at) VALUES(?, ?)", s.workspace, time.Now().UnixMicro()); err != nil {
		_ = db.Close()
		return nil, err
	}
	return s, nil
}

// WorkspaceID is the workspace every device and operation belongs to.
func (s *Store) WorkspaceID() string { return s.workspace }

// BackupTo writes a copy of the database to path. It checkpoints the
// write-ahead log first, so the copy holds every committed write; writes that
// arrive during the copy stay in the log and are not part of this snapshot.
func (s *Store) BackupTo(ctx context.Context, path string) error {
	if s.path == "" || s.path == ":memory:" {
		return errors.New("relay: cannot back up an in-memory database")
	}
	if _, err := s.db.Execute(ctx, "PRAGMA wal_checkpoint(TRUNCATE)"); err != nil {
		return err
	}
	data, err := os.ReadFile(s.path)
	if err != nil {
		return err
	}
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, data, 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, path)
}

// Close closes the database.
func (s *Store) Close() error { return s.db.Close() }

// DeviceCount reports how many devices have been registered.
func (s *Store) DeviceCount(ctx context.Context) (int, error) {
	rows, err := s.db.Query(ctx, "SELECT COUNT(*) FROM device")
	if err != nil {
		return 0, err
	}
	if len(rows.Values) == 0 || len(rows.Values[0]) == 0 {
		return 0, nil
	}
	return int(asInt(rows.Values[0][0])), nil
}

// AddDevice registers a device and stores only the SHA-256 of its token.
func (s *Store) AddDevice(ctx context.Context, name, platform, token string) (Device, error) {
	token = strings.TrimSpace(token)
	if token == "" {
		return Device{}, errors.New("relay: empty device token")
	}
	if name == "" {
		name = "device"
	}
	if platform == "" {
		platform = "unknown"
	}
	id := domain.NewID()
	now := time.Now().UnixMicro()
	sum := sha256.Sum256([]byte(token))
	if _, err := s.db.Execute(ctx,
		"INSERT INTO device(id, workspace_id, name, platform, token_hash, created_at, last_seen_at, revoked_at) VALUES(?, ?, ?, ?, ?, ?, ?, 0)",
		id, s.workspace, name, platform, sum[:], now, now); err != nil {
		return Device{}, err
	}
	return Device{ID: id, WorkspaceID: s.workspace, Name: name, Platform: platform}, nil
}

// Authenticate resolves a bearer token to a live device.
func (s *Store) Authenticate(ctx context.Context, token string) (Device, error) {
	if token == "" {
		return Device{}, ErrUnauthorized
	}
	sum := sha256.Sum256([]byte(token))
	rows, err := s.db.Query(ctx,
		"SELECT id, workspace_id, name, platform, revoked_at FROM device WHERE token_hash = ?", sum[:])
	if err != nil {
		return Device{}, err
	}
	if len(rows.Values) != 1 || len(rows.Values[0]) < 5 {
		return Device{}, ErrUnauthorized
	}
	r := rows.Values[0]
	if asInt(r[4]) != 0 {
		return Device{}, ErrForbidden
	}
	device := Device{ID: asString(r[0]), WorkspaceID: asString(r[1]), Name: asString(r[2]), Platform: asString(r[3])}
	if _, err := s.db.Execute(ctx, "UPDATE device SET last_seen_at = ? WHERE id = ?", time.Now().UnixMicro(), device.ID); err != nil {
		return Device{}, err
	}
	return device, nil
}

// RevokeDevice stops a device from syncing without deleting its data.
func (s *Store) RevokeDevice(ctx context.Context, id string) error {
	if id == "" {
		return errors.New("relay: empty device id")
	}
	now := time.Now().UnixMicro()
	stmts := []mysqlite.Statement{
		{SQL: "UPDATE device SET revoked_at = ?, key_envelope = '' WHERE id = ? AND revoked_at = 0", Args: []any{now, id}},
		// A revoked device stops holding attachments for the workspace.
		{SQL: "DELETE FROM blob_ref WHERE device_id = ?", Args: []any{id}},
	}
	_, err := s.db.Transaction(ctx, stmts)
	return err
}

// RenameDevice changes a workspace device's display name.
func (s *Store) RenameDevice(ctx context.Context, id, name string) error {
	if id == "" {
		return errors.New("relay: empty device id")
	}
	res, err := s.db.Execute(ctx,
		"UPDATE device SET name = ? WHERE id = ? AND workspace_id = ?",
		name, id, s.workspace)
	if err != nil {
		return err
	}
	if res.Changes == 0 {
		return ErrNotFound
	}
	return nil
}

// DeviceKey returns the workspace key version and the sealed keyring
// envelope addressed to this device.
func (s *Store) DeviceKey(ctx context.Context, deviceID string) (int, string, error) {
	rows, err := s.db.Query(ctx,
		"SELECT w.key_version, d.key_envelope FROM workspace w JOIN device d ON d.workspace_id = w.id WHERE w.id = ? AND d.id = ?",
		s.workspace, deviceID)
	if err != nil {
		return 0, "", err
	}
	if len(rows.Values) == 0 || len(rows.Values[0]) < 2 {
		return 0, "", ErrNotFound
	}
	return int(asInt(rows.Values[0][0])), asString(rows.Values[0][1]), nil
}

// RotateWorkspaceKey advances the workspace key version and stores a fresh
// envelope for every active device that has a public key.
func (s *Store) RotateWorkspaceKey(ctx context.Context, version int, envelopes map[string]string) error {
	if version <= 0 {
		return fmt.Errorf("%w: invalid key version", ErrInvalidKeyUpdate)
	}
	rows, err := s.db.Query(ctx, "SELECT key_version FROM workspace WHERE id = ?", s.workspace)
	if err != nil {
		return err
	}
	if len(rows.Values) == 0 || len(rows.Values[0]) == 0 {
		return ErrNotFound
	}
	current := int(asInt(rows.Values[0][0]))
	if version != current+1 {
		return ErrKeyVersion
	}
	devices, err := s.db.Query(ctx,
		"SELECT id, public_key FROM device WHERE workspace_id = ? AND revoked_at = 0", s.workspace)
	if err != nil {
		return err
	}
	active := make(map[string]string, len(devices.Values))
	for _, r := range devices.Values {
		if len(r) < 2 {
			continue
		}
		active[asString(r[0])] = asString(r[1])
	}
	for id, envelope := range envelopes {
		if _, ok := active[id]; !ok {
			return fmt.Errorf("%w: unknown device %s", ErrInvalidKeyUpdate, id)
		}
		if strings.TrimSpace(envelope) == "" {
			return fmt.Errorf("%w: empty envelope for device %s", ErrInvalidKeyUpdate, id)
		}
		if len(envelope) > maxKeyEnvelopeSize {
			return fmt.Errorf("%w: envelope too large for device %s", ErrInvalidKeyUpdate, id)
		}
	}
	for id, pub := range active {
		if pub == "" {
			continue
		}
		if _, ok := envelopes[id]; !ok {
			return fmt.Errorf("%w: missing envelope for device %s", ErrInvalidKeyUpdate, id)
		}
	}
	stmts := []mysqlite.Statement{
		{SQL: "UPDATE workspace SET key_version = ? WHERE id = ?", Args: []any{version, s.workspace}},
	}
	for id, envelope := range envelopes {
		stmts = append(stmts, mysqlite.Statement{
			SQL:  "UPDATE device SET key_envelope = ? WHERE id = ? AND workspace_id = ? AND revoked_at = 0",
			Args: []any{envelope, id, s.workspace},
		})
	}
	_, err = s.db.Transaction(ctx, stmts)
	return err
}

// PushOps validates and stores operations from one device. It returns the
// assigned sequence for each accepted operation, or the existing one when a
// retry repeats an operation id.
func (s *Store) PushOps(ctx context.Context, device Device, ops []protocol.Op) (protocol.PushResult, error) {
	s.seqMu.Lock()
	defer s.seqMu.Unlock()
	result := protocol.PushResult{Accepted: []protocol.OpSeq{}, Rejected: []protocol.Rejection{}}
	stmts := make([]mysqlite.Statement, 0, len(ops))
	valid := make([]protocol.Op, 0, len(ops))
	for _, op := range ops {
		if err := validateOp(op); err != nil {
			result.Rejected = append(result.Rejected, protocol.Rejection{ID: op.ID, Reason: "invalid_op"})
			continue
		}
		op.DeviceID = device.ID
		valid = append(valid, op)
		stmts = append(stmts, mysqlite.Statement{
			SQL:  "INSERT INTO op(workspace_id, op_id, device_id, entity, entity_id, field, value, hlc, created_at) VALUES(?, ?, ?, ?, ?, ?, ?, ?, ?) ON CONFLICT(workspace_id, op_id) DO NOTHING",
			Args: []any{s.workspace, op.ID, op.DeviceID, op.Entity, op.EntityID, op.Field, op.Value, op.HLC, op.CreatedAt},
		})
	}
	if len(stmts) > 0 {
		if _, err := s.db.Transaction(ctx, stmts); err != nil {
			return result, err
		}
		for _, op := range valid {
			rows, err := s.db.Query(ctx, "SELECT seq FROM op WHERE workspace_id = ? AND op_id = ?", s.workspace, op.ID)
			if err != nil {
				return result, err
			}
			if len(rows.Values) != 1 || len(rows.Values[0]) != 1 {
				return result, fmt.Errorf("relay: stored op %s is missing", op.ID)
			}
			result.Accepted = append(result.Accepted, protocol.OpSeq{ID: op.ID, Seq: asInt(rows.Values[0][0])})
		}
	}
	return result, nil
}

// PullOps returns operations after since, oldest first, with one extra row
// read to report whether more remain.
func (s *Store) PullOps(ctx context.Context, since int64, limit int) (protocol.PullResult, error) {
	rows, err := s.db.Query(ctx, "SELECT seq, op_id, device_id, entity, entity_id, field, value, hlc, created_at FROM op WHERE workspace_id = ? AND seq > ? ORDER BY seq ASC LIMIT ?", s.workspace, since, limit+1)
	if err != nil {
		return protocol.PullResult{}, err
	}
	out := protocol.PullResult{Ops: make([]protocol.Op, 0, len(rows.Values)), Next: since}
	hasMore := len(rows.Values) > limit
	if hasMore {
		rows.Values = rows.Values[:limit]
	}
	for _, r := range rows.Values {
		if len(r) < 9 {
			return protocol.PullResult{}, errors.New("relay: malformed op row")
		}
		out.Ops = append(out.Ops, protocol.Op{
			ID: asString(r[1]), DeviceID: asString(r[2]), Entity: asString(r[3]),
			EntityID: asString(r[4]), Field: asString(r[5]), Value: asString(r[6]),
			HLC: asString(r[7]), CreatedAt: asInt(r[8]), ServerSeq: asInt(r[0]),
		})
		out.Next = asInt(r[0])
	}
	out.HasMore = hasMore
	return out, nil
}

// RecordBlob remembers a blob's size after its file was written.
// SnapshotInfo points at the workspace's latest snapshot file.
type SnapshotInfo struct {
	Seq       int64
	Path      string
	CreatedAt int64
}

// MaxOpSeq is the newest operation sequence in the workspace, or 0.
func (s *Store) MaxOpSeq(ctx context.Context) (int64, error) {
	rows, err := s.db.Query(ctx, "SELECT COALESCE(MAX(seq), 0) FROM op WHERE workspace_id = ?", s.workspace)
	if err != nil {
		return 0, err
	}
	if len(rows.Values) == 0 || len(rows.Values[0]) == 0 {
		return 0, nil
	}
	return asInt(rows.Values[0][0]), nil
}

// LatestSnapshot returns the workspace's snapshot, or ErrNotFound when no
// device has uploaded one.
func (s *Store) LatestSnapshot(ctx context.Context) (SnapshotInfo, error) {
	rows, err := s.db.Query(ctx, "SELECT seq, blob_path, created_at FROM snapshot WHERE workspace_id = ?", s.workspace)
	if err != nil {
		return SnapshotInfo{}, err
	}
	if len(rows.Values) == 0 || len(rows.Values[0]) != 3 {
		return SnapshotInfo{}, ErrNotFound
	}
	return SnapshotInfo{
		Seq:       asInt(rows.Values[0][0]),
		Path:      asString(rows.Values[0][1]),
		CreatedAt: asInt(rows.Values[0][2]),
	}, nil
}

// DeleteOpsThrough removes the operations a snapshot covers. It returns how
// many were removed. A device that has not pulled past the snapshot must
// adopt it instead.
func (s *Store) DeleteOpsThrough(ctx context.Context, seq int64) (int64, error) {
	res, err := s.db.Execute(ctx, "DELETE FROM op WHERE workspace_id = ? AND seq <= ?", s.workspace, seq)
	if err != nil {
		return 0, err
	}
	return res.Changes, nil
}

// SaveSnapshot records a snapshot file and returns the file it replaced.
// An upload older than the stored snapshot is refused so a device that has
// been offline cannot roll the workspace's snapshot back.
func (s *Store) SaveSnapshot(ctx context.Context, seq int64, path string) (string, error) {
	previous := ""
	rows, err := s.db.Query(ctx, "SELECT blob_path FROM snapshot WHERE workspace_id = ?", s.workspace)
	if err != nil {
		return "", err
	}
	if len(rows.Values) > 0 && len(rows.Values[0]) > 0 {
		previous = asString(rows.Values[0][0])
	}
	res, err := s.db.Execute(ctx,
		"INSERT INTO snapshot(id, workspace_id, seq, blob_path, created_at) VALUES(?, ?, ?, ?, ?) "+
			"ON CONFLICT(id) DO UPDATE SET seq = excluded.seq, blob_path = excluded.blob_path, created_at = excluded.created_at "+
			"WHERE excluded.seq >= snapshot.seq",
		s.workspace, s.workspace, seq, path, time.Now().UnixMicro())
	if err != nil {
		return "", err
	}
	if res.Changes == 0 {
		return "", ErrSnapshotStale
	}
	return previous, nil
}

func (s *Store) RecordBlob(ctx context.Context, sha string, size int64) error {
	if sha == "" {
		return errors.New("relay: empty blob hash")
	}
	_, err := s.db.Execute(ctx,
		"INSERT INTO blob(sha256, bytes, created_at) VALUES(?, ?, ?) ON CONFLICT(sha256) DO NOTHING",
		sha, size, time.Now().UnixMicro())
	return err
}

// BlobCount is the number of stored attachment blobs.
func (s *Store) BlobCount(ctx context.Context) (int, error) {
	rows, err := s.db.Query(ctx, "SELECT COUNT(*) FROM blob")
	if err != nil {
		return 0, err
	}
	if len(rows.Values) == 0 || len(rows.Values[0]) == 0 {
		return 0, nil
	}
	return int(asInt(rows.Values[0][0])), nil
}

// BlobBytes is the attachment storage this workspace uses.
func (s *Store) BlobBytes(ctx context.Context) (int64, error) {
	rows, err := s.db.Query(ctx, "SELECT COALESCE(SUM(bytes), 0) FROM blob")
	if err != nil {
		return 0, err
	}
	if len(rows.Values) == 0 || len(rows.Values[0]) == 0 {
		return 0, nil
	}
	return asInt(rows.Values[0][0]), nil
}

// ReplaceBlobRefs records the attachments a device still holds, replacing
// its previous set. It is how the relay learns which blobs are in use
// without reading todo semantics.
func (s *Store) ReplaceBlobRefs(ctx context.Context, deviceID string, shas []string) error {
	now := time.Now().UnixMicro()
	stmts := []mysqlite.Statement{{SQL: "DELETE FROM blob_ref WHERE device_id = ?", Args: []any{deviceID}}}
	seen := make(map[string]bool, len(shas))
	for _, sha := range shas {
		if sha == "" || seen[sha] {
			continue
		}
		seen[sha] = true
		stmts = append(stmts, mysqlite.Statement{
			SQL:  "INSERT INTO blob_ref(device_id, sha256, updated_at) VALUES(?, ?, ?) ON CONFLICT(device_id, sha256) DO UPDATE SET updated_at = excluded.updated_at",
			Args: []any{deviceID, sha, now},
		})
	}
	_, err := s.db.Transaction(ctx, stmts)
	return err
}

// PruneBlobs deletes the attachment metadata of blobs created before
// olderThan that no device references, and returns their hashes so the
// caller can remove the files.
func (s *Store) PruneBlobs(ctx context.Context, olderThan int64) ([]string, error) {
	rows, err := s.db.Query(ctx,
		"SELECT sha256 FROM blob WHERE created_at < ? AND NOT EXISTS (SELECT 1 FROM blob_ref WHERE blob_ref.sha256 = blob.sha256)",
		olderThan)
	if err != nil {
		return nil, err
	}
	shas := make([]string, 0, len(rows.Values))
	stmts := make([]mysqlite.Statement, 0, len(rows.Values))
	for _, r := range rows.Values {
		sha := asString(r[0])
		shas = append(shas, sha)
		stmts = append(stmts, mysqlite.Statement{SQL: "DELETE FROM blob WHERE sha256 = ?", Args: []any{sha}})
	}
	if len(stmts) > 0 {
		if _, err := s.db.Transaction(ctx, stmts); err != nil {
			return nil, err
		}
	}
	return shas, nil
}

func validateOp(op protocol.Op) error {
	if op.ID == "" || len(op.ID) > 128 {
		return errors.New("invalid op id")
	}
	switch op.Entity {
	case "project", "todo", "comment", "reminder", "attachment":
	default:
		return fmt.Errorf("invalid entity %q", op.Entity)
	}
	if op.EntityID == "" || len(op.EntityID) > 128 {
		return errors.New("invalid entity id")
	}
	if op.Field == "" || len(op.Field) > 64 {
		return errors.New("invalid field")
	}
	if len(op.Value) == 0 || len(op.Value) > 1<<20 {
		return errors.New("invalid value size")
	}
	if !json.Valid([]byte(op.Value)) {
		return errors.New("value is not JSON")
	}
	if op.CreatedAt < 0 {
		return errors.New("invalid created_at")
	}
	if !validHLC(op.HLC) {
		return fmt.Errorf("invalid hlc %q", op.HLC)
	}
	return nil
}

func validHLC(v string) bool {
	parts := strings.SplitN(v, ".", 3)
	if len(parts) != 3 || parts[2] == "" {
		return false
	}
	wall, err := strconv.ParseInt(parts[0], 10, 64)
	if err != nil || wall <= 0 {
		return false
	}
	_, err = strconv.ParseUint(parts[1], 10, 32)
	return err == nil
}

func asString(v any) string {
	switch x := v.(type) {
	case string:
		return x
	case []byte:
		return string(x)
	case nil:
		return ""
	default:
		return fmt.Sprint(x)
	}
}

func asInt(v any) int64 {
	switch x := v.(type) {
	case int64:
		return x
	case float64:
		return int64(x)
	case string:
		n, _ := strconv.ParseInt(x, 10, 64)
		return n
	case []byte:
		n, _ := strconv.ParseInt(string(x), 10, 64)
		return n
	default:
		return 0
	}
}

func blobHash(data []byte) string {
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:])
}
