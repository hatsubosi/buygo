package service_test

import (
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/hatsubosi/buygo/api/internal/domain/domainerr"
	"github.com/hatsubosi/buygo/api/internal/domain/groupbuy"
	"github.com/hatsubosi/buygo/api/internal/service"
)

// rawBundle writes an opened bundle of the product straight into the table and
// returns its ID, for the states no call of this service makes.
func (sh *shop) rawBundle(t *testing.T, productID, ownerID string, number int, selfOpened bool) string {
	t.Helper()
	id := uuid.NewString()
	require.NoError(t, sh.db.Exec(`INSERT INTO bundles (id, product_id, number, owner_id, self_opened, created_at)
		VALUES (?, ?, ?, ?, ?, ?)`, id, productID, number, ownerID, selfOpened, sh.clk.Now()).Error)
	return id
}

// lineRow is an order item with its bundle columns.
type lineRow struct {
	Quantity       int
	Status         string
	BundleID       string
	BundleFallback bool
}

func (sh *shop) bundleLines(t *testing.T, orderID string) []lineRow {
	t.Helper()
	var rows []lineRow
	require.NoError(t, sh.db.Raw(`SELECT quantity, status, COALESCE(bundle_id::text, '') AS bundle_id, bundle_fallback
		FROM order_items WHERE order_id = ? ORDER BY bundle_fallback, quantity, id`, orderID).Scan(&rows).Error)
	return rows
}

// Delivery hands over an order's lines as they are: which bundle they are in
// and whether they fell to the owner stays, in the table and in the response.
func TestRule_BD41_DeliverKeepsBundle(t *testing.T) {
	sh := newShop(t)
	p, err := sh.svc.AddProduct(sh.orgCtx, sh.gb.ID, bundleBox())
	require.NoError(t, err)
	member, _ := sh.buyer(t)
	bundle := sh.rawBundle(t, p.ID, member.ID, 1, false)
	view, _ := sh.mustAdjust(t, member, &lineContact, want(sh.snack, 1))
	require.NoError(t, sh.db.Exec(`INSERT INTO order_items (id, order_id, product_id, spec_id, quantity, unit_price, status, ordered_at, bundle_id, bundle_fallback)
		VALUES (?, ?, ?, ?, 2, 10, 'arrived_domestic', ?, ?, true)`, uuid.NewString(), view.Order.ID, p.ID, specByName(t, p, "A").ID, sh.clk.Now(), bundle).Error)

	v := sh.deliver(t, view.Order.ID)
	require.Len(t, v.Order.Items, 2)
	var got []any
	for _, it := range v.Order.Items {
		if it.ProductID == p.ID {
			got = []any{it.Status, it.BundleID, it.BundleFallback}
		}
	}
	assert.Equal(t, []any{groupbuy.OrderItemStatusDelivered, bundle, true}, got)
	assert.Equal(t, []lineRow{{Quantity: 1, Status: "unordered"}, {Quantity: 2, Status: "delivered", BundleID: bundle, BundleFallback: true}},
		sh.bundleLines(t, view.Order.ID))
}

// A piece of a bundle moves and fails only with its whole bundle: the
// per-spec actions, their previews and failing one line refuse it, and change
// nothing. The summary says which rows are pieces.
func TestRule_BD37_PerSpecActionsRefuseBundles(t *testing.T) {
	sh := newShop(t)
	p, err := sh.svc.AddProduct(sh.orgCtx, sh.gb.ID, bundleBox())
	require.NoError(t, err)
	a := specByName(t, p, "A")
	member, _ := sh.buyer(t)
	bundle := sh.rawBundle(t, p.ID, member.ID, 1, false)
	view, _ := sh.mustAdjust(t, member, &lineContact, want(sh.snack, 1))
	item := uuid.NewString()
	require.NoError(t, sh.db.Exec(`INSERT INTO order_items (id, order_id, product_id, spec_id, quantity, unit_price, status, ordered_at, bundle_id)
		VALUES (?, ?, ?, ?, 2, 10, 'unordered', ?, ?)`, item, view.Order.ID, p.ID, a.ID, sh.clk.Now(), bundle).Error)
	before := sh.allItems(t)

	refused := func(err error) {
		t.Helper()
		require.ErrorIs(t, err, domainerr.ErrFailedPrecondition)
		assert.Contains(t, err.Error(), "套組要整套處理")
	}
	// Alone and together with an ordinary spec: the whole request is refused.
	for _, lines := range [][]service.SpecLine{{line(a, 1)}, {line(sh.snack, 1), line(a, 1)}} {
		_, err = sh.svc.PreviewAdvance(sh.orgCtx, sh.advanceInput(stUnordered, stOrdered, lines...))
		refused(err)
		_, err = sh.svc.AdvanceStatus(sh.orgCtx, sh.advanceInput(stUnordered, stOrdered, lines...))
		refused(err)
		_, err = sh.svc.FailSpecItems(sh.orgCtx, sh.gb.ID, stUnordered, lines)
		refused(err)
	}
	_, err = sh.svc.FailOrderItem(sh.orgCtx, item, nil)
	refused(err)
	_, err = sh.svc.FailOrderItem(sh.orgCtx, item, intp(1))
	refused(err)
	assert.Equal(t, before, sh.allItems(t))

	// Who may not manage the group buy is told that first.
	_, strangerCtx := sh.buyer(t)
	_, err = sh.svc.AdvanceStatus(strangerCtx, sh.advanceInput(stUnordered, stOrdered, line(a, 1)))
	require.ErrorIs(t, err, domainerr.ErrPermissionDenied)

	sum, err := sh.svc.GetSpecSummary(sh.orgCtx, sh.gb.ID)
	require.NoError(t, err)
	got := map[string]bool{}
	for _, r := range sum.Rows {
		got[r.SpecID] = r.Bundle
	}
	assert.True(t, got[a.ID])
	assert.False(t, got[sh.snack.ID])
}
