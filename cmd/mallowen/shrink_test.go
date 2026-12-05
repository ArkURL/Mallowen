//go:build darwin || windows || linux

package main

import (
	"context"
	"testing"

	"github.com/egoist/mygo/ui"
)

func TestListShrink(t *testing.T) {
	u := previewUI(t)
	tt := ui.NewTester(u.previewView, 1340, 840)
	styleTester(tt)
	before := len(u.app.Todos)
	if before == 0 {
		t.Fatal("no todos")
	}
	id := u.app.Todos[0].ID
	if err := u.app.SetDone(context.Background(), id, true); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if got := len(u.app.Todos); got != before-1 {
		t.Fatalf("todos = %d, want %d", got, before-1)
	}
}
