package service

import (
	"context"
	"errors"
	"time"

	"github.com/hatsubosi/buygo/api/internal/domain/notify"
)

// DeadlineService acts on the deadlines that are near or just passed (NT-28).
type DeadlineService struct {
	store    notify.DeadlineStore
	now      func() time.Time
	messages bool
	letters  bool
}

// ScanOption changes what a DeadlineService records.
type ScanOption func(*DeadlineService)

// ScanForLetters records the reminders of NT-29; it is given while mail is on.
func ScanForLetters() ScanOption {
	return func(s *DeadlineService) { s.letters = true }
}

// NewDeadlineService scans deadlines and, with messages, records channel
// messages.
func NewDeadlineService(store notify.DeadlineStore, now func() time.Time, messages bool, opts ...ScanOption) *DeadlineService {
	s := &DeadlineService{store: store, now: now, messages: messages}
	for _, o := range opts {
		o(s)
	}
	return s
}

// Scan acts on every deadline that is due and returns how many were marked.
// One that fails does not stop the others.
func (s *DeadlineService) Scan(ctx context.Context) (int, error) {
	ctx, cancel := context.WithTimeout(ctx, mailRound)
	defer cancel()
	due, err := s.store.DueDeadlines(ctx, s.now(), s.messages)
	if err != nil {
		return 0, err
	}
	n := 0
	var failed []error
	for _, d := range due {
		if ctx.Err() != nil {
			break
		}
		marked, err := s.store.RecordDeadline(ctx, d, s.now(), s.letters, s.messages)
		if err != nil {
			failed = append(failed, err)
		}
		if marked {
			n++
		}
	}
	return n, errors.Join(failed...)
}
