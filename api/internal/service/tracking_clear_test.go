package service_test

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/hatsubosi/buygo/api/internal/domain/groupbuy"
	"github.com/hatsubosi/buygo/api/internal/testutil/pgtest"
)

const (
	domesticJSON = `SELECT COALESCE(jsonb_agg(to_jsonb(t) ORDER BY t.id), '[]')::text FROM tracking_numbers t
		WHERE t.order_id IN (SELECT id FROM orders WHERE group_buy_id = ?)`
	overseasJSON = `SELECT COALESCE(jsonb_agg(to_jsonb(t) ORDER BY t.id), '[]')::text FROM tracking_numbers t
		WHERE t.group_buy_id = ?`
)

// orderIDs are the shop's orders, by ID.
func (sh *shop) orderIDs(t *testing.T) []string {
	t.Helper()
	var ids []string
	require.NoError(t, sh.db.Raw(`SELECT id FROM orders WHERE group_buy_id = ? ORDER BY id`, sh.gb.ID).Scan(&ids).Error)
	return ids
}

func (sh *shop) domesticCount(t *testing.T) int {
	t.Helper()
	var n int
	require.NoError(t, sh.db.Raw(`SELECT count(*) FROM tracking_numbers WHERE order_id IN (SELECT id FROM orders WHERE group_buy_id = ?)`, sh.gb.ID).Scan(&n).Error)
	return n
}

// withTracking gives every order of the shop two domestic numbers and the
// group buy two overseas ones.
func (sh *shop) withTracking(t *testing.T) {
	t.Helper()
	for _, id := range sh.orderIDs(t) {
		sh.addTN(t, domesticTN(id), "TW-"+id[:8]+"-1", "黑貓")
		sh.addTN(t, domesticTN(id), "TW-"+id[:8]+"-2", "")
	}
	sh.addTN(t, sh.overseasTN(), "JP-1", "第 1 箱")
	sh.addTN(t, sh.overseasTN(), "JP-2", "")
}

func TestRule_TN07_DomesticClearedWithRecipientData(t *testing.T) {
	pgtest.FailOnDeadlock(t, pgtest.New(t))
	t.Run("a group buy with nothing else left to clear is still found", func(t *testing.T) {
		sh := newShop(t)
		sh.filled(t)
		sh.withTracking(t)
		require.NoError(t, sh.db.Exec(`UPDATE orders SET recipient_name = NULL, recipient_phone = NULL, address = NULL WHERE group_buy_id = ?`, sh.gb.ID).Error)
		require.NoError(t, sh.db.Exec(`UPDATE payments SET account_last5 = NULL WHERE order_id IN (SELECT id FROM orders WHERE group_buy_id = ?)`, sh.gb.ID).Error)
		require.Zero(t, sh.personalData(t))
		require.Equal(t, 6, sh.domesticCount(t))
		overseas := rowsJSON(t, sh.db, overseasJSON, sh.gb.ID)

		sh.to(t, groupbuy.GroupBuyStatusArchived)
		sh.clk.Advance(keepFor)
		assert.EqualValues(t, 1, sh.clear(t))
		assert.Zero(t, sh.domesticCount(t))
		assert.Equal(t, overseas, rowsJSON(t, sh.db, overseasJSON, sh.gb.ID))
	})

	t.Run("not a second early; then every order's domestic numbers go, once", func(t *testing.T) {
		sh := newShop(t)
		sh.filled(t)
		sh.withTracking(t)
		other := newShopIn(t, sh.db, "never-archived")
		other.filled(t)
		other.withTracking(t)
		other.to(t, groupbuy.GroupBuyStatusEnded)
		sh.to(t, groupbuy.GroupBuyStatusArchived)
		require.Equal(t, 6, sh.domesticCount(t))

		id := sh.gb.ID
		domestic, overseas := rowsJSON(t, sh.db, domesticJSON, id), rowsJSON(t, sh.db, overseasJSON, id)
		otherDomestic, otherOverseas := rowsJSON(t, sh.db, domesticJSON, other.gb.ID), rowsJSON(t, sh.db, overseasJSON, other.gb.ID)
		require.NotEqual(t, "[]", overseas)

		sh.clk.Advance(keepFor - time.Second)
		assert.Zero(t, sh.clear(t), "one second short of 90 days")
		assert.Equal(t, domestic, rowsJSON(t, sh.db, domesticJSON, id))

		sh.clk.Advance(time.Second)
		assert.EqualValues(t, 1, sh.clear(t), "90 days exactly")
		assert.Zero(t, sh.domesticCount(t))
		assert.Equal(t, "[]", rowsJSON(t, sh.db, domesticJSON, id))
		assert.Equal(t, overseas, rowsJSON(t, sh.db, overseasJSON, id), "overseas numbers are the organizer's own and stay")
		assert.Zero(t, sh.personalData(t))

		assert.Zero(t, sh.clear(t), "a second run finds nothing")
		sh.clk.Advance(10 * keepFor)
		assert.Zero(t, sh.clear(t))
		assert.Equal(t, otherDomestic, rowsJSON(t, sh.db, domesticJSON, other.gb.ID), "one that is not archived is left alone")
		assert.Equal(t, otherOverseas, rowsJSON(t, sh.db, overseasJSON, other.gb.ID))
	})

	t.Run("a number recorded after the clearing is cleared by the next run", func(t *testing.T) {
		sh := newShop(t)
		sh.filled(t)
		sh.withTracking(t)
		sh.to(t, groupbuy.GroupBuyStatusArchived)
		sh.clk.Advance(keepFor)
		require.EqualValues(t, 1, sh.clear(t))

		sh.addTN(t, domesticTN(sh.orderIDs(t)[0]), "LATE-1", "晚到")
		require.Equal(t, 1, sh.domesticCount(t))
		assert.EqualValues(t, 1, sh.clear(t))
		assert.Zero(t, sh.domesticCount(t))
		assert.Zero(t, sh.clear(t))
	})

	t.Run("restored before the run, nothing goes", func(t *testing.T) {
		sh := newShop(t)
		sh.filled(t)
		sh.withTracking(t)
		sh.to(t, groupbuy.GroupBuyStatusArchived)
		sh.clk.Advance(keepFor - time.Hour)
		sh.to(t, groupbuy.GroupBuyStatusEnded)
		domestic := rowsJSON(t, sh.db, domesticJSON, sh.gb.ID)
		sh.clk.Advance(keepFor)
		assert.Zero(t, sh.clear(t))
		assert.Equal(t, domestic, rowsJSON(t, sh.db, domesticJSON, sh.gb.ID))
	})

	t.Run("a number being recorded at the same moment is cleared, not left behind", func(t *testing.T) {
		sh := newShop(t)
		sh.filled(t)
		sh.to(t, groupbuy.GroupBuyStatusArchived)
		sh.clk.Advance(keepFor)
		orderID := sh.orderIDs(t)[0]

		// A domestic write holds the order row, as WriteTrackingNumber does.
		tx := sh.db.Begin()
		require.NoError(t, tx.Error)
		defer tx.Rollback()
		require.NoError(t, tx.Exec(`SELECT id FROM orders WHERE id = ? FOR UPDATE`, orderID).Error)
		done := make(chan error, 1)
		go func() {
			_, err := sh.svc.ClearArchivedPersonalData(context.Background(), sh.clk.Now())
			done <- err
		}()
		require.Eventually(t, func() bool {
			var waiting int
			return sh.db.Raw(`SELECT count(*) FROM pg_locks l JOIN pg_stat_activity a USING (pid)
				WHERE NOT l.granted AND a.datname = current_database()`).Scan(&waiting).Error == nil && waiting > 0
		}, 5*time.Second, 10*time.Millisecond, "the clearing waits for the order row")
		require.NoError(t, tx.Exec(`INSERT INTO tracking_numbers (id, order_id, number, note, created_by, created_at, updated_at)
			VALUES (gen_random_uuid(), ?, 'RACE-1', '', ?, now(), now())`, orderID, sh.org.ID).Error)
		require.NoError(t, tx.Commit().Error)
		require.NoError(t, <-done)
		assert.Zero(t, sh.domesticCount(t), "the number that landed before the clearing is cleared with it")
	})

	t.Run("deleting an account clears only that person's domestic numbers", func(t *testing.T) {
		e := newAccEnv(t)
		me, ctx := e.buyer(t)
		_, bystanderCtx := e.buyer(t)
		in := e.order(want(e.s, 2))
		myOrder := e.save(t, ctx, in).Order.ID
		otherOrder := e.save(t, bystanderCtx, in).Order.ID
		e.settle(t, ctx, myOrder)
		e.settle(t, bystanderCtx, otherOrder)
		e.addTN(t, domesticTN(myOrder), "ME-1", "我的")
		e.addTN(t, domesticTN(myOrder), "ME-2", "")
		e.addTN(t, domesticTN(otherOrder), "OTHER-1", "別人的")
		e.addTN(t, e.overseasTN(), "JP-1", "第 1 箱")
		otherDomestic := rowsJSON(t, e.db, `SELECT COALESCE(jsonb_agg(to_jsonb(t) ORDER BY t.id), '[]')::text FROM tracking_numbers t WHERE t.order_id = ?`, otherOrder)
		overseas := rowsJSON(t, e.db, overseasJSON, e.gb.ID)

		e.clk.Advance(60 * 24 * time.Hour)
		require.Empty(t, e.blockers(t, ctx))
		require.NoError(t, e.accounts.DeleteMe(ctx, me.DisplayName))

		assert.Zero(t, e.count(t, `SELECT count(*) FROM tracking_numbers WHERE order_id = ?`, myOrder))
		assert.Equal(t, otherDomestic, rowsJSON(t, e.db, `SELECT COALESCE(jsonb_agg(to_jsonb(t) ORDER BY t.id), '[]')::text FROM tracking_numbers t WHERE t.order_id = ?`, otherOrder),
			"another member's numbers in the same group buy stay")
		assert.Equal(t, overseas, rowsJSON(t, e.db, overseasJSON, e.gb.ID))
	})
}
