// Package memory keeps counts in this process. They start over when the API
// restarts, and each instance keeps its own: with N instances a limit is
// enforced about N times as loosely. To share them, write the same methods on
// top of the database or a service such as Redis, and pass that in main.
package memory

import (
	"context"
	"sync"
	"time"
)

// sweepEvery is the least time between two looks for keys to forget.
const sweepEvery = time.Hour

// WindowCounter allows each key limit takes in any window of time (A-16b).
type WindowCounter struct {
	limit  int
	window time.Duration

	mu        sync.Mutex
	times     map[string][]time.Time // per key, oldest first; never empty
	lastSweep time.Time
}

// NewWindowCounter creates a counter with nothing taken. limit is at least 1.
func NewWindowCounter(limit int, window time.Duration) *WindowCounter {
	return &WindowCounter{limit: limit, window: window, times: map[string][]time.Time{}}
}

// Take records one more for key at now, unless key already has the limit
// within the window before now; one taken exactly a window ago no longer
// counts. The check and the record share one lock, so requests at the same
// moment cannot pass the limit together. The error is always nil.
func (c *WindowCounter) Take(_ context.Context, key string, now time.Time) (bool, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	cutoff := now.Add(-c.window)
	c.sweep(now, cutoff)
	times := c.times[key]
	i := 0
	for i < len(times) && !times[i].After(cutoff) {
		i++
	}
	times = times[i:]
	if len(times) >= c.limit {
		c.times[key] = times
		return false, nil
	}
	c.times[key] = append(times, now)
	return true, nil
}

// Full reports whether Take would refuse key now, and records nothing. It
// is a question only: between asking and taking another request may take
// the last unit, so Take is still the one that decides.
func (c *WindowCounter) Full(_ context.Context, key string, now time.Time) (bool, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	cutoff := now.Add(-c.window)
	n := 0
	for _, t := range c.times[key] {
		if t.After(cutoff) {
			n++
		}
	}
	return n >= c.limit, nil
}

// GiveBack undoes a Take of key at now. The error is always nil.
func (c *WindowCounter) GiveBack(_ context.Context, key string, now time.Time) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	times := c.times[key]
	for i := len(times) - 1; i >= 0; i-- {
		if times[i].Equal(now) {
			times = append(times[:i], times[i+1:]...)
			break
		}
	}
	if len(times) == 0 {
		delete(c.times, key)
		return nil
	}
	c.times[key] = times
	return nil
}

// sweep forgets the keys whose every take is at cutoff or older, so the map
// does not keep every key it ever saw. The caller holds mu.
func (c *WindowCounter) sweep(now, cutoff time.Time) {
	if now.Sub(c.lastSweep) < sweepEvery {
		return
	}
	c.lastSweep = now
	for key, times := range c.times {
		if !times[len(times)-1].After(cutoff) {
			delete(c.times, key)
		}
	}
}
