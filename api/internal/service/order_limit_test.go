package service_test

import (
	"math"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/hatsubosi/buygo/api/internal/domain/groupbuy"
	"github.com/hatsubosi/buygo/api/internal/domain/money"
	"github.com/hatsubosi/buygo/api/internal/domain/user"
	"github.com/hatsubosi/buygo/api/internal/service"
)

// addProduct adds a product to the shop's group buy (at 0.25, rounded half
// up): original is the price in the source currency, so "4" costs 1 dollar
// and "4000000000" costs money.MaxAmount.
func (sh *shop) addProduct(t *testing.T, original string, specNames ...string) []*groupbuy.ProductSpec {
	t.Helper()
	in := service.ProductInput{Name: "p-" + original, PriceOriginal: original}
	for _, n := range specNames {
		in.Specs = append(in.Specs, service.SpecInput{Name: n})
	}
	p, err := sh.svc.AddProduct(sh.orgCtx, sh.gb.ID, in)
	require.NoError(t, err)
	return p.Specs
}

// adjustErr is the organizer's AdjustOrder for u, with a contact so that it
// creates the order when there is none; it returns the error only.
func (sh *shop) adjustErr(u *user.User, items ...service.DesiredQuantity) error {
	_, _, err := sh.adjust(sh.orgCtx, u, &lineContact, items...)
	return err
}

func (sh *shop) quantityOf(t *testing.T, orderID, specID string) int {
	t.Helper()
	var n int
	require.NoError(t, sh.db.Raw(`SELECT COALESCE(sum(quantity), 0) FROM order_items WHERE order_id = ? AND spec_id = ?`,
		orderID, specID).Scan(&n).Error)
	return n
}

// OR-20: one line of an order (one spec) holds at most 100,000 pieces,
// however the quantity is set.
func TestRule_OR20_LineQuantityBounded(t *testing.T) {
	sh := newShop(t)
	one := sh.addProduct(t, "4", "x")[0] // 1 dollar
	maxPrice := sh.addProduct(t, "4000000000", "a", "b", "c", "d", "e")
	require.EqualValues(t, money.MaxAmount, maxPrice[0].PriceFinal)

	t.Run("the boundary: 100,000 is accepted, 100,001 is refused", func(t *testing.T) {
		u, ctx := sh.buyer(t)
		v := sh.save(t, ctx, sh.order(want(one, groupbuy.MaxLineQuantity)))
		assert.EqualValues(t, 100_000, v.Amounts.Goods)

		_, _, err := sh.svc.SaveMyOrder(ctx, sh.change(want(one, groupbuy.MaxLineQuantity+1)))
		assert.ErrorIs(t, err, service.ErrInvalidArgument)
		assert.ErrorContains(t, err, "100,000")
		assert.Equal(t, 100_000, sh.quantityOf(t, v.Order.ID, one.ID), "the order is unchanged")

		err = sh.adjustErr(u, want(one, groupbuy.MaxLineQuantity+1))
		assert.ErrorIs(t, err, service.ErrInvalidArgument, "the manager's edit is bound too")
		assert.Equal(t, 100_000, sh.quantityOf(t, v.Order.ID, one.ID))
	})

	t.Run("the wanted total of the line counts, not what one save adds", func(t *testing.T) {
		_, ctx := sh.buyer(t)
		v := sh.save(t, ctx, sh.order(want(one, 60_000)))
		sh.clk.Advance(1)
		_, _, err := sh.svc.SaveMyOrder(ctx, sh.change(want(one, 120_000)))
		assert.ErrorIs(t, err, service.ErrInvalidArgument)
		assert.Equal(t, 60_000, sh.quantityOf(t, v.Order.ID, one.ID))
	})

	t.Run("a first save over the bound creates no order", func(t *testing.T) {
		before := sh.orderCount(t)
		u, ctx := sh.buyer(t)
		_, _, err := sh.svc.SaveMyOrder(ctx, sh.order(want(one, groupbuy.MaxLineQuantity+1)))
		assert.ErrorIs(t, err, service.ErrInvalidArgument)
		err = sh.adjustErr(u, want(one, groupbuy.MaxLineQuantity+1))
		assert.ErrorIs(t, err, service.ErrInvalidArgument)
		assert.Equal(t, before, sh.orderCount(t))
	})

	t.Run("five specs at the highest price, the highest quantity each", func(t *testing.T) {
		before := sh.orderCount(t)
		u, ctx := sh.buyer(t)
		var wants []service.DesiredQuantity
		for _, s := range maxPrice {
			wants = append(wants, want(s, math.MaxInt32))
		}
		_, _, err := sh.svc.SaveMyOrder(ctx, sh.order(wants...))
		assert.ErrorIs(t, err, service.ErrInvalidArgument)
		err = sh.adjustErr(u, wants...)
		assert.ErrorIs(t, err, service.ErrInvalidArgument)
		assert.Equal(t, before, sh.orderCount(t))
	})
}

// OR-21: the goods of one order are at most money.MaxAmount, in either
// pricing mode, after any save that adds to it.
func TestRule_OR21_OrderGoodsBounded(t *testing.T) {
	sh := newShop(t)
	big := sh.addProduct(t, "4000000000", "a", "b", "c", "d", "e") // 1,000,000,000 each
	one := sh.addProduct(t, "4", "x")[0]                           // 1
	tenK := sh.addProduct(t, "40000", "y")[0]                      // 10,000

	t.Run("exactly the limit is accepted, one more is refused", func(t *testing.T) {
		u, ctx := sh.buyer(t)
		v := sh.save(t, ctx, sh.order(want(big[0], 1)))
		assert.EqualValues(t, money.MaxAmount, v.Amounts.Goods)

		sh.clk.Advance(1)
		_, _, err := sh.svc.SaveMyOrder(ctx, sh.change(want(big[0], 1), want(one, 1)))
		assert.ErrorIs(t, err, service.ErrInvalidArgument)
		assert.ErrorContains(t, err, "1,000,000,000")
		assert.Equal(t, 0, sh.quantityOf(t, v.Order.ID, one.ID), "the order is unchanged")

		err = sh.adjustErr(u, want(big[0], 1), want(one, 1))
		assert.ErrorIs(t, err, service.ErrInvalidArgument, "the manager's edit is bound too")
		assert.Equal(t, 0, sh.quantityOf(t, v.Order.ID, one.ID))
	})

	t.Run("a line of 100,000 at the limit is accepted", func(t *testing.T) {
		_, ctx := sh.buyer(t)
		v := sh.save(t, ctx, sh.order(want(tenK, groupbuy.MaxLineQuantity)))
		assert.EqualValues(t, money.MaxAmount, v.Amounts.Goods, "100,000 × 10,000")
	})

	t.Run("five specs at the highest price are too much for one order", func(t *testing.T) {
		before := sh.orderCount(t)
		u, ctx := sh.buyer(t)
		var wants []service.DesiredQuantity
		for _, s := range big {
			wants = append(wants, want(s, 1))
		}
		_, _, err := sh.svc.SaveMyOrder(ctx, sh.order(wants...))
		assert.ErrorIs(t, err, service.ErrInvalidArgument)
		err = sh.adjustErr(u, wants...)
		assert.ErrorIs(t, err, service.ErrInvalidArgument)
		assert.Equal(t, before, sh.orderCount(t))
	})

	t.Run("a swap that ends under the limit is accepted", func(t *testing.T) {
		_, ctx := sh.buyer(t)
		sh.save(t, ctx, sh.order(want(big[1], 1)))
		sh.clk.Advance(1)
		v := sh.save(t, ctx, sh.change(want(big[1], 0), want(big[2], 1)))
		assert.EqualValues(t, money.MaxAmount, v.Amounts.Goods)
	})

	t.Run("an order already over the limit can still shrink", func(t *testing.T) {
		_, ctx := sh.buyer(t)
		v := sh.save(t, ctx, sh.order(want(tenK, groupbuy.MaxLineQuantity)))
		// A reprice or a hand edit left it over the limit.
		require.NoError(t, sh.db.Exec(`UPDATE order_items SET unit_price = 20000 WHERE order_id = ?`, v.Order.ID).Error)
		sh.clk.Advance(1)
		v = sh.save(t, ctx, sh.change(want(tenK, groupbuy.MaxLineQuantity-1)))
		assert.Equal(t, groupbuy.MaxLineQuantity-1, sh.quantityOf(t, v.Order.ID, tenK.ID))
	})

	t.Run("whole-order pricing bounds the converted total", func(t *testing.T) {
		w := newShopIn(t, sh.db, "whole", withPricing(groupbuy.PricingModeWholeOrder))
		wbig := w.addProduct(t, "4000000000", "a", "b")
		_, ctx := w.buyer(t)
		v := w.save(t, ctx, w.order(want(wbig[0], 1)))
		assert.EqualValues(t, money.MaxAmount, v.Amounts.Goods)

		w.clk.Advance(1)
		_, _, err := w.svc.SaveMyOrder(ctx, w.change(want(wbig[0], 1), want(wbig[1], 1)))
		assert.ErrorIs(t, err, service.ErrInvalidArgument)
		_, _, err = w.svc.SaveMyOrder(ctx, w.change(want(wbig[0], groupbuy.MaxLineQuantity)))
		assert.ErrorIs(t, err, service.ErrInvalidArgument)
		assert.Equal(t, 1, w.quantityOf(t, v.Order.ID, wbig[0].ID))
	})
}
