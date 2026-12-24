//go:build darwin || windows || linux

package main

import (
	"context"
	"path/filepath"
	"testing"
	"time"

	"github.com/arkurl/Mallowen/internal/app"
	"github.com/arkurl/Mallowen/internal/store/sqlite"
)

func TestExternalWriteNotifiesWatcher(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "external.db")
	st, err := sqlite.Open(ctx, path)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })
	a, err := app.New(ctx, st, nil)
	if err != nil {
		t.Fatal(err)
	}
	u := &uiApp{app: a}
	u.syncPoll = 5 * time.Millisecond
	stop := make(chan struct{})
	notified := make(chan struct{}, 1)
	go u.watchExternalChanges(stop, func() {
		select {
		case notified <- struct{}{}:
		default:
		}
	})
	defer close(stop)

	ext, err := sqlite.Open(ctx, path)
	if err != nil {
		t.Fatal(err)
	}
	defer ext.Close()
	p, err := ext.CreateProject(ctx, "From CLI")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := ext.CreateTodo(ctx, p.ID, "", "external task"); err != nil {
		t.Fatal(err)
	}
	select {
	case <-notified:
	case <-time.After(time.Second):
		t.Fatal("an external write did not notify the watcher")
	}
}
