package postgres

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/hatsubosi/buygo/api/internal/domain/domainerr"
	"github.com/hatsubosi/buygo/api/internal/domain/user"
	"github.com/hatsubosi/buygo/api/internal/testutil/pgtest"
	"github.com/hatsubosi/buygo/api/internal/testutil/testid"
)

func TestUserAdminRepository(t *testing.T) {
	db := pgtest.New(t)
	ctx := context.Background()
	users := NewUserRepository(db)
	repo := NewUserAdminRepository(db)
	mk := func(name string, role user.Role) string {
		id := testid.ID(name)
		require.NoError(t, users.Create(ctx, &user.User{ID: id, DisplayName: name, Role: role, CreatedAt: time.Now()}))
		return id
	}
	admin, target := mk("admin", user.RoleSysAdmin), mk("target", user.RoleUser)
	plain := mk("plain", user.RoleUser)

	t.Run("SetRole returns the changed user", func(t *testing.T) {
		got, err := repo.SetRole(ctx, admin, target, user.RoleOrganizer, time.Now())
		require.NoError(t, err)
		assert.Equal(t, user.RoleOrganizer, got.User.Role)
	})

	t.Run("refusals change nothing", func(t *testing.T) {
		_, err := repo.SetRole(ctx, admin, admin, user.RoleUser, time.Now())
		assert.ErrorIs(t, err, domainerr.ErrSelfChange)
		_, err = repo.SetSuspended(ctx, admin, admin, nil)
		assert.ErrorIs(t, err, domainerr.ErrSelfChange)
		_, err = repo.SetRole(ctx, plain, target, user.RoleUser, time.Now())
		assert.ErrorIs(t, err, domainerr.ErrPermissionDenied, "the actor must be a sysadmin")
		_, err = repo.SetRole(ctx, testid.ID("ghost"), target, user.RoleUser, time.Now())
		assert.ErrorIs(t, err, domainerr.ErrPermissionDenied, "a missing actor is no sysadmin")
		_, err = repo.SetRole(ctx, admin, testid.ID("ghost"), user.RoleUser, time.Now())
		assert.ErrorIs(t, err, domainerr.ErrNotFound)
		_, err = repo.SetSuspended(ctx, admin, testid.ID("ghost"), nil)
		assert.ErrorIs(t, err, domainerr.ErrNotFound)

		got, err := users.GetByID(ctx, target)
		require.NoError(t, err)
		assert.Equal(t, user.RoleOrganizer, got.Role)
	})

	t.Run("a suspended sysadmin acts no more", func(t *testing.T) {
		require.NoError(t, users.Suspend(ctx, admin, time.Now()))
		_, err := repo.SetRole(ctx, admin, target, user.RoleUser, time.Now())
		assert.ErrorIs(t, err, domainerr.ErrPermissionDenied)
		require.NoError(t, users.Unsuspend(ctx, admin))
	})

	t.Run("suspending twice keeps the first time", func(t *testing.T) {
		first := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
		got, err := repo.SetSuspended(ctx, admin, target, &first)
		require.NoError(t, err)
		require.NotNil(t, got.User.SuspendedAt)
		later := first.Add(time.Hour)
		got, err = repo.SetSuspended(ctx, admin, target, &later)
		require.NoError(t, err)
		assert.True(t, got.User.SuspendedAt.Equal(first))
	})

	t.Run("SetRole on the user repository", func(t *testing.T) {
		require.NoError(t, users.SetRole(ctx, plain, user.RoleSysAdmin))
		got, err := users.GetByID(ctx, plain)
		require.NoError(t, err)
		assert.Equal(t, user.RoleSysAdmin, got.Role)
		assert.ErrorIs(t, users.SetRole(ctx, testid.ID("ghost"), user.RoleUser), user.ErrNotFound)
	})

	t.Run("ListUsers pages, filters and escapes", func(t *testing.T) {
		require.NoError(t, db.Exec(`UPDATE users SET display_name = '100%_sure' WHERE id = ?`, plain).Error)
		all, total, err := repo.ListUsers(ctx, user.ListFilter{Limit: 2})
		require.NoError(t, err)
		assert.Len(t, all, 2)
		assert.Equal(t, 3, total)

		got, total, err := repo.ListUsers(ctx, user.ListFilter{Query: `%_`, Limit: 10})
		require.NoError(t, err)
		require.Len(t, got, 1)
		assert.Equal(t, plain, got[0].User.ID)
		assert.Equal(t, 1, total)

		got, _, err = repo.ListUsers(ctx, user.ListFilter{Role: user.RoleOrganizer, SuspendedOnly: true, Limit: 10})
		require.NoError(t, err)
		require.Len(t, got, 1)
		assert.Equal(t, target, got[0].User.ID, "the suspended organizer")

		got, total, err = repo.ListUsers(ctx, user.ListFilter{Query: "nobody", Limit: 10})
		require.NoError(t, err)
		assert.Empty(t, got)
		assert.Equal(t, 0, total)
	})
}
