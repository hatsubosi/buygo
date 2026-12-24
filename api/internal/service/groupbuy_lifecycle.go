package service

import (
	"context"
	"time"

	"github.com/hatsubosi/buygo/api/internal/domain/groupbuy"
	"github.com/hatsubosi/buygo/api/internal/domain/lifecycle"
	"github.com/hatsubosi/buygo/api/internal/domain/notify"
)

// UpdateGroupBuyStatus opens, closes, reopens, archives or restores a group
// buy (GB-02). With the group buy row locked it checks, in this order: the
// transition table, then for opening the deadline (GB-04), the pickup
// options (GB-15), the payment methods (GB-16) and the products; for going
// back to draft that no order exists. newDeadline or clearDeadline change
// the deadline in the same transaction, and only when opening. Closing or
// archiving settles the bundles in it (BD-27); opening again takes back what
// fell in those not yet ordered (BD-34).
func (s *GroupBuyService) UpdateGroupBuyStatus(ctx context.Context, id string, to groupbuy.GroupBuyStatus, newDeadline *time.Time, clearDeadline bool) (*GroupBuyView, error) {
	userID, role, err := checkLogin(ctx)
	if err != nil {
		return nil, err
	}
	now := s.now()
	if err := checkStatusRequest(to, newDeadline, clearDeadline, now); err != nil {
		return nil, err
	}
	c := caller{id: userID, role: role, ok: true}

	updated, err := s.repo.UpdateStatus(ctx, id, func(tx groupbuy.LifecycleTx, gb *groupbuy.GroupBuy) (*groupbuy.GroupBuy, error) {
		if err := manageCheck(c, gb); err != nil {
			return nil, err
		}
		from, deadline, err := statusChange{noun: "團購", c: c, m: gb, deadline: gb.Deadline, now: now,
			to: to, newDeadline: newDeadline, clearDeadline: clearDeadline}.plan()
		if err != nil {
			return nil, err
		}
		switch to {
		case groupbuy.GroupBuyStatusActive:
			gb.Deadline = deadline
			if from == groupbuy.GroupBuyStatusDraft {
				if err := checkReadyToOpen(gb); err != nil {
					return nil, err
				}
			} else if err := tx.TakeBackFallen(now); err != nil {
				// BD-34: a draft never had anything fall.
				return nil, err
			}
		case groupbuy.GroupBuyStatusDraft:
			n, err := tx.CountOrders()
			if err != nil {
				return nil, err
			}
			if n > 0 {
				return nil, failed("團購已經有人下單，不能改回草稿")
			}
			// PX-34: its proposer could neither see nor withdraw it in a draft.
			pending, err := tx.HasPendingProposals()
			if err != nil {
				return nil, err
			}
			if pending {
				return nil, failed("團購有待審核的提出，不能改回草稿")
			}
		case groupbuy.GroupBuyStatusEnded, groupbuy.GroupBuyStatusArchived:
			// BD-27: what nobody claimed falls in the same write.
			settled, err := tx.SettleBundles(gb.ClosingAt(now), now)
			if err != nil {
				return nil, err
			}
			tx.Notify(s.fallenNotices(c.id, settled))
		}

		if s.discordOn {
			announceStatus(tx.Announce, id, from, to, gb.Status == groupbuy.GroupBuyStatusActive, gb.Deadline, now)
		}
		gb.Status = to
		gb.ArchivedAt = lifecycle.ArchivedAt(to, now)
		gb.UpdatedAt = now
		return gb, nil
	})
	if err != nil {
		return nil, err
	}
	return s.view(updated, c, groupbuy.AccessManage), nil
}

// checkReadyToOpen is what a draft needs before it opens: GB-15, GB-16 and
// something to do in it, a listed product or members proposing one (A-1).
func checkReadyToOpen(gb *groupbuy.GroupBuy) error {
	if len(gb.PickupOptions) == 0 {
		return failed("至少要開一種取貨方式才能開放")
	}
	if !gb.CashEnabled && !gb.TransferEnabled {
		return failed("至少要開一種付款方式（現金或轉帳）才能開放")
	}
	if len(gb.ListedProducts()) == 0 && !gb.ProposalsOpen {
		return failed("至少要有一項商品才能開放")
	}
	return nil
}

// DeleteGroupBuy deletes a group buy that has no orders (GB-10). Only the
// creator and sysadmins may. With the row locked, an order that arrives at
// the same time either stops the delete or is rejected.
func (s *GroupBuyService) DeleteGroupBuy(ctx context.Context, id string) error {
	userID, role, err := checkLogin(ctx)
	if err != nil {
		return err
	}
	c := caller{id: userID, role: role, ok: true}
	return s.repo.Delete(ctx, id, func(tx groupbuy.LifecycleTx, gb *groupbuy.GroupBuy) error {
		if !c.visible(gb) {
			return ErrNotFound
		}
		if !c.isCreator(gb) {
			return ErrPermissionDenied
		}
		n, err := tx.CountOrders()
		if err != nil {
			return err
		}
		if n > 0 {
			return failed("團購已經有人下單，不能刪除；請改用封存")
		}
		bundles, err := tx.HasBundles()
		if err != nil {
			return err
		}
		if bundles {
			return failed("團購開過套組，不能刪除；請改用封存")
		}
		pending, err := tx.HasPendingProposals()
		if err != nil {
			return err
		}
		if pending {
			return failed("團購有待審核的提出，不能刪除；請改用封存")
		}
		return nil
	})
}

// TransferGroupBuy makes another existing user the creator; the old creator
// becomes a manager (GB-11). Only the creator and sysadmins may. It returns
// the group buy as the caller now sees it. An access token may not (TK-05).
func (s *GroupBuyService) TransferGroupBuy(ctx context.Context, id, newCreatorID string) (*GroupBuyView, error) {
	userID, role, err := checkSession(ctx)
	if err != nil {
		return nil, err
	}
	c := caller{id: userID, role: role, ok: true}
	updated, err := s.repo.Transfer(ctx, id, newCreatorID, s.now(), func(gb *groupbuy.GroupBuy) error {
		if !c.visible(gb) {
			return ErrNotFound
		}
		if !c.isCreator(gb) {
			return ErrPermissionDenied
		}
		if gb.CreatorID == newCreatorID {
			return invalid("對方已經是創建者")
		}
		return nil
	}, runNotices(s.mailOn, notify.KindMadeCreator, userID, id, s.now(), newCreatorID)...)
	if err != nil {
		return nil, err
	}
	return s.view(updated, c, groupbuy.AccessManage), nil
}

// ClearArchivedPersonalData clears the recipient's name, phone and address and
// the account digits of every group buy and event archived 90 days before now
// or earlier (GB-22, EV-04), and returns how many group buys and events it
// cleared something of.
func (s *GroupBuyService) ClearArchivedPersonalData(ctx context.Context, now time.Time) (int64, error) {
	return s.repo.ClearArchivedPersonalData(ctx, now.Add(-lifecycle.PersonalDataRetention))
}
