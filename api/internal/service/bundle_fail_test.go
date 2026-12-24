package service_test

import (
	"context"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/hatsubosi/buygo/api/internal/domain/domainerr"
	"github.com/hatsubosi/buygo/api/internal/domain/groupbuy"
	"github.com/hatsubosi/buygo/api/internal/service"
)

func (sh *shop) failBundle(bundle string, confirmed bool) (*service.BundleView, error) {
	return sh.svc.FailBundle(sh.orgCtx, bundle, confirmed)
}

func (sh *shop) failCall(bundle string) func() error {
	return func() error { _, err := sh.failBundle(bundle, false); return err }
}

// orderedBox is the figures' box, ordered early and arrived domestically.
func orderedBox(t *testing.T, f *figures) {
	t.Helper()
	_, err := f.early(f.seen())
	require.NoError(t, err)
	_, err = f.advanceBoxes(ordered, groupbuy.OrderItemStatusArrivedDomestic, service.BundleAdvance{BundleID: f.id})
	require.NoError(t, err)
}

// deliver is handing the claimer their pieces of the box.
func (f *figures) deliver(t *testing.T) func() error {
	t.Helper()
	orderID := f.orderOfUser(t, f.other)
	var items []string
	require.NoError(t, f.db.Raw(`SELECT id FROM order_items WHERE order_id = ? AND bundle_id = ?`, orderID, f.id).Scan(&items).Error)
	return func() error {
		_, err := f.svc.MarkOrderDelivered(f.orgCtx, orderID, items)
		return err
	}
}

// statuses is how many lines of the bundle are in each status.
func (sh *shop) bundleStatuses(t *testing.T, bundle string) map[string]int {
	t.Helper()
	var rows []struct {
		Status string
		N      int
	}
	require.NoError(t, sh.db.Raw(`SELECT status, count(*) n FROM order_items WHERE bundle_id = ? GROUP BY status`, bundle).Scan(&rows).Error)
	out := map[string]int{}
	for _, r := range rows {
		out[r.Status] = r.N
	}
	return out
}

// A whole bundle fails, settled or not, and nothing else does.
func TestRule_BD38_FailWholeBundleOnly(t *testing.T) {
	f := newFigures(t, nil)
	other := f.open(t)
	require.NoError(t, (&boxShop{shop: f.shop}).member(f.otherC, claim(other, f.s[3], 1)))

	// Not settled: the claims fail, nothing falls.
	v, err := f.failBundle(other, false)
	require.NoError(t, err)
	assert.NotNil(t, v.Bundle.FailedAt)
	assert.Zero(t, v.Unclaimed)
	assert.Equal(t, "failed", f.marks(t, other))
	for status, n := range f.bundleStatuses(t, other) {
		assert.Equal(t, "failed", status)
		assert.Positive(t, n)
	}
	assert.Empty(t, f.marks(t, f.id))
	assert.NotContains(t, f.bundleStatuses(t, f.id), "failed")

	_, err = f.failBundle(other, false)
	require.ErrorIs(t, err, service.ErrFailedPrecondition, "twice")
	_, err = f.failBundle(uuid.NewString(), false)
	require.ErrorIs(t, err, service.ErrNotFound)

	// Settled: the fallen lines fail with the claimed ones, past the deadline
	// too.
	f.passDeadline(t)
	require.Equal(t, 1, f.job(t))
	_, err = f.failBundle(f.id, false)
	require.NoError(t, err)
	assert.Equal(t, "settled failed", f.marks(t, f.id))
	assert.Equal(t, map[string]int{"failed": 12}, f.bundleStatuses(t, f.id))
	assert.Empty(t, f.wrongPieces(t))
}

func TestRule_BD38_FailWholeBundleOnly_Refused(t *testing.T) {
	f := newFigures(t, nil)
	orderedBox(t, f)
	require.NoError(t, f.deliver(t)())
	before := f.snapshotAll(t)
	_, err := f.failBundle(f.id, false)
	require.ErrorIs(t, err, service.ErrFailedPrecondition, "a piece is in somebody's hands")
	_, member := f.buyer(t)
	for _, ctx := range []context.Context{member, context.Background()} {
		_, err = f.svc.FailBundle(ctx, f.id, false)
		require.Error(t, err)
	}
	f.to(t, groupbuy.GroupBuyStatusArchived)
	_, err = f.failBundle(f.id, false)
	require.ErrorIs(t, err, service.ErrFailedPrecondition, "archived")
	f.to(t, groupbuy.GroupBuyStatusEnded)
	assert.Equal(t, before, f.snapshotAll(t))
}

// settledWithCost is the figures' box settled at the deadline, with a cost
// that is not yet shared.
func settledWithCost(t *testing.T) (*figures, string) {
	t.Helper()
	f := newFigures(t, nil)
	cost := f.cost(t)
	f.passDeadline(t)
	require.Equal(t, 1, f.job(t))
	return f, cost
}

// settledSeen is what a manager sees of the figures' box once settled.
func (f *figures) settledSeen() *domainerr.BundleSeen {
	s := f.seen()
	s.Settled = true
	return s
}

func TestRule_BD38_ConfirmedShareStays(t *testing.T) {
	f, cost := settledWithCost(t)
	require.NoError(t, f.confirm(cost)())
	shares := f.shares(t)
	require.NotEmpty(t, shares)

	_, err := f.failBundle(f.id, false)
	requireSeen(t, err, f.settledSeen())
	assert.Empty(t, f.bundleStatuses(t, f.id)["failed"])

	_, err = f.failBundle(f.id, true)
	require.NoError(t, err)
	assert.Equal(t, shares, f.shares(t))
}

// The share confirmed while the dialog was open.
func TestRule_BD38_ShareConfirmedMeanwhile(t *testing.T) {
	f, cost := settledWithCost(t)
	confirmErr, failErr := f.inTurn(t, "orders", f.orderOfUser(t, f.other), f.confirm(cost), f.failCall(f.id))
	require.NoError(t, confirmErr)
	requireSeen(t, failErr, f.settledSeen())
	assert.Equal(t, "settled", f.marks(t, f.id))
}
