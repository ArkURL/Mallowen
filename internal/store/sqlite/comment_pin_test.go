package sqlite

import (
	"context"
	"path/filepath"
	"testing"
)

func TestCommentPinOrderAndSync(t *testing.T) {
	ctx := context.Background()
	s, err := Open(ctx, filepath.Join(t.TempDir(), "pin.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	p, err := s.CreateProject(ctx, "Pin")
	if err != nil {
		t.Fatal(err)
	}
	todo, err := s.CreateTodo(ctx, p.ID, "", "Task")
	if err != nil {
		t.Fatal(err)
	}
	first, err := s.AddComment(ctx, todo.ID, "first")
	if err != nil {
		t.Fatal(err)
	}
	second, err := s.AddComment(ctx, todo.ID, "second")
	if err != nil {
		t.Fatal(err)
	}
	if err := s.SetCommentPinned(ctx, second.ID, 123); err != nil {
		t.Fatal(err)
	}
	comments, err := s.ListComments(ctx, todo.ID)
	if err != nil {
		t.Fatal(err)
	}
	if len(comments) != 2 || comments[0].ID != second.ID || comments[0].PinnedAt != 123 || comments[1].ID != first.ID {
		t.Fatalf("comments = %+v", comments)
	}
	all, err := s.ListAllComments(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if len(all) != 2 || all[1].PinnedAt != 123 {
		t.Fatalf("all comments = %+v", all)
	}

	// The pinned_at op replays into another store through ApplyRemoteOps.
	other, err := Open(ctx, filepath.Join(t.TempDir(), "pin-remote.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer other.Close()
	ops, err := s.PendingOps(ctx, 100)
	if err != nil {
		t.Fatal(err)
	}
	if err := other.ApplyRemoteOps(ctx, ops); err != nil {
		t.Fatal(err)
	}
	remote, err := other.ListComments(ctx, todo.ID)
	if err != nil {
		t.Fatal(err)
	}
	if len(remote) != 2 || remote[0].ID != second.ID || remote[0].PinnedAt != 123 {
		t.Fatalf("remote comments = %+v", remote)
	}
}

func TestReorderPinnedCommentsAndSync(t *testing.T) {
	ctx := context.Background()
	s, err := Open(ctx, filepath.Join(t.TempDir(), "pin-order.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	p, err := s.CreateProject(ctx, "Pin order")
	if err != nil {
		t.Fatal(err)
	}
	todo, err := s.CreateTodo(ctx, p.ID, "", "Task")
	if err != nil {
		t.Fatal(err)
	}
	a, err := s.AddComment(ctx, todo.ID, "a")
	if err != nil {
		t.Fatal(err)
	}
	b, err := s.AddComment(ctx, todo.ID, "b")
	if err != nil {
		t.Fatal(err)
	}
	c, err := s.AddComment(ctx, todo.ID, "c")
	if err != nil {
		t.Fatal(err)
	}
	unpinned, err := s.AddComment(ctx, todo.ID, "d")
	if err != nil {
		t.Fatal(err)
	}
	for _, id := range []string{a.ID, b.ID, c.ID} {
		if err := s.SetCommentPinned(ctx, id, 100); err != nil {
			t.Fatal(err)
		}
	}
	if err := s.ReorderPinnedComments(ctx, todo.ID, []string{a.ID, c.ID, b.ID, unpinned.ID, "missing"}); err != nil {
		t.Fatal(err)
	}
	comments, err := s.ListComments(ctx, todo.ID)
	if err != nil {
		t.Fatal(err)
	}
	if len(comments) != 4 {
		t.Fatalf("comments = %+v", comments)
	}
	want := []string{a.ID, c.ID, b.ID}
	for i, id := range want {
		if comments[i].ID != id || comments[i].PinnedAt == 0 {
			t.Fatalf("pinned order = %+v, want %v first", comments, want)
		}
	}
	if comments[3].ID != unpinned.ID || comments[3].PinnedAt != 0 {
		t.Fatalf("unpinned comment moved or pinned: %+v", comments[3])
	}

	other, err := Open(ctx, filepath.Join(t.TempDir(), "pin-order-remote.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer other.Close()
	ops, err := s.PendingOps(ctx, 1000)
	if err != nil {
		t.Fatal(err)
	}
	if err := other.ApplyRemoteOps(ctx, ops); err != nil {
		t.Fatal(err)
	}
	remote, err := other.ListComments(ctx, todo.ID)
	if err != nil {
		t.Fatal(err)
	}
	for i, id := range want {
		if remote[i].ID != id || remote[i].PinnedAt == 0 {
			t.Fatalf("remote order = %+v, want %v", remote, want)
		}
	}
}
