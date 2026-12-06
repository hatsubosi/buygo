package postgres_test

import (
	"context"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/hatsubosi/buygo/api/internal/adapter/repository/postgres"
	"github.com/hatsubosi/buygo/api/internal/domain/groupbuy"
	"github.com/hatsubosi/buygo/api/internal/domain/user"
	"github.com/hatsubosi/buygo/api/internal/testutil/fixtures"
	"github.com/hatsubosi/buygo/api/internal/testutil/pgtest"
)

// A group buy read back from the database carries its managers in both
// ManagerIDs and Managers. Saving it after changing ManagerIDs must store
// ManagerIDs, not merge the stale Managers back in.
func TestGroupBuyRepository_UpdateRemovesManagerDroppedFromManagerIDs(t *testing.T) {
	db := pgtest.New(t)
	repo := postgres.NewGroupBuyRepository(db)
	ctx := context.Background()
	creator := fixtures.User(t, db, "creator-1", user.UserRoleCreator)
	keep := fixtures.User(t, db, "manager-keep", user.UserRoleUser)
	drop := fixtures.User(t, db, "manager-drop", user.UserRoleUser)

	require.NoError(t, repo.Create(ctx, &groupbuy.GroupBuy{
		ID: "gb-1", Title: "GB", CreatorID: creator.ID,
		ManagerIDs: []string{keep.ID, drop.ID},
		Status:     groupbuy.GroupBuyStatusDraft,
	}))

	gb, err := repo.GetByID(ctx, "gb-1")
	require.NoError(t, err)
	require.Len(t, gb.Managers, 2)

	gb.ManagerIDs = []string{keep.ID}
	require.NoError(t, repo.Update(ctx, gb))

	got, err := repo.GetByID(ctx, "gb-1")
	require.NoError(t, err)
	assert.ElementsMatch(t, []string{keep.ID}, got.ManagerIDs)
}
