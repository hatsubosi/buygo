package notify

import (
	"context"
	"time"
)

// The windows of the deadline scan (NT-28). A group buy or event is about to
// close when its deadline is at least DeadlineSoonLeast and at most
// DeadlineSoonMost away; that it closed is posted when the deadline passed at
// most ClosedPostedWithin ago.
const (
	DeadlineSoonLeast  = time.Hour
	DeadlineSoonMost   = 24 * time.Hour
	ClosedPostedWithin = 24 * time.Hour
)

// Due is a group buy or event whose deadline the scan has to act on.
type Due struct {
	ID      string
	IsEvent bool
	// Closed: the deadline has passed; otherwise it is about to.
	Closed bool
}

// DeadlineStore is what the deadline scan reads and writes.
type DeadlineStore interface {
	// DueDeadlines lists the open group buys and events whose deadline has
	// not been acted on yet, without locking; the passed ones only with
	// closed.
	DueDeadlines(ctx context.Context, now time.Time, closed bool) ([]Due, error)
	// RecordDeadline acts on one of them in a transaction of its own: if it
	// is still due and nobody is writing it, it is marked and what there is
	// to tell is recorded. messages is whether channel messages are on. It
	// reports whether the mark was made.
	RecordDeadline(ctx context.Context, due Due, now time.Time, messages bool) (bool, error)
}
