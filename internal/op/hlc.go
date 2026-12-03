package op

import (
	"fmt"
	"strconv"
	"strings"
	"sync"
	"time"
)

// Clock is a hybrid logical clock: physical microseconds, a counter for the
// same microsecond, and the device that made the value. It orders writes
// without trusting wall clocks across devices.
type Clock struct {
	mu      sync.Mutex
	last    int64
	counter uint32
	device  string
}

func NewClock(device string) *Clock {
	return &Clock{device: device}
}

// Now returns the next HLC value in the form wall.counter.device.
func (c *Clock) Now() string {
	c.mu.Lock()
	defer c.mu.Unlock()
	wall := time.Now().UnixMicro()
	if wall > c.last {
		c.last, c.counter = wall, 0
	} else {
		c.counter++
	}
	return fmt.Sprintf("%d.%d.%s", c.last, c.counter, c.device)
}

// Observe advances the clock past a remote value.
func (c *Clock) Observe(v string) {
	wall, counter, _, ok := parse(v)
	if !ok {
		return
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if wall > c.last {
		c.last, c.counter = wall, counter
	} else if wall == c.last && counter > c.counter {
		c.counter = counter
	}
}

// Compare orders two HLC values: -1 if a is before b, 0 if equal, 1 after.
func Compare(a, b string) int {
	aw, ac, ad, aok := parse(a)
	bw, bc, bd, bok := parse(b)
	if !aok || !bok {
		return strings.Compare(a, b)
	}
	switch {
	case aw < bw:
		return -1
	case aw > bw:
		return 1
	case ac < bc:
		return -1
	case ac > bc:
		return 1
	default:
		return strings.Compare(ad, bd)
	}
}

func parse(v string) (wall int64, counter uint32, device string, ok bool) {
	parts := strings.SplitN(v, ".", 3)
	if len(parts) != 3 {
		return 0, 0, "", false
	}
	w, err := strconv.ParseInt(parts[0], 10, 64)
	if err != nil {
		return 0, 0, "", false
	}
	c, err := strconv.ParseUint(parts[1], 10, 32)
	if err != nil {
		return 0, 0, "", false
	}
	return w, uint32(c), parts[2], true
}
