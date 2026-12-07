package postgres

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/hatsubosi/buygo/api/internal/domain/auth"
	"github.com/hatsubosi/buygo/api/internal/domain/domainerr"
	"github.com/hatsubosi/buygo/api/internal/domain/user"
	"github.com/hatsubosi/buygo/api/internal/testutil/pgtest"
	"github.com/hatsubosi/buygo/api/internal/testutil/testid"
)

func newSession(t *testing.T, name, userID string, createdAt, expiresAt time.Time) *user.Session {
	t.Helper()
	_, hash, err := auth.NewSecret()
	require.NoError(t, err)
	return &user.Session{ID: testid.ID(name), TokenHash: hash, UserID: userID, CreatedAt: createdAt, LastSeenAt: createdAt, ExpiresAt: expiresAt}
}

func TestSessionRepository(t *testing.T) {
	db := pgtest.New(t)
	users := NewUserRepository(db)
	repo := NewSessionRepository(db)
	ctx := context.Background()
	now := newTestClock().Now()
	u1 := seedAuthUser(t, users, "u1")
	u2 := seedAuthUser(t, users, "u2")

	t.Run("create and get by token hash", func(t *testing.T) {
		s := newSession(t, "s1", u1, now, now.Add(30*24*time.Hour))
		require.NoError(t, repo.Create(ctx, s))
		got, err := repo.GetByTokenHash(ctx, s.TokenHash)
		require.NoError(t, err)
		assert.Equal(t, s.ID, got.ID)
		assert.Equal(t, s.TokenHash, got.TokenHash)
		assert.Equal(t, u1, got.UserID)
		assert.True(t, now.Equal(got.CreatedAt))
		assert.True(t, now.Equal(got.LastSeenAt))
		assert.True(t, s.ExpiresAt.Equal(got.ExpiresAt))
	})

	t.Run("unknown hash is not found", func(t *testing.T) {
		_, err := repo.GetByTokenHash(ctx, auth.HashSecret("nope"))
		assert.ErrorIs(t, err, domainerr.ErrNotFound)
	})

	t.Run("touch updates last seen and expiry only", func(t *testing.T) {
		s := newSession(t, "s-touch", u1, now, now.Add(30*24*time.Hour))
		require.NoError(t, repo.Create(ctx, s))
		seen := now.Add(2 * time.Hour)
		exp := seen.Add(30 * 24 * time.Hour)
		require.NoError(t, repo.Touch(ctx, s.ID, seen, exp))
		got, err := repo.GetByTokenHash(ctx, s.TokenHash)
		require.NoError(t, err)
		assert.True(t, seen.Equal(got.LastSeenAt))
		assert.True(t, exp.Equal(got.ExpiresAt))
		assert.True(t, now.Equal(got.CreatedAt))

		assert.ErrorIs(t, repo.Touch(ctx, testid.ID("missing"), seen, exp), domainerr.ErrNotFound)
	})

	t.Run("delete one session", func(t *testing.T) {
		s := newSession(t, "s-del", u1, now, now.Add(time.Hour))
		other := newSession(t, "s-keep", u1, now, now.Add(time.Hour))
		require.NoError(t, repo.Create(ctx, s))
		require.NoError(t, repo.Create(ctx, other))
		require.NoError(t, repo.Delete(ctx, s.ID))
		_, err := repo.GetByTokenHash(ctx, s.TokenHash)
		assert.ErrorIs(t, err, domainerr.ErrNotFound)
		_, err = repo.GetByTokenHash(ctx, other.TokenHash)
		assert.NoError(t, err)
		assert.NoError(t, repo.Delete(ctx, s.ID), "deleting a missing session is not an error")
	})

	t.Run("delete by token hash", func(t *testing.T) {
		s := newSession(t, "s-logout", u1, now, now.Add(time.Hour))
		require.NoError(t, repo.Create(ctx, s))
		require.NoError(t, repo.DeleteByTokenHash(ctx, s.TokenHash))
		_, err := repo.GetByTokenHash(ctx, s.TokenHash)
		assert.ErrorIs(t, err, domainerr.ErrNotFound)
		assert.NoError(t, repo.DeleteByTokenHash(ctx, s.TokenHash))
	})

	t.Run("delete all sessions of a user", func(t *testing.T) {
		a := newSession(t, "s-a", u2, now, now.Add(time.Hour))
		b := newSession(t, "s-b", u2, now, now.Add(time.Hour))
		c := newSession(t, "s-c", u1, now, now.Add(time.Hour))
		for _, s := range []*user.Session{a, b, c} {
			require.NoError(t, repo.Create(ctx, s))
		}
		require.NoError(t, repo.DeleteByUser(ctx, u2))
		for _, s := range []*user.Session{a, b} {
			_, err := repo.GetByTokenHash(ctx, s.TokenHash)
			assert.ErrorIs(t, err, domainerr.ErrNotFound)
		}
		_, err := repo.GetByTokenHash(ctx, c.TokenHash)
		assert.NoError(t, err)
	})

	t.Run("purge expired keeps the rest", func(t *testing.T) {
		require.NoError(t, db.Exec("DELETE FROM sessions").Error)
		expired := newSession(t, "p-expired", u1, now.Add(-48*time.Hour), now.Add(-time.Hour))
		boundary := newSession(t, "p-boundary", u1, now.Add(-48*time.Hour), now)
		live := newSession(t, "p-live", u1, now, now.Add(time.Hour))
		for _, s := range []*user.Session{expired, boundary, live} {
			require.NoError(t, repo.Create(ctx, s))
		}
		n, err := repo.PurgeExpired(ctx, now)
		require.NoError(t, err)
		assert.EqualValues(t, 2, n, "expires_at <= now is expired")
		_, err = repo.GetByTokenHash(ctx, live.TokenHash)
		assert.NoError(t, err)
		_, err = repo.GetByTokenHash(ctx, boundary.TokenHash)
		assert.ErrorIs(t, err, domainerr.ErrNotFound)

		n, err = repo.PurgeExpired(ctx, now)
		require.NoError(t, err)
		assert.EqualValues(t, 0, n)
	})
}
