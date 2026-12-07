package groupbuy

import "github.com/shopspring/decimal"

// ConvertPrice turns an original price into the final price in whole
// dollars (algorithms.md A-2, PR-02): original × rate, rounded by the
// method to a multiple of 10^digit. Everything is decimal; nothing passes
// through floating point. An unspecified method rounds down.
func ConvertPrice(original, rate decimal.Decimal, rounding RoundingConfig) int64 {
	unit := decimal.New(1, int32(rounding.Digit))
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
	if groupBuyRounding != nil {
		return *groupBuyRounding
	}
	return RoundingConfig{Method: RoundingMethodFloor}
}

// RecomputePrices sets every product's PriceFinal from its effective rate
// and rounding (PR-03, PR-04). Call it whenever the group buy's quoted rate
// or rounding, or a product's price, rate or rounding changes.
func (g *GroupBuy) RecomputePrices() {
	for _, p := range g.Products {
		p.PriceFinal = ConvertPrice(p.PriceOriginal, p.EffectiveRate(g.ExchangeRate), p.EffectiveRounding(g.Rounding))
	}
}
