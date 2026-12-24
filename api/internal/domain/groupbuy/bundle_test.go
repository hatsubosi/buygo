package groupbuy_test

import (
	"testing"

	"github.com/shopspring/decimal"
	"github.com/stretchr/testify/assert"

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
