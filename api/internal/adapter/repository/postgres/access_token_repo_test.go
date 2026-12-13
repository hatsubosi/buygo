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

func newToken(t *testing.T, name, userID string, createdAt time.Time) *user.AccessToken {
	t.Helper()
	_, hash, err := auth.NewSecret()
	require.NoError(t, err)
	return &user.AccessToken{ID: testid.ID(name), UserID: userID, Name: name, TokenHash: hash, ExpiresAt: createdAt.Add(90 * 24 * time.Hour), CreatedAt: createdAt}
}

func TestAccessTokenRepository(t *testing.T) {
	db := pgtest.New(t)
	users := NewUserRepository(db)
	repo := NewAccessTokenRepository(db)
	ctx := context.Background()
	now := newTestClock().Now()
	u1 := seedAuthUser(t, users, "u1")
	u2 := seedAuthUser(t, users, "u2")

	t.Run("create and get by hash", func(t *testing.T) {
		tok := newToken(t, "t1", u1, now)
		require.NoError(t, repo.Create(ctx, tok))
		got, err := repo.GetByTokenHash(ctx, tok.TokenHash)
		require.NoError(t, err)
		assert.Equal(t, tok.ID, got.ID)
		assert.Equal(t, u1, got.UserID)
		assert.Equal(t, "t1", got.Name)
		assert.True(t, tok.ExpiresAt.Equal(got.ExpiresAt))
		assert.True(t, now.Equal(got.CreatedAt))
		assert.Nil(t, got.RevokedAt)
		assert.Nil(t, got.LastUsedAt)
	})

	t.Run("unknown hash is not found", func(t *testing.T) {
		_, err := repo.GetByTokenHash(ctx, auth.HashSecret("nope"))
		assert.ErrorIs(t, err, domainerr.ErrNotFound)
	})

	t.Run("touch last used", func(t *testing.T) {
		tok := newToken(t, "t-touch", u1, now)
		require.NoError(t, repo.Create(ctx, tok))
		at := now.Add(5 * time.Minute)
		require.NoError(t, repo.TouchLastUsed(ctx, tok.ID, at))
		got, err := repo.GetByTokenHash(ctx, tok.TokenHash)
		require.NoError(t, err)
		require.NotNil(t, got.LastUsedAt)
		assert.True(t, at.Equal(*got.LastUsedAt))
		assert.ErrorIs(t, repo.TouchLastUsed(ctx, testid.ID("missing"), at), domainerr.ErrNotFound)
	})

	t.Run("revoke", func(t *testing.T) {
		tok := newToken(t, "t-rev", u1, now)
		require.NoError(t, repo.Create(ctx, tok))
		at := now.Add(time.Hour)
		require.NoError(t, repo.Revoke(ctx, u1, tok.ID, at))
		got, err := repo.GetByTokenHash(ctx, tok.TokenHash)
		require.NoError(t, err)
		require.NotNil(t, got.RevokedAt)
		assert.True(t, at.Equal(*got.RevokedAt))

		require.NoError(t, repo.Revoke(ctx, u1, tok.ID, at.Add(time.Hour)))
		got, _ = repo.GetByTokenHash(ctx, tok.TokenHash)
		assert.True(t, at.Equal(*got.RevokedAt), "first revocation time is kept")
	})

	t.Run("revoking a missing or foreign token is not found", func(t *testing.T) {
		tok := newToken(t, "t-foreign", u1, now)
		require.NoError(t, repo.Create(ctx, tok))
		assert.ErrorIs(t, repo.Revoke(ctx, u2, tok.ID, now), domainerr.ErrNotFound)
		assert.ErrorIs(t, repo.Revoke(ctx, u1, testid.ID("missing"), now), domainerr.ErrNotFound)
		got, err := repo.GetByTokenHash(ctx, tok.TokenHash)
		require.NoError(t, err)
		assert.Nil(t, got.RevokedAt)
	})

	t.Run("list a user's tokens newest first", func(t *testing.T) {
		list, _, err := repo.ListByUser(ctx, u1, 50, 0)
		require.NoError(t, err)
		require.Len(t, list, 4)
		for i := 1; i < len(list); i++ {
			assert.False(t, list[i].CreatedAt.After(list[i-1].CreatedAt))
		}
		none, _, err := repo.ListByUser(ctx, u2, 50, 0)
		require.NoError(t, err)
		assert.Empty(t, none)
	})

	t.Run("newest first by created_at", func(t *testing.T) {
		older := newToken(t, "t-older", u2, now)
		newer := newToken(t, "t-newer", u2, now.Add(time.Hour))
		require.NoError(t, repo.Create(ctx, older))
		require.NoError(t, repo.Create(ctx, newer))
		list, _, err := repo.ListByUser(ctx, u2, 50, 0)
		require.NoError(t, err)
		require.Len(t, list, 2)
		assert.Equal(t, newer.ID, list[0].ID)
	})
}
