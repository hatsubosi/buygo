package service_test

import (
	"context"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/hatsubosi/buygo/api/internal/domain/auth"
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

// eventState is the event's status, creator, managers, invites (revoked and
// used) and the number of its items and registrations, with updated_at, to
// compare before and after a refused call.
func (e *evEnv) eventState(t *testing.T, id string) string {
	t.Helper()
	var s string
	require.NoError(t, e.db.Raw(`
		SELECT ev.status || '|' || ev.creator_id::text || '|' || ev.updated_at::text ||
			'|managers:' || coalesce((SELECT string_agg(m.user_id::text, ',' ORDER BY m.user_id) FROM event_managers m WHERE m.event_id = ev.id), '') ||
			'|invites:' || coalesce((SELECT string_agg(i.id::text || '/' || (i.revoked_at IS NOT NULL)::text || '/' || (i.used_at IS NOT NULL)::text, ',' ORDER BY i.id)
				FROM manager_invites i WHERE i.event_id = ev.id), '') ||
			'|items:' || (SELECT count(*) FROM event_items x WHERE x.event_id = ev.id)::text ||
			'|registrations:' || (SELECT count(*) FROM registrations r WHERE r.event_id = ev.id)::text
		FROM events ev WHERE ev.id = ?`, id).Scan(&s).Error)
	require.NotEmpty(t, s, "event %s exists", id)
	return s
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
		draft := e.eventState(t, b)
		_, err := e.events.UpdateEvent(e.mgrCtx, b, in)
		require.ErrorIs(t, err, service.ErrNotFound, "B is a draft the manager cannot see")
		assert.Equal(t, draft, e.eventState(t, b), "B is unchanged")
		e.putEvent(t, b, lifecycle.Open, nil)
		open := e.eventState(t, b)
		_, err = e.events.UpdateEvent(e.mgrCtx, b, in)
		require.ErrorIs(t, err, service.ErrPermissionDenied, "B is public but not theirs")
		_, err = e.events.UpdateEventStatus(e.mgrCtx, b, lifecycle.Closed, nil, false)
		require.ErrorIs(t, err, service.ErrPermissionDenied)
		_, _, err = e.events.CreateEventManagerInvite(e.orgCtx, b, nil)
		require.ErrorIs(t, err, service.ErrPermissionDenied)
		require.ErrorIs(t, e.events.RemoveEventManager(e.orgCtx, b, otherOrg.ID), service.ErrPermissionDenied)
		assert.Equal(t, lifecycle.Open, e.eventRow(t, b).Status)
		assert.Equal(t, open, e.eventState(t, b), "B is unchanged")
	})

	// The creator-only RPCs with event B's ID: a manager of A and A's creator
	// run neither. B is hidden while it is a draft, visible once open; its
	// invites are NotFound either way (only its people see them).
	t.Run("the creator-only RPCs on event B", func(t *testing.T) {
		bMgr := fixtures.User(t, e.db, "az01-b-manager", user.RoleUser)
		fixtures.EventManager(t, e.db, b, bMgr.ID)
		bInvite, _, err := e.events.CreateEventManagerInvite(otherCtx, b, nil)
		require.NoError(t, err)
		for _, owner := range []string{e.org.ID, e.manager.ID} {
			fixtures.FavoriteManager(t, e.db, owner, e.plain.ID)
		}
		type call struct {
			name       string
			draft, got error
			run        func(ctx context.Context) error
		}
		calls := []call{
			{"DeleteEvent", service.ErrNotFound, service.ErrPermissionDenied, func(ctx context.Context) error {
				return e.events.DeleteEvent(ctx, b)
			}},
			{"TransferEvent", service.ErrNotFound, service.ErrPermissionDenied, func(ctx context.Context) error {
				_, err := e.events.TransferEvent(ctx, b, e.manager.ID)
				return err
			}},
			{"AddEventManagersFromFavorites", service.ErrNotFound, service.ErrPermissionDenied, func(ctx context.Context) error {
				_, err := e.events.AddEventManagersFromFavorites(ctx, b, []string{e.plain.ID})
				return err
			}},
			{"CreateEventManagerInvite", service.ErrNotFound, service.ErrPermissionDenied, func(ctx context.Context) error {
				_, _, err := e.events.CreateEventManagerInvite(ctx, b, nil)
				return err
			}},
			{"RemoveEventManager", service.ErrNotFound, service.ErrPermissionDenied, func(ctx context.Context) error {
				return e.events.RemoveEventManager(ctx, b, bMgr.ID)
			}},
			{"RevokeEventManagerInvite", service.ErrNotFound, service.ErrNotFound, func(ctx context.Context) error {
				return e.events.RevokeEventManagerInvite(ctx, bInvite.ID)
			}},
		}
		for _, phase := range []lifecycle.Status{lifecycle.Draft, lifecycle.Open} {
			e.putEvent(t, b, phase, nil)
			before := e.eventState(t, b)
			for _, caller := range []struct {
				who string
				ctx context.Context
			}{{"creator of A", e.orgCtx}, {"manager of A", e.mgrCtx}} {
				who, ctx := caller.who, caller.ctx
				for _, c := range calls {
					want := c.got
					if phase == lifecycle.Draft {
						want = c.draft
					}
					assert.ErrorIs(t, c.run(ctx), want, "%s by the %s while B is %s", c.name, who, phase.Text())
				}
			}
			assert.Equal(t, before, e.eventState(t, b), "B, its creator, managers and invites are unchanged while %s", phase.Text())
			assert.Equal(t, []string{bMgr.ID}, eventManagerIDs(t, e, b))
			assert.Nil(t, e.row(t, bInvite.ID).RevokedAt)
		}
		assert.Equal(t, otherOrg.ID, e.eventRow(t, b).CreatorID, "still B's creator")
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

func TestRule_GB24_RemovedEventManagersUnusedInvitesAreRevoked(t *testing.T) {
	e := newEvEnv(t)
	a, other, third := e.createEvent(t, nil).Event.ID, e.createEvent(t, nil).Event.ID, e.createEvent(t, nil).Event.ID
	newCreator := e.plain
	mk := func(ctx context.Context, id string) (string, string) {
		inv, token, err := e.events.CreateEventManagerInvite(ctx, id, nil)
		require.NoError(t, err)
		return inv.ID, token
	}
	unused, token := mk(e.orgCtx, a)
	used, usedToken := mk(e.orgCtx, a)
	_, err := e.accept(fixtures.User(t, e.db, "gb24-ev-joiner", user.RoleUser), usedToken)
	require.NoError(t, err)
	onOther, _ := mk(e.orgCtx, other)
	onThird, _ := mk(e.orgCtx, third)

	_, err = e.events.TransferEvent(e.orgCtx, a, newCreator.ID)
	require.NoError(t, err)
	_, err = e.events.TransferEvent(e.orgCtx, third, newCreator.ID)
	require.NoError(t, err)
	assert.Nil(t, e.revokedAt(t, unused), "a transfer keeps the old creator as a manager")
	newCtx := fixtures.AuthContext(newCreator)
	newOwn, _ := mk(newCtx, a)

	require.NoError(t, e.events.RemoveEventManager(newCtx, a, e.org.ID))

	assert.NotNil(t, e.revokedAt(t, unused))
	assert.Nil(t, e.revokedAt(t, used))
	assert.Nil(t, e.revokedAt(t, onOther), "an event they still create")
	assert.Nil(t, e.revokedAt(t, onThird), "another event they still manage")
	assert.Nil(t, e.revokedAt(t, newOwn))

	late := fixtures.User(t, e.db, "gb24-ev-late", user.RoleUser)
	_, err = e.accept(late, token)
	require.ErrorIs(t, err, service.ErrFailedPrecondition)
	assert.Equal(t, "INVITE_UNUSABLE", reasonOf(err))
	_, err = e.users.GetManagerInvite(fixtures.AuthContext(late), token)
	require.ErrorIs(t, err, service.ErrNotFound)
	view, err := e.events.GetEvent(newCtx, a)
	require.NoError(t, err)
	for _, inv := range view.Invites {
		assert.NotEqual(t, unused, inv.ID)
	}

	require.NoError(t, e.events.RemoveEventManager(e.orgCtx, third, e.org.ID), "a manager leaving")
	assert.NotNil(t, e.revokedAt(t, onThird))
	assert.Nil(t, e.revokedAt(t, onOther))
}

// TK-05 also covers the calls that hand a group buy or event over, add
// managers without the other person's consent, or make a link anyone can
// use to become one.
func TestRule_TK05_TokenCannotTransferOrAddManagers(t *testing.T) {
	e := newEvEnv(t)
	count := func(q string) int {
		t.Helper()
		var n int
		require.NoError(t, e.db.Raw(q).Scan(&n).Error)
		return n
	}
	gb := e.create(t, nil)
	ev := e.createEvent(t, nil).Event.ID
	fixtures.FavoriteManager(t, e.db, e.org.ID, e.plain.ID)
	tok := auth.NewContext(context.Background(), auth.Identity{UserID: e.org.ID, Role: e.org.Role, ViaToken: true})

	untouched := func(what string) {
		t.Helper()
		assert.Equal(t, e.org.ID, e.snapshot(t, gb).CreatorID, what)
		assert.Equal(t, e.org.ID, e.eventRow(t, ev).CreatorID, what)
		assert.Empty(t, e.managerIDs(t, gb), what)
		assert.Empty(t, e.eventRow(t, ev).ManagerIDs, what)
	}
	_, err := e.svc.TransferGroupBuy(tok, gb, e.plain.ID)
	require.ErrorIs(t, err, service.ErrPermissionDenied, "TransferGroupBuy")
	_, err = e.events.TransferEvent(tok, ev, e.plain.ID)
	require.ErrorIs(t, err, service.ErrPermissionDenied, "TransferEvent")
	_, err = e.svc.AddManagersFromFavorites(tok, gb, []string{e.plain.ID})
	require.ErrorIs(t, err, service.ErrPermissionDenied, "AddManagersFromFavorites")
	_, err = e.events.AddEventManagersFromFavorites(tok, ev, []string{e.plain.ID})
	require.ErrorIs(t, err, service.ErrPermissionDenied, "AddEventManagersFromFavorites")
	_, _, err = e.svc.CreateManagerInvite(tok, gb, nil)
	require.ErrorIs(t, err, service.ErrPermissionDenied, "CreateManagerInvite")
	_, _, err = e.events.CreateEventManagerInvite(tok, ev, nil)
	require.ErrorIs(t, err, service.ErrPermissionDenied, "CreateEventManagerInvite")
	untouched("a refused call changes nothing")
	assert.Zero(t, count(`SELECT count(*) FROM manager_invites`), "no invite was made")

	// The refusal does not depend on the ID, so it tells a token nothing.
	_, err = e.svc.TransferGroupBuy(tok, fixtures.ID("nope"), e.plain.ID)
	require.ErrorIs(t, err, service.ErrPermissionDenied)
	_, err = e.svc.AddManagersFromFavorites(context.Background(), gb, []string{e.plain.ID})
	require.ErrorIs(t, err, service.ErrUnauthorized, "a guest is still unauthenticated")

	// Calls not named stay open to a token.
	inv, _, err := e.svc.CreateManagerInvite(e.orgCtx, gb, nil)
	require.NoError(t, err, "the same call works with a session")
	require.NoError(t, e.svc.RevokeManagerInvite(tok, inv.ID), "RevokeManagerInvite is not in this rule")
	_, _, err = e.events.CreateEventManagerInvite(e.orgCtx, ev, nil)
	require.NoError(t, err)
	_, err = e.users.UpdateMe(tok, "新名字", "line", "@new")
	require.NoError(t, err, "UpdateMe is not in this rule")

	// The same calls work with a session.
	_, err = e.svc.AddManagersFromFavorites(e.orgCtx, gb, []string{e.plain.ID})
	require.NoError(t, err)
	_, err = e.events.AddEventManagersFromFavorites(e.orgCtx, ev, []string{e.plain.ID})
	require.NoError(t, err)
	require.NoError(t, e.svc.RemoveManager(tok, gb, e.plain.ID), "RemoveManager is not in this rule")
	require.NoError(t, e.events.RemoveEventManager(tok, ev, e.plain.ID), "RemoveEventManager is not in this rule")
	_, err = e.svc.TransferGroupBuy(e.orgCtx, gb, e.plain.ID)
	require.NoError(t, err)
	_, err = e.events.TransferEvent(e.orgCtx, ev, e.plain.ID)
	require.NoError(t, err)
	assert.Equal(t, e.plain.ID, e.eventRow(t, ev).CreatorID)
}
