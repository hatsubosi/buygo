package service

import (
	"context"
	"fmt"

	"github.com/google/uuid"

	"github.com/hatsubosi/buygo/api/internal/domain/domainerr"
	"github.com/hatsubosi/buygo/api/internal/domain/groupbuy"
	"github.com/hatsubosi/buygo/api/internal/domain/notify"
)

// CostView is a cost with its amount in TWD as the group buy converts it
// now (A-9 twd).
type CostView struct {
	Cost      *groupbuy.Cost
	AmountTWD int64
}

// CostSharePreview is how a cost would be split now (A-9, CO-02): T, the
// shares and their sum, which may differ from T by a few dollars.
type CostSharePreview struct {
	AmountTWD   int64
	Shares      []*groupbuy.CostShare
	SharesTotal int64
}

func costView(gb *groupbuy.GroupBuy, c *groupbuy.Cost) *CostView {
	return &CostView{Cost: c, AmountTWD: gb.CostTWD(c)}
}

// managerCaller is the logged-in caller of a manager-side RPC.
func managerCaller(ctx context.Context) (caller, error) {
	userID, role, err := checkLogin(ctx)
	if err != nil {
		return caller{}, err
	}
	return caller{id: userID, role: role, ok: true}, nil
}

// ListCosts lists the group buy's costs, each with its confirmed shares
// (A-9). Managers only (CO-09).
func (s *GroupBuyService) ListCosts(ctx context.Context, groupBuyID string, limit, offset int) ([]*CostView, int, error) {
	c, err := managerCaller(ctx)
	if err != nil {
		return nil, 0, err
	}
	limit, offset = pageBounds(limit, offset)
	gb, costs, total, err := s.repo.ListCosts(ctx, groupBuyID, limit, offset, func(gb *groupbuy.GroupBuy) error {
		return checkFulfillmentRead(c, gb)
	})
	if err != nil {
		return nil, 0, err
	}
	out := make([]*CostView, len(costs))
	for i, cost := range costs {
		out[i] = costView(gb, cost)
	}
	return out, total, nil
}

// AddCost records a cost (A-9, CO-01, CO-06). Any status of the group buy
// takes costs, archived included.
func (s *GroupBuyService) AddCost(ctx context.Context, groupBuyID string, in groupbuy.CostInput) (*CostView, error) {
	c, err := managerCaller(ctx)
	if err != nil {
		return nil, err
	}
	var gb *groupbuy.GroupBuy
	stored, err := s.repo.CreateCost(ctx, groupBuyID, func(g *groupbuy.GroupBuy) (*groupbuy.Cost, error) {
		gb = g
		if err := checkFulfillmentRead(c, gb); err != nil {
			return nil, err
		}
		cost, err := gb.CheckCost(in)
		if err != nil {
			return nil, err
		}
		now := s.now()
		cost.ID, cost.GroupBuyID, cost.CreatedAt, cost.UpdatedAt = uuid.NewString(), gb.ID, now, now
		return cost, nil
	})
	if err != nil {
		return nil, err
	}
	return costView(gb, stored), nil
}

// UpdateCost edits a cost whose sharing is not confirmed (CO-05).
func (s *GroupBuyService) UpdateCost(ctx context.Context, costID string, in groupbuy.CostInput) (*CostView, error) {
	c, err := managerCaller(ctx)
	if err != nil {
		return nil, err
	}
	stored, gb, err := s.repo.WriteCost(ctx, costID, func(gb *groupbuy.GroupBuy, cur *groupbuy.Cost) (*groupbuy.Cost, error) {
		if err := checkFulfillmentRead(c, gb); err != nil {
			return nil, err
		}
		if err := groupbuy.CheckCostEditable(cur); err != nil {
			return nil, err
		}
		cost, err := gb.CheckCost(in)
		if err != nil {
			return nil, err
		}
		cost.ID, cost.GroupBuyID, cost.CreatedAt, cost.UpdatedAt = cur.ID, cur.GroupBuyID, cur.CreatedAt, s.now()
		return cost, nil
	})
	if err != nil {
		return nil, err
	}
	return costView(gb, stored), nil
}

// DeleteCost deletes a cost whose sharing is not confirmed (CO-05).
func (s *GroupBuyService) DeleteCost(ctx context.Context, costID string) error {
	c, err := managerCaller(ctx)
	if err != nil {
		return err
	}
	_, _, err = s.repo.WriteCost(ctx, costID, func(gb *groupbuy.GroupBuy, cur *groupbuy.Cost) (*groupbuy.Cost, error) {
		if err := checkFulfillmentRead(c, gb); err != nil {
			return nil, err
		}
		return nil, groupbuy.CheckCostEditable(cur)
	})
	return err
}

// PreviewCostShare splits the cost over the orders as they are now,
// writing nothing (A-9, CO-02). It works on any cost, shared or not,
// confirmed or not; confirmed shares are read from ListCosts instead.
func (s *GroupBuyService) PreviewCostShare(ctx context.Context, costID string) (*CostSharePreview, error) {
	c, err := managerCaller(ctx)
	if err != nil {
		return nil, err
	}
	gb, cost, basis, err := s.repo.CostShareBasis(ctx, costID, func(gb *groupbuy.GroupBuy, _ *groupbuy.Cost) error {
		return checkFulfillmentRead(c, gb)
	})
	if err != nil {
		return nil, err
	}
	total, shares, err := gb.SplitCost(cost, basis)
	if err != nil {
		return nil, err
	}
	groupbuy.SortShares(shares)
	return &CostSharePreview{AmountTWD: total, Shares: shares, SharesTotal: groupbuy.SharesTotal(shares)}, nil
}

// ConfirmCostShare freezes each order's share of a shared cost (A-9,
// CO-04); nobody to share it with is FailedPrecondition, and so is a bundle
// still unsettled (BD-35), after settling those that are due (BD-28). The
// result carries the frozen shares.
func (s *GroupBuyService) ConfirmCostShare(ctx context.Context, costID string) (*CostView, error) {
	c, err := managerCaller(ctx)
	if err != nil {
		return nil, err
	}
	check := func(gb *groupbuy.GroupBuy, cost *groupbuy.Cost) error {
		if err := checkFulfillmentRead(c, gb); err != nil {
			return err
		}
		return groupbuy.CheckCostConfirmable(cost)
	}
	read, _, _, err := s.repo.CostShareBasis(ctx, costID, check)
	if err != nil {
		return nil, err
	}
	if err := s.ensureSettled(ctx, read); err != nil {
		return nil, err
	}
	now := s.now()
	stored, gb, err := s.repo.ConfirmCostShare(ctx, costID, now, check,
		func(gb *groupbuy.GroupBuy, cost *groupbuy.Cost, basis []groupbuy.OrderBasis) ([]*groupbuy.CostShare, []notify.Pending, error) {
			if n := gb.UnsettledBundles(); n > 0 {
				// Past taking claims, it was due to be settled above: it
				// was reopened and closed again meanwhile.
				if gb.EffectiveStatus(now) != groupbuy.GroupBuyStatusActive {
					return nil, nil, domainerr.WithReason(domainerr.ErrAborted, domainerr.ReasonConflict, domainerr.ConflictMessage)
				}
				return nil, nil, fmt.Errorf("%w: 還有 %d 套沒有結算，截止或下單後才能確定分攤", domainerr.ErrFailedPrecondition, n)
			}
			_, shares, err := gb.SplitCost(cost, basis)
			if err != nil {
				return nil, nil, err
			}
			if len(shares) == 0 {
				return nil, nil, fmt.Errorf("%w: 目前沒有任何訂單可以分攤這筆費用", domainerr.ErrFailedPrecondition)
			}
			return shares, s.sharesRaised(c.id, gb, basis, shares), nil
		})
	if err != nil {
		return nil, err
	}
	return costView(gb, stored), nil
}

// UnconfirmCostShare drops a cost's frozen shares so it can be edited
// again; each payable loses that share (A-9, CO-05).
func (s *GroupBuyService) UnconfirmCostShare(ctx context.Context, costID string) (*CostView, error) {
	c, err := managerCaller(ctx)
	if err != nil {
		return nil, err
	}
	stored, gb, err := s.repo.UnconfirmCostShare(ctx, costID, s.now(), func(gb *groupbuy.GroupBuy, cost *groupbuy.Cost) error {
		if err := checkFulfillmentRead(c, gb); err != nil {
			return err
		}
		if cost.ShareConfirmedAt == nil {
			return fmt.Errorf("%w: 這筆費用還沒有確定分攤", domainerr.ErrFailedPrecondition)
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return costView(gb, stored), nil
}
