package service_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/hatsubosi/buygo/api/internal/adapter/repository/postgres"
	"github.com/hatsubosi/buygo/api/internal/domain/groupbuy"
	"github.com/hatsubosi/buygo/api/internal/domain/user"
	"github.com/hatsubosi/buygo/api/internal/service"
	"github.com/hatsubosi/buygo/api/internal/testutil/fixtures"
	"github.com/hatsubosi/buygo/api/internal/testutil/pgtest"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// --- AddProduct ---

func TestAddProduct_AccessControl(t *testing.T) {
	db := pgtest.New(t)
	repo := postgres.NewGroupBuyRepository(db)
	svc := service.NewGroupBuyService(repo, time.Now)

	creatorCtx := fixtures.AuthContext(fixtures.User(t, db, "creator-1", user.RoleOrganizer))
	userCtx := fixtures.AuthContext(fixtures.User(t, db, "user-1", user.RoleUser))
	anonCtx := context.Background()

	gb := createGB(t, svc, creatorCtx, "0.23", groupbuy.RoundingConfig{Method: groupbuy.RoundingMethodCeil})

	// Anon → denied
	_, err := svc.AddProduct(anonCtx, gb.ID, "Prod", dec("100"), nil, nil)
	assert.True(t, errors.Is(err, service.ErrUnauthorized))

	// User → denied
	_, err = svc.AddProduct(userCtx, gb.ID, "Prod", dec("100"), nil, nil)
	assert.True(t, errors.Is(err, service.ErrPermissionDenied))

	// Manager → success
	prod, err := svc.AddProduct(creatorCtx, gb.ID, "Widget", dec("1000"), nil, []string{"Red", "Blue"})
	require.NoError(t, err)
	assert.Equal(t, "Widget", prod.Name)
	assert.NotEmpty(t, prod.ID)
}

func TestAddProduct_DefaultsFromGroupBuy(t *testing.T) {
	db := pgtest.New(t)
	repo := postgres.NewGroupBuyRepository(db)
	svc := service.NewGroupBuyService(repo, time.Now)

	creatorCtx := fixtures.AuthContext(fixtures.User(t, db, "creator-1", user.RoleOrganizer))
	// GroupBuy has rate 0.23 and rounding Floor/Ones
	gb := createGB(t, svc, creatorCtx, "0.23", groupbuy.RoundingConfig{Method: groupbuy.RoundingMethodFloor})

	// AddProduct with no rate → inherits from group buy (stays nil)
	prod, err := svc.AddProduct(creatorCtx, gb.ID, "Gadget", dec("100"), nil, nil)
	require.NoError(t, err)
	assert.Nil(t, prod.ExchangeRate)
	assert.Equal(t, int64(23), prod.PriceFinal) // 100 * 0.23 = 23 (Floor, Ones)
}

func TestAddProduct_SpecGeneration(t *testing.T) {
	db := pgtest.New(t)
	repo := postgres.NewGroupBuyRepository(db)
	svc := service.NewGroupBuyService(repo, time.Now)

	creatorCtx := fixtures.AuthContext(fixtures.User(t, db, "creator-1", user.RoleOrganizer))
	gb := createGB(t, svc, creatorCtx, "0.23", groupbuy.RoundingConfig{Method: groupbuy.RoundingMethodCeil})

	prod, err := svc.AddProduct(creatorCtx, gb.ID, "Item", dec("100"), ptr(dec("1.0")), []string{"S", "M", "", "L"})
	require.NoError(t, err)
	// Empty spec name "" should be skipped
	assert.Len(t, prod.Specs, 3)
	assert.Equal(t, "S", prod.Specs[0].Name)
	assert.Equal(t, "M", prod.Specs[1].Name)
	assert.Equal(t, "L", prod.Specs[2].Name)
	// Each spec should have product ID set
	for _, s := range prod.Specs {
		assert.Equal(t, prod.ID, s.ProductID)
		assert.NotEmpty(t, s.ID)
	}
}

// createGB creates a draft JPY group buy as ctx's user and returns it.
func createGB(t *testing.T, svc *service.GroupBuyService, ctx context.Context, rate string, rounding groupbuy.RoundingConfig) *groupbuy.GroupBuy {
	t.Helper()
	v, err := svc.CreateGroupBuy(ctx, service.GroupBuySettingsInput{Title: "GB", SourceCurrency: "JPY", ExchangeRate: rate, Rounding: &rounding})
	require.NoError(t, err)
	return v.GroupBuy
}
