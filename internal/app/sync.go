package app

import (
	"context"
	"fmt"

	"github.com/arkurl/Mallowen/internal/syncer"
)

// SyncResult counts what one sync pass exchanged.
type SyncResult struct {
	Pushed   int
	Pulled   int
	Rejected int
}

// SyncOnce pushes pending local operations and pulls remote operations after
// the stored cursor. It does not schedule itself; the window can call it on
// launch, on foreground, after a debounced write, or from the sync settings.
func (a *App) SyncOnce(ctx context.Context, client *syncer.Client) (SyncResult, error) {
	var result SyncResult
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
	for {
		previous := cursor
		pulled, err := client.PullOps(ctx, cursor, 500)
		if err != nil {
			return result, err
		}
		if len(pulled.Ops) > 0 {
			if err := a.store.ApplyRemoteOps(ctx, pulled.DomainOps()); err != nil {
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
	if result.Pulled > 0 {
		if err := a.Reload(ctx); err != nil {
			return result, err
		}
	}
	return result, nil
}
