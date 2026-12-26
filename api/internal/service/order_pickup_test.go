package service_test

import (
	"context"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/hatsubosi/buygo/api/internal/domain/domainerr"
	"github.com/hatsubosi/buygo/api/internal/domain/groupbuy"
	"github.com/hatsubosi/buygo/api/internal/service"
	"github.com/hatsubosi/buygo/api/internal/testutil/fixtures"
)

const storeURL = "https://store.example/fill"

var (
	selfPickup = &service.PickupInput{Type: groupbuy.PickupTypeSelf}
	homePickup = &service.PickupInput{Type: groupbuy.PickupTypeHome, Address: "台北市", RecipientName: "王", RecipientPhone: "0912"}
	// storePickup has every field of the collect mode.
	storePickup = &service.PickupInput{Type: groupbuy.PickupTypeStore, StoreBrand: "7-11", StoreName: "信義店", RecipientName: "王", RecipientPhone: "0912"}
)

// pick calls UpdateMyPickup with a pickup choice.
func (sh *shop) pick(ctx context.Context, orderID string, p *service.PickupInput) (*service.OrderView, error) {
	return sh.svc.UpdateMyPickup(ctx, service.UpdateMyPickupInput{OrderID: orderID, Pickup: p})
}

func (sh *shop) mustPick(t *testing.T, ctx context.Context, orderID string, p *service.PickupInput) *service.OrderView {
	t.Helper()
	v, err := sh.pick(ctx, orderID, p)
	require.NoError(t, err)
	require.NotNil(t, v)
	return v
}

// setPickupOptions replaces the group buy's pickup options through the
// settings service, keeping every other setting of the shop.
func (sh *shop) setPickupOptions(t *testing.T, opts ...service.PickupOptionInput) {
	t.Helper()
	in := snackSettings("0.25", groupbuy.RoundingConfig{Method: groupbuy.RoundingMethodRound})
	in.Title = sh.gb.Title
	in.Payment = &service.PaymentSettingsInput{CashEnabled: true}
	in.PickupTiming = sh.gb.PickupTiming
	in.PickupOptions = opts
	_, _, err := sh.svc.UpdateGroupBuy(sh.orgCtx, sh.gb.ID, in)
	require.NoError(t, err)
}

// shopOptions are the options newShop gives its group buy, with overrides.
func shopOptions(self, home, store service.PickupOptionInput) []service.PickupOptionInput {
	self.Type, home.Type, store.Type = groupbuy.PickupTypeSelf, groupbuy.PickupTypeHome, groupbuy.PickupTypeStore
	if store.InfoMode == groupbuy.PickupInfoModeUnspecified {
		store.InfoMode = groupbuy.PickupInfoModeCollect
	}
	return []service.PickupOptionInput{self, home, store}
}

// myOrder reads the caller's order of the shop through GetMyGroupBuyOrder.
func (sh *shop) myOrder(t *testing.T, ctx context.Context) *service.OrderView {
	t.Helper()
	v, err := sh.svc.GetMyGroupBuyOrder(ctx, sh.gb.ID)
	require.NoError(t, err)
	require.NotNil(t, v)
	return v
}

// The four combinations: the pickup is chosen with the order or after
// it, in a store option that is filled in here or on the store's system.
func TestUpdateMyPickup_FourCombinations(t *testing.T) {
	cases := []struct {
		name     string
		timing   groupbuy.PickupTiming
		external bool
	}{
		{"at order, collect here", groupbuy.PickupTimingAtOrder, false},
		{"at order, external link", groupbuy.PickupTimingAtOrder, true},
		{"at arrival, collect here", groupbuy.PickupTimingAtArrival, false},
		{"at arrival, external link", groupbuy.PickupTimingAtArrival, true},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			opts := []shopOption{withPickupTiming(c.timing)}
			if c.external {
				opts = append(opts, withStoreLink(storeURL))
			}
			sh := newShop(t, opts...)
			_, ctx := sh.buyer(t)

			var o *service.OrderView
			if c.timing == groupbuy.PickupTimingAtOrder {
				o = sh.save(t, ctx, sh.order(want(sh.s, 1)))
			} else {
				o = sh.save(t, ctx, sh.change(want(sh.s, 1)))
				assert.Equal(t, groupbuy.PickupTypeUnspecified, o.Order.PickupType)
			}

			v, err := sh.svc.UpdateMyPickup(ctx, service.UpdateMyPickupInput{OrderID: o.Order.ID, Pickup: storePickup})
			require.NoError(t, err)
			assert.Equal(t, groupbuy.PickupTypeStore, v.Order.PickupType)
			assert.Equal(t, int64(60), v.Order.ShippingFee)
			assert.Equal(t, int64(25+60), v.Amounts.Summary.Payable)
			if c.external {
				assert.Empty(t, v.Order.StoreBrand)
				assert.Empty(t, v.Order.RecipientName)
				assert.Equal(t, storeURL, v.PickupExternalURL)
			} else {
				assert.Equal(t, "7-11", v.Order.StoreBrand)
				assert.Equal(t, "信義店", v.Order.StoreName)
				assert.Equal(t, "王", v.Order.RecipientName)
				assert.Equal(t, "0912", v.Order.RecipientPhone)
				assert.Empty(t, v.PickupExternalURL)
			}

			// The stored order reads back the same.
			got := sh.myOrder(t, ctx)
			assert.Equal(t, v.Order.StoreBrand, got.Order.StoreBrand)
			assert.Equal(t, v.Order.ShippingFee, got.Order.ShippingFee)
		})
	}
}

func TestRule_PK01_PickupMustBeOfferedAndFeeSnapshotted(t *testing.T) {
	sh := newShop(t)
	_, ctx := sh.buyer(t)
	o := sh.save(t, ctx, sh.order(want(sh.s, 1)))
	require.Zero(t, o.Order.ShippingFee)

	// A type the group buy does not offer is rejected, and nothing changes.
	sh.setPickupOptions(t, shopOptions(service.PickupOptionInput{}, service.PickupOptionInput{Fee: 80}, service.PickupOptionInput{Fee: 60})[:2]...)
	_, err := sh.pick(ctx, o.Order.ID, storePickup)
	assert.ErrorIs(t, err, domainerr.ErrInvalidArgument)
	_, err = sh.pick(ctx, o.Order.ID, &service.PickupInput{Type: groupbuy.PickupTypeUnspecified})
	assert.ErrorIs(t, err, domainerr.ErrInvalidArgument)
	assert.Equal(t, groupbuy.PickupTypeSelf, sh.myOrder(t, ctx).Order.PickupType)

	// The fee of the choice is recorded with it.
	v := sh.mustPick(t, ctx, o.Order.ID, homePickup)
	assert.Equal(t, int64(80), v.Order.ShippingFee)
	assert.Equal(t, int64(80), sh.myOrder(t, ctx).Order.ShippingFee)
	assert.Equal(t, int64(25+80), v.Amounts.Summary.Payable)
}

func TestRule_PK02_RequiredFieldsPerPickupType(t *testing.T) {
	sh := newShop(t)
	_, ctx := sh.buyer(t)
	o := sh.save(t, ctx, sh.order(want(sh.s, 1)))

	without := func(p service.PickupInput, clear func(*service.PickupInput)) *service.PickupInput {
		clear(&p)
		return &p
	}
	rejected := map[string]*service.PickupInput{
		"home without address":     without(*homePickup, func(p *service.PickupInput) { p.Address = "" }),
		"home without recipient":   without(*homePickup, func(p *service.PickupInput) { p.RecipientName = "" }),
		"home without phone":       without(*homePickup, func(p *service.PickupInput) { p.RecipientPhone = "" }),
		"home with blank address":  without(*homePickup, func(p *service.PickupInput) { p.Address = "  " }),
		"store without brand":      without(*storePickup, func(p *service.PickupInput) { p.StoreBrand = "" }),
		"store without store name": without(*storePickup, func(p *service.PickupInput) { p.StoreName = "" }),
		"store without recipient":  without(*storePickup, func(p *service.PickupInput) { p.RecipientName = "" }),
		"store without phone":      without(*storePickup, func(p *service.PickupInput) { p.RecipientPhone = "" }),
		"store with nothing":       {Type: groupbuy.PickupTypeStore},
		"home with nothing":        {Type: groupbuy.PickupTypeHome},
		"home with a too long address": without(*homePickup, func(p *service.PickupInput) {
			p.Address = repeat("址", groupbuy.MaxAddressRunes+1)
		}),
	}
	for name, p := range rejected {
		t.Run(name, func(t *testing.T) {
			_, err := sh.pick(ctx, o.Order.ID, p)
			assert.ErrorIs(t, err, domainerr.ErrInvalidArgument)
		})
	}
	assert.Equal(t, groupbuy.PickupTypeSelf, sh.myOrder(t, ctx).Order.PickupType, "a rejected choice leaves the order alone")

	// Self pickup needs no field; fields of other types are not kept.
	v := sh.mustPick(t, ctx, o.Order.ID, homePickup)
	assert.Equal(t, "台北市", v.Order.Address)
	v = sh.mustPick(t, ctx, o.Order.ID, &service.PickupInput{Type: groupbuy.PickupTypeSelf, Address: "ignored", RecipientName: "x"})
	assert.Empty(t, v.Order.Address)
	assert.Empty(t, v.Order.RecipientName)
	assert.Empty(t, v.Order.RecipientPhone)
	// Home delivery drops the store fields, store pickup drops the address.
	v = sh.mustPick(t, ctx, o.Order.ID, &service.PickupInput{Type: groupbuy.PickupTypeHome, Address: "台北市", RecipientName: "王", RecipientPhone: "0912", StoreBrand: "7"})
	assert.Empty(t, v.Order.StoreBrand)
	v = sh.mustPick(t, ctx, o.Order.ID, &service.PickupInput{Type: groupbuy.PickupTypeStore, StoreBrand: "7", StoreName: "店", RecipientName: "王", RecipientPhone: "0912", Address: "x"})
	assert.Empty(t, v.Order.Address)
}

func repeat(s string, n int) string {
	out := make([]byte, 0, len(s)*n)
	for range n {
		out = append(out, s...)
	}
	return string(out)
}

// A group buy that asks for the pickup after the goods arrive still takes
// it earlier, from UpdateMyPickup (PK-04); SaveMyOrder does not take it.
func TestRule_PK04_PickupDeferredUntilArrival(t *testing.T) {
	sh := newShop(t, withPickupTiming(groupbuy.PickupTimingAtArrival))
	_, ctx := sh.buyer(t)

	_, _, err := sh.svc.SaveMyOrder(ctx, sh.order(want(sh.s, 1)))
	assert.ErrorIs(t, err, domainerr.ErrInvalidArgument)
	_, hasReason := domainerr.ReasonOf(err)
	assert.False(t, hasReason)

	o := sh.save(t, ctx, sh.change(want(sh.s, 2)))
	require.Equal(t, groupbuy.PickupTypeUnspecified, o.Order.PickupType)
	require.Equal(t, int64(2*25), o.Amounts.Summary.Payable, "no fee before a pickup is chosen")
	for _, it := range sh.items(t, o.Order.ID) {
		require.Equal(t, "unordered", it.Status, "nothing has arrived")
	}

	v := sh.mustPick(t, ctx, o.Order.ID, homePickup)
	assert.Equal(t, groupbuy.PickupTypeHome, v.Order.PickupType)
	assert.Equal(t, int64(80), v.Order.ShippingFee)
	assert.Equal(t, int64(2*25+80), v.Amounts.Summary.Payable, "the fee is part of what is payable")
	assert.False(t, v.NeedsPickupChoice)

	// An order edit afterwards neither takes a pickup nor loses the choice.
	in := sh.change(want(sh.s, 3))
	in.Pickup = selfPickup
	_, _, err = sh.svc.SaveMyOrder(ctx, in)
	assert.ErrorIs(t, err, domainerr.ErrInvalidArgument)
	got := sh.myOrder(t, ctx)
	assert.Equal(t, groupbuy.PickupTypeHome, got.Order.PickupType)
	assert.Equal(t, int64(2*25+80), got.Amounts.Summary.Payable)
}

func TestRule_PK05_ExternalLinkModeFlow(t *testing.T) {
	t.Run("recipient fields are dropped", func(t *testing.T) {
		sh := newShop(t, withStoreLink(storeURL))
		_, ctx := sh.buyer(t)
		o := sh.save(t, ctx, sh.order(want(sh.s, 1)))

		v := sh.mustPick(t, ctx, o.Order.ID, storePickup)
		assert.Equal(t, groupbuy.PickupTypeStore, v.Order.PickupType)
		got := sh.myOrder(t, ctx).Order
		assert.Empty(t, got.StoreBrand)
		assert.Empty(t, got.StoreName)
		assert.Empty(t, got.RecipientName)
		assert.Empty(t, got.RecipientPhone)
		assert.Empty(t, got.Address)

		// Sending none of them is fine too.
		v = sh.mustPick(t, ctx, o.Order.ID, &service.PickupInput{Type: groupbuy.PickupTypeStore})
		assert.Equal(t, groupbuy.PickupTypeStore, v.Order.PickupType)
	})

	t.Run("done needs a link", func(t *testing.T) {
		sh := newShop(t, withStoreLink(""))
		_, ctx := sh.buyer(t)
		o := sh.save(t, ctx, sh.order(want(sh.s, 1)))
		done := service.UpdateMyPickupInput{OrderID: o.Order.ID, ExternalDone: true}

		// Not a store pickup yet: nothing to report.
		_, err := sh.svc.UpdateMyPickup(ctx, done)
		assert.ErrorIs(t, err, domainerr.ErrFailedPrecondition)

		// A store pickup in external mode, but no link anywhere.
		sh.mustPick(t, ctx, o.Order.ID, storePickup)
		_, err = sh.svc.UpdateMyPickup(ctx, done)
		assert.ErrorIs(t, err, domainerr.ErrFailedPrecondition)
		assert.Nil(t, sh.myOrder(t, ctx).Order.PickupExternalDoneAt)

		// The order's own link makes it possible, and the time is stored.
		require.NoError(t, sh.db.Exec(`UPDATE orders SET pickup_external_url = 'https://own.example/x' WHERE id = ?`, o.Order.ID).Error)
		v, err := sh.svc.UpdateMyPickup(ctx, done)
		require.NoError(t, err)
		require.NotNil(t, v.Order.PickupExternalDoneAt)
		assert.True(t, v.Order.PickupExternalDoneAt.Equal(sh.clk.Now()))
		assert.Equal(t, "https://own.example/x", v.PickupExternalURL)
		got := sh.myOrder(t, ctx).Order
		require.NotNil(t, got.PickupExternalDoneAt)
		assert.True(t, got.PickupExternalDoneAt.Equal(sh.clk.Now()))
		assert.Equal(t, groupbuy.PickupTypeStore, got.PickupType, "reporting does not change the pickup")
	})

	t.Run("done with the group-wide link, and a pickup in the same call", func(t *testing.T) {
		sh := newShop(t, withStoreLink(storeURL), withPickupTiming(groupbuy.PickupTimingAtArrival))
		_, ctx := sh.buyer(t)
		o := sh.save(t, ctx, sh.change(want(sh.s, 1)))
		v, err := sh.svc.UpdateMyPickup(ctx, service.UpdateMyPickupInput{OrderID: o.Order.ID, Pickup: storePickup, ExternalDone: true})
		require.NoError(t, err)
		require.NotNil(t, v.Order.PickupExternalDoneAt)
		assert.Equal(t, int64(60), v.Order.ShippingFee)

		// Leaving the store option clears the report.
		v = sh.mustPick(t, ctx, o.Order.ID, homePickup)
		assert.Nil(t, v.Order.PickupExternalDoneAt)
	})

	t.Run("done does not apply to other pickups or to collect mode", func(t *testing.T) {
		sh := newShop(t)
		_, ctx := sh.buyer(t)
		o := sh.save(t, ctx, sh.order(want(sh.s, 1)))
		done := service.UpdateMyPickupInput{OrderID: o.Order.ID, ExternalDone: true}
		_, err := sh.svc.UpdateMyPickup(ctx, done)
		assert.ErrorIs(t, err, domainerr.ErrFailedPrecondition)
		sh.mustPick(t, ctx, o.Order.ID, storePickup)
		require.NoError(t, sh.db.Exec(`UPDATE orders SET pickup_external_url = 'https://own.example/x' WHERE id = ?`, o.Order.ID).Error)
		_, err = sh.svc.UpdateMyPickup(ctx, done)
		assert.ErrorIs(t, err, domainerr.ErrFailedPrecondition, "a link on the order does not turn collect mode into external mode")
	})

	t.Run("a request with nothing to do", func(t *testing.T) {
		sh := newShop(t)
		_, ctx := sh.buyer(t)
		o := sh.save(t, ctx, sh.order(want(sh.s, 1)))
		_, err := sh.svc.UpdateMyPickup(ctx, service.UpdateMyPickupInput{OrderID: o.Order.ID})
		assert.ErrorIs(t, err, domainerr.ErrInvalidArgument)
	})
}

// An order edit that leaves the store option drops the report that the
// store system was filled in, as UpdateMyPickup does.
func TestRule_PK05_SaveMyOrderLeavingStoreClearsExternalDone(t *testing.T) {
	sh := newShop(t, withStoreLink(storeURL))
	_, ctx := sh.buyer(t)
	in := sh.order(want(sh.s, 1))
	in.Pickup = storePickup
	o := sh.save(t, ctx, in)
	v, err := sh.svc.UpdateMyPickup(ctx, service.UpdateMyPickupInput{OrderID: o.Order.ID, ExternalDone: true})
	require.NoError(t, err)
	require.NotNil(t, v.Order.PickupExternalDoneAt)

	// Saved again with the store option: the report stays.
	in = sh.change(want(sh.s, 1))
	in.Pickup = storePickup
	v = sh.save(t, ctx, in)
	assert.NotNil(t, v.Order.PickupExternalDoneAt, "returned order, still store")
	assert.NotNil(t, sh.myOrder(t, ctx).Order.PickupExternalDoneAt, "stored row, still store")

	in = sh.change(want(sh.s, 1))
	in.Pickup = homePickup
	v = sh.save(t, ctx, in)
	require.Equal(t, groupbuy.PickupTypeHome, v.Order.PickupType)
	assert.Nil(t, v.Order.PickupExternalDoneAt, "returned order")
	assert.Nil(t, sh.myOrder(t, ctx).Order.PickupExternalDoneAt, "stored row")
}

// The member side of PK-06 (the manager side is tested with the manager RPCs): once an
// item is delivered the member cannot send a pickup, by either RPC.
func TestRule_PK06_PickupChangeWindow(t *testing.T) {
	t.Run("UpdateMyPickup", func(t *testing.T) {
		sh := newShop(t, withPickupTiming(groupbuy.PickupTimingAtArrival), withStoreLink(storeURL))
		_, ctx := sh.buyer(t)
		o := sh.save(t, ctx, sh.change(want(sh.s, 1)))

		// Before delivery, no pickup chosen yet or a choice made: both are open.
		sh.mustPick(t, ctx, o.Order.ID, homePickup)
		sh.mustPick(t, ctx, o.Order.ID, selfPickup)
		sh.mustPick(t, ctx, o.Order.ID, storePickup)

		sh.setItemStatus(t, o.Order.ID, sh.s.ID, "delivered")
		for _, p := range []*service.PickupInput{homePickup, selfPickup, storePickup} {
			_, err := sh.pick(ctx, o.Order.ID, p)
			assert.ErrorIs(t, err, domainerr.ErrFailedPrecondition)
			_, hasReason := domainerr.ReasonOf(err)
			assert.False(t, hasReason)
		}
		got := sh.myOrder(t, ctx).Order
		assert.Equal(t, groupbuy.PickupTypeStore, got.PickupType)

		// Reporting that the store system is filled in is not a pickup change.
		v, err := sh.svc.UpdateMyPickup(ctx, service.UpdateMyPickupInput{OrderID: o.Order.ID, ExternalDone: true})
		require.NoError(t, err)
		assert.NotNil(t, v.Order.PickupExternalDoneAt)
	})

	t.Run("archived group buy", func(t *testing.T) {
		sh := newShop(t, withPickupTiming(groupbuy.PickupTimingAtArrival), withStoreLink(storeURL))
		_, ctx := sh.buyer(t)
		o := sh.save(t, ctx, sh.change(want(sh.s, 1)))
		sh.mustPick(t, ctx, o.Order.ID, storePickup)
		sh.setStatus(t, "archived")
		_, err := sh.pick(ctx, o.Order.ID, homePickup)
		require.ErrorIs(t, err, domainerr.ErrFailedPrecondition)
		_, err = sh.svc.UpdateMyPickup(ctx, service.UpdateMyPickupInput{OrderID: o.Order.ID, ExternalDone: true})
		require.ErrorIs(t, err, domainerr.ErrFailedPrecondition)
		got := sh.myOrder(t, ctx).Order
		assert.Equal(t, groupbuy.PickupTypeStore, got.PickupType)
		assert.Nil(t, got.PickupExternalDoneAt)

		sh.setStatus(t, "closed")
		sh.mustPick(t, ctx, o.Order.ID, homePickup)
	})

	t.Run("UpdateMyPickup with no pickup chosen yet", func(t *testing.T) {
		sh := newShop(t, withPickupTiming(groupbuy.PickupTimingAtArrival))
		_, ctx := sh.buyer(t)
		o := sh.save(t, ctx, sh.change(want(sh.s, 1)))
		sh.setItemStatus(t, o.Order.ID, sh.s.ID, "delivered")
		_, err := sh.pick(ctx, o.Order.ID, homePickup)
		assert.ErrorIs(t, err, domainerr.ErrFailedPrecondition)
		assert.Equal(t, groupbuy.PickupTypeUnspecified, sh.myOrder(t, ctx).Order.PickupType)
	})

	t.Run("SaveMyOrder", func(t *testing.T) {
		sh := newShop(t)
		_, ctx := sh.buyer(t)
		o := sh.save(t, ctx, sh.order(want(sh.s, 1), want(sh.m, 1)))
		sh.setItemStatus(t, o.Order.ID, sh.s.ID, "delivered")

		in := sh.change(want(sh.s, 1), want(sh.m, 2))
		in.Pickup = homePickup
		_, _, err := sh.svc.SaveMyOrder(ctx, in)
		assert.ErrorIs(t, err, domainerr.ErrFailedPrecondition)
		_, hasReason := domainerr.ReasonOf(err)
		assert.False(t, hasReason)
		got := sh.myOrder(t, ctx)
		assert.Equal(t, groupbuy.PickupTypeSelf, got.Order.PickupType)
		assert.Equal(t, 2, len(sh.items(t, o.Order.ID)), "a rejected save writes nothing")

		// Without a pickup the save still works.
		v := sh.save(t, ctx, sh.change(want(sh.s, 1), want(sh.m, 2)))
		assert.Equal(t, groupbuy.PickupTypeSelf, v.Order.PickupType)
	})

	t.Run("SaveMyOrder with no pickup chosen yet", func(t *testing.T) {
		sh := newShop(t)
		_, ctx := sh.buyer(t)
		o := sh.save(t, ctx, sh.order(want(sh.s, 1)))
		require.NoError(t, sh.db.Exec(`UPDATE orders SET pickup_type = NULL, shipping_fee = 0 WHERE id = ?`, o.Order.ID).Error)
		sh.setItemStatus(t, o.Order.ID, sh.s.ID, "delivered")

		in := sh.change(want(sh.s, 1))
		in.Pickup = homePickup
		_, _, err := sh.svc.SaveMyOrder(ctx, in)
		assert.ErrorIs(t, err, domainerr.ErrFailedPrecondition)
		assert.Equal(t, groupbuy.PickupTypeUnspecified, sh.myOrder(t, ctx).Order.PickupType)
	})
}

// The fee recorded with the choice survives settings changes and order
// edits, and is taken again only when the type changes (D-3).
func TestRule_PK07_ShippingFeeSurvivesOrderEdits(t *testing.T) {
	sh := newShop(t)
	_, ctx := sh.buyer(t)
	in := sh.order(want(sh.s, 1))
	in.Pickup = homePickup
	o := sh.save(t, ctx, in)
	require.Equal(t, int64(80), o.Order.ShippingFee)

	// The organizer raises the fee: the member keeps what was recorded.
	sh.setPickupOptions(t, shopOptions(service.PickupOptionInput{}, service.PickupOptionInput{Fee: 120}, service.PickupOptionInput{Fee: 70})...)
	got := sh.myOrder(t, ctx)
	assert.Equal(t, int64(80), got.Order.ShippingFee)
	assert.Equal(t, int64(25+80), got.Amounts.Summary.Payable)

	// Editing the items without a pickup keeps the fee.
	v := sh.save(t, ctx, sh.change(want(sh.s, 2), want(sh.m, 1)))
	assert.Equal(t, int64(80), v.Order.ShippingFee)
	assert.Equal(t, int64(3*25+80), v.Amounts.Summary.Payable)
	assert.Equal(t, int64(80), sh.myOrder(t, ctx).Order.ShippingFee)

	// Sending the same type again only updates the recipient fields.
	again := *homePickup
	again.Address = "新北市"
	v = sh.mustPick(t, ctx, o.Order.ID, &again)
	assert.Equal(t, int64(80), v.Order.ShippingFee)
	assert.Equal(t, "新北市", v.Order.Address)

	// A different type records that option's current fee, and so does coming back.
	v = sh.mustPick(t, ctx, o.Order.ID, storePickup)
	assert.Equal(t, int64(70), v.Order.ShippingFee)
	v = sh.mustPick(t, ctx, o.Order.ID, homePickup)
	assert.Equal(t, int64(120), v.Order.ShippingFee)
	assert.Equal(t, int64(3*25+120), v.Amounts.Summary.Payable)
	v = sh.mustPick(t, ctx, o.Order.ID, selfPickup)
	assert.Zero(t, v.Order.ShippingFee)
}

// The note shown is the option's current one, read when the order is read.
func TestRule_PK08_PickupOptionNote(t *testing.T) {
	sh := newShop(t, withPickupTiming(groupbuy.PickupTimingAtArrival))
	_, ctx := sh.buyer(t)
	sh.setPickupOptions(t, shopOptions(service.PickupOptionInput{Note: "面交（限雙北）"}, service.PickupOptionInput{Fee: 80, Note: "週末出貨"}, service.PickupOptionInput{Fee: 60})...)

	// Before any choice the note is empty.
	o := sh.save(t, ctx, sh.change(want(sh.s, 1)))
	assert.Empty(t, o.PickupNote)
	assert.Empty(t, sh.myOrder(t, ctx).PickupNote)

	v := sh.mustPick(t, ctx, o.Order.ID, selfPickup)
	assert.Equal(t, "面交（限雙北）", v.PickupNote)
	assert.Equal(t, "面交（限雙北）", sh.myOrder(t, ctx).PickupNote)

	// The organizer edits the note: every read shows the new one.
	sh.setPickupOptions(t, shopOptions(service.PickupOptionInput{Note: "面交（限台北）"}, service.PickupOptionInput{Fee: 80, Note: "週末出貨"}, service.PickupOptionInput{Fee: 60})...)
	assert.Equal(t, "面交（限台北）", sh.myOrder(t, ctx).PickupNote)
	list, _, err := sh.svc.GetMyOrders(ctx, 0, 0)
	require.NoError(t, err)
	require.Len(t, list, 1)
	assert.Equal(t, "面交（限台北）", list[0].PickupNote)
	saved := sh.save(t, ctx, sh.change(want(sh.s, 2)))
	assert.Equal(t, "面交（限台北）", saved.PickupNote)

	// The note follows the chosen option, and an option without one gives none.
	assert.Equal(t, "週末出貨", sh.mustPick(t, ctx, o.Order.ID, homePickup).PickupNote)
	assert.Empty(t, sh.mustPick(t, ctx, o.Order.ID, storePickup).PickupNote)
}

func TestRule_AZ01_ForeignIdsRejected_UpdateMyPickup(t *testing.T) {
	sh := newShop(t, withStoreLink(storeURL))
	_, ctx := sh.buyer(t)
	o := sh.save(t, ctx, sh.order(want(sh.s, 1)))
	_, otherCtx := sh.buyer(t)

	_, err := sh.pick(otherCtx, o.Order.ID, homePickup)
	assert.ErrorIs(t, err, domainerr.ErrNotFound)
	sh.mustPick(t, ctx, o.Order.ID, storePickup)
	_, err = sh.svc.UpdateMyPickup(otherCtx, service.UpdateMyPickupInput{OrderID: o.Order.ID, ExternalDone: true})
	assert.ErrorIs(t, err, domainerr.ErrNotFound)
	assert.Equal(t, groupbuy.PickupTypeStore, sh.myOrder(t, ctx).Order.PickupType, "the owner's order is untouched")
	assert.Nil(t, sh.myOrder(t, ctx).Order.PickupExternalDoneAt)

	// An order that does not exist, and a caller who is not logged in.
	_, err = sh.pick(ctx, fixtures.ID("no-such-order"), homePickup)
	assert.ErrorIs(t, err, domainerr.ErrNotFound)
	_, err = sh.pick(context.Background(), o.Order.ID, homePickup)
	assert.ErrorIs(t, err, domainerr.ErrUnauthorized)
}
