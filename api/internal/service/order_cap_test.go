package service_test

import (
	"context"
	"sync"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/hatsubosi/buygo/api/internal/domain/domainerr"
	"github.com/hatsubosi/buygo/api/internal/domain/groupbuy"
	"github.com/hatsubosi/buygo/api/internal/service"
	"github.com/hatsubosi/buygo/api/internal/testutil/pgtest"
)

// setCap gives spec a hard cap straight in SQL; the shop's shirt specs have none.
func (sh *shop) setCap(t *testing.T, spec *groupbuy.ProductSpec, n int) {
	t.Helper()
	require.NoError(t, sh.db.Exec(`UPDATE product_specs SET max_quantity = ? WHERE id = ?`, n, spec.ID).Error)
}

// liveQuantity is the spec's non-failed quantity over every order.
func (sh *shop) liveQuantity(t *testing.T, spec *groupbuy.ProductSpec) int {
	t.Helper()
	var n int
	require.NoError(t, sh.db.Raw(`SELECT COALESCE(sum(quantity), 0) FROM order_items WHERE spec_id = ? AND status <> 'failed'`, spec.ID).Scan(&n).Error)
	return n
}

// raceFirstSaves has n different buyers each ask for qty of spec at once
// (A-12: a shared start channel, one context and user per goroutine) and
// returns their errors.
func (sh *shop) raceFirstSaves(t *testing.T, spec *groupbuy.ProductSpec, n, qty int) []error {
	t.Helper()
	ctxs := make([]context.Context, n)
	for i := range ctxs {
		_, ctxs[i] = sh.buyer(t)
	}
	errs := make([]error, n)
	start := make(chan struct{})
	var wg sync.WaitGroup
	for i := range n {
		wg.Add(1)
		go func() {
			defer wg.Done()
			<-start
			_, _, errs[i] = sh.svc.SaveMyOrder(ctxs[i], sh.order(want(spec, qty)))
		}()
	}
	close(start)
	wg.Wait()
	return errs
}

// The cap is hard under concurrency (A-4): exactly as many saves succeed
// as fit, every other one is QUANTITY_EXCEEDED with what was left when it
// ran, and the database never holds more than the cap.
func TestRule_OR07_MaxQuantityIsHardCapUnderConcurrency(t *testing.T) {
	pgtest.FailOnDeadlock(t, pgtest.New(t))
	cases := []struct {
		name          string
		cap, qty      int
		wantOK        int
		wantRemaining int32
		wantLive      int
	}{
		{"cap 1, ten buyers want 1", 1, 1, 1, 0, 1},
		{"cap 3, ten buyers want 2", 3, 2, 1, 1, 2},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			sh := newShop(t)
			sh.setCap(t, sh.s, c.cap)

			errs := sh.raceFirstSaves(t, sh.s, 10, c.qty)

			ok := 0
			for i, err := range errs {
				if err == nil {
					ok++
					continue
				}
				requireReason(t, err, domainerr.ErrResourceExhausted, domainerr.ReasonQuantityExceeded)
				d, _ := domainerr.DetailOf(err)
				assert.Equal(t, sh.s.ID, d.SpecID, "save %d", i)
				assert.Equal(t, c.wantRemaining, int32(d.Remaining), "save %d", i)
			}
			assert.Equal(t, c.wantOK, ok)
			assert.Equal(t, c.wantLive, sh.liveQuantity(t, sh.s))
			assert.Equal(t, c.wantOK, sh.orderCount(t), "a rejected first save leaves no order")
		})
	}
}

// IT-10, the cap half: failed items do not hold capacity. Marking an item
// failed frees its units for anyone, and the cap counts only the rest.
// (Failure is terminal and frees per-person limit and money too; those
// halves are tested with the manager RPCs.)
func TestRule_IT10_FailedItemsFreeCapacityAndAreTerminal_MaxQuantity(t *testing.T) {
	sh := newShop(t)
	sh.setCap(t, sh.s, 2)

	_, first := sh.buyer(t)
	v := sh.save(t, first, sh.order(want(sh.s, 2)))
	_, second := sh.buyer(t)
	_, _, err := sh.svc.SaveMyOrder(second, sh.order(want(sh.s, 1)))
	requireReason(t, err, domainerr.ErrResourceExhausted, domainerr.ReasonQuantityExceeded)

	sh.setItemStatus(t, v.Order.ID, sh.s.ID, string(groupbuy.OrderItemStatusFailed))
	sh.save(t, second, sh.order(want(sh.s, 2)))
	assert.Equal(t, 2, sh.liveQuantity(t, sh.s))

	_, third := sh.buyer(t)
	_, _, err = sh.svc.SaveMyOrder(third, sh.order(want(sh.s, 1)))
	requireReason(t, err, domainerr.ErrResourceExhausted, domainerr.ReasonQuantityExceeded)
	d, _ := domainerr.DetailOf(err)
	assert.Zero(t, d.Remaining)

	// The first buyer's failed 2 are not theirs to take back (failure is
	// terminal): asking for 1 again is a new unit against the full cap.
	_, _, err = sh.svc.SaveMyOrder(first, sh.change(want(sh.s, 1)))
	requireReason(t, err, domainerr.ErrResourceExhausted, domainerr.ReasonQuantityExceeded)
	items := sh.items(t, v.Order.ID)
	require.Len(t, items, 1, "nothing added, nothing revived")
	assert.Equal(t, string(groupbuy.OrderItemStatusFailed), string(items[0].Status))
	assert.Equal(t, 2, items[0].Quantity)
}

// What used counts (A-4): every non-failed unit of the spec, whatever its
// status, the buyer's own included, so an increase is checked as
// used + delta. The per-person limit is checked before the cap (A-3).
func TestSaveMyOrder_CapCountsEveryLiveUnit(t *testing.T) {
	sh := newShop(t)
	sh.setCap(t, sh.s, 4)

	// Own units: 2 → 4 fits exactly, 4 → 5 does not.
	_, a := sh.buyer(t)
	va := sh.save(t, a, sh.order(want(sh.s, 2)))
	sh.save(t, a, sh.change(want(sh.s, 4)))
	_, _, err := sh.svc.SaveMyOrder(a, sh.change(want(sh.s, 5)))
	requireReason(t, err, domainerr.ErrResourceExhausted, domainerr.ReasonQuantityExceeded)
	d, _ := domainerr.DetailOf(err)
	assert.Zero(t, d.Remaining)

	// Units past unordered still hold capacity.
	for _, st := range []groupbuy.OrderItemStatus{groupbuy.OrderItemStatusOrdered, groupbuy.OrderItemStatusDelivered} {
		sh.setItemStatus(t, va.Order.ID, sh.s.ID, string(st))
		_, b := sh.buyer(t)
		_, _, err = sh.svc.SaveMyOrder(b, sh.order(want(sh.s, 1)))
		requireReason(t, err, domainerr.ErrResourceExhausted, domainerr.ReasonQuantityExceeded)
	}

	// Snack: at most 5, 3 per person. With 5 taken, asking for 4 breaks
	// both; the per-person limit is reported.
	_, c := sh.buyer(t)
	sh.save(t, c, sh.order(want(sh.snack, 3)))
	_, e := sh.buyer(t)
	sh.save(t, e, sh.order(want(sh.snack, 2)))
	_, f := sh.buyer(t)
	_, _, err = sh.svc.SaveMyOrder(f, sh.order(want(sh.snack, 4)))
	requireReason(t, err, domainerr.ErrResourceExhausted, domainerr.ReasonPerPersonLimit)
}

// Saves that lock two capped specs, listed in opposite orders, still
// serialize without deadlock (specs are locked by id, whatever the request
// order) and never pass either cap.
func TestRule_OR07_MaxQuantityIsHardCapUnderConcurrency_TwoSpecs(t *testing.T) {
	pgtest.FailOnDeadlock(t, pgtest.New(t))
	sh := newShop(t)
	sh.setCap(t, sh.s, 5)
	sh.setCap(t, sh.m, 5)
	const n = 20
	ctxs := make([]context.Context, n)
	for i := range ctxs {
		_, ctxs[i] = sh.buyer(t)
	}
	errs := make([]error, n)
	start := make(chan struct{})
	var wg sync.WaitGroup
	for i := range n {
		wg.Add(1)
		go func() {
			defer wg.Done()
			<-start
			items := []service.DesiredQuantity{want(sh.s, 1), want(sh.m, 1)}
			if i%2 == 1 {
				items[0], items[1] = items[1], items[0]
			}
			_, _, errs[i] = sh.svc.SaveMyOrder(ctxs[i], sh.order(items...))
		}()
	}
	close(start)
	wg.Wait()
	ok := 0
	for _, err := range errs {
		if err == nil {
			ok++
			continue
		}
		requireReason(t, err, domainerr.ErrResourceExhausted, domainerr.ReasonQuantityExceeded)
	}
	assert.Equal(t, 5, ok)
	assert.Equal(t, 5, sh.liveQuantity(t, sh.s))
	assert.Equal(t, 5, sh.liveQuantity(t, sh.m))
}
