//go:build darwin || windows || linux

package main

import (
	"time"

	"github.com/egoist/mygo/ui"
)

// undoToastDuration matches mygo's action toast lifetime.
const undoToastDuration = 8 * time.Second

// showUndoToast shows an undoable toast and makes the latest undo available
// through the undo shortcut while the toast is visible.
func (u *uiApp) showUndoToast(c *ui.Context, message string, action func()) {
	if c == nil {
		return
	}
	if u.undoToastID != "" {
		c.CloseToast(u.undoToastID)
	}
	gen := u.undoGen + 1
	u.undoGen = gen
	run := func() {
		if u.undoGen != gen {
			return
		}
		u.undoGen++
		u.undoAction = nil
		u.undoToastID = ""
		action()
		if u.win != nil {
			u.win.Invalidate()
		}
	}
	u.undoAction = run
	u.undoToastID = message
	c.ToastAction(message, u.t("app.undo"), run)
	if u.win != nil {
		time.AfterFunc(undoToastDuration, func() {
			if u.undoGen == gen {
				u.undoGen++
				u.undoAction = nil
				u.undoToastID = ""
			}
		})
	}
}

// undoCurrent undoes the operation of the toast currently shown, if any.
func (u *uiApp) undoCurrent() {
	if run := u.undoAction; run != nil {
		run()
	}
}
