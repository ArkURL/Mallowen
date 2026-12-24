//go:build darwin || windows || linux

package main

import (
	"context"
	"fmt"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"github.com/arkurl/Mallowen/internal/app"
)

func TestGroupedBoardKeepsOutlineHierarchy(t *testing.T) {
	u := previewUI(t)
	ctx := context.Background()
	var project string
	for _, p := range u.app.Projects {
		if p.Name == "产品发布" {
			project = p.ID
		}
	}
	if project == "" {
		t.Fatal("preview project missing")
	}
	if err := u.app.SelectProject(ctx, project); err != nil {
		t.Fatal(err)
	}
	parent, err := u.app.AddTodo(ctx, "分组父任务", "")
	if err != nil {
		t.Fatal(err)
	}
	child, err := u.app.AddTodo(ctx, "分组子任务", parent)
	if err != nil {
		t.Fatal(err)
	}
	grand, err := u.app.AddTodo(ctx, "分组孙任务", child)
	if err != nil {
		t.Fatal(err)
	}
	great, err := u.app.AddTodo(ctx, "分组曾孙任务", grand)
	if err != nil {
		t.Fatal(err)
	}
	if err := u.app.SetTags(ctx, parent, []string{"分组设计"}); err != nil {
		t.Fatal(err)
	}
	// Make the flat due/rank order put children before the parent; the
	// grouped view must still keep the tree order.
	now := time.Now().Add(48 * time.Hour)
	if err := u.app.SetDue(ctx, parent, now.Add(2*time.Hour)); err != nil {
		t.Fatal(err)
	}
	if err := u.app.SetDue(ctx, child, now.Add(-2*time.Hour)); err != nil {
		t.Fatal(err)
	}
	if err := u.app.SetDue(ctx, grand, now.Add(-time.Hour)); err != nil {
		t.Fatal(err)
	}
	if err := u.app.SetDue(ctx, great, now.Add(-30*time.Minute)); err != nil {
		t.Fatal(err)
	}
	if err := u.app.OpenView(ctx, app.ViewProject); err != nil {
		t.Fatal(err)
	}
	if err := u.app.SelectProject(ctx, project); err != nil {
		t.Fatal(err)
	}
	u.groupByTag = true
	u.outline.Open.Add(parent)
	u.outline.Open.Add(child)
	u.outline.Open.Add(grand)

	groups := u.tagGroups()
	var ids []string
	for _, g := range groups {
		if g.tag == "分组设计" {
			ids = g.ids
		}
	}
	if len(ids) != 4 || ids[0] != parent || ids[1] != child || ids[2] != grand || ids[3] != great {
		t.Fatalf("grouped order = %v, want parent, child, grandchild, great-grandchild", ids)
	}

	tt := ui.NewTester(u.previewView, 1340, 840)
	styleTester(tt)
	tt.Frame()
	pr, ok := tt.Find("分组父任务")
	if !ok {
		t.Fatalf("parent row missing: %q", tt.Texts())
	}
	cr, ok := tt.Find("分组子任务")
	if !ok {
		t.Fatalf("child row missing: %q", tt.Texts())
	}
	gr, ok := tt.Find("分组孙任务")
	if !ok {
		t.Fatalf("grandchild row missing: %q", tt.Texts())
	}
	ar, ok := tt.Find("分组曾孙任务")
	if !ok {
		t.Fatalf("great-grandchild row missing: %q", tt.Texts())
	}
	if !(pr.Y < cr.Y && cr.Y < gr.Y && gr.Y < ar.Y) {
		t.Fatalf("rows not in tree order: parent %v child %v grand %v great %v", pr.Y, cr.Y, gr.Y, ar.Y)
	}
	if !(pr.X < cr.X && cr.X < gr.X) {
		t.Fatalf("children not indented: parent %v child %v grand %v", pr.X, cr.X, gr.X)
	}

	// Collapsing the parent hides its subtree in the grouped view too.
	u.outline.Open.Remove(parent)
	tt.Frame()
	if tt.HasText("分组子任务") || tt.HasText("分组孙任务") || tt.HasText("分组曾孙任务") {
		t.Fatalf("collapsed grouped subtree still shown: %q", tt.Texts())
	}
}

func TestGroupedBoardDeepNestingStaysVisible(t *testing.T) {
	u := previewUI(t)
	ctx := context.Background()
	var project string
	for _, p := range u.app.Projects {
		if p.Name == "产品发布" {
			project = p.ID
		}
	}
	if project == "" {
		t.Fatal("preview project missing")
	}
	if err := u.app.SelectProject(ctx, project); err != nil {
		t.Fatal(err)
	}
	parent := ""
	var ids []string
	for d := 0; d < 8; d++ {
		id, err := u.app.AddTodo(ctx, fmt.Sprintf("深层分组任务%d", d), parent)
		if err != nil {
			t.Fatal(err)
		}
		if d == 0 {
			if err := u.app.SetTags(ctx, id, []string{"深层分组"}); err != nil {
				t.Fatal(err)
			}
		}
		ids = append(ids, id)
		parent = id
	}
	for _, id := range ids {
		u.outline.Open.Add(id)
	}
	if err := u.app.OpenView(ctx, app.ViewProject); err != nil {
		t.Fatal(err)
	}
	if err := u.app.SelectProject(ctx, project); err != nil {
		t.Fatal(err)
	}
	u.groupByTag = true
	tt := ui.NewTester(u.previewView, 1340, 840)
	styleTester(tt)
	tt.Frame()
	first, ok := tt.Find("深层分组任务0")
	if !ok {
		t.Fatalf("root row missing: %q", tt.Texts())
	}
	for d := 0; d < 8; d++ {
		title := fmt.Sprintf("深层分组任务%d", d)
		rect, ok := tt.Find(title)
		if !ok || rect.W <= 0 || rect.H <= 0 {
			t.Fatalf("depth %d row is invisible: %+v (ok=%v)", d, rect, ok)
		}
		if rect.X+rect.W > first.X+boardColumnWidth {
			t.Fatalf("depth %d row runs past its column: %+v (root x=%v)", d, rect, first.X)
		}
	}
	deepest := "深层分组任务7"
	rect, _ := tt.Find(deepest)
	tt.ClickAt(rect.X+rect.W/2, rect.Y+rect.H/2)
	if got := u.app.Todo(u.app.SelectedTodo); got == nil || got.Title != deepest {
		t.Fatalf("clicking the deepest row selected %+v, want %q", got, deepest)
	}
}
