package service_test

import (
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

func TestGroupBuyService_PriceTemplate_AccessControl(t *testing.T) {
	db := pgtest.New(t)
	repo := postgres.NewGroupBuyRepository(db)
	svc := service.NewGroupBuyService(repo)

	adminCtx := fixtures.AuthContext(fixtures.User(t, db, "admin", user.UserRoleSysAdmin))
	creatorCtx := fixtures.AuthContext(fixtures.User(t, db, "creator", user.UserRoleCreator))
	userCtx := fixtures.AuthContext(fixtures.User(t, db, "user", user.UserRoleUser))
	anonCtx := context.Background()

	// Create: Admin Only
	t.Run("Create Access", func(t *testing.T) {
		_, err := svc.CreatePriceTemplate(anonCtx, "T1", "USD", 1.0, nil)
		assert.ErrorIs(t, err, service.ErrUnauthorized)

		_, err = svc.CreatePriceTemplate(creatorCtx, "T1", "USD", 1.0, nil)
		assert.ErrorIs(t, err, service.ErrPermissionDenied)

		pt, err := svc.CreatePriceTemplate(adminCtx, "T1", "USD", 1.0, nil)
		require.NoError(t, err)
		assert.NotEmpty(t, pt.ID)
	})

	// List/Get: Creator + SysAdmin
	t.Run("List Access", func(t *testing.T) {
		_, err := svc.ListPriceTemplates(anonCtx)
		assert.ErrorIs(t, err, service.ErrUnauthorized)

		_, err = svc.ListPriceTemplates(userCtx)
		assert.ErrorIs(t, err, service.ErrPermissionDenied)

		list, err := svc.ListPriceTemplates(creatorCtx)
		require.NoError(t, err)
		assert.Len(t, list, 1) // One created via admin above
	})

	t.Run("Get Access", func(t *testing.T) {
		pt, err := svc.CreatePriceTemplate(adminCtx, "ReadMe", "JPY", 0.2, nil)
		require.NoError(t, err)

		_, err = svc.GetPriceTemplate(anonCtx, pt.ID)
		assert.ErrorIs(t, err, service.ErrUnauthorized)

		_, err = svc.GetPriceTemplate(userCtx, pt.ID)
		assert.ErrorIs(t, err, service.ErrPermissionDenied)

		got, err := svc.GetPriceTemplate(creatorCtx, pt.ID)
		require.NoError(t, err)
		assert.Equal(t, pt.ID, got.ID)
	})

	// Update: Admin Only
	t.Run("Update Access", func(t *testing.T) {
		pt, _ := svc.CreatePriceTemplate(adminCtx, "ToUpdate", "USD", 1.0, nil)

		_, err := svc.UpdatePriceTemplate(anonCtx, pt.ID, "NewName", "", 0, nil)
		assert.ErrorIs(t, err, service.ErrUnauthorized)

		_, err = svc.UpdatePriceTemplate(creatorCtx, pt.ID, "NewName", "", 0, nil)
		assert.ErrorIs(t, err, service.ErrPermissionDenied)

		updated, err := svc.UpdatePriceTemplate(adminCtx, pt.ID, "NewName", "", 2.0, nil)
		require.NoError(t, err)
		assert.Equal(t, "NewName", updated.Name)
		assert.Equal(t, 2.0, updated.ExchangeRate)
	})

	// Delete: Admin Only
	t.Run("Delete Access", func(t *testing.T) {
		pt, _ := svc.CreatePriceTemplate(adminCtx, "ToDelete", "USD", 1.0, nil)

		err := svc.DeletePriceTemplate(anonCtx, pt.ID)
		assert.ErrorIs(t, err, service.ErrUnauthorized)

		err = svc.DeletePriceTemplate(creatorCtx, pt.ID)
		assert.ErrorIs(t, err, service.ErrPermissionDenied)

		err = svc.DeletePriceTemplate(adminCtx, pt.ID)
		require.NoError(t, err)

		// Verify deletion
		_, err = svc.GetPriceTemplate(adminCtx, pt.ID)
		assert.Error(t, err) // Expect not found
	})
}

func TestGroupBuyService_PriceTemplate_CRUD(t *testing.T) {
	db := pgtest.New(t)
	repo := postgres.NewGroupBuyRepository(db)
	svc := service.NewGroupBuyService(repo)
	ctx := fixtures.AuthContext(fixtures.User(t, db, "admin", user.UserRoleSysAdmin))

	// 1. Create
	rounding := &groupbuy.RoundingConfig{Method: groupbuy.RoundingMethodCeil, Digit: 1}
	pt, err := svc.CreatePriceTemplate(ctx, "Standard JPY", "JPY", 0.25, rounding)
	require.NoError(t, err)
	assert.Equal(t, "Standard JPY", pt.Name)
	assert.Equal(t, "JPY", pt.SourceCurrency)
	assert.Equal(t, 0.25, pt.ExchangeRate)
	assert.Equal(t, groupbuy.RoundingMethodCeil, pt.Rounding.Method)

	// 2. Get
	fetched, err := svc.GetPriceTemplate(ctx, pt.ID)
	require.NoError(t, err)
	assert.Equal(t, pt.ID, fetched.ID)
	assert.Equal(t, pt.Name, fetched.Name)

	// 3. List
	pt2, _ := svc.CreatePriceTemplate(ctx, "Another", "USD", 1.0, nil)
	list, err := svc.ListPriceTemplates(ctx)
	require.NoError(t, err)
	assert.Len(t, list, 2)
	assert.Contains(t, []string{list[0].ID, list[1].ID}, pt.ID)
	assert.Contains(t, []string{list[0].ID, list[1].ID}, pt2.ID)

	// 4. Update
	updated, err := svc.UpdatePriceTemplate(ctx, pt.ID, "Updated JPY", "", 0.26, nil)
	require.NoError(t, err)
	assert.Equal(t, "Updated JPY", updated.Name)
	assert.Equal(t, 0.26, updated.ExchangeRate)
	assert.Equal(t, "JPY", updated.SourceCurrency) // Unchanged
	// Rounding should remain if nil passed?
	// The implementation checks `if rounding != nil { pt.Rounding = rounding }`
	// So passing nil should keep old rounding.
	assert.Equal(t, groupbuy.RoundingMethodCeil, updated.Rounding.Method)

	// 5. Delete
	err = svc.DeletePriceTemplate(ctx, pt.ID)
	require.NoError(t, err)

	listAfter, err := svc.ListPriceTemplates(ctx)
	require.NoError(t, err)
	assert.Len(t, listAfter, 1)
	assert.Equal(t, pt2.ID, listAfter[0].ID)
}
