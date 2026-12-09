package service_test

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/hatsubosi/buygo/api/internal/domain/domainerr"
	"github.com/hatsubosi/buygo/api/internal/domain/groupbuy"
	"github.com/hatsubosi/buygo/api/internal/domain/money"
	"github.com/hatsubosi/buygo/api/internal/service"
)

// Every amount a person enters, or a price converted from one, stays within
// ±money.MaxAmount, so sums over an order or a group buy cannot overflow
// int64 or the bigint aggregates of the order list.

func TestAmountLimit_Payments(t *testing.T) {
	sh := newShop(t)
	ctx, o := sh.ordered(t)

	_, err := sh.svc.AddMyPayment(ctx, o.ID, cash(money.MaxAmount+1))
	assert.ErrorIs(t, err, domainerr.ErrInvalidArgument)
	v := sh.addPayment(t, ctx, o.ID, cash(money.MaxAmount))
	require.Len(t, v.Order.Payments, 1)
	_, err = sh.svc.UpdateMyPayment(ctx, v.Order.Payments[0].ID, cash(money.MaxAmount+1))
	assert.ErrorIs(t, err, domainerr.ErrInvalidArgument)
	_, err = sh.svc.UpdateMyPayment(ctx, v.Order.Payments[0].ID, cash(money.MaxAmount-1))
	require.NoError(t, err)
	_, err = sh.svc.UpdateMyPayment(ctx, v.Order.Payments[0].ID, cash(money.MaxAmount))
	require.NoError(t, err)

	// A manager's refund is bounded the same way below zero.
	_, err = sh.svc.AddOrderPayment(sh.orgCtx, o.ID, cash(-money.MaxAmount-1))
	assert.ErrorIs(t, err, domainerr.ErrInvalidArgument)
	_, err = sh.svc.AddOrderPayment(sh.orgCtx, o.ID, cash(money.MaxAmount+1))
	assert.ErrorIs(t, err, domainerr.ErrInvalidArgument)
	v, err = sh.svc.AddOrderPayment(sh.orgCtx, o.ID, cash(-money.MaxAmount))
	require.NoError(t, err)
	v, err = sh.svc.AddOrderPayment(sh.orgCtx, o.ID, cash(money.MaxAmount))
	require.NoError(t, err)
	var amounts []int64
	for _, pay := range v.Order.Payments {
		amounts = append(amounts, pay.Amount)
	}
	assert.ElementsMatch(t, []int64{money.MaxAmount, -money.MaxAmount, money.MaxAmount}, amounts,
		"the rejected adds and updates wrote nothing")
}

func TestAmountLimit_Adjustments(t *testing.T) {
	sh := newShop(t)
	_, o := sh.ordered(t)

	for _, amount := range []int64{money.MaxAmount + 1, -money.MaxAmount - 1} {
		_, err := sh.svc.AddOrderAdjustment(sh.orgCtx, o.ID, "運費", amount)
		assert.ErrorIs(t, err, domainerr.ErrInvalidArgument, "amount %d", amount)
	}
	v := sh.addAdjustment(t, o.ID, "運費", money.MaxAmount)
	sh.addAdjustment(t, o.ID, "折扣", -money.MaxAmount)
	_, err := sh.svc.UpdateOrderAdjustment(sh.orgCtx, v.Order.Adjustments[0].ID, "運費", money.MaxAmount+1)
	assert.ErrorIs(t, err, domainerr.ErrInvalidArgument)
	_, err = sh.svc.UpdateOrderAdjustment(sh.orgCtx, v.Order.Adjustments[0].ID, "運費", -money.MaxAmount-1)
	assert.ErrorIs(t, err, domainerr.ErrInvalidArgument)
	v, err = sh.svc.UpdateOrderAdjustment(sh.orgCtx, v.Order.Adjustments[0].ID, "運費", -money.MaxAmount)
	require.NoError(t, err)
	require.Len(t, v.Order.Adjustments, 2, "the rejected adds wrote nothing")
	assert.ElementsMatch(t, []int64{-money.MaxAmount, -money.MaxAmount},
		[]int64{v.Order.Adjustments[0].Amount, v.Order.Adjustments[1].Amount})
}

func TestAmountLimit_PickupFee(t *testing.T) {
	sh := newShop(t)
	in := snackSettings("0.25", groupbuy.RoundingConfig{Method: groupbuy.RoundingMethodRound})
	in.Payment = &service.PaymentSettingsInput{CashEnabled: true}

	in.PickupOptions = []service.PickupOptionInput{{Type: groupbuy.PickupTypeHome, Fee: money.MaxAmount + 1}}
	_, err := sh.svc.CreateGroupBuy(sh.orgCtx, in)
	assert.ErrorIs(t, err, domainerr.ErrInvalidArgument)

	in.PickupOptions[0].Fee = money.MaxAmount
	_, err = sh.svc.CreateGroupBuy(sh.orgCtx, in)
	require.NoError(t, err)

	// The same on an update of the settings.
	created, err := sh.svc.CreateGroupBuy(sh.orgCtx, in)
	require.NoError(t, err)
	in.PickupOptions[0].Fee = money.MaxAmount + 1
	_, _, err = sh.svc.UpdateGroupBuy(sh.orgCtx, created.GroupBuy.ID, in)
	assert.ErrorIs(t, err, domainerr.ErrInvalidArgument)
	view, err := sh.svc.GetGroupBuy(sh.orgCtx, created.GroupBuy.ID)
	require.NoError(t, err)
	require.Len(t, view.GroupBuy.PickupOptions, 1)
	assert.Equal(t, money.MaxAmount, view.GroupBuy.PickupOptions[0].Fee, "the rejected update wrote nothing")
	in.PickupOptions[0].Fee = money.MaxAmount
	_, _, err = sh.svc.UpdateGroupBuy(sh.orgCtx, created.GroupBuy.ID, in)
	assert.NoError(t, err)
}

func TestAmountLimit_ConvertedPrice(t *testing.T) {
	sh := newShop(t)
	settings := snackSettings("0.25", groupbuy.RoundingConfig{Method: groupbuy.RoundingMethodRound})
	created, err := sh.svc.CreateGroupBuy(sh.orgCtx, settings)
	require.NoError(t, err)
	gbID := created.GroupBuy.ID

	// 4,000,000,000 x 0.25 is exactly the limit; 4 more goes over.
	top, err := sh.svc.AddProduct(sh.orgCtx, gbID, service.ProductInput{Name: "top", PriceOriginal: "4000000000"})
	require.NoError(t, err)
	assert.Equal(t, money.MaxAmount, top.PriceFinal)

	over := service.ProductInput{Name: "over", PriceOriginal: "4000000004"}
	_, err = sh.svc.AddProduct(sh.orgCtx, gbID, over)
	assert.ErrorIs(t, err, domainerr.ErrInvalidArgument)

	spec := service.ProductInput{Name: "spec", PriceOriginal: "100",
		Specs: []service.SpecInput{{Name: "a"}, {Name: "b", PriceOriginal: "4000000004"}}}
	_, err = sh.svc.AddProduct(sh.orgCtx, gbID, spec)
	assert.ErrorIs(t, err, domainerr.ErrInvalidArgument)

	res, err := sh.svc.BatchAddProducts(sh.orgCtx, gbID, []service.ProductInput{{Name: "fine", PriceOriginal: "1"}, over, spec}, false)
	require.NoError(t, err)
	assert.False(t, res.Written)
	require.Len(t, res.Errors, 2)
	assert.Equal(t, service.BatchItemError{ProductIndex: 1, SpecIndex: -1, Field: "price_original", Message: res.Errors[0].Message}, res.Errors[0])
	assert.Equal(t, service.BatchItemError{ProductIndex: 2, SpecIndex: 1, Field: "price_original", Message: res.Errors[1].Message}, res.Errors[1])

	_, err = sh.svc.UpdateProduct(sh.orgCtx, top.ID, service.ProductInput{Name: "top", PriceOriginal: "4000000004"}, nil)
	assert.ErrorIs(t, err, domainerr.ErrInvalidArgument)
	assert.Equal(t, map[string][]int64{"top": {money.MaxAmount, money.MaxAmount}}, storedPrices(t, sh, gbID),
		"nothing over the limit was added, and top kept its price")

	// Exactly the limit is accepted everywhere: an update, a spec's own
	// price, a written batch.
	top, err = sh.svc.UpdateProduct(sh.orgCtx, top.ID, service.ProductInput{Name: "top", PriceOriginal: "3999999999"}, nil)
	require.NoError(t, err)
	assert.Equal(t, money.MaxAmount, top.PriceFinal, "999,999,999.75 rounds to the limit")
	exact := service.ProductInput{Name: "exact", PriceOriginal: "100",
		Specs: []service.SpecInput{{Name: "a"}, {Name: "b", PriceOriginal: "4000000000"}}}
	res, err = sh.svc.BatchAddProducts(sh.orgCtx, gbID, []service.ProductInput{exact}, false)
	require.NoError(t, err)
	require.Empty(t, res.Errors)
	assert.True(t, res.Written)
	assert.Equal(t, money.MaxAmount, res.Products[0].Specs[1].PriceFinal)

	// A rate change that would push a stored price over is refused, and
	// nothing is repriced.
	before := storedPrices(t, sh, gbID)
	_, _, err = sh.svc.UpdateGroupBuy(sh.orgCtx, gbID, snackSettings("0.26", groupbuy.RoundingConfig{Method: groupbuy.RoundingMethodRound}))
	assert.ErrorIs(t, err, domainerr.ErrInvalidArgument)
	assert.Equal(t, before, storedPrices(t, sh, gbID), "not repriced")
	view, err := sh.svc.GetGroupBuy(sh.orgCtx, gbID)
	require.NoError(t, err)
	assert.Equal(t, "0.25", view.GroupBuy.ExchangeRate.String())

	// A rate change landing exactly on the limit is accepted:
	// 2,000,000,000 x 0.25 = 500,000,000, then x 0.5 = the limit.
	half, err := sh.svc.CreateGroupBuy(sh.orgCtx, settings)
	require.NoError(t, err)
	_, err = sh.svc.AddProduct(sh.orgCtx, half.GroupBuy.ID, service.ProductInput{Name: "half", PriceOriginal: "2000000000"})
	require.NoError(t, err)
	_, _, err = sh.svc.UpdateGroupBuy(sh.orgCtx, half.GroupBuy.ID, snackSettings("0.5", groupbuy.RoundingConfig{Method: groupbuy.RoundingMethodRound}))
	require.NoError(t, err)
	assert.Equal(t, map[string][]int64{"half": {money.MaxAmount, money.MaxAmount}}, storedPrices(t, sh, half.GroupBuy.ID))
}

// A rounding change alone can push a price over: 4,000,000,001.6 x 0.25 =
// 1,000,000,000.4 is the limit rounded down and one over rounded up.
func TestAmountLimit_RoundingChange(t *testing.T) {
	sh := newShop(t)
	floor := snackSettings("0.25", groupbuy.RoundingConfig{Method: groupbuy.RoundingMethodFloor})
	created, err := sh.svc.CreateGroupBuy(sh.orgCtx, floor)
	require.NoError(t, err)
	gbID := created.GroupBuy.ID
	p, err := sh.svc.AddProduct(sh.orgCtx, gbID, service.ProductInput{Name: "edge", PriceOriginal: "4000000001.6"})
	require.NoError(t, err)
	assert.Equal(t, money.MaxAmount, p.PriceFinal)

	_, _, err = sh.svc.UpdateGroupBuy(sh.orgCtx, gbID, snackSettings("0.25", groupbuy.RoundingConfig{Method: groupbuy.RoundingMethodCeil}))
	assert.ErrorIs(t, err, domainerr.ErrInvalidArgument)
	view, err := sh.svc.GetGroupBuy(sh.orgCtx, gbID)
	require.NoError(t, err)
	assert.Equal(t, groupbuy.RoundingMethodFloor, view.GroupBuy.Rounding.Method, "the rounding is not changed")
	assert.Equal(t, map[string][]int64{"edge": {money.MaxAmount, money.MaxAmount}}, storedPrices(t, sh, gbID), "not repriced")

	_, _, err = sh.svc.UpdateGroupBuy(sh.orgCtx, gbID, snackSettings("0.25", groupbuy.RoundingConfig{Method: groupbuy.RoundingMethodRound}))
	require.NoError(t, err, "1,000,000,000.4 rounds to the limit")
	assert.Equal(t, map[string][]int64{"edge": {money.MaxAmount, money.MaxAmount}}, storedPrices(t, sh, gbID))
}

// storedPrices reads each product's converted price followed by its specs'
// converted prices, as stored.
func storedPrices(t *testing.T, sh *shop, gbID string) map[string][]int64 {
	t.Helper()
	view, err := sh.svc.GetGroupBuy(sh.orgCtx, gbID)
	require.NoError(t, err)
	got := map[string][]int64{}
	for _, p := range view.GroupBuy.Products {
		prices := []int64{p.PriceFinal}
		for _, sp := range p.Specs {
			prices = append(prices, sp.PriceFinal)
		}
		got[p.Name] = prices
	}
	return got
}
