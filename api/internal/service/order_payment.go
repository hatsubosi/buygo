package service

import (
	"context"
	"slices"

	"github.com/google/uuid"

	"github.com/hatsubosi/buygo/api/internal/domain/groupbuy"
	"github.com/hatsubosi/buygo/api/internal/domain/notify"
	"github.com/hatsubosi/buygo/api/internal/domain/payment"
)

// PaymentInput is a payment a member reports or edits (PaymentInput in
// common.proto). PaidAt nil means it was not given.
type PaymentInput = payment.Input

// AddMyPayment records a pending payment on the caller's order (PY-03,
// PY-05, A-6b), whatever the group buy's status, and returns the order.
// Another user's order is NotFound (AZ-01).
func (s *GroupBuyService) AddMyPayment(ctx context.Context, orderID string, in PaymentInput) (*OrderView, error) {
	return s.writeMyPayment(ctx, orderID, "", func(gb *groupbuy.GroupBuy, o *groupbuy.Order) (*payment.Write, error) {
		now := s.now()
		p, err := gb.PaymentMethods().CheckMember(in, now)
		if err != nil {
			return nil, err
		}
		if err := payment.CheckRoom(o.Payments, "一張訂單"); err != nil {
			return nil, err
		}
		return &payment.Write{Insert: &payment.Record{
			ID: uuid.NewString(), OrderID: o.ID, Method: p.Method, AccountLast5: p.AccountLast5,
			Amount: p.Amount, PaidAt: *p.PaidAt, Status: payment.RecordPending,
			RecordedBy: o.UserID, CreatedAt: now,
		}, Notify: runNotices(s.mailOn, notify.KindPaymentReported, o.UserID, gb.ID, now,
			append(slices.Clone(gb.ManagerIDs), gb.CreatorID)...)}, nil
	})
}

// UpdateMyPayment edits one of the caller's pending payment records (PY-04,
// PY-05). A record that is confirmed or rejected is FailedPrecondition;
// another user's, or a registration's, is NotFound.
func (s *GroupBuyService) UpdateMyPayment(ctx context.Context, paymentID string, in PaymentInput) (*OrderView, error) {
	return s.writeMyPayment(ctx, "", paymentID, func(gb *groupbuy.GroupBuy, o *groupbuy.Order) (*payment.Write, error) {
		rec, err := payment.Pending(o.Payments, paymentID)
		if err != nil {
			return nil, err
		}
		p, err := gb.PaymentMethods().CheckMember(in, s.now())
		if err != nil {
			return nil, err
		}
		return &payment.Write{Update: payment.Edited(rec, p)}, nil
	})
}

// DeleteMyPayment deletes one of the caller's pending payment records
// (PY-04), with UpdateMyPayment's errors.
func (s *GroupBuyService) DeleteMyPayment(ctx context.Context, paymentID string) (*OrderView, error) {
	return s.writeMyPayment(ctx, "", paymentID, func(_ *groupbuy.GroupBuy, o *groupbuy.Order) (*payment.Write, error) {
		if _, err := payment.Pending(o.Payments, paymentID); err != nil {
			return nil, err
		}
		return &payment.Write{DeleteID: paymentID}, nil
	})
}

// writeMyPayment runs change on the caller's order under its lock, then
// returns the order as stored.
func (s *GroupBuyService) writeMyPayment(ctx context.Context, orderID, paymentID string,
	change func(gb *groupbuy.GroupBuy, o *groupbuy.Order) (*payment.Write, error),
) (*OrderView, error) {
	c := callerOf(ctx)
	if !c.ok {
		return nil, ErrUnauthorized
	}
	o, gb, err := s.repo.WriteOrderPayment(ctx, orderID, paymentID, func(gb *groupbuy.GroupBuy, o *groupbuy.Order) (*payment.Write, error) {
		if o.UserID != c.id {
			return nil, ErrNotFound
		}
		if o.User.Deleted() {
			return nil, ErrUnauthorized
		}
		return change(gb, o)
	})
	if err != nil {
		return nil, err
	}
	return s.orderView(gb, o)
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
