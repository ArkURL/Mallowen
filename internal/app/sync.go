package app

import (
	"context"
	"errors"
	"fmt"
	"net/http"

	"github.com/arkurl/Mallowen/internal/syncer"
)

// SyncResult counts what one sync pass exchanged.
type SyncResult struct {
	Pushed   int
	Pulled   int
	Rejected int
	Adopted  bool
}

// SyncOnce exchanges operations and reloads the visible data when a pull
// changed it. It does not schedule itself; the window calls it on launch,
// after a debounced write, or from the sync settings.
func (a *App) SyncOnce(ctx context.Context, client *syncer.Client) (SyncResult, error) {
	result, err := a.SyncExchange(ctx, client)
	if err != nil {
		return result, err
	}
	if result.Pulled > 0 || result.Adopted {
		if err := a.Reload(ctx); err != nil {
			return result, err
		}
		if err := a.MergeInboxes(ctx); err != nil {
			return result, err
		}
	}
	return result, nil
}

// SyncExchange pushes and pulls operations without touching the App's
// visible copies, so it may run off the UI thread. The caller reloads once
// the exchange is done.
func (a *App) SyncExchange(ctx context.Context, client *syncer.Client) (SyncResult, error) {
	var result SyncResult
	adopted, err := a.bootstrapSnapshot(ctx, client)
	if err != nil {
		return result, err
	}
	result.Adopted = adopted
	for {
		pending, err := a.store.PendingOps(ctx, 200)
		if err != nil {
			return result, err
		}
		if len(pending) == 0 {
			break
		}
		pushed, err := client.PushOps(ctx, pending)
		if err != nil {
			return result, err
		}
		pendingIDs := make(map[string]bool, len(pending))
		for _, op := range pending {
			pendingIDs[op.ID] = true
		}
		for _, accepted := range pushed.Accepted {
			if !pendingIDs[accepted.ID] {
				return result, fmt.Errorf("sync: server accepted unknown op %s", accepted.ID)
			}
			if err := a.store.MarkOpPushed(ctx, accepted.ID, accepted.Seq); err != nil {
				return result, err
			}
			result.Pushed++
		}
		result.Rejected += len(pushed.Rejected)
		if len(pushed.Rejected) > 0 {
			return result, fmt.Errorf("sync: %d operations were rejected", len(pushed.Rejected))
		}
		if len(pushed.Accepted) == 0 {
			return result, fmt.Errorf("sync: server accepted no operations")
		}
	}

	cursor, err := a.store.SyncCursor(ctx)
	if err != nil {
		return result, err
	}
	// A snapshot can replace the tail this device would have pulled when
	// another device compacted the log. Allow a few rounds under churn.
	recoveries := 0
	for {
		previous := cursor
		pulled, err := client.PullOps(ctx, cursor, 500)
		if err != nil {
			if isSnapshotRequired(err) && recoveries < 3 {
				recoveries++
				seq, adoptErr := a.adoptSnapshot(ctx, client)
				if adoptErr != nil {
					return result, adoptErr
				}
				result.Adopted = true
				cursor = seq
				continue
			}
			return result, err
		}
		if len(pulled.Ops) > 0 {
			if err := a.store.ApplyRemoteOps(ctx, syncer.DomainOps(pulled)); err != nil {
				return result, err
			}
			result.Pulled += len(pulled.Ops)
		}
		if pulled.Next < previous {
			return result, fmt.Errorf("sync: cursor went backwards from %d to %d", previous, pulled.Next)
		}
		if pulled.Next != previous {
			if err := a.store.SetSyncCursor(ctx, pulled.Next); err != nil {
				return result, err
			}
			cursor = pulled.Next
		}
		if !pulled.HasMore {
			break
		}
		if pulled.Next == previous {
			return result, fmt.Errorf("sync: server returned more operations without advancing")
		}
	}
	if err := a.syncBlobs(ctx, client); err != nil {
		return result, err
	}
	// A snapshot only speeds up a new device; the operations are already on
	// the relay, so a failed upload does not fail the sync.
	_ = a.uploadSnapshot(ctx, client)
	return result, nil
}

// syncBlobs uploads local attachment bytes and fills in missing remote ones.
// A blob the relay no longer has is left for the UI's placeholder.
func (a *App) syncBlobs(ctx context.Context, client *syncer.Client) error {
	if a.attachments == nil {
		return nil
	}
	list, err := a.store.ListAttachments(ctx)
	if err != nil {
		return err
	}
	referenced := make([]string, 0, len(list))
	for _, meta := range list {
		if meta.Sha256 == "" {
			continue
		}
		referenced = append(referenced, meta.Sha256)
		if a.attachments.Has(meta.Sha256) {
			if a.blobIsKnown(meta.Sha256) {
				continue
			}
			present, err := client.HasBlob(ctx, meta.Sha256)
			if err != nil {
				return err
			}
			if present {
				a.markBlobKnown(meta.Sha256)
				continue
			}
			_, data, err := a.attachments.Get(ctx, meta.ID)
			if err != nil {
				return fmt.Errorf("read attachment %s: %w", meta.ID, err)
			}
			if err := client.PutBlob(ctx, meta.Sha256, data); err != nil {
				var api *syncer.APIError
				if errors.As(err, &api) && api.StatusCode == http.StatusRequestEntityTooLarge {
					continue
				}
				return err
			}
			a.markBlobKnown(meta.Sha256)
			continue
		}
		data, err := client.GetBlob(ctx, meta.Sha256)
		if err != nil {
			var api *syncer.APIError
			if errors.As(err, &api) && api.StatusCode == 404 {
				a.forgetBlob(meta.Sha256)
				continue
			}
			return err
		}
		if err := a.attachments.PutBlob(meta.Sha256, data); err != nil {
			return err
		}
		a.markBlobKnown(meta.Sha256)
	}
	// Tell the relay what this device still holds so it can prune the rest.
	return client.RetainBlobs(ctx, referenced)
}

// blobIsKnown reports whether this app already confirmed the relay holds the
// hash, so the next sync can skip its HEAD request.
func (a *App) blobIsKnown(sha string) bool {
	a.blobMu.Lock()
	defer a.blobMu.Unlock()
	return a.blobKnown[sha]
}

func (a *App) markBlobKnown(sha string) {
	a.blobMu.Lock()
	if a.blobKnown == nil {
		a.blobKnown = map[string]bool{}
	}
	a.blobKnown[sha] = true
	a.blobMu.Unlock()
}

func (a *App) forgetBlob(sha string) {
	a.blobMu.Lock()
	delete(a.blobKnown, sha)
	a.blobMu.Unlock()
}

func (a *App) clearBlobCache() {
	a.blobMu.Lock()
	a.blobKnown = nil
	a.blobMu.Unlock()
}

// ResetBlobCache forgets which attachment hashes the relay confirmed, so the
// next sync checks the relay again. Key rotation changes the blob names.
func (a *App) ResetBlobCache() { a.clearBlobCache() }
