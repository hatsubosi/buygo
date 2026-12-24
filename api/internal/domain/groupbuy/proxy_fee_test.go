package groupbuy_test

import (
	"testing"

	"github.com/shopspring/decimal"
	"github.com/stretchr/testify/assert"

	"github.com/hatsubosi/buygo/api/internal/domain/groupbuy"
)

// PX-25: a percent fee is computed from the unit price in TWD and rounded by
// the group buy's rounding; a fixed fee is the amount; only proposed
// products have one.
func TestRule_PX25_FeeRounding(t *testing.T) {
	d := decimal.RequireFromString
	percent := groupbuy.ProxyFee{Kind: groupbuy.ProxyFeeKindPercent, Percent: d("3")}
	ceil := groupbuy.RoundingConfig{Method: groupbuy.RoundingMethodCeil}
	for _, c := range []struct {
		fee      groupbuy.ProxyFee
		twd      int64
		rounding groupbuy.RoundingConfig
		want     int64
	}{
		{percent, 2720, ceil, 82}, // 81.6
		{percent, 2720, groupbuy.RoundingConfig{Method: groupbuy.RoundingMethodFloor}, 81},
		{percent, 2650, groupbuy.RoundingConfig{Method: groupbuy.RoundingMethodRound}, 80}, // 79.5
		{percent, 2720, groupbuy.RoundingConfig{Method: groupbuy.RoundingMethodCeil, Digit: 1}, 90},
		{percent, 0, ceil, 0},
		{groupbuy.ProxyFee{Kind: groupbuy.ProxyFeeKindPercent, Percent: d("0.01")}, 100, ceil, 1},
		{groupbuy.ProxyFee{Kind: groupbuy.ProxyFeeKindPercent, Percent: d("100")}, 2720, ceil, 2720},
		{groupbuy.ProxyFee{Kind: groupbuy.ProxyFeeKindFixed, Amount: 55}, 2720, groupbuy.RoundingConfig{Method: groupbuy.RoundingMethodCeil, Digit: 2}, 55},
		{groupbuy.ProxyFee{Kind: groupbuy.ProxyFeeKindNone}, 2720, ceil, 0},
		{groupbuy.ProxyFee{}, 2720, ceil, 0},
	} {
		assert.Equal(t, c.want, c.fee.On(c.twd, c.rounding), "%+v on %d, %+v", c.fee, c.twd, c.rounding)
	}

	// The product's own rounding shapes its price, not its fee.
	own := groupbuy.RoundingConfig{Method: groupbuy.RoundingMethodFloor, Digit: 2}
	price := d("1000")
	p := &groupbuy.Product{ProposedBy: "u", PriceOriginal: d("12650"), Rounding: &own,
		Specs: []*groupbuy.ProductSpec{{}, {PriceOriginal: &price}}}
	vip := d("0.21")
	p.Reprice(d("0.215"), &ceil, &vip, percent)
	assert.Equal(t, []int64{2700, 81}, []int64{p.Specs[0].PriceFinal, p.Specs[0].ProxyFeeFinal})
	assert.Equal(t, []int64{200, 6}, []int64{p.Specs[1].PriceFinal, p.Specs[1].ProxyFeeFinal})
	assert.Equal(t, []int64{2600, 78}, []int64{*p.Specs[0].VIPPriceFinal, *p.Specs[0].VIPProxyFeeFinal})

	// Without a rounding of its own the group buy's is floor to a dollar.
	p.Rounding = nil
	p.Reprice(d("0.215"), nil, nil, percent)
	assert.Equal(t, []int64{2719, 81}, []int64{p.Specs[0].PriceFinal, p.Specs[0].ProxyFeeFinal})
	assert.Nil(t, p.Specs[0].VIPProxyFeeFinal, "no VIP price, no VIP fee")

	// A listed product has none, and loses what it had.
	p.ProposedBy = ""
	p.Reprice(d("0.215"), &ceil, &vip, percent)
	for _, s := range p.Specs {
		assert.Zero(t, s.ProxyFeeFinal)
		assert.Nil(t, s.VIPProxyFeeFinal)
	}
}

// Whole-order: the conversion is rounded to TWD first, then the percent of
// that is rounded. ¥12,712 × 0.215 = 2,733.08 → 2,734; 3% = 82.02 → 83. One
// rounding over the unrounded 2,733.08 would give 81.99 → 82.
func TestRule_PX27_WholeOrderFeeRoundsTwice(t *testing.T) {
	d := decimal.RequireFromString
	p := groupbuy.Pricing{
		Mode:     groupbuy.PricingModeWholeOrder,
		Rate:     d("0.215"),
		Rounding: &groupbuy.RoundingConfig{Method: groupbuy.RoundingMethodCeil},
		Fee:      groupbuy.ProxyFee{Kind: groupbuy.ProxyFeeKindPercent, Percent: d("3")},
	}
	assert.Equal(t, int64(83), p.ProxyFee(groupbuy.OrderTotals{ProposedAtOriginal: d("12712"), ProposedQuantity: 1}))
}
