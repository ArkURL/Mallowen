package app

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/arkurl/Mallowen/internal/domain"
	"github.com/arkurl/Mallowen/internal/syncer"
	protocol "github.com/arkurl/mallowen-protocol"
)

func TestApplyRemoteOpsUsesFieldClocks(t *testing.T) {
	ctx := context.Background()
	a := newTestApp(t)
	id, err := a.AddTodo(ctx, "local title", "")
	if err != nil {
		t.Fatal(err)
	}
	hm := "9999999999999999.0.other"
	op := domain.Op{
		ID: "remote-title", DeviceID: "other", Entity: "todo", EntityID: id,
		Field: "title", Value: `"remote title"`, HLC: hm, ServerSeq: 3, CreatedAt: 3,
	}
	if err := a.store.ApplyRemoteOps(ctx, []domain.Op{op}); err != nil {
		t.Fatal(err)
	}
	if err := a.Reload(ctx); err != nil {
		t.Fatal(err)
	}
	if got := a.Todo(id); got == nil || got.Title != "remote title" {
		t.Fatalf("todo = %+v", got)
	}
	pending, err := a.store.PendingOps(ctx, 10)
	if err != nil {
		t.Fatal(err)
	}
	for _, p := range pending {
		if p.ID == op.ID {
			t.Fatal("remote op entered the pending queue")
		}
	}
	// An older edit to the same field must not win.
	stale := op
	stale.ID = "stale-title"
	stale.HLC = "1.0.other"
	stale.Value = `"stale title"`
	if err := a.store.ApplyRemoteOps(ctx, []domain.Op{stale}); err != nil {
		t.Fatal(err)
	}
	if err := a.Reload(ctx); err != nil {
		t.Fatal(err)
	}
	if got := a.Todo(id); got == nil || got.Title != "remote title" {
		t.Fatalf("stale edit won: %+v", got)
	}
}

func TestApplyRemoteCreatesEntities(t *testing.T) {
	ctx := context.Background()
	a := newTestApp(t)
	project := domain.Project{ID: "remote-project", Name: "Remote", Rank: "000000000001000", CreatedAt: 1, UpdatedAt: 1}
	todo := domain.Todo{ID: "remote-todo", ProjectID: project.ID, Rank: "000000000001000", Title: "Remote task", CreatedAt: 1, UpdatedAt: 1}
	pv, _ := json.Marshal(project)
	tv, _ := json.Marshal(todo)
	ops := []domain.Op{
		{ID: "p-created", Entity: "project", EntityID: project.ID, Field: "created", Value: string(pv), HLC: "2.0.other", ServerSeq: 1, CreatedAt: 1},
		{ID: "t-created", Entity: "todo", EntityID: todo.ID, Field: "created", Value: string(tv), HLC: "2.1.other", ServerSeq: 2, CreatedAt: 1},
	}
	if err := a.store.ApplyRemoteOps(ctx, ops); err != nil {
		t.Fatal(err)
	}
	if err := a.Reload(ctx); err != nil {
		t.Fatal(err)
	}
	if got := a.Project(project.ID); got == nil || got.Name != "Remote" {
		t.Fatalf("project = %+v", got)
	}
	var got *domain.Todo
	for i := range a.AllTodos {
		if a.AllTodos[i].ID == todo.ID {
			got = &a.AllTodos[i]
		}
	}
	if got == nil || got.Title != "Remote task" {
		t.Fatalf("todo = %+v", got)
	}
}

func TestSyncOncePushesAndPulls(t *testing.T) {
	ctx := context.Background()
	a := newTestApp(t)
	id, err := a.AddTodo(ctx, "local title", "")
	if err != nil {
		t.Fatal(err)
	}
	remoteHLC := "9999999999999999.0.other"
	seq := int64(0)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Method == http.MethodPost && r.URL.Path == "/v1/ops":
			var req protocol.PushRequest
			if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
				t.Errorf("decode push: %v", err)
			}
			accepted := make([]protocol.OpSeq, 0, len(req.Ops))
			for _, op := range req.Ops {
				seq++
				accepted = append(accepted, protocol.OpSeq{ID: op.ID, Seq: seq})
			}
			_ = json.NewEncoder(w).Encode(protocol.PushResult{Accepted: accepted})
		case r.Method == http.MethodGet && r.URL.Path == "/v1/ops":
			_ = json.NewEncoder(w).Encode(protocol.PullResult{
				Ops: []protocol.Op{{
					ID: "remote-title", DeviceID: "other", Entity: "todo", EntityID: id,
					Field: "title", Value: `"from server"`, HLC: remoteHLC, ServerSeq: 99, CreatedAt: 1,
				}},
				Next: 99,
			})
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()
	client, err := syncer.NewClient(srv.URL, "token")
	if err != nil {
		t.Fatal(err)
	}
	result, err := a.SyncOnce(ctx, client)
	if err != nil {
		t.Fatal(err)
	}
	if result.Pushed == 0 || result.Pulled != 1 {
		t.Fatalf("result = %+v", result)
	}
	if got := a.Todo(id); got == nil || got.Title != "from server" {
		t.Fatalf("pulled todo = %+v", got)
	}
	pending, err := a.store.PendingOps(ctx, 10)
	if err != nil {
		t.Fatal(err)
	}
	if len(pending) != 0 {
		t.Fatalf("pending after sync = %+v", pending)
	}
	cursor, err := a.store.SyncCursor(ctx)
	if err != nil || cursor != 99 {
		t.Fatalf("cursor = %d, %v", cursor, err)
	}
}
