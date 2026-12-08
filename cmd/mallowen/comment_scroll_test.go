//go:build darwin || windows || linux

package main

import (
	"bytes"
	"context"
	"image"
	"image/color"
	"image/png"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
)

func TestCommentImageScrollsToBottom(t *testing.T) {
	u := previewUI(t)
	u.syncDrafts()
	img := image.NewRGBA(image.Rect(0, 0, 400, 900))
	for y := 0; y < 900; y++ {
		for x := 0; x < 400; x++ {
			img.Set(x, y, color.RGBA{R: 60, G: 120, B: 90, A: 255})
		}
	}
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		t.Fatal(err)
	}
	if !u.insertImage(u.doc, buf.Bytes(), "tall") {
		t.Fatal("insert image failed")
	}
	u.submitComment(u.app.SelectedTodo)

	tt := ui.NewTester(u.previewView, 1340, 840)
	styleTester(tt)
	deadline := time.Now().Add(25 * time.Second)
	for time.Now().Before(deadline) {
		tt.Advance(16 * time.Millisecond)
		tt.Frame()
		time.Sleep(5 * time.Millisecond)
		if u.commentsScroll.MaxY > 0 && !u.commentFollow && !u.commentsScroll.Scrolling() {
			break
		}
	}
	if u.commentsScroll.MaxY <= 0 {
		t.Fatalf("comment panel did not scroll: %+v", u.commentsScroll)
	}
	if u.commentsScroll.Y < u.commentsScroll.MaxY-1 {
		t.Fatalf("comment panel stopped above the newest comment: y=%v max=%v", u.commentsScroll.Y, u.commentsScroll.MaxY)
	}

	var other string
	for _, todo := range u.app.Todos {
		if todo.ID != u.app.SelectedTodo {
			other = todo.ID
			break
		}
	}
	if other == "" {
		t.Fatal("no other todo to select")
	}
	if err := u.app.SelectTodo(context.Background(), other); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if u.commentsScroll.Y != 0 {
		t.Fatalf("new task kept the old scroll position: %v", u.commentsScroll.Y)
	}
}
