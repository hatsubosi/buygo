package service_test

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"

	"github.com/hatsubosi/buygo/api/internal/domain/domainerr"
	"github.com/hatsubosi/buygo/api/internal/domain/groupbuy"
	"github.com/hatsubosi/buygo/api/internal/testutil/pgtest"
)

// cost records a shared cost of NT$160, by amount.
func (f *figures) cost(t *testing.T) string {
	t.Helper()
	c, err := f.svc.AddCost(f.orgCtx, f.gb.ID, groupbuy.CostInput{Kind: groupbuy.CostKindInternationalShipping,
		Name: "運費", Amount: "160", Currency: "TWD", Shared: true, SplitMethod: groupbuy.SplitByQuantity})
	require.NoError(t, err)
	return c.Cost.ID
}

// shares is every confirmed share as "owner|other amount".
func (f *figures) shares(t *testing.T) []string {
	t.Helper()
	out := []string{}
	require.NoError(t, f.db.Raw(`SELECT concat(CASE WHEN o.user_id = ? THEN 'owner' ELSE 'other' END, ' ', s.amount)
		FROM cost_shares s JOIN orders o ON o.id = s.order_id ORDER BY 1`, f.owner).Scan(&out).Error)
	return out
}

func (f *figures) confirm(cost string) func() error {
	return func() error { _, err := f.svc.ConfirmCostShare(f.orgCtx, cost); return err }
}

// Costs are not frozen while a box may still move pieces onto somebody
// (BD-35), open group buy or not; the preview is free.
func TestRule_BD35_NoCostShareBeforeSettle(t *testing.T) {
	f := newFigures(t, nil)
	f.open(t)
	cost := f.cost(t)
	err := f.confirm(cost)()
	require.ErrorIs(t, err, domainerr.ErrFailedPrecondition)
	assert.Contains(t, err.Error(), "還有 2 套沒有結算")
	assert.Empty(t, f.shares(t))
	_, err = f.svc.PreviewCostShare(f.orgCtx, cost)
	require.NoError(t, err)

	// A failed box does not stand in the way; nor does a settled one in an
	// open group buy.
	require.NoError(t, f.db.Exec(`UPDATE bundles SET failed_at = ? WHERE number = 2`, f.clk.Now()).Error)
	require.NoError(t, f.db.Exec(`DELETE FROM order_items WHERE bundle_id <> ?`, f.id).Error)
	require.ErrorIs(t, f.confirm(cost)(), domainerr.ErrFailedPrecondition)
	require.NoError(t, f.db.Exec(`UPDATE bundles SET settled_at = ? WHERE number = 1`, f.clk.Now()).Error)
	require.NoError(t, f.confirm(cost)())
}

// Past the deadline, with the job not yet run, a write that depends on who
// holds what settles first, in a transaction of its own, after it has found
// the caller may make it (BD-28).
func TestRule_BD28_LateWritersSettleFirst(t *testing.T) {
	f := newFigures(t, nil)
	cost := f.cost(t)
	f.passDeadline(t)
	before := f.snapshotAll(t)
	_, err := f.svc.ConfirmCostShare(f.ownerC, cost)
	require.ErrorIs(t, err, domainerr.ErrPermissionDenied)
	assert.Equal(t, before, f.snapshotAll(t), "somebody else settles nothing")

	require.NoError(t, f.confirm(cost)())
	assert.Len(t, f.fallen(t, f.id), 3)
	// Five lines of the owner's and seven of the other's, of twelve pieces.
	assert.Equal(t, []string{"other 93", "owner 67"}, f.shares(t))
	assert.Zero(t, f.job(t))

	// A box that turns up unsettled while the confirmation waits, in a group
	// buy that no longer takes claims, asks for another try.
	f = newFigures(t, nil)
	cost = f.cost(t)
	require.NoError(t, f.db.Exec(`UPDATE group_buys SET status = 'closed' WHERE id = ?`, f.gb.ID).Error)
	require.Equal(t, 1, f.job(t))
	err = f.behind(t, func(tx *gorm.DB) {
		require.NoError(t, tx.Exec(`SELECT id FROM orders WHERE id = ? FOR UPDATE`, f.orderOfUser(t, f.owner)).Error)
	}, f.confirm(cost), func(*gorm.DB) {
		require.NoError(t, f.db.Exec(`UPDATE bundles SET settled_at = NULL`).Error)
	})
	requireReason(t, err, domainerr.ErrAborted, domainerr.ReasonConflict)
	assert.Empty(t, f.shares(t))
}

// An order that appears after the orders were locked takes no part, which
// would lose its share of a box: the confirmation gives up instead.
func TestBundleCostShareConflictsOnAnUnlockedOrderWithPieces(t *testing.T) {
	f := newFigures(t, nil)
	cost := f.cost(t)
	require.NoError(t, f.db.Exec(`UPDATE group_buys SET status = 'closed' WHERE id = ?`, f.gb.ID).Error)
	require.Equal(t, 1, f.job(t))
	late, _ := f.buyer(t)
	err := f.behind(t, func(tx *gorm.DB) {
		require.NoError(t, tx.Exec(`SELECT id FROM orders WHERE id = ? FOR UPDATE`, f.orderOfUser(t, f.owner)).Error)
	}, f.confirm(cost), func(*gorm.DB) {
		require.NoError(t, f.db.Exec(`WITH o AS (INSERT INTO orders (id, group_buy_id, user_id, contact_platform, contact_handle, note,
				pickup_code, created_at, updated_at)
			SELECT gen_random_uuid(), group_buy_id, ?, contact_platform, contact_handle, note, reverse(pickup_code), created_at, updated_at
			FROM orders LIMIT 1 RETURNING id)
			UPDATE order_items SET order_id = o.id FROM o WHERE order_items.spec_id = ?`, late.ID, f.s[2].ID).Error)
	})
	requireReason(t, err, domainerr.ErrAborted, domainerr.ReasonConflict)
	assert.Empty(t, f.shares(t))
}

// P23: confirming the shares against the settlement.
func TestBundleCostShareAgainstSettle(t *testing.T) {
	setup := func(t *testing.T) (f *figures, at time.Time, confirm, job func() error) {
		f = newFigures(t, nil)
		pgtest.FailOnDeadlock(t, f.db)
		cost := f.cost(t)
		at = f.setDeadline(t, time.Hour)
		return f, at, f.confirm(cost), f.settling(f.lateService(at))
	}
	withFallen := []string{"other 93", "owner 67"}
	// Past the deadline the confirmation settles by itself, so it includes
	// what fell whichever comes first.
	for name, settleFirst := range map[string]bool{"past the deadline, the settlement first": true, "past the deadline, the shares first": false} {
		t.Run(name, func(t *testing.T) {
			f, at, confirm, job := setup(t)
			f.clk.Set(at)
			first, second := confirm, job
			if settleFirst {
				first, second = job, confirm
			}
			a, b := f.inTurn(t, "orders", f.orderOfUser(t, f.owner), first, second)
			require.NoError(t, a)
			require.NoError(t, b)
			assert.Equal(t, withFallen, f.shares(t))
			assert.Len(t, f.fallen(t, f.id), 3)
			assert.Empty(t, f.wrongPieces(t))
		})
	}
	// Begun before it, the confirmation is refused.
	t.Run("begun before the deadline, the shares first", func(t *testing.T) {
		f, _, confirm, job := setup(t)
		a, b := f.inTurn(t, "orders", f.orderOfUser(t, f.owner), confirm, job)
		require.ErrorIs(t, a, domainerr.ErrFailedPrecondition)
		require.NoError(t, b)
		assert.Empty(t, f.shares(t))
		assert.Len(t, f.fallen(t, f.id), 3)
		assert.Empty(t, f.wrongPieces(t))
	})
	t.Run("racing", func(t *testing.T) {
		f, at, confirm, job := setup(t)
		f.clk.Set(at)
		for round := range raceRounds {
			errs := released(2, func(i int) error { return []func() error{confirm, job}[i]() })
			require.Equal(t, []error{nil, nil}, errs, "round %d", round)
			require.Equal(t, withFallen, f.shares(t), "round %d", round)
			require.Len(t, f.fallen(t, f.id), 3, "round %d", round)
			require.Empty(t, f.wrongPieces(t), "round %d", round)
			f.unsettle(t)
			require.NoError(t, f.db.Exec(`DELETE FROM cost_shares`).Error)
			require.NoError(t, f.db.Exec(`UPDATE group_buy_costs SET share_confirmed_at = NULL`).Error)
		}
	})
}
