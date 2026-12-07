package postgres

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/hatsubosi/buygo/api/internal/domain/user"
	"github.com/hatsubosi/buygo/api/internal/testutil/pgtest"
	"github.com/hatsubosi/buygo/api/internal/testutil/testid"
)

func TestUserRepositoryIntegration(t *testing.T) {
	db := pgtest.New(t)
	repo := NewUserRepository(db)
	ctx := context.Background()

	t.Run("Create and Get User", func(t *testing.T) {
		u := &user.User{
			ID:                     testid.ID("user-1"),
			DisplayName:            "Test User",
			AvatarURL:              "https://example.test/a.png",
			Email:                  "test@example.com",
			Role:                   user.RoleUser,
			DefaultContactPlatform: "line",
			DefaultContactHandle:   "@test",
		}

		err := repo.Create(ctx, u)
		assert.NoError(t, err)

		fetched, err := repo.GetByID(ctx, testid.ID("user-1"))
		assert.NoError(t, err)
		assert.Equal(t, u.ID, fetched.ID)
		assert.Equal(t, u.DisplayName, fetched.DisplayName)
		assert.Equal(t, u.AvatarURL, fetched.AvatarURL)
		assert.Equal(t, u.Email, fetched.Email)
		assert.Equal(t, user.RoleUser, fetched.Role)
		assert.Equal(t, "line", fetched.DefaultContactPlatform)
		assert.Equal(t, "@test", fetched.DefaultContactHandle)
		assert.Nil(t, fetched.SuspendedAt)
		assert.False(t, fetched.CreatedAt.IsZero())

		fetchedEmail, err := repo.GetByEmail(ctx, "test@example.com")
		assert.NoError(t, err)
		assert.Equal(t, u.ID, fetchedEmail.ID)
	})

	t.Run("Update User", func(t *testing.T) {
		u, err := repo.GetByID(ctx, testid.ID("user-1"))
		require.NoError(t, err)

		u.DisplayName = "Updated Name"
		u.Role = user.RoleSysAdmin

		err = repo.Update(ctx, u)
		assert.NoError(t, err)

		fetched, err := repo.GetByID(ctx, testid.ID("user-1"))
		assert.NoError(t, err)
		assert.Equal(t, "Updated Name", fetched.DisplayName)
		assert.True(t, fetched.IsAdmin())
	})

	t.Run("Email is not unique", func(t *testing.T) {
		err := repo.Create(ctx, &user.User{ID: testid.ID("user-dup"), DisplayName: "Dup", Email: "test@example.com", Role: user.RoleUser})
		assert.NoError(t, err)
	})

	t.Run("List Users", func(t *testing.T) {
		require.NoError(t, repo.Create(ctx, &user.User{ID: testid.ID("user-2"), DisplayName: "Two", Role: user.RoleUser}))
		require.NoError(t, repo.Create(ctx, &user.User{ID: testid.ID("user-3"), DisplayName: "Three", Role: user.RoleOrganizer}))

		list, err := repo.List(ctx, 10, 0)
		assert.NoError(t, err)
		assert.Len(t, list, 4)

		paged, err := repo.List(ctx, 2, 1)
		assert.NoError(t, err)
		assert.Len(t, paged, 2)
	})

	t.Run("Errors handling", func(t *testing.T) {
		_, err := repo.GetByID(ctx, testid.ID("non-existent"))
		assert.ErrorIs(t, err, user.ErrNotFound)

		_, err = repo.GetByEmail(ctx, "nobody@example.com")
		assert.ErrorIs(t, err, user.ErrNotFound)
	})
}

func TestUserRepository_SuspendAndUnsuspend(t *testing.T) {
	db := pgtest.New(t)
	repo := NewUserRepository(db)
	ctx := context.Background()
	id := testid.ID("user-1")
	require.NoError(t, repo.Create(ctx, &user.User{ID: id, DisplayName: "One", Role: user.RoleUser}))

	at := time.Date(2026, 3, 4, 5, 6, 7, 0, time.UTC)
	require.NoError(t, repo.Suspend(ctx, id, at))
	got, err := repo.GetByID(ctx, id)
	require.NoError(t, err)
	require.NotNil(t, got.SuspendedAt)
	assert.True(t, at.Equal(*got.SuspendedAt))

	require.NoError(t, repo.Unsuspend(ctx, id))
	got, err = repo.GetByID(ctx, id)
	require.NoError(t, err)
	assert.Nil(t, got.SuspendedAt)

	assert.ErrorIs(t, repo.Suspend(ctx, testid.ID("nobody"), at), user.ErrNotFound)
	assert.ErrorIs(t, repo.Unsuspend(ctx, testid.ID("nobody")), user.ErrNotFound)
}
