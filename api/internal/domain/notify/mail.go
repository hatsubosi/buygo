package notify

import (
	"context"
	"time"
)

// Message is one letter: plain text to one address.
type Message struct {
	To      string
	Subject string
	Body    string
	// MessageID, with its angle brackets, is the same when a letter is sent
	// again.
	MessageID string
	// ListUnsubscribe is the https address that switches the class off; "" for
	// none.
	ListUnsubscribe string
	Date            time.Time
}

// Failure says what a failed send means for the rows of the letter.
type Failure int

const (
	// FailureConnection: the server could not be reached, TLS or the login
	// failed, or the sender was refused. Nothing is wrong with the letter and
	// nothing is counted; the round stops.
	FailureConnection Failure = iota + 1
	// FailureTemporary: a 4xx reply; try again later, uncounted.
	FailureTemporary
	// FailureRecipient: the server refused the address with a 5xx reply.
	FailureRecipient
	// FailureMessage: the server refused this letter with a 5xx reply, or it
	// cannot be written.
	FailureMessage
	// FailureUnanswered: the text was handed over and no reply came; the
	// server may have the letter.
	FailureUnanswered
)

// SendError is why a letter was not sent. Its text holds no address.
type SendError struct {
	Failure Failure
	Err     error
}

func (e *SendError) Error() string { return "sending mail: " + e.Err.Error() }

func (e *SendError) Unwrap() error { return e.Err }

// Recipient is what decides whether a person may be mailed, as it is at the
// moment of sending.
type Recipient struct {
	Deleted   bool
	Suspended bool
	Email     string
	Confirmed bool
	Activity  bool
	Deadline  bool
}

// PaymentFact is a payment record as it is at the moment of sending.
type PaymentFact struct {
	ID     string
	Status string
	Amount int64
	// OwnerID is whose order or registration it is on.
	OwnerID string
	// Exactly one of GroupBuyID and EventID is set; Title is its title.
	GroupBuyID string
	EventID    string
	Title      string
}

// ProposalFact is a proposal as it is at the moment of sending.
type ProposalFact struct {
	ID string
	// Status is as the table holds it: pending, accepted or rejected.
	Status string
	// OwnerID is who proposed it.
	OwnerID    string
	GroupBuyID string
	Title      string
	// Cancelled is PX-17's: accepted, and its member's order holds nothing
	// of its product.
	Cancelled bool
	// Closed is a group buy that is a draft or archived: nothing about a
	// proposal is said of it.
	Closed bool
}

// BundleFact is a bundle as it is at the moment of sending.
type BundleFact struct {
	ID      string
	OwnerID string
	Number  int
	Settled bool
	Failed  bool
	// Closed is a group buy that is a draft or archived: nothing about a
	// bundle is said of it.
	Closed bool
}

// Sent counts the letters of the last 24 hours.
type Sent struct {
	Total    int
	Confirm  int
	Deadline int
}

// Outbox is what the sending loop reads and writes. Every method is its own
// statement: the loop never holds a lock of the outbox while it touches
// another table.
type Outbox interface {
	// Expire gives up on unfinished, unclaimed (or abandoned: claimed before
	// leaseBefore) rows recorded before createdBefore, whatever their kind.
	Expire(ctx context.Context, createdBefore, leaseBefore, now time.Time) (int64, error)
	// Claim takes one letter: the first due row of these kinds by priority,
	// and every other unfinished row of its class for the same recipient and
	// context, due or not. A payment report that must still wait (NT-24) is
	// neither taken first nor taken along. A claim older than leaseBefore has
	// been abandoned.
	Claim(ctx context.Context, kinds []Kind, now, leaseBefore time.Time) ([]Row, error)
	// The methods below write only rows that still carry claimedAt.

	// Finish ends rows with an outcome.
	Finish(ctx context.Context, ids []string, claimedAt time.Time, outcome Outcome, now time.Time) error
	// Release takes back the attempt of rows that were not at fault.
	Release(ctx context.Context, ids []string, claimedAt time.Time) error
	// Defer is Release plus a later time.
	Defer(ctx context.Context, ids []string, claimedAt, notBefore time.Time) error
	// Postpone puts rows off and keeps the attempt counted.
	Postpone(ctx context.Context, ids []string, claimedAt, notBefore time.Time) error

	Sent(ctx context.Context, since time.Time) (Sent, error)
	SentTo(ctx context.Context, addressHash []byte, since time.Time) (int, error)
	// Requester is the RequesterHash of each of the user's logins and of
	// their ID.
	Requester(ctx context.Context, userID string) ([][]byte, error)
	// SentBy counts the confirmation letters a requester led to since a time.
	SentBy(ctx context.Context, requesterHashes [][]byte, since time.Time) (int, error)
	// RecordSend reserves one letter before the server is spoken to and
	// returns the reservation; requesterHashes is nil but for a confirmation.
	RecordSend(ctx context.Context, class Class, addressHash []byte, requesterHashes [][]byte, at time.Time) (string, error)
	// Unsend removes a reservation whose letter was never handed over.
	Unsend(ctx context.Context, id string) error

	// Recipient returns nil for a user that does not exist.
	Recipient(ctx context.Context, userID string) (*Recipient, error)
	// UnsubscribeToken returns the user's token, storing fresh when they have
	// none yet.
	UnsubscribeToken(ctx context.Context, userID, fresh string) (string, error)
	// Payments returns the records that exist, by ID.
	Payments(ctx context.Context, ids []string) (map[string]PaymentFact, error)
	// Proposals returns the proposals that exist, by ID.
	Proposals(ctx context.Context, ids []string) (map[string]ProposalFact, error)
	// Bundles returns the bundles that exist, by ID.
	Bundles(ctx context.Context, ids []string) (map[string]BundleFact, error)
	// PendingChange is AddressRepository's.
	PendingChange(ctx context.Context, userID string, now time.Time) (*EmailChange, error)
}
