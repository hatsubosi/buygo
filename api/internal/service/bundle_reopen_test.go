package service_test

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"

	"github.com/hatsubosi/buygo/api/internal/domain/domainerr"
	"github.com/hatsubosi/buygo/api/internal/domain/groupbuy"
	"github.com/hatsubosi/buygo/api/internal/service"
	"github.com/hatsubosi/buygo/api/internal/testutil/pgtest"
)

// reopen opens the group buy again with a deadline a day ahead.
func (sh *shop) reopen(t *testing.T) {
	t.Helper()
	require.NoError(t, sh.reopening()())
}

func (sh *shop) reopening() func() error {
	return func() error {
		next := sh.clk.Now().Add(24 * time.Hour)
		_, err := sh.svc.UpdateGroupBuyStatus(sh.orgCtx, sh.gb.ID, groupbuy.GroupBuyStatusActive, &next, false)
		return err
	}
}

// The worked example: paid in full after settling, the owner is owed NT$660
// back once reopened; another claim and the next deadline leave NT$880 due.
func TestRule_BD34_ReopenTakesFallenBack(t *testing.T) {
	for name, c := range map[string]struct {
		setup                       func(t *testing.T) *figures
		settled, reopened, settled2 amounts
	}{
		"12 x NT$220": {
			setup:    func(t *testing.T) *figures { return newFigures(t, nil) },
			settled:  amounts{1100, 440, 660, 1100},
			reopened: amounts{440, 440, 660, 1100},
			settled2: amounts{880, 440, 440, 880},
		},
		"a VIP owner": {
			setup: func(t *testing.T) *figures {
				return newFigures(t, func(f *figures) { f.vipRate(t, "0.2"); f.addVip(t, f.owner) })
			},
			settled:  amounts{1000, 400, 600, 1000},
			reopened: amounts{400, 400, 600, 1000},
			settled2: amounts{800, 400, 400, 800},
		},
		"a product with its own rate": {
			setup: func(t *testing.T) *figures {
				box := figureBox()
				box.ExchangeRate = "0.25"
				return figuresIn(t, newShop(t), box, nil)
			},
			settled:  amounts{1250, 500, 750, 1250},
			reopened: amounts{500, 500, 750, 1250},
			settled2: amounts{1000, 500, 500, 1000},
		},
		"whole-order pricing": {
			setup:    func(t *testing.T) *figures { return newFigures(t, nil, withPricing(groupbuy.PricingModeWholeOrder)) },
			settled:  amounts{1100, 440, 660, 1100},
			reopened: amounts{440, 440, 660, 1100},
			settled2: amounts{880, 440, 440, 880},
		},
	} {
		t.Run(name, func(t *testing.T) {
			f := c.setup(t)
			cost := f.cost(t)
			f.passDeadline(t)
			require.Equal(t, 1, f.job(t))
			require.NoError(t, f.confirm(cost)())
			shares := f.shares(t)
			share := f.owed(t).Payable - c.settled.Payable
			assert.Positive(t, share)

			f.reopen(t)
			assert.Empty(t, f.fallen(t, f.id))
			assert.Empty(t, f.wrongPieces(t))
			assert.Equal(t, shares, f.shares(t), "a confirmed share stays (CO-04)")
			want := c.reopened
			want.Payable += share
			assert.Equal(t, want, f.owed(t))
			assert.Equal(t, 1, f.count2(t, `SELECT count(*) FROM bundles WHERE settled_at IS NULL`))
			assert.Equal(t, 1, f.count2(t, `SELECT count(*) FROM orders WHERE user_id = ? AND updated_at = ?`, f.owner, f.clk.Now()))
			assert.Zero(t, f.job(t))

			// It takes claims again; the next deadline leaves two to fall.
			require.NoError(t, (&boxShop{shop: f.shop}).member(f.otherC, claim(f.id, f.s[9], 1)))
			f.passDeadline(t)
			require.Equal(t, 1, f.job(t))
			want = c.settled2
			want.Payable += share
			assert.Equal(t, want, f.owed(t))
			assert.Len(t, f.fallen(t, f.id), 2)
			assert.Empty(t, f.wrongPieces(t))
		})
	}

	// Closed, archived and restored, nothing comes back; opened from there it
	// does.
	f := newFigures(t, nil)
	f.to(t, groupbuy.GroupBuyStatusEnded)
	before := f.snapshotAll(t)
	f.to(t, groupbuy.GroupBuyStatusArchived)
	f.to(t, groupbuy.GroupBuyStatusEnded)
	assert.Equal(t, before, f.snapshotAll(t))
	f.reopen(t)
	assert.Empty(t, f.fallen(t, f.id))

	// An owner who deleted themselves meanwhile keeps what fell: nothing goes
	// back onto a bundle of nobody's.
	f = newFigures(t, nil)
	f.to(t, groupbuy.GroupBuyStatusEnded)
	require.NoError(t, f.db.Exec(`UPDATE users SET deleted_at = ?, email = NULL, avatar_url = NULL, default_contact_platform = NULL,
		default_contact_handle = NULL, email_confirmed_at = NULL, unsubscribe_token = NULL,
		notify_activity = false, notify_deadline = false WHERE id = ?`, f.clk.Now(), f.owner).Error)
	f.reopen(t)
	assert.Len(t, f.fallen(t, f.id), 3)
}

// An ordered bundle keeps what fell, and a failed one is left as it is.
func TestRule_BD34_OrderedBundleStays(t *testing.T) {
	f := newFigures(t, nil)
	ordered, failed := f.open(t), f.open(t)
	f.to(t, groupbuy.GroupBuyStatusEnded)
	require.NoError(t, f.db.Exec(`UPDATE bundles SET ordered_at = ? WHERE id = ?`, f.clk.Now(), ordered).Error)
	require.NoError(t, f.db.Exec(`UPDATE order_items SET status = 'ordered' WHERE bundle_id = ?`, ordered).Error)
	require.NoError(t, f.db.Exec(`UPDATE bundles SET failed_at = ? WHERE id = ?`, f.clk.Now(), failed).Error)
	require.NoError(t, f.db.Exec(`UPDATE order_items SET status = 'failed' WHERE bundle_id = ?`, failed).Error)
	kept := func() []string {
		var out []string
		require.NoError(t, f.db.Raw(`SELECT i::text FROM order_items i WHERE bundle_id IN (@a, @b)
			UNION ALL SELECT b::text FROM bundles b WHERE id IN (@a, @b) ORDER BY 1`,
			map[string]any{"a": ordered, "b": failed}).Scan(&out).Error)
		return out
	}
	before := kept()
	f.reopen(t)
	assert.Equal(t, before, kept())
	assert.Empty(t, f.fallen(t, f.id))
}

// Settings saved by a process whose clock lags: the deadline it takes to be
// still ahead has been settled by another, and the later one it accepts
// reopens the group buy (BD-34). A deadline moved otherwise takes nothing
// back, and one moved into the past leaves the job to settle.
func TestRule_BD34_SettingsWithALaggingClock(t *testing.T) {
	f := newFigures(t, nil)
	now := f.clk.Now()
	deadline := func(at time.Time) func(*service.GroupBuySettingsInput) {
		return func(in *service.GroupBuySettingsInput) { in.Deadline = &at }
	}
	f.settings(t, deadline(now.Add(time.Hour)))
	late := f.lateService(now.Add(time.Hour))
	require.NoError(t, f.settling(late)())
	require.Len(t, f.fallen(t, f.id), 3)

	// The same deadline at another rate, saved where it has not passed yet:
	// what fell at that deadline stays, at its price.
	fell := []string{"J 220×1", "K 220×1", "L 220×1"}
	f.settings(t, func(in *service.GroupBuySettingsInput) {
		deadline(now.Add(time.Hour))(in)
		in.ExchangeRate = "0.3"
	})
	assert.Equal(t, fell, f.fallen(t, f.id))
	assert.EqualValues(t, 1100, f.owed(t).Payable)
	require.NoError(t, f.settling(late)())
	assert.Equal(t, fell, f.fallen(t, f.id))
	assert.EqualValues(t, 1100, f.owed(t).Payable)

	f.settings(t, deadline(now.Add(48*time.Hour)))
	assert.Empty(t, f.fallen(t, f.id))
	assert.Empty(t, f.wrongPieces(t))
	assert.Equal(t, amounts{440, 440, 660, 1100}, f.owed(t))

	f.settings(t, deadline(now.Add(72*time.Hour)))
	f.settings(t, deadline(now.Add(24*time.Hour)))
	assert.Empty(t, f.fallen(t, f.id))

	past := now.Add(-time.Minute)
	f.settings(t, deadline(past))
	assert.Empty(t, f.fallen(t, f.id), "saving settings settles nothing")
	require.Equal(t, 1, f.job(t))
	assert.Equal(t, 3, f.count2(t, `SELECT count(*) FROM order_items WHERE bundle_fallback AND ordered_at = ?`, now),
		"the deadline, but not before the bundle")

	// Once closed, settings cannot reopen it (GB-18), and what fell stays.
	_, _, err := f.svc.UpdateGroupBuy(f.orgCtx, f.gb.ID, figureSettings(deadline(now.Add(time.Hour))))
	require.ErrorIs(t, err, domainerr.ErrFailedPrecondition)
	assert.Len(t, f.fallen(t, f.id), 3)
}

// The worst case of an owner's order counts every bundle not yet ordered,
// settled or not: reopened, others may give all their claims back.
func TestRule_BD14_WorstCaseHoldsAcrossSettleAndReopen(t *testing.T) {
	sh, atLimit, one := capShop(t)
	owner, ctx := sh.buyer(t)
	_, friend := sh.buyer(t)
	id := sh.openBy(t, ctx, want(sh.a, 1))
	require.NoError(t, sh.member(friend, claim(id, sh.a, 5), claim(id, sh.b, 6)))
	sh.passDeadline(t)
	require.Equal(t, 1, sh.job(t))
	require.Empty(t, sh.fallen(t, id))

	// The friend holds the other eleven, and the owner's order still has
	// room for the whole box only.
	requireOverCap(t, sh.adjustErr(owner, append(atLimit, want(one, 1))...))
	require.NoError(t, sh.adjustErr(owner, atLimit...))

	sh.reopen(t)
	require.NoError(t, sh.member(friend, claim(id, sh.a, 0), claim(id, sh.b, 0)))
	sh.passDeadline(t)
	require.Equal(t, 1, sh.job(t))
	var total int64
	require.NoError(t, sh.db.Raw(`SELECT sum(oi.unit_price * oi.quantity) FROM order_items oi
		JOIN orders o ON o.id = oi.order_id WHERE o.user_id = ?`, owner.ID).Scan(&total).Error)
	assert.EqualValues(t, 1_000_000_000, total, "all of it fell, and it is at the limit, not over")
}

// P13: a claim against a reopening.
func TestBundleClaimAgainstReopen(t *testing.T) {
	setup := func(t *testing.T) (f *figures, change func() error) {
		f = newFigures(t, nil)
		pgtest.FailOnDeadlock(t, f.db)
		f.to(t, groupbuy.GroupBuyStatusEnded)
		return f, func() error { return (&boxShop{shop: f.shop}).member(f.otherC, claim(f.id, f.s[9], 1)) }
	}
	t.Run("the claim first", func(t *testing.T) {
		f, change := setup(t)
		// It holds the group buy row while it waits for nothing it may
		// write: it is refused before the reopening runs.
		err := change()
		requireReason(t, err, domainerr.ErrFailedPrecondition, domainerr.ReasonNotOpen)
		f.reopen(t)
		assert.Empty(t, f.fallen(t, f.id))
		assert.Empty(t, f.wrongPieces(t))
	})
	t.Run("the reopening first", func(t *testing.T) {
		f, change := setup(t)
		a, b := f.inTurn(t, "orders", f.orderOfUser(t, f.owner), f.reopening(), change)
		require.NoError(t, a)
		require.NoError(t, b)
		assert.Empty(t, f.fallen(t, f.id))
		assert.Empty(t, f.wrongPieces(t))
	})
	t.Run("racing", func(t *testing.T) {
		f, change := setup(t)
		for round := range raceRounds {
			errs := released(2, func(i int) error { return []func() error{change, f.reopening()}[i]() })
			require.NoError(t, errs[1], "round %d", round)
			if errs[0] != nil {
				requireReason(t, errs[0], domainerr.ErrFailedPrecondition, domainerr.ReasonNotOpen)
			}
			require.Empty(t, f.fallen(t, f.id), "round %d", round)
			require.Empty(t, f.wrongPieces(t), "round %d", round)
			if errs[0] == nil {
				require.NoError(t, (&boxShop{shop: f.shop}).member(f.otherC, claim(f.id, f.s[9], 0)))
			}
			f.to(t, groupbuy.GroupBuyStatusEnded)
		}
	})
}

// P14: the job against a reopening: nothing settled and nothing fallen is
// left, whichever comes first.
func TestBundleReopenAgainstSettle(t *testing.T) {
	// Past its deadline, one box settled and one not yet.
	setup := func(t *testing.T) (f *figures, reopen, job func() error) {
		f = newFigures(t, nil)
		pgtest.FailOnDeadlock(t, f.db)
		f.passDeadline(t)
		require.Equal(t, 1, f.job(t))
		require.NoError(t, f.db.Exec(`UPDATE group_buys SET deadline = NULL`).Error)
		f.open(t)
		at := f.setDeadline(t, time.Hour)
		f.clk.Set(at)
		return f, f.reopening(), f.settling(f.lateService(at))
	}
	open := func(t *testing.T, f *figures, errs ...error) {
		t.Helper()
		for _, err := range errs {
			require.NoError(t, err)
		}
		require.Zero(t, f.count2(t, `SELECT count(*) FROM bundles WHERE settled_at IS NOT NULL`))
		require.Zero(t, f.count2(t, `SELECT count(*) FROM order_items WHERE bundle_fallback`))
		require.Empty(t, f.wrongPieces(t))
	}
	t.Run("the job first", func(t *testing.T) {
		f, reopen, job := setup(t)
		a, b := f.inTurn(t, "orders", f.orderOfUser(t, f.owner), job, reopen)
		open(t, f, a, b)
	})
	t.Run("the reopening first", func(t *testing.T) {
		f, reopen, job := setup(t)
		a, b := f.inTurn(t, "orders", f.orderOfUser(t, f.owner), reopen, job)
		open(t, f, a, b)
	})
	t.Run("racing", func(t *testing.T) {
		f, reopen, job := setup(t)
		for range raceRounds {
			errs := released(2, func(i int) error { return []func() error{reopen, job}[i]() })
			open(t, f, errs...)
			// Back to closed by its deadline, one box settled again.
			require.NoError(t, f.db.Exec(`UPDATE group_buys SET deadline = ?`, f.clk.Now()).Error)
			require.NoError(t, f.settling(f.svc)())
			require.NoError(t, f.db.Exec(`UPDATE bundles SET settled_at = NULL WHERE number = 2`).Error)
			require.NoError(t, f.db.Exec(`DELETE FROM order_items WHERE bundle_fallback
				AND bundle_id IN (SELECT id FROM bundles WHERE number = 2)`).Error)
		}
	})
}

// A reopening waits for a box's specs before it deletes a line, and for the
// owner's order before it writes one (layers 3 and 4 before 5).
func TestBundleTakeBackLocks(t *testing.T) {
	for name, held := range map[string]func(t *testing.T, f *figures) (table, id string){
		"a spec of the box": func(_ *testing.T, f *figures) (string, string) { return "product_specs", f.s[11].ID },
		"the owner's order": func(t *testing.T, f *figures) (string, string) { return "orders", f.orderOfUser(t, f.owner) },
	} {
		t.Run(name, func(t *testing.T) {
			f := newFigures(t, nil)
			f.passDeadline(t)
			require.Equal(t, 1, f.job(t))
			table, id := held(t, f)
			var writing int
			err := f.behind(t, func(tx *gorm.DB) {
				require.NoError(t, tx.Exec(`SELECT id FROM `+table+` WHERE id = ? FOR NO KEY UPDATE`, id).Error)
			}, f.reopening(), func(*gorm.DB) {
				require.NoError(t, f.db.Raw(`SELECT count(*) FROM pg_locks WHERE relation = 'order_items'::regclass
					AND database = (SELECT oid FROM pg_database WHERE datname = current_database())
					AND mode = 'RowExclusiveLock'`).Scan(&writing).Error)
			})
			require.NoError(t, err)
			assert.Zero(t, writing, "no line written while waiting")
			assert.Empty(t, f.fallen(t, f.id))
		})
	}
}
