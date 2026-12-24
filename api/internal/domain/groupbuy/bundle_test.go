package groupbuy_test

import (
	"testing"

	"github.com/shopspring/decimal"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/hatsubosi/buygo/api/internal/domain/groupbuy"
)

// No constraint guarantees that every spec of a bundle product has a count
// per bundle, or an original price: a row without one adds nothing and does
// not stop the group buy from being read.
func TestBundleTotalsSkipASpecWithoutACount(t *testing.T) {
	two, price, vip := 2, decimal.NewFromInt(100), int64(20)
	p := &groupbuy.Product{BundleOpening: groupbuy.BundleOpeningMembers, Specs: []*groupbuy.ProductSpec{
		{PriceOriginal: &price, BundleQuantity: &two, PriceFinal: 25, VIPPriceFinal: &vip},
		{PriceOriginal: &price, PriceFinal: 25},
		{BundleQuantity: &two},
	}}
	assert.NotPanics(t, func() {
		assert.Equal(t, "200", groupbuy.PiecesTotal(p.Specs).String())
		total, _ := p.BundlePrice()
		assert.EqualValues(t, 50, total)
	})
}

// The most a bundle can add to its owner's goods is every piece of it they do
// not hold, at their price: held are the lines in this bundle that have not
// failed, claimed or fallen (BD-14, BD-53).
func TestRule_BD14_WorstOfBundleLeavesOutHeldPieces(t *testing.T) {
	one, two := 1, 2
	price, vip := decimal.NewFromInt(100), int64(80)
	spec := func(id string, per *int, final int64) *groupbuy.ProductSpec {
		return &groupbuy.ProductSpec{ID: id, PriceOriginal: &price, BundleQuantity: per, PriceFinal: final}
	}
	a := spec("a", &two, 100)
	a.VIPPriceFinal = &vip
	p := &groupbuy.Product{ID: "p", PriceOriginal: price, BundleOpening: groupbuy.BundleOpeningMembers,
		Specs: []*groupbuy.ProductSpec{a, spec("b", &one, 200), spec("c", &one, 300)}}
	gb := &groupbuy.GroupBuy{PricingMode: groupbuy.PricingModePerItem, Products: []*groupbuy.Product{p}}
	line := func(specID, bundle string, status groupbuy.OrderItemStatus, fallen bool) *groupbuy.OrderItem {
		unit := int64(1)
		return &groupbuy.OrderItem{ProductID: "p", SpecID: specID, BundleID: bundle, Quantity: 1,
			Status: status, BundleFallback: fallen, UnitPrice: &unit}
	}
	o := &groupbuy.Order{Items: []*groupbuy.OrderItem{
		line("a", "this", groupbuy.OrderItemStatusUnordered, false), // one of the two A
		line("b", "this", groupbuy.OrderItemStatusOrdered, true),    // B, fallen
		line("c", "this", groupbuy.OrderItemStatusFailed, false),    // failed: not held
		line("a", "another", groupbuy.OrderItemStatusUnordered, false),
	}}
	b := &groupbuy.Bundle{ID: "this"}

	worst, err := gb.WorstOfBundle(o, p, b)
	require.NoError(t, err)
	assert.EqualValues(t, 400, worst, "one A at 100 and C at 300")
	o.VIP = true
	worst, err = gb.WorstOfBundle(o, p, b)
	require.NoError(t, err)
	assert.EqualValues(t, 380, worst, "their own price")
	worst, err = gb.WorstOfBundle(&groupbuy.Order{}, p, b)
	require.NoError(t, err)
	assert.EqualValues(t, 700, worst, "holding none")
}
