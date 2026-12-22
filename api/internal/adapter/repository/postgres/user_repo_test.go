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
		require.NoError(t, repo.SetRole(ctx, u.ID, user.RoleSysAdmin))

		fetched, err := repo.GetByID(ctx, testid.ID("user-1"))
		assert.NoError(t, err)
		assert.Equal(t, "Updated Name", fetched.DisplayName)
		assert.True(t, fetched.IsAdmin())
	})

	t.Run("Email is not unique", func(t *testing.T) {
		err := repo.Create(ctx, &user.User{ID: testid.ID("user-dup"), DisplayName: "Dup", Email: "test@example.com", Role: user.RoleUser})
		assert.NoError(t, err)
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

// The profile page writes the name and the default contact and nothing else:
// what changed since the row was read stays (NT-03).
func TestRule_NT03_ProfileSaveWritesOnlyNameAndContact(t *testing.T) {
	db := pgtest.New(t)
	repo := NewUserRepository(db)
	ctx := context.Background()
	id := testid.ID("nt03")
	require.NoError(t, repo.Create(ctx, &user.User{ID: id, DisplayName: "old", Email: "old@example.com", Role: user.RoleUser}))
	stale, err := repo.GetByID(ctx, id)
	require.NoError(t, err)

	require.NoError(t, db.Exec(`UPDATE users SET email = 'new@example.com', avatar_url = 'https://example.com/a', role = 'organizer', suspended_at = now() WHERE id = ?`, id).Error)
	stale.DisplayName = "new"
	stale.DefaultContactPlatform, stale.DefaultContactHandle = "line", "@me"
	require.NoError(t, repo.Update(ctx, stale))

	got, err := repo.GetByID(ctx, id)
	require.NoError(t, err)
	assert.Equal(t, "new", got.DisplayName)
	assert.Equal(t, "line", got.DefaultContactPlatform)
	assert.Equal(t, "@me", got.DefaultContactHandle)
	assert.Equal(t, "new@example.com", got.Email)
	assert.Equal(t, "https://example.com/a", got.AvatarURL)
	assert.Equal(t, user.RoleOrganizer, got.Role)
	assert.NotNil(t, got.SuspendedAt)
}
