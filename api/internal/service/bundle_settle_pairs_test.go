package service_test

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"

	"github.com/hatsubosi/buygo/api/internal/adapter/repository/postgres"
	"github.com/hatsubosi/buygo/api/internal/domain/domainerr"
	"github.com/hatsubosi/buygo/api/internal/service"
	"github.com/hatsubosi/buygo/api/internal/testutil/clock"
	"github.com/hatsubosi/buygo/api/internal/testutil/pgtest"
)

// The pairs of settling (design 6.11): each in both orders of arrival, forced
// by a lock the first one waits for while it holds what the second needs, and
// then racing for 50 rounds. No round may deadlock or break wrongPieces.

const raceRounds = 50

// inTurn holds the row of table with a third transaction, which first needs
// only after it has locked what second waits for.
func (sh *shop) inTurn(t *testing.T, table, id string, first, second func() error) (firstErr, secondErr error) {
	t.Helper()
	tx := sh.db.Begin()
	require.NoError(t, tx.Error)
	defer tx.Rollback()
	require.NoError(t, tx.Exec(`SELECT id FROM `+table+` WHERE id = ? FOR UPDATE`, id).Error)
	one, two := make(chan error, 1), make(chan error, 1)
	go func() { one <- first() }()
	sh.waitBlockedBy(t, 1)
	go func() { two <- second() }()
	sh.waitBlockedBy(t, 2)
	require.NoError(t, tx.Commit().Error)
	return <-one, <-two
}

// settling is the job as a call that released and inTurn take.
func (sh *shop) settling(svc *service.GroupBuyService) func() error {
	return func() error { _, err := svc.SettleDue(sh.orgCtx); return err }
}

// lateService is another process over the same database, its clock at at.
func (sh *shop) lateService(at time.Time) *service.GroupBuyService {
	return service.NewGroupBuyService(postgres.NewGroupBuyRepository(sh.db), clock.New(at).Now)
}

// unsettle puts the box back as the claims left it.
func (f *figures) unsettle(t *testing.T) {
	t.Helper()
	require.NoError(t, f.db.Exec(`DELETE FROM order_items WHERE bundle_fallback`).Error)
	require.NoError(t, f.db.Exec(`UPDATE bundles SET settled_at = NULL`).Error)
}

// P6 and P7: a claim or an unclaim begun before the deadline, against the
// settlement.
func TestBundleClaimAgainstSettle(t *testing.T) {
	for name, c := range map[string]struct {
		spec, qty int
		reset     int      // what they held of it before
		claimed   []string // fallen when the claim came first
	}{
		"P6 unclaim": {2, 0, 1, []string{"C 220×1", "J 220×1", "K 220×1", "L 220×1"}},
		"P7 claim":   {9, 1, 0, []string{"K 220×1", "L 220×1"}},
	} {
		t.Run(name, func(t *testing.T) {
			three := []string{"J 220×1", "K 220×1", "L 220×1"}
			setup := func(t *testing.T) (f *figures, before, at time.Time, change func() error) {
				f = newFigures(t, nil)
				pgtest.FailOnDeadlock(t, f.db)
				require.NoError(t, (&boxShop{shop: f.shop}).member(f.otherC, want(f.snack, 1)))
				before = f.clk.Now()
				at = f.setDeadline(t, time.Hour)
				change = func() error {
					return (&boxShop{shop: f.shop}).member(f.otherC, claim(f.id, f.s[c.spec], c.qty))
				}
				return f, before, at, change
			}
			t.Run("the claim first", func(t *testing.T) {
				f, _, at, change := setup(t)
				// The claimer's order: they hold the spec by then.
				changeErr, jobErr := f.inTurn(t, "orders", f.orderOfUser(t, f.other), change,
					func() error { f.clk.Set(at); return f.settling(f.svc)() })
				require.NoError(t, changeErr)
				require.NoError(t, jobErr)
				assert.Equal(t, c.claimed, f.fallen(t, f.id))
				assert.Empty(t, f.wrongPieces(t))
			})
			t.Run("the settlement first", func(t *testing.T) {
				f, before, at, change := setup(t)
				f.clk.Set(at)
				jobErr, changeErr := f.inTurn(t, "orders", f.orderOfUser(t, f.owner), f.settling(f.svc),
					func() error { f.clk.Set(before); return change() })
				require.NoError(t, jobErr)
				requireReason(t, changeErr, domainerr.ErrFailedPrecondition, domainerr.ReasonBundleSettled)
				assert.Equal(t, three, f.fallen(t, f.id))
				assert.Empty(t, f.wrongPieces(t))
			})
			t.Run("racing", func(t *testing.T) {
				f, _, at, change := setup(t)
				late := f.lateService(at)
				for round := range raceRounds {
					errs := released(2, func(i int) error {
						if i == 0 {
							return change()
						}
						// Every other round the claim gets a head start.
						time.Sleep(time.Duration(round%2) * 3 * time.Millisecond)
						return f.settling(late)()
					})
					require.NoError(t, errs[1], "round %d", round)
					require.Empty(t, f.wrongPieces(t), "round %d", round)
					if errs[0] == nil {
						require.Equal(t, c.claimed, f.fallen(t, f.id), "round %d", round)
					} else {
						requireReason(t, errs[0], domainerr.ErrFailedPrecondition, domainerr.ReasonBundleSettled)
						require.Equal(t, three, f.fallen(t, f.id), "round %d", round)
					}
					f.unsettle(t)
					require.NoError(t, (&boxShop{shop: f.shop}).member(f.otherC, claim(f.id, f.s[c.spec], c.reset)))
				}
			})
		})
	}
}

// P8: two processes settle at once. Either order is the same one.
func TestRule_BD26_TwoProcessesSettleOnce(t *testing.T) {
	f := newFigures(t, nil)
	pgtest.FailOnDeadlock(t, f.db)
	late := f.lateService(f.setDeadline(t, time.Hour))
	other := f.lateService(f.clk.Now().Add(2 * time.Hour))
	job := func(svc *service.GroupBuyService, n *int) func() error {
		return func() (err error) { *n, err = svc.SettleDue(f.orgCtx); return err }
	}
	var one, two int
	oneErr, twoErr := f.inTurn(t, "orders", f.orderOfUser(t, f.owner), job(late, &one), job(other, &two))
	require.NoError(t, oneErr)
	require.NoError(t, twoErr)
	assert.Equal(t, []int{1, 0}, []int{one, two})
	assert.Len(t, f.fallen(t, f.id), 3)
	assert.Empty(t, f.wrongPieces(t))
	for round := range raceRounds {
		f.unsettle(t)
		var n [2]int
		errs := released(2, func(i int) error { return job([]*service.GroupBuyService{late, other}[i], &n[i])() })
		require.Equal(t, []error{nil, nil}, errs, "round %d", round)
		require.Equal(t, 1, n[0]+n[1], "round %d", round)
		require.Len(t, f.fallen(t, f.id), 3, "round %d", round)
		require.Empty(t, f.wrongPieces(t), "round %d", round)
	}
}

// P21: the owner deleting themselves against the settlement: refused either
// way (BD-51).
func TestBundleDeleteSelfAgainstSettle(t *testing.T) {
	setup := func(t *testing.T) (e *accEnv, f *figures, remove, job func() error) {
		e = newAccEnv(t)
		f = figuresIn(t, e.shop, figureBox(), nil)
		pgtest.FailOnDeadlock(t, e.db)
		late := f.lateService(f.setDeadline(t, time.Hour))
		var name string
		require.NoError(t, e.db.Raw(`SELECT display_name FROM users WHERE id = ?`, f.owner).Scan(&name).Error)
		remove = func() error { return e.accounts.DeleteMe(f.ownerC, name) }
		return e, f, remove, f.settling(late)
	}
	settled := func(t *testing.T, f *figures, removeErr, jobErr error) {
		t.Helper()
		require.NoError(t, jobErr)
		requireReason(t, removeErr, domainerr.ErrFailedPrecondition, domainerr.ReasonDeletionBlocked)
		require.Len(t, f.fallen(t, f.id), 3)
		require.Empty(t, f.wrongPieces(t))
		require.Zero(t, f.count2(t, `SELECT count(*) FROM users WHERE id = ? AND deleted_at IS NOT NULL`, f.owner))
	}
	t.Run("the deletion first", func(t *testing.T) {
		_, f, remove, job := setup(t)
		removeErr, jobErr := f.inTurn(t, "users", f.owner, remove, job)
		settled(t, f, removeErr, jobErr)
	})
	t.Run("the settlement first", func(t *testing.T) {
		_, f, remove, job := setup(t)
		jobErr, removeErr := f.inTurn(t, "orders", f.orderOfUser(t, f.owner), job, remove)
		settled(t, f, removeErr, jobErr)
	})
	t.Run("racing", func(t *testing.T) {
		_, f, remove, job := setup(t)
		for range raceRounds {
			errs := released(2, func(i int) error { return []func() error{remove, job}[i]() })
			settled(t, f, errs[0], errs[1])
			f.unsettle(t)
		}
	})
}

// P27: a price changed, or the orders re-priced, against the settlement:
// every fallen line has one price.
func TestBundlePriceChangeAgainstSettle(t *testing.T) {
	setup := func(t *testing.T) (f *figures, reprice, job func() error) {
		f = newFigures(t, nil)
		pgtest.FailOnDeadlock(t, f.db)
		f.open(t)
		late := f.lateService(f.setDeadline(t, time.Hour))
		in := figureBox()
		in.PriceOriginal = "24000"
		for i := range in.Specs {
			in.Specs[i].ID, in.Specs[i].PriceOriginal = f.s[i].ID, "2000"
		}
		reprice = func() error { _, err := f.svc.UpdateProduct(f.orgCtx, f.p.ID, in, nil); return err }
		return f, reprice, f.settling(late)
	}
	prices := func(t *testing.T, f *figures) []string {
		t.Helper()
		var out []string
		require.NoError(t, f.db.Raw(`SELECT concat(unit_price, '×', count(*)) FROM order_items
			WHERE bundle_fallback GROUP BY unit_price ORDER BY 1`).Scan(&out).Error)
		return out
	}
	t.Run("the price first", func(t *testing.T) {
		f, reprice, job := setup(t)
		repriceErr, jobErr := f.inTurn(t, "products", f.p.ID, reprice, job)
		require.NoError(t, repriceErr)
		require.NoError(t, jobErr)
		assert.Equal(t, []string{"440×6"}, prices(t, f))
		assert.Empty(t, f.wrongPieces(t))
	})
	t.Run("the settlement first", func(t *testing.T) {
		f, reprice, job := setup(t)
		jobErr, repriceErr := f.inTurn(t, "orders", f.orderOfUser(t, f.owner), job, reprice)
		require.NoError(t, repriceErr)
		require.NoError(t, jobErr)
		assert.Equal(t, []string{"220×6"}, prices(t, f))
		assert.Empty(t, f.wrongPieces(t))
	})
	t.Run("racing", func(t *testing.T) {
		f, reprice, job := setup(t)
		for round := range raceRounds {
			errs := released(2, func(i int) error { return []func() error{reprice, job}[i]() })
			require.Equal(t, []error{nil, nil}, errs, "round %d", round)
			got := prices(t, f)
			require.Len(t, got, 1, "round %d", round)
			require.Contains(t, []string{"220×6", "440×6"}, got[0], "round %d", round)
			require.Empty(t, f.wrongPieces(t), "round %d", round)
			f.unsettle(t)
			require.NoError(t, f.db.Exec(`UPDATE product_specs SET price_original = 1000, price_final = 220 WHERE product_id = ?`, f.p.ID).Error)
			require.NoError(t, f.db.Exec(`UPDATE products SET price_original = 12000 WHERE id = ?`, f.p.ID).Error)
		}
	})
	t.Run("re-pricing the orders, each order", func(t *testing.T) {
		for _, repriceFirst := range []bool{true, false} {
			f, _, _ := setup(t)
			f.settings(t, func(in *service.GroupBuySettingsInput) { in.ExchangeRate = "0.3" })
			job := f.settling(f.lateService(f.setDeadline(t, time.Hour)))
			orders := func() error { _, err := f.svc.RepriceOrders(f.orgCtx, f.gb.ID, false); return err }
			first, second := orders, job
			if !repriceFirst {
				first, second = job, orders
			}
			a, b := f.inTurn(t, "orders", f.orderOfUser(t, f.owner), first, second)
			require.NoError(t, a)
			require.NoError(t, b)
			assert.Equal(t, []string{"300×6"}, prices(t, f))
			assert.Zero(t, f.count2(t, `SELECT count(*) FROM order_items WHERE bundle_id IS NOT NULL AND unit_price <> 300`))
			assert.Empty(t, f.wrongPieces(t))
		}
	})
}

// The owner's order is locked before any line is written (layer 4 before 5):
// waiting for it, a settlement holds no write lock on order_items.
func TestBundleSettleLocksTheOwnersOrderFirst(t *testing.T) {
	f := newFigures(t, nil)
	f.passDeadline(t)
	var writing int
	err := f.behind(t, func(tx *gorm.DB) {
		require.NoError(t, tx.Exec(`SELECT id FROM orders WHERE id = ? FOR NO KEY UPDATE`, f.orderOfUser(t, f.owner)).Error)
	}, f.settling(f.svc), func(*gorm.DB) {
		require.NoError(t, f.db.Raw(`SELECT count(*) FROM pg_locks WHERE relation = 'order_items'::regclass
			AND database = (SELECT oid FROM pg_database WHERE datname = current_database())
			AND mode = 'RowExclusiveLock'`).Scan(&writing).Error)
	})
	require.NoError(t, err)
	assert.Zero(t, writing)
	assert.Len(t, f.fallen(t, f.id), 3)
}
