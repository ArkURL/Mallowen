//go:build darwin || windows || linux

package main

import (
	"context"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
)

func TestPinCommentFromUI(t *testing.T) {
	u := previewUI(t)
	u.syncDrafts()
	if len(u.app.Comments) == 0 {
		t.Fatal("preview has no comment")
	}
	tt := ui.NewTester(u.previewView, 1340, 840)
	styleTester(tt)
	tt.Frame()
	if err := tt.Click("置顶评论"); err != nil {
		t.Fatalf("pin action: %v", err)
	}
	tt.Frame()
	if u.app.Comments[0].PinnedAt == 0 {
		t.Fatalf("comment not pinned: %+v", u.app.Comments[0])
	}
	if err := tt.Click("取消置顶"); err != nil {
		t.Fatalf("unpin action: %v", err)
	}
	tt.Frame()
	if u.app.Comments[0].PinnedAt != 0 {
		t.Fatalf("comment still pinned: %+v", u.app.Comments[0])
	}
}

func TestPinnedCommentDragReorder(t *testing.T) {
	ctx := context.Background()
	u := previewUI(t)
	todo, err := u.app.AddTodo(ctx, "评论排序任务", "")
	if err != nil {
		t.Fatal(err)
	}
	if err := u.app.SelectTodo(ctx, todo); err != nil {
		t.Fatal(err)
	}
	for _, body := range []string{"Alpha", "Beta", "Gamma"} {
		if err := u.app.AddComment(ctx, todo, body); err != nil {
			t.Fatal(err)
		}
	}
	var ids []string
	for _, cm := range u.app.Comments {
		ids = append(ids, cm.ID)
	}
	for _, id := range ids {
		if err := u.app.SetCommentPinned(ctx, id, true); err != nil {
			t.Fatal(err)
		}
	}
	pinned := u.pinnedComments()
	if len(pinned) != 3 {
		t.Fatalf("pinned comments = %+v", pinned)
	}
	tt := ui.NewTester(u.previewView, 1340, 840)
	styleTester(tt)
	tt.Frame()
	tt.Frame()

	dragID, targetID := pinned[2].ID, pinned[0].ID
	src, ok := u.commentBounds[dragID]
	if !ok {
		t.Fatalf("no bounds for dragged comment: %v", u.commentBounds)
	}
	dst, ok := u.commentBounds[targetID]
	if !ok {
		t.Fatalf("no bounds for target comment: %v", u.commentBounds)
	}
	sx, sy := src.X+17, src.Y+18
	tx, ty := dst.X+dst.W/2, dst.Y+4
	tt.Move(sx, sy)
	tt.Press(sx, sy)
	time.Sleep(20 * time.Millisecond)
	tt.Move(sx, sy+8)
	time.Sleep(20 * time.Millisecond)
	tt.Move(tx, ty)
	time.Sleep(20 * time.Millisecond)
	tt.Release(tx, ty)
	tt.Frame()

	if got := u.app.Comments[0].ID; got != dragID {
		t.Fatalf("order after drag = %+v, want %s first", u.app.Comments, dragID)
	}
	if got := u.app.Comments[1].ID; got != targetID {
		t.Fatalf("order after drag = %+v, want %s second", u.app.Comments, targetID)
	}
}

func TestCommentSlideProgress(t *testing.T) {
	u := &uiApp{commentSlides: map[string]commentSlide{
		"moving": {from: 40, at: time.Now(), pulse: true},
	}}
	offset, pulse, ok := u.commentSlideAt("moving")
	if !ok || offset <= 0 || pulse <= 0 {
		t.Fatalf("slide = %v, pulse = %v, ok = %v", offset, pulse, ok)
	}
	u.commentSlides["done"] = commentSlide{from: 40, at: time.Now().Add(-2 * commentMoveDuration), pulse: true}
	if offset, pulse, ok := u.commentSlideAt("done"); ok || offset != 0 || pulse != 0 {
		t.Fatalf("finished slide = %v, %v, %v", offset, pulse, ok)
	}
}
