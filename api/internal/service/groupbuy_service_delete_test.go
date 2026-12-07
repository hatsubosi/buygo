package service_test

import (
	"time"

	"context"
	"testing"

	"github.com/hatsubosi/buygo/api/internal/adapter/repository/postgres"
	"github.com/hatsubosi/buygo/api/internal/domain/groupbuy"
	"github.com/hatsubosi/buygo/api/internal/domain/user"
	"github.com/hatsubosi/buygo/api/internal/service"
	"github.com/hatsubosi/buygo/api/internal/testutil/fixtures"
	"github.com/hatsubosi/buygo/api/internal/testutil/pgtest"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestGroupBuyService_DeleteProduct(t *testing.T) {
	db := pgtest.New(t)
	repo := postgres.NewGroupBuyRepository(db)
	svc := service.NewGroupBuyService(repo, time.Now)

	creatorID := fixtures.ID("creator-1")
	gbID := fixtures.ID("gb-1")
	prodID := fixtures.ID("prod-1")

	// Prepare data
	ctx := context.Background()
	creatorCtx := fixtures.AuthContext(fixtures.User(t, db, "creator-1", user.RoleOrganizer))
	otherCtx := fixtures.AuthContext(fixtures.User(t, db, "other-user", user.RoleUser))
	_ = repo.Create(ctx, &groupbuy.GroupBuy{
		ExchangeRate: dec("0.23"), SourceCurrency: "JPY",
		ID:        gbID,
		Title:     "Delete test",
		CreatorID: creatorID,
		Status:    groupbuy.GroupBuyStatusDraft,
	})
	_ = repo.AddProduct(ctx, &groupbuy.Product{
		ID:         prodID,
		GroupBuyID: gbID,
		Name:       "Test Product",
	})

	t.Run("Unauthorized", func(t *testing.T) {
		err := svc.DeleteProduct(context.Background(), gbID, prodID)
		assert.ErrorIs(t, err, service.ErrUnauthorized)
	})

	t.Run("PermissionDenied", func(t *testing.T) {
		err := svc.DeleteProduct(otherCtx, gbID, prodID)
		assert.ErrorIs(t, err, service.ErrPermissionDenied)
	})

	t.Run("Success", func(t *testing.T) {
		err := svc.DeleteProduct(creatorCtx, gbID, prodID)
		require.NoError(t, err)

		// Verify deletion
		gb, _ := repo.GetByID(ctx, gbID)
		found := false
		for _, p := range gb.Products {
			if p.ID == prodID {
				found = true
				break
			}
		}
		assert.False(t, found)
	})

	t.Run("GroupBuyNotFound", func(t *testing.T) {
		err := svc.DeleteProduct(creatorCtx, "nonexistent", prodID)
		assert.Error(t, err)
	})
}
