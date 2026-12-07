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
	"github.com/shopspring/decimal"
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
		ExchangeRate: decimal.RequireFromString("0.23"), SourceCurrency: "JPY",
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
				PriceOriginal: decimal.RequireFromString("100"),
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
		ExchangeRate:   decimal.RequireFromString("0.22"),
		Rounding:       &groupbuy.RoundingConfig{Method: groupbuy.RoundingMethodRound, Digit: 0},
	}

	// --- Create ---
	require.NoError(t, repo.CreatePriceTemplate(ctx, pt))

	// --- Get ---
	got, err := repo.GetPriceTemplate(ctx, testid.ID("pt-1"))
	require.NoError(t, err)
	assert.Equal(t, "JPY Template", got.Name)
	assert.Equal(t, "JPY", got.SourceCurrency)
	assert.True(t, decimal.RequireFromString("0.22").Equal(got.ExchangeRate))
	assert.Equal(t, groupbuy.RoundingMethodRound, got.Rounding.Method)

	// --- List ---
	pts, err := repo.ListPriceTemplates(ctx)
	require.NoError(t, err)
	assert.Len(t, pts, 1)

	// --- Update ---
	pt.Name = "Updated JPY"
	pt.ExchangeRate = decimal.RequireFromString("0.23")
	require.NoError(t, repo.UpdatePriceTemplate(ctx, pt))

	got2, err := repo.GetPriceTemplate(ctx, testid.ID("pt-1"))
	require.NoError(t, err)
	assert.Equal(t, "Updated JPY", got2.Name)
	assert.True(t, decimal.RequireFromString("0.23").Equal(got2.ExchangeRate))

	// --- Delete ---
	require.NoError(t, repo.DeletePriceTemplate(ctx, testid.ID("pt-1")))

	// --- Get after delete -> error ---
	_, err = repo.GetPriceTemplate(ctx, testid.ID("pt-1"))
	assert.Error(t, err)
}

// ---------------------------------------------------------------------------
// Test: Pagination
// ---------------------------------------------------------------------------

func TestGroupBuyRepository_Pagination(t *testing.T) {
	db := pgtest.New(t)
	repo := NewGroupBuyRepository(db)
	ctx := context.Background()

	seedUser(t, db, testid.ID("u1"), "User 1", "u1@test.com")

	// Create 5 active groupbuys.
	for i := 1; i <= 5; i++ {
		id := testid.ID(fmt.Sprintf("pg-gb-%d", i))
		gb := &groupbuy.GroupBuy{
			ExchangeRate: decimal.RequireFromString("0.23"), SourceCurrency: "JPY",
			ID:        id,
			Title:     fmt.Sprintf("GB %d", i),
			CreatorID: testid.ID("u1"),
			Status:    groupbuy.GroupBuyStatusActive,
		}
		require.NoError(t, repo.Create(ctx, gb))
	}

	pageNow := time.Date(2026, 3, 1, 0, 0, 0, 0, time.UTC)

	// limit=2, offset=0 -> 2 results
	page1, total, err := repo.ListPublic(ctx, pageNow, 2, 0)
	require.NoError(t, err)
	assert.Len(t, page1, 2)
	assert.Equal(t, 5, total, "the total ignores the page")

	// limit=2, offset=2 -> 2 results
	page2, _, err := repo.ListPublic(ctx, pageNow, 2, 2)
	require.NoError(t, err)
	assert.Len(t, page2, 2)

	// limit=10, offset=10 -> 0 results
	pageEmpty, _, err := repo.ListPublic(ctx, pageNow, 10, 10)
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
}
