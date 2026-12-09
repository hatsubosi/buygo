package groupbuy

import (
	"fmt"
	"strings"
	"time"

	"github.com/hatsubosi/buygo/api/internal/domain/domainerr"
	"github.com/hatsubosi/buygo/api/internal/domain/money"
	"github.com/hatsubosi/buygo/api/internal/domain/payment"
)

// MaxPendingPayments is how many pending payment records an order may have
// at once (PY-05).
const MaxPendingPayments = 10

// MemberPayment is a payment a member reports or edits. PaidAt nil means it
// was not given.
type MemberPayment struct {
	Method       payment.Method
	AccountLast5 string
	Amount       int64
	PaidAt       *time.Time
}

// CheckMemberPayment validates p against g at now (PY-05, A-6b) and
// returns it as stored: a cash payment keeps no last five digits.
func (g *GroupBuy) CheckMemberPayment(p MemberPayment, now time.Time) (MemberPayment, error) {
	return g.checkPayment(p, now, false)
}

// CheckManagerPayment is CheckMemberPayment for a payment a manager records
// (PY-08, PY-09): the amount may also be negative, a refund, but never 0.
func (g *GroupBuy) CheckManagerPayment(p MemberPayment, now time.Time) (MemberPayment, error) {
	return g.checkPayment(p, now, true)
}

func (g *GroupBuy) checkPayment(p MemberPayment, now time.Time, refundAllowed bool) (MemberPayment, error) {
	switch p.Method {
	case payment.MethodCash:
		if !g.CashEnabled {
			return p, fmt.Errorf("%w: 這個團購不收現金", domainerr.ErrInvalidArgument)
		}
		p.AccountLast5 = ""
	case payment.MethodTransfer:
		if !g.TransferEnabled {
			return p, fmt.Errorf("%w: 這個團購不收轉帳", domainerr.ErrInvalidArgument)
		}
		if !isFiveDigits(p.AccountLast5) {
			return p, fmt.Errorf("%w: 轉帳要填帳號後五碼（五個數字）", domainerr.ErrInvalidArgument)
		}
	default:
		return p, fmt.Errorf("%w: 請選擇付款方式", domainerr.ErrInvalidArgument)
	}
	switch {
	case p.Amount <= 0 && !refundAllowed:
		return p, fmt.Errorf("%w: 金額必須大於 0", domainerr.ErrInvalidArgument)
	case p.Amount == 0:
		return p, fmt.Errorf("%w: 金額不能是 0", domainerr.ErrInvalidArgument)
	}
	if err := money.CheckAmount("金額", p.Amount); err != nil {
		return p, err
	}
	if p.PaidAt == nil {
		return p, fmt.Errorf("%w: 請填付款時間", domainerr.ErrInvalidArgument)
	}
	if p.PaidAt.After(now) {
		return p, fmt.Errorf("%w: 付款時間不能晚於現在", domainerr.ErrInvalidArgument)
	}
	return p, nil
}

func isFiveDigits(s string) bool {
	if len(s) != 5 {
		return false
	}
	for i := range len(s) {
		if s[i] < '0' || s[i] > '9' {
			return false
		}
	}
	return true
}

// FindPayment returns o's payment record with the ID, or nil.
func (o *Order) FindPayment(id string) *payment.Record {
	for _, p := range o.Payments {
		if p.ID == id {
			return p
		}
	}
	return nil
}

// PendingPayments counts o's pending payment records.
func (o *Order) PendingPayments() int {
	n := 0
	for _, p := range o.Payments {
		if p.Status == payment.RecordPending {
			n++
		}
	}
	return n
}

// PaymentWrite is what a payment change writes: a new record, an edit of a
// pending one, the deletion of a pending one, or a manager's confirmation or
// rejection (Review: the record as it becomes, applied only while the
// stored one still has the status and amount it was read with).
type PaymentWrite struct {
	Insert   *payment.Record
	Update   *payment.Record
	DeleteID string
	Review   *PaymentReview
}

// PaymentReview is a status change of one record by a manager (A-6b).
type PaymentReview struct {
	Record     *payment.Record // as it becomes
	FromStatus payment.RecordStatus
	FromAmount int64
}

// MaxRejectReasonRunes is the longest reason a rejection may give.
const MaxRejectReasonRunes = 200

// ConfirmRecord confirms rec for by at now (A-6b, PY-07): it must be pending
// or rejected (else FailedPrecondition), and its amount must still be the
// one the manager saw (else Aborted with CONFLICT: the member changed it).
func ConfirmRecord(rec *payment.Record, expectedAmount int64, by string, now time.Time) (*PaymentReview, error) {
	if rec.Status != payment.RecordPending && rec.Status != payment.RecordRejected {
		return nil, fmt.Errorf("%w: 這筆付款已經確認過了", domainerr.ErrFailedPrecondition)
	}
	if rec.Amount != expectedAmount {
		return nil, domainerr.WithReason(domainerr.ErrAborted, domainerr.ReasonConflict,
			fmt.Sprintf("這筆付款的金額已改成 %d，請重新整理後再確認", rec.Amount))
	}
	next := *rec
	next.Status, next.ConfirmedAt, next.ConfirmedBy, next.RejectReason = payment.RecordConfirmed, &now, by, ""
	return &PaymentReview{Record: &next, FromStatus: rec.Status, FromAmount: rec.Amount}, nil
}

// RejectRecord rejects rec with an optional reason (A-6b, PY-07): it must
// be pending or confirmed (else FailedPrecondition); a confirmation is
// cleared.
func RejectRecord(rec *payment.Record, reason string) (*PaymentReview, error) {
	reason = strings.TrimSpace(reason)
	if err := CheckRunes("退回原因", reason, MaxRejectReasonRunes); err != nil {
		return nil, err
	}
	if rec.Status != payment.RecordPending && rec.Status != payment.RecordConfirmed {
		return nil, fmt.Errorf("%w: 這筆付款已經退回了", domainerr.ErrFailedPrecondition)
	}
	next := *rec
	next.Status, next.ConfirmedAt, next.ConfirmedBy, next.RejectReason = payment.RecordRejected, nil, "", reason
	return &PaymentReview{Record: &next, FromStatus: rec.Status, FromAmount: rec.Amount}, nil
}
