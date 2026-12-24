package groupbuy

import (
	"fmt"
	"slices"

	"github.com/shopspring/decimal"

	"github.com/hatsubosi/buygo/api/internal/domain/domainerr"
	"github.com/hatsubosi/buygo/api/internal/domain/user"
)

// RepriceRow is one order before and after re-pricing (A-10).
type RepriceRow struct {
	OrderID       string
	User          *user.User
	OldPayable    int64
	NewPayable    int64
	PayableChange int64 // NewPayable - OldPayable
	Confirmed     int64
	NewDifference int64 // NewPayable - Confirmed
	Pending       int64
}

// Reprice is what re-pricing the orders of a group buy changes (A-10).
type Reprice struct {
	Rows          []*RepriceRow
	OldGoodsTotal int64
	NewGoodsTotal int64
	// The proxy fees of the same orders (PX-26).
	OldProxyFeeTotal int64
	NewProxyFeeTotal int64
}

// ProfitSummary is a group buy's revenue, costs and profit (A-11).
type ProfitSummary struct {
	GoodsRevenue      int64
	ProxyFeeRevenue   int64
	ShareRevenue      int64
	Adjustments       int64
	Revenue           int64
	GoodsCost         int64
	OtherCosts        int64
	Cost              int64
	Profit            int64
	ShippingCollected int64
	ConfirmedPayments int64
	RateUsed          decimal.Decimal
	UsedQuoteRate     bool
}

// CheckRepriceable: only per-item pricing has unit prices to re-price
// (A-10, CO-07).
func (g *GroupBuy) CheckRepriceable() error {
	if g.PricingMode == PricingModeWholeOrder {
		return fmt.Errorf("%w: 整單結算的團購沒有單價可以重新計價", domainerr.ErrFailedPrecondition)
	}
	return nil
}

// Repriced is t with every non-failed item at its spec's current price and
// proxy fee.
func Repriced(t OrderTotals) OrderTotals {
	t.ItemsAtUnitPrice = t.ItemsAtFinal
	t.FeesAtUnit = t.FeesAtFinal
	return t
}

// Reprice compares the orders before and after re-pricing (A-10). after
// lists the orders as they are after it; an order missing from before
// (it came meanwhile) counts as unchanged. Rows are by member name, then
// order ID.
func (p Pricing) Reprice(before, after []OrderBasis) *Reprice {
	old := make(map[string]OrderTotals, len(before))
	out := &Reprice{Rows: make([]*RepriceRow, 0, len(after))}
	for _, b := range before {
		old[b.OrderID] = b.Totals
	}
	for _, a := range after {
		prev, ok := old[a.OrderID]
		if !ok {
			prev = a.Totals
		}
		was, now := p.Amounts(prev), p.Amounts(a.Totals)
		out.OldGoodsTotal += was.Goods
		out.NewGoodsTotal += now.Goods
		out.OldProxyFeeTotal += was.ProxyFee
		out.NewProxyFeeTotal += now.ProxyFee
		out.Rows = append(out.Rows, &RepriceRow{
			OrderID:       a.OrderID,
			User:          a.User,
			OldPayable:    was.Summary.Payable,
			NewPayable:    now.Summary.Payable,
			PayableChange: now.Summary.Payable - was.Summary.Payable,
			Confirmed:     now.Summary.Confirmed,
			NewDifference: now.Summary.Difference,
			Pending:       now.Summary.Pending,
		})
	}
	slices.SortFunc(out.Rows, func(a, b *RepriceRow) int {
		return byMember(a.User, a.OrderID, b.User, b.OrderID)
	})
	return out
}

// Profit computes the profit summary from every order of g and every
// cost (A-11). Goods cost is rounded once, over the whole group buy.
func (g *GroupBuy) Profit(orders []OrderBasis, costs []*Cost) ProfitSummary {
	p := g.Pricing()
	s := ProfitSummary{RateUsed: g.ExchangeRate, UsedQuoteRate: true}
	if g.ActualExchangeRate != nil {
		s.RateUsed, s.UsedQuoteRate = *g.ActualExchangeRate, false
	}
	original := decimal.Zero
	for _, o := range orders {
		s.GoodsRevenue += p.Goods(o.Totals)
		s.ProxyFeeRevenue += p.ProxyFee(o.Totals)
		s.ShareRevenue += o.Totals.CostShares
		s.Adjustments += o.Totals.Adjustments
		s.ShippingCollected += o.Totals.ShippingFee
		s.ConfirmedPayments += o.Totals.Confirmed
		original = original.Add(o.Totals.ItemsAtOriginal)
	}
	for _, c := range costs {
		s.OtherCosts += g.CostTWD(c)
	}
	s.Revenue = s.GoodsRevenue + s.ProxyFeeRevenue + s.ShareRevenue + s.Adjustments
	s.GoodsCost = original.Mul(s.RateUsed).Round(0).IntPart()
	s.Cost = s.GoodsCost + s.OtherCosts
	s.Profit = s.Revenue - s.Cost
	return s
}
