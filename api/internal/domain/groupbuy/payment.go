package groupbuy

import (
	"fmt"
	"time"

	"github.com/hatsubosi/buygo/api/internal/domain/domainerr"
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
	if p.Amount <= 0 {
		return p, fmt.Errorf("%w: 金額必須大於 0", domainerr.ErrInvalidArgument)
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

// PaymentWrite is what a member's payment change writes: a new record, an
// edit of a pending one, or the deletion of a pending one.
type PaymentWrite struct {
	Insert   *payment.Record
	Update   *payment.Record
	DeleteID string
}
