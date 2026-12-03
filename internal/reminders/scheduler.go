package reminders

import (
	"sync"
	"time"
)

// Item is a reminder to show at a time.
type Item struct {
	ID     string
	TodoID string
	Title  string
	Body   string
	At     time.Time
}

// Scheduler keeps one timer per future reminder. It is safe from any goroutine.
type Scheduler struct {
	mu     sync.Mutex
	timers map[string]*time.Timer
	notify func(Item)
}

func New(notify func(Item)) *Scheduler {
	return &Scheduler{timers: map[string]*time.Timer{}, notify: notify}
}

// Set replaces the scheduled reminders with items in the future.
func (s *Scheduler) Set(items []Item) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for id, t := range s.timers {
		t.Stop()
		delete(s.timers, id)
	}
	now := time.Now()
	for _, it := range items {
		if !it.At.After(now) {
			continue
		}
		it := it
		s.timers[it.ID] = time.AfterFunc(time.Until(it.At), func() {
			s.mu.Lock()
			delete(s.timers, it.ID)
			s.mu.Unlock()
			if s.notify != nil {
				s.notify(it)
			}
		})
	}
}

// Stop cancels every timer.
func (s *Scheduler) Stop() {
	s.Set(nil)
}
