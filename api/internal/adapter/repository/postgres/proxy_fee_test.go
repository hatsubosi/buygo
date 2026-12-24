package postgres

import (
	"context"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/hatsubosi/buygo/api/internal/domain/groupbuy"
	"github.com/hatsubosi/buygo/api/internal/testutil/orderrow"
	"github.com/hatsubosi/buygo/api/internal/testutil/pgtest"
	"github.com/hatsubosi/buygo/api/internal/testutil/testid"
)

// PX-25: the line a split or a failure makes takes the fee of the line it
// came from, and a failed part stops counting.
func TestRule_PX25_SplitAndFailureKeepUnitFee(t *testing.T) {
	db := pgtest.New(t)
	repo := NewGroupBuyRepository(db)
	ctx := context.Background()
	seedUser(t, db, testid.ID("u1"), "User 1", "u1@test.com")
	seedGroupBuy(t, repo, ctx, "gb1", testid.ID("u1"))
	gbID, spec, order := testid.ID("gb1"), testid.ID("gb1-spec"), testid.ID("o1")
	orderrow.Insert(t, db, order, gbID, testid.ID("u1"), orderrow.Line{
		ProductID: testid.ID("gb1-prod"), SpecID: spec, Quantity: 5, UnitPrice: ptrTo[int64](2720), UnitFee: 82})

	open := func(*groupbuy.GroupBuy) error { return nil }
	fees := func(rows int, want int64) {
		t.Helper()
		var got []int64
		require.NoError(t, db.Raw(`SELECT unit_fee FROM order_items WHERE order_id = ?`, order).Scan(&got).Error)
		assert.Len(t, got, rows)
		for _, fee := range got {
			assert.Equal(t, int64(82), fee)
		}
		_, totals, err := repo.ListOrderTotals(ctx, gbID)
		require.NoError(t, err)
		assert.Equal(t, want*82, totals[order].FeesAtUnit)
		o, gb, err := repo.GetOrderForAmounts(ctx, order)
		require.NoError(t, err)
		single, err := gb.OrderTotals(o)
		require.NoError(t, err)
		assert.Equal(t, want*82, single.FeesAtUnit)
	}
	fees(1, 5)

	// Two of the five are ordered: a split.
	_, err := repo.AllocateItems(ctx, groupbuy.AllocateRequest{GroupBuyID: gbID, From: groupbuy.OrderItemStatusUnordered,
		To: groupbuy.OrderItemStatusOrdered, Lines: []groupbuy.SpecLine{{SpecID: spec, Quantity: 2}}, Write: true, NewID: uuid.NewString}, open)
	require.NoError(t, err)
	fees(2, 5)

	// One of the three still unordered fails.
	var item string
	require.NoError(t, db.Raw(`SELECT id FROM order_items WHERE order_id = ? AND status = 'unordered'`, order).Scan(&item).Error)
	_, _, err = repo.FailOrderItem(ctx, item, uuid.NewString, open, func(*groupbuy.OrderItem) (int, error) { return 1, nil })
	require.NoError(t, err)
	fees(3, 4)
}

// A group buy written by code that never set the fee charges nothing, and the
// row satisfies the column's CHECK.
func TestRule_PX01_UnsetFeeKindIsNone(t *testing.T) {
	db := pgtest.New(t)
	repo := NewGroupBuyRepository(db)
	ctx := context.Background()
	seedUser(t, db, testid.ID("u1"), "User 1", "u1@test.com")
	seedGroupBuy(t, repo, ctx, "gb1", testid.ID("u1"))
	var kind string
	require.NoError(t, db.Raw(`SELECT proxy_fee_kind FROM group_buys WHERE id = ?`, testid.ID("gb1")).Scan(&kind).Error)
	assert.Equal(t, "none", kind)
	o := testid.ID("o1")
	orderrow.Insert(t, db, o, testid.ID("gb1"), testid.ID("u1"))
	_, gb, err := repo.GetOrderForAmounts(ctx, o)
	require.NoError(t, err)
	assert.Equal(t, groupbuy.ProxyFeeKindNone, gb.ProxyFee.Kind)
}
