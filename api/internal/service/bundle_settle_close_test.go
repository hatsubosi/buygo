package service_test

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/hatsubosi/buygo/api/internal/domain/groupbuy"
	"github.com/hatsubosi/buygo/api/internal/testutil/pgtest"
)

// Closing or archiving by hand settles in the same write, with no job
// (BD-27), dated the deadline if it has passed (BD-29).
func TestRule_BD27_SettledWithManualCloseAndArchive(t *testing.T) {
	for name, c := range map[string]struct {
		to     groupbuy.GroupBuyStatus
		passed bool
	}{
		"closed before the deadline": {groupbuy.GroupBuyStatusEnded, false},
		"closed after the deadline":  {groupbuy.GroupBuyStatusEnded, true},
		"archived":                   {groupbuy.GroupBuyStatusArchived, false},
	} {
		t.Run(name, func(t *testing.T) {
			f := newFigures(t, nil)
			want := f.setDeadline(t, time.Hour)
			if c.passed {
				f.clk.Set(want.Add(time.Minute))
			} else {
				want = f.clk.Now()
			}
			f.to(t, c.to)
			assert.Equal(t, []string{"J 220×1", "K 220×1", "L 220×1"}, f.fallen(t, f.id))
			assert.Equal(t, 3, f.count2(t, `SELECT count(*) FROM order_items WHERE bundle_fallback AND ordered_at = ?`, want))
			assert.Equal(t, 1, f.count2(t, `SELECT count(*) FROM bundles WHERE settled_at = ?`, f.clk.Now()))
			assert.Empty(t, f.wrongPieces(t))
			assert.Equal(t, amounts{1100, 440, 660, 1100}, f.owed(t))
			assert.Zero(t, f.job(t))
		})
	}

	// A refused change settles nothing.
	f := newFigures(t, nil)
	before := f.snapshotAll(t)
	_, err := f.svc.UpdateGroupBuyStatus(f.ownerC, f.gb.ID, groupbuy.GroupBuyStatusEnded, nil, false)
	require.Error(t, err)
	_, err = f.svc.UpdateGroupBuyStatus(f.orgCtx, f.gb.ID, groupbuy.GroupBuyStatusDraft, nil, false)
	require.Error(t, err)
	assert.Equal(t, before, f.snapshotAll(t))
}

// P9: the job against a close or an archive by hand.
func TestBundleCloseAgainstSettle(t *testing.T) {
	for name, to := range map[string]groupbuy.GroupBuyStatus{
		"close": groupbuy.GroupBuyStatusEnded, "archive": groupbuy.GroupBuyStatusArchived,
	} {
		t.Run(name, func(t *testing.T) {
			setup := func(t *testing.T) (f *figures, byHand, job func() error) {
				f = newFigures(t, nil)
				pgtest.FailOnDeadlock(t, f.db)
				late := f.lateService(f.setDeadline(t, time.Hour))
				byHand = func() error {
					_, err := f.svc.UpdateGroupBuyStatus(f.orgCtx, f.gb.ID, to, nil, false)
					return err
				}
				return f, byHand, f.settling(late)
			}
			once := func(t *testing.T, f *figures, errs ...error) {
				t.Helper()
				for _, err := range errs {
					require.NoError(t, err)
				}
				require.Len(t, f.fallen(t, f.id), 3)
				require.Empty(t, f.wrongPieces(t))
			}
			t.Run("by hand first", func(t *testing.T) {
				f, byHand, job := setup(t)
				a, b := f.inTurn(t, "orders", f.orderOfUser(t, f.owner), byHand, job)
				once(t, f, a, b)
			})
			t.Run("the job first", func(t *testing.T) {
				f, byHand, job := setup(t)
				a, b := f.inTurn(t, "orders", f.orderOfUser(t, f.owner), job, byHand)
				once(t, f, a, b)
			})
			t.Run("racing", func(t *testing.T) {
				f, byHand, job := setup(t)
				for range raceRounds {
					errs := released(2, func(i int) error { return []func() error{byHand, job}[i]() })
					once(t, f, errs...)
					f.unsettle(t)
					require.NoError(t, f.db.Exec(`UPDATE group_buys SET status = 'open', archived_at = NULL`).Error)
				}
			})
		})
	}
}
