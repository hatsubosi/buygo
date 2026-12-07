package postgres

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/shopspring/decimal"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/hatsubosi/buygo/api/internal/domain/groupbuy"
	"github.com/hatsubosi/buygo/api/internal/domain/user"
	"github.com/hatsubosi/buygo/api/internal/testutil/pgtest"
	"github.com/hatsubosi/buygo/api/internal/testutil/testid"
)

func TestGroupBuyRepositoryIntegration(t *testing.T) {
	db := pgtest.New(t)

	userRepo := NewUserRepository(db)
	repo := NewGroupBuyRepository(db)
	ctx := context.Background()

	// Seed user data to satisfy foreign keys
	admin := &user.User{ID: testid.ID("admin-1"), DisplayName: "Admin", Email: "admin1@test.com", Role: user.RoleSysAdmin}
	creator := &user.User{ID: testid.ID("creator-1"), DisplayName: "Creator", Email: "creator1@test.com", Role: user.RoleOrganizer}
	manager := &user.User{ID: testid.ID("manager-1"), DisplayName: "Manager", Email: "manager1@test.com", Role: user.RoleUser}

	err := userRepo.Create(ctx, admin)
	require.NoError(t, err)
	err = userRepo.Create(ctx, creator)
	require.NoError(t, err)
	err = userRepo.Create(ctx, manager)
	require.NoError(t, err)

	t.Run("Create and Get GroupBuy", func(t *testing.T) {
		gb := &groupbuy.GroupBuy{
			ExchangeRate: decimal.RequireFromString("0.23"), SourceCurrency: "JPY",
			ID:          testid.ID("gb-1"),
			Title:       "Test GB",
			Description: "Dest",
			CreatorID:   creator.ID,
			ManagerIDs:  []string{manager.ID},
			Status:      groupbuy.GroupBuyStatusDraft,
			Products: []*groupbuy.Product{
				{
					ID:            testid.ID("prod-1"),
					Name:          "Test Product 1",
					PriceOriginal: decimal.RequireFromString("100"), // Use PriceOriginal
					Specs: []*groupbuy.ProductSpec{
						{ID: testid.ID("spec-1"), Name: "Red"}, // No PriceAdjustment in domain model
					},
				},
			},
		}

		err := repo.Create(ctx, gb)
		assert.NoError(t, err)

		fetched, err := repo.GetByID(ctx, testid.ID("gb-1"))
		require.NoError(t, err)

		assert.Equal(t, "Test GB", fetched.Title)
		assert.Equal(t, creator.ID, fetched.CreatorID)
		assert.Len(t, fetched.Managers, 1)
		assert.Equal(t, manager.ID, fetched.Managers[0].ID)

		assert.Len(t, fetched.Products, 1)
		assert.Equal(t, "Test Product 1", fetched.Products[0].Name)
		assert.Len(t, fetched.Products[0].Specs, 1)
		assert.Equal(t, "Red", fetched.Products[0].Specs[0].Name)
	})

	t.Run("List GroupBuys - Public Flow", func(t *testing.T) {
		gbPublic := &groupbuy.GroupBuy{ExchangeRate: decimal.RequireFromString("0.23"), SourceCurrency: "JPY", ID: testid.ID("gb-2"), Title: "Pub 1", CreatorID: creator.ID, Status: groupbuy.GroupBuyStatusActive}
		gbPublicEnded := &groupbuy.GroupBuy{ExchangeRate: decimal.RequireFromString("0.23"), SourceCurrency: "JPY", ID: testid.ID("gb-3"), Title: "Pub 2", CreatorID: creator.ID, Status: groupbuy.GroupBuyStatusEnded}
		gbDraft := &groupbuy.GroupBuy{ExchangeRate: decimal.RequireFromString("0.23"), SourceCurrency: "JPY", ID: testid.ID("gb-4"), Title: "Draft 1", CreatorID: creator.ID, Status: groupbuy.GroupBuyStatusDraft}

		repo.Create(ctx, gbPublic)
		repo.Create(ctx, gbPublicEnded)
		repo.Create(ctx, gbDraft)

		// The public list holds only open and closed group buys.
		publicList, total, err := repo.ListPublic(ctx, time.Date(2026, 3, 1, 0, 0, 0, 0, time.UTC), 10, 0)
		assert.NoError(t, err)
		assert.Equal(t, 2, total)
		assert.Len(t, publicList, 2)
		for _, g := range publicList {
			assert.Contains(t, []int{int(groupbuy.GroupBuyStatusActive), int(groupbuy.GroupBuyStatusEnded)}, int(g.Status))
		}

		// The sysadmin list holds all of them, gb-1 included.
		adminList, total, err := repo.ListAll(ctx, "", 10, 0)
		assert.NoError(t, err)
		assert.Equal(t, 4, total)
		assert.Len(t, adminList, 4)

		// The creator runs all four; the manager only gb-1.
		creatorList, total, err := repo.ListManaged(ctx, creator.ID, false, 10, 0)
		assert.NoError(t, err)
		assert.Equal(t, 4, total)
		assert.Len(t, creatorList, 4)
		managerList, _, err := repo.ListManaged(ctx, manager.ID, false, 10, 0)
		assert.NoError(t, err)
		require.Len(t, managerList, 1)
		assert.Equal(t, testid.ID("gb-1"), managerList[0].GroupBuy.ID)
	})

	t.Run("UpdateSettings", func(t *testing.T) {
		id := testid.ID("gb-1")
		home := testid.ID("pickup-home")
		updated, err := repo.UpdateSettings(ctx, id, func(_ groupbuy.SettingsTx, gb *groupbuy.GroupBuy) (*groupbuy.GroupBuy, error) {
			gb.Title = "Updated GB"
			gb.Description = "New Desc"
			gb.PickupOptions = []*groupbuy.PickupOption{
				{ID: home, Type: groupbuy.PickupTypeHome, Fee: 100, InfoMode: groupbuy.PickupInfoModeCollect, Note: "限雙北"},
			}
			gb.Products[0].PriceFinal = 42
			return gb, nil
		})
		require.NoError(t, err)
		assert.Equal(t, "Updated GB", updated.Title)

		fetched, err := repo.GetByID(ctx, id)
		require.NoError(t, err)
		assert.Equal(t, "New Desc", fetched.Description)
		require.Len(t, fetched.PickupOptions, 1)
		assert.Equal(t, home, fetched.PickupOptions[0].ID)
		assert.Equal(t, "限雙北", fetched.PickupOptions[0].Note)
		assert.Equal(t, int64(42), fetched.Products[0].PriceFinal)

		// Options not kept are deleted; a kept one is updated in place.
		_, err = repo.UpdateSettings(ctx, id, func(_ groupbuy.SettingsTx, gb *groupbuy.GroupBuy) (*groupbuy.GroupBuy, error) {
			gb.PickupOptions[0].Fee = 150
			gb.PickupOptions = append(gb.PickupOptions, &groupbuy.PickupOption{ID: testid.ID("pickup-self"), Type: groupbuy.PickupTypeSelf, InfoMode: groupbuy.PickupInfoModeCollect})
			return gb, nil
		})
		require.NoError(t, err)
		_, err = repo.UpdateSettings(ctx, id, func(_ groupbuy.SettingsTx, gb *groupbuy.GroupBuy) (*groupbuy.GroupBuy, error) {
			require.Len(t, gb.PickupOptions, 2)
			assert.Equal(t, groupbuy.PickupTypeSelf, gb.PickupOptions[0].Type, "self pickup first")
			gb.PickupOptions = gb.PickupOptions[1:]
			return gb, nil
		})
		require.NoError(t, err)
		fetched, err = repo.GetByID(ctx, id)
		require.NoError(t, err)
		require.Len(t, fetched.PickupOptions, 1)
		assert.Equal(t, home, fetched.PickupOptions[0].ID)
		assert.Equal(t, int64(150), fetched.PickupOptions[0].Fee)

		// An error from change writes nothing.
		stop := errors.New("stop")
		_, err = repo.UpdateSettings(ctx, id, func(_ groupbuy.SettingsTx, gb *groupbuy.GroupBuy) (*groupbuy.GroupBuy, error) {
			return nil, stop
		})
		require.ErrorIs(t, err, stop)
		fetched, err = repo.GetByID(ctx, id)
		require.NoError(t, err)
		assert.Equal(t, "Updated GB", fetched.Title)

		_, err = repo.UpdateSettings(ctx, testid.ID("no-such-gb"), func(_ groupbuy.SettingsTx, gb *groupbuy.GroupBuy) (*groupbuy.GroupBuy, error) {
			t.Fatal("change must not run for a missing group buy")
			return gb, nil
		})
		require.Error(t, err)
	})
}

// A foreign key that still points at a deleted group buy is a failed
// precondition for the caller, not an internal error (algorithms.md, layer 1).
func TestIsForeignKeyViolation(t *testing.T) {
	db := pgtest.New(t)
	err := db.Exec(`INSERT INTO group_buy_managers (group_buy_id, user_id) VALUES (?, ?)`,
		testid.ID("no-such-gb"), testid.ID("no-such-user")).Error
	require.Error(t, err)
	assert.True(t, isForeignKeyViolation(err))
	assert.False(t, isForeignKeyViolation(errors.New("other")))
	assert.False(t, isForeignKeyViolation(nil))
}
