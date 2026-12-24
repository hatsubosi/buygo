// Package payment holds what orders and registrations share about money
// paid: the payment records and the payment summary derived from them
// (algorithms.md A-6). Nothing here is stored except the records.
package payment

import "time"

// Status is the derived payment state of an order or registration (PY-06).
// The values match common.proto's PaymentStatus.
type Status int

const (
	StatusUnspecified Status = 0
	StatusUnpaid      Status = 1
	StatusPartial     Status = 2
	StatusPaid        Status = 3
	StatusOverpaid    Status = 4
)

// RecordStatus is a payment record's state (payments.status, A-6b).
type RecordStatus string

const (
	RecordPending   RecordStatus = "pending"
	RecordConfirmed RecordStatus = "confirmed"
	RecordRejected  RecordStatus = "rejected"
)

// Method is how a payment was made (payments.method).
type Method string

const (
	MethodCash     Method = "cash"
	MethodTransfer Method = "transfer"
)

// Record is one payment record of an order (OrderID set) or a registration
// (RegistrationID set), never both.
type Record struct {
	ID             string
	OrderID        string
	RegistrationID string
	Method         Method
	AccountLast5   string // empty for cash
	Amount         int64  // negative only for a refund a manager recorded
	PaidAt         time.Time
	Status         RecordStatus
	RejectReason   string
	ConfirmedAt    *time.Time
	ConfirmedBy    string // empty unless confirmed
	RecordedBy     string
	CreatedAt      time.Time
}

// Totals sums the confirmed records (refunds included) and the pending ones;
// rejected records count for neither.
func Totals(records []*Record) (confirmed, pending int64) {
	for _, r := range records {
		switch r.Status {
		case RecordConfirmed:
			confirmed += r.Amount
		case RecordPending:
			pending += r.Amount
		}
	}
	return confirmed, pending
}

// Summary is the money summary of an order or registration
// (common.proto PaymentSummary).
type Summary struct {
	Payable    int64
	Confirmed  int64
	Pending    int64
	Difference int64 // Payable - Confirmed: positive is owed, negative is to refund
	Status     Status
}

// Unreported is what the member still has to pay and report (A-15): what is
// owed less what they reported and nobody has confirmed yet, never negative.
func (s Summary) Unreported() int64 {
	return max(s.Difference-s.Pending, 0)
}

// Charges is what an order or a registration owes before payments (A-5):
// an order has goods, a proxy fee, a shipping fee, cost shares and adjustments; a
// registration has goods (its items) and a multi-item discount.
type Charges struct {
	Goods       int64
	ProxyFee    int64
	ShippingFee int64
	CostShares  int64
	Adjustments int64
	Discount    int64
}

// Payable is goods + proxy fee + shipping fee + cost shares + adjustments -
// discount.
func (c Charges) Payable() int64 {
	return c.Goods + c.ProxyFee + c.ShippingFee + c.CostShares + c.Adjustments - c.Discount
}

// Amounts is the one amount function of the system (A-5, A-6, PY-01), for
// orders and registrations alike: the payment summary of what c makes
// payable against the confirmed and pending totals.
func Amounts(c Charges, confirmed, pending int64) Summary {
	return Summarize(c.Payable(), confirmed, pending)
}

// Summarize derives the summary from what is payable and the confirmed and
// pending totals (A-6). A payable below zero counts as zero (PY-13), so the
// four statuses cover every case.
func Summarize(payable, confirmed, pending int64) Summary {
	payable = max(payable, 0)
	s := Summary{Payable: payable, Confirmed: confirmed, Pending: pending, Difference: payable - confirmed}
	switch {
	case confirmed > payable:
		s.Status = StatusOverpaid
	case confirmed == payable:
		s.Status = StatusPaid
	case confirmed > 0:
		s.Status = StatusPartial
	default:
		s.Status = StatusUnpaid
	}
	return s
}
