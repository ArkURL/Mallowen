package sqlite

import (
	"context"
	"encoding/json"
	"path/filepath"
	"testing"

	"github.com/arkurl/Mallowen/internal/domain"
)

func TestSyncOpMetadata(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "sync.db")
	s, err := Open(ctx, path)
	if err != nil {
		t.Fatal(err)
	}
	p, err := s.CreateProject(ctx, "Sync")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.CreateTodo(ctx, p.ID, "", "Task"); err != nil {
		t.Fatal(err)
	}

	pending, err := s.PendingOps(ctx, 10)
	if err != nil {
		t.Fatal(err)
	}
	if len(pending) == 0 || pending[0].ServerSeq != 0 {
		t.Fatalf("pending ops = %+v", pending)
	}
	pushed := pending[0]
	if err := s.MarkOpPushed(ctx, pushed.ID, 42); err != nil {
		t.Fatal(err)
	}
	pending, err = s.PendingOps(ctx, 10)
	if err != nil {
		t.Fatal(err)
	}
	for _, op := range pending {
		if op.ID == pushed.ID {
			t.Fatal("pushed op is still pending")
		}
	}
	all, err := s.ListOps(ctx, 10)
	if err != nil {
		t.Fatal(err)
	}
	found := false
	for _, op := range all {
		if op.ID == pushed.ID {
			found = true
			if op.ServerSeq != 42 {
				t.Fatalf("server seq = %d", op.ServerSeq)
			}
		}
	}
	if !found {
		t.Fatal("pushed op missing from activity log")
	}
	if cursor, err := s.SyncCursor(ctx); err != nil || cursor != 0 {
		t.Fatalf("initial cursor = %d, %v", cursor, err)
	}
	if err := s.SetSyncCursor(ctx, 99); err != nil {
		t.Fatal(err)
	}
	if err := s.Close(); err != nil {
		t.Fatal(err)
	}
	s, err = Open(ctx, path)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	if cursor, err := s.SyncCursor(ctx); err != nil || cursor != 99 {
		t.Fatalf("persisted cursor = %d, %v", cursor, err)
	}
}

func TestRemoteOpsAreNotPending(t *testing.T) {
	ctx := context.Background()
	s, err := Open(ctx, filepath.Join(t.TempDir(), "remote.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	remote := domain.Op{
		ID: "remote-1", DeviceID: "other", Entity: "todo", EntityID: "t1",
		Field: "title", Value: `"changed"`, HLC: "1.0.other", ServerSeq: 12, CreatedAt: 1,
	}
	if err := s.AddRemoteOp(ctx, remote); err != nil {
		t.Fatal(err)
	}
	pending, err := s.PendingOps(ctx, 10)
	if err != nil {
		t.Fatal(err)
	}
	if len(pending) != 0 {
		t.Fatalf("remote op is pending: %+v", pending)
	}
	ops, err := s.ListOps(ctx, 10)
	if err != nil {
		t.Fatal(err)
	}
	if len(ops) != 1 || ops[0].ID != remote.ID || !ops[0].Remote || ops[0].ServerSeq != 12 {
		t.Fatalf("remote op = %+v", ops)
	}
	// A remote op from an older relay without a sequence still must not be
	// pushed back.
	old := remote
	old.ID = "remote-old"
	old.ServerSeq = 0
	if err := s.AddRemoteOp(ctx, old); err != nil {
		t.Fatal(err)
	}
	pending, err = s.PendingOps(ctx, 10)
	if err != nil {
		t.Fatal(err)
	}
	if len(pending) != 0 {
		t.Fatalf("old remote op is pending: %+v", pending)
	}
}

func TestChangesCountsLocalWritesOnly(t *testing.T) {
	ctx := context.Background()
	s, err := Open(ctx, filepath.Join(t.TempDir(), "changes.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()

	if _, err := s.CreateProject(ctx, "Local"); err != nil {
		t.Fatal(err)
	}
	local := s.Changes()
	if local == 0 {
		t.Fatal("local write did not count")
	}

	if err := s.AddRemoteOp(ctx, domain.Op{
		ID: "remote-change", DeviceID: "other", Entity: "todo", EntityID: "t1",
		Field: "title", Value: `"remote"`, HLC: "1000.0.other", ServerSeq: 3, CreatedAt: 1,
	}); err != nil {
		t.Fatal(err)
	}
	if got := s.Changes(); got != local {
		t.Fatalf("remote op changed the counter to %d", got)
	}

	project := domain.Project{ID: "remote-project", Name: "Remote", Rank: "000000000001000", CreatedAt: 1, UpdatedAt: 1}
	value, err := json.Marshal(project)
	if err != nil {
		t.Fatal(err)
	}
	if err := s.ApplyRemoteOps(ctx, []domain.Op{{
		ID: "remote-created", DeviceID: "other", Entity: "project", EntityID: project.ID,
		Field: "created", Value: string(value), HLC: "1001.0.other", ServerSeq: 4, CreatedAt: 1,
	}}); err != nil {
		t.Fatal(err)
	}
	if got := s.Changes(); got != local {
		t.Fatalf("applying remote ops changed the counter to %d", got)
	}
}

func TestStoreCRUD(t *testing.T) {
	ctx := context.Background()
	s, err := Open(ctx, filepath.Join(t.TempDir(), "test.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()

	p, err := s.CreateProject(ctx, "Work")
	if err != nil {
		t.Fatal(err)
	}
	root, err := s.CreateTodo(ctx, p.ID, "", "Root")
	if err != nil {
		t.Fatal(err)
	}
	child, err := s.CreateTodo(ctx, p.ID, root.ID, "Child")
	if err != nil {
		t.Fatal(err)
	}
	todos, err := s.ListTodos(ctx, p.ID)
	if err != nil {
		t.Fatal(err)
	}
	if len(todos) != 2 {
		t.Fatalf("got %d todos", len(todos))
	}
	if child.ParentID != root.ID {
		t.Fatal("child parent not saved")
	}
	if err := s.UpdateTodo(ctx, child.ID, "title", "Renamed"); err != nil {
		t.Fatal(err)
	}
	if _, err := s.SetReminder(ctx, root.ID, 4102444800000000, "Asia/Shanghai", "local"); err != nil {
		t.Fatal(err)
	}
	if _, err := s.SetReminder(ctx, root.ID, 4102444800000000, "Asia/Shanghai", "local"); err != nil {
		t.Fatal(err)
	}
	reminders, err := s.ListReminders(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if len(reminders) != 1 {
		t.Fatalf("got %d reminders, want 1", len(reminders))
	}
	if _, err := s.AddComment(ctx, root.ID, "**hello**"); err != nil {
		t.Fatal(err)
	}
	comments, err := s.ListComments(ctx, root.ID)
	if err != nil {
		t.Fatal(err)
	}
	if len(comments) != 1 || comments[0].BodyMD != "**hello**" {
		t.Fatalf("comments: %+v", comments)
	}
	if err := s.DeleteTodo(ctx, root.ID); err != nil {
		t.Fatal(err)
	}
	todos, err = s.ListTodos(ctx, p.ID)
	if err != nil {
		t.Fatal(err)
	}
	if len(todos) != 0 {
		t.Fatalf("subtree not deleted: %+v", todos)
	}
	reminders, err = s.ListReminders(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if len(reminders) != 0 {
		t.Fatalf("reminders not deleted: %+v", reminders)
	}
	rows, err := s.db.Query(ctx, "SELECT COUNT(*) FROM op")
	if err != nil {
		t.Fatal(err)
	}
	if got := asInt(rows.Values[0][0]); got == 0 {
		t.Fatal("no operations recorded")
	}
}
