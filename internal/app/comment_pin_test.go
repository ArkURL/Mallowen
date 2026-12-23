package app

import (
	"context"
	"testing"
)

func TestPinCommentOrdersFirst(t *testing.T) {
	ctx := context.Background()
	a := newTestApp(t)
	if err := a.OpenView(ctx, ViewToday); err != nil {
		t.Fatal(err)
	}
	todo, err := a.AddTodo(ctx, "Task", "")
	if err != nil {
		t.Fatal(err)
	}
	if err := a.AddComment(ctx, todo, "first"); err != nil {
		t.Fatal(err)
	}
	if err := a.AddComment(ctx, todo, "second"); err != nil {
		t.Fatal(err)
	}
	if len(a.Comments) != 2 || a.Comments[0].BodyMD != "first" || a.Comments[1].BodyMD != "second" {
		t.Fatalf("initial comments = %+v", a.Comments)
	}

	second := a.Comments[1]
	if err := a.SetCommentPinned(ctx, second.ID, true); err != nil {
		t.Fatal(err)
	}
	if len(a.Comments) != 2 || a.Comments[0].ID != second.ID || a.Comments[0].PinnedAt == 0 {
		t.Fatalf("pinned comments = %+v", a.Comments)
	}
	if a.Comments[1].BodyMD != "first" || a.Comments[1].PinnedAt != 0 {
		t.Fatalf("unpinned comment = %+v", a.Comments[1])
	}

	if err := a.SetCommentPinned(ctx, second.ID, false); err != nil {
		t.Fatal(err)
	}
	if a.Comments[0].BodyMD != "first" || a.Comments[1].BodyMD != "second" || a.Comments[1].PinnedAt != 0 {
		t.Fatalf("comments after unpin = %+v", a.Comments)
	}
}

func TestReorderPinnedComments(t *testing.T) {
	ctx := context.Background()
	a := newTestApp(t)
	if err := a.OpenView(ctx, ViewToday); err != nil {
		t.Fatal(err)
	}
	todo, err := a.AddTodo(ctx, "Task", "")
	if err != nil {
		t.Fatal(err)
	}
	for _, body := range []string{"first", "second", "third"} {
		if err := a.AddComment(ctx, todo, body); err != nil {
			t.Fatal(err)
		}
	}
	var ids []string
	for _, cm := range a.Comments {
		ids = append(ids, cm.ID)
	}
	for _, id := range ids {
		if err := a.SetCommentPinned(ctx, id, true); err != nil {
			t.Fatal(err)
		}
	}
	if err := a.ReorderPinnedComments(ctx, todo, []string{ids[0], ids[2], ids[1]}); err != nil {
		t.Fatal(err)
	}
	want := []string{ids[0], ids[2], ids[1]}
	for i, id := range want {
		if a.Comments[i].ID != id {
			t.Fatalf("pinned order = %+v, want %v", a.Comments, want)
		}
	}
}
