package postgres

import (
	"context"
	"testing"

	"github.com/shopspring/decimal"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/hatsubosi/buygo/api/internal/domain/domainerr"
	"github.com/hatsubosi/buygo/api/internal/domain/groupbuy"
	"github.com/hatsubosi/buygo/api/internal/testutil/legacyorder"
	"github.com/hatsubosi/buygo/api/internal/testutil/pgtest"
	"github.com/hatsubosi/buygo/api/internal/testutil/testid"
)

// The rules of product writes are tested in the service package; this is
// what the repository adds: order, the spec diff, the order item questions
// and the ordered quantities.
func TestGroupBuyRepository_ProductWrites(t *testing.T) {
	db := pgtest.New(t)
	repo := NewGroupBuyRepository(db)
	ctx := context.Background()
	seedUser(t, db, testid.ID("u1"), "User 1", "u1@test.com")
	seedGroupBuy(t, repo, ctx, "gb1", testid.ID("u1"))
	gbID := testid.ID("gb1")

	newProduct := func(name string, specs ...string) *groupbuy.Product {
		p := &groupbuy.Product{ID: testid.ID(name), GroupBuyID: gbID, Name: name, PriceOriginal: decimal.RequireFromString("10")}
		for i, s := range specs {
			p.Specs = append(p.Specs, &groupbuy.ProductSpec{ID: testid.ID(name + "/" + s), ProductID: p.ID, Name: s, IsDefault: s == "", SortOrder: i})
		}
		return p
	}

	_, err := repo.CreateProduct(ctx, testid.ID("no-such-gb"), nil)
	require.ErrorIs(t, err, domainerr.ErrNotFound)
	_, err = repo.CreateProduct(ctx, gbID, func(*groupbuy.GroupBuy) (*groupbuy.Product, error) { return nil, domainerr.ErrInvalidArgument })
	require.ErrorIs(t, err, domainerr.ErrInvalidArgument)

	p, err := repo.CreateProduct(ctx, gbID, func(gb *groupbuy.GroupBuy) (*groupbuy.Product, error) {
		assert.Len(t, gb.Products, 1, "build sees the group buy as stored")
		return newProduct("shirt", "S", "M", "L"), nil
	})
	require.NoError(t, err)
	assert.Equal(t, 1, p.SortOrder, "after the seeded product")
	assert.Equal(t, []string{"S", "M", "L"}, []string{p.Specs[0].Name, p.Specs[1].Name, p.Specs[2].Name})

	s, m, l := p.Specs[0].ID, p.Specs[1].ID, p.Specs[2].ID
	legacyorder.Insert(t, db, testid.ID("ord-1"), gbID, testid.ID("u1"),
		legacyorder.Line{ProductID: p.ID, SpecID: s, Quantity: 2, Status: groupbuy.OrderItemStatusOrdered},
		legacyorder.Line{ProductID: p.ID, SpecID: s, Quantity: 1},
		legacyorder.Line{ProductID: p.ID, SpecID: m, Quantity: 9, Status: groupbuy.OrderItemStatusFailed})

	got, err := repo.UpdateProduct(ctx, p.ID, func(tx groupbuy.ProductTx, gb *groupbuy.GroupBuy, cur *groupbuy.Product) (*groupbuy.Product, error) {
		assert.Equal(t, 3, cur.Specs[0].OrderedQuantity, "S: 2 + 1")
		assert.Zero(t, cur.Specs[1].OrderedQuantity, "M: failed only")
		referenced, err := tx.ReferencedSpecs()
		require.NoError(t, err)
		assert.Equal(t, map[string]bool{s: true, m: true}, referenced, "failed items refer too")
		any, err := tx.Referenced()
		require.NoError(t, err)
		assert.True(t, any)

		next := newProduct("shirt")
		next.Name = "T-shirt"
		next.SortOrder = cur.SortOrder
		next.Specs = []*groupbuy.ProductSpec{
			{ID: m, ProductID: p.ID, Name: "S", SortOrder: 0},
			{ID: s, ProductID: p.ID, Name: "M", SortOrder: 1},
			{ID: testid.ID("shirt/XL"), ProductID: p.ID, Name: "XL", SortOrder: 2},
		}
		return next, nil
	})
	require.NoError(t, err)
	assert.Equal(t, "T-shirt", got.Name)
	assert.Equal(t, 1, got.SortOrder)
	require.Len(t, got.Specs, 3)
	assert.Equal(t, []string{m, s, testid.ID("shirt/XL")}, []string{got.Specs[0].ID, got.Specs[1].ID, got.Specs[2].ID}, "names swapped, L deleted, XL added")
	var left int64
	require.NoError(t, db.Raw(`SELECT count(*) FROM product_specs WHERE id = ?`, l).Scan(&left).Error)
	assert.Zero(t, left)

	_, err = repo.UpdateProduct(ctx, testid.ID("no-such-product"), nil)
	require.ErrorIs(t, err, domainerr.ErrNotFound)

	// A product nobody ordered: Referenced is false, and delete takes the specs.
	free, err := repo.CreateProduct(ctx, gbID, func(*groupbuy.GroupBuy) (*groupbuy.Product, error) { return newProduct("cap", ""), nil })
	require.NoError(t, err)
	assert.Equal(t, 2, free.SortOrder)
	require.NoError(t, repo.DeleteProduct(ctx, free.ID, func(tx groupbuy.ProductTx, _ *groupbuy.GroupBuy, cur *groupbuy.Product) error {
		any, err := tx.Referenced()
		require.NoError(t, err)
		assert.False(t, any)
		assert.Equal(t, free.ID, cur.ID)
		return nil
	}))
	require.NoError(t, db.Raw(`SELECT count(*) FROM product_specs WHERE product_id = ?`, free.ID).Scan(&left).Error)
	assert.Zero(t, left)
	require.ErrorIs(t, repo.DeleteProduct(ctx, free.ID, nil), domainerr.ErrNotFound)

	// check's error stops the delete.
	require.ErrorIs(t, repo.DeleteProduct(ctx, p.ID, func(groupbuy.ProductTx, *groupbuy.GroupBuy, *groupbuy.Product) error {
		return domainerr.ErrFailedPrecondition
	}), domainerr.ErrFailedPrecondition)
	stored, err := repo.GetByID(ctx, gbID)
	require.NoError(t, err)
	assert.Len(t, stored.Products, 2)
}

func TestGroupBuyRepository_CreateProducts(t *testing.T) {
	db := pgtest.New(t)
	repo := NewGroupBuyRepository(db)
	ctx := context.Background()
	seedUser(t, db, testid.ID("u1"), "User 1", "u1@test.com")
	seedGroupBuy(t, repo, ctx, "gb1", testid.ID("u1"))
	gbID := testid.ID("gb1")
	product := func(name string) *groupbuy.Product {
		id := testid.ID(name)
		return &groupbuy.Product{ID: id, GroupBuyID: gbID, Name: name, PriceOriginal: decimal.RequireFromString("10"),
			Specs: []*groupbuy.ProductSpec{{ID: testid.ID(name + "/spec"), ProductID: id, IsDefault: true}}}
	}
	count := func() int {
		gb, err := repo.GetByID(ctx, gbID)
		require.NoError(t, err)
		return len(gb.Products)
	}

	_, err := repo.CreateProducts(ctx, testid.ID("no-such-gb"), nil)
	require.ErrorIs(t, err, domainerr.ErrNotFound)

	got, err := repo.CreateProducts(ctx, gbID, func(gb *groupbuy.GroupBuy) ([]*groupbuy.Product, bool, error) {
		return []*groupbuy.Product{product("dry")}, false, nil
	})
	require.NoError(t, err)
	assert.Empty(t, got)
	assert.Equal(t, 1, count(), "write = false stores nothing")

	got, err = repo.CreateProducts(ctx, gbID, func(gb *groupbuy.GroupBuy) ([]*groupbuy.Product, bool, error) {
		return []*groupbuy.Product{product("a"), product("b")}, true, nil
	})
	require.NoError(t, err)
	require.Len(t, got, 2)
	assert.Equal(t, []string{"a", "b"}, []string{got[0].Name, got[1].Name})
	assert.Equal(t, []int{1, 2}, []int{got[0].SortOrder, got[1].SortOrder}, "after the seeded product, in order")
	assert.Equal(t, 3, count())

	// One bad row rolls back the whole batch.
	dup := product("c")
	_, err = repo.CreateProducts(ctx, gbID, func(gb *groupbuy.GroupBuy) ([]*groupbuy.Product, bool, error) {
		return []*groupbuy.Product{dup, product("a")}, true, nil
	})
	require.Error(t, err)
	assert.Equal(t, 3, count(), "c is not stored either")
}
