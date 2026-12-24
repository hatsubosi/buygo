package service_test

import (
	"context"
	"fmt"
	"sync"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/hatsubosi/buygo/api/internal/domain/groupbuy"
	"github.com/hatsubosi/buygo/api/internal/domain/user"
	"github.com/hatsubosi/buygo/api/internal/service"
	"github.com/hatsubosi/buygo/api/internal/testutil/fixtures"
	"github.com/hatsubosi/buygo/api/internal/testutil/pgtest"
)

// favIDs is the caller's favourite-manager list, as user IDs in list order.
func (e *invEnv) favIDs(t *testing.T, ctx context.Context) []string {
	t.Helper()
	list, _, err := e.users.ListFavoriteManagers(ctx, 50, 0)
	require.NoError(t, err)
	ids := make([]string, 0, len(list))
	for _, u := range list {
		ids = append(ids, u.ID)
	}
	return ids
}

// rawManagerIDs reads the managers in SQL, for a group buy the organizer
// cannot see.
func (e *invEnv) rawManagerIDs(t *testing.T, gbID string) []string {
	t.Helper()
	var ids []string
	require.NoError(t, e.db.Raw(`SELECT user_id FROM group_buy_managers WHERE group_buy_id = ?`, gbID).Scan(&ids).Error)
	return ids
}

// managers makes n new users managers of the group buy and returns them.
func (e *invEnv) managers(t *testing.T, gbID, prefix string, n int) []*user.User {
	t.Helper()
	out := make([]*user.User, 0, n)
	for i := range n {
		u := fixtures.User(t, e.db, fmt.Sprintf("%s-%02d", prefix, i), user.RoleUser)
		fixtures.GroupBuyManager(t, e.db, gbID, u.ID)
		out = append(out, u)
	}
	return out
}

func TestRule_FM01_FavoriteMustBeManagerOfMine(t *testing.T) {
	e := newInvEnv(t)
	gb := e.create(t, nil)
	fixtures.GroupBuyManager(t, e.db, gb, e.manager.ID)

	require.ErrorIs(t, e.users.AddFavoriteManager(context.Background(), e.manager.ID), service.ErrUnauthorized)
	_, _, err := e.users.ListFavoriteManagers(context.Background(), 50, 0)
	require.ErrorIs(t, err, service.ErrUnauthorized)

	// Someone who manages my group buy goes on the list; adding twice is fine.
	require.NoError(t, e.users.AddFavoriteManager(e.orgCtx, e.manager.ID))
	require.NoError(t, e.users.AddFavoriteManager(e.orgCtx, e.manager.ID))
	assert.Equal(t, []string{e.manager.ID}, e.favIDs(t, e.orgCtx))
	assert.Empty(t, e.favIDs(t, e.mgrCtx), "the list is per owner")

	t.Run("rejected", func(t *testing.T) {
		require.ErrorIs(t, e.users.AddFavoriteManager(e.orgCtx, e.org.ID), service.ErrInvalidArgument, "myself")
		require.ErrorIs(t, e.users.AddFavoriteManager(e.orgCtx, e.stranger.ID), service.ErrNotFound, "manages nothing of mine")
		require.ErrorIs(t, e.users.AddFavoriteManager(e.orgCtx, fixtures.ID("nobody")), service.ErrNotFound, "no such user")
		assert.Equal(t, []string{e.manager.ID}, e.favIDs(t, e.orgCtx))
	})

	t.Run("a manager of someone else's group buy does not count", func(t *testing.T) {
		other := fixtures.User(t, e.db, "creator-b", user.RoleOrganizer)
		bv, err := e.svc.CreateGroupBuy(fixtures.AuthContext(other), withSettings(nil))
		require.NoError(t, err)
		fixtures.GroupBuyManager(t, e.db, bv.GroupBuy.ID, e.plain.ID)
		require.ErrorIs(t, e.users.AddFavoriteManager(e.orgCtx, e.plain.ID), service.ErrNotFound)
		// A sysadmin is not the creator of everything (GB-12 does not apply here).
		require.ErrorIs(t, e.users.AddFavoriteManager(e.adminCtx, e.plain.ID), service.ErrNotFound)
		require.ErrorIs(t, e.users.AddFavoriteManager(e.adminCtx, e.manager.ID), service.ErrNotFound)
		assert.Empty(t, e.favIDs(t, e.adminCtx))
		// The creator of that group buy may.
		require.NoError(t, e.users.AddFavoriteManager(fixtures.AuthContext(other), e.plain.ID))
		// A sysadmin may add the managers of a group buy they created themselves.
		av, err := e.svc.CreateGroupBuy(e.adminCtx, withSettings(nil))
		require.NoError(t, err)
		fixtures.GroupBuyManager(t, e.db, av.GroupBuy.ID, e.plain.ID)
		require.NoError(t, e.users.AddFavoriteManager(e.adminCtx, e.plain.ID))
		assert.Equal(t, []string{e.plain.ID}, e.favIDs(t, e.adminCtx))
	})

	t.Run("must be a manager at the time of adding", func(t *testing.T) {
		require.NoError(t, e.svc.RemoveManager(e.orgCtx, gb, e.manager.ID))
		require.NoError(t, e.users.RemoveFavoriteManager(e.orgCtx, e.manager.ID))
		require.ErrorIs(t, e.users.AddFavoriteManager(e.orgCtx, e.manager.ID), service.ErrNotFound)
	})

}

func TestRule_FM01_ConcurrentAddsNeverExceedFifty(t *testing.T) {
	pgtest.FailOnDeadlock(t, pgtest.New(t))
	e := newInvEnv(t)
	gb := e.create(t, nil)
	ms := e.managers(t, gb, "m", 60)
	for _, m := range ms[:40] {
		fixtures.FavoriteManager(t, e.db, e.org.ID, m.ID)
	}

	var wg sync.WaitGroup
	errs := make([]error, 20)
	for i, m := range ms[40:] {
		wg.Add(1)
		go func() {
			defer wg.Done()
			errs[i] = e.users.AddFavoriteManager(e.orgCtx, m.ID)
		}()
	}
	wg.Wait()

	ok := 0
	for _, err := range errs {
		if err == nil {
			ok++
		} else {
			require.ErrorIs(t, err, service.ErrFailedPrecondition)
		}
	}
	assert.Equal(t, 10, ok, "exactly the ten that fit")
	assert.Len(t, e.favIDs(t, e.orgCtx), 50)
}

func TestListFavoriteManagers_OrderedByNameThenID(t *testing.T) {
	e := newInvEnv(t)
	gb := e.create(t, nil)
	names := []string{"Zed", "Amy", "Amy", "Bob"}
	var want []string
	for i, n := range names {
		u := fixtures.User(t, e.db, fmt.Sprintf("fav-%d", i), user.RoleUser)
		require.NoError(t, e.db.Exec(`UPDATE users SET display_name = ? WHERE id = ?`, n, u.ID).Error)
		fixtures.GroupBuyManager(t, e.db, gb, u.ID)
		require.NoError(t, e.users.AddFavoriteManager(e.orgCtx, u.ID))
	}
	require.NoError(t, e.db.Raw(`SELECT id FROM users WHERE id IN (SELECT user_id FROM favorite_managers) ORDER BY display_name, id`).Scan(&want).Error)
	require.Len(t, want, 4)
	assert.Equal(t, want, e.favIDs(t, e.orgCtx))
}

func TestRule_FM02_AddManagersFromFavorites(t *testing.T) {
	e := newInvEnv(t)
	gb := e.create(t, nil)
	m1, m2, m3 := fixtures.User(t, e.db, "fav-1", user.RoleUser), fixtures.User(t, e.db, "fav-2", user.RoleUser), fixtures.User(t, e.db, "fav-3", user.RoleUser)
	for _, m := range []*user.User{m1, m2, m3} {
		fixtures.FavoriteManager(t, e.db, e.org.ID, m.ID)
	}
	add := func(ctx context.Context, ids ...string) ([]*user.User, error) {
		return e.svc.AddManagersFromFavorites(ctx, gb, ids)
	}

	t.Run("one id off the list adds nobody", func(t *testing.T) {
		_, err := add(e.orgCtx, m1.ID, e.stranger.ID, m2.ID)
		require.ErrorIs(t, err, service.ErrNotFound)
		assert.Empty(t, e.managerIDs(t, gb))
		_, err = add(e.orgCtx, m1.ID, fixtures.ID("nobody"))
		require.ErrorIs(t, err, service.ErrNotFound)
		assert.Empty(t, e.managerIDs(t, gb))
	})

	t.Run("duplicates count once, answer lists every manager", func(t *testing.T) {
		before := e.snapshot(t, gb).UpdatedAt
		got, err := add(e.orgCtx, m1.ID, m2.ID, m1.ID)
		require.NoError(t, err)
		assert.ElementsMatch(t, []string{m1.ID, m2.ID}, e.managerIDs(t, gb))
		var ids []string
		for _, u := range got {
			ids = append(ids, u.ID)
		}
		assert.ElementsMatch(t, []string{m1.ID, m2.ID}, ids)
		assert.True(t, e.snapshot(t, gb).UpdatedAt.Equal(before), "managers do not touch updated_at")
	})

	t.Run("an existing manager is skipped without error", func(t *testing.T) {
		got, err := add(e.orgCtx, m1.ID, m3.ID)
		require.NoError(t, err)
		assert.Len(t, got, 3)
		assert.ElementsMatch(t, []string{m1.ID, m2.ID, m3.ID}, e.managerIDs(t, gb))
	})

	t.Run("the creator is skipped (a sysadmin acting for them)", func(t *testing.T) {
		fixtures.FavoriteManager(t, e.db, e.admin.ID, e.org.ID)
		fixtures.FavoriteManager(t, e.db, e.admin.ID, e.stranger.ID)
		got, err := add(e.adminCtx, e.org.ID, e.stranger.ID)
		require.NoError(t, err)
		assert.Len(t, got, 4)
		assert.ElementsMatch(t, []string{m1.ID, m2.ID, m3.ID, e.stranger.ID}, e.managerIDs(t, gb))
	})

	t.Run("1 to 50 ids", func(t *testing.T) {
		_, err := add(e.orgCtx)
		require.ErrorIs(t, err, service.ErrInvalidArgument)
		many := make([]string, 51)
		for i := range many {
			many[i] = fixtures.ID(fmt.Sprintf("x%d", i))
		}
		_, err = add(e.orgCtx, many...)
		require.ErrorIs(t, err, service.ErrInvalidArgument)
		dup := make([]string, 51)
		for i := range dup {
			dup[i] = m1.ID
		}
		_, err = add(e.orgCtx, dup...)
		require.ErrorIs(t, err, service.ErrInvalidArgument, "the request is counted before duplicates are dropped")
	})

}

func TestRule_FM03_FavoritesIndependentOfMembership(t *testing.T) {
	e := newInvEnv(t)
	gb := e.create(t, nil)
	fixtures.GroupBuyManager(t, e.db, gb, e.manager.ID)
	require.NoError(t, e.users.AddFavoriteManager(e.orgCtx, e.manager.ID))

	// Taking someone off the list leaves them a manager.
	require.NoError(t, e.users.RemoveFavoriteManager(e.orgCtx, e.manager.ID))
	assert.Empty(t, e.favIDs(t, e.orgCtx))
	assert.Equal(t, []string{e.manager.ID}, e.managerIDs(t, gb))
	require.NoError(t, e.users.RemoveFavoriteManager(e.orgCtx, e.manager.ID), "removing twice is no error")

	// Losing the manager role (removed, or leaving) leaves them on the list.
	require.NoError(t, e.users.AddFavoriteManager(e.orgCtx, e.manager.ID))
	require.NoError(t, e.svc.RemoveManager(e.orgCtx, gb, e.manager.ID))
	assert.Equal(t, []string{e.manager.ID}, e.favIDs(t, e.orgCtx))
	_, err := e.svc.AddManagersFromFavorites(e.orgCtx, gb, []string{e.manager.ID})
	require.NoError(t, err)
	require.NoError(t, e.svc.RemoveManager(e.mgrCtx, gb, e.manager.ID), "leaving")
	assert.Empty(t, e.managerIDs(t, gb))
	assert.Equal(t, []string{e.manager.ID}, e.favIDs(t, e.orgCtx))

	require.ErrorIs(t, e.users.RemoveFavoriteManager(context.Background(), e.manager.ID), service.ErrUnauthorized)
}

func TestRule_AZ01_FavoriteManagersForeignIds(t *testing.T) {
	e := newInvEnv(t)
	gb := e.create(t, nil)
	other := fixtures.User(t, e.db, "creator-b", user.RoleOrganizer)
	otherCtx := fixtures.AuthContext(other)
	bv, err := e.svc.CreateGroupBuy(otherCtx, withSettings(nil))
	require.NoError(t, err)
	gbB := bv.GroupBuy.ID
	fixtures.FavoriteManager(t, e.db, e.org.ID, e.plain.ID)

	// Another creator's list: its people cannot be used by me, and I cannot use
	// someone else's group buy.
	fixtures.FavoriteManager(t, e.db, other.ID, e.manager.ID)
	_, err = e.svc.AddManagersFromFavorites(e.orgCtx, gb, []string{e.manager.ID})
	require.ErrorIs(t, err, service.ErrNotFound, "on someone else's list, not mine")
	assert.Empty(t, e.managerIDs(t, gb))

	_, err = e.svc.AddManagersFromFavorites(e.orgCtx, gbB, []string{e.plain.ID})
	require.ErrorIs(t, err, service.ErrNotFound, "someone else's draft")
	assert.Empty(t, e.rawManagerIDs(t, gbB))
	e.setStatus(t, gbB, groupbuy.GroupBuyStatusActive)
	_, err = e.svc.AddManagersFromFavorites(e.orgCtx, gbB, []string{e.plain.ID})
	require.ErrorIs(t, err, service.ErrPermissionDenied, "someone else's public group buy")
	assert.Empty(t, e.rawManagerIDs(t, gbB))

	// The same person is checked against the group buy they name, not another.
	_, err = e.svc.AddManagersFromFavorites(otherCtx, gbB, []string{e.plain.ID})
	require.ErrorIs(t, err, service.ErrNotFound, "on my list, not on the caller's")
	assert.Empty(t, e.rawManagerIDs(t, gbB))

	// A manager of B who is not mine cannot be put on my list.
	fixtures.GroupBuyManager(t, e.db, gbB, e.stranger.ID)
	require.ErrorIs(t, e.users.AddFavoriteManager(e.orgCtx, e.stranger.ID), service.ErrNotFound)

	// Removing from my list does not touch the other list.
	require.NoError(t, e.users.RemoveFavoriteManager(e.orgCtx, e.manager.ID))
	assert.Equal(t, []string{e.manager.ID}, e.favIDs(t, otherCtx))
	assert.Equal(t, []string{e.plain.ID}, e.favIDs(t, e.orgCtx))
}

func TestRule_FM01_FiftyFirstIsRejected(t *testing.T) {
	e := newInvEnv(t)
	gb := e.create(t, nil)
	ms := e.managers(t, gb, "m", 51)
	for _, m := range ms[:49] {
		fixtures.FavoriteManager(t, e.db, e.org.ID, m.ID)
	}
	require.NoError(t, e.users.AddFavoriteManager(e.orgCtx, ms[49].ID), "the 50th")
	require.ErrorIs(t, e.users.AddFavoriteManager(e.orgCtx, ms[50].ID), service.ErrFailedPrecondition)
	assert.Len(t, e.favIDs(t, e.orgCtx), 50)
	require.NoError(t, e.users.AddFavoriteManager(e.orgCtx, ms[0].ID), "someone already on a full list is no error")
	require.NoError(t, e.users.RemoveFavoriteManager(e.orgCtx, ms[0].ID))
	require.NoError(t, e.users.AddFavoriteManager(e.orgCtx, ms[50].ID), "room again")
	assert.Len(t, e.favIDs(t, e.orgCtx), 50)
}

func TestRule_FM02_SysadminUsesOwnList(t *testing.T) {
	e := newInvEnv(t)
	gb := e.create(t, nil)
	fixtures.FavoriteManager(t, e.db, e.org.ID, e.plain.ID)
	_, err := e.svc.AddManagersFromFavorites(e.adminCtx, gb, []string{e.plain.ID})
	require.ErrorIs(t, err, service.ErrNotFound)
	assert.Empty(t, e.managerIDs(t, gb))
}

func TestRule_FM02_WhoMayCall(t *testing.T) {
	e := newInvEnv(t)
	gb := e.create(t, nil)
	fixtures.GroupBuyManager(t, e.db, gb, e.manager.ID)
	fixtures.FavoriteManager(t, e.db, e.manager.ID, e.plain.ID)
	fixtures.FavoriteManager(t, e.db, e.stranger.ID, e.plain.ID)
	call := func(ctx context.Context, id string) error {
		_, err := e.svc.AddManagersFromFavorites(ctx, id, []string{e.plain.ID})
		return err
	}
	require.ErrorIs(t, call(context.Background(), gb), service.ErrUnauthorized)
	require.ErrorIs(t, call(e.orgCtx, fixtures.ID("nope")), service.ErrNotFound)
	require.ErrorIs(t, call(e.mgrCtx, gb), service.ErrPermissionDenied, "a manager")
	require.ErrorIs(t, call(e.strangerCtx, gb), service.ErrNotFound, "cannot see the draft")
	e.setStatus(t, gb, groupbuy.GroupBuyStatusActive)
	require.ErrorIs(t, call(e.strangerCtx, gb), service.ErrPermissionDenied, "a plain member sees it but may not")
	require.ErrorIs(t, call(fixtures.AuthContext(e.plain), gb), service.ErrPermissionDenied)
	assert.Equal(t, []string{e.manager.ID}, e.managerIDs(t, gb))
}

func TestRule_FM02_AnyStatusAndSuspendedUser(t *testing.T) {
	e := newInvEnv(t)
	gb := e.create(t, nil)
	fixtures.FavoriteManager(t, e.db, e.org.ID, e.plain.ID)
	require.NoError(t, e.db.Exec(`UPDATE users SET suspended_at = ? WHERE id = ?`, gbStart, e.plain.ID).Error)
	e.setStatus(t, gb, groupbuy.GroupBuyStatusArchived)
	_, err := e.svc.AddManagersFromFavorites(e.orgCtx, gb, []string{e.plain.ID})
	require.NoError(t, err)
	assert.Equal(t, []string{e.plain.ID}, e.managerIDs(t, gb))
}
