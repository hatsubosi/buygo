package payment

import (
	"fmt"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/hatsubosi/buygo/api/internal/domain/domainerr"
	"github.com/hatsubosi/buygo/api/internal/domain/money"
	"github.com/hatsubosi/buygo/api/internal/domain/notify"
)

// The payment records of an order or a registration (A-6b): what members
// report, what managers record, confirm and reject. Group buys and events
// share all of it.

// MaxPending is how many pending payment records an order or a registration
// may have at once (PY-05).
const MaxPending = 10

// MaxRejectReasonRunes is the longest reason a rejection may give.
const MaxRejectReasonRunes = 200

// Input is a payment a member reports or a manager records (PaymentInput in
// common.proto). PaidAt nil means it was not given.
type Input struct {
	Method       Method
	AccountLast5 string
	Amount       int64
	PaidAt       *time.Time
}

// Methods are the payment methods a group buy or an event accepts.
type Methods struct {
	Cash     bool
	Transfer bool
}

// CheckMember validates a member's p at now (PY-05, A-6b) and returns it as
// stored: a cash payment keeps no last five digits.
func (m Methods) CheckMember(p Input, now time.Time) (Input, error) {
	return m.check(p, now, false)
}

// CheckManager is CheckMember for a payment a manager records (PY-08,
// PY-09): the amount may also be negative, a refund, but never 0.
func (m Methods) CheckManager(p Input, now time.Time) (Input, error) {
	return m.check(p, now, true)
}

func (m Methods) check(p Input, now time.Time, refundAllowed bool) (Input, error) {
	switch p.Method {
	case MethodCash:
		if !m.Cash {
			return p, fmt.Errorf("%w: 這裡不收現金", domainerr.ErrInvalidArgument)
		}
		p.AccountLast5 = ""
	case MethodTransfer:
		if !m.Transfer {
			return p, fmt.Errorf("%w: 這裡不收轉帳", domainerr.ErrInvalidArgument)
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

// Find returns the record with the ID, or nil.
func Find(records []*Record, id string) *Record {
	if i := slices.IndexFunc(records, func(r *Record) bool { return r.ID == id }); i >= 0 {
		return records[i]
	}
	return nil
}

// CheckRoom rejects a new pending record when records already hold
// MaxPending pending ones (PY-05); what names the owner ("一張訂單").
func CheckRoom(records []*Record, what string) error {
	n := 0
	for _, r := range records {
		if r.Status == RecordPending {
			n++
		}
	}
	if n >= MaxPending {
		return fmt.Errorf("%w: %s同時最多 %d 筆待確認的付款，請等主辦人確認後再回報", domainerr.ErrFailedPrecondition, what, MaxPending)
	}
	return nil
}

// Pending finds the record id among records and requires it pending (PY-04):
// a missing one is NotFound, a confirmed or rejected one FailedPrecondition.
func Pending(records []*Record, id string) (*Record, error) {
	r := Find(records, id)
	if r == nil {
		return nil, domainerr.ErrNotFound
	}
	if r.Status != RecordPending {
		return nil, fmt.Errorf("%w: 這筆付款已經由主辦人處理，不能再改或刪除", domainerr.ErrFailedPrecondition)
	}
	return r, nil
}

// Write is what a payment change writes: a new record, an edit of a pending
// one, the deletion of a pending one, or a manager's confirmation or
// rejection (Review: the record as it becomes, applied only while the
// stored one still has the status and amount it was read with).
type Write struct {
	Insert   *Record
	Update   *Record
	DeleteID string
	Review   *Review
	// Notify is recorded in the outbox after the payment, in the same
	// transaction; the service decides it (NT-04).
	Notify []notify.Pending
}

// Review is a status change of one record by a manager (A-6b).
type Review struct {
	Record     *Record // as it becomes
	FromStatus RecordStatus
	FromAmount int64
}

// Edited is rec with p's fields, for an Update.
func Edited(rec *Record, p Input) *Record {
	e := *rec
	e.Method, e.AccountLast5, e.Amount, e.PaidAt = p.Method, p.AccountLast5, p.Amount, *p.PaidAt
	return &e
}

// Confirm confirms rec for by at now (A-6b, PY-07): it must be pending or
// rejected (else FailedPrecondition), and its amount must still be the one
// the manager saw (else Aborted with CONFLICT: the member changed it). A
// nil rec is NotFound.
func Confirm(rec *Record, expectedAmount int64, by string, now time.Time) (*Review, error) {
	if rec == nil {
		return nil, domainerr.ErrNotFound
	}
	if rec.Status != RecordPending && rec.Status != RecordRejected {
		return nil, fmt.Errorf("%w: 這筆付款已經確認過了", domainerr.ErrFailedPrecondition)
	}
	if rec.Amount != expectedAmount {
		return nil, domainerr.WithReason(domainerr.ErrAborted, domainerr.ReasonConflict,
			fmt.Sprintf("這筆付款的金額已改成 %d，請重新整理後再確認", rec.Amount))
	}
	next := *rec
	next.Status, next.ConfirmedAt, next.ConfirmedBy, next.RejectReason = RecordConfirmed, &now, by, ""
	return &Review{Record: &next, FromStatus: rec.Status, FromAmount: rec.Amount}, nil
}

// Reject rejects rec with an optional reason (A-6b, PY-07): it must be
// pending or confirmed (else FailedPrecondition); a confirmation is
// cleared. A nil rec is NotFound.
func Reject(rec *Record, reason string) (*Review, error) {
	if rec == nil {
		return nil, domainerr.ErrNotFound
	}
	reason = strings.TrimSpace(reason)
	if utf8.RuneCountInString(reason) > MaxRejectReasonRunes {
		return nil, fmt.Errorf("%w: 退回原因最多 %d 個字", domainerr.ErrInvalidArgument, MaxRejectReasonRunes)
	}
	if rec.Status != RecordPending && rec.Status != RecordConfirmed {
		return nil, fmt.Errorf("%w: 這筆付款已經退回了", domainerr.ErrFailedPrecondition)
	}
	next := *rec
	next.Status, next.ConfirmedAt, next.ConfirmedBy, next.RejectReason = RecordRejected, nil, "", reason
	return &Review{Record: &next, FromStatus: rec.Status, FromAmount: rec.Amount}, nil
}

// Waiting is a group buy or an event with payments waiting for a manager.
type Waiting struct {
	ID    string
	Title string
	Count int
}
