package memory

import (
	"context"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

var t0 = time.Date(2026, 3, 1, 9, 0, 0, 0, time.UTC)

const day = 24 * time.Hour

func take(t *testing.T, c *WindowCounter, key string, now time.Time) bool {
	t.Helper()
	ok, err := c.Take(context.Background(), key, now)
	require.NoError(t, err)
	return ok
}

func TestWindowCounter_LimitsEachKeyWithinTheWindow(t *testing.T) {
	c := NewWindowCounter(2, day)
	assert.True(t, take(t, c, "a", t0))
	assert.True(t, take(t, c, "a", t0.Add(time.Hour)))
	assert.False(t, take(t, c, "a", t0.Add(2*time.Hour)), "a third one")
	assert.True(t, take(t, c, "b", t0.Add(2*time.Hour)), "someone else")
	assert.False(t, take(t, c, "a", t0.Add(day-time.Nanosecond)))
	assert.True(t, take(t, c, "a", t0.Add(day)), "exactly one window later the first no longer counts")
	assert.False(t, take(t, c, "a", t0.Add(day)), "the second still does")
}

func TestWindowCounter_GiveBackUndoesOneTake(t *testing.T) {
	c := NewWindowCounter(1, day)
	require.True(t, take(t, c, "a", t0))
	require.NoError(t, c.GiveBack(context.Background(), "a", t0))
	assert.Empty(t, c.times)
	assert.True(t, take(t, c, "a", t0))
	require.NoError(t, c.GiveBack(context.Background(), "a", t0.Add(time.Second)), "a time nothing was taken at")
	assert.False(t, take(t, c, "a", t0))
	assert.NoError(t, c.GiveBack(context.Background(), "nobody", t0))
}

func TestWindowCounter_HoldsUnderConcurrency(t *testing.T) {
	c := NewWindowCounter(5, day)
	var ok atomic.Int64
	var wg sync.WaitGroup
	for range 50 {
		wg.Go(func() {
			if got, err := c.Take(context.Background(), "a", t0); err == nil && got {
				ok.Add(1)
			}
		})
	}
	wg.Wait()
	assert.EqualValues(t, 5, ok.Load())
}

// A-16b: the memory does not keep everyone who ever uploaded.
func TestWindowCounter_ForgetsIdleKeys(t *testing.T) {
	c := NewWindowCounter(100, day)
	take(t, c, "a", t0)
	take(t, c, "b", t0.Add(2*time.Hour))
	require.Len(t, c.times, 2)
	take(t, c, "c", t0.Add(25*time.Hour))
	assert.Len(t, c.times, 2, "a's window is over: b and c")
	take(t, c, "c", t0.Add(27*time.Hour))
	assert.Len(t, c.times, 1, "b's window is over: c")
}

func TestWindowCounter_FullTakesNothing(t *testing.T) {
	c := NewWindowCounter(2, day)
	full := func(now time.Time) bool {
		t.Helper()
		got, err := c.Full(context.Background(), "a", now)
		require.NoError(t, err)
		return got
	}
	assert.False(t, full(t0), "nothing taken")
	for range 10 { // asking uses nothing up
		assert.False(t, full(t0))
	}
	require.True(t, take(t, c, "a", t0))
	assert.False(t, full(t0))
	require.True(t, take(t, c, "a", t0.Add(time.Hour)), "both units were still there after the questions")
	assert.True(t, full(t0.Add(2*time.Hour)))
	assert.False(t, full(t0.Add(day)), "exactly one window later the first no longer counts")
	assert.False(t, c.times["b"] != nil, "asking about someone does not record them")
	_, _ = c.Full(context.Background(), "b", t0)
	assert.Empty(t, c.times["b"])
	assert.False(t, take(t, c, "a", t0.Add(2*time.Hour)))
}
