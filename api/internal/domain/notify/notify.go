// Package notify is what BuyGo tells people outside the site: the rows of the
// outbox (the notifications table), the letters made from them and the
// address a person has confirmed (docs/algorithms.md, A-20).
package notify

import "time"

// Kind is what happened.
type Kind string

const (
	// KindConfirmEmail asks a person to confirm an address; its subject and
	// context are the person.
	KindConfirmEmail Kind = "confirm_email"
	// KindPaymentConfirmed and KindPaymentRejected tell the person who
	// reported a payment what became of it; the subject is the payment
	// record, the context the order or registration.
	KindPaymentConfirmed Kind = "payment_confirmed"
	KindPaymentRejected  Kind = "payment_rejected"
)

// MailKinds are the kinds the mail loop sends.
var MailKinds = []Kind{KindConfirmEmail, KindPaymentConfirmed, KindPaymentRejected}

// Delay is how long an automatically recorded row waits, so that a run of
// actions by a manager becomes one letter.
const Delay = 10 * time.Minute

// Class groups kinds for the daily limit and the switches.
type Class string

const (
	// ClassConfirm is the confirmation of an address: no switch.
	ClassConfirm Class = "confirm"
	// ClassActivity is about the person's own orders, registrations and what
	// they run; users.notify_activity.
	ClassActivity Class = "activity"
	// ClassDeadline is the reminder that a group buy is about to close;
	// users.notify_deadline.
	ClassDeadline Class = "deadline"
)

// Class returns the class of a kind.
func (k Kind) Class() Class {
	if k == KindConfirmEmail {
		return ClassConfirm
	}
	return ClassActivity
}

// Pending is one thing to tell one person, as the write that caused it
// decided it. It holds IDs only: no amount, no personal data, no address.
type Pending struct {
	Kind Kind
	// UserID is the recipient; "" is a row with none (a channel message).
	UserID string
	// ContextID is what one letter is about; SubjectID the thing itself.
	ContextID string
	SubjectID string
	CreatedAt time.Time
	// NotBefore is the earliest time it may be sent.
	NotBefore time.Time
}

// Row is a row of the outbox as the sending loop claimed it.
type Row struct {
	ID        string
	Kind      Kind
	UserID    string
	ContextID string
	SubjectID string
	CreatedAt time.Time
	// ClaimedAt is when this claim was made: a result is only written while
	// the row still carries it.
	ClaimedAt time.Time
	// Attempts counts the claims that may have been the row's own fault;
	// Deferrals the temporary refusals, which set the backoff.
	Attempts  int
	Deferrals int
}

// Outcome is how a row ended.
type Outcome string

const (
	OutcomeSent    Outcome = "sent"
	OutcomeSkipped Outcome = "skipped"
	OutcomeGaveUp  Outcome = "gave_up"
)
