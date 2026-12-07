package service

import (
	"context"
	"time"

	"github.com/hatsubosi/buygo/api/internal/domain/groupbuy"
)

// transitions is the table of allowed status changes (A-1), from the
// effective status. Moving to or from archived is for the creator only.
var transitions = map[groupbuy.GroupBuyStatus][]groupbuy.GroupBuyStatus{
	groupbuy.GroupBuyStatusDraft:    {groupbuy.GroupBuyStatusActive, groupbuy.GroupBuyStatusArchived},
	groupbuy.GroupBuyStatusActive:   {groupbuy.GroupBuyStatusEnded, groupbuy.GroupBuyStatusDraft, groupbuy.GroupBuyStatusArchived},
	groupbuy.GroupBuyStatusEnded:    {groupbuy.GroupBuyStatusActive, groupbuy.GroupBuyStatusDraft, groupbuy.GroupBuyStatusArchived},
	groupbuy.GroupBuyStatusArchived: {groupbuy.GroupBuyStatusEnded},
}

func transitionAllowed(from, to groupbuy.GroupBuyStatus) bool {
	for _, t := range transitions[from] {
		if t == to {
			return true
		}
	}
	return false
}

// UpdateGroupBuyStatus opens, closes, reopens, archives or restores a group
// buy (GB-02). With the group buy row locked it checks, in this order: the
// transition table, then for opening the deadline (GB-04), the pickup
// options (GB-15), the payment methods (GB-16) and the products; for going
// back to draft that no order exists. newDeadline or clearDeadline change
// the deadline in the same transaction, and only when opening.
func (s *GroupBuyService) UpdateGroupBuyStatus(ctx context.Context, id string, to groupbuy.GroupBuyStatus, newDeadline *time.Time, clearDeadline bool) (*GroupBuyView, error) {
	userID, role, err := checkLogin(ctx)
	if err != nil {
		return nil, err
	}
	switch to {
	case groupbuy.GroupBuyStatusDraft, groupbuy.GroupBuyStatusActive, groupbuy.GroupBuyStatusEnded, groupbuy.GroupBuyStatusArchived:
	default:
		return nil, invalid("status 必須是草稿、開放中、已截止或已封存")
	}
	if newDeadline != nil && clearDeadline {
		return nil, invalid("new_deadline 與 clear_deadline 不能同時給")
	}
	if (newDeadline != nil || clearDeadline) && to != groupbuy.GroupBuyStatusActive {
		return nil, invalid("只有改成開放中時才能同時改截止時間")
	}
	now := s.now()
	if newDeadline != nil && !newDeadline.After(now) {
		return nil, invalid("新的截止時間必須在現在之後")
	}
	c := caller{id: userID, role: role, ok: true}

	updated, err := s.repo.UpdateStatus(ctx, id, func(tx groupbuy.LifecycleTx, gb *groupbuy.GroupBuy) (*groupbuy.GroupBuy, error) {
		if !c.visible(gb) {
			return nil, ErrNotFound
		}
		if !c.canManage(gb) {
			return nil, ErrPermissionDenied
		}
		from := gb.EffectiveStatus(now)
		if (from == groupbuy.GroupBuyStatusArchived || to == groupbuy.GroupBuyStatusArchived) && !c.isCreator(gb) {
			return nil, ErrPermissionDenied
		}
		// An open group buy past its deadline may still be asked to close:
		// the stored status becomes closed, so a later deadline edit does
		// not reopen it by accident.
		closingExpired := gb.Status == groupbuy.GroupBuyStatusActive && from == groupbuy.GroupBuyStatusEnded && to == groupbuy.GroupBuyStatusEnded
		if !closingExpired && !transitionAllowed(from, to) {
			return nil, failed("團購不能從「" + statusLabel(from) + "」改成「" + statusLabel(to) + "」")
		}

		switch to {
		case groupbuy.GroupBuyStatusActive:
			// GB-04: the deadline that results must not already have passed.
			deadline := gb.Deadline
			if newDeadline != nil {
				deadline = newDeadline
			} else if clearDeadline {
				deadline = nil
			}
			if deadline != nil && !deadline.After(now) {
				return nil, failed("截止時間已經過了，請給新的截止時間，或清掉截止時間")
			}
			gb.Deadline = deadline
			if from == groupbuy.GroupBuyStatusDraft {
				if err := checkReadyToOpen(gb); err != nil {
					return nil, err
				}
			}
		case groupbuy.GroupBuyStatusDraft:
			n, err := tx.CountOrders()
			if err != nil {
				return nil, err
			}
			if n > 0 {
				return nil, failed("團購已經有人下單，不能改回草稿")
			}
		}

		gb.Status = to
		gb.UpdatedAt = now
		return gb, nil
	})
	if err != nil {
		return nil, err
	}
	return s.view(updated, c, groupbuy.AccessManage), nil
}

// checkReadyToOpen is what a draft needs before it opens: GB-15, GB-16 and
// at least one product.
func checkReadyToOpen(gb *groupbuy.GroupBuy) error {
	if len(gb.PickupOptions) == 0 {
		return failed("至少要開一種取貨方式才能開放")
	}
	if !gb.CashEnabled && !gb.TransferEnabled {
		return failed("至少要開一種付款方式（現金或轉帳）才能開放")
	}
	if len(gb.Products) == 0 {
		return failed("至少要有一項商品才能開放")
	}
	return nil
}

func statusLabel(s groupbuy.GroupBuyStatus) string {
	switch s {
	case groupbuy.GroupBuyStatusDraft:
		return "草稿"
	case groupbuy.GroupBuyStatusActive:
		return "開放中"
	case groupbuy.GroupBuyStatusEnded:
		return "已截止"
	case groupbuy.GroupBuyStatusArchived:
		return "已封存"
	}
	return ""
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
		return nil
	})
}

// TransferGroupBuy makes another existing user the creator; the old creator
// becomes a manager (GB-11). Only the creator and sysadmins may. It returns
// the group buy as the caller now sees it.
func (s *GroupBuyService) TransferGroupBuy(ctx context.Context, id, newCreatorID string) (*GroupBuyView, error) {
	userID, role, err := checkLogin(ctx)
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
	})
	if err != nil {
		return nil, err
	}
	return s.view(updated, c, groupbuy.AccessManage), nil
}
