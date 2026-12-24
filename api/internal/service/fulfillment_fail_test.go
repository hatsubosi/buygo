package service_test

import (
	"context"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/hatsubosi/buygo/api/internal/domain/domainerr"
	"github.com/hatsubosi/buygo/api/internal/domain/groupbuy"
	"github.com/hatsubosi/buygo/api/internal/service"
	"github.com/hatsubosi/buygo/api/internal/testutil/fixtures"
	"github.com/hatsubosi/buygo/api/internal/testutil/pgtest"
)

func (sh *shop) failSpec(t *testing.T, from groupbuy.OrderItemStatus, lines ...service.SpecLine) []*groupbuy.Allocation {
	t.Helper()
	got, err := sh.svc.FailSpecItems(sh.orgCtx, sh.gb.ID, from, lines)
	require.NoError(t, err)
	return got
}

// itemID returns the ID of the order's only item of the spec in the status.
func (sh *shop) itemID(t *testing.T, orderID string, spec *groupbuy.ProductSpec, st groupbuy.OrderItemStatus) string {
	t.Helper()
	var ids []string
	require.NoError(t, sh.db.Raw(`SELECT id FROM order_items WHERE order_id = ? AND spec_id = ? AND status = ?`,
		orderID, spec.ID, string(st)).Scan(&ids).Error)
	require.Len(t, ids, 1)
	return ids[0]
}

func TestRule_IT08_FailBySpecTakesLatestFirst(t *testing.T) {
	sh := newShop(t)
	_, o1 := sh.buyerOrder(t, want(sh.s, 2))
	_, o2 := sh.buyerOrder(t, want(sh.s, 2))
	_, o3 := sh.buyerOrder(t, want(sh.s, 2))
	sh.advance(t, stUnordered, stOrdered, line(sh.s, 6))

	// Three of six: the latest order's 2, then 1 split off the middle one.
	preview, err := sh.svc.PreviewAdvance(sh.orgCtx, sh.advanceInput(stOrdered, stFailed, line(sh.s, 3)))
	require.NoError(t, err)
	got := sh.failSpec(t, stOrdered, line(sh.s, 3))
	assert.Equal(t, []moved{{OrderID: o3, Qty: 2}, {OrderID: o2, Qty: 1, Split: true, Left: 1}}, movedOf(got))
	assert.Equal(t, positive(preview), got, "the preview showed exactly this")

	assert.Equal(t, 3, sh.quantityIn(t, sh.s, stFailed))
	assert.Equal(t, 3, sh.quantityIn(t, sh.s, stOrdered))
	assert.Equal(t, []itemRow{sh.items(t, o1)[0]}, sh.items(t, o1), "the earliest order is untouched")
	assert.Equal(t, string(stOrdered), sh.items(t, o1)[0].Status)
	o2Items := sh.items(t, o2)
	require.Len(t, o2Items, 2)
	assert.True(t, o2Items[0].OrderedAt.Equal(o2Items[1].OrderedAt), "the failed part keeps the order time")
	assert.Equal(t, o2Items[0].UnitPrice, o2Items[1].UnitPrice, "and the unit price")

	// From any status but delivered and failed; never more than there is.
	_, err = sh.svc.FailSpecItems(sh.orgCtx, sh.gb.ID, stOrdered, []service.SpecLine{line(sh.s, 4)})
	requireReason(t, err, domainerr.ErrResourceExhausted, domainerr.ReasonQuantityExceeded)
	d, _ := domainerr.DetailOf(err)
	assert.Equal(t, 3, d.Remaining)
	for _, from := range []groupbuy.OrderItemStatus{stDelivered, stFailed, "", "bogus"} {
		_, err = sh.svc.FailSpecItems(sh.orgCtx, sh.gb.ID, from, []service.SpecLine{line(sh.s, 1)})
		assert.ErrorIs(t, err, domainerr.ErrInvalidArgument, "from %q", from)
	}
	_, err = sh.svc.FailSpecItems(sh.orgCtx, sh.gb.ID, stOrdered, []service.SpecLine{line(sh.s, 1), line(sh.s, 1)})
	assert.ErrorIs(t, err, domainerr.ErrInvalidArgument, "the same spec twice")
	assert.Equal(t, 3, sh.quantityIn(t, sh.s, stFailed), "rejected requests change nothing")
}

func TestRule_IT09_FailSingleItemOptionallyPartial(t *testing.T) {
	sh := newShop(t)
	_, o := sh.buyerOrder(t, want(sh.s, 3), want(sh.m, 2))
	sh.advance(t, stUnordered, stArrivedOS, line(sh.s, 3))
	sItem := sh.itemID(t, o, sh.s, stArrivedOS)
	mItem := sh.itemID(t, o, sh.m, stUnordered)

	// Part of an item: 1 of 3 is split off as failed.
	v, err := sh.svc.FailOrderItem(sh.orgCtx, sItem, intp(1))
	require.NoError(t, err)
	assert.Equal(t, o, v.Order.ID)
	assert.Equal(t, 1, sh.quantityIn(t, sh.s, stFailed))
	assert.Equal(t, 2, sh.quantityIn(t, sh.s, stArrivedOS))
	var failed, kept *groupbuy.OrderItem
	for _, it := range v.Order.Items {
		if it.SpecID != sh.s.ID {
			continue
		}
		if it.Status == stFailed {
			failed = it
		} else {
			kept = it
		}
	}
	require.NotNil(t, failed)
	require.NotNil(t, kept)
	assert.Equal(t, sItem, kept.ID, "the original item keeps the rest")
	assert.Equal(t, 1, failed.Quantity)
	assert.True(t, failed.OrderedAt.Equal(kept.OrderedAt))
	assert.Equal(t, kept.UnitPrice, failed.UnitPrice)

	// The whole item: no quantity, or exactly its quantity.
	_, err = sh.svc.FailOrderItem(sh.orgCtx, mItem, nil)
	require.NoError(t, err)
	assert.Equal(t, 2, sh.quantityIn(t, sh.m, stFailed))
	_, err = sh.svc.FailOrderItem(sh.orgCtx, sItem, intp(2))
	require.NoError(t, err)
	assert.Equal(t, 3, sh.quantityIn(t, sh.s, stFailed))
	assert.Zero(t, sh.quantityIn(t, sh.s, stArrivedOS))
	assert.Len(t, sh.items(t, o), 3, "a whole item changes status, it is not split")

	// A failed item cannot fail again; a delivered one cannot fail.
	_, err = sh.svc.FailOrderItem(sh.orgCtx, mItem, nil)
	assert.ErrorIs(t, err, domainerr.ErrFailedPrecondition)
	_, o2 := sh.buyerOrder(t, want(sh.s, 1))
	sh.advance(t, stUnordered, stDomestic, line(sh.s, 1))
	delivered := sh.itemID(t, o2, sh.s, stDomestic)
	require.NoError(t, sh.db.Exec(`UPDATE order_items SET status = 'delivered' WHERE id = ?`, delivered).Error)
	_, err = sh.svc.FailOrderItem(sh.orgCtx, delivered, nil)
	assert.ErrorIs(t, err, domainerr.ErrFailedPrecondition)

	// The quantity must be between 1 and the item's quantity.
	_, o3 := sh.buyerOrder(t, want(sh.m, 2))
	item := sh.itemID(t, o3, sh.m, stUnordered)
	for _, q := range []int{0, -1, 3} {
		_, err = sh.svc.FailOrderItem(sh.orgCtx, item, intp(q))
		assert.ErrorIs(t, err, domainerr.ErrInvalidArgument, "quantity %d", q)
	}
	assert.Equal(t, string(stUnordered), sh.items(t, o3)[0].Status)
	assert.Equal(t, 2, sh.items(t, o3)[0].Quantity)

	// An archived group buy does not change.
	require.NoError(t, sh.db.Exec(`UPDATE group_buys SET status = 'archived', archived_at = now() WHERE id = ?`, sh.gb.ID).Error)
	_, err = sh.svc.FailOrderItem(sh.orgCtx, item, nil)
	assert.ErrorIs(t, err, domainerr.ErrFailedPrecondition)
	_, err = sh.svc.FailSpecItems(sh.orgCtx, sh.gb.ID, stUnordered, []service.SpecLine{line(sh.m, 1)})
	assert.ErrorIs(t, err, domainerr.ErrFailedPrecondition)
	assert.Equal(t, string(stUnordered), sh.items(t, o3)[0].Status)
}

func TestRule_IT10_FailedItemsFreeCapacityAndAreTerminal(t *testing.T) {
	sh := newShop(t)
	// snack: at most 5 in all, 3 per person, 10 dollars each.
	_, ctx := sh.buyer(t)
	v := sh.save(t, ctx, sh.order(want(sh.snack, 3)))
	o := v.Order.ID
	other, otherCtx := sh.buyer(t)
	_ = other
	sh.save(t, otherCtx, sh.order(want(sh.snack, 2)))
	before, err := sh.svc.OrderAmounts(context.Background(), o)
	require.NoError(t, err)

	sh.advance(t, stUnordered, stOrdered, line(sh.snack, 5))
	failedView, err := sh.svc.FailOrderItem(sh.orgCtx, sh.itemID(t, o, sh.snack, stOrdered), intp(2))
	require.NoError(t, err)

	// Money: the failed 2 no longer count.
	after, err := sh.svc.OrderAmounts(context.Background(), o)
	require.NoError(t, err)
	assert.Equal(t, before.Goods-20, after.Goods)
	assert.Equal(t, after.Goods, failedView.Amounts.Goods, "the response shows the new amount")

	// Capacity: 2 are free again for anyone...
	_, third := sh.buyer(t)
	sh.save(t, third, sh.order(want(sh.snack, 2)))
	_, fourth := sh.buyer(t)
	_, _, err = sh.svc.SaveMyOrder(fourth, sh.order(want(sh.snack, 1)))
	requireReason(t, err, domainerr.ErrResourceExhausted, domainerr.ReasonQuantityExceeded)

	// ...and the per-person limit counts only the live 1, but the cap is full.
	require.NoError(t, sh.db.Exec(`UPDATE product_specs SET max_quantity = 10 WHERE id = ?`, sh.snack.ID).Error)
	sh.save(t, ctx, sh.change(want(sh.snack, 3)))
	_, _, err = sh.svc.SaveMyOrder(ctx, sh.change(want(sh.snack, 4)))
	requireReason(t, err, domainerr.ErrResourceExhausted, domainerr.ReasonPerPersonLimit)

	// Terminal: nothing moves a failed item anywhere.
	failedItem := sh.itemID(t, o, sh.snack, stFailed)
	_, err = sh.svc.FailOrderItem(sh.orgCtx, failedItem, nil)
	assert.ErrorIs(t, err, domainerr.ErrFailedPrecondition)
	for _, to := range []groupbuy.OrderItemStatus{stUnordered, stOrdered, stDomestic} {
		_, err = sh.svc.AdvanceStatus(sh.orgCtx, sh.advanceInput(stFailed, to, line(sh.snack, 1)))
		assert.ErrorIs(t, err, domainerr.ErrInvalidArgument, "failed → %s", to)
	}
	assert.Equal(t, 2, sh.quantityIn(t, sh.snack, stFailed))
}

func TestRule_IT15_AdvanceAndFailConcurrentlyNoDeadlock(t *testing.T) {
	pgtest.FailOnDeadlock(t, pgtest.New(t))
	sh := newShop(t)
	for range 6 {
		sh.buyerOrder(t, want(sh.s, 1), want(sh.m, 1))
	}
	sh.advance(t, stUnordered, stOrdered, line(sh.s, 6), line(sh.m, 6))

	// Three advances and three failures, each one unit of both specs, the
	// failures listing the specs the other way round. Together they ask for
	// exactly what there is, so every one must succeed.
	const n = 6
	errs := make([]error, n)
	start := make(chan struct{})
	var wg sync.WaitGroup
	for i := range n {
		wg.Add(1)
		go func() {
			defer wg.Done()
			<-start
			if i%2 == 0 {
				_, errs[i] = sh.svc.AdvanceStatus(sh.orgCtx, sh.advanceInput(stOrdered, stArrivedOS, line(sh.s, 1), line(sh.m, 1)))
			} else {
				_, errs[i] = sh.svc.FailSpecItems(sh.orgCtx, sh.gb.ID, stOrdered, []service.SpecLine{line(sh.m, 1), line(sh.s, 1)})
			}
		}()
	}
	close(start)
	wg.Wait()

	for i, err := range errs {
		assert.NoError(t, err, "call %d", i)
	}
	for _, spec := range []*groupbuy.ProductSpec{sh.s, sh.m} {
		assert.Equal(t, 3, sh.quantityIn(t, spec, stArrivedOS))
		assert.Equal(t, 3, sh.quantityIn(t, spec, stFailed))
		assert.Zero(t, sh.quantityIn(t, spec, stOrdered))
	}
	assert.Len(t, sh.allItems(t), 12, "every item moved whole")
}

func TestRule_AZ01_ForeignIdsRejected_Fail(t *testing.T) {
	sh := newShop(t)
	other := newShopIn(t, sh.db, "other")
	_, mine := sh.buyerOrder(t, want(sh.s, 1))
	victim, theirs := other.buyerOrder(t, want(other.s, 2))
	theirItem := other.itemID(t, theirs, other.s, stUnordered)
	otherBefore := other.allItems(t)

	// B's spec inside A's request: the whole request is NotFound.
	got, err := sh.svc.FailSpecItems(sh.orgCtx, sh.gb.ID, stUnordered, []service.SpecLine{line(sh.s, 1), line(other.s, 1)})
	require.ErrorIs(t, err, domainerr.ErrNotFound)
	assert.Empty(t, got)
	assert.NotContains(t, err.Error(), victim.DisplayName)
	// Naming B, which A's manager can see but does not run.
	_, err = sh.svc.FailSpecItems(sh.orgCtx, other.gb.ID, stUnordered, []service.SpecLine{line(other.s, 1)})
	assert.ErrorIs(t, err, domainerr.ErrPermissionDenied)
	// B's item: the permission is checked on B.
	_, err = sh.svc.FailOrderItem(sh.orgCtx, theirItem, nil)
	assert.ErrorIs(t, err, domainerr.ErrPermissionDenied)
	// The buyer of the order is no manager either.
	_, err = sh.svc.FailOrderItem(fixtures.AuthContext(victim), theirItem, nil)
	assert.ErrorIs(t, err, domainerr.ErrPermissionDenied)
	assert.Equal(t, otherBefore, other.allItems(t), "B is untouched")

	// B as a draft nobody else can see: NotFound.
	require.NoError(t, sh.db.Exec(`UPDATE group_buys SET status = 'draft' WHERE id = ?`, other.gb.ID).Error)
	_, err = sh.svc.FailOrderItem(sh.orgCtx, theirItem, nil)
	assert.ErrorIs(t, err, domainerr.ErrNotFound)
	_, err = sh.svc.FailSpecItems(sh.orgCtx, other.gb.ID, stUnordered, []service.SpecLine{line(other.s, 1)})
	assert.ErrorIs(t, err, domainerr.ErrNotFound)
	assert.Equal(t, otherBefore, other.allItems(t), "B is untouched")

	// IDs that do not exist.
	_, err = sh.svc.FailOrderItem(sh.orgCtx, fixtures.ID("no-such-item"), nil)
	assert.ErrorIs(t, err, domainerr.ErrNotFound)
	_, err = sh.svc.FailSpecItems(sh.orgCtx, fixtures.ID("no-such-gb"), stUnordered, []service.SpecLine{line(sh.s, 1)})
	assert.ErrorIs(t, err, domainerr.ErrNotFound)

	// Unauthenticated.
	_, err = sh.svc.FailOrderItem(context.Background(), sh.itemID(t, mine, sh.s, stUnordered), nil)
	assert.ErrorIs(t, err, domainerr.ErrUnauthorized)
	_, err = sh.svc.FailSpecItems(context.Background(), sh.gb.ID, stUnordered, []service.SpecLine{line(sh.s, 1)})
	assert.ErrorIs(t, err, domainerr.ErrUnauthorized)
}

// TestFailSpecItems_TiesTakeLargerIDFirst: latest first means ordered_at
// DESC, then item ID DESC (A-8 reverses A-7's whole order).
func TestFailSpecItems_TiesTakeLargerIDFirst(t *testing.T) {
	sh := newShop(t)
	_, a := sh.buyerOrder(t, want(sh.s, 1))
	_, b := sh.buyerOrder(t, want(sh.s, 1))
	require.NoError(t, sh.db.Exec(`UPDATE order_items SET ordered_at = (SELECT ordered_at FROM order_items WHERE order_id = ?)
		WHERE order_id = ?`, a, b).Error)
	var byID []string
	require.NoError(t, sh.db.Raw(`SELECT order_id FROM order_items WHERE order_id IN (?, ?) ORDER BY id DESC`, a, b).Scan(&byID).Error)

	got := sh.failSpec(t, stUnordered, line(sh.s, 1))
	assert.Equal(t, []moved{{OrderID: byID[0], Qty: 1}}, movedOf(got))
}

// TestSplitLocksOrdersBeforeItems: splitting an item inserts a row whose
// foreign key locks its order, so the orders must be locked before any item
// and in ID order (the lock order in algorithms.md). Another transaction
// takes its locks in that order, as ConfirmCostShare does with all orders;
// the two must queue, not deadlock.
func TestSplitLocksOrdersBeforeItems(t *testing.T) {
	pgtest.FailOnDeadlock(t, pgtest.New(t))
	// The spec with the lower ID is in the order with the higher ID, so going
	// through the specs reaches the orders backwards.
	setup := func(t *testing.T) (sh *shop, specs []*groupbuy.ProductSpec, orders []string) {
		sh = newShop(t)
		specs = []*groupbuy.ProductSpec{sh.s, sh.m}
		slices.SortFunc(specs, func(a, b *groupbuy.ProductSpec) int { return strings.Compare(a.ID, b.ID) })
		for range 2 {
			_, o := sh.buyerOrder(t, want(sh.s, 2), want(sh.m, 2))
			orders = append(orders, o)
		}
		slices.Sort(orders)
		for i, o := range orders {
			require.NoError(t, sh.db.Exec(`DELETE FROM order_items WHERE order_id = ? AND spec_id = ?`, o, specs[i].ID).Error)
		}
		return sh, specs, orders
	}
	// queues holds the first lock, starts call, waits until it is blocked, and
	// then takes the second lock.
	queues := func(t *testing.T, sh *shop, first, firstID, second, secondID string, call func() error) {
		t.Helper()
		tx := sh.db.Begin()
		require.NoError(t, tx.Error)
		defer tx.Rollback()
		require.NoError(t, tx.Exec(first, firstID).Error)
		done := make(chan error, 1)
		go func() { done <- call() }()
		require.Eventually(t, func() bool {
			var n int64
			err := sh.db.Raw(`SELECT count(*) FROM pg_stat_activity
				WHERE datname = current_database() AND wait_event_type = 'Lock'`).Scan(&n).Error
			return err == nil && n > 0
		}, 10*time.Second, 10*time.Millisecond, "the call never waited for the order")
		assert.NoError(t, tx.Exec(second, secondID).Error, "the other transaction")
		require.NoError(t, tx.Commit().Error)
		select {
		case err := <-done:
			assert.NoError(t, err, "the split")
		case <-time.After(10 * time.Second):
			t.Fatal("the split did not finish after the locks were released")
		}
	}
	const lockOrder = `SELECT id FROM orders WHERE id = ? FOR UPDATE`

	t.Run("AdvanceStatus", func(t *testing.T) {
		sh, specs, orders := setup(t)
		queues(t, sh, lockOrder, orders[0], lockOrder, orders[1], func() error {
			_, err := sh.svc.AdvanceStatus(sh.orgCtx, sh.advanceInput(stUnordered, stOrdered, line(specs[0], 1), line(specs[1], 1)))
			return err
		})
		assert.Equal(t, 1, sh.quantityIn(t, specs[0], stOrdered))
		assert.Equal(t, 1, sh.quantityIn(t, specs[1], stOrdered))
	})
	t.Run("FailSpecItems", func(t *testing.T) {
		sh, specs, orders := setup(t)
		queues(t, sh, lockOrder, orders[0], lockOrder, orders[1], func() error {
			_, err := sh.svc.FailSpecItems(sh.orgCtx, sh.gb.ID, stUnordered, []service.SpecLine{line(specs[0], 1), line(specs[1], 1)})
			return err
		})
		assert.Equal(t, 1, sh.quantityIn(t, specs[0], stFailed))
		assert.Equal(t, 1, sh.quantityIn(t, specs[1], stFailed))
	})
	t.Run("FailOrderItem", func(t *testing.T) {
		sh, specs, orders := setup(t)
		item := sh.itemID(t, orders[0], specs[1], stUnordered)
		one := 1
		queues(t, sh, lockOrder, orders[0], `SELECT id FROM order_items WHERE id = ? FOR UPDATE`, item, func() error {
			_, err := sh.svc.FailOrderItem(sh.orgCtx, item, &one)
			return err
		})
		assert.Equal(t, 1, sh.quantityIn(t, specs[1], stFailed))
	})
}
