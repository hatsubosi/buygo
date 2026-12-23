package notify

import (
	"context"
	"time"

	"github.com/hatsubosi/buygo/api/internal/domain/lifecycle"
)

// PostFailure says what a failed post to a channel means.
type PostFailure int

const (
	// PostLater: the channel asked to be written to later (429).
	PostLater PostFailure = iota + 1
	// PostUnavailable: a 403 or 5xx reply or no reply; try again later.
	PostUnavailable
	// PostRefused: any other reply; the address does not work.
	PostRefused
)

// PostError is why a message was not posted. Its text never holds the
// webhook address.
type PostError struct {
	Failure PostFailure
	// Status is the reply code; 0 when there was no reply.
	Status int
	// RetryAfter is what a PostLater reply asked for; 0 for nothing usable.
	RetryAfter time.Duration
	Cause      string
}

func (e *PostError) Error() string { return "posting to a channel: " + e.Cause }

// Channel is the group buy or event a message is about, as it is at the
// moment of sending.
type Channel struct {
	IsEvent  bool
	Title    string
	Status   lifecycle.Status
	Deadline *time.Time
	// RemindedFor is the deadline the scan last found about to pass, nil for
	// never.
	RemindedFor *time.Time
	// Webhook is "" when none is set; it is a secret.
	Webhook string
	Failed  bool
}

// ChannelStore is what the channel loop reads and writes. Every method is its
// own statement, as Outbox's are.
type ChannelStore interface {
	Expire(ctx context.Context, createdBefore, leaseBefore, now time.Time) (int64, error)
	// ClaimPost takes one due channel message, or none.
	ClaimPost(ctx context.Context, now, leaseBefore time.Time) ([]Row, error)
	Finish(ctx context.Context, ids []string, claimedAt time.Time, outcome Outcome, now time.Time) error
	Release(ctx context.Context, ids []string, claimedAt time.Time) error
	Defer(ctx context.Context, ids []string, claimedAt, notBefore time.Time) error
	Postpone(ctx context.Context, ids []string, claimedAt, notBefore time.Time) error
	// Channel returns nil for an id that is no group buy and no event.
	Channel(ctx context.Context, id string) (*Channel, error)
	// MarkWebhookFailed marks the address that was just used as not working,
	// unless it has been replaced since.
	MarkWebhookFailed(ctx context.Context, id, webhook string, now time.Time) error
}
