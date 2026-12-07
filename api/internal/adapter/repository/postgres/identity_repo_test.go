package postgres

import (
	"context"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/hatsubosi/buygo/api/internal/domain/domainerr"
	"github.com/hatsubosi/buygo/api/internal/domain/user"
	"github.com/hatsubosi/buygo/api/internal/testutil/clock"
	"github.com/hatsubosi/buygo/api/internal/testutil/pgtest"
	"github.com/hatsubosi/buygo/api/internal/testutil/testid"
)

var testNow = time.Date(2027, 1, 2, 3, 4, 5, 0, time.UTC)

func newTestClock() *clock.Fake { return clock.New(testNow) }

func seedAuthUser(t *testing.T, repo *UserRepository, name string) string {
	t.Helper()
	id := testid.ID(name)
	require.NoError(t, repo.Create(context.Background(), &user.User{ID: id, DisplayName: name, Role: user.RoleUser}))
	return id
}

func TestIdentityRepository(t *testing.T) {
	db := pgtest.New(t)
	users := NewUserRepository(db)
	repo := NewIdentityRepository(db)
	ctx := context.Background()
	now := newTestClock().Now()
	u1 := seedAuthUser(t, users, "u1")
	u2 := seedAuthUser(t, users, "u2")

	t.Run("create and get by provider and subject", func(t *testing.T) {
		in := &user.Identity{ID: testid.ID("i1"), UserID: u1, Provider: user.ProviderDiscord, Subject: "d-1", CreatedAt: now}
		require.NoError(t, repo.Create(ctx, in))
		got, err := repo.GetByProviderSubject(ctx, user.ProviderDiscord, "d-1")
		require.NoError(t, err)
		assert.Equal(t, in.ID, got.ID)
		assert.Equal(t, u1, got.UserID)
		assert.Equal(t, user.ProviderDiscord, got.Provider)
		assert.Equal(t, "d-1", got.Subject)
		assert.True(t, now.Equal(got.CreatedAt))
	})

	t.Run("unknown identity is not found", func(t *testing.T) {
		_, err := repo.GetByProviderSubject(ctx, user.ProviderDiscord, "nope")
		assert.ErrorIs(t, err, domainerr.ErrNotFound)
	})

	t.Run("same provider and subject for another user conflicts", func(t *testing.T) {
		err := repo.Create(ctx, &user.Identity{ID: testid.ID("i2"), UserID: u2, Provider: user.ProviderDiscord, Subject: "d-1", CreatedAt: now})
		assert.ErrorIs(t, err, user.ErrIdentityExists)
	})

	t.Run("second identity of the same provider for one user conflicts", func(t *testing.T) {
		err := repo.Create(ctx, &user.Identity{ID: testid.ID("i3"), UserID: u1, Provider: user.ProviderDiscord, Subject: "d-other", CreatedAt: now})
		assert.ErrorIs(t, err, user.ErrIdentityExists)
	})

	t.Run("list a user's identities", func(t *testing.T) {
		require.NoError(t, repo.Create(ctx, &user.Identity{ID: testid.ID("i4"), UserID: u1, Provider: user.ProviderGoogle, Subject: "g-1", CreatedAt: now.Add(time.Minute)}))
		list, err := repo.ListByUser(ctx, u1)
		require.NoError(t, err)
		require.Len(t, list, 2)
		assert.Equal(t, user.ProviderDiscord, list[0].Provider)
		assert.Equal(t, user.ProviderGoogle, list[1].Provider)

		none, err := repo.ListByUser(ctx, u2)
		require.NoError(t, err)
		assert.Empty(t, none)
	})

	t.Run("delete unlinks one provider only", func(t *testing.T) {
		require.NoError(t, repo.Delete(ctx, u1, user.ProviderGoogle))
		_, err := repo.GetByProviderSubject(ctx, user.ProviderGoogle, "g-1")
		assert.ErrorIs(t, err, domainerr.ErrNotFound)
		_, err = repo.GetByProviderSubject(ctx, user.ProviderDiscord, "d-1")
		assert.NoError(t, err)

		assert.ErrorIs(t, repo.Delete(ctx, u1, user.ProviderGoogle), domainerr.ErrNotFound)
		assert.ErrorIs(t, repo.Delete(ctx, u2, user.ProviderDiscord), domainerr.ErrNotFound)
	})
}

func TestIdentityRepository_DeleteUnlessLast(t *testing.T) {
	db := pgtest.New(t)
	users := NewUserRepository(db)
	repo := NewIdentityRepository(db)
	ctx := context.Background()
	now := newTestClock().Now()

	t.Run("unlinks when another identity remains, refuses the last", func(t *testing.T) {
		u := seedAuthUser(t, users, "dul-1")
		require.NoError(t, repo.Create(ctx, &user.Identity{ID: testid.ID("dul-1-d"), UserID: u, Provider: user.ProviderDiscord, Subject: "dul-1-d", CreatedAt: now}))
		require.NoError(t, repo.Create(ctx, &user.Identity{ID: testid.ID("dul-1-g"), UserID: u, Provider: user.ProviderGoogle, Subject: "dul-1-g", CreatedAt: now}))

		assert.ErrorIs(t, repo.DeleteUnlessLast(ctx, u, user.ProviderLine), domainerr.ErrNotFound, "provider not linked")
		require.NoError(t, repo.DeleteUnlessLast(ctx, u, user.ProviderGoogle))
		assert.ErrorIs(t, repo.DeleteUnlessLast(ctx, u, user.ProviderDiscord), domainerr.ErrLastIdentity)
		list, err := repo.ListByUser(ctx, u)
		require.NoError(t, err)
		require.Len(t, list, 1)
		assert.Equal(t, user.ProviderDiscord, list[0].Provider)
	})

	t.Run("unknown user is not found", func(t *testing.T) {
		assert.ErrorIs(t, repo.DeleteUnlessLast(ctx, testid.ID("dul-nobody"), user.ProviderDiscord), domainerr.ErrNotFound)
	})

	t.Run("concurrent unlinks never remove the last identity", func(t *testing.T) {
		for round := 0; round < 10; round++ {
			name := "dul-race-" + string(rune('a'+round))
			u := seedAuthUser(t, users, name)
			require.NoError(t, repo.Create(ctx, &user.Identity{ID: testid.ID(name + "-d"), UserID: u, Provider: user.ProviderDiscord, Subject: name + "-d", CreatedAt: now}))
			require.NoError(t, repo.Create(ctx, &user.Identity{ID: testid.ID(name + "-g"), UserID: u, Provider: user.ProviderGoogle, Subject: name + "-g", CreatedAt: now}))

			var wg sync.WaitGroup
			errs := make([]error, 2)
			start := make(chan struct{})
			for i, p := range []user.Provider{user.ProviderDiscord, user.ProviderGoogle} {
				wg.Add(1)
				go func() {
					defer wg.Done()
					<-start
					errs[i] = repo.DeleteUnlessLast(ctx, u, p)
				}()
			}
			close(start)
			wg.Wait()

			ok, last := 0, 0
			for _, err := range errs {
				switch {
				case err == nil:
					ok++
				case assert.ErrorIs(t, err, domainerr.ErrLastIdentity):
					last++
				}
			}
			assert.Equal(t, 1, ok, "round %d", round)
			assert.Equal(t, 1, last, "round %d", round)
			list, err := repo.ListByUser(ctx, u)
			require.NoError(t, err)
			assert.Len(t, list, 1, "round %d", round)
		}
	})
}
