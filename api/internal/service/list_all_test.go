package service_test

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/hatsubosi/buygo/api/internal/domain/groupbuy"
	"github.com/hatsubosi/buygo/api/internal/domain/lifecycle"
	"github.com/hatsubosi/buygo/api/internal/domain/user"
	"github.com/hatsubosi/buygo/api/internal/service"
	"github.com/hatsubosi/buygo/api/internal/testutil/fixtures"
)

// A sysadmin lists every group buy and event of every organizer, drafts and
// archived ones included, each with its creator and its count.
func TestRule_SA02_SysadminSeesEverything(t *testing.T) {
	t.Run("ListAllGroupBuys", func(t *testing.T) {
		e := newGBEnv(t)
		admin := fixtures.AuthContext(fixtures.User(t, e.db, "admin", user.RoleSysAdmin))
		other := fixtures.User(t, e.db, "other-organizer", user.RoleOrganizer)

		draft := e.create(t, nil)
		e.clk.Advance(time.Hour)
		open := e.create(t, nil)
		e.setStatus(t, open, groupbuy.GroupBuyStatusActive)
		e.clk.Advance(time.Hour)
		v, err := e.svc.CreateGroupBuy(fixtures.AuthContext(other), fullSettings())
		require.NoError(t, err)
		archived := v.GroupBuy.ID
		e.setStatus(t, archived, groupbuy.GroupBuyStatusArchived)
		fixtures.Order(t, e.db, "o1", open, fixtures.User(t, e.db, "m1", user.RoleUser).ID)
		fixtures.Order(t, e.db, "o2", open, fixtures.User(t, e.db, "m2", user.RoleUser).ID)
		fixtures.Order(t, e.db, "o3", archived, fixtures.User(t, e.db, "m3", user.RoleUser).ID)

		list, total, err := e.svc.ListAllGroupBuys(admin, "", 0, 0)
		require.NoError(t, err)
		assert.Equal(t, 3, total)
		require.Len(t, list, 3)
		type row struct {
			id, creator string
			status      groupbuy.GroupBuyStatus
			orders      int
		}
		var got []row
		for _, v := range list {
			require.NotNil(t, v.GroupBuy.Creator)
			assert.True(t, v.CanManage && v.IsCreator, "a sysadmin has the creator's rights")
			got = append(got, row{v.GroupBuy.ID, v.GroupBuy.Creator.ID, v.GroupBuy.Status, v.OrderCount})
		}
		assert.Equal(t, []row{
			{archived, other.ID, groupbuy.GroupBuyStatusArchived, 1},
			{open, e.org.ID, groupbuy.GroupBuyStatusActive, 2},
			{draft, e.org.ID, groupbuy.GroupBuyStatusDraft, 0},
		}, got)

		page, total, err := e.svc.ListAllGroupBuys(admin, "", 1, 1)
		require.NoError(t, err)
		assert.Equal(t, 3, total)
		require.Len(t, page, 1)
		assert.Equal(t, 2, page[0].OrderCount, "the count of the row itself, on any page")

		_, _, err = e.svc.ListAllGroupBuys(e.orgCtx, "", 0, 0)
		require.ErrorIs(t, err, service.ErrPermissionDenied)
	})

	t.Run("ListAllEvents", func(t *testing.T) {
		e := newEvEnv(t)
		other := fixtures.User(t, e.db, "sa02-organizer", user.RoleOrganizer)

		draft := e.createEvent(t, nil).Event.ID
		e.clk.Advance(time.Hour)
		open := e.createEvent(t, nil).Event.ID
		e.putEvent(t, open, lifecycle.Open, nil)
		e.clk.Advance(time.Hour)
		v, err := e.events.CreateEvent(fixtures.AuthContext(other), evInput())
		require.NoError(t, err)
		archived := v.Event.ID
		e.putEvent(t, archived, lifecycle.Archived, nil)
		fixtures.Registration(t, e.db, "r1", open, fixtures.User(t, e.db, "sa02-m1", user.RoleUser).ID)
		fixtures.Registration(t, e.db, "r2", open, fixtures.User(t, e.db, "sa02-m2", user.RoleUser).ID)
		fixtures.Registration(t, e.db, "r3", archived, fixtures.User(t, e.db, "sa02-m3", user.RoleUser).ID)

		list, total, err := e.events.ListAllEvents(e.adminCtx, "", 0, 0)
		require.NoError(t, err)
		assert.Equal(t, 3, total)
		require.Len(t, list, 3)
		type row struct {
			id, creator   string
			status        lifecycle.Status
			registrations int
		}
		var got []row
		for _, v := range list {
			require.NotNil(t, v.Event.Creator)
			assert.True(t, v.CanManage && v.IsCreator, "a sysadmin has the creator's rights")
			got = append(got, row{v.Event.ID, v.Event.Creator.ID, v.Event.Status, v.RegistrationCount})
		}
		assert.Equal(t, []row{
			{archived, other.ID, lifecycle.Archived, 1},
			{open, e.org.ID, lifecycle.Open, 2},
			{draft, e.org.ID, lifecycle.Draft, 0},
		}, got)

		page, total, err := e.events.ListAllEvents(e.adminCtx, "", 1, 1)
		require.NoError(t, err)
		assert.Equal(t, 3, total)
		require.Len(t, page, 1)
		assert.Equal(t, 2, page[0].RegistrationCount, "the count of the row itself, on any page")

		_, _, err = e.events.ListAllEvents(e.orgCtx, "", 0, 0)
		require.ErrorIs(t, err, service.ErrPermissionDenied)
	})
}
