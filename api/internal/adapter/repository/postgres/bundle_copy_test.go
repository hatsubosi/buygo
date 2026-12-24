package postgres

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/hatsubosi/buygo/api/internal/domain/groupbuy"
	"github.com/hatsubosi/buygo/api/internal/testutil/orderrow"
	"github.com/hatsubosi/buygo/api/internal/testutil/pgtest"
	"github.com/hatsubosi/buygo/api/internal/testutil/testid"
)

// Splitting a line keeps which opened bundle it is in and whether it fell to
// the owner, on the part that stays and on the part that moves (BD-41). Only
// per-spec actions split, and they refuse bundle lines first (BD-37), so the
// statement is run here directly.
func TestSplitCopiesBundleColumns(t *testing.T) {
	db := pgtest.New(t)
	repo := NewGroupBuyRepository(db)
	seedUser(t, db, testid.ID("u1"), "User 1", "u1@test.com")
	seedGroupBuy(t, repo, t.Context(), "gb1", testid.ID("u1"))
	bundle := testid.ID("split-bundle")
	require.NoError(t, db.Exec(`INSERT INTO bundles (id, product_id, number, owner_id, self_opened, created_at)
		VALUES (?, ?, 1, ?, false, now())`, bundle, testid.ID("gb1-prod"), testid.ID("u1")).Error)
	orderrow.Insert(t, db, testid.ID("o1"), testid.ID("gb1"), testid.ID("u1"),
		orderrow.Line{ProductID: testid.ID("gb1-prod"), SpecID: testid.ID("gb1-spec"), Quantity: 3, BundleID: bundle, Fallback: true})
	item := testid.ID(testid.ID("o1") + "/item-0")

	moved := testid.ID("split-new")
	req := groupbuy.AllocateRequest{From: groupbuy.OrderItemStatusUnordered, To: groupbuy.OrderItemStatusOrdered,
		NewID: func() string { return moved }}
	require.NoError(t, moveItem(db, req, allocRow{ID: item, Quantity: 3}, 1))

	var rows []struct {
		ID             string
		Quantity       int
		BundleID       string
		BundleFallback bool
	}
	require.NoError(t, db.Raw(`SELECT id, quantity, COALESCE(bundle_id::text, '') AS bundle_id, bundle_fallback
		FROM order_items ORDER BY quantity`).Scan(&rows).Error)
	require.Len(t, rows, 2)
	assert.Equal(t, []any{moved, 1, bundle, true}, []any{rows[0].ID, rows[0].Quantity, rows[0].BundleID, rows[0].BundleFallback})
	assert.Equal(t, []any{item, 2, bundle, true}, []any{rows[1].ID, rows[1].Quantity, rows[1].BundleID, rows[1].BundleFallback})
}
