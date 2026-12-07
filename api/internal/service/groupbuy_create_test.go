package service_test

import (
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

func TestGroupBuyService_CreateGroupBuy_FullPayload(t *testing.T) {
	db := pgtest.New(t)
	repo := postgres.NewGroupBuyRepository(db)
	svc := service.NewGroupBuyService(repo)

	creatorCtx := fixtures.AuthContext(fixtures.User(t, db, "creator-1", user.RoleOrganizer))
	fixtures.User(t, db, "manager-2", user.RoleOrganizer)

	// Define full payload
	title := "Full Group Buy"
	desc := "With products and settings"
	products := []*groupbuy.Product{
		{
			Name:          "Product A",
			PriceOriginal: dec("1000"),
			ExchangeRate:  ptr(dec("0.25")), // Explicit rate
		},
		{
			Name:          "Product B",
			PriceOriginal: dec("2000"),
			// No rate, should use GB default
		},
	}
	rounding := &groupbuy.RoundingConfig{Method: groupbuy.RoundingMethodCeil, Digit: 1}
	deadline := time.Now().Add(24 * time.Hour)
	shippingConfigs := []*groupbuy.ShippingConfig{
		{Name: "Delivery", Price: 500},
	}
	managerIDs := []string{fixtures.ID("manager-2")}

	// CALL SERVICE - This signature will change
	// Intentionally defining variables to pass to the new signature
	exchangeRate := dec("0.23")
	coverImage := "http://cover.jpg"
	sourceCurrency := "USD"

	gb, err := svc.CreateGroupBuy(creatorCtx, title, desc, products, coverImage, &deadline, shippingConfigs, managerIDs, exchangeRate, rounding, sourceCurrency)

	assert.NoError(t, err)
	assert.NotNil(t, gb)
	assert.Equal(t, title, gb.Title)
	assert.Equal(t, desc, gb.Description)
	assert.Equal(t, groupbuy.GroupBuyStatusDraft, gb.Status)
	assert.True(t, exchangeRate.Equal(gb.ExchangeRate))
	assert.Equal(t, sourceCurrency, gb.SourceCurrency)
	assert.Equal(t, rounding, gb.Rounding)
	assert.WithinDuration(t, deadline, *gb.Deadline, time.Second)
	assert.Equal(t, "http://cover.jpg", gb.CoverImage)

	// Check Managers
	assert.Contains(t, gb.ManagerIDs, fixtures.ID("creator-1")) // Creator always added
	assert.Contains(t, gb.ManagerIDs, fixtures.ID("manager-2")) // Additional manager

	// Check Shipping
	assert.Len(t, gb.ShippingConfigs, 1)
	assert.Equal(t, "Delivery", gb.ShippingConfigs[0].Name)

	// Check Products
	assert.Len(t, gb.Products, 2)

	pA := gb.Products[0]
	assert.Equal(t, "Product A", pA.Name)
	require.NotNil(t, pA.ExchangeRate)
	assert.True(t, dec("0.25").Equal(*pA.ExchangeRate))
	// Price calculation check: 1000 * 0.25 = 250. Rounding Ceil, Digit 1 (Tens). 250 -> 250.

	pB := gb.Products[1]
	assert.Equal(t, "Product B", pB.Name)
	assert.Nil(t, pB.ExchangeRate) // Inherited: stays nil, effective rate is the group buy's
}
