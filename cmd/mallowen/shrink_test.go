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
	if len(u.app.Todos) == 0 {
		t.Fatal("no todos")
	}
	id := u.app.Todos[0].ID
	if err := u.app.SetDone(context.Background(), id, true); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if len(u.app.Todos) != 4 {
		t.Fatalf("todos = %d", len(u.app.Todos))
	}
}
