package reminders

import (
	"context"
	"errors"
	"io"
	"testing"
	"time"
)

type fakeNative struct {
	allowed   bool
	scheduled map[string]int64
	canceled  []string
	all       int
}

func (f *fakeNative) Authorize(context.Context) (bool, error) { return f.allowed, nil }
func (f *fakeNative) Schedule(_ context.Context, id string, at int64, _, _, _ string) error {
	if f.scheduled == nil {
		f.scheduled = map[string]int64{}
	}
	f.scheduled[id] = at
	return nil
}
func (f *fakeNative) Cancel(_ context.Context, id string) error {
	f.canceled = append(f.canceled, id)
	delete(f.scheduled, id)
	return nil
}
func (f *fakeNative) CancelAll(context.Context) error {
	f.all++
	f.scheduled = map[string]int64{}
	return nil
}
func (f *fakeNative) Pending(context.Context) (string, error) { return "", nil }
func (f *fakeNative) OnOpen(func(string)) io.Closer           { return nopCloser{} }

func TestServiceSync(t *testing.T) {
	ctx := context.Background()
	now := time.Now()
	f := &fakeNative{allowed: true}
	s := NewService(f, nil)
	a := Item{ID: "a", TodoID: "t1", Title: "A", At: now.Add(time.Hour)}
	b := Item{ID: "b", TodoID: "t2", Title: "B", At: now.Add(2 * time.Hour)}

	if err := s.Sync(ctx, []Item{a, b}); err != nil {
		t.Fatal(err)
	}
	if f.all != 1 || len(f.scheduled) != 2 {
		t.Fatalf("first sync: cancelAll=%d scheduled=%d", f.all, len(f.scheduled))
	}
	if err := s.Sync(ctx, []Item{a}); err != nil {
		t.Fatal(err)
	}
	if len(f.scheduled) != 1 || len(f.canceled) != 1 || f.canceled[0] != "b" {
		t.Fatalf("second sync: scheduled=%d canceled=%v", len(f.scheduled), f.canceled)
	}
	a.At = now.Add(3 * time.Hour)
	if err := s.Sync(ctx, []Item{a}); err != nil {
		t.Fatal(err)
	}
	if got := f.scheduled["a"]; got != a.At.UnixMicro() {
		t.Fatalf("rescheduled at %d, want %d", got, a.At.UnixMicro())
	}
}

func TestServiceDenied(t *testing.T) {
	s := NewService(&fakeNative{allowed: false}, nil)
	if err := s.EnsureAuthorized(context.Background()); !errors.Is(err, ErrDenied) {
		t.Fatalf("got %v, want ErrDenied", err)
	}
}

func TestServicePastAndDoneSkipped(t *testing.T) {
	ctx := context.Background()
	f := &fakeNative{allowed: true}
	s := NewService(f, nil)
	if err := s.Sync(ctx, []Item{{ID: "old", At: time.Now().Add(-time.Hour)}}); err != nil {
		t.Fatal(err)
	}
	if len(f.scheduled) != 0 {
		t.Fatalf("scheduled a past reminder: %v", f.scheduled)
	}
}
