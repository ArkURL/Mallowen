package relay

import (
	"sync"
	"time"
)

// rateLimiter is a token bucket per key. It bounds brute force on pairing
// codes and keeps one noisy client from starving the relay.
type rateLimiter struct {
	mu      sync.Mutex
	buckets map[string]*rateBucket
	rate    float64 // tokens per second
	burst   float64
	now     func() time.Time
}

type rateBucket struct {
	tokens float64
	last   time.Time
}

func newRateLimiter(rate, burst float64) *rateLimiter {
	return &rateLimiter{
		buckets: make(map[string]*rateBucket),
		rate:    rate,
		burst:   burst,
		now:     time.Now,
	}
}

// allow takes one token for key and reports whether it had one.
func (l *rateLimiter) allow(key string) bool {
	if l == nil || l.burst <= 0 {
		return true
	}
	now := l.now()
	l.mu.Lock()
	defer l.mu.Unlock()
	b, ok := l.buckets[key]
	if !ok {
		b = &rateBucket{tokens: l.burst, last: now}
		l.buckets[key] = b
		l.pruneLocked(now)
	}
	if elapsed := now.Sub(b.last).Seconds(); elapsed > 0 {
		b.tokens += elapsed * l.rate
		if b.tokens > l.burst {
			b.tokens = l.burst
		}
		b.last = now
	}
	if b.tokens < 1 {
		return false
	}
	b.tokens--
	return true
}

// pruneLocked drops idle keys once the map grows, so a stream of client
// addresses cannot grow it without bound.
func (l *rateLimiter) pruneLocked(now time.Time) {
	if len(l.buckets) < 4096 {
		return
	}
	for key, b := range l.buckets {
		if b.tokens >= l.burst && now.Sub(b.last) > 10*time.Minute {
			delete(l.buckets, key)
		}
	}
}
