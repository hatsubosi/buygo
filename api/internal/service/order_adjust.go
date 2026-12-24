package service

import (
	"context"
	"fmt"

	"github.com/google/uuid"

	"github.com/hatsubosi/buygo/api/internal/domain/auth"
	"github.com/hatsubosi/buygo/api/internal/domain/groupbuy"
	"github.com/hatsubosi/buygo/api/internal/domain/notify"
	"github.com/hatsubosi/buygo/api/internal/domain/payment"
)

// The manager side of an order: changing a member's items,
// pickup, adjustments and payment records on their behalf. Each checks the
// caller on the order's own group buy (AZ-01): NotFound when they cannot
// see it, PermissionDenied when they see it but do not manage it. A request
// naming a payment record or an adjustment of someone else's order is
// NotFound either way.

// AdjustOrderInput is an AdjustOrder request. Contact nil means not sent.
type AdjustOrderInput struct {
	GroupBuyID string
	UserID     string
	Items      []DesiredQuantity
	Contact    *ContactInput
}

// AdjustOrder changes a member's unordered items on their behalf (A-3 with
// its six differences, AJ-01 to AJ-04): any status but archived, the cap
// but not the per-person limit (the specs over it are returned), no notice
// agreement or pickup asked for, an emptied order is kept. It creates the
// order when the member has none: they must exist and not be suspended,
// and the contact is required then; on an existing order a contact left
// out keeps the old one.
func (s *GroupBuyService) AdjustOrder(ctx context.Context, in AdjustOrderInput) (*OrderView, []string, error) {
	userID, role, err := checkLogin(ctx)
	if err != nil {
		return nil, nil, err
	}
	c := caller{id: userID, role: role, ok: true}
	var contact ContactInput
	var contactErr error
	if in.Contact != nil {
		contact, contactErr = checkContact(*in.Contact)
	}
	specIDs, wants, inputErr := checkWants(in.Items)

	now := s.now()
	var overLimit []string
	var suspended bool
	stored, gb, err := s.repo.SaveOrder(ctx, in.GroupBuyID, in.UserID, specIDs, nil,
		func(tx groupbuy.OrderTx, gb *groupbuy.GroupBuy) (*groupbuy.Order, error) {
			if err := checkItemsWrite(c, gb, "團購已封存，不能調整訂單"); err != nil {
				return nil, err
			}
			if gb.Status == groupbuy.GroupBuyStatusDraft {
				return nil, failed("團購還是草稿，不能替成員建立或調整訂單") // a draft has no orders (A-1)
			}
			if contactErr != nil {
				return nil, contactErr
			}
			if inputErr != nil {
				return nil, inputErr
			}
			member, err := tx.User(in.UserID)
			if err != nil {
				return nil, err
			}
			if member == nil {
				return nil, ErrNotFound
			}
			suspended = member.SuspendedAt != nil
			if in.Contact == nil {
				return nil, nil // only an existing order can be adjusted without a contact
			}
			code, _, err := auth.NewSecret()
			if err != nil {
				return nil, err
			}
			return &groupbuy.Order{
				PickupCode: code,
				ID:         uuid.NewString(), GroupBuyID: gb.ID, UserID: in.UserID,
				ContactPlatform: contact.Platform, ContactHandle: contact.Handle, Note: contact.Note,
				CreatedAt: now, UpdatedAt: now,
			}, nil
		},
		func(tx groupbuy.OrderTx, gb *groupbuy.GroupBuy, specs map[string]*groupbuy.LockedSpec, o *groupbuy.Order, isNew bool) (*groupbuy.OrderWrite, error) {
			if o == nil {
				return nil, fmt.Errorf("%w: 替成員建立訂單時要填聯絡方式", ErrInvalidArgument)
			}
			if isNew && suspended {
				return nil, fmt.Errorf("%w: 這位使用者已被停權，不能替他建立訂單", ErrFailedPrecondition)
			}
			if err := checkNewOrderHasItems(isNew, wants); err != nil {
				return nil, err
			}
			told, err := s.amountRose(c.id, gb, o)
			if err != nil {
				return nil, err
			}
			w, _, over, err := applyWants(tx, gb, specs, o, wants, now, false)
			if err != nil {
				return nil, err
			}
			overLimit = over
			if in.Contact != nil {
				o.ContactPlatform, o.ContactHandle, o.Note = contact.Platform, contact.Handle, contact.Note
			}
			o.UpdatedAt = now
			w.Notices = told
			return w, nil
		})
	if err != nil {
		return nil, nil, err
	}
	v, err := s.orderView(gb, stored)
	if err != nil {
		return nil, nil, err
	}
	return v, overLimit, nil
}

// checkItemsWrite is checkFulfillmentRead plus "an archived group buy's
// items do not change", with the message for the action.
func checkItemsWrite(c caller, gb *groupbuy.GroupBuy, archived string) error {
	if err := checkFulfillmentRead(c, gb); err != nil {
		return err
	}
	if gb.Status == groupbuy.GroupBuyStatusArchived {
		return failed(archived)
	}
	return nil
}

// SetOrderPickupInput is a SetOrderPickup request. Pickup nil leaves the
// pickup unchanged; ExternalURL nil leaves the individual store link
// unchanged, empty clears it.
type SetOrderPickupInput struct {
	OrderID     string
	Pickup      *PickupInput
	ExternalURL *string
}

// SetOrderPickup sets a member's pickup on their behalf, or their own
// convenience-store link (A-3b, PK-02, PK-05). Unlike UpdateMyPickup it
// works after an item is delivered (PK-06) and on an archived group buy.
func (s *GroupBuyService) SetOrderPickup(ctx context.Context, in SetOrderPickupInput) (*OrderView, error) {
	userID, role, err := checkLogin(ctx)
	if err != nil {
		return nil, err
	}
	c := caller{id: userID, role: role, ok: true}
	if in.Pickup == nil && in.ExternalURL == nil {
		return nil, fmt.Errorf("%w: 請選擇取貨方式或設定超商連結", ErrInvalidArgument)
	}
	now := s.now()
	o, gb, err := s.repo.UpdateOrderPickup(ctx, in.OrderID, func(gb *groupbuy.GroupBuy, o *groupbuy.Order) (groupbuy.OrderNotices, error) {
		if err := checkFulfillmentRead(c, gb); err != nil {
			return nil, err
		}
		rose, err := s.amountRose(c.id, gb, o)
		if err != nil {
			return nil, err
		}
		told := both(rose, s.linked(c.id, gb, o))
		if in.ExternalURL != nil {
			if *in.ExternalURL != "" {
				if err := checkURL("超商連結", *in.ExternalURL); err != nil {
					return nil, err
				}
			}
			o.PickupExternalURL = *in.ExternalURL
		}
		if in.Pickup != nil {
			if err := gb.ApplyPickup(o, *in.Pickup); err != nil {
				return nil, err
			}
			if o.PickupType != groupbuy.PickupTypeStore {
				o.PickupExternalDoneAt = nil // only a store pickup has a store system to fill in
			}
		}
		o.UpdatedAt = now
		return told, nil
	})
	if err != nil {
		return nil, err
	}
	return s.orderView(gb, o)
}

// AddOrderAdjustment adds an extra charge or a discount to an order (AJ-05).
func (s *GroupBuyService) AddOrderAdjustment(ctx context.Context, orderID, label string, amount int64) (*OrderView, error) {
	return s.writeAdjustment(ctx, orderID, "", func(c caller, o *groupbuy.Order) (*groupbuy.AdjustmentWrite, error) {
		label, err := groupbuy.CheckAdjustment(label, amount)
		if err != nil {
			return nil, err
		}
		now := s.now()
		return &groupbuy.AdjustmentWrite{Insert: &groupbuy.Adjustment{
			ID: uuid.NewString(), OrderID: o.ID, Label: label, Amount: amount,
			CreatedBy: c.id, CreatedAt: now, UpdatedAt: now,
		}}, nil
	})
}

// UpdateOrderAdjustment changes an adjustment's label and amount (AJ-05).
func (s *GroupBuyService) UpdateOrderAdjustment(ctx context.Context, adjustmentID, label string, amount int64) (*OrderView, error) {
	return s.writeAdjustment(ctx, "", adjustmentID, func(_ caller, o *groupbuy.Order) (*groupbuy.AdjustmentWrite, error) {
		label, err := groupbuy.CheckAdjustment(label, amount)
		if err != nil {
			return nil, err
		}
		edited := *o.FindAdjustment(adjustmentID)
		edited.Label, edited.Amount, edited.UpdatedAt = label, amount, s.now()
		return &groupbuy.AdjustmentWrite{Update: &edited}, nil
	})
}

// DeleteOrderAdjustment removes an adjustment (AJ-05).
func (s *GroupBuyService) DeleteOrderAdjustment(ctx context.Context, adjustmentID string) (*OrderView, error) {
	return s.writeAdjustment(ctx, "", adjustmentID, func(caller, *groupbuy.Order) (*groupbuy.AdjustmentWrite, error) {
		return &groupbuy.AdjustmentWrite{DeleteID: adjustmentID}, nil
	})
}

func (s *GroupBuyService) writeAdjustment(ctx context.Context, orderID, adjustmentID string,
	change func(c caller, o *groupbuy.Order) (*groupbuy.AdjustmentWrite, error),
) (*OrderView, error) {
	userID, role, err := checkLogin(ctx)
	if err != nil {
		return nil, err
	}
	c := caller{id: userID, role: role, ok: true}
	o, gb, err := s.repo.WriteOrderAdjustment(ctx, orderID, adjustmentID, func(gb *groupbuy.GroupBuy, o *groupbuy.Order) (*groupbuy.AdjustmentWrite, error) {
		// An adjustment's own ID is seen by the same people as a payment
		// record's (AZ-01): to anyone else it does not exist.
		if err := managedPaymentCheck(c, gb, adjustmentID != "", o.UserID); err != nil {
			return nil, err
		}
		told, err := s.amountRose(c.id, gb, o)
		if err != nil {
			return nil, err
		}
		w, err := change(c, o)
		if err != nil {
			return nil, err
		}
		w.Notices = told
		return w, nil
	})
	if err != nil {
		return nil, err
	}
	return s.orderView(gb, o)
}

// AddOrderPayment records a payment on a member's behalf, already confirmed
// (PY-08); a negative amount records a refund (PY-09).
func (s *GroupBuyService) AddOrderPayment(ctx context.Context, orderID string, in PaymentInput) (*OrderView, error) {
	return s.writeManagedPayment(ctx, orderID, "", func(c caller, gb *groupbuy.GroupBuy, o *groupbuy.Order) (*payment.Write, error) {
		now := s.now()
		p, err := gb.PaymentMethods().CheckManager(in, now)
		if err != nil {
			return nil, err
		}
		return &payment.Write{Insert: &payment.Record{
			ID: uuid.NewString(), OrderID: o.ID, Method: p.Method, AccountLast5: p.AccountLast5,
			Amount: p.Amount, PaidAt: *p.PaidAt, Status: payment.RecordConfirmed,
			ConfirmedAt: &now, ConfirmedBy: c.id, RecordedBy: c.id, CreatedAt: now,
		}}, nil
	})
}

// ConfirmPayment confirms one payment record, pending or rejected, whose
// amount is still expectedAmount (A-6b, PY-07).
func (s *GroupBuyService) ConfirmPayment(ctx context.Context, paymentID string, expectedAmount int64) (*OrderView, error) {
	return s.writeManagedPayment(ctx, "", paymentID, func(c caller, _ *groupbuy.GroupBuy, o *groupbuy.Order) (*payment.Write, error) {
		review, err := payment.Confirm(payment.Find(o.Payments, paymentID), expectedAmount, c.id, s.now())
		if err != nil {
			return nil, err
		}
		return &payment.Write{Review: review, Notify: s.paymentNotices(notify.KindPaymentConfirmed, c.id, o, review.Record)}, nil
	})
}

// RejectPayment rejects one payment record, pending or confirmed, with an
// optional reason (A-6b, PY-07).
func (s *GroupBuyService) RejectPayment(ctx context.Context, paymentID, reason string) (*OrderView, error) {
	return s.writeManagedPayment(ctx, "", paymentID, func(c caller, _ *groupbuy.GroupBuy, o *groupbuy.Order) (*payment.Write, error) {
		review, err := payment.Reject(payment.Find(o.Payments, paymentID), reason)
		if err != nil {
			return nil, err
		}
		return &payment.Write{Review: review, Notify: s.paymentNotices(notify.KindPaymentRejected, c.id, o, review.Record)}, nil
	})
}

// paymentNotices is empty while the site sends no mail: nothing is recorded
// that would never be sent.
func (s *GroupBuyService) paymentNotices(kind notify.Kind, actorID string, o *groupbuy.Order, rec *payment.Record) []notify.Pending {
	if !s.mailOn {
		return nil
	}
	return paymentNotices(kind, actorID, o.UserID, o.ID, rec, s.now())
}

func (s *GroupBuyService) writeManagedPayment(ctx context.Context, orderID, paymentID string,
	change func(c caller, gb *groupbuy.GroupBuy, o *groupbuy.Order) (*payment.Write, error),
) (*OrderView, error) {
	userID, role, err := checkLogin(ctx)
	if err != nil {
		return nil, err
	}
	c := caller{id: userID, role: role, ok: true}
	o, gb, err := s.repo.WriteOrderPayment(ctx, orderID, paymentID, func(gb *groupbuy.GroupBuy, o *groupbuy.Order) (*payment.Write, error) {
		if err := managedPaymentCheck(c, gb, paymentID != "", o.UserID); err != nil {
			return nil, err
		}
		return change(c, gb, o)
	})
	if err != nil {
		return nil, err
	}
	return s.orderView(gb, o)
}
