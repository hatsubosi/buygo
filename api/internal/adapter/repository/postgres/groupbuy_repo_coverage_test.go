package postgres

import (
	"context"
	"fmt"
	"testing"
	"time"

	"github.com/hatsubosi/buygo/api/internal/adapter/repository/postgres/model"
	"github.com/hatsubosi/buygo/api/internal/domain/domainerr"
	"github.com/hatsubosi/buygo/api/internal/domain/groupbuy"
	"github.com/hatsubosi/buygo/api/internal/testutil/pgtest"
	"github.com/hatsubosi/buygo/api/internal/testutil/testid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"
)

// strPtr returns a pointer to a copy of s, for the model's optional *string fields.
func strPtr(s string) *string {
	return &s
}

// seedUser inserts a User record to satisfy foreign key constraints.
func seedUser(t *testing.T, db *gorm.DB, id, name, email string) {
	require.NoError(t, db.Create(&model.User{ID: id, DisplayName: name, Email: strPtr(email), Role: "user"}).Error)
}

// seedGroupBuy creates a minimal GroupBuy with one product (and one spec) via the repo.
// gbName is the readable name (e.g. "gb1"); its ID, and the IDs of its product
// and spec, are testid.ID of names derived from it. creatorID is already a uuid.
func seedGroupBuy(t *testing.T, repo *GroupBuyRepository, ctx context.Context, gbName, creatorID string) *groupbuy.GroupBuy {
	gb := &groupbuy.GroupBuy{
		ID:          testid.ID(gbName),
		Title:       "GB " + gbName,
		Description: "desc",
		CreatorID:   creatorID,
		Status:      groupbuy.GroupBuyStatusActive,
		Products: []*groupbuy.Product{
			{
				ID:            testid.ID(gbName + "-prod"),
				GroupBuyID:    testid.ID(gbName),
				Name:          "Product in " + gbName,
				PriceOriginal: 100,
				Specs: []*groupbuy.ProductSpec{
					{ID: testid.ID(gbName + "-spec"), ProductID: testid.ID(gbName + "-prod"), Name: "Default"},
				},
			},
		},
	}
	require.NoError(t, repo.Create(ctx, gb))
	return gb
}

// ---------------------------------------------------------------------------
// Test: Order CRUD
// ---------------------------------------------------------------------------

func TestGroupBuyRepository_OrderCRUD(t *testing.T) {
	db := pgtest.New(t)
	repo := NewGroupBuyRepository(db)
	ctx := context.Background()

	seedUser(t, db, testid.ID("u1"), "User 1", "u1@test.com")
	seedUser(t, db, testid.ID("u2"), "User 2", "u2@test.com")
	seedGroupBuy(t, repo, ctx, "gb1", testid.ID("u1"))

	// --- CreateOrder ---
	order := &groupbuy.Order{
		ID:            testid.ID("order-1"),
		GroupBuyID:    testid.ID("gb1"),
		UserID:        testid.ID("u1"),
		TotalAmount:   200,
		PaymentStatus: groupbuy.PaymentStatusUnset,
		Items: []*groupbuy.OrderItem{
			{ID: testid.ID("oi-1"), OrderID: testid.ID("order-1"), ProductID: testid.ID("gb1-prod"), SpecID: testid.ID("gb1-spec"), Quantity: 2, Status: groupbuy.OrderItemStatusUnordered, ProductName: "Product in gb1", SpecName: "Default", Price: 100},
		},
	}
	require.NoError(t, repo.CreateOrder(ctx, order))

	// --- GetOrder ---
	got, err := repo.GetOrder(ctx, testid.ID("order-1"))
	require.NoError(t, err)
	assert.Equal(t, testid.ID("order-1"), got.ID)
	assert.Equal(t, testid.ID("gb1"), got.GroupBuyID)
	assert.Equal(t, testid.ID("u1"), got.UserID)
	assert.Equal(t, int64(200), got.TotalAmount)
	assert.Len(t, got.Items, 1)
	assert.Equal(t, testid.ID("oi-1"), got.Items[0].ID)
	assert.Equal(t, 2, got.Items[0].Quantity)

	// --- ListOrders by groupBuyID ---
	orders, err := repo.ListOrders(ctx, testid.ID("gb1"), "")
	require.NoError(t, err)
	assert.Len(t, orders, 1)
	assert.Equal(t, testid.ID("order-1"), orders[0].ID)

	// --- Create a second order for user u2 ---
	order2 := &groupbuy.Order{
		ID:            testid.ID("order-2"),
		GroupBuyID:    testid.ID("gb1"),
		UserID:        testid.ID("u2"),
		TotalAmount:   100,
		PaymentStatus: groupbuy.PaymentStatusUnset,
		Items: []*groupbuy.OrderItem{
			{ID: testid.ID("oi-2"), OrderID: testid.ID("order-2"), ProductID: testid.ID("gb1-prod"), SpecID: testid.ID("gb1-spec"), Quantity: 1, Status: groupbuy.OrderItemStatusUnordered, ProductName: "Product in gb1", SpecName: "Default", Price: 100},
		},
	}
	require.NoError(t, repo.CreateOrder(ctx, order2))

	// --- ListOrders by userID ---
	ordersU2, err := repo.ListOrders(ctx, "", testid.ID("u2"))
	require.NoError(t, err)
	assert.Len(t, ordersU2, 1)
	assert.Equal(t, testid.ID("order-2"), ordersU2[0].ID)

	// --- ListOrders both filters ---
	ordersAll, err := repo.ListOrders(ctx, testid.ID("gb1"), "")
	require.NoError(t, err)
	assert.Len(t, ordersAll, 2)

	// --- UpdateOrder (change items) ---
	got.Items = []*groupbuy.OrderItem{
		{ID: testid.ID("oi-1-new"), OrderID: testid.ID("order-1"), ProductID: testid.ID("gb1-prod"), SpecID: testid.ID("gb1-spec"), Quantity: 5, Status: groupbuy.OrderItemStatusOrdered, ProductName: "Product in gb1", SpecName: "Default", Price: 100},
	}
	got.TotalAmount = 500
	require.NoError(t, repo.UpdateOrder(ctx, got))

	updated, err := repo.GetOrder(ctx, testid.ID("order-1"))
	require.NoError(t, err)
	assert.Equal(t, int64(500), updated.TotalAmount)
	assert.Len(t, updated.Items, 1)
	assert.Equal(t, testid.ID("oi-1-new"), updated.Items[0].ID)
	assert.Equal(t, 5, updated.Items[0].Quantity)

	// --- UpdateOrderPaymentStatus ---
	require.NoError(t, repo.UpdateOrderPaymentStatus(ctx, testid.ID("order-1"), groupbuy.PaymentStatusConfirmed))

	afterPay, err := repo.GetOrder(ctx, testid.ID("order-1"))
	require.NoError(t, err)
	assert.Equal(t, groupbuy.PaymentStatusConfirmed, afterPay.PaymentStatus)
}

func TestGroupBuyRepository_BatchUpdateOrderItemStatus_FIFOAndSplit(t *testing.T) {
	db := pgtest.New(t)
	repo := NewGroupBuyRepository(db)
	ctx := context.Background()

	seedUser(t, db, testid.ID("u1"), "User 1", "u1@test.com")
	seedGroupBuy(t, repo, ctx, "gb1", testid.ID("u1"))

	older := time.Now().Add(-2 * time.Hour)
	newer := time.Now().Add(-1 * time.Hour)

	// Older order: qty=2
	order1 := &groupbuy.Order{
		ID:         testid.ID("fifo-order-1"),
		GroupBuyID: testid.ID("gb1"),
		UserID:     testid.ID("u1"),
		CreatedAt:  older,
		Items: []*groupbuy.OrderItem{
			{
				ID:          testid.ID("fifo-item-1"),
				OrderID:     testid.ID("fifo-order-1"),
				ProductID:   testid.ID("gb1-prod"),
				SpecID:      testid.ID("gb1-spec"),
				Quantity:    2,
				Status:      groupbuy.OrderItemStatusUnordered,
				ProductName: "Product in gb1",
				SpecName:    "Default",
				Price:       100,
			},
		},
	}
	require.NoError(t, repo.CreateOrder(ctx, order1))

	// Newer order: qty=3
	order2 := &groupbuy.Order{
		ID:         testid.ID("fifo-order-2"),
		GroupBuyID: testid.ID("gb1"),
		UserID:     testid.ID("u1"),
		CreatedAt:  newer,
		Items: []*groupbuy.OrderItem{
			{
				ID:          testid.ID("fifo-item-2"),
				OrderID:     testid.ID("fifo-order-2"),
				ProductID:   testid.ID("gb1-prod"),
				SpecID:      testid.ID("gb1-spec"),
				Quantity:    3,
				Status:      groupbuy.OrderItemStatusUnordered,
				ProductName: "Product in gb1",
				SpecName:    "Default",
				Price:       100,
			},
		},
	}
	require.NoError(t, repo.CreateOrder(ctx, order2))

	// Move 4 units from Unordered -> Ordered.
	moved, orderIDs, err := repo.BatchUpdateOrderItemStatus(
		ctx,
		testid.ID("gb1"),
		testid.ID("gb1-spec"),
		[]int{int(groupbuy.OrderItemStatusUnordered)},
		int(groupbuy.OrderItemStatusOrdered),
		4,
	)
	require.NoError(t, err)
	assert.Equal(t, int64(4), moved)
	assert.ElementsMatch(t, []string{testid.ID("fifo-order-1"), testid.ID("fifo-order-2")}, orderIDs)

	got1, err := repo.GetOrder(ctx, testid.ID("fifo-order-1"))
	require.NoError(t, err)
	require.Len(t, got1.Items, 1)
	assert.Equal(t, groupbuy.OrderItemStatusOrdered, got1.Items[0].Status)
	assert.Equal(t, 2, got1.Items[0].Quantity)

	got2, err := repo.GetOrder(ctx, testid.ID("fifo-order-2"))
	require.NoError(t, err)
	require.Len(t, got2.Items, 2)

	var unorderedQty, orderedQty int
	for _, it := range got2.Items {
		switch it.Status {
		case groupbuy.OrderItemStatusUnordered:
			unorderedQty += it.Quantity
		case groupbuy.OrderItemStatusOrdered:
			orderedQty += it.Quantity
		}
	}
	// Split result: newer order keeps 1 unordered, and 2 moved to ordered.
	assert.Equal(t, 1, unorderedQty)
	assert.Equal(t, 2, orderedQty)
}

// ---------------------------------------------------------------------------
// Test: Category CRUD
// ---------------------------------------------------------------------------

func TestGroupBuyRepository_CategoryCRUD(t *testing.T) {
	db := pgtest.New(t)
	repo := NewGroupBuyRepository(db)
	ctx := context.Background()

	// --- Empty list ---
	cats, err := repo.ListCategories(ctx)
	require.NoError(t, err)
	assert.Empty(t, cats)

	// --- CreateCategory ---
	cat1 := &groupbuy.Category{ID: testid.ID("cat-1"), Name: "Snacks"}
	require.NoError(t, repo.CreateCategory(ctx, cat1))

	cat2 := &groupbuy.Category{ID: testid.ID("cat-2"), Name: "Drinks"}
	require.NoError(t, repo.CreateCategory(ctx, cat2))

	// --- ListCategories ---
	cats, err = repo.ListCategories(ctx)
	require.NoError(t, err)
	assert.Len(t, cats, 2)

	names := []string{cats[0].Name, cats[1].Name}
	assert.Contains(t, names, "Snacks")
	assert.Contains(t, names, "Drinks")
}

// ---------------------------------------------------------------------------
// Test: PriceTemplate CRUD
// ---------------------------------------------------------------------------

func TestGroupBuyRepository_PriceTemplateCRUD(t *testing.T) {
	db := pgtest.New(t)
	repo := NewGroupBuyRepository(db)
	ctx := context.Background()

	pt := &groupbuy.PriceTemplate{
		ID:             testid.ID("pt-1"),
		Name:           "JPY Template",
		SourceCurrency: "JPY",
		ExchangeRate:   0.22,
		Rounding:       &groupbuy.RoundingConfig{Method: groupbuy.RoundingMethodRound, Digit: 0},
	}

	// --- Create ---
	require.NoError(t, repo.CreatePriceTemplate(ctx, pt))

	// --- Get ---
	got, err := repo.GetPriceTemplate(ctx, testid.ID("pt-1"))
	require.NoError(t, err)
	assert.Equal(t, "JPY Template", got.Name)
	assert.Equal(t, "JPY", got.SourceCurrency)
	assert.InDelta(t, 0.22, got.ExchangeRate, 0.001)
	assert.Equal(t, groupbuy.RoundingMethodRound, got.Rounding.Method)

	// --- List ---
	pts, err := repo.ListPriceTemplates(ctx)
	require.NoError(t, err)
	assert.Len(t, pts, 1)

	// --- Update ---
	pt.Name = "Updated JPY"
	pt.ExchangeRate = 0.23
	require.NoError(t, repo.UpdatePriceTemplate(ctx, pt))

	got2, err := repo.GetPriceTemplate(ctx, testid.ID("pt-1"))
	require.NoError(t, err)
	assert.Equal(t, "Updated JPY", got2.Name)
	assert.InDelta(t, 0.23, got2.ExchangeRate, 0.001)

	// --- Delete ---
	require.NoError(t, repo.DeletePriceTemplate(ctx, testid.ID("pt-1")))

	// --- Get after delete -> error ---
	_, err = repo.GetPriceTemplate(ctx, testid.ID("pt-1"))
	assert.Error(t, err)
}

// ---------------------------------------------------------------------------
// Test: AddProduct / DeleteProduct
// ---------------------------------------------------------------------------

func TestGroupBuyRepository_ProductManagement(t *testing.T) {
	db := pgtest.New(t)
	repo := NewGroupBuyRepository(db)
	ctx := context.Background()

	seedUser(t, db, testid.ID("u1"), "User 1", "u1@test.com")
	seedGroupBuy(t, repo, ctx, "gb1", testid.ID("u1"))

	// --- AddProduct ---
	newProd := &groupbuy.Product{
		ID:            testid.ID("new-prod"),
		GroupBuyID:    testid.ID("gb1"),
		Name:          "New Product",
		PriceOriginal: 250,
		Specs: []*groupbuy.ProductSpec{
			{ID: testid.ID("new-spec"), ProductID: testid.ID("new-prod"), Name: "Large"},
		},
	}
	require.NoError(t, repo.AddProduct(ctx, newProd))

	// Verify the product was added by fetching the group buy.
	fetched, err := repo.GetByID(ctx, testid.ID("gb1"))
	require.NoError(t, err)
	assert.Len(t, fetched.Products, 2)

	// --- DeleteProduct (no orders) -> success ---
	require.NoError(t, repo.DeleteProduct(ctx, testid.ID("gb1"), testid.ID("new-prod")))

	fetched2, err := repo.GetByID(ctx, testid.ID("gb1"))
	require.NoError(t, err)
	assert.Len(t, fetched2.Products, 1)

	// --- DeleteProduct when orders exist -> should error ---
	order := &groupbuy.Order{
		ID:         testid.ID("ord-block"),
		GroupBuyID: testid.ID("gb1"),
		UserID:     testid.ID("u1"),
		Items: []*groupbuy.OrderItem{
			{ID: testid.ID("oi-block"), OrderID: testid.ID("ord-block"), ProductID: testid.ID("gb1-prod"), SpecID: testid.ID("gb1-spec"), Quantity: 1, Price: 100},
		},
	}
	require.NoError(t, repo.CreateOrder(ctx, order))

	err = repo.DeleteProduct(ctx, testid.ID("gb1"), testid.ID("gb1-prod"))
	assert.Error(t, err)
	assert.Contains(t, err.Error(), "cannot delete product: existing orders found")
}

// ---------------------------------------------------------------------------
// Test: Pagination
// ---------------------------------------------------------------------------

func TestGroupBuyRepository_DeleteProduct_OtherGroupBuysProductIsUntouched(t *testing.T) {
	db := pgtest.New(t)
	repo := NewGroupBuyRepository(db)
	ctx := context.Background()

	seedUser(t, db, testid.ID("u1"), "User 1", "u1@test.com")
	seedGroupBuy(t, repo, ctx, "gb1", testid.ID("u1"))
	seedGroupBuy(t, repo, ctx, "gb2", testid.ID("u1"))

	// gb2's product, deleted through gb1: nothing may change.
	_ = repo.DeleteProduct(ctx, testid.ID("gb1"), testid.ID("gb2-prod"))

	var products, specs int64
	require.NoError(t, db.Model(&model.Product{}).Where("id = ?", testid.ID("gb2-prod")).Count(&products).Error)
	require.NoError(t, db.Model(&model.ProductSpec{}).Where("product_id = ?", testid.ID("gb2-prod")).Count(&specs).Error)
	assert.Equal(t, int64(1), products)
	assert.Equal(t, int64(1), specs, "specs of another group buy's product must not be deleted")
}

func TestGroupBuyRepository_Pagination(t *testing.T) {
	db := pgtest.New(t)
	repo := NewGroupBuyRepository(db)
	ctx := context.Background()

	seedUser(t, db, testid.ID("u1"), "User 1", "u1@test.com")

	// Create 5 active groupbuys.
	for i := 1; i <= 5; i++ {
		id := testid.ID(fmt.Sprintf("pg-gb-%d", i))
		gb := &groupbuy.GroupBuy{
			ID:        id,
			Title:     fmt.Sprintf("GB %d", i),
			CreatorID: testid.ID("u1"),
			Status:    groupbuy.GroupBuyStatusActive,
		}
		require.NoError(t, repo.Create(ctx, gb))
	}

	// limit=2, offset=0 -> 2 results
	page1, err := repo.List(ctx, 2, 0, "", false, false)
	require.NoError(t, err)
	assert.Len(t, page1, 2)

	// limit=2, offset=2 -> 2 results
	page2, err := repo.List(ctx, 2, 2, "", false, false)
	require.NoError(t, err)
	assert.Len(t, page2, 2)

	// limit=10, offset=10 -> 0 results
	pageEmpty, err := repo.List(ctx, 10, 10, "", false, false)
	require.NoError(t, err)
	assert.Empty(t, pageEmpty)
}

// ---------------------------------------------------------------------------
// Test: NotFound
// ---------------------------------------------------------------------------

func TestGroupBuyRepository_NotFound(t *testing.T) {
	db := pgtest.New(t)
	repo := NewGroupBuyRepository(db)
	ctx := context.Background()

	// GetByID non-existent
	_, err := repo.GetByID(ctx, testid.ID("does-not-exist"))
	assert.ErrorIs(t, err, domainerr.ErrNotFound)

	// GetOrder non-existent
	_, err = repo.GetOrder(ctx, testid.ID("no-such-order"))
	assert.ErrorIs(t, err, domainerr.ErrNotFound)
}
