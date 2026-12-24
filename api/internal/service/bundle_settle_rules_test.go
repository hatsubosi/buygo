package service_test

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/hatsubosi/buygo/api/internal/domain/groupbuy"
	"github.com/hatsubosi/buygo/api/internal/service"
)

// figureSettings sends newFigures' settings again, changed.
func figureSettings(change ...shopOption) service.GroupBuySettingsInput {
	return shopSettings(append([]shopOption{func(in *service.GroupBuySettingsInput) { in.ExchangeRate = figureRate }}, change...)...)
}

func (f *figures) settings(t *testing.T, change ...shopOption) {
	t.Helper()
	_, _, err := f.svc.UpdateGroupBuy(f.orgCtx, f.gb.ID, figureSettings(change...))
	require.NoError(t, err)
}

// A fallen line costs what the spec costs when it falls, to the member it
// falls to, and is dated the deadline (BD-29).
func TestRule_BD29_FallenPriceAndTime(t *testing.T) {
	for name, c := range map[string]struct {
		before, after func(t *testing.T, f *figures)
		fallen        []string
		payable       int64
	}{
		"a new rate": {
			after: func(t *testing.T, f *figures) {
				f.settings(t, func(in *service.GroupBuySettingsInput) { in.ExchangeRate = "0.3" })
			},
			fallen:  []string{"J 300×1", "K 300×1", "L 300×1"},
			payable: 440 + 900,
		},
		"a VIP, at the VIP rate of then": {
			before: func(t *testing.T, f *figures) { f.vipRate(t, "0.2"); f.addVip(t, f.owner) },
			after:  func(t *testing.T, f *figures) { f.vipRate(t, "0.21") },
			fallen: []string{"J 210×1", "K 210×1", "L 210×1"},
			// The two claimed stay at what they were claimed at.
			payable: 400 + 630,
		},
		"a VIP only since": {
			after:   func(t *testing.T, f *figures) { f.vipRate(t, "0.2"); f.addVip(t, f.owner) },
			fallen:  []string{"J 200×1", "K 200×1", "L 200×1"},
			payable: 440 + 600,
		},
	} {
		t.Run(name, func(t *testing.T) {
			var before func(*figures)
			if c.before != nil {
				before = func(f *figures) { c.before(t, f) }
			}
			f := newFigures(t, before)
			c.after(t, f)
			at := f.passDeadline(t)
			f.clk.Advance(time.Hour)
			require.Equal(t, 1, f.job(t))
			assert.Equal(t, c.fallen, f.fallen(t, f.id))
			assert.Equal(t, c.payable, f.owed(t).Payable)
			assert.Equal(t, 3, f.count2(t, `SELECT count(*) FROM order_items WHERE bundle_fallback AND ordered_at = ?`, at))
		})
	}

	// Never before the bundle existed, as with a clock that lagged.
	f := newFigures(t, nil)
	at := f.passDeadline(t)
	require.NoError(t, f.db.Exec(`UPDATE bundles SET created_at = ?`, at.Add(time.Second)).Error)
	f.clk.Advance(time.Hour)
	require.Equal(t, 1, f.job(t))
	assert.Equal(t, 3, f.count2(t, `SELECT count(*) FROM order_items WHERE bundle_fallback AND ordered_at = ?`, at.Add(time.Second)))

	// A group buy closed with no deadline passed dates them when it settles.
	f = newFigures(t, nil)
	require.NoError(t, f.db.Exec(`UPDATE group_buys SET status = 'closed' WHERE id = ?`, f.gb.ID).Error)
	f.setDeadline(t, -time.Hour)
	f.clk.Advance(time.Minute)
	require.Equal(t, 1, f.job(t))
	assert.Equal(t, 3, f.count2(t, `SELECT count(*) FROM order_items WHERE bundle_fallback AND ordered_at = ?`, f.clk.Now()))
}

// A price raised after the boxes were opened takes the owner over the order
// limit: the pieces fall to them all the same (BD-30).
func TestRule_BD30_SettleNeverRefused(t *testing.T) {
	f := newFigures(t, nil)
	for range 4 {
		f.open(t)
	}
	f.settings(t, func(in *service.GroupBuySettingsInput) { in.ExchangeRate = "80000" })
	f.passDeadline(t)
	require.Equal(t, 5, f.job(t))
	assert.EqualValues(t, 5*440+15*80_000_000, f.owed(t).Payable)
	assert.Empty(t, f.wrongPieces(t))
}

// Until the job has run nothing is written and the owner is told what will
// fall; afterwards the three amounts are the same, rounding and all (BD-31).
func TestRule_BD31_GapShowsWhatWillFall(t *testing.T) {
	f := newFigures(t, nil)
	f.passDeadline(t)
	before := f.snapshotAll(t)
	assert.Equal(t, amounts{440, 440, 660, 1100}, f.owed(t))
	mine, err := f.svc.GetMyGroupBuyOrder(f.ownerC, f.gb.ID)
	require.NoError(t, err)
	require.Len(t, mine.Bundles, 1)
	assert.Equal(t, []any{false, 3, int64(660)}, []any{mine.Bundles[0].Settled, mine.Bundles[0].Unclaimed, mine.BundlesFallTotal})
	assert.Equal(t, before, f.snapshotAll(t), "reading writes nothing")
}

func TestRule_BD31_AmountsAddUpInBothPricingModes(t *testing.T) {
	for name, c := range map[string]struct {
		mode groupbuy.PricingMode
		want amounts
	}{
		// Per item, ¥1,000 at 0.2155 rounded up is 216 a piece and the ¥40
		// snack 9. The whole order rounds ¥80, ¥2,080 and ¥5,080 once each:
		// 18, 449 and 1,095.
		"per item":    {groupbuy.PricingModePerItem, amounts{450, 432, 648, 1080}},
		"whole order": {groupbuy.PricingModeWholeOrder, amounts{449, 431, 646, 1077}},
	} {
		t.Run(name, func(t *testing.T) {
			sh := newShop(t, withPricing(c.mode), withRate("0.2155", groupbuy.RoundingConfig{Method: groupbuy.RoundingMethodCeil}))
			f := figuresIn(t, sh, figureBox(), func(f *figures) {
				require.NoError(t, (&boxShop{shop: f.shop}).member(f.ownerC, want(f.snack, 2)))
			})
			before := f.owed(t)
			assert.Equal(t, c.want, before)
			assert.Equal(t, before.Total, before.Claimed+before.Fall)
			f.passDeadline(t)
			require.Equal(t, 1, f.job(t))
			after := f.owed(t)
			assert.Equal(t, []int64{before.Claimed, before.Fall, before.Total}, []int64{after.Claimed, after.Fall, after.Total})
			assert.Equal(t, before.Payable+before.Fall, after.Payable)
		})
	}
}

// Re-pricing replaces the prices of claimed and fallen lines alike, and
// needs no bundle settled first (BD-42).
func TestRule_BD42_RepriceCoversBundles(t *testing.T) {
	f := newFigures(t, nil)
	open := f.open(t)
	at := f.setDeadline(t, time.Hour)
	f.clk.Set(at)
	require.Equal(t, 2, f.job(t))
	// The second box stands as if the job had not reached it.
	require.NoError(t, f.db.Exec(`DELETE FROM order_items WHERE bundle_id = ? AND bundle_fallback`, open).Error)
	require.NoError(t, f.db.Exec(`UPDATE bundles SET settled_at = NULL WHERE id = ?`, open).Error)
	f.settings(t, func(in *service.GroupBuySettingsInput) { in.ExchangeRate, in.Deadline = "0.3", &at })
	_, err := f.svc.RepriceOrders(f.orgCtx, f.gb.ID, false)
	require.NoError(t, err)
	assert.Equal(t, []string{"J 300×1", "K 300×1", "L 300×1"}, f.fallen(t, f.id))
	assert.Empty(t, f.fallen(t, open), "re-pricing settles nothing")
	assert.Zero(t, f.count2(t, `SELECT count(*) FROM order_items WHERE bundle_id IS NOT NULL AND unit_price <> 300`))
	assert.EqualValues(t, 1500+600, f.owed(t).Payable)
}

func TestRule_BD50_SuspendedOwnerIsSettled(t *testing.T) {
	f := newFigures(t, nil)
	require.NoError(t, f.db.Exec(`UPDATE users SET suspended_at = now() WHERE id = ?`, f.owner).Error)
	f.passDeadline(t)
	require.Equal(t, 1, f.job(t))
	assert.Len(t, f.fallen(t, f.id), 3)
}

// More claimed than a bundle holds cannot happen; if it does, nothing is
// written rather than nothing falling (A-23 step 5).
func TestBundleSettleRefusesOverClaimed(t *testing.T) {
	f := newFigures(t, nil)
	require.NoError(t, f.db.Exec(`UPDATE order_items SET quantity = 2 WHERE bundle_id = ? AND spec_id = ?`, f.id, f.s[0].ID).Error)
	f.passDeadline(t)
	before := f.snapshotAll(t)
	n, err := f.svc.SettleDue(context.Background())
	require.Error(t, err)
	assert.Zero(t, n)
	assert.Equal(t, before, f.snapshotAll(t))
}

// A failed bundle is neither settled nor given fallen lines, and does not
// stand in the way of the live one.
func TestBundleSettleSkipsFailed(t *testing.T) {
	f := newFigures(t, nil)
	failed := f.open(t)
	require.NoError(t, f.db.Exec(`UPDATE bundles SET failed_at = ? WHERE id = ?`, f.clk.Now(), failed).Error)
	require.NoError(t, f.db.Exec(`UPDATE order_items SET status = 'failed' WHERE bundle_id = ?`, failed).Error)
	f.passDeadline(t)
	require.Equal(t, 1, f.job(t))
	assert.Len(t, f.fallen(t, f.id), 3)
	assert.Empty(t, f.fallen(t, failed))
	assert.Equal(t, 1, f.count2(t, `SELECT count(*) FROM bundles WHERE id = ? AND settled_at IS NULL`, failed))
}

// However many lines fall, a settlement sends the same statements.
func TestBundleSettleStatementCountDoesNotGrowWithLines(t *testing.T) {
	settled := func(before string, fallen int) int64 {
		f := newFigures(t, nil)
		require.NoError(t, f.db.Exec(before, f.owner).Error)
		f.passDeadline(t)
		n := countStatements(t, f.db)
		from := n.Load()
		require.Equal(t, 1, f.job(t))
		ran := n.Load() - from
		require.Len(t, f.fallen(t, f.id), fallen)
		return ran
	}
	few := settled(`SELECT 1 WHERE ?::uuid IS NOT NULL`, 3)
	many := settled(`DELETE FROM order_items USING orders o WHERE o.id = order_id AND o.user_id <> ?`, 10)
	assert.Equal(t, few, many)
	assert.Positive(t, few)
}

// Settling gives the owner more of a piece than the per-person limit lets
// them claim, and is not refused (BD-30).
func TestRule_BD30_SettleNeverRefused_PerPersonLimit(t *testing.T) {
	sh := newBoxShop(t, func(in *service.ProductInput) { in.Specs[0].PerPersonLimit = intp(1) })
	owner, ctx := sh.buyer(t)
	id := sh.openBy(t, ctx, want(sh.a, 1))
	sh.passDeadline(t)

	require.Equal(t, 1, sh.job(t))
	assert.Equal(t, 2, sh.count(t, `SELECT sum(quantity) FROM order_items WHERE bundle_id = ? AND order_id = ? AND spec_id = ?`,
		id, sh.orderOfUser(t, owner.ID), sh.a.ID), "one claimed and one fallen, over the limit of 1")
	assert.Empty(t, sh.wrongPieces(t))
}
