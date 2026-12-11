package app

import (
	"context"
	"testing"
)

func TestRebaseSyncReuploadsData(t *testing.T) {
	ctx := context.Background()
	a := newTestApp(t)
	id, err := a.AddTodo(ctx, "rebase me", "")
	if err != nil {
		t.Fatal(err)
	}
	pending, err := a.store.PendingOps(ctx, 100)
	if err != nil {
		t.Fatal(err)
	}
	if len(pending) == 0 {
		t.Fatal("no pending operations")
	}
	for i, op := range pending {
		if err := a.store.MarkOpPushed(ctx, op.ID, int64(i+1)); err != nil {
			t.Fatal(err)
		}
	}
	if err := a.store.SetSyncCursor(ctx, 42); err != nil {
		t.Fatal(err)
	}

	if err := a.RebaseSync(ctx); err != nil {
		t.Fatal(err)
	}
	if got := a.Todo(id); got == nil || got.Title != "rebase me" {
		t.Fatalf("todo after rebase = %+v", got)
	}
	pending, err = a.store.PendingOps(ctx, 100)
	if err != nil {
		t.Fatal(err)
	}
	if len(pending) == 0 {
		t.Fatal("rebase left nothing to upload")
	}
	if cursor, err := a.store.SyncCursor(ctx); err != nil || cursor != 0 {
		t.Fatalf("cursor after rebase = %d, %v", cursor, err)
	}
}
