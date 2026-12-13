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
// Test: Template CRUD
// ---------------------------------------------------------------------------

func TestGroupBuyRepository_RateRoundingTemplateCRUD(t *testing.T) {
	db := pgtest.New(t)
	repo := NewGroupBuyRepository(db)
	ctx := context.Background()
	at := time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)

	empty, _, err := repo.ListRateRoundingTemplates(ctx, 50, 0)
	require.NoError(t, err)
	assert.Empty(t, empty)

	tpl := &groupbuy.RateRoundingTemplate{
		ID: testid.ID("rt-1"), Name: "JPY Template", SourceCurrency: "JPY",
		ExchangeRate: decimal.RequireFromString("0.22"),
		Rounding:     groupbuy.RoundingConfig{Method: groupbuy.RoundingMethodRound, Digit: 1},
		CreatedAt:    at,
	}
	require.NoError(t, repo.CreateRateRoundingTemplate(ctx, tpl))
	later := *tpl
	later.ID, later.Name, later.CreatedAt = testid.ID("rt-2"), "Later", at.Add(time.Hour)
	require.NoError(t, repo.CreateRateRoundingTemplate(ctx, &later))

	list, _, err := repo.ListRateRoundingTemplates(ctx, 50, 0)
	require.NoError(t, err)
	require.Len(t, list, 2)
	assert.Equal(t, "JPY Template", list[0].Name)
	assert.True(t, decimal.RequireFromString("0.22").Equal(list[0].ExchangeRate))
	assert.Equal(t, tpl.Rounding, list[0].Rounding)
	assert.Equal(t, "Later", list[1].Name)

	changed := *tpl
	changed.Name, changed.ExchangeRate = "Updated", decimal.RequireFromString("0.23")
	changed.Rounding = groupbuy.RoundingConfig{Method: groupbuy.RoundingMethodCeil}
	changed.CreatedAt = at.Add(24 * time.Hour) // an update does not move it
	require.NoError(t, repo.UpdateRateRoundingTemplate(ctx, &changed))
	list, _, err = repo.ListRateRoundingTemplates(ctx, 50, 0)
	require.NoError(t, err)
	assert.Equal(t, "Updated", list[0].Name)
	assert.True(t, decimal.RequireFromString("0.23").Equal(list[0].ExchangeRate))
	assert.Equal(t, groupbuy.RoundingMethodCeil, list[0].Rounding.Method)
	assert.True(t, at.Equal(list[0].CreatedAt))

	missing := &groupbuy.RateRoundingTemplate{ID: testid.ID("none"), Name: "x", SourceCurrency: "JPY", ExchangeRate: decimal.NewFromInt(1)}
	assert.ErrorIs(t, repo.UpdateRateRoundingTemplate(ctx, missing), domainerr.ErrNotFound)
	assert.ErrorIs(t, repo.DeleteRateRoundingTemplate(ctx, testid.ID("none")), domainerr.ErrNotFound)

	require.NoError(t, repo.DeleteRateRoundingTemplate(ctx, tpl.ID))
	list, _, err = repo.ListRateRoundingTemplates(ctx, 50, 0)
	require.NoError(t, err)
	assert.Len(t, list, 1)
}

func TestGroupBuyRepository_SpecTemplateCRUD(t *testing.T) {
	db := pgtest.New(t)
	repo := NewGroupBuyRepository(db)
	ctx := context.Background()
	at := time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)

	tpl := &groupbuy.SpecTemplate{ID: testid.ID("st-1"), Name: "Shoes", SpecNames: []string{"39", "40"}, CreatedAt: at}
	require.NoError(t, repo.CreateSpecTemplate(ctx, tpl))
	require.NoError(t, repo.CreateSpecTemplate(ctx, &groupbuy.SpecTemplate{ID: testid.ID("st-2"), Name: "Tops", SpecNames: []string{"S"}, CreatedAt: at.Add(time.Hour)}))

	list, _, err := repo.ListSpecTemplates(ctx, 50, 0)
	require.NoError(t, err)
	require.Len(t, list, 2)
	assert.Equal(t, []string{"39", "40"}, list[0].SpecNames)
	assert.Equal(t, "Tops", list[1].Name)

	changed := *tpl
	changed.Name, changed.SpecNames = "Boots", []string{"41"}
	require.NoError(t, repo.UpdateSpecTemplate(ctx, &changed))
	list, _, err = repo.ListSpecTemplates(ctx, 50, 0)
	require.NoError(t, err)
	assert.Equal(t, "Boots", list[0].Name)
	assert.Equal(t, []string{"41"}, list[0].SpecNames)

	assert.ErrorIs(t, repo.UpdateSpecTemplate(ctx, &groupbuy.SpecTemplate{ID: testid.ID("none"), Name: "x"}), domainerr.ErrNotFound)
	assert.ErrorIs(t, repo.DeleteSpecTemplate(ctx, testid.ID("none")), domainerr.ErrNotFound)
	require.NoError(t, repo.DeleteSpecTemplate(ctx, tpl.ID))
	list, _, err = repo.ListSpecTemplates(ctx, 50, 0)
	require.NoError(t, err)
	assert.Len(t, list, 1)
}

func TestGroupBuyRepository_ManagesAnything(t *testing.T) {
	db := pgtest.New(t)
	repo := NewGroupBuyRepository(db)
	ctx := context.Background()
	creator, nobody := struct{ ID string }{testid.ID("creator")}, struct{ ID string }{testid.ID("nobody")}
	seedUser(t, db, creator.ID, "Creator", "creator@example.test")
	seedUser(t, db, nobody.ID, "Nobody", "nobody@example.test")

	got, err := repo.ManagesAnything(ctx, creator.ID)
	require.NoError(t, err)
	assert.False(t, got)
	require.NoError(t, db.Exec(`INSERT INTO group_buys (id, creator_id, title, source_currency, exchange_rate) VALUES (?, ?, 't', 'JPY', 1)`,
		testid.ID("gb-m"), creator.ID).Error)
	got, err = repo.ManagesAnything(ctx, creator.ID)
	require.NoError(t, err)
	assert.True(t, got)
	got, err = repo.ManagesAnything(ctx, nobody.ID)
	require.NoError(t, err)
	assert.False(t, got)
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
