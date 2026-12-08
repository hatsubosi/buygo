package groupbuy_test

import (
	"testing"

	"github.com/shopspring/decimal"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/hatsubosi/buygo/api/internal/domain/groupbuy"
	"github.com/hatsubosi/buygo/api/internal/domain/payment"
)

func dec(s string) decimal.Decimal { return decimal.RequireFromString(s) }

func price(n int64) *int64 { return &n }

var perItem = groupbuy.Pricing{
	Mode:     groupbuy.PricingModePerItem,
	Rate:     dec("0.25"),
	Rounding: &groupbuy.RoundingConfig{Method: groupbuy.RoundingMethodRound},
}

func TestRule_PY01_PayableFormula(t *testing.T) {
	totals := groupbuy.OrderTotals{
		ItemsAtUnitPrice: 1200,
		ShippingFee:      60,
		CostShares:       45,
		Adjustments:      -100,
		Confirmed:        1000,
		Pending:          205,
	}
	got := perItem.Amounts(totals)
	assert.Equal(t, int64(1200), got.Goods)
	assert.Equal(t, payment.Summary{
		Payable:    1200 + 60 + 45 - 100,
		Confirmed:  1000,
		Pending:    205,
		Difference: 205,
		Status:     payment.StatusPartial,
	}, got.Summary)

	// Positive adjustments add.
	totals.Adjustments = 30
	assert.Equal(t, int64(1200+60+45+30), perItem.Amounts(totals).Summary.Payable)
}

func TestRule_PY02_WholeOrderRoundsOnce(t *testing.T) {
	whole := groupbuy.Pricing{
		Mode:     groupbuy.PricingModeWholeOrder,
		Rate:     dec("0.25"),
		Rounding: &groupbuy.RoundingConfig{Method: groupbuy.RoundingMethodRound},
	}

	// Three units of 10 at 0.25: per unit 2.5 rounds to 3 (3 × 3 = 9), but
	// the whole order is 30 × 0.25 = 7.5, rounded once to 8.
	assert.Equal(t, int64(8), whole.Goods(groupbuy.OrderTotals{ItemsAtOriginal: dec("30")}))
	assert.Equal(t, int64(9), perItem.Goods(groupbuy.OrderTotals{ItemsAtUnitPrice: 3 * groupbuy.ConvertPrice(dec("10"), dec("0.25"), *perItem.Rounding)}))

	// Rounding to tens uses the group buy's method and digit:
	// (1458 + 2 × 100) × 0.26 = 431.08.
	tens := func(m groupbuy.RoundingMethod) groupbuy.Pricing {
		return groupbuy.Pricing{Mode: groupbuy.PricingModeWholeOrder, Rate: dec("0.26"),
			Rounding: &groupbuy.RoundingConfig{Method: m, Digit: 1}}
	}
	sub := groupbuy.OrderTotals{ItemsAtOriginal: dec("1658")}
	assert.Equal(t, int64(430), tens(groupbuy.RoundingMethodRound).Goods(sub))
	assert.Equal(t, int64(440), tens(groupbuy.RoundingMethodCeil).Goods(sub))
	assert.Equal(t, int64(430), tens(groupbuy.RoundingMethodFloor).Goods(sub))

	// The whole-order amount ignores unit prices, and the per-item amount
	// ignores original prices.
	both := groupbuy.OrderTotals{ItemsAtUnitPrice: 999, ItemsAtOriginal: dec("30")}
	assert.Equal(t, int64(8), whole.Goods(both))
	assert.Equal(t, int64(999), perItem.Goods(both))

	// No rounding set rounds down, like a product without overrides.
	noRounding := groupbuy.Pricing{Mode: groupbuy.PricingModeWholeOrder, Rate: dec("0.25")}
	assert.Equal(t, int64(7), noRounding.Goods(groupbuy.OrderTotals{ItemsAtOriginal: dec("30")}))

	// An empty order is 0.
	assert.Equal(t, int64(0), whole.Goods(groupbuy.OrderTotals{}))
}

func TestRule_PY13_PayableNeverNegative(t *testing.T) {
	got := perItem.Amounts(groupbuy.OrderTotals{ItemsAtUnitPrice: 100, ShippingFee: 60, Adjustments: -500})
	assert.Equal(t, int64(100), got.Goods)
	assert.Equal(t, payment.Summary{Status: payment.StatusPaid}, got.Summary)

	// Money already confirmed is then an overpayment to refund.
	got = perItem.Amounts(groupbuy.OrderTotals{ItemsAtUnitPrice: 100, Adjustments: -500, Confirmed: 100})
	assert.Equal(t, payment.Summary{Confirmed: 100, Difference: -100, Status: payment.StatusOverpaid}, got.Summary)

	// Exactly zero stays zero.
	got = perItem.Amounts(groupbuy.OrderTotals{ItemsAtUnitPrice: 100, Adjustments: -100})
	assert.Equal(t, int64(0), got.Summary.Payable)
}

// OrderTotals sums an order the way the list query does: non-failed items
// only, a spec's own original price before the product's, confirmed and
// pending payments apart.
func TestGroupBuy_OrderTotals(t *testing.T) {
	gb := &groupbuy.GroupBuy{Products: []*groupbuy.Product{
		{ID: "p1", PriceOriginal: dec("100"), Specs: []*groupbuy.ProductSpec{
			{ID: "p1-default", IsDefault: true},
		}},
		{ID: "p2", PriceOriginal: dec("200.5"), Specs: []*groupbuy.ProductSpec{
			{ID: "p2-red"},
			{ID: "p2-gold", PriceOriginal: func() *decimal.Decimal { d := dec("1458"); return &d }()},
		}},
	}}
	order := &groupbuy.Order{
		ShippingFee: 60,
		Items: []*groupbuy.OrderItem{
			{SpecID: "p1-default", Quantity: 2, UnitPrice: price(26), Status: groupbuy.OrderItemStatusOrdered},
			{SpecID: "p2-red", Quantity: 1, UnitPrice: price(53), Status: groupbuy.OrderItemStatusUnordered},
			{SpecID: "p2-gold", Quantity: 1, UnitPrice: price(380), Status: groupbuy.OrderItemStatusDelivered},
			{SpecID: "p2-gold", Quantity: 5, UnitPrice: price(380), Status: groupbuy.OrderItemStatusFailed},
			{SpecID: "p1-default", Quantity: 1, Status: groupbuy.OrderItemStatusArrivedDomestic}, // no unit price: whole-order item
		},
		Payments: []*payment.Record{
			{Amount: 300, Status: payment.RecordConfirmed},
			{Amount: -20, Status: payment.RecordConfirmed},
			{Amount: 100, Status: payment.RecordPending},
			{Amount: 50, Status: payment.RecordRejected},
		},
	}

	got, err := gb.OrderTotals(order)
	require.NoError(t, err)
	assert.Equal(t, int64(2*26+53+380), got.ItemsAtUnitPrice)
	assert.True(t, dec("1958.5").Equal(got.ItemsAtOriginal), "got %s", got.ItemsAtOriginal) // 200 + 200.5 + 1458 + 100
	assert.Equal(t, int64(60), got.ShippingFee)
	assert.Equal(t, int64(280), got.Confirmed)
	assert.Equal(t, int64(100), got.Pending)
	assert.Zero(t, got.CostShares)
	assert.Zero(t, got.Adjustments)

	// An item whose spec the group buy does not have is an error, not a
	// silent zero.
	order.Items = append(order.Items, &groupbuy.OrderItem{SpecID: "elsewhere", Quantity: 1})
	_, err = gb.OrderTotals(order)
	assert.Error(t, err)
}

func TestGroupBuy_Pricing(t *testing.T) {
	r := &groupbuy.RoundingConfig{Method: groupbuy.RoundingMethodCeil, Digit: 1}
	gb := &groupbuy.GroupBuy{PricingMode: groupbuy.PricingModeWholeOrder, ExchangeRate: dec("0.21"), Rounding: r}
	p := gb.Pricing()
	assert.Equal(t, groupbuy.PricingModeWholeOrder, p.Mode)
	assert.True(t, dec("0.21").Equal(p.Rate))
	assert.Equal(t, r, p.Rounding)
}
