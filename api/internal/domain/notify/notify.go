// Package notify is what BuyGo tells people outside the site: the rows of the
// outbox (the notifications table), the letters made from them and the
// address a person has confirmed (docs/algorithms.md, A-20).
package notify

import (
	"fmt"
	"slices"
	"time"
)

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

// The other kinds the table holds. Each has its class here, so that none is
// ever sent under another's switch.
const (
	KindAmountDue         Kind = "amount_due"
	KindAmountDueReminder Kind = "amount_due_reminder"
	KindArrived           Kind = "arrived"
	KindStoreLink         Kind = "store_link"
	KindPaymentReported   Kind = "payment_reported"
	KindManagerAdded      Kind = "manager_added"
	KindMadeCreator       Kind = "made_creator"
	KindDeadlineSoon      Kind = "deadline_soon"
	// KindProposalAccepted and KindProposalRejected tell the person who
	// proposed a product what became of it (PX-35); the subject is the
	// proposal, the context their order or the group buy.
	KindProposalAccepted Kind = "proposal_accepted"
	KindProposalRejected Kind = "proposal_rejected"
	// KindBundleSettled tells a bundle's owner that pieces nobody claimed fell
	// to them (BD-47), KindBundleOwner a person a manager made its owner
	// (BD-48); the subject is the bundle, the context their order.
	KindBundleSettled Kind = "bundle_settled"
	KindBundleOwner   Kind = "bundle_owner"
)

// PaymentReportedEvery is the least between two payment_reported letters to
// one person about one group buy or event: a member who reports, or reports
// and withdraws, all day must not use up the site's letters.
const PaymentReportedEvery = 6 * time.Hour

// MailKinds are the kinds the mail loop sends.
var MailKinds = []Kind{
	KindConfirmEmail, KindPaymentConfirmed, KindPaymentRejected, KindAmountDue,
	KindAmountDueReminder, KindArrived, KindStoreLink,
	KindManagerAdded, KindMadeCreator, KindPaymentReported, KindDeadlineSoon,
	KindProposalAccepted, KindProposalRejected, KindBundleSettled, KindBundleOwner,
}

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

var classes = map[Kind]Class{
	KindConfirmEmail: ClassConfirm,
	KindAmountDue:    ClassActivity, KindAmountDueReminder: ClassActivity, KindArrived: ClassActivity,
	KindStoreLink: ClassActivity, KindPaymentConfirmed: ClassActivity, KindPaymentRejected: ClassActivity,
	KindPaymentReported: ClassActivity, KindManagerAdded: ClassActivity, KindMadeCreator: ClassActivity,
	KindProposalAccepted: ClassActivity, KindProposalRejected: ClassActivity,
	KindBundleSettled: ClassActivity, KindBundleOwner: ClassActivity,
	KindDeadlineSoon: ClassDeadline,
}

// Class returns the class of a mailed kind. A kind without one is an error,
// never a default.
func (k Kind) Class() (Class, error) {
	c, ok := classes[k]
	if !ok {
		return "", fmt.Errorf("notify: kind %q has no class", k)
	}
	return c, nil
}

// KindsOf returns the kinds of a class.
func KindsOf(c Class) []Kind {
	var out []Kind
	for k, of := range classes {
		if of == c {
			out = append(out, k)
		}
	}
	slices.Sort(out)
	return out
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
