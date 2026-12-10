//go:build darwin || windows || linux

package main

import (
	"context"

	"github.com/egoist/mygo/ui"
	"github.com/oneo-me/onevra/source/components"
	"github.com/oneo-me/onevra/source/icons/lucide"

	"github.com/arkurl/Mallowen/internal/app"
)

// todoDrag is a todo dragged between rows of an outline.
type todoDrag struct {
	ID string
}

// canReparentTodos reports whether the current view shows a tree a drag can
// rearrange. Flat views and the tag board keep their rows put.
func (u *uiApp) canReparentTodos() bool {
	if u.boardMode {
		return false
	}
	return u.app.View == app.ViewProject || u.app.View == app.ViewInbox
}

// todoInSubtree reports whether id is root or below it.
func (u *uiApp) todoInSubtree(root, id string) bool {
	for cur, depth := id, 0; cur != "" && depth < 64; depth++ {
		if cur == root {
			return true
		}
		t := u.locateTodo(cur)
		if t == nil {
			return false
		}
		cur = t.ParentID
	}
	return false
}

// canDropTodo reports whether dragID may become a child of parentID, or a
// root when parentID is empty.
func (u *uiApp) canDropTodo(dragID, parentID string) bool {
	if dragID == "" || dragID == parentID {
		return false
	}
	if u.locateTodo(dragID) == nil {
		return false
	}
	if parentID == "" {
		return true
	}
	return !u.todoInSubtree(dragID, parentID)
}

// reparentTodo moves a todo after a drag and opens its new parent, so the
// row shows in place.
func (u *uiApp) reparentTodo(dragID, parentID string) {
	if !u.canDropTodo(dragID, parentID) {
		return
	}
	if err := u.app.ReparentTodo(context.Background(), dragID, parentID); err != nil {
		u.fail(err)
		return
	}
	if parentID != "" {
		u.outline.Open.Add(parentID)
	}
	u.draftFor = ""
	if u.win != nil {
		u.win.Invalidate()
	}
}

// todoDropMode is what releasing a dragged todo over a row would do.
type todoDropMode int

const (
	todoDropNone todoDropMode = iota
	todoDropBefore
	todoDropAfter
	todoDropInto
)

// todoDropModeAt reads where in the row the pointer is: near its top or
// bottom edge inserts beside it, and the middle makes a subtask.
func (u *uiApp) todoDropModeAt(row ui.Element) todoDropMode {
	const edge = 12
	if _, y, ok := row.PointerPosition(); ok {
		if h := row.Bounds().H; h > edge*2 {
			switch {
			case y < edge:
				return todoDropBefore
			case y > h-edge:
				return todoDropAfter
			}
		}
	}
	return todoDropInto
}

// moveTodoBeside places a dragged todo directly before or after target.
func (u *uiApp) moveTodoBeside(dragID, targetID string, after bool) {
	if !u.canDropTodo(dragID, targetID) {
		return
	}
	if err := u.app.MoveTodoBeside(context.Background(), dragID, targetID, after); err != nil {
		u.fail(err)
		return
	}
	u.draftFor = ""
	if u.win != nil {
		u.win.Invalidate()
	}
}

// dropLine marks the edge a dragged todo would be inserted at.
func (u *uiApp) dropLine(c *ui.Context, row ui.Element, after bool) {
	r := row.Bounds()
	if r.W <= 0 || r.H <= 0 {
		return
	}
	y := r.Y
	if after {
		y += r.H
	}
	noHit := func(float32, float32, ui.Rect) bool { return false }
	ui.Overlay(c, func() {
		line := ui.Column(c).Width(r.W - 16).Height(2).Radius(1).
			Background(c.Theme().Accent).Absolute().Left(r.X + 8).Top(y - 1)
		line.HitTest(noHit)
		dot := ui.Column(c).Width(6).Height(6).Radius(3).
			Background(c.Theme().Accent).Absolute().Left(r.X + 5).Top(y - 3)
		dot.HitTest(noHit)
	})
}

// treeBody wraps an outline with a drop area for the empty space below the
// rows: releasing a dragged todo there moves it to the top level.
func (u *uiApp) treeBody(c *ui.Context, body func()) {
	zone := ui.Column(c).Grow(1).AlignSelf(ui.Stretch)
	overRoot := false
	if u.canReparentTodos() {
		if d, over := ui.DragOver[todoDrag](zone); over && u.canDropTodo(d.ID, "") {
			overRoot = true
		}
	}
	if overRoot {
		zone.Background(c.Theme().Accent.Alpha(0.04))
	}
	zone.Children(func() {
		body()
	})
	if !u.canReparentTodos() {
		return
	}
	if overRoot {
		u.rootDropHint(c, zone)
	}
	if d, dropped := ui.Drop[todoDrag](zone); dropped {
		u.reparentTodo(d.ID, "")
	}
}

// rootDropHint floats a pill at the bottom of the outline while the pointer
// is over its empty space, without taking the pointer from the drop area.
func (u *uiApp) rootDropHint(c *ui.Context, zone ui.Element) {
	r := zone.Bounds()
	ui.Overlay(c, func() {
		pill := ui.Row(c).Width(184).Height(30).Padding(0, 10).Gap(7).Center().Radius(15).
			Background(c.Theme().Surface).Border(1, c.Theme().Accent.Alpha(0.35)).
			Absolute().Left(r.X + 16).Top(r.Y + r.H - 46)
		pill.HitTest(func(float32, float32, ui.Rect) bool { return false })
		pill.Children(func() {
			components.Icon(c, lucide.ArrowUpToLine).Size(12, 12).TextColor(c.Theme().Accent)
			ui.Text(c, u.t("app.drop_to_root")).FontSize(10.5).TextColor(c.Theme().Accent)
		})
	})
}
