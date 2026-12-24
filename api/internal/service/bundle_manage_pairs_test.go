package service_test

import (
	"errors"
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

// The pairs of a manager's writes of bundles (design 6.11): each in both
// orders of arrival, forced by a lock the first one waits for while it holds
// what the second needs, and then racing for 50 rounds. No round may
// deadlock or break broken.

// broken is wrongPieces, and no fallen line on an order that is not the
// bundle's owner's. One piece may have two fallen lines there: moving part of
// a line to the owner adds one.
func (sh *shop) broken(t *testing.T) []string {
	t.Helper()
	out := sh.wrongPieces(t)
	var astray []string
	require.NoError(t, sh.db.Raw(`SELECT concat('fallen line of ', oi.spec_id, ' in ', b.id, ' on the order of ', o.user_id)
		FROM order_items oi JOIN orders o ON o.id = oi.order_id JOIN bundles b ON b.id = oi.bundle_id
		WHERE oi.bundle_fallback AND oi.status <> 'failed' AND o.user_id <> b.owner_id`).Scan(&astray).Error)
	return append(out, astray...)
}

// untouched puts every bundle back to open, unsettled, its claims as they
// are.
func (sh *shop) untouched(t *testing.T) {
	t.Helper()
	require.NoError(t, sh.db.Exec(`DELETE FROM order_items WHERE bundle_fallback`).Error)
	require.NoError(t, sh.db.Exec(`UPDATE order_items SET status = 'unordered' WHERE bundle_id IS NOT NULL`).Error)
	require.NoError(t, sh.db.Exec(`UPDATE bundles SET settled_at = NULL, ordered_at = NULL, failed_at = NULL`).Error)
}

// P10: ordering a box early against a claim in it.
func TestBundleEarlyOrderAgainstClaim(t *testing.T) {
	setup := func(t *testing.T) (f *figures, early, change func() error) {
		f = newFigures(t, nil)
		pgtest.FailOnDeadlock(t, f.db)
		change = func() error {
			return (&boxShop{shop: f.shop}).member(f.otherC, claim(f.id, f.s[9], 1))
		}
		return f, f.earlyCall(f.seen()), change
	}
	after := func(f *figures) *domainerr.BundleSeen {
		return seenBundle(f.id, f.owner, 440, pieceOnce(f.s[10], f.s[11]))
	}
	t.Run("the claim first", func(t *testing.T) {
		f, early, change := setup(t)
		changeErr, earlyErr := f.inTurn(t, "orders", f.orderOfUser(t, f.other), change, early)
		require.NoError(t, changeErr)
		requireSeen(t, earlyErr, after(f))
		assert.Empty(t, f.marks(t, f.id))
		assert.Empty(t, f.broken(t))
	})
	t.Run("the order first", func(t *testing.T) {
		f, early, change := setup(t)
		earlyErr, changeErr := f.inTurn(t, "orders", f.orderOfUser(t, f.owner), early, change)
		require.NoError(t, earlyErr)
		requireReason(t, changeErr, domainerr.ErrFailedPrecondition, domainerr.ReasonBundleSettled)
		assert.Empty(t, f.broken(t))
	})
	t.Run("racing", func(t *testing.T) {
		f, early, change := setup(t)
		for round := range raceRounds {
			errs := released(2, func(i int) error {
				if i == 0 {
					return change()
				}
				time.Sleep(time.Duration(round%2) * 3 * time.Millisecond)
				return early()
			})
			require.Empty(t, f.broken(t), "round %d", round)
			if errs[0] == nil {
				requireSeen(t, errs[1], after(f))
			} else {
				requireReason(t, errs[0], domainerr.ErrFailedPrecondition, domainerr.ReasonBundleSettled)
				require.NoError(t, errs[1], "round %d", round)
			}
			f.untouched(t)
			require.NoError(t, (&boxShop{shop: f.shop}).member(f.otherC, claim(f.id, f.s[9], 0)))
		}
	})
}

// P11: ordering a box early against a claim in another of the product.
func TestBundleEarlyOrderAgainstClaimElsewhere(t *testing.T) {
	setup := func(t *testing.T) (f *figures, third string, early, change func() error) {
		f = newFigures(t, nil)
		pgtest.FailOnDeadlock(t, f.db)
		other := f.open(t)
		u, ctx := f.buyer(t)
		require.NoError(t, (&boxShop{shop: f.shop}).member(ctx, want(f.snack, 1)))
		change = func() error { return (&boxShop{shop: f.shop}).member(ctx, claim(other, f.s[9], 1)) }
		return f, f.orderOfUser(t, u.ID), f.earlyCall(f.seen()), change
	}
	for name, claimFirst := range map[string]bool{"the claim first": true, "the order first": false} {
		t.Run(name, func(t *testing.T) {
			f, third, early, change := setup(t)
			held, first, second := third, change, early
			if !claimFirst {
				held, first, second = f.orderOfUser(t, f.owner), early, change
			}
			firstErr, secondErr := f.inTurn(t, "orders", held, first, second)
			require.NoError(t, firstErr)
			require.NoError(t, secondErr)
			assert.Equal(t, "settled ordered", f.marks(t, f.id))
			assert.Empty(t, f.broken(t))
		})
	}
	t.Run("racing", func(t *testing.T) {
		f, _, early, change := setup(t)
		for round := range raceRounds {
			errs := released(2, func(i int) error { return []func() error{change, early}[i]() })
			require.NoError(t, errs[0], "round %d", round)
			require.NoError(t, errs[1], "round %d", round)
			require.Empty(t, f.broken(t), "round %d", round)
			f.untouched(t)
			require.NoError(t, f.db.Exec(`DELETE FROM order_items WHERE spec_id = ? AND bundle_id <> ?`, f.s[9].ID, f.id).Error)
		}
	})
}

// P12: ordering a box early against the job at the deadline. Each box settles
// once.
func TestBundleEarlyOrderAgainstSettle(t *testing.T) {
	setup := func(t *testing.T) (f *figures, early, job func() error) {
		f = newFigures(t, nil)
		pgtest.FailOnDeadlock(t, f.db)
		at := f.setDeadline(t, time.Hour)
		return f, f.earlyCall(f.seen()), f.settling(f.lateService(at))
	}
	for name, earlyFirst := range map[string]bool{"the order first": true, "the job first": false} {
		t.Run(name, func(t *testing.T) {
			f, early, job := setup(t)
			first, second := job, early
			if earlyFirst {
				first, second = early, job
			}
			firstErr, secondErr := f.inTurn(t, "orders", f.orderOfUser(t, f.owner), first, second)
			require.NoError(t, firstErr)
			require.NoError(t, secondErr)
			assert.Equal(t, "settled ordered", f.marks(t, f.id))
			assert.Len(t, f.fallen(t, f.id), 3)
			assert.Empty(t, f.broken(t))
		})
	}
	t.Run("racing", func(t *testing.T) {
		f, early, job := setup(t)
		for round := range raceRounds {
			errs := released(2, func(i int) error { return []func() error{early, job}[i]() })
			require.NoError(t, errs[0], "round %d", round)
			require.NoError(t, errs[1], "round %d", round)
			require.Len(t, f.fallen(t, f.id), 3, "round %d", round)
			require.Empty(t, f.broken(t), "round %d", round)
			f.untouched(t)
		}
	})
}

// P15: a reopening against ordering a settled box.
func TestBundleReopenAgainstAdvance(t *testing.T) {
	setup := func(t *testing.T) (f *figures, early, reopen func() error) {
		f = newFigures(t, nil)
		pgtest.FailOnDeadlock(t, f.db)
		f.to(t, groupbuy.GroupBuyStatusEnded)
		seen := f.seen()
		seen.Settled = true
		return f, f.earlyCall(seen), f.reopening()
	}
	for name, advanceFirst := range map[string]bool{"the advance first": true, "the reopening first": false} {
		t.Run(name, func(t *testing.T) {
			f, early, reopen := setup(t)
			first, second := reopen, early
			if advanceFirst {
				first, second = early, reopen
			}
			firstErr, secondErr := f.inTurn(t, "orders", f.orderOfUser(t, f.owner), first, second)
			require.NoError(t, firstErr)
			require.NoError(t, secondErr)
			// Ordered first, it is not taken back; taken back first, ordering
			// it with the same three things is an early order.
			assert.Equal(t, "settled ordered", f.marks(t, f.id))
			assert.Len(t, f.fallen(t, f.id), 3)
			assert.Empty(t, f.broken(t))
		})
	}
	t.Run("racing", func(t *testing.T) {
		f, early, reopen := setup(t)
		for round := range raceRounds {
			errs := released(2, func(i int) error { return []func() error{early, reopen}[i]() })
			require.NoError(t, errs[0], "round %d", round)
			require.NoError(t, errs[1], "round %d", round)
			require.Len(t, f.fallen(t, f.id), 3, "round %d", round)
			require.Empty(t, f.broken(t), "round %d", round)
			f.untouched(t)
			f.to(t, groupbuy.GroupBuyStatusEnded)
		}
	})
}

// rawOrder is an order with a chosen ID, so that a test knows which of two
// orders a statement by ID locks first.
func (sh *shop) rawOrder(t *testing.T, userID, id string) {
	t.Helper()
	require.NoError(t, sh.db.Exec(`INSERT INTO orders (id, group_buy_id, user_id, contact_platform, contact_handle, note,
		pickup_code, created_at, updated_at) VALUES (?, ?, ?, 'line', '@x', '', ?, ?, ?)`,
		id, sh.gb.ID, userID, "test-pickup-code-"+id, sh.clk.Now(), sh.clk.Now()).Error)
}

const (
	lowID  = "00000000-0000-4000-8000-000000000001"
	highID = "ffffffff-ffff-4fff-bfff-ffffffffffff"
)

// orderedIDs is the figures' box with the claimer's and the owner's orders of
// chosen IDs.
func orderedIDs(t *testing.T, ownerFirst bool) *figures {
	t.Helper()
	return newFigures(t, func(f *figures) {
		owner, other := lowID, highID
		if !ownerFirst {
			owner, other = highID, lowID
		}
		f.rawOrder(t, f.owner, owner)
		f.rawOrder(t, f.other, other)
	})
}

// freeWhileBlocked holds the order held, runs call, and says whether the
// order spare is still unlocked while call waits.
func (sh *shop) freeWhileBlocked(t *testing.T, held, spare string, call func() error) (bool, error) {
	t.Helper()
	var free []string
	err := sh.behind(t, func(tx *gorm.DB) {
		require.NoError(t, tx.Exec(`SELECT id FROM orders WHERE id = ? FOR UPDATE`, held).Error)
	}, call, func(*gorm.DB) {
		require.NoError(t, sh.db.Raw(`SELECT id FROM orders WHERE id = ? FOR UPDATE SKIP LOCKED`, spare).Scan(&free).Error)
	})
	return len(free) == 1, err
}

// An early order takes the owners' and the claimers' orders in one statement
// by ID: waiting for the one with the lower ID it holds neither, whichever of
// the two that is.
func TestBundleAdvanceLocksTheOrdersInOneBatch(t *testing.T) {
	for name, ownerFirst := range map[string]bool{"the owner's ID is lower": true, "the claimer's ID is lower": false} {
		t.Run(name, func(t *testing.T) {
			f := orderedIDs(t, ownerFirst)
			free, err := f.freeWhileBlocked(t, lowID, highID, f.earlyCall(f.seen()))
			require.NoError(t, err)
			assert.True(t, free)
		})
	}
}

// Ordering a box early against confirming a cost share, which locks every
// order and no spec.
func TestBundleAdvanceAgainstCostShare(t *testing.T) {
	f := newFigures(t, nil)
	pgtest.FailOnDeadlock(t, f.db)
	f.open(t) // left unsettled: every confirmation locks and is refused
	cost := f.cost(t)
	early := f.earlyCall(f.seen())
	for round := range raceRounds {
		errs := released(2, func(i int) error { return []func() error{early, f.confirm(cost)}[i]() })
		require.NoError(t, errs[0], "round %d", round)
		require.ErrorIs(t, errs[1], service.ErrFailedPrecondition, "round %d", round)
		require.Empty(t, f.broken(t), "round %d", round)
		f.untouched(t)
	}
}

// wholeOrNot is that the bundle is failed with every line failed, or not
// failed with none.
func (sh *shop) wholeOrNot(t *testing.T, bundle string) {
	t.Helper()
	failed := sh.bundleStatuses(t, bundle)["failed"]
	if sh.marks(t, bundle) != "" && sh.count2(t, `SELECT count(*) FROM bundles WHERE id = ? AND failed_at IS NOT NULL`, bundle) == 1 {
		assert.Len(t, sh.bundleStatuses(t, bundle), 1, "a failed bundle with a line that is not")
		assert.Positive(t, failed)
		return
	}
	assert.Zero(t, failed, "a failed line in a bundle that is not")
}

// P19: failing a box against ordering it.
func TestBundleFailAgainstAdvance(t *testing.T) {
	setup := func(t *testing.T) (f *figures, early, fail func() error) {
		f = newFigures(t, nil)
		pgtest.FailOnDeadlock(t, f.db)
		return f, f.earlyCall(f.seen()), f.failCall(f.id)
	}
	for name, failFirst := range map[string]bool{"the failure first": true, "the order first": false} {
		t.Run(name, func(t *testing.T) {
			f, early, fail := setup(t)
			first, second := early, fail
			if failFirst {
				first, second = fail, early
			}
			firstErr, secondErr := f.inTurn(t, "orders", f.orderOfUser(t, f.owner), first, second)
			require.NoError(t, firstErr)
			if failFirst {
				require.ErrorIs(t, secondErr, service.ErrFailedPrecondition)
				assert.Equal(t, "failed", f.marks(t, f.id))
			} else {
				require.NoError(t, secondErr, "an ordered box can fail")
				assert.Equal(t, "settled ordered failed", f.marks(t, f.id))
			}
			f.wholeOrNot(t, f.id)
			assert.Empty(t, f.broken(t))
		})
	}
	t.Run("racing", func(t *testing.T) {
		f, early, fail := setup(t)
		for round := range raceRounds {
			errs := released(2, func(i int) error { return []func() error{early, fail}[i]() })
			require.NoError(t, errs[1], "round %d", round)
			if errs[0] != nil {
				require.ErrorIs(t, errs[0], service.ErrFailedPrecondition, "round %d", round)
			}
			f.wholeOrNot(t, f.id)
			require.Empty(t, f.broken(t), "round %d", round)
			f.untouched(t)
		}
	})
}

// P20: failing a box against handing out one of its pieces.
func TestBundleFailAgainstDelivery(t *testing.T) {
	setup := func(t *testing.T) (f *figures, deliver, fail func() error) {
		f = newFigures(t, nil)
		pgtest.FailOnDeadlock(t, f.db)
		orderedBox(t, f)
		return f, f.deliver(t), f.failCall(f.id)
	}
	undo := func(t *testing.T, f *figures) {
		require.NoError(t, f.db.Exec(`UPDATE order_items SET status = 'arrived_domestic' WHERE bundle_id = ?`, f.id).Error)
		require.NoError(t, f.db.Exec(`UPDATE bundles SET failed_at = NULL`).Error)
	}
	for name, failFirst := range map[string]bool{"the failure first": true, "the delivery first": false} {
		t.Run(name, func(t *testing.T) {
			f, deliver, fail := setup(t)
			first, second := deliver, fail
			if failFirst {
				first, second = fail, deliver
			}
			firstErr, secondErr := f.inTurn(t, "orders", f.orderOfUser(t, f.other), first, second)
			require.NoError(t, firstErr)
			require.ErrorIs(t, secondErr, service.ErrFailedPrecondition)
			f.wholeOrNot(t, f.id)
			assert.Empty(t, f.broken(t))
		})
	}
	t.Run("racing", func(t *testing.T) {
		f, deliver, fail := setup(t)
		for round := range raceRounds {
			errs := released(2, func(i int) error { return []func() error{deliver, fail}[i]() })
			require.True(t, (errs[0] == nil) != (errs[1] == nil), "round %d: %v / %v", round, errs[0], errs[1])
			for _, err := range errs {
				if err != nil {
					require.ErrorIs(t, err, service.ErrFailedPrecondition, "round %d", round)
				}
			}
			f.wholeOrNot(t, f.id)
			require.Empty(t, f.broken(t), "round %d", round)
			undo(t, f)
		}
	})
}

// P16: changing the owner against settling.
func TestBundleChangeOwnerAgainstSettle(t *testing.T) {
	setup := func(t *testing.T) (f *figures, change, job func() error) {
		f = newFigures(t, nil)
		pgtest.FailOnDeadlock(t, f.db)
		at := f.setDeadline(t, time.Hour)
		return f, f.changeCall(f.ownerChange(f.other, false)), f.settling(f.lateService(at))
	}
	// The fallen lines are on whoever owns the box, once.
	onOwner := func(t *testing.T, f *figures, owner string) {
		t.Helper()
		assert.Equal(t, 3, f.count2(t, `SELECT count(*) FROM order_items WHERE bundle_fallback AND order_id = ?`, f.orderOfUser(t, owner)))
		assert.Len(t, f.fallen(t, f.id), 3)
		assert.Empty(t, f.broken(t))
	}
	undo := func(t *testing.T, f *figures) {
		f.untouched(t)
		require.NoError(t, f.db.Exec(`UPDATE bundles SET owner_id = ?, self_opened = true`, f.owner).Error)
	}
	t.Run("the change first", func(t *testing.T) {
		f, change, job := setup(t)
		changeErr, jobErr := f.inTurn(t, "orders", f.orderOfUser(t, f.owner), change, job)
		require.NoError(t, changeErr)
		require.NoError(t, jobErr)
		onOwner(t, f, f.other)
	})
	t.Run("the settlement first", func(t *testing.T) {
		f, change, job := setup(t)
		jobErr, changeErr := f.inTurn(t, "orders", f.orderOfUser(t, f.owner), job, change)
		require.NoError(t, jobErr)
		requireSeen(t, changeErr, f.settledSeen())
		onOwner(t, f, f.owner)
	})
	t.Run("racing", func(t *testing.T) {
		f, change, job := setup(t)
		for round := range raceRounds {
			errs := released(2, func(i int) error { return []func() error{change, job}[i]() })
			require.NoError(t, errs[1], "round %d", round)
			if errs[0] == nil {
				onOwner(t, f, f.other)
			} else {
				require.ErrorIs(t, errs[0], domainerr.ErrAborted, "round %d", round)
				onOwner(t, f, f.owner)
			}
			require.False(t, t.Failed(), "round %d", round)
			undo(t, f)
		}
	})
}

// P17: changing the owner against ordering the box.
func TestBundleChangeOwnerAgainstAdvance(t *testing.T) {
	setup := func(t *testing.T) (f *figures, change, early func() error) {
		f = newFigures(t, nil)
		pgtest.FailOnDeadlock(t, f.db)
		f.passDeadline(t)
		require.Equal(t, 1, f.job(t))
		return f, f.changeCall(f.ownerChange(f.other, true)), f.earlyCall(f.seen())
	}
	moved := func(f *figures) *domainerr.BundleSeen {
		s := f.settledSeen()
		s.OwnerUserID = f.other
		return s
	}
	t.Run("the change first", func(t *testing.T) {
		f, change, early := setup(t)
		changeErr, earlyErr := f.inTurn(t, "orders", f.orderOfUser(t, f.owner), change, early)
		require.NoError(t, changeErr)
		requireSeen(t, earlyErr, moved(f))
		_, err := f.early(moved(f))
		require.NoError(t, err)
		assert.Equal(t, 3, f.count2(t, `SELECT count(*) FROM order_items WHERE bundle_fallback AND status = 'ordered' AND order_id = ?`,
			f.orderOfUser(t, f.other)))
		assert.Empty(t, f.broken(t))
	})
	t.Run("the advance first", func(t *testing.T) {
		f, change, early := setup(t)
		earlyErr, changeErr := f.inTurn(t, "orders", f.orderOfUser(t, f.owner), early, change)
		require.NoError(t, earlyErr)
		require.ErrorIs(t, changeErr, service.ErrFailedPrecondition)
		assert.Empty(t, f.broken(t))
	})
	t.Run("racing", func(t *testing.T) {
		f, change, early := setup(t)
		for round := range raceRounds {
			errs := released(2, func(i int) error { return []func() error{change, early}[i]() })
			require.True(t, (errs[0] == nil) != (errs[1] == nil), "round %d: %v / %v", round, errs[0], errs[1])
			require.Empty(t, f.broken(t), "round %d", round)
			if errs[0] == nil {
				require.ErrorIs(t, errs[1], domainerr.ErrAborted, "round %d", round)
				_, err := f.changeOwner(service.ChangeBundleOwnerInput{BundleID: f.id, UserID: f.owner, Seen: moved(f), ExpectedReceiverAmount: 660})
				require.NoError(t, err, "round %d", round)
			} else {
				require.ErrorIs(t, errs[0], service.ErrFailedPrecondition, "round %d", round)
				require.NoError(t, f.db.Exec(`UPDATE order_items SET status = 'unordered'`).Error)
				require.NoError(t, f.db.Exec(`UPDATE bundles SET ordered_at = NULL`).Error)
			}
		}
	})
}

// P18: two boxes swapping their owners at once.
func TestBundleSwapOwners(t *testing.T) {
	f := newFigures(t, nil)
	pgtest.FailOnDeadlock(t, f.db)
	second := f.open(t)
	require.NoError(t, f.db.Exec(`UPDATE bundles SET owner_id = ? WHERE id = ?`, f.other, second).Error)
	f.passDeadline(t)
	require.Equal(t, 2, f.job(t))
	owner := func(bundle string) string {
		var id string
		require.NoError(t, f.db.Raw(`SELECT owner_id FROM bundles WHERE id = ?`, bundle).Scan(&id).Error)
		return id
	}
	swap := func(bundle string) func() error {
		to := f.owner
		if owner(bundle) == f.owner {
			to = f.other
		}
		p := f.previewOwner(t, bundle, to)
		return f.changeCall(asPreviewed(p, to))
	}
	for round := range raceRounds {
		calls := []func() error{swap(f.id), swap(second)}
		errs := released(2, func(i int) error { return calls[i]() })
		require.NoError(t, errs[0], "round %d", round)
		require.NoError(t, errs[1], "round %d", round)
		require.NotEqual(t, owner(f.id), owner(second), "round %d", round)
		require.Empty(t, f.wrongPieces(t), "round %d", round)
		require.Equal(t, 6, f.count2(t, `SELECT count(*) FROM order_items i JOIN orders o ON o.id = i.order_id
			JOIN bundles b ON b.id = i.bundle_id WHERE i.bundle_fallback AND o.user_id = b.owner_id`), "round %d", round)
	}
}

// P32: changing the owner against repricing.
func TestBundleChangeOwnerAgainstReprice(t *testing.T) {
	// The goods the last repricing found before it wrote.
	var found int64
	setup := func(t *testing.T) (f *figures, change, reprice func() error) {
		f = newFigures(t, func(f *figures) {
			f.vipRate(t, "0.2")
			f.addVip(t, f.other)
		})
		pgtest.FailOnDeadlock(t, f.db)
		f.to(t, groupbuy.GroupBuyStatusEnded)
		// The rate goes up after the lines fell: repricing raises them.
		f.settings(t, func(in *service.GroupBuySettingsInput) { in.ExchangeRate = "0.3" })
		p := f.previewOwner(t, f.id, f.other)
		return f, f.changeCall(asPreviewed(p, f.other)), func() error {
			res, err := f.svc.RepriceOrders(f.orgCtx, f.gb.ID, false)
			if err == nil {
				found = res.OldGoodsTotal
			}
			return err
		}
	}
	newOwners := []string{"J 200×1", "K 200×1", "L 200×1"} // the VIP price
	t.Run("the change first", func(t *testing.T) {
		f, change, reprice := setup(t)
		changeErr, repriceErr := f.inTurn(t, "orders", f.orderOfUser(t, f.owner), change, reprice)
		require.NoError(t, changeErr)
		require.NoError(t, repriceErr)
		assert.Equal(t, newOwners, f.fallen(t, f.id))
		assert.Empty(t, f.broken(t))
	})
	t.Run("the repricing first", func(t *testing.T) {
		f, change, reprice := setup(t)
		repriceErr, changeErr := f.inTurn(t, "orders", f.orderOfUser(t, f.owner), reprice, change)
		require.NoError(t, repriceErr)
		require.ErrorIs(t, changeErr, domainerr.ErrAborted)
		assert.Empty(t, f.broken(t))
	})
	t.Run("racing", func(t *testing.T) {
		_, change, reprice := setup(t)
		require.NoError(t, change())
		require.NoError(t, reprice())
		afterChange := found
		for round := range raceRounds {
			f, change, reprice := setup(t)
			errs := released(2, func(i int) error { return []func() error{change, reprice}[i]() })
			require.NoError(t, errs[1], "round %d", round)
			if errs[0] == nil {
				// An accepted change was committed before the repricing.
				assert.Equal(t, afterChange, found, "round %d", round)
				assert.Equal(t, newOwners, f.fallen(t, f.id), "round %d", round)
			} else {
				require.ErrorIs(t, errs[0], domainerr.ErrAborted, "round %d", round)
				assert.Equal(t, 1, f.count2(t, `SELECT count(*) FROM bundles WHERE owner_id = ?`, f.owner), "round %d", round)
			}
			require.Empty(t, f.broken(t), "round %d", round)
		}
	})
}

// moveSetup is the settled figures' box and the move of one line as
// previewed: the owner's J to the claimer, or with claimed the claimer's C to
// a member of its own.
func moveSetup(t *testing.T, claimed bool) (f *figures, in service.MoveBundleItemInput, to string) {
	t.Helper()
	f = newFigures(t, nil)
	pgtest.FailOnDeadlock(t, f.db)
	to = f.other
	from, spec := f.owner, f.s[9]
	if claimed {
		u, ctx := f.buyer(t)
		f.save(t, ctx, f.order(want(f.snack, 1)))
		to, from, spec = u.ID, f.other, f.s[2]
	}
	f.to(t, groupbuy.GroupBuyStatusEnded)
	return f, f.previewedMove(t, f.lineOf(t, from, f.id, spec), to, 1), to
}

// P28: moving a piece against changing the owner.
func TestBundleMoveAgainstChangeOwner(t *testing.T) {
	t.Run("the change first", func(t *testing.T) {
		f, in, _ := moveSetup(t, false)
		changeErr, moveErr := f.inTurn(t, "orders", f.orderOfUser(t, f.owner),
			f.changeCall(f.ownerChange(f.other, true)), f.moveCall(in))
		require.NoError(t, changeErr)
		require.ErrorIs(t, moveErr, domainerr.ErrAborted)
		assert.Empty(t, f.broken(t))
	})
	t.Run("the move first", func(t *testing.T) {
		f, in, _ := moveSetup(t, false)
		moveErr, changeErr := f.inTurn(t, "orders", f.orderOfUser(t, f.owner),
			f.moveCall(in), f.changeCall(f.ownerChange(f.other, true)))
		require.NoError(t, moveErr)
		require.ErrorIs(t, changeErr, domainerr.ErrAborted, "two pieces fall now, not three")
		assert.Empty(t, f.broken(t))
	})
	t.Run("racing", func(t *testing.T) {
		f, in, _ := moveSetup(t, false)
		change := f.changeCall(f.ownerChange(f.other, true))
		j := f.lineOf(t, f.owner, f.id, f.s[9])
		for round := range raceRounds {
			in.ItemID = j
			errs := released(2, func(i int) error { return []func() error{change, f.moveCall(in)}[i]() })
			require.True(t, (errs[0] == nil) != (errs[1] == nil), "round %d: %v / %v", round, errs[0], errs[1])
			for _, err := range errs {
				if err != nil {
					require.ErrorIs(t, err, domainerr.ErrAborted, "round %d", round)
				}
			}
			require.Empty(t, f.wrongPieces(t), "round %d", round)
			// Settle afresh, the owner's again.
			f.untouched(t)
			require.NoError(t, f.db.Exec(`UPDATE bundles SET owner_id = ?, self_opened = true`, f.owner).Error)
			require.NoError(t, f.db.Exec(`DELETE FROM order_items WHERE spec_id = ? AND order_id = ?`, f.s[9].ID, f.orderOfUser(t, f.other)).Error)
			require.Equal(t, 1, f.job(t))
			j = f.lineOf(t, f.owner, f.id, f.s[9])
		}
	})
}

// P29: moving a piece against ordering the box.
func TestBundleMoveAgainstAdvance(t *testing.T) {
	for name, claimed := range map[string]bool{"a claim moved": true, "a fallen piece moved": false} {
		t.Run(name+", the move first", func(t *testing.T) {
			f, in, to := moveSetup(t, claimed)
			early := f.earlyCall(f.settledSeen())
			moveErr, earlyErr := f.inTurn(t, "orders", f.orderOfUser(t, f.owner), f.moveCall(in), early)
			require.NoError(t, moveErr)
			if claimed {
				// What falls to the owner is as seen: the new line goes too.
				require.NoError(t, earlyErr)
				assert.Equal(t, 1, f.count2(t, `SELECT count(*) FROM order_items WHERE order_id = ? AND bundle_id = ? AND status = 'ordered'`,
					f.orderOfUser(t, to), f.id))
			} else {
				require.ErrorIs(t, earlyErr, domainerr.ErrAborted)
			}
			assert.Empty(t, f.broken(t))
		})
		t.Run(name+", the advance first", func(t *testing.T) {
			f, in, _ := moveSetup(t, claimed)
			earlyErr, moveErr := f.inTurn(t, "orders", f.orderOfUser(t, f.owner), f.earlyCall(f.settledSeen()), f.moveCall(in))
			require.NoError(t, earlyErr)
			require.ErrorIs(t, moveErr, service.ErrFailedPrecondition)
			assert.Empty(t, f.broken(t))
		})
	}
	t.Run("racing", func(t *testing.T) {
		f, in, _ := moveSetup(t, true)
		early := f.earlyCall(f.settledSeen())
		for round := range raceRounds {
			errs := released(2, func(i int) error { return []func() error{f.moveCall(in), early}[i]() })
			require.NoError(t, errs[1], "round %d", round)
			if errs[0] != nil {
				require.ErrorIs(t, errs[0], service.ErrFailedPrecondition, "round %d", round)
			}
			require.Empty(t, f.broken(t), "round %d", round)
			// The line back where it was, the box unordered again.
			require.NoError(t, f.db.Exec(`UPDATE order_items SET status = 'unordered'`).Error)
			require.NoError(t, f.db.Exec(`UPDATE bundles SET ordered_at = NULL`).Error)
			require.NoError(t, f.db.Exec(`UPDATE order_items SET order_id = ? WHERE spec_id = ?`, f.orderOfUser(t, f.other), f.s[2].ID).Error)
			require.NoError(t, f.db.Raw(`SELECT id FROM order_items WHERE spec_id = ?`, f.s[2].ID).Scan(&in.ItemID).Error)
		}
	})
}

// P30: moving a piece against a reopening.
func TestBundleMoveAgainstReopen(t *testing.T) {
	t.Run("a claim moved first stays theirs", func(t *testing.T) {
		f, in, to := moveSetup(t, true)
		moveErr, reopenErr := f.inTurn(t, "orders", f.orderOfUser(t, f.owner), f.moveCall(in), f.reopening())
		require.NoError(t, moveErr)
		require.NoError(t, reopenErr)
		assert.Equal(t, 1, f.count2(t, `SELECT count(*) FROM order_items WHERE order_id = ? AND bundle_id = ?`, f.orderOfUser(t, to), f.id))
		assert.Empty(t, f.marks(t, f.id))
		assert.Empty(t, f.broken(t))
	})
	for name, claimed := range map[string]bool{"a claim": true, "a fallen piece": false} {
		t.Run("the reopening first, "+name, func(t *testing.T) {
			f, in, _ := moveSetup(t, claimed)
			reopenErr, moveErr := f.inTurn(t, "orders", f.orderOfUser(t, f.owner), f.reopening(), f.moveCall(in))
			require.NoError(t, reopenErr)
			require.Error(t, moveErr)
			assert.True(t, errors.Is(moveErr, service.ErrNotFound) || errors.Is(moveErr, domainerr.ErrAborted) ||
				errors.Is(moveErr, service.ErrFailedPrecondition), "%v", moveErr)
			assert.Empty(t, f.fallen(t, f.id))
			assert.Empty(t, f.broken(t))
		})
	}
	t.Run("racing", func(t *testing.T) {
		f, in, _ := moveSetup(t, false)
		for round := range raceRounds {
			errs := released(2, func(i int) error { return []func() error{f.moveCall(in), f.reopening()}[i]() })
			require.NoError(t, errs[1], "round %d", round)
			if errs[0] != nil {
				require.True(t, errors.Is(errs[0], service.ErrNotFound) || errors.Is(errs[0], domainerr.ErrAborted) ||
					errors.Is(errs[0], service.ErrFailedPrecondition), "round %d: %v", round, errs[0])
			}
			require.Empty(t, f.broken(t), "round %d", round)
			require.NoError(t, f.db.Exec(`DELETE FROM order_items WHERE spec_id = ? AND bundle_id = ?`, f.s[9].ID, f.id).Error)
			f.to(t, groupbuy.GroupBuyStatusEnded)
			in.ItemID = f.lineOf(t, f.owner, f.id, f.s[9])
		}
	})
}
