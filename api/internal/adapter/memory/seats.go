package memory

import (
	"context"
	"sync"
)

// Seats lets each key hold at most perKey seats at once (UP-04). A key that
// asks for one more waits until it is given back or its context ends. Like
// the other counters here it lives in this process: with N instances a key
// may hold N times as many.
type Seats struct {
	perKey int

	mu   sync.Mutex
	held map[string]*keySeats
}

// keySeats are the seats of one key. refs counts those holding or waiting for
// one, so the entry can go when the last of them is done.
type keySeats struct {
	seats chan struct{}
	refs  int
}

// NewSeats creates seats with none held. perKey is at least 1.
func NewSeats(perKey int) *Seats {
	return &Seats{perKey: perKey, held: map[string]*keySeats{}}
}

// Acquire takes one seat of key, waiting while key holds all of them. It
// returns the function that gives the seat back (calling it again does
// nothing), or the error of ctx when ctx ended first, with nothing taken.
func (s *Seats) Acquire(ctx context.Context, key string) (release func(), err error) {
	s.mu.Lock()
	k := s.held[key]
	if k == nil {
		k = &keySeats{seats: make(chan struct{}, s.perKey)}
		s.held[key] = k
	}
	k.refs++
	s.mu.Unlock()

	select {
	case k.seats <- struct{}{}:
	case <-ctx.Done():
		s.forget(key, k)
		return nil, ctx.Err()
	}
	var once sync.Once
	return func() {
		once.Do(func() {
			<-k.seats
			s.forget(key, k)
		})
	}, nil
}

// forget drops one reference to k and removes the entry with the last one.
func (s *Seats) forget(key string, k *keySeats) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if k.refs--; k.refs == 0 {
		delete(s.held, key)
	}
}
