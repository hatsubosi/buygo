package service

import (
	"context"

	"github.com/hatsubosi/buygo/api/internal/domain/groupbuy"
)

// OrderAmounts computes one order's goods amount, payable amount and
// payment summary (algorithms.md A-5, A-6), from one read snapshot of the
// order, its payments and its group buy. It checks no access: the RPCs
// that return amounts check the caller first. domainerr.ErrNotFound if the
// order does not exist.
func (s *GroupBuyService) OrderAmounts(ctx context.Context, orderID string) (groupbuy.OrderAmounts, error) {
	o, gb, err := s.repo.GetOrderForAmounts(ctx, orderID)
	if err != nil {
		return groupbuy.OrderAmounts{}, err
	}
	totals, err := gb.OrderTotals(o)
	if err != nil {
		return groupbuy.OrderAmounts{}, err
	}
	return gb.Pricing().Amounts(totals), nil
}

// ListOrderAmounts is OrderAmounts for every order of the group buy, from
// one aggregate query read in the same snapshot as the pricing, keyed by
// order ID. It checks no access.
// domainerr.ErrNotFound if the group buy does not exist.
func (s *GroupBuyService) ListOrderAmounts(ctx context.Context, groupBuyID string) (map[string]groupbuy.OrderAmounts, error) {
	pricing, totals, err := s.repo.ListOrderTotals(ctx, groupBuyID)
	if err != nil {
		return nil, err
	}
	out := make(map[string]groupbuy.OrderAmounts, len(totals))
	for id, t := range totals {
		out[id] = pricing.Amounts(t)
	}
	return out, nil
}
