package groupbuy

import "github.com/shopspring/decimal"

// ConvertPrice turns an original price into the final price in whole
// dollars (algorithms.md A-2, PR-02): original × rate, rounded by the
// method to a multiple of 10^digit. Everything is decimal; nothing passes
// through floating point. An unspecified method rounds down.
func ConvertPrice(original, rate decimal.Decimal, rounding RoundingConfig) int64 {
	unit := decimal.New(1, int32(rounding.Digit)) // #nosec G115 -- 0 to 4, checked when it is set.
	q := original.Mul(rate).Div(unit)
	var n decimal.Decimal
	switch rounding.Method {
	case RoundingMethodCeil:
		n = q.Ceil()
	case RoundingMethodRound:
		n = q.Add(decimal.New(5, -1)).Floor()
	default:
		n = q.Floor()
	}
	return n.Mul(unit).IntPart()
}

// EffectiveRate is the product's own exchange rate, or the group buy's
// quoted rate when the product does not override it (PR-03).
func (p *Product) EffectiveRate(groupBuyRate decimal.Decimal) decimal.Decimal {
	if p.ExchangeRate != nil {
		return *p.ExchangeRate
	}
	return groupBuyRate
}

// EffectiveRounding is the product's own rounding, or the group buy's when
// the product does not override it (PR-03). Method and digit are
// overridden together.
func (p *Product) EffectiveRounding(groupBuyRounding *RoundingConfig) RoundingConfig {
	if p.Rounding != nil {
		return *p.Rounding
	}
	return roundingOrFloor(groupBuyRounding)
}

// roundingOrFloor is the group buy's rounding; without one, down to whole
// dollars.
func roundingOrFloor(groupBuyRounding *RoundingConfig) RoundingConfig {
	if groupBuyRounding != nil {
		return *groupBuyRounding
	}
	return RoundingConfig{Method: RoundingMethodFloor}
}

// Reprice sets the product's PriceFinal and every spec's from the
// product's effective rate and rounding (A-2, PR-03, PR-13): a spec with
// its own original price converts that, the others the product's.
//
// It also sets every VIPPriceFinal, to nil included: with a VIP rate and no
// rate of the product's own it is the same original price converted at the
// VIP rate with the product's effective rounding (VP-01).
//
// And it sets every ProxyFeeFinal and VIPProxyFeeFinal: the fee on each of
// those prices for a proposed product, rounded as the group buy rounds (not
// as the product does), 0 and nil for every other product (PX-25).
func (p *Product) Reprice(groupBuyRate decimal.Decimal, groupBuyRounding *RoundingConfig, vipRate *decimal.Decimal, fee ProxyFee) {
	rate, rounding := p.EffectiveRate(groupBuyRate), p.EffectiveRounding(groupBuyRounding)
	vip := vipRate
	if p.ExchangeRate != nil {
		vip = nil
	}
	convert := func(original decimal.Decimal) (int64, *int64) {
		if vip == nil {
			return ConvertPrice(original, rate, rounding), nil
		}
		v := ConvertPrice(original, *vip, rounding)
		return ConvertPrice(original, rate, rounding), &v
	}
	p.PriceFinal, p.VIPPriceFinal = convert(p.PriceOriginal)
	for _, s := range p.Specs {
		original := p.PriceOriginal
		if s.PriceOriginal != nil {
			original = *s.PriceOriginal
		}
		s.PriceFinal, s.VIPPriceFinal = convert(original)

		s.ProxyFeeFinal, s.VIPProxyFeeFinal = 0, nil
		if p.ProposedBy == "" {
			continue
		}
		group := roundingOrFloor(groupBuyRounding)
		s.ProxyFeeFinal = fee.On(s.PriceFinal, group)
		if s.VIPPriceFinal != nil {
			v := fee.On(*s.VIPPriceFinal, group)
			s.VIPProxyFeeFinal = &v
		}
	}
}

// RecomputePrices reprices every product and its specs (PR-04, PR-13,
// VP-02). Call it whenever the group buy's quoted rate, VIP rate or
// rounding changes.
func (g *GroupBuy) RecomputePrices() {
	for _, p := range g.Products {
		g.RepriceProduct(p)
	}
}

// RepriceProduct is p.Reprice with g's rates, rounding and fee. Whole-order
// pricing charges no fee per unit (the order's is computed when read, PX-27),
// so there no spec carries one.
func (g *GroupBuy) RepriceProduct(p *Product) {
	p.Reprice(g.ExchangeRate, g.Rounding, g.VIPExchangeRate, g.ProxyFee)
	if g.PricingMode != PricingModeWholeOrder {
		return
	}
	for _, s := range p.Specs {
		s.ProxyFeeFinal, s.VIPProxyFeeFinal = 0, nil
	}
}
