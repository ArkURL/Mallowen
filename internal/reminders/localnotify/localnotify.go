// Package localnotify schedules the system's local notifications on macOS.
package localnotify

import (
	"context"
	"io"

	"github.com/egoist/mygo/native"
)

// ErrUnauthorized reports that the user has not allowed notifications.
var ErrUnauthorized = native.NewError("unauthorized")

// Scheduler shows a notification at a time, even when the app is closed.
//
//mygo:native
type Scheduler interface {
	// Authorize asks the user for permission to show notifications and
	// reports whether the app may show them.
	Authorize(ctx context.Context) (bool, error)
	// Schedule shows a notification with id at atUnixMicro, which opens the
	// todo todoID when clicked.
	Schedule(ctx context.Context, id string, atUnixMicro int64, title, body, todoID string) error
	// Cancel cancels the notification with id.
	Cancel(ctx context.Context, id string) error
	// CancelAll cancels every notification the app scheduled.
	CancelAll(ctx context.Context) error
	// Pending returns the todo a notification opened before the app was ready,
	// or "" when there is none.
	Pending(ctx context.Context) (string, error)
	// OnOpen calls f when the user opens a notification, on the main thread.
	OnOpen(f func(todoID string)) io.Closer
}
