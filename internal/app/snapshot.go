package app

import (
	"bytes"
	"compress/gzip"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"

	"github.com/arkurl/Mallowen/internal/domain"
	"github.com/arkurl/Mallowen/internal/syncer"
)

const (
	// snapshotVersion is the sync snapshot layout this build reads and writes.
	snapshotVersion = 1
	// maxSnapshotBytes caps the decompressed snapshot a device will read.
	maxSnapshotBytes = 256 << 20
)

// snapshotInterval is how many operations may pile up after the relay's
// snapshot before this device writes a new one. Tests lower it.
var snapshotInterval int64 = 2000

// snapshotPayload is the row set a sync snapshot carries. Attachment bytes
// stay out of it; they travel through the blob endpoints.
type snapshotPayload struct {
	Version     int                 `json:"version"`
	Seq         int64               `json:"seq"`
	Projects    []domain.Project    `json:"projects"`
	Todos       []domain.Todo       `json:"todos"`
	Comments    []domain.Comment    `json:"comments"`
	Reminders   []domain.Reminder   `json:"reminders"`
	Attachments []domain.Attachment `json:"attachments"`
}

func encodeSnapshot(p snapshotPayload) ([]byte, error) {
	raw, err := json.Marshal(p)
	if err != nil {
		return nil, err
	}
	var buf bytes.Buffer
	zw := gzip.NewWriter(&buf)
	if _, err := zw.Write(raw); err != nil {
		return nil, err
	}
	if err := zw.Close(); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

func decodeSnapshot(data []byte, seq int64) (snapshotPayload, error) {
	zr, err := gzip.NewReader(bytes.NewReader(data))
	if err != nil {
		return snapshotPayload{}, fmt.Errorf("invalid snapshot: %w", err)
	}
	defer zr.Close()
	raw, err := io.ReadAll(io.LimitReader(zr, maxSnapshotBytes))
	if err != nil {
		return snapshotPayload{}, fmt.Errorf("invalid snapshot: %w", err)
	}
	var p snapshotPayload
	if err := json.Unmarshal(raw, &p); err != nil {
		return snapshotPayload{}, fmt.Errorf("invalid snapshot: %w", err)
	}
	if p.Version != snapshotVersion {
		return snapshotPayload{}, fmt.Errorf("unsupported snapshot version %d", p.Version)
	}
	if p.Seq != seq {
		return snapshotPayload{}, fmt.Errorf("snapshot covers %d but the relay reported %d", p.Seq, seq)
	}
	if len(p.Projects) == 0 {
		return snapshotPayload{}, fmt.Errorf("snapshot has no projects")
	}
	return p, nil
}

// localEmpty reports whether this device holds nothing but its own Inbox, so
// a snapshot from the relay can replace it without losing local work.
func (a *App) localEmpty(ctx context.Context) (bool, error) {
	projects, err := a.store.ListProjects(ctx)
	if err != nil {
		return false, err
	}
	for _, p := range projects {
		if !isInboxName(p.Name) {
			return false, nil
		}
	}
	todos, err := a.store.ListAllTodos(ctx)
	if err != nil {
		return false, err
	}
	return len(todos) == 0, nil
}

// applySnapshot replaces the local rows with a downloaded snapshot and sets
// the cursor, so the next pull starts after it. The rows are adopted as they
// are: the device keeps no operations for them, since the relay already has
// that history.
func (a *App) applySnapshot(ctx context.Context, snap syncer.Snapshot) error {
	p, err := decodeSnapshot(snap.Data, snap.Seq)
	if err != nil {
		return err
	}
	rows := dataSnapshot{
		Projects: p.Projects, Todos: p.Todos, Comments: p.Comments,
		Reminders: p.Reminders, Attachments: p.Attachments,
	}
	if err := validateRows(rows); err != nil {
		return err
	}
	if err := a.store.ReplaceAll(ctx, rows.Projects, rows.Todos, rows.Comments, rows.Reminders, rows.Attachments); err != nil {
		return err
	}
	if err := a.store.SetSyncCursor(ctx, snap.Seq); err != nil {
		return err
	}
	a.SelectedTodo = ""
	return nil
}

// bootstrapSnapshot replaces an empty database with the relay's snapshot, so
// a new device does not replay the whole operation log. It reports whether
// it replaced anything.
func (a *App) bootstrapSnapshot(ctx context.Context, client *syncer.Client) (bool, error) {
	cursor, err := a.store.SyncCursor(ctx)
	if err != nil || cursor != 0 {
		return false, err
	}
	empty, err := a.localEmpty(ctx)
	if err != nil || !empty {
		return false, err
	}
	snap, err := client.Snapshot(ctx)
	if err != nil {
		if isMissing(err) {
			return false, nil
		}
		return false, err
	}
	// A snapshot is only an optimization: when it cannot be read, fall back
	// to replaying the operation log instead of blocking the device.
	if err := a.applySnapshot(ctx, snap); err != nil {
		return false, nil
	}
	return true, nil
}

// adoptSnapshot replaces the local rows after the relay compacted operations
// this device had not pulled. Any local changes were pushed before the pull,
// so the following pull replays them over the snapshot.
func (a *App) adoptSnapshot(ctx context.Context, client *syncer.Client) (int64, error) {
	snap, err := client.Snapshot(ctx)
	if err != nil {
		return 0, err
	}
	if err := a.applySnapshot(ctx, snap); err != nil {
		return 0, err
	}
	return snap.Seq, nil
}

// uploadSnapshot sends this device's rows when the relay has no snapshot or
// one far behind. A failure only costs the next device a slow first sync, so
// the caller ignores it.
func (a *App) uploadSnapshot(ctx context.Context, client *syncer.Client) error {
	cursor, err := a.store.SyncCursor(ctx)
	if err != nil || cursor <= 0 {
		return err
	}
	last, err := client.SnapshotSeq(ctx)
	if err != nil {
		if !isMissing(err) {
			return err
		}
		last = 0
	}
	if last > 0 && cursor-last < snapshotInterval {
		return nil
	}
	return a.writeSnapshot(ctx, client, cursor)
}

// RebuildSnapshot uploads the current rows regardless of how many operations
// piled up since the relay's last snapshot.
func (a *App) RebuildSnapshot(ctx context.Context, client *syncer.Client) error {
	cursor, err := a.store.SyncCursor(ctx)
	if err != nil {
		return err
	}
	if cursor <= 0 {
		return errors.New("sync: nothing to snapshot yet")
	}
	return a.writeSnapshot(ctx, client, cursor)
}

func (a *App) writeSnapshot(ctx context.Context, client *syncer.Client, seq int64) error {
	rows, err := loadSnapshot(ctx, a.store)
	if err != nil {
		return err
	}
	data, err := encodeSnapshot(snapshotPayload{
		Version: snapshotVersion, Seq: seq,
		Projects: rows.Projects, Todos: rows.Todos, Comments: rows.Comments,
		Reminders: rows.Reminders, Attachments: rows.Attachments,
	})
	if err != nil {
		return err
	}
	return client.PutSnapshot(ctx, seq, data)
}

func isMissing(err error) bool {
	var api *syncer.APIError
	return errors.As(err, &api) && api.StatusCode == http.StatusNotFound
}

func isSnapshotRequired(err error) bool {
	var api *syncer.APIError
	return errors.As(err, &api) && api.StatusCode == http.StatusGone
}
