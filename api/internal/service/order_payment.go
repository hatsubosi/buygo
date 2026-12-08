package service

import (
	"context"
	"fmt"
	"slices"

	"github.com/google/uuid"

	"github.com/hatsubosi/buygo/api/internal/domain/groupbuy"
	"github.com/hatsubosi/buygo/api/internal/domain/payment"
)

// PaymentInput is a payment a member reports or edits (PaymentInput in
// common.proto). PaidAt nil means it was not given.
type PaymentInput = groupbuy.MemberPayment

// AddMyPayment records a pending payment on the caller's order (PY-03,
// PY-05, A-6b), whatever the group buy's status, and returns the order.
// Another user's order is NotFound (AZ-01).
func (s *GroupBuyService) AddMyPayment(ctx context.Context, orderID string, in PaymentInput) (*OrderView, error) {
	return s.writeMyPayment(ctx, orderID, "", func(gb *groupbuy.GroupBuy, o *groupbuy.Order) (*groupbuy.PaymentWrite, error) {
		now := s.now()
		p, err := gb.CheckMemberPayment(in, now)
		if err != nil {
			return nil, err
		}
		if o.PendingPayments() >= groupbuy.MaxPendingPayments {
			return nil, fmt.Errorf("%w: 一張訂單同時最多 %d 筆待確認的付款，請等主辦人確認後再回報", ErrFailedPrecondition, groupbuy.MaxPendingPayments)
		}
		return &groupbuy.PaymentWrite{Insert: &payment.Record{
			ID: uuid.NewString(), OrderID: o.ID, Method: p.Method, AccountLast5: p.AccountLast5,
			Amount: p.Amount, PaidAt: *p.PaidAt, Status: payment.RecordPending,
			RecordedBy: o.UserID, CreatedAt: now,
		}}, nil
	})
}

// UpdateMyPayment edits one of the caller's pending payment records (PY-04,
// PY-05). A record that is confirmed or rejected is FailedPrecondition;
// another user's, or a registration's, is NotFound.
func (s *GroupBuyService) UpdateMyPayment(ctx context.Context, paymentID string, in PaymentInput) (*OrderView, error) {
	return s.writeMyPayment(ctx, "", paymentID, func(gb *groupbuy.GroupBuy, o *groupbuy.Order) (*groupbuy.PaymentWrite, error) {
		rec, err := pendingRecord(o, paymentID)
		if err != nil {
			return nil, err
		}
		p, err := gb.CheckMemberPayment(in, s.now())
		if err != nil {
			return nil, err
		}
		edited := *rec
		edited.Method, edited.AccountLast5, edited.Amount, edited.PaidAt = p.Method, p.AccountLast5, p.Amount, *p.PaidAt
		return &groupbuy.PaymentWrite{Update: &edited}, nil
	})
}

// DeleteMyPayment deletes one of the caller's pending payment records
// (PY-04), with UpdateMyPayment's errors.
func (s *GroupBuyService) DeleteMyPayment(ctx context.Context, paymentID string) (*OrderView, error) {
	return s.writeMyPayment(ctx, "", paymentID, func(_ *groupbuy.GroupBuy, o *groupbuy.Order) (*groupbuy.PaymentWrite, error) {
		if _, err := pendingRecord(o, paymentID); err != nil {
			return nil, err
		}
		return &groupbuy.PaymentWrite{DeleteID: paymentID}, nil
	})
}

// writeMyPayment runs change on the caller's order under its lock, then
// returns the order as stored.
func (s *GroupBuyService) writeMyPayment(ctx context.Context, orderID, paymentID string,
	change func(gb *groupbuy.GroupBuy, o *groupbuy.Order) (*groupbuy.PaymentWrite, error),
) (*OrderView, error) {
	c := callerOf(ctx)
	if !c.ok {
		return nil, ErrUnauthorized
	}
	o, gb, err := s.repo.WriteOrderPayment(ctx, orderID, paymentID, func(gb *groupbuy.GroupBuy, o *groupbuy.Order) (*groupbuy.PaymentWrite, error) {
		if o.UserID != c.id {
			return nil, ErrNotFound
		}
		return change(gb, o)
	})
	if err != nil {
		return nil, err
	}
	return s.orderView(gb, o)
}

// pendingRecord finds the payment record id on o and requires it pending.
func pendingRecord(o *groupbuy.Order, id string) (*payment.Record, error) {
	i := slices.IndexFunc(o.Payments, func(p *payment.Record) bool { return p.ID == id })
	if i < 0 {
		return nil, ErrNotFound
	}
	if o.Payments[i].Status != payment.RecordPending {
		return nil, fmt.Errorf("%w: 這筆付款已經由主辦人處理，不能再改或刪除", ErrFailedPrecondition)
	}
	return o.Payments[i], nil
}

// CancelOrder deletes the caller's order, its items and payments, when A-3c
// allows it (OR-12): the group buy is effectively open, every non-failed
// item is unordered, no payment record is confirmed. Another user's order
// is NotFound.
func (s *GroupBuyService) CancelOrder(ctx context.Context, orderID string) error {
	c := callerOf(ctx)
	if !c.ok {
		return ErrUnauthorized
	}
	return s.repo.CancelOrder(ctx, orderID, func(gb *groupbuy.GroupBuy, o *groupbuy.Order) error {
		if o.UserID != c.id {
			return ErrNotFound
		}
		return gb.CancelBlocker(o, s.now())
	})
}
