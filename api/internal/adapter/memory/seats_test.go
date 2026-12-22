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

func (s *Seats) entries() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return len(s.held)
}

// UP-04: a key holds at most n seats; another key is not affected; a seat
// that is given back can be taken again.
func TestRule_UP04_SeatsAreCountedPerKey(t *testing.T) {
	s := NewSeats(2)
	ctx := context.Background()
	a1, err := s.Acquire(ctx, "a")
	require.NoError(t, err)
	a2, err := s.Acquire(ctx, "a")
	require.NoError(t, err)

	short, cancel := context.WithTimeout(ctx, 20*time.Millisecond)
	defer cancel()
	_, err = s.Acquire(short, "a")
	assert.ErrorIs(t, err, context.DeadlineExceeded, "a third seat for the same key")

	b1, err := s.Acquire(ctx, "b")
	require.NoError(t, err, "another key is not held back")

	a1()
	a1() // giving back twice gives back once
	a3, err := s.Acquire(ctx, "a")
	require.NoError(t, err, "after one was given back")

	_, err = s.Acquire(short, "a")
	assert.Error(t, err, "two are held again")
	for _, release := range []func(){a2, a3, b1} {
		release()
	}
	assert.Zero(t, s.entries(), "a key with no seat is forgotten, also after a wait that gave up")
}

// A waiter gets the seat when one is given back.
func TestRule_UP04_AWaiterTakesTheSeatGivenBack(t *testing.T) {
	s := NewSeats(1)
	first, err := s.Acquire(context.Background(), "a")
	require.NoError(t, err)
	got := make(chan func(), 1)
	go func() {
		release, err := s.Acquire(context.Background(), "a")
		if err == nil {
			got <- release
		}
	}()
	time.Sleep(20 * time.Millisecond)
	first()
	select {
	case release := <-got:
		release()
	case <-time.After(5 * time.Second):
		t.Fatal("the waiter never got the seat")
	}
	assert.Zero(t, s.entries())
}

// Under -race: many goroutines on a few keys never hold more than n seats of
// one key, and nothing is left in the map.
func TestRule_UP04_SeatsUnderConcurrency(t *testing.T) {
	const n, keys, workers, rounds = 2, 3, 30, 40
	s := NewSeats(n)
	var held [keys]atomic.Int32
	var over atomic.Bool
	var wg sync.WaitGroup
	for w := range workers {
		wg.Add(1)
		go func() {
			defer wg.Done()
			k := w % keys
			key := string(rune('a' + k))
			for range rounds {
				ctx, cancel := context.WithTimeout(context.Background(), 2*time.Millisecond)
				release, err := s.Acquire(ctx, key)
				cancel()
				if err != nil {
					continue // gave up: must leave nothing behind either
				}
				if held[k].Add(1) > n {
					over.Store(true)
				}
				time.Sleep(50 * time.Microsecond)
				held[k].Add(-1)
				release()
			}
		}()
	}
	wg.Wait()
	assert.False(t, over.Load(), "more than %d seats held for one key", n)
	assert.Zero(t, s.entries())
}
