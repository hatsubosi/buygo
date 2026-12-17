package memory

import (
	"context"
	"sync"
	"time"
)

const (
	// idleTimeout is how long a key may go unseen before the limiter
	// forgets it.
	idleTimeout = 10 * time.Minute
	// sweepInterval is the minimum time between two sweeps of the table.
	sweepInterval = time.Minute
)

// RateLimiter gives each key a token bucket: burst requests at once, refilled
// at rps a second.
type RateLimiter struct {
	rps   float64
	burst float64
	now   func() time.Time

	mu        sync.Mutex
	buckets   map[string]*bucket
	lastSweep time.Time
}

type bucket struct {
	tokens   float64
	lastSeen time.Time
}

// NewRateLimiter creates a limiter whose buckets are all full.
func NewRateLimiter(rps float64, burst int, now func() time.Time) *RateLimiter {
	return &RateLimiter{rps: rps, burst: float64(burst), now: now, buckets: map[string]*bucket{}, lastSweep: now()}
}

// Allow takes a token from key's bucket; false when it is empty. The error is
// always nil.
func (l *RateLimiter) Allow(_ context.Context, key string) (bool, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	now := l.now()
	if now.Sub(l.lastSweep) >= sweepInterval {
		l.sweep(now)
	}
	b, ok := l.buckets[key]
	if !ok {
		b = &bucket{tokens: l.burst, lastSeen: now}
		l.buckets[key] = b
	}
	b.tokens = min(l.burst, b.tokens+now.Sub(b.lastSeen).Seconds()*l.rps)
	b.lastSeen = now
	if b.tokens < 1 {
		return false, nil
	}
	b.tokens--
	return true, nil
}

// sweep removes keys unseen for more than idleTimeout. The caller holds mu.
func (l *RateLimiter) sweep(now time.Time) {
	l.lastSweep = now
	for key, b := range l.buckets {
		if now.Sub(b.lastSeen) > idleTimeout {
			delete(l.buckets, key)
		}
	}
}
