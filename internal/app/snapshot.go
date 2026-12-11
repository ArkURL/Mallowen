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
	// snapshotEvery is how many operations may pile up after the relay's
	// snapshot before this device writes a new one.
	snapshotEvery = 2000
	// maxSnapshotBytes caps the decompressed snapshot a device will read.
	maxSnapshotBytes = 256 << 20
)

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

// bootstrapSnapshot replaces an empty database with the relay's snapshot, so
// a new device does not replay the whole operation log. It reports whether
// it replaced anything. The rows are adopted as they are: the device keeps
// no operations for them, since the relay already has that history.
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
	p, err := decodeSnapshot(snap.Data, snap.Seq)
	if err != nil {
		return false, nil
	}
	rows := dataSnapshot{
		Projects: p.Projects, Todos: p.Todos, Comments: p.Comments,
		Reminders: p.Reminders, Attachments: p.Attachments,
	}
	if err := validateRows(rows); err != nil {
		return false, nil
	}
	if err := a.store.ReplaceAll(ctx, rows.Projects, rows.Todos, rows.Comments, rows.Reminders, rows.Attachments); err != nil {
		return false, err
	}
	if err := a.store.SetSyncCursor(ctx, snap.Seq); err != nil {
		return false, err
	}
	a.SelectedTodo = ""
	return true, nil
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
	if last > 0 && cursor-last < snapshotEvery {
		return nil
	}
	rows, err := loadSnapshot(ctx, a.store)
	if err != nil {
		return err
	}
	data, err := encodeSnapshot(snapshotPayload{
		Version: snapshotVersion, Seq: cursor,
		Projects: rows.Projects, Todos: rows.Todos, Comments: rows.Comments,
		Reminders: rows.Reminders, Attachments: rows.Attachments,
	})
	if err != nil {
		return err
	}
	return client.PutSnapshot(ctx, cursor, data)
}

func isMissing(err error) bool {
	var api *syncer.APIError
	return errors.As(err, &api) && api.StatusCode == http.StatusNotFound
}
