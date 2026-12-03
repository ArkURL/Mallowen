package reminders

import (
	"context"
	"errors"
	"io"
	"sync"
	"time"
)

var ErrDenied = errors.New("notifications are not allowed")

// Native schedules notifications in the system, so they fire while the app is
// closed. The macOS implementation is localnotify.
type Native interface {
	Authorize(ctx context.Context) (bool, error)
	Schedule(ctx context.Context, id string, atUnixMicro int64, title, body, todoID string) error
	Cancel(ctx context.Context, id string) error
	CancelAll(ctx context.Context) error
	Pending(ctx context.Context) (string, error)
	OnOpen(f func(todoID string)) io.Closer
}

// Service keeps the system's scheduled notifications in step with the app's
// reminders. Without a Native it falls back to in-process timers, which only
// fire while the app runs.
type Service struct {
	mu        sync.Mutex
	native    Native
	fallback  *Scheduler
	scheduled map[string]int64
	started   bool
}

func NewService(native Native, fallback *Scheduler) *Service {
	return &Service{native: native, fallback: fallback, scheduled: map[string]int64{}}
}

// EnsureAuthorized asks for permission, returning ErrDenied when the user says
// no.
func (s *Service) EnsureAuthorized(ctx context.Context) error {
	if s.native == nil {
		return nil
	}
	ok, err := s.native.Authorize(ctx)
	if err != nil {
		return err
	}
	if !ok {
		return ErrDenied
	}
	return nil
}

// Sync makes the system show items in the future and nothing else.
func (s *Service) Sync(ctx context.Context, items []Item) error {
	now := time.Now()
	desired := make(map[string]Item, len(items))
	for _, it := range items {
		if it.ID != "" && it.At.After(now) {
			desired[it.ID] = it
		}
	}

	s.mu.Lock()
	defer s.mu.Unlock()

	if s.native == nil {
		if s.fallback != nil {
			s.fallback.Set(items)
		}
		return nil
	}

	var errs []error
	if !s.started {
		// A previous run may have left notifications behind.
		if err := s.native.CancelAll(ctx); err != nil {
			errs = append(errs, err)
		}
		s.started = true
	}
	for id := range s.scheduled {
		if _, ok := desired[id]; ok {
			continue
		}
		if err := s.native.Cancel(ctx, id); err != nil {
			errs = append(errs, err)
		}
		delete(s.scheduled, id)
	}
	for id, it := range desired {
		if at, ok := s.scheduled[id]; ok && at == it.At.UnixMicro() {
			continue
		}
		if err := s.native.Schedule(ctx, id, it.At.UnixMicro(), it.Title, it.Body, it.TodoID); err != nil {
			errs = append(errs, err)
			continue
		}
		s.scheduled[id] = it.At.UnixMicro()
	}
	return errors.Join(errs...)
}

// ScheduleOnce shows a one-off notification now or later, outside the synced
// reminders. It does not appear in the app's data.
func (s *Service) ScheduleOnce(ctx context.Context, id string, at time.Time, title, body, todoID string) error {
	if s.native == nil {
		return errors.New("local notifications are unavailable")
	}
	return s.native.Schedule(ctx, id, at.UnixMicro(), title, body, todoID)
}

// Pending returns the todo a notification opened before the app was ready.
func (s *Service) Pending(ctx context.Context) (string, error) {
	if s.native == nil {
		return "", nil
	}
	return s.native.Pending(ctx)
}

// OnOpen registers a callback for a notification the user opens.
func (s *Service) OnOpen(f func(todoID string)) io.Closer {
	if s.native == nil {
		return nopCloser{}
	}
	return s.native.OnOpen(f)
}

// CancelAll removes every notification the app scheduled.
func (s *Service) CancelAll(ctx context.Context) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.native == nil {
		if s.fallback != nil {
			s.fallback.Stop()
		}
		return nil
	}
	s.scheduled = map[string]int64{}
	return s.native.CancelAll(ctx)
}

type nopCloser struct{}

func (nopCloser) Close() error { return nil }
