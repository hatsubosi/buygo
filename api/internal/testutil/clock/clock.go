// Package clock gives tests a "now" they control.
//
// Services take the current time as an injected func() time.Time (see the
// introduction of docs/wayfinder/impl/algorithms.md); tests pass Fake.Now instead
// of time.Now, so every time comparison is deterministic.
package clock

import (
	"sync"
	"time"
)

// Fake is a clock that only moves when the test moves it. It is safe for
// concurrent use, so concurrency tests can share one.
type Fake struct {
	mu  sync.Mutex
	now time.Time
}

// New returns a Fake clock reading now.
func New(now time.Time) *Fake {
	return &Fake{now: now}
}

// Now returns the clock's current time. Pass the method value (c.Now) where
// a func() time.Time is expected.
func (c *Fake) Now() time.Time {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.now
}

// Advance moves the clock forward by d.
func (c *Fake) Advance(d time.Duration) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.now = c.now.Add(d)
}

// Set moves the clock to t.
func (c *Fake) Set(t time.Time) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.now = t
}
