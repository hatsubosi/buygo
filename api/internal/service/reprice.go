package service

import (
	"context"

	"github.com/hatsubosi/buygo/api/internal/domain/groupbuy"
	"github.com/hatsubosi/buygo/api/internal/domain/notify"
)

// RepriceRow is one order of a RepriceOrders result.
type RepriceRow = groupbuy.RepriceRow

// RepriceResult is a RepriceOrders result; Written is false for a dry run.
type RepriceResult struct {
	Rows          []*RepriceRow
	Written       bool
	OldGoodsTotal int64
	NewGoodsTotal int64
	// The proxy fees of the same orders (PX-26).
	OldProxyFeeTotal int64
	NewProxyFeeTotal int64
}

// ProfitView is a GetProfitSummary result: the summary and every cost.
type ProfitView struct {
	Summary groupbuy.ProfitSummary
	Costs   []*CostView
}

// RepriceOrders re-prices every non-failed item of a per-item group buy
// at its spec's current price (A-10, CO-07). A dry run only computes the
// change; otherwise the result is what the write actually did. Managers
// only, not on an archived group buy.
func (s *GroupBuyService) RepriceOrders(ctx context.Context, groupBuyID string, dryRun bool) (*RepriceResult, error) {
	c, err := managerCaller(ctx)
	if err != nil {
		return nil, err
	}
	check := func(gb *groupbuy.GroupBuy) error {
		if err := checkItemsWrite(c, gb, "團購已封存，不能重新計價"); err != nil {
			return err
		}
		return gb.CheckRepriceable()
	}
	var gb *groupbuy.GroupBuy
	var before, after []groupbuy.OrderBasis
	if dryRun {
		gb, before, err = s.repo.OrderBasis(ctx, groupBuyID, check)
		if err == nil {
			after = make([]groupbuy.OrderBasis, len(before))
			for i, b := range before {
				b.Totals = groupbuy.Repriced(b.Totals)
				after[i] = b
			}
		}
	} else {
		gb, before, after, err = s.repo.RepriceOrders(ctx, groupBuyID, check,
			func(gb *groupbuy.GroupBuy, before, after []groupbuy.OrderBasis) []notify.Pending {
				return s.basisRose(c.id, gb, before, after)
			})
	}
	if err != nil {
		return nil, err
	}
	r := gb.Pricing().Reprice(before, after)
	return &RepriceResult{Rows: r.Rows, Written: !dryRun, OldGoodsTotal: r.OldGoodsTotal, NewGoodsTotal: r.NewGoodsTotal,
		OldProxyFeeTotal: r.OldProxyFeeTotal, NewProxyFeeTotal: r.NewProxyFeeTotal}, nil
}

// GetProfitSummary returns the group buy's revenue, costs and profit
// (A-11, CO-08). Managers only (CO-09).
func (s *GroupBuyService) GetProfitSummary(ctx context.Context, groupBuyID string) (*ProfitView, error) {
	c, err := managerCaller(ctx)
	if err != nil {
		return nil, err
	}
	gb, orders, costs, err := s.repo.ProfitBasis(ctx, groupBuyID, func(gb *groupbuy.GroupBuy) error {
		return checkFulfillmentRead(c, gb)
	})
	if err != nil {
		return nil, err
	}
	out := &ProfitView{Summary: gb.Profit(orders, costs), Costs: make([]*CostView, len(costs))}
	for i, cost := range costs {
		out.Costs[i] = costView(gb, cost)
	}
	return out, nil
}
