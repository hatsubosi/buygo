package memory

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/hatsubosi/buygo/api/internal/testutil/clock"
)

func allow(t *testing.T, l *RateLimiter, key string) bool {
	t.Helper()
	ok, err := l.Allow(context.Background(), key)
	require.NoError(t, err)
	return ok
}

func TestRateLimiter_BurstThenRefill(t *testing.T) {
	clk := clock.New(t0)
	l := NewRateLimiter(2, 3, clk.Now)
	for i := range 3 {
		assert.True(t, allow(t, l, "a"), "request %d of the burst", i+1)
	}
	assert.False(t, allow(t, l, "a"))
	assert.True(t, allow(t, l, "b"), "another key has its own burst")

	clk.Advance(500 * time.Millisecond) // two a second: one more
	assert.True(t, allow(t, l, "a"))
	assert.False(t, allow(t, l, "a"))

	clk.Advance(time.Minute) // never more than the burst
	for range 3 {
		assert.True(t, allow(t, l, "a"))
	}
	assert.False(t, allow(t, l, "a"))
}

func TestRateLimiter_EvictsKeysIdleMoreThan10Minutes(t *testing.T) {
	clk := clock.New(t0)
	l := NewRateLimiter(1, 1, clk.Now)
	allow(t, l, "1.1.1.1")
	require.Len(t, l.buckets, 1)

	clk.Advance(idleTimeout + time.Nanosecond)
	allow(t, l, "2.2.2.2") // a request triggers the sweep
	assert.Len(t, l.buckets, 1)
	assert.NotContains(t, l.buckets, "1.1.1.1")
}

func TestRateLimiter_KeepsKeyIdleExactly10Minutes(t *testing.T) {
	clk := clock.New(t0)
	l := NewRateLimiter(1, 1, clk.Now)
	allow(t, l, "1.1.1.1")

	clk.Advance(idleTimeout)
	allow(t, l, "2.2.2.2")
	assert.Contains(t, l.buckets, "1.1.1.1")
	assert.Len(t, l.buckets, 2)

	// Seeing it again resets its idle time.
	allow(t, l, "1.1.1.1")
	clk.Advance(sweepInterval)
	allow(t, l, "2.2.2.2")
	assert.Contains(t, l.buckets, "1.1.1.1", "seen a minute ago")
}
