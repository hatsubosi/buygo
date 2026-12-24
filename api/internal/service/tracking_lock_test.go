package service_test

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/hatsubosi/buygo/api/internal/domain/domainerr"
	"github.com/hatsubosi/buygo/api/internal/domain/groupbuy"
	"github.com/hatsubosi/buygo/api/internal/testutil/pgtest"
)

// lockWaiters counts the backends of the test database waiting for a lock.
func (sh *shop) lockWaiters(t *testing.T) int {
	t.Helper()
	var n int
	require.NoError(t, sh.db.Raw(`SELECT count(*) FROM pg_stat_activity
		WHERE datname = current_database() AND wait_event_type = 'Lock'`).Scan(&n).Error)
	return n
}

// The cap is counted under the owner's row lock (TN-03), shown without a
// race: a transaction holds the owner and inserts the number that reaches
// the cap; the add has to wait for it, and then finds the cap reached.
func TestRule_TN03_CapCountedUnderOwnerLock(t *testing.T) {
	pgtest.FailOnDeadlock(t, pgtest.New(t))
	cases := []struct {
		name  string
		cap   int
		owner func(sh *shop, order string) groupbuy.TrackingTarget
		lock  string // locks the owner row
		raw   string // inserts a number of that owner
	}{
		{"overseas", groupbuy.MaxOverseasTrackingNumbers,
			func(sh *shop, _ string) groupbuy.TrackingTarget { return sh.overseasTN() },
			`SELECT id FROM group_buys WHERE id = @owner FOR UPDATE`,
			`INSERT INTO tracking_numbers (id, group_buy_id, number, created_by) VALUES (gen_random_uuid(), @owner, 'RAW', @by)`},
		{"domestic", groupbuy.MaxDomesticTrackingNumbers,
			func(_ *shop, order string) groupbuy.TrackingTarget { return domesticTN(order) },
			`SELECT id FROM orders WHERE id = @owner FOR UPDATE`,
			`INSERT INTO tracking_numbers (id, order_id, number, created_by) VALUES (gen_random_uuid(), @owner, 'RAW', @by)`},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			sh := newShop(t)
			_, order := sh.buyerOrder(t, want(sh.s, 1))
			target := c.owner(sh, order)
			for i := range c.cap - 1 {
				sh.addTN(t, target, "N-"+string(rune('a'+i)), "")
			}
			ownerID := target.GroupBuyID
			if target.OrderID != "" {
				ownerID = target.OrderID
			}

			tx := sh.db.Begin()
			require.NoError(t, tx.Error)
			defer tx.Rollback()
			args := map[string]any{"owner": ownerID, "by": sh.org.ID}
			require.NoError(t, tx.Exec(c.lock, args).Error)
			require.NoError(t, tx.Exec(c.raw, args).Error)

			done := make(chan error, 1)
			go func() {
				_, err := sh.svc.AddTrackingNumber(sh.orgCtx, target, "ONE TOO MANY", "")
				done <- err
			}()
			require.Eventually(t, func() bool { return sh.lockWaiters(t) > 0 }, 15*time.Second, 10*time.Millisecond,
				"the add waits for the owner's row lock")
			require.NoError(t, tx.Commit().Error)
			select {
			case err := <-done:
				assert.ErrorIs(t, err, domainerr.ErrFailedPrecondition)
			case <-time.After(10 * time.Second):
				t.Fatal("the add never returned")
			}
			assert.Equal(t, c.cap, sh.trackingCount(t, target))
		})
	}
}

// A tracking number goes with what owns it, whichever way that goes: the
// member empties the order (SaveMyOrder), cancels it, or the creator deletes
// a group buy that has only overseas numbers.
func TestTrackingNumbers_GoWithTheirOwner(t *testing.T) {
	rows := func(sh *shop) int {
		var n int
		require.NoError(t, sh.db.Raw(`SELECT count(*) FROM tracking_numbers`).Scan(&n).Error)
		return n
	}
	t.Run("the member empties the order", func(t *testing.T) {
		sh := newShop(t)
		_, ctx := sh.buyer(t)
		o := sh.save(t, ctx, sh.order(want(sh.s, 1))).Order.ID
		sh.addTN(t, domesticTN(o), "TW-1", "")
		sh.addTN(t, domesticTN(o), "TW-2", "")
		sh.addTN(t, sh.overseasTN(), "JP-1", "")
		_, cancelled, err := sh.svc.SaveMyOrder(ctx, sh.change(want(sh.s, 0)))
		require.NoError(t, err)
		require.True(t, cancelled, "the order is gone")
		assert.Equal(t, 1, rows(sh), "only the overseas number is left")
		assert.Zero(t, sh.orderCount(t))
	})
	t.Run("the member cancels the order", func(t *testing.T) {
		sh := newShop(t)
		_, ctx := sh.buyer(t)
		o := sh.save(t, ctx, sh.order(want(sh.s, 1))).Order.ID
		sh.addTN(t, domesticTN(o), "TW-1", "")
		require.NoError(t, sh.svc.CancelOrder(ctx, o))
		assert.Zero(t, rows(sh))
		assert.Zero(t, sh.orderCount(t))
	})
	t.Run("the creator deletes a group buy without orders", func(t *testing.T) {
		sh := newShop(t)
		sh.addTN(t, sh.overseasTN(), "JP-1", "")
		sh.addTN(t, sh.overseasTN(), "JP-2", "")
		require.NoError(t, sh.svc.DeleteGroupBuy(sh.orgCtx, sh.gb.ID))
		assert.Zero(t, rows(sh))
		var n int
		require.NoError(t, sh.db.Raw(`SELECT count(*) FROM group_buys WHERE id = ?`, sh.gb.ID).Scan(&n).Error)
		assert.Zero(t, n)
	})
}
