package service_test

import (
	"context"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/hatsubosi/buygo/api/internal/domain/lifecycle"
	"github.com/hatsubosi/buygo/api/internal/domain/user"
	"github.com/hatsubosi/buygo/api/internal/service"
	"github.com/hatsubosi/buygo/api/internal/testutil/fixtures"
)

func (e *evEnv) inviteHash(t *testing.T, id string) []byte {
	t.Helper()
	var row struct{ TokenHash []byte }
	require.NoError(t, e.db.Raw(`SELECT token_hash FROM manager_invites WHERE id = ?`, id).Scan(&row).Error)
	require.NotEmpty(t, row.TokenHash)
	return row.TokenHash
}

func TestRule_FM01_FavoriteMustBeManagerOfMine_Events(t *testing.T) {
	e := newEvEnv(t)
	id := e.createEvent(t, nil).Event.ID

	// Someone who is only a manager of my event goes on the list.
	fixtures.EventManager(t, e.db, id, e.plain.ID)
	require.NoError(t, e.users.AddFavoriteManager(e.orgCtx, e.plain.ID))
	assert.Equal(t, []string{e.plain.ID}, e.favIDs(t, e.orgCtx))

	// A manager of someone else's event does not count, not even for a sysadmin.
	other := fixtures.User(t, e.db, "fm01-creator-b", user.RoleOrganizer)
	ov, err := e.events.CreateEvent(fixtures.AuthContext(other), evInput())
	require.NoError(t, err)
	fixtures.EventManager(t, e.db, ov.Event.ID, e.stranger.ID)
	require.ErrorIs(t, e.users.AddFavoriteManager(e.orgCtx, e.stranger.ID), service.ErrNotFound)
	require.ErrorIs(t, e.users.AddFavoriteManager(e.adminCtx, e.stranger.ID), service.ErrNotFound)
	require.NoError(t, e.users.AddFavoriteManager(fixtures.AuthContext(other), e.stranger.ID))

	// Once they stop being a manager, they cannot be added again.
	require.NoError(t, e.events.RemoveEventManager(e.orgCtx, id, e.plain.ID))
	require.NoError(t, e.users.RemoveFavoriteManager(e.orgCtx, e.plain.ID))
	require.ErrorIs(t, e.users.AddFavoriteManager(e.orgCtx, e.plain.ID), service.ErrNotFound)
}

func TestRule_FM02_AddManagersFromFavorites_Events(t *testing.T) {
	e := newEvEnv(t)
	id := e.createEvent(t, nil).Event.ID
	m1, m2 := fixtures.User(t, e.db, "ev-fav-1", user.RoleUser), fixtures.User(t, e.db, "ev-fav-2", user.RoleUser)
	fixtures.FavoriteManager(t, e.db, e.org.ID, m1.ID)
	fixtures.FavoriteManager(t, e.db, e.org.ID, m2.ID)

	_, err := e.events.AddEventManagersFromFavorites(e.orgCtx, id, []string{m1.ID, e.stranger.ID})
	require.ErrorIs(t, err, service.ErrNotFound, "one id off my list adds nobody")
	assert.Empty(t, eventManagerIDs(t, e, id))

	got, err := e.events.AddEventManagersFromFavorites(e.orgCtx, id, []string{m1.ID, m2.ID, m1.ID})
	require.NoError(t, err)
	assert.Len(t, got, 2)
	assert.ElementsMatch(t, []string{m1.ID, m2.ID}, eventManagerIDs(t, e, id))

	got, err = e.events.AddEventManagersFromFavorites(e.orgCtx, id, []string{m2.ID})
	require.NoError(t, err, "an existing manager is skipped")
	assert.Len(t, got, 2)

	// A sysadmin uses their own list; the creator is skipped.
	fixtures.FavoriteManager(t, e.db, e.admin.ID, e.org.ID)
	got, err = e.events.AddEventManagersFromFavorites(e.adminCtx, id, []string{e.org.ID})
	require.NoError(t, err)
	assert.Len(t, got, 2)

	_, err = e.events.AddEventManagersFromFavorites(e.orgCtx, id, nil)
	require.ErrorIs(t, err, service.ErrInvalidArgument)

	// Any status works, archived included.
	e.putEvent(t, id, lifecycle.Archived, nil)
	m3 := fixtures.User(t, e.db, "ev-fav-3", user.RoleUser)
	fixtures.FavoriteManager(t, e.db, e.org.ID, m3.ID)
	_, err = e.events.AddEventManagersFromFavorites(e.orgCtx, id, []string{m3.ID})
	require.NoError(t, err)
	assert.Contains(t, eventManagerIDs(t, e, id), m3.ID)
}

func TestRule_FM04_ManagerCanLeave_Events(t *testing.T) {
	e := newEvEnv(t)
	id := e.readyEvent(t)
	other := fixtures.User(t, e.db, "fm04-other", user.RoleUser)
	fixtures.EventManager(t, e.db, id, other.ID)
	fixtures.FavoriteManager(t, e.db, e.org.ID, e.manager.ID)

	require.ErrorIs(t, e.events.RemoveEventManager(e.mgrCtx, id, other.ID), service.ErrPermissionDenied, "not someone else")
	require.NoError(t, e.events.RemoveEventManager(e.mgrCtx, id, e.manager.ID))
	assert.Equal(t, []string{other.ID}, eventManagerIDs(t, e, id))
	assert.Equal(t, []string{e.manager.ID}, e.favIDs(t, e.orgCtx), "still on the creator's list")

	// Gone: the event is a draft, so they cannot see it any more.
	require.ErrorIs(t, e.events.RemoveEventManager(e.mgrCtx, id, e.manager.ID), service.ErrNotFound)
	require.ErrorIs(t, e.events.RemoveEventManager(e.orgCtx, id, e.manager.ID), service.ErrNotFound, "not a manager")
	require.ErrorIs(t, e.events.RemoveEventManager(e.orgCtx, id, e.org.ID), service.ErrNotFound, "the creator is not a manager")
	require.NoError(t, e.events.RemoveEventManager(e.orgCtx, id, other.ID))
	assert.Empty(t, eventManagerIDs(t, e, id))

	_, err := e.events.AddEventManagersFromFavorites(e.orgCtx, id, []string{e.manager.ID})
	require.NoError(t, err, "the creator may add them back")
	assert.Equal(t, []string{e.manager.ID}, eventManagerIDs(t, e, id))
}

func TestRule_AZ01_ForeignIdsRejected_Events(t *testing.T) {
	e := newEvEnv(t)
	a := e.readyEvent(t)
	otherOrg := fixtures.User(t, e.db, "az01-creator-b", user.RoleOrganizer)
	otherCtx := fixtures.AuthContext(otherOrg)
	bv, err := e.events.CreateEvent(otherCtx, evInput())
	require.NoError(t, err)
	b := bv.Event.ID

	t.Run("an item of event B in an update of A", func(t *testing.T) {
		in := inputOf(e.eventRow(t, a))
		in.Items[0].ID = bv.Event.Items[0].ID
		in.Items[0].Name = "改名"
		_, err := e.events.UpdateEvent(e.mgrCtx, a, in)
		require.ErrorIs(t, err, service.ErrNotFound)
		assert.Equal(t, bv.Event.Items[0].Name, e.eventRow(t, b).Items[0].Name, "B is unchanged")
	})

	t.Run("event B itself", func(t *testing.T) {
		in := inputOf(e.eventRow(t, b))
		_, err := e.events.UpdateEvent(e.mgrCtx, b, in)
		require.ErrorIs(t, err, service.ErrNotFound, "B is a draft the manager cannot see")
		e.putEvent(t, b, lifecycle.Open, nil)
		_, err = e.events.UpdateEvent(e.mgrCtx, b, in)
		require.ErrorIs(t, err, service.ErrPermissionDenied, "B is public but not theirs")
		_, err = e.events.UpdateEventStatus(e.mgrCtx, b, lifecycle.Closed, nil, false)
		require.ErrorIs(t, err, service.ErrPermissionDenied)
		_, _, err = e.events.CreateEventManagerInvite(e.orgCtx, b, nil)
		require.ErrorIs(t, err, service.ErrPermissionDenied)
		require.ErrorIs(t, e.events.RemoveEventManager(e.orgCtx, b, otherOrg.ID), service.ErrPermissionDenied)
		assert.Equal(t, lifecycle.Open, e.eventRow(t, b).Status)
	})

	t.Run("a group buy invite in RevokeEventManagerInvite and the other way", func(t *testing.T) {
		gb := e.create(t, nil)
		gbInvite, _ := e.invite(t, gb)
		require.ErrorIs(t, e.events.RevokeEventManagerInvite(e.orgCtx, gbInvite), service.ErrNotFound)
		assert.Nil(t, e.row(t, gbInvite).RevokedAt)

		evInvite, _, err := e.events.CreateEventManagerInvite(e.orgCtx, a, nil)
		require.NoError(t, err)
		require.ErrorIs(t, e.svc.RevokeManagerInvite(e.orgCtx, evInvite.ID), service.ErrNotFound)
		assert.Nil(t, e.row(t, evInvite.ID).RevokedAt)
	})

	t.Run("an invite of event B", func(t *testing.T) {
		bInvite, _, err := e.events.CreateEventManagerInvite(otherCtx, b, nil)
		require.NoError(t, err)
		require.ErrorIs(t, e.events.RevokeEventManagerInvite(e.orgCtx, bInvite.ID), service.ErrNotFound)
		assert.Nil(t, e.row(t, bInvite.ID).RevokedAt)
		require.ErrorIs(t, e.events.RevokeEventManagerInvite(e.orgCtx, fixtures.ID("no-invite")), service.ErrNotFound)
	})

	t.Run("signed out", func(t *testing.T) {
		_, err := e.events.UpdateEvent(context.Background(), a, inputOf(e.eventRow(t, a)))
		require.ErrorIs(t, err, service.ErrUnauthorized)
	})
}
