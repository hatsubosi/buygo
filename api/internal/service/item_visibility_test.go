package service_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/hatsubosi/buygo/api/internal/domain/groupbuy"
	"github.com/hatsubosi/buygo/api/internal/domain/lifecycle"
	"github.com/hatsubosi/buygo/api/internal/domain/user"
	"github.com/hatsubosi/buygo/api/internal/domain/visibility"
	"github.com/hatsubosi/buygo/api/internal/service"
	"github.com/hatsubosi/buygo/api/internal/testutil/fixtures"
)

// The state a group buy or an event is in, for the tables below. "lapsed" is
// stored open with its deadline passed, which counts as closed (A-1).
var visStates = []string{"draft", "open", "closed", "lapsed", "archived"}

// outcome names what a read answered: ok, or the error's kind.
func outcome(err error) string {
	switch {
	case err == nil:
		return "ok"
	case errors.Is(err, service.ErrNotFound):
		return "not found"
	case errors.Is(err, service.ErrUnauthorized):
		return "unauthenticated"
	case errors.Is(err, service.ErrPermissionDenied):
		return "permission denied"
	}
	return "other: " + err.Error()
}

// visCase is what GB-25 and EV-07 say about one kind of thing; the group buy
// and the event tests fill it in and share the table.
type visCase struct {
	// callers: the same people for both kinds. "member with an order" has
	// an order or a registration in the thing.
	callers map[string]context.Context
	// put moves the thing to a state of visStates, and sets its visibility.
	put func(t *testing.T, state string, v visibility.Visibility)
	// read is the single read; it returns the title seen, "" when none.
	read func(ctx context.Context) (string, error)
}

// as today: draft only for those who run it; archived also for those with
// an order or a registration; open and closed for everyone who can read.
var visAsToday = map[string]map[string]string{
	"guest":                   {"draft": "not found", "open": "ok", "closed": "ok", "lapsed": "ok", "archived": "not found"},
	"member":                  {"draft": "not found", "open": "ok", "closed": "ok", "lapsed": "ok", "archived": "not found"},
	"member with an order":    {"draft": "not found", "open": "ok", "closed": "ok", "lapsed": "ok", "archived": "ok"},
	"access token":            {"draft": "not found", "open": "ok", "closed": "ok", "lapsed": "ok", "archived": "not found"},
	"creator":                 {"draft": "ok", "open": "ok", "closed": "ok", "lapsed": "ok", "archived": "ok"},
	"manager":                 {"draft": "ok", "open": "ok", "closed": "ok", "lapsed": "ok", "archived": "ok"},
	"system administrator":    {"draft": "ok", "open": "ok", "closed": "ok", "lapsed": "ok", "archived": "ok"},
	"organizer, not involved": {"draft": "not found", "open": "ok", "closed": "ok", "lapsed": "ok", "archived": "not found"},
}

// differences are the cells where signed_in answers otherwise than everyone:
// a guest who could read it as a member is told to sign in. A draft and an
// archived one stay not found for a guest, so the answer never reveals them.
var visDifferences = map[string]map[string]string{
	"guest": {"open": "unauthenticated", "closed": "unauthenticated", "lapsed": "unauthenticated"},
}

func runVisibilityTable(t *testing.T, c visCase) {
	t.Helper()
	for _, v := range []visibility.Visibility{visibility.Everyone, visibility.SignedIn} {
		for caller, ctx := range c.callers {
			for _, state := range visStates {
				want := visAsToday[caller][state]
				if v == visibility.SignedIn {
					if d, ok := visDifferences[caller][state]; ok {
						want = d
					}
				}
				c.put(t, state, v)
				title, err := c.read(ctx)
				assert.Equal(t, want, outcome(err), "%s reads a %s one that is %s", caller, v, state)
				if err != nil {
					assert.Empty(t, title, "an error returns nothing of it: %s, %s, %s", caller, v, state)
				}
			}
		}
	}
	// The guest's answer for the differing cells is Unauthenticated itself, not a wrapped other.
	assert.NotEmpty(t, visDifferences["guest"])
}

func callersFor(e *evEnv, member, joined *user.User) map[string]context.Context {
	return map[string]context.Context{
		"guest":                   context.Background(),
		"member":                  fixtures.AuthContext(member),
		"member with an order":    fixtures.AuthContext(joined),
		"access token":            viaToken(member),
		"creator":                 e.orgCtx,
		"manager":                 e.mgrCtx,
		"system administrator":    e.adminCtx,
		"organizer, not involved": e.strangerCtx,
	}
}

// GB-25: the order of checks of GetGroupBuy: not found (GB-05, GB-06) first,
// then unauthenticated for a guest on a signed-in one; the answer for every
// cell is the one it was before, except the guest's on an open or closed one.
func TestRule_GB25_ReadingASignedInGroupBuy(t *testing.T) {
	e := newEvEnv(t)
	id := e.ready(t)
	member := fixtures.User(t, e.db, "vis-member", user.RoleUser)
	buyer := fixtures.User(t, e.db, "vis-buyer", user.RoleUser)
	fixtures.Order(t, e.db, "vis-order", id, buyer.ID)
	past := e.clk.Now().Add(-time.Hour)

	runVisibilityTable(t, visCase{
		callers: callersFor(e, member, buyer),
		put: func(t *testing.T, state string, v visibility.Visibility) {
			t.Helper()
			status, deadline := map[string]struct {
				s groupbuy.GroupBuyStatus
				d *time.Time
			}{
				"draft": {groupbuy.GroupBuyStatusDraft, nil}, "open": {groupbuy.GroupBuyStatusActive, nil},
				"closed": {groupbuy.GroupBuyStatusEnded, nil}, "lapsed": {groupbuy.GroupBuyStatusActive, &past},
				"archived": {groupbuy.GroupBuyStatusArchived, nil},
			}[state].s, map[string]*time.Time{"lapsed": &past}[state]
			e.put(t, id, lcState{state, status, deadline})
			require.NoError(t, e.db.Exec(`UPDATE group_buys SET visibility = ? WHERE id = ?`, string(v), id).Error)
		},
		read: func(ctx context.Context) (string, error) {
			v, err := e.svc.GetGroupBuy(ctx, id)
			if err != nil {
				assert.Nil(t, v)
				return "", err
			}
			return v.GroupBuy.Title, nil
		},
	})

	t.Run("the guest's answer names nothing of the group buy", func(t *testing.T) {
		e.put(t, id, lcState{"open", groupbuy.GroupBuyStatusActive, nil})
		require.NoError(t, e.db.Exec(`UPDATE group_buys SET visibility = 'signed_in' WHERE id = ?`, id).Error)
		_, err := e.svc.GetGroupBuy(context.Background(), id)
		require.ErrorIs(t, err, service.ErrUnauthorized)
		assert.NotContains(t, err.Error(), "東京代購")
	})
}

// EV-07: the same for GetEvent.
func TestRule_EV07_ReadingASignedInEvent(t *testing.T) {
	e := newEvEnv(t)
	id := e.readyEvent(t)
	member := fixtures.User(t, e.db, "vis-member", user.RoleUser)
	registrant := fixtures.User(t, e.db, "vis-registrant", user.RoleUser)
	fixtures.Registration(t, e.db, "vis-registration", id, registrant.ID)
	past := e.clk.Now().Add(-time.Hour)

	runVisibilityTable(t, visCase{
		callers: callersFor(e, member, registrant),
		put: func(t *testing.T, state string, v visibility.Visibility) {
			t.Helper()
			status := map[string]lifecycle.Status{"draft": lifecycle.Draft, "open": lifecycle.Open, "closed": lifecycle.Closed,
				"lapsed": lifecycle.Open, "archived": lifecycle.Archived}[state]
			var deadline *time.Time
			if state == "lapsed" {
				deadline = &past
			}
			e.putEvent(t, id, status, deadline)
			require.NoError(t, e.db.Exec(`UPDATE events SET visibility = ? WHERE id = ?`, string(v), id).Error)
		},
		read: func(ctx context.Context) (string, error) {
			v, err := e.events.GetEvent(ctx, id)
			if err != nil {
				assert.Nil(t, v)
				return "", err
			}
			return v.Event.Title, nil
		},
	})
}

// GB-25, EV-07, HM-04: a signed-in group buy or event is in no list and is
// never featured, for any caller; the lists of those who run things and the
// sysadmin's list still hold it.
func TestRule_HM04_SignedInNeverOnHome(t *testing.T) {
	e := newEvEnv(t)
	gbID := e.ready(t)
	evID := e.readyEvent(t)
	e.put(t, gbID, lcState{"open", groupbuy.GroupBuyStatusActive, nil})
	e.putEvent(t, evID, lifecycle.Open, nil)
	member := fixtures.User(t, e.db, "vis-member", user.RoleUser)
	buyer := fixtures.User(t, e.db, "vis-buyer", user.RoleUser)
	fixtures.Order(t, e.db, "vis-order", gbID, buyer.ID)
	home := service.NewHomeService(e.svc, e.events)
	callers := callersFor(e, member, buyer)

	listed := func(ctx context.Context) (gbs, evs []string, featured *service.Featured) {
		t.Helper()
		gl, _, err := e.svc.ListGroupBuys(ctx, 0, 0)
		require.NoError(t, err)
		for _, v := range gl {
			gbs = append(gbs, v.GroupBuy.ID)
		}
		el, _, err := e.events.ListEvents(ctx, 0, 0)
		require.NoError(t, err)
		for _, v := range el {
			evs = append(evs, v.Event.ID)
		}
		featured, err = home.GetHomeFeatured(ctx)
		require.NoError(t, err)
		return
	}
	for name, ctx := range callers {
		gbs, evs, f := listed(ctx)
		assert.Equal(t, []string{gbID}, gbs, "%s sees the group buy listed while it is for everyone", name)
		assert.Equal(t, []string{evID}, evs, "%s sees the event listed while it is for everyone", name)
		require.NotNil(t, f, name)
		assert.Equal(t, gbID, f.GroupBuyID, name)
	}

	require.NoError(t, e.db.Exec(`UPDATE group_buys SET visibility = 'signed_in' WHERE id = ?`, gbID).Error)
	for name, ctx := range callers {
		gbs, evs, f := listed(ctx)
		assert.Empty(t, gbs, "%s: the signed-in group buy is not listed", name)
		assert.Equal(t, []string{evID}, evs, name)
		require.NotNil(t, f, name)
		assert.Equal(t, evID, f.EventID, "%s: the featured pick falls to the event", name)
	}

	require.NoError(t, e.db.Exec(`UPDATE events SET visibility = 'signed_in' WHERE id = ?`, evID).Error)
	for name, ctx := range callers {
		gbs, evs, f := listed(ctx)
		assert.Empty(t, gbs, name)
		assert.Empty(t, evs, "%s: the signed-in event is not listed", name)
		assert.Nil(t, f, "%s: nothing is featured", name)
	}

	// Not changed: the lists of those who run them, the sysadmin's list,
	// the buyer's orders and the to-do list.
	managed, _, err := e.svc.ListManagerGroupBuys(e.orgCtx, false, 0, 0)
	require.NoError(t, err)
	require.Len(t, managed, 1)
	assert.Equal(t, visibility.SignedIn, managed[0].GroupBuy.Visibility)
	all, _, err := e.svc.ListAllGroupBuys(e.adminCtx, "", 0, 0)
	require.NoError(t, err)
	assert.Len(t, all, 1)
	managedEv, _, err := e.events.ListManagerEvents(e.orgCtx, false, 0, 0)
	require.NoError(t, err)
	assert.Len(t, managedEv, 1)
	allEv, _, err := e.events.ListAllEvents(e.adminCtx, "", 0, 0)
	require.NoError(t, err)
	assert.Len(t, allEv, 1)

	orders, total, err := e.svc.GetMyOrders(callers["member with an order"], 0, 0)
	require.NoError(t, err)
	require.Equal(t, 1, total, "people who ordered keep their order page")
	assert.Equal(t, gbID, orders[0].GroupBuy.ID)
}

// GB-25, EV-07: creating and changing the setting. Unspecified is everyone,
// an unknown value is refused and saves nothing, and the creator, a manager
// and a sysadmin may change it at any status they can change settings in.
func TestRule_GB25_SettingIsSavedByCreateAndUpdate(t *testing.T) {
	e := newEvEnv(t)

	t.Run("group buy", func(t *testing.T) {
		unset, err := e.svc.CreateGroupBuy(e.orgCtx, withSettings(nil))
		require.NoError(t, err)
		assert.Equal(t, visibility.Everyone, unset.GroupBuy.Visibility, "unspecified is everyone")
		created, err := e.svc.CreateGroupBuy(e.orgCtx, withSettings(func(in *service.GroupBuySettingsInput) { in.Visibility = visibility.SignedIn }))
		require.NoError(t, err)
		id := created.GroupBuy.ID
		assert.Equal(t, visibility.SignedIn, created.GroupBuy.Visibility)
		assert.Equal(t, visibility.SignedIn, e.snapshot(t, id).Visibility, "read back")

		_, err = e.svc.CreateGroupBuy(e.orgCtx, withSettings(func(in *service.GroupBuySettingsInput) { in.Visibility = "friends" }))
		require.ErrorIs(t, err, service.ErrInvalidArgument)
		_, _, err = e.svc.UpdateGroupBuy(e.orgCtx, id, withSettings(func(in *service.GroupBuySettingsInput) { in.Visibility = "friends" }))
		require.ErrorIs(t, err, service.ErrInvalidArgument)
		assert.Equal(t, visibility.SignedIn, e.snapshot(t, id).Visibility, "the refused change saved nothing")

		fixtures.GroupBuyManager(t, e.db, id, e.manager.ID)
		_, err = e.svc.AddProduct(e.orgCtx, id, service.ProductInput{Name: "抹茶", PriceOriginal: "300"})
		require.NoError(t, err)
		for _, st := range []groupbuy.GroupBuyStatus{groupbuy.GroupBuyStatusDraft, groupbuy.GroupBuyStatusActive, groupbuy.GroupBuyStatusEnded} {
			e.setStatus(t, id, st)
			for name, ctx := range map[string]context.Context{"creator": e.orgCtx, "manager": e.mgrCtx, "sysadmin": e.adminCtx} {
				for _, v := range []visibility.Visibility{visibility.Everyone, visibility.SignedIn} {
					_, _, err := e.svc.UpdateGroupBuy(ctx, id, withSettings(func(in *service.GroupBuySettingsInput) { in.Visibility = v }))
					require.NoError(t, err, "%s sets %s in status %v", name, v, st)
					assert.Equal(t, v, e.snapshot(t, id).Visibility)
				}
			}
		}
		_, _, err = e.svc.UpdateGroupBuy(e.orgCtx, id, withSettings(nil))
		require.NoError(t, err)
		assert.Equal(t, visibility.Everyone, e.snapshot(t, id).Visibility, "an update that does not say means everyone")
	})

	t.Run("event", func(t *testing.T) {
		unset := e.createEvent(t, nil)
		assert.Equal(t, visibility.Everyone, unset.Event.Visibility, "unspecified is everyone")
		created := e.createEvent(t, func(in *service.EventInput) { in.Settings.Visibility = visibility.SignedIn })
		id := created.Event.ID
		assert.Equal(t, visibility.SignedIn, created.Event.Visibility)
		assert.Equal(t, visibility.SignedIn, e.eventRow(t, id).Visibility, "read back")

		bad := inputOf(e.eventRow(t, id))
		bad.Settings.Visibility = "friends"
		_, err := e.events.CreateEvent(e.orgCtx, withEvent(func(in *service.EventInput) { in.Settings.Visibility = "friends" }))
		require.ErrorIs(t, err, service.ErrInvalidArgument)
		_, err = e.events.UpdateEvent(e.orgCtx, id, bad)
		require.ErrorIs(t, err, service.ErrInvalidArgument)
		assert.Equal(t, visibility.SignedIn, e.eventRow(t, id).Visibility, "the refused change saved nothing")

		fixtures.EventManager(t, e.db, id, e.manager.ID)
		for _, st := range []lifecycle.Status{lifecycle.Draft, lifecycle.Open, lifecycle.Closed} {
			e.putEvent(t, id, st, nil)
			for name, ctx := range map[string]context.Context{"creator": e.orgCtx, "manager": e.mgrCtx, "sysadmin": e.adminCtx} {
				for _, v := range []visibility.Visibility{visibility.Everyone, visibility.SignedIn} {
					in := inputOf(e.eventRow(t, id))
					in.Settings.Visibility = v
					_, err := e.events.UpdateEvent(ctx, id, in)
					require.NoError(t, err, "%s sets %s in status %v", name, v, st)
					assert.Equal(t, v, e.eventRow(t, id).Visibility)
				}
			}
		}
		in := inputOf(e.eventRow(t, id))
		in.Settings.Visibility = visibility.Unspecified
		_, err = e.events.UpdateEvent(e.orgCtx, id, in)
		require.NoError(t, err)
		assert.Equal(t, visibility.Everyone, e.eventRow(t, id).Visibility, "an update that does not say means everyone")
	})
}

// AZ-01 with the new field: someone who does not run a group buy or an event
// cannot change who sees it, whatever the status, and nothing is saved.
func TestRule_GB25_StrangerCannotChangeWhoSees(t *testing.T) {
	e := newEvEnv(t)
	gbID := e.ready(t)
	evID := e.readyEvent(t)
	e.put(t, gbID, lcState{"open", groupbuy.GroupBuyStatusActive, nil})
	e.putEvent(t, evID, lifecycle.Open, nil)

	for name, ctx := range map[string]context.Context{"organizer who does not run them": e.strangerCtx, "member": fixtures.AuthContext(e.plain)} {
		_, _, err := e.svc.UpdateGroupBuy(ctx, gbID, withSettings(func(in *service.GroupBuySettingsInput) { in.Visibility = visibility.SignedIn }))
		require.Error(t, err, name)
		assert.Contains(t, []string{"permission denied", "not found"}, outcome(err), name)
		in := inputOf(e.eventRow(t, evID))
		in.Settings.Visibility = visibility.SignedIn
		_, err = e.events.UpdateEvent(ctx, evID, in)
		require.Error(t, err, name)
		assert.Contains(t, []string{"permission denied", "not found"}, outcome(err), name)
	}
	assert.Equal(t, visibility.Everyone, e.snapshot(t, gbID).Visibility)
	assert.Equal(t, visibility.Everyone, e.eventRow(t, evID).Visibility)
}
