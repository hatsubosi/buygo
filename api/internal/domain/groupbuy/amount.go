package groupbuy

import (
	"fmt"

	"github.com/shopspring/decimal"

	"github.com/hatsubosi/buygo/api/internal/domain/payment"
)

// Pricing is what of a group buy an order amount depends on: how orders
// are priced and, for whole-order pricing, the quoted rate and rounding.
type Pricing struct {
	Mode     PricingMode
	Rate     decimal.Decimal
	Rounding *RoundingConfig  // nil: round down to whole dollars
	VIPRate  *decimal.Decimal // nil: no VIP rate
	Fee      ProxyFee
}

// RateFor is the quoted rate an order's whole-order goods are converted
// with: the VIP rate for a VIP's order when there is one (VP-05).
func (p Pricing) RateFor(t OrderTotals) decimal.Decimal {
	if t.VIP && p.VIPRate != nil {
		return *p.VIPRate
	}
	return p.Rate
}

// Pricing returns the group buy's pricing.
func (g *GroupBuy) Pricing() Pricing {
	return Pricing{Mode: g.PricingMode, Rate: g.ExchangeRate, Rounding: g.Rounding, VIPRate: g.VIPExchangeRate, Fee: g.ProxyFee}
}

// OrderTotals are the sums over one order's rows that its amounts are
// computed from. GroupBuy.OrderTotals sums them from a loaded order; the
// repository's list query sums them in SQL for many orders at once. Both
// must agree (TestAmounts_ListMatchesSingle).
type OrderTotals struct {
	// Σ unit_price × quantity over the non-failed items; an item without a
	// unit price (whole-order pricing) adds 0.
	ItemsAtUnitPrice int64
	// Σ the current TWD price the member pays for the spec × quantity over
	// the non-failed items (the VIP price for a VIP where there is one):
	// ItemsAtUnitPrice after re-pricing (A-10, VP-04).
	ItemsAtFinal int64
	// Σ the spec's effective original price × quantity over the non-failed
	// items (A-2, PR-13): the spec's own price, else the product's.
	ItemsAtOriginal decimal.Decimal
	// Σ the pinned unit fee × quantity over the non-failed items (PX-25), and
	// the same at the fee each spec carries now for this member (PX-26).
	FeesAtUnit  int64
	FeesAtFinal int64
	// Σ the effective original price × quantity and Σ the quantity of the
	// non-failed items of proposed products: what the whole-order fee is
	// computed from (PX-27).
	ProposedAtOriginal decimal.Decimal
	ProposedQuantity   int64
	ShippingFee        int64
	// Σ the order's confirmed cost shares and Σ its adjustments.
	CostShares  int64
	Adjustments int64
	// Σ confirmed payment records (refunds included) and Σ pending ones.
	Confirmed int64
	Pending   int64
	// Σ quantity over the non-failed items: more than 0 exactly when the
	// order takes part in cost splits (A-9).
	Quantity int
	// VIP: the order's member is on the group buy's VIP list (Order.VIP).
	VIP bool
}

// OrderAmounts is what an order costs and where its payment stands
// (A-5, A-6). Never stored.
type OrderAmounts struct {
	Goods    int64
	ProxyFee int64
	Summary  payment.Summary
}

// Goods is the amount of the order's non-failed items (A-5, PY-02): per
// item, the sum of their fixed unit prices; whole-order, the original
// subtotal converted once with the group buy's rate and rounding.
func (p Pricing) Goods(t OrderTotals) int64 {
	if p.Mode != PricingModeWholeOrder {
		return t.ItemsAtUnitPrice
	}
	return ConvertPrice(t.ItemsAtOriginal, p.RateFor(t), roundingOrFloor(p.Rounding))
}

// Amounts is an order's goods, its proxy fee and its summary from
// payment.Amounts (A-5, A-6, PY-01): payable = goods + proxy fee + shipping
// fee + cost shares + adjustments, never below zero (PY-13). The payment
// timing plays no part (PY-11).
func (p Pricing) Amounts(t OrderTotals) OrderAmounts {
	goods, fee := p.Goods(t), p.ProxyFee(t)
	c := payment.Charges{Goods: goods, ProxyFee: fee, ShippingFee: t.ShippingFee, CostShares: t.CostShares, Adjustments: t.Adjustments}
	return OrderAmounts{Goods: goods, ProxyFee: fee, Summary: payment.Amounts(c, t.Confirmed, t.Pending)}
}

// OrderTotals sums o (its items and payments) for Amounts. The specs'
// original prices come from g's products, so g must be o's group buy
// loaded with its products; an item whose spec g does not have is an
// error.
func (g *GroupBuy) OrderTotals(o *Order) (OrderTotals, error) {
	originals := make(map[string]decimal.Decimal)
	finals := make(map[string]int64)
	fees := make(map[string]int64)
	proposed := make(map[string]bool)
	for _, p := range g.Products {
		for _, s := range p.Specs {
			finals[s.ID] = s.PriceFinal
			if o.VIP && s.VIPPriceFinal != nil {
				finals[s.ID] = *s.VIPPriceFinal
			}
			fees[s.ID] = s.ProxyFeeFinal
			if o.VIP && s.VIPProxyFeeFinal != nil {
				fees[s.ID] = *s.VIPProxyFeeFinal
			}
			proposed[s.ID] = p.ProposedBy != ""
			if s.PriceOriginal != nil {
				originals[s.ID] = *s.PriceOriginal
			} else {
				originals[s.ID] = p.PriceOriginal
			}
		}
	}
	t := OrderTotals{ShippingFee: o.ShippingFee, VIP: o.VIP}
	for _, it := range o.Items {
		original, ok := originals[it.SpecID]
		if !ok {
			return OrderTotals{}, fmt.Errorf("order %s: item %s has spec %s, not in group buy %s", o.ID, it.ID, it.SpecID, g.ID)
		}
		if it.Status == OrderItemStatusFailed {
			continue
		}
		if it.UnitPrice != nil {
			t.ItemsAtUnitPrice += *it.UnitPrice * int64(it.Quantity)
		}
		t.ItemsAtFinal += finals[it.SpecID] * int64(it.Quantity)
		subtotal := original.Mul(decimal.NewFromInt(int64(it.Quantity)))
		t.ItemsAtOriginal = t.ItemsAtOriginal.Add(subtotal)
		t.Quantity += it.Quantity
		t.FeesAtUnit += it.UnitFee * int64(it.Quantity)
		t.FeesAtFinal += fees[it.SpecID] * int64(it.Quantity)
		if proposed[it.SpecID] {
			t.ProposedAtOriginal = t.ProposedAtOriginal.Add(subtotal)
			t.ProposedQuantity += int64(it.Quantity)
		}
	}
	t.Confirmed, t.Pending = payment.Totals(o.Payments)
	for _, a := range o.Adjustments {
		t.Adjustments += a.Amount
	}
	for _, s := range o.CostShares {
		t.CostShares += s.Amount
	}
	return t, nil
}

// ProxyFee is the fee on an order's proposed, non-failed items (PX-28): per
// item, the sum of the fees pinned on them; whole-order, nothing is stored and
// it follows the fee setting and the rate (PX-27): the fixed amount a piece,
// or the percent of what the proposed items come to in TWD, rounded.
func (p Pricing) ProxyFee(t OrderTotals) int64 {
	if p.Mode != PricingModeWholeOrder {
		return t.FeesAtUnit
	}
	switch p.Fee.Kind {
	case ProxyFeeKindFixed:
		return p.Fee.Amount * t.ProposedQuantity
	case ProxyFeeKindPercent:
		rounding := roundingOrFloor(p.Rounding)
		return p.Fee.On(ConvertPrice(t.ProposedAtOriginal, p.RateFor(t), rounding), rounding)
	default:
		return 0
	}
}
