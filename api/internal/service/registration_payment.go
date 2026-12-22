package service

import (
	"context"
	"slices"

	"github.com/google/uuid"

	"github.com/hatsubosi/buygo/api/internal/domain/event"
	"github.com/hatsubosi/buygo/api/internal/domain/notify"
	"github.com/hatsubosi/buygo/api/internal/domain/payment"
)

// The payment records of registrations: the same rules as orders' (A-6b,
// RG-11), from the payment package.

// AddMyRegistrationPayment records a pending payment on the caller's
// registration (PY-03, PY-05), whatever the event's status. Another user's
// registration is NotFound (AZ-01).
func (s *EventService) AddMyRegistrationPayment(ctx context.Context, registrationID string, in PaymentInput) (*RegistrationView, error) {
	return s.writeMyRegistrationPayment(ctx, registrationID, "", func(ev *event.Event, r *event.Registration) (*payment.Write, error) {
		now := s.now()
		p, err := ev.PaymentMethods().CheckMember(in, now)
		if err != nil {
			return nil, err
		}
		if err := payment.CheckRoom(r.Payments, "一筆報名"); err != nil {
			return nil, err
		}
		return &payment.Write{Insert: &payment.Record{
			ID: uuid.NewString(), RegistrationID: r.ID, Method: p.Method, AccountLast5: p.AccountLast5,
			Amount: p.Amount, PaidAt: *p.PaidAt, Status: payment.RecordPending,
			RecordedBy: r.UserID, CreatedAt: now,
		}, Notify: runNotices(s.mailOn, notify.KindPaymentReported, r.UserID, ev.ID, now,
			append(slices.Clone(ev.ManagerIDs), ev.CreatorID)...)}, nil
	})
}

// UpdateMyRegistrationPayment edits one of the caller's pending payment
// records (PY-04, PY-05). A confirmed or rejected one is FailedPrecondition;
// another user's, or an order's, is NotFound.
func (s *EventService) UpdateMyRegistrationPayment(ctx context.Context, paymentID string, in PaymentInput) (*RegistrationView, error) {
	return s.writeMyRegistrationPayment(ctx, "", paymentID, func(ev *event.Event, r *event.Registration) (*payment.Write, error) {
		rec, err := payment.Pending(r.Payments, paymentID)
		if err != nil {
			return nil, err
		}
		p, err := ev.PaymentMethods().CheckMember(in, s.now())
		if err != nil {
			return nil, err
		}
		return &payment.Write{Update: payment.Edited(rec, p)}, nil
	})
}

// DeleteMyRegistrationPayment deletes one of the caller's pending payment
// records (PY-04), with UpdateMyRegistrationPayment's errors.
func (s *EventService) DeleteMyRegistrationPayment(ctx context.Context, paymentID string) (*RegistrationView, error) {
	return s.writeMyRegistrationPayment(ctx, "", paymentID, func(_ *event.Event, r *event.Registration) (*payment.Write, error) {
		if _, err := payment.Pending(r.Payments, paymentID); err != nil {
			return nil, err
		}
		return &payment.Write{DeleteID: paymentID}, nil
	})
}

// AddRegistrationPayment records a payment on a member's behalf, already
// confirmed (PY-08); a negative amount records a refund (PY-09).
func (s *EventService) AddRegistrationPayment(ctx context.Context, registrationID string, in PaymentInput) (*RegistrationView, error) {
	return s.writeManagedRegistrationPayment(ctx, registrationID, "", func(c caller, ev *event.Event, r *event.Registration) (*payment.Write, error) {
		now := s.now()
		p, err := ev.PaymentMethods().CheckManager(in, now)
		if err != nil {
			return nil, err
		}
		return &payment.Write{Insert: &payment.Record{
			ID: uuid.NewString(), RegistrationID: r.ID, Method: p.Method, AccountLast5: p.AccountLast5,
			Amount: p.Amount, PaidAt: *p.PaidAt, Status: payment.RecordConfirmed,
			ConfirmedAt: &now, ConfirmedBy: c.id, RecordedBy: c.id, CreatedAt: now,
		}}, nil
	})
}

// ConfirmRegistrationPayment confirms one payment record, pending or
// rejected, whose amount is still expectedAmount (A-6b, PY-07).
func (s *EventService) ConfirmRegistrationPayment(ctx context.Context, paymentID string, expectedAmount int64) (*RegistrationView, error) {
	return s.writeManagedRegistrationPayment(ctx, "", paymentID, func(c caller, _ *event.Event, r *event.Registration) (*payment.Write, error) {
		review, err := payment.Confirm(payment.Find(r.Payments, paymentID), expectedAmount, c.id, s.now())
		if err != nil {
			return nil, err
		}
		return &payment.Write{Review: review, Notify: s.paymentNotices(notify.KindPaymentConfirmed, c.id, r, review.Record)}, nil
	})
}

// RejectRegistrationPayment rejects one payment record, pending or
// confirmed, with an optional reason (A-6b, PY-07).
func (s *EventService) RejectRegistrationPayment(ctx context.Context, paymentID, reason string) (*RegistrationView, error) {
	return s.writeManagedRegistrationPayment(ctx, "", paymentID, func(c caller, _ *event.Event, r *event.Registration) (*payment.Write, error) {
		review, err := payment.Reject(payment.Find(r.Payments, paymentID), reason)
		if err != nil {
			return nil, err
		}
		return &payment.Write{Review: review, Notify: s.paymentNotices(notify.KindPaymentRejected, c.id, r, review.Record)}, nil
	})
}

// paymentNotices is GroupBuyService.paymentNotices for a registration; a
// walk-in one has no user.
func (s *EventService) paymentNotices(kind notify.Kind, actorID string, r *event.Registration, rec *payment.Record) []notify.Pending {
	if !s.mailOn {
		return nil
	}
	return paymentNotices(kind, actorID, r.UserID, r.ID, rec, s.now())
}

// writeMyRegistrationPayment runs change on the caller's registration under
// its lock, then returns the registration as stored.
func (s *EventService) writeMyRegistrationPayment(ctx context.Context, registrationID, paymentID string,
	change func(ev *event.Event, r *event.Registration) (*payment.Write, error),
) (*RegistrationView, error) {
	c := callerOf(ctx)
	if !c.ok {
		return nil, ErrUnauthorized
	}
	return s.writeRegistrationPayment(ctx, registrationID, paymentID, func(ev *event.Event, r *event.Registration) (*payment.Write, error) {
		if r.UserID != c.id {
			return nil, ErrNotFound
		}
		if r.User.Deleted() {
			return nil, ErrUnauthorized
		}
		return change(ev, r)
	})
}

// writeManagedRegistrationPayment is writeMyRegistrationPayment for the
// people who run the event, checked by managedPaymentCheck (as group buys).
func (s *EventService) writeManagedRegistrationPayment(ctx context.Context, registrationID, paymentID string,
	change func(c caller, ev *event.Event, r *event.Registration) (*payment.Write, error),
) (*RegistrationView, error) {
	c := callerOf(ctx)
	if !c.ok {
		return nil, ErrUnauthorized
	}
	return s.writeRegistrationPayment(ctx, registrationID, paymentID, func(ev *event.Event, r *event.Registration) (*payment.Write, error) {
		if err := managedPaymentCheck(c, ev, paymentID != "", r.UserID); err != nil {
			return nil, err
		}
		return change(c, ev, r)
	})
}

func (s *EventService) writeRegistrationPayment(ctx context.Context, registrationID, paymentID string,
	change func(ev *event.Event, r *event.Registration) (*payment.Write, error),
) (*RegistrationView, error) {
	r, ev, err := s.repo.WriteRegistrationPayment(ctx, registrationID, paymentID, change)
	if err != nil {
		return nil, err
	}
	return s.registrationView(ev, r), nil
}
