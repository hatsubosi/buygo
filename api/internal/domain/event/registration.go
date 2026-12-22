package event

import (
	"fmt"
	"github.com/hatsubosi/buygo/api/internal/domain/lifecycle"
	"github.com/hatsubosi/buygo/api/internal/domain/notify"
	"time"

	"github.com/hatsubosi/buygo/api/internal/domain/domainerr"
	"github.com/hatsubosi/buygo/api/internal/domain/money"
	"github.com/hatsubosi/buygo/api/internal/domain/payment"
	"github.com/hatsubosi/buygo/api/internal/domain/user"
)

// Registration is one person's registration for an event (one per user
// and event, RG-01). A walk-in's (RG-21) has no user, only a typed name.
type Registration struct {
	ID      string
	EventID string
	UserID  string // "" for a walk-in
	User    *user.User
	// The walk-in's typed name; "" for a member's, and for a walk-in's after
	// it was cleared (A-13b), so never what tells the two apart (WalkIn).
	WalkInName      string
	ContactPlatform string
	ContactHandle   string
	Note            string
	// The multi-item discount computed when the registration was last saved
	// (RG-06, A-14); later rule changes do not touch it.
	DiscountAmount int64
	NoticeAgreedAt *time.Time
	// The check-in code (QR-01): random, unique, never changes.
	CheckinCode string
	Items       []*RegistrationItem // by the event's item order
	Payments    []*payment.Record   // by created_at, then id
	CreatedAt   time.Time
	UpdatedAt   time.Time
}

// WalkIn reports whether r is a walk-in's (RG-21): nobody's own (RG-23).
func (r *Registration) WalkIn() bool { return r.UserID == "" }

// RegistrationItem is the seats taken of one event item.
type RegistrationItem struct {
	EventItemID string
	Quantity    int
	// The item's price when it was added (RG-07).
	UnitPrice        int64
	AttendedQuantity int
	AttendedAt       *time.Time
	AttendedBy       *user.User
}

// Item returns the registration's line for the event item, or nil.
func (r *Registration) Item(eventItemID string) *RegistrationItem {
	for _, it := range r.Items {
		if it.EventItemID == eventItemID {
			return it
		}
	}
	return nil
}

// Subtotal is Σ unit price × quantity.
func (r *Registration) Subtotal() int64 {
	var n int64
	for _, it := range r.Items {
		n += it.UnitPrice * int64(it.Quantity)
	}
	return n
}

// HasAttended reports whether any seat has arrived (AT-02).
func (r *Registration) HasAttended() bool {
	for _, it := range r.Items {
		if it.AttendedQuantity > 0 {
			return true
		}
	}
	return false
}

// HasConfirmedPayment reports whether any payment record is confirmed (RG-10).
func (r *Registration) HasConfirmedPayment() bool {
	for _, p := range r.Payments {
		if p.Status == payment.RecordConfirmed {
			return true
		}
	}
	return false
}

// Summary is the registration's money summary (A-5, A-6): payable is the
// subtotal less the stored discount.
func (r *Registration) Summary() payment.Summary {
	confirmed, pending := payment.Totals(r.Payments)
	return payment.Amounts(payment.Charges{Goods: r.Subtotal(), Discount: r.DiscountAmount}, confirmed, pending)
}

// DiscountFor is A-14's discount(reg): the largest discount among the rules
// whose minimum number of distinct items the registration reaches, never
// more than the subtotal (RG-06).
func DiscountFor(rules []*Discount, items []*RegistrationItem) int64 {
	var subtotal int64
	for _, it := range items {
		subtotal += it.UnitPrice * int64(it.Quantity)
	}
	var best int64
	for _, d := range rules {
		if d.MinDistinctItems <= len(items) && d.DiscountAmount > best {
			best = d.DiscountAmount
		}
	}
	return min(best, subtotal)
}

// LockedItem is an event item as read FOR UPDATE by a registration save.
type LockedItem struct {
	ID              string
	Name            string
	Price           int64
	MaxParticipants *int
	AllowMultiple   bool
}

// RegistrationTx is what a registration save reads inside its transaction,
// with the items locked.
type RegistrationTx interface {
	// UsedSeats is Σ quantity of the item over every registration.
	UsedSeats(eventItemID string) (int, error)
	// Notices has f's rows recorded with the save, after its writes; f gets
	// the registration as stored. A removal records nothing.
	Notices(f func(after *Registration) []notify.Pending)
}

// PayDue is what the home page asks r's owner to pay (A-15): nothing for an
// archived event, else what is owed and not reported yet.
func (e *Event) PayDue(r *Registration) int64 {
	if e.Status == lifecycle.Archived {
		return 0
	}
	return r.Summary().Unreported()
}

// PaymentMethods are the payment methods e accepts (A-6b, shared with group
// buys).
func (e *Event) PaymentMethods() payment.Methods {
	return payment.Methods{Cash: e.CashEnabled, Transfer: e.TransferEnabled}
}

// AttendanceChange is one item's attended seats going From → To, recorded
// at At by By (A-14b).
type AttendanceChange struct {
	EventItemID string
	From, To    int
	At          time.Time
	By          string
}

// ConfirmedTotal sums r's confirmed payment records, refunds included
// (RemoveRegistration requires 0).
func (r *Registration) ConfirmedTotal() int64 {
	confirmed, _ := payment.Totals(r.Payments)
	return confirmed
}

// FullyAttended: every item (or only the one given) has all its seats
// arrived (AT-03).
func (r *Registration) FullyAttended(eventItemID string) bool {
	for _, it := range r.Items {
		if (eventItemID == "" || it.EventItemID == eventItemID) && it.AttendedQuantity < it.Quantity {
			return false
		}
	}
	return true
}

// MaxItemQuantity is the most seats one item of a registration may hold
// (RG-16); an order's line has the same limit (OR-20).
const MaxItemQuantity = 100_000

// CheckItemQuantity rejects a wanted quantity above MaxItemQuantity (RG-16).
func CheckItemQuantity(quantity int) error {
	if quantity > MaxItemQuantity {
		return fmt.Errorf("%w: 一個項目最多 100,000 個名額", domainerr.ErrInvalidArgument)
	}
	return nil
}

// CheckSubtotal rejects items whose Σ unit price × quantity is above
// money.MaxAmount (RG-17).
func CheckSubtotal(items []*RegistrationItem) error {
	r := Registration{Items: items}
	return money.CheckAmount("一張報名的金額", r.Subtotal())
}
