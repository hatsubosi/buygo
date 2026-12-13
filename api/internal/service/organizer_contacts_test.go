package service_test

import (
	"context"
	"fmt"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/hatsubosi/buygo/api/internal/domain/groupbuy"
	"github.com/hatsubosi/buygo/api/internal/domain/lifecycle"
	"github.com/hatsubosi/buygo/api/internal/domain/organizer"
	"github.com/hatsubosi/buygo/api/internal/domain/user"
	"github.com/hatsubosi/buygo/api/internal/service"
	"github.com/hatsubosi/buygo/api/internal/testutil/fixtures"
)

// organizerContactsCase is what GB-23 and EV-05 say about the contacts of one
// kind of thing; the group buy and the event tests fill it in and share the
// checks.
type organizerContactsCase struct {
	// save stores contacts as the given caller; it returns the error.
	save func(ctx context.Context, items []organizer.Contact, v organizer.Visibility) error
	// saveUnset saves the settings without any contacts field.
	saveUnset func(t *testing.T)
	// read is the contacts the caller gets from the single read.
	read func(t *testing.T, ctx context.Context) organizer.Contacts
	// lists are the contacts every list RPC shows for each row of this thing.
	lists func(t *testing.T) map[string][]organizer.Contacts
	// creator, manager, admin, guest, member (no order or registration) and
	// participant (has one) are callers.
	creator, manager, admin, guest, member, participant context.Context
}

func someContacts() []organizer.Contact {
	return []organizer.Contact{
		{Label: "小安", Platform: "line", Handle: "an_buygo"},
		{Label: "客服", Platform: "discord", Handle: "buygo#1234"},
	}
}

func runOrganizerContactsRules(t *testing.T, c organizerContactsCase) {
	t.Helper()
	items := someContacts()
	hidden := organizer.Contacts{}

	t.Run("who sees what", func(t *testing.T) {
		for _, vis := range []organizer.Visibility{organizer.Participants, organizer.Everyone} {
			require.NoError(t, c.save(c.creator, items, vis))
			want := organizer.Contacts{Items: items, Visibility: vis}
			everyone := vis == organizer.Everyone
			for name, ctx := range map[string]context.Context{
				"creator": c.creator, "manager": c.manager, "sysadmin": c.admin, "participant": c.participant,
			} {
				assert.Equal(t, want, c.read(t, ctx), "%s sees them (%s)", name, vis)
			}
			for name, ctx := range map[string]context.Context{"guest": c.guest, "member without an order": c.member} {
				if everyone {
					assert.Equal(t, want, c.read(t, ctx), "%s sees them (%s)", name, vis)
				} else {
					assert.Equal(t, hidden, c.read(t, ctx), "%s gets nothing, not even the visibility (%s)", name, vis)
				}
			}
		}
	})

	t.Run("lists never carry them", func(t *testing.T) {
		require.NoError(t, c.save(c.creator, items, organizer.Everyone))
		lists := c.lists(t)
		require.NotEmpty(t, lists)
		for name, rows := range lists {
			require.NotEmpty(t, rows, name)
			for _, row := range rows {
				assert.Equal(t, hidden, row, "%s", name)
			}
		}
	})

	t.Run("a manager who is not the creator can save", func(t *testing.T) {
		other := []organizer.Contact{{Label: "管理員", Platform: "plurk", Handle: "mgr"}}
		require.NoError(t, c.save(c.manager, other, organizer.Participants))
		assert.Equal(t, organizer.Contacts{Items: other, Visibility: organizer.Participants}, c.read(t, c.creator))
	})

	t.Run("round trip keeps order and text", func(t *testing.T) {
		in := []organizer.Contact{
			{Label: "二", Platform: "other", Handle: "b"},
			{Label: "一", Platform: "line", Handle: "a"},
		}
		require.NoError(t, c.save(c.creator, in, organizer.Everyone))
		assert.Equal(t, organizer.Contacts{Items: in, Visibility: organizer.Everyone}, c.read(t, c.creator))
	})

	t.Run("five are accepted, a sixth is rejected", func(t *testing.T) {
		var five []organizer.Contact
		for i := range 5 {
			five = append(five, organizer.Contact{Label: fmt.Sprint("n", i), Platform: "line", Handle: fmt.Sprint("h", i)})
		}
		require.NoError(t, c.save(c.creator, five, organizer.Participants))
		assert.Len(t, c.read(t, c.creator).Items, 5)
		err := c.save(c.creator, append(five, five[0]), organizer.Participants)
		require.ErrorIs(t, err, service.ErrInvalidArgument)
		assert.Len(t, c.read(t, c.creator).Items, 5, "the rejected change saved nothing")
	})

	t.Run("each contact needs a label, a platform and a handle", func(t *testing.T) {
		require.NoError(t, c.save(c.creator, items, organizer.Everyone))
		before := c.read(t, c.creator)
		for name, bad := range map[string]organizer.Contact{
			"no label":         {Platform: "line", Handle: "h"},
			"blank label":      {Label: "  ", Platform: "line", Handle: "h"},
			"no platform":      {Label: "l", Handle: "h"},
			"unknown platform": {Label: "l", Platform: "fax", Handle: "h"},
			"no handle":        {Label: "l", Platform: "line"},
			"blank handle":     {Label: "l", Platform: "line", Handle: "\t"},
		} {
			err := c.save(c.creator, []organizer.Contact{items[0], bad}, organizer.Participants)
			assert.ErrorIs(t, err, service.ErrInvalidArgument, name)
		}
		assert.ErrorIs(t, c.save(c.creator, items, organizer.Visibility("friends")), service.ErrInvalidArgument, "unknown visibility")
		assert.Equal(t, before, c.read(t, c.creator), "rejected changes saved nothing")
	})

	t.Run("limits count characters", func(t *testing.T) {
		with := func(label, handle string) error {
			return c.save(c.creator, []organizer.Contact{{Label: label, Platform: "line", Handle: handle}}, organizer.Participants)
		}
		assert.NoError(t, with(strings.Repeat("字", 50), strings.Repeat("字", 100)), "50 and 100 characters")
		assert.ErrorIs(t, with(strings.Repeat("字", 51), "h"), service.ErrInvalidArgument, "label 51")
		assert.ErrorIs(t, with("l", strings.Repeat("字", 101)), service.ErrInvalidArgument, "handle 101")
		assert.NoError(t, with(" "+strings.Repeat("a", 50)+" ", " "+strings.Repeat("b", 100)+" "), "spaces around do not count")
		got := c.read(t, c.creator).Items[0]
		assert.Equal(t, strings.Repeat("a", 50), got.Label, "trimmed")
		assert.Equal(t, strings.Repeat("b", 100), got.Handle, "trimmed")
	})

	t.Run("an unspecified visibility is saved as participants", func(t *testing.T) {
		require.NoError(t, c.save(c.creator, items, organizer.Unspecified))
		assert.Equal(t, organizer.Contacts{Items: items, Visibility: organizer.Participants}, c.read(t, c.creator))
		assert.Equal(t, hidden, c.read(t, c.guest))
	})

	t.Run("an update without the field clears it", func(t *testing.T) {
		require.NoError(t, c.save(c.creator, items, organizer.Everyone))
		c.saveUnset(t)
		got := c.read(t, c.creator)
		assert.Empty(t, got.Items)
		assert.Equal(t, hidden, c.read(t, c.guest))
	})
}

func TestRule_GB23_OrganizerContacts(t *testing.T) {
	e := newLCEnv(t)
	id := e.ready(t)
	e.setStatus(t, id, groupbuy.GroupBuyStatusActive)
	buyer := fixtures.User(t, e.db, "buyer", user.RoleUser)
	fixtures.Order(t, e.db, "buyer-order", id, buyer.ID)
	member := fixtures.User(t, e.db, "member", user.RoleUser)

	current := withSettings(nil)
	c := organizerContactsCase{
		creator: e.orgCtx, manager: e.mgrCtx, admin: e.adminCtx, guest: context.Background(),
		member: fixtures.AuthContext(member), participant: fixtures.AuthContext(buyer),
	}
	c.save = func(ctx context.Context, items []organizer.Contact, v organizer.Visibility) error {
		in := withSettings(func(in *service.GroupBuySettingsInput) {
			in.OrganizerContacts, in.OrganizerVisibility = items, v
		})
		_, _, err := e.svc.UpdateGroupBuy(ctx, id, in)
		return err
	}
	c.saveUnset = func(t *testing.T) {
		_, _, err := e.svc.UpdateGroupBuy(e.orgCtx, id, current)
		require.NoError(t, err)
	}
	c.read = func(t *testing.T, ctx context.Context) organizer.Contacts {
		v, err := e.svc.GetGroupBuy(ctx, id)
		require.NoError(t, err)
		return v.GroupBuy.OrganizerContacts
	}
	c.lists = func(t *testing.T) map[string][]organizer.Contacts {
		out := map[string][]organizer.Contacts{}
		for name, ctx := range map[string]context.Context{"guest": c.guest, "creator": c.creator, "participant": c.participant} {
			list, _, err := e.svc.ListGroupBuys(ctx, 0, 0)
			require.NoError(t, err)
			for _, v := range list {
				out["ListGroupBuys "+name] = append(out["ListGroupBuys "+name], v.GroupBuy.OrganizerContacts)
			}
		}
		managed, _, err := e.svc.ListManagerGroupBuys(e.orgCtx, false, 0, 0)
		require.NoError(t, err)
		for _, v := range managed {
			out["ListManagerGroupBuys"] = append(out["ListManagerGroupBuys"], v.GroupBuy.OrganizerContacts)
		}
		all, _, err := e.svc.ListAllGroupBuys(e.adminCtx, "", 0, 0)
		require.NoError(t, err)
		for _, v := range all {
			out["ListAllGroupBuys"] = append(out["ListAllGroupBuys"], v.GroupBuy.OrganizerContacts)
		}
		return out
	}
	runOrganizerContactsRules(t, c)

	t.Run("the other RPCs that return a group buy show a manager their own", func(t *testing.T) {
		items := someContacts()
		require.NoError(t, c.save(e.orgCtx, items, organizer.Participants))
		v, err := e.statusRPC(e.orgCtx, id, groupbuy.GroupBuyStatusEnded)
		require.NoError(t, err)
		assert.Equal(t, items, v.GroupBuy.OrganizerContacts.Items, "status")
		tv, err := e.svc.TransferGroupBuy(e.orgCtx, id, e.manager.ID)
		require.NoError(t, err)
		assert.Equal(t, items, tv.GroupBuy.OrganizerContacts.Items, "transfer")
		cv, err := e.svc.CreateGroupBuy(e.orgCtx, withSettings(func(in *service.GroupBuySettingsInput) {
			in.OrganizerContacts = items
		}))
		require.NoError(t, err)
		assert.Equal(t, items, cv.GroupBuy.OrganizerContacts.Items, "create")
		assert.Equal(t, organizer.Participants, cv.GroupBuy.OrganizerContacts.Visibility)
		gv, err := e.svc.GetGroupBuy(e.orgCtx, cv.GroupBuy.ID)
		require.NoError(t, err)
		assert.Equal(t, cv.GroupBuy.OrganizerContacts, gv.GroupBuy.OrganizerContacts, "created and read back")
	})
}

func TestRule_EV05_OrganizerContacts(t *testing.T) {
	e := newEvEnv(t)
	id := e.readyEvent(t)
	e.putEvent(t, id, lifecycle.Open, nil)
	registrant := fixtures.User(t, e.db, "registrant", user.RoleUser)
	fixtures.Registration(t, e.db, "registration", id, registrant.ID)

	c := organizerContactsCase{
		creator: e.orgCtx, manager: e.mgrCtx, admin: e.adminCtx, guest: context.Background(),
		member: fixtures.AuthContext(e.plain), participant: fixtures.AuthContext(registrant),
	}
	c.save = func(ctx context.Context, items []organizer.Contact, v organizer.Visibility) error {
		in := inputOf(e.eventRow(t, id))
		in.Settings.OrganizerContacts, in.Settings.OrganizerVisibility = items, v
		_, err := e.events.UpdateEvent(ctx, id, in)
		return err
	}
	c.saveUnset = func(t *testing.T) {
		in := inputOf(e.eventRow(t, id))
		in.Settings.OrganizerContacts, in.Settings.OrganizerVisibility = nil, organizer.Unspecified
		_, err := e.events.UpdateEvent(e.orgCtx, id, in)
		require.NoError(t, err)
	}
	c.read = func(t *testing.T, ctx context.Context) organizer.Contacts {
		v, err := e.events.GetEvent(ctx, id)
		require.NoError(t, err)
		return v.Event.OrganizerContacts
	}
	c.lists = func(t *testing.T) map[string][]organizer.Contacts {
		out := map[string][]organizer.Contacts{}
		for name, ctx := range map[string]context.Context{"guest": c.guest, "creator": c.creator, "participant": c.participant} {
			list, _, err := e.events.ListEvents(ctx, 0, 0)
			require.NoError(t, err)
			for _, v := range list {
				out["ListEvents "+name] = append(out["ListEvents "+name], v.Event.OrganizerContacts)
			}
		}
		managed, _, err := e.events.ListManagerEvents(e.orgCtx, false, 0, 0)
		require.NoError(t, err)
		for _, v := range managed {
			out["ListManagerEvents"] = append(out["ListManagerEvents"], v.Event.OrganizerContacts)
		}
		all, _, err := e.events.ListAllEvents(e.adminCtx, "", 0, 0)
		require.NoError(t, err)
		for _, v := range all {
			out["ListAllEvents"] = append(out["ListAllEvents"], v.Event.OrganizerContacts)
		}
		return out
	}
	runOrganizerContactsRules(t, c)

	t.Run("the other RPCs that return an event show a manager their own", func(t *testing.T) {
		items := someContacts()
		require.NoError(t, c.save(e.orgCtx, items, organizer.Participants))
		v, err := e.events.UpdateEventStatus(e.orgCtx, id, lifecycle.Closed, nil, false)
		require.NoError(t, err)
		assert.Equal(t, items, v.Event.OrganizerContacts.Items, "status")
		tv, err := e.events.TransferEvent(e.orgCtx, id, e.manager.ID)
		require.NoError(t, err)
		assert.Equal(t, items, tv.Event.OrganizerContacts.Items, "transfer")
		cv := e.createEvent(t, func(in *service.EventInput) { in.Settings.OrganizerContacts = items })
		assert.Equal(t, items, cv.Event.OrganizerContacts.Items, "create")
		assert.Equal(t, organizer.Participants, cv.Event.OrganizerContacts.Visibility)
	})
}
