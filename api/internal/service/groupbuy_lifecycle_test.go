package service_test

import (
	"context"
	"fmt"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/hatsubosi/buygo/api/internal/adapter/repository/postgres/model"
	"github.com/hatsubosi/buygo/api/internal/domain/groupbuy"
	"github.com/hatsubosi/buygo/api/internal/domain/user"
	"github.com/hatsubosi/buygo/api/internal/service"
	"github.com/hatsubosi/buygo/api/internal/testutil/fixtures"
)

// lcEnv adds the people the lifecycle rules tell apart: the creator is the
// organizer of gbEnv; a manager and a sysadmin act on the creator's group
// buys; a stranger is an organizer who has no part in them.
type lcEnv struct {
	*gbEnv
	manager, admin, stranger      *user.User
	mgrCtx, adminCtx, strangerCtx context.Context
	statusRPC                     func(ctx context.Context, id string, to groupbuy.GroupBuyStatus) (*service.GroupBuyView, error)
}

func newLCEnv(t *testing.T) *lcEnv {
	t.Helper()
	e := &lcEnv{gbEnv: newGBEnv(t)}
	e.manager = fixtures.User(t, e.db, "manager", user.RoleOrganizer)
	e.admin = fixtures.User(t, e.db, "admin", user.RoleSysAdmin)
	e.stranger = fixtures.User(t, e.db, "stranger", user.RoleOrganizer)
	e.mgrCtx = fixtures.AuthContext(e.manager)
	e.adminCtx = fixtures.AuthContext(e.admin)
	e.strangerCtx = fixtures.AuthContext(e.stranger)
	e.statusRPC = func(ctx context.Context, id string, to groupbuy.GroupBuyStatus) (*service.GroupBuyView, error) {
		return e.svc.UpdateGroupBuyStatus(ctx, id, to, nil, false)
	}
	return e
}

// ready is a draft that may be opened (every pickup type, both payment
// methods, one product) with the manager added.
func (e *lcEnv) ready(t *testing.T) string {
	t.Helper()
	id := e.create(t, nil)
	_, err := e.svc.AddProduct(e.orgCtx, id, service.ProductInput{Name: "抹茶", PriceOriginal: "300"})
	require.NoError(t, err)
	fixtures.GroupBuyManager(t, e.db, id, e.manager.ID)
	return id
}

// lcState is a stored status plus where the deadline is, so the table test
// can name "open but past its deadline".
type lcState struct {
	name     string
	status   groupbuy.GroupBuyStatus
	deadline *time.Time
}

func (e *lcEnv) put(t *testing.T, id string, s lcState) {
	t.Helper()
	require.NoError(t, e.db.Exec(`UPDATE group_buys SET `+fixtures.StatusTo+`, deadline = ?, updated_at = ? WHERE id = ?`,
		model.GroupBuyStatusText(s.status), s.deadline, gbStart.Add(-24*time.Hour), id).Error)
}

func (e *lcEnv) stored(t *testing.T, id string) (groupbuy.GroupBuyStatus, *time.Time, time.Time) {
	t.Helper()
	gb := e.snapshot(t, id)
	return gb.Status, gb.Deadline, gb.UpdatedAt
}

func TestRule_GB02_StatusTransitions(t *testing.T) {
	e := newLCEnv(t)
	id := e.ready(t)
	past := gbStart.Add(-time.Hour)

	states := []lcState{
		{"draft", groupbuy.GroupBuyStatusDraft, nil},
		{"open", groupbuy.GroupBuyStatusActive, nil},
		{"closed", groupbuy.GroupBuyStatusEnded, nil},
		{"archived", groupbuy.GroupBuyStatusArchived, nil},
		{"open but past deadline", groupbuy.GroupBuyStatusActive, &past},
	}
	targets := []groupbuy.GroupBuyStatus{
		groupbuy.GroupBuyStatusDraft, groupbuy.GroupBuyStatusActive,
		groupbuy.GroupBuyStatusEnded, groupbuy.GroupBuyStatusArchived,
	}
	names := map[groupbuy.GroupBuyStatus]string{
		groupbuy.GroupBuyStatusDraft: "draft", groupbuy.GroupBuyStatusActive: "open",
		groupbuy.GroupBuyStatusEnded: "closed", groupbuy.GroupBuyStatusArchived: "archived",
	}
	actors := []struct {
		name    string
		ctx     context.Context
		creator bool
	}{
		{"creator", e.orgCtx, true},
		{"manager", e.mgrCtx, false},
		{"sysadmin", e.adminCtx, true},
	}

	// The effective status is where a transition starts from (A-1): an open
	// group buy past its deadline is closed.
	effective := func(s lcState) groupbuy.GroupBuyStatus {
		if s.status == groupbuy.GroupBuyStatusActive && s.deadline != nil {
			return groupbuy.GroupBuyStatusEnded
		}
		return s.status
	}
	// want is the A-1 table: the error expected for from -> to by someone
	// who may run it, or nil when it is allowed.
	want := func(s lcState, to groupbuy.GroupBuyStatus, creator bool) error {
		from := effective(s)
		touchesArchive := from == groupbuy.GroupBuyStatusArchived || to == groupbuy.GroupBuyStatusArchived
		if touchesArchive && !creator {
			return service.ErrPermissionDenied
		}
		switch {
		case from == groupbuy.GroupBuyStatusDraft && to == groupbuy.GroupBuyStatusActive,
			from == groupbuy.GroupBuyStatusActive && to == groupbuy.GroupBuyStatusEnded,
			from == groupbuy.GroupBuyStatusEnded && to == groupbuy.GroupBuyStatusActive,
			from == groupbuy.GroupBuyStatusActive && to == groupbuy.GroupBuyStatusDraft,
			from == groupbuy.GroupBuyStatusEnded && to == groupbuy.GroupBuyStatusDraft,
			from != groupbuy.GroupBuyStatusArchived && to == groupbuy.GroupBuyStatusArchived,
			from == groupbuy.GroupBuyStatusArchived && to == groupbuy.GroupBuyStatusEnded:
		default:
			return service.ErrFailedPrecondition
		}
		// Reopening a group buy whose deadline has passed needs a new one (GB-04).
		if to == groupbuy.GroupBuyStatusActive && s.deadline != nil {
			return service.ErrFailedPrecondition
		}
		return nil
	}
	// A stored-open group buy past its deadline asked to close is allowed
	// even though its effective status is already closed.
	wantOf := func(s lcState, to groupbuy.GroupBuyStatus, creator bool) error {
		if s.status == groupbuy.GroupBuyStatusActive && s.deadline != nil && to == groupbuy.GroupBuyStatusEnded {
			return nil
		}
		return want(s, to, creator)
	}

	for _, s := range states {
		for _, to := range targets {
			for _, a := range actors {
				t.Run(fmt.Sprintf("%s to %s by %s", s.name, names[to], a.name), func(t *testing.T) {
					e.put(t, id, s)
					before := e.clk.Now()
					v, err := e.statusRPC(a.ctx, id, to)
					status, _, updatedAt := e.stored(t, id)
					if expected := wantOf(s, to, a.creator); expected != nil {
						require.ErrorIs(t, err, expected)
						assert.Equal(t, s.status, status, "a rejected change writes nothing")
						assert.True(t, updatedAt.Before(before))
						return
					}
					require.NoError(t, err)
					assert.Equal(t, to, status)
					assert.Equal(t, to, v.GroupBuy.Status)
					assert.Equal(t, to, v.EffectiveStatus)
					assert.True(t, v.CanManage)
					assert.Equal(t, a.creator, v.IsCreator)
					assert.True(t, updatedAt.Equal(before), "updated_at is now")
				})
			}
		}
	}

	t.Run("unspecified or unknown target is invalid", func(t *testing.T) {
		e.put(t, id, states[0])
		for _, to := range []groupbuy.GroupBuyStatus{groupbuy.GroupBuyStatusUnspecified, 9} {
			_, err := e.statusRPC(e.orgCtx, id, to)
			require.ErrorIs(t, err, service.ErrInvalidArgument)
		}
	})

	t.Run("who may ask", func(t *testing.T) {
		e.put(t, id, states[1])
		_, err := e.statusRPC(context.Background(), id, groupbuy.GroupBuyStatusEnded)
		require.ErrorIs(t, err, service.ErrUnauthorized)
		_, err = e.statusRPC(e.strangerCtx, id, groupbuy.GroupBuyStatusEnded)
		require.ErrorIs(t, err, service.ErrPermissionDenied, "sees it (open) but does not manage it")

		for _, hidden := range []groupbuy.GroupBuyStatus{groupbuy.GroupBuyStatusDraft, groupbuy.GroupBuyStatusArchived} {
			e.put(t, id, lcState{"hidden", hidden, nil})
			_, err = e.statusRPC(e.strangerCtx, id, groupbuy.GroupBuyStatusEnded)
			require.ErrorIs(t, err, service.ErrNotFound, "GB-05, GB-06")
		}
		_, err = e.statusRPC(e.orgCtx, fixtures.ID("no-such-gb"), groupbuy.GroupBuyStatusEnded)
		require.ErrorIs(t, err, service.ErrNotFound)
	})
}

func TestUpdateGroupBuyStatus_BackToDraftNeedsNoOrders(t *testing.T) {
	e := newLCEnv(t)
	id := e.ready(t)
	for _, from := range []groupbuy.GroupBuyStatus{groupbuy.GroupBuyStatusActive, groupbuy.GroupBuyStatusEnded} {
		e.put(t, id, lcState{"x", from, nil})
		_, err := e.statusRPC(e.orgCtx, id, groupbuy.GroupBuyStatusDraft)
		require.NoError(t, err)
	}

	fixtures.Order(t, e.db, "order-1", id, e.stranger.ID)
	for _, from := range []groupbuy.GroupBuyStatus{groupbuy.GroupBuyStatusActive, groupbuy.GroupBuyStatusEnded} {
		e.put(t, id, lcState{"x", from, nil})
		_, err := e.statusRPC(e.orgCtx, id, groupbuy.GroupBuyStatusDraft)
		require.ErrorIs(t, err, service.ErrFailedPrecondition)
		status, _, _ := e.stored(t, id)
		assert.Equal(t, from, status)
	}
}

func TestRule_GB04_ReopenRequiresFutureOrEmptyDeadline(t *testing.T) {
	e := newLCEnv(t)
	id := e.ready(t)
	past := gbStart.Add(-time.Hour)
	future := gbStart.Add(72 * time.Hour)
	reopen := func(ctx context.Context, deadline *time.Time, clear bool) (*service.GroupBuyView, error) {
		return e.svc.UpdateGroupBuyStatus(ctx, id, groupbuy.GroupBuyStatusActive, deadline, clear)
	}
	// Both "closed with a past deadline" and "open but past its deadline" start
	// from effective status closed.
	for _, s := range []lcState{
		{"closed, deadline passed", groupbuy.GroupBuyStatusEnded, &past},
		{"open but past deadline", groupbuy.GroupBuyStatusActive, &past},
	} {
		t.Run(s.name, func(t *testing.T) {
			e.put(t, id, s)
			_, err := reopen(e.orgCtx, nil, false)
			require.ErrorIs(t, err, service.ErrFailedPrecondition)
			assert.Contains(t, err.Error(), "截止時間")
			status, deadline, _ := e.stored(t, id)
			assert.Equal(t, s.status, status)
			assert.True(t, deadline.Equal(past), "nothing changed")

			e.put(t, id, s)
			v, err := reopen(e.orgCtx, &future, false)
			require.NoError(t, err)
			assert.Equal(t, groupbuy.GroupBuyStatusActive, v.EffectiveStatus)
			require.NotNil(t, v.GroupBuy.Deadline)
			assert.True(t, v.GroupBuy.Deadline.Equal(future))

			e.put(t, id, s)
			v, err = reopen(e.orgCtx, nil, true)
			require.NoError(t, err)
			assert.Equal(t, groupbuy.GroupBuyStatusActive, v.EffectiveStatus)
			assert.Nil(t, v.GroupBuy.Deadline)
		})
	}

	t.Run("a future or empty deadline needs no change", func(t *testing.T) {
		e.put(t, id, lcState{"closed", groupbuy.GroupBuyStatusEnded, &future})
		v, err := reopen(e.orgCtx, nil, false)
		require.NoError(t, err)
		assert.True(t, v.GroupBuy.Deadline.Equal(future))

		e.put(t, id, lcState{"closed", groupbuy.GroupBuyStatusEnded, nil})
		_, err = reopen(e.orgCtx, nil, false)
		require.NoError(t, err)
	})

	t.Run("a draft with a past deadline cannot open either", func(t *testing.T) {
		e.put(t, id, lcState{"draft", groupbuy.GroupBuyStatusDraft, &past})
		_, err := reopen(e.orgCtx, nil, false)
		require.ErrorIs(t, err, service.ErrFailedPrecondition)
		_, err = reopen(e.orgCtx, &future, false)
		require.NoError(t, err)
	})

	t.Run("bad deadline arguments", func(t *testing.T) {
		e.put(t, id, lcState{"closed", groupbuy.GroupBuyStatusEnded, &past})
		_, err := reopen(e.orgCtx, &future, true)
		require.ErrorIs(t, err, service.ErrInvalidArgument, "new deadline together with clear")
		now := e.clk.Now()
		for _, d := range []time.Time{past, now} {
			_, err = reopen(e.orgCtx, &d, false)
			require.ErrorIs(t, err, service.ErrInvalidArgument, "not after now")
		}
		// Only reopening takes a deadline.
		_, err = e.svc.UpdateGroupBuyStatus(e.orgCtx, id, groupbuy.GroupBuyStatusDraft, &future, false)
		require.ErrorIs(t, err, service.ErrInvalidArgument)
		_, err = e.svc.UpdateGroupBuyStatus(e.orgCtx, id, groupbuy.GroupBuyStatusDraft, nil, true)
		require.ErrorIs(t, err, service.ErrInvalidArgument)
		status, deadline, _ := e.stored(t, id)
		assert.Equal(t, groupbuy.GroupBuyStatusEnded, status)
		assert.True(t, deadline.Equal(past))
	})
}

func TestRule_GB09_ManagerCannotManageManagersArchiveDeleteTransfer(t *testing.T) {
	e := newLCEnv(t)
	id := e.ready(t)

	// A manager cannot add or remove managers either (except leaving, FM-04).
	_, _, err := e.svc.CreateManagerInvite(e.mgrCtx, id, nil)
	require.ErrorIs(t, err, service.ErrPermissionDenied)
	inviteID, _, err := e.svc.CreateManagerInvite(e.orgCtx, id, nil)
	require.NoError(t, err)
	require.ErrorIs(t, e.svc.RevokeManagerInvite(e.mgrCtx, inviteID.ID), service.ErrPermissionDenied)
	var revoked int64
	require.NoError(t, e.db.Raw(`SELECT count(*) FROM manager_invites WHERE id = ? AND revoked_at IS NOT NULL`, inviteID.ID).Scan(&revoked).Error)
	assert.Zero(t, revoked)
	fixtures.GroupBuyManager(t, e.db, id, e.stranger.ID)
	require.ErrorIs(t, e.svc.RemoveManager(e.mgrCtx, id, e.stranger.ID), service.ErrPermissionDenied)
	require.NoError(t, e.svc.RemoveManager(e.orgCtx, id, e.stranger.ID))

	// Archive, restore, delete and transfer.
	e.put(t, id, lcState{"closed", groupbuy.GroupBuyStatusEnded, nil})
	_, err = e.statusRPC(e.mgrCtx, id, groupbuy.GroupBuyStatusArchived)
	require.ErrorIs(t, err, service.ErrPermissionDenied)

	e.put(t, id, lcState{"archived", groupbuy.GroupBuyStatusArchived, nil})
	_, err = e.statusRPC(e.mgrCtx, id, groupbuy.GroupBuyStatusEnded)
	require.ErrorIs(t, err, service.ErrPermissionDenied)

	e.put(t, id, lcState{"open", groupbuy.GroupBuyStatusActive, nil})
	require.ErrorIs(t, e.svc.DeleteGroupBuy(e.mgrCtx, id), service.ErrPermissionDenied)
	_, err = e.svc.TransferGroupBuy(e.mgrCtx, id, e.stranger.ID)
	require.ErrorIs(t, err, service.ErrPermissionDenied)
	gb := e.snapshot(t, id)
	assert.Equal(t, e.org.ID, gb.CreatorID)
	assert.Equal(t, []string{e.manager.ID}, gb.ManagerIDs)

	// Everything else a creator does on the status, a manager does too.
	_, err = e.statusRPC(e.mgrCtx, id, groupbuy.GroupBuyStatusEnded)
	require.NoError(t, err)
	_, err = e.statusRPC(e.mgrCtx, id, groupbuy.GroupBuyStatusActive)
	require.NoError(t, err)

	// The creator can do all four.
	_, err = e.statusRPC(e.orgCtx, id, groupbuy.GroupBuyStatusArchived)
	require.NoError(t, err)
	_, err = e.statusRPC(e.orgCtx, id, groupbuy.GroupBuyStatusEnded)
	require.NoError(t, err)
	_, err = e.svc.TransferGroupBuy(e.orgCtx, id, e.stranger.ID)
	require.NoError(t, err)
	require.NoError(t, e.svc.DeleteGroupBuy(e.strangerCtx, id))
}

func TestRule_GB10_DeleteOnlyWithoutOrders(t *testing.T) {
	e := newLCEnv(t)

	t.Run("deletes the group buy with what hangs on it, in any status", func(t *testing.T) {
		for _, s := range []groupbuy.GroupBuyStatus{
			groupbuy.GroupBuyStatusDraft, groupbuy.GroupBuyStatusActive,
			groupbuy.GroupBuyStatusEnded, groupbuy.GroupBuyStatusArchived,
		} {
			id := e.ready(t)
			e.put(t, id, lcState{"x", s, nil})
			require.NoError(t, e.svc.DeleteGroupBuy(e.orgCtx, id))
			for _, table := range []string{"group_buys WHERE id", "products WHERE group_buy_id", "pickup_options WHERE group_buy_id", "group_buy_managers WHERE group_buy_id"} {
				var n int64
				require.NoError(t, e.db.Raw(`SELECT count(*) FROM `+table+` = ?`, id).Scan(&n).Error)
				assert.Zero(t, n, table)
			}
		}
	})

	t.Run("an order blocks it", func(t *testing.T) {
		id := e.ready(t)
		e.put(t, id, lcState{"open", groupbuy.GroupBuyStatusActive, nil})
		fixtures.Order(t, e.db, "order-1", id, e.stranger.ID)
		err := e.svc.DeleteGroupBuy(e.orgCtx, id)
		require.ErrorIs(t, err, service.ErrFailedPrecondition)
		assert.Contains(t, err.Error(), "封存")
		require.ErrorIs(t, e.svc.DeleteGroupBuy(e.adminCtx, id), service.ErrFailedPrecondition)
		assert.Equal(t, e.org.ID, e.snapshot(t, id).CreatorID, "still there")
		// Archiving is the way out.
		_, err = e.statusRPC(e.orgCtx, id, groupbuy.GroupBuyStatusArchived)
		require.NoError(t, err)
	})

	t.Run("who may delete", func(t *testing.T) {
		id := e.ready(t)
		require.ErrorIs(t, e.svc.DeleteGroupBuy(context.Background(), id), service.ErrUnauthorized)
		require.ErrorIs(t, e.svc.DeleteGroupBuy(e.strangerCtx, id), service.ErrNotFound, "a draft is hidden")
		e.put(t, id, lcState{"open", groupbuy.GroupBuyStatusActive, nil})
		require.ErrorIs(t, e.svc.DeleteGroupBuy(e.strangerCtx, id), service.ErrPermissionDenied)
		require.NoError(t, e.svc.DeleteGroupBuy(e.adminCtx, id), "a sysadmin counts as the creator")
		require.ErrorIs(t, e.svc.DeleteGroupBuy(e.orgCtx, id), service.ErrNotFound)
	})
}

func TestRule_GB11_TransferMakesOldCreatorManager(t *testing.T) {
	e := newLCEnv(t)
	id := e.ready(t)
	before := e.clk.Now()
	e.clk.Set(before.Add(time.Hour))

	v, err := e.svc.TransferGroupBuy(e.orgCtx, id, e.stranger.ID)
	require.NoError(t, err)
	// The response is the group buy as the old creator now sees it.
	assert.True(t, v.CanManage)
	assert.False(t, v.IsCreator)
	assert.Equal(t, e.stranger.ID, v.GroupBuy.CreatorID)
	assert.ElementsMatch(t, []string{e.org.ID, e.manager.ID}, v.GroupBuy.ManagerIDs)
	assert.True(t, v.GroupBuy.UpdatedAt.Equal(e.clk.Now()))

	// The old creator is a manager now, so cannot transfer or delete.
	_, err = e.svc.TransferGroupBuy(e.orgCtx, id, e.org.ID)
	require.ErrorIs(t, err, service.ErrPermissionDenied)
	require.ErrorIs(t, e.svc.DeleteGroupBuy(e.orgCtx, id), service.ErrPermissionDenied)

	t.Run("a manager who becomes the creator stops being a manager", func(t *testing.T) {
		v, err := e.svc.TransferGroupBuy(e.strangerCtx, id, e.manager.ID)
		require.NoError(t, err)
		assert.Equal(t, e.manager.ID, v.GroupBuy.CreatorID)
		assert.ElementsMatch(t, []string{e.org.ID, e.stranger.ID}, v.GroupBuy.ManagerIDs)
	})

	t.Run("a sysadmin transfers someone else's group buy", func(t *testing.T) {
		v, err := e.svc.TransferGroupBuy(e.adminCtx, id, e.org.ID)
		require.NoError(t, err)
		assert.Equal(t, e.org.ID, v.GroupBuy.CreatorID)
		assert.True(t, v.IsCreator, "sysadmin counts as the creator")
		assert.Contains(t, v.GroupBuy.ManagerIDs, e.manager.ID, "the old creator is a manager")
		assert.NotContains(t, v.GroupBuy.ManagerIDs, e.org.ID)
	})

	t.Run("any status", func(t *testing.T) {
		for _, s := range []groupbuy.GroupBuyStatus{groupbuy.GroupBuyStatusActive, groupbuy.GroupBuyStatusEnded, groupbuy.GroupBuyStatusArchived} {
			e.put(t, id, lcState{"x", s, nil})
			cur := e.snapshot(t, id).CreatorID
			next := e.stranger.ID
			if cur == next {
				next = e.org.ID
			}
			_, err := e.svc.TransferGroupBuy(e.adminCtx, id, next)
			require.NoError(t, err, s)
		}
	})

	t.Run("rejected transfers change nothing", func(t *testing.T) {
		cur := e.snapshot(t, id)
		_, err := e.svc.TransferGroupBuy(e.adminCtx, id, fixtures.ID("no-such-user"))
		require.ErrorIs(t, err, service.ErrNotFound)
		_, err = e.svc.TransferGroupBuy(e.adminCtx, id, cur.CreatorID)
		require.ErrorIs(t, err, service.ErrInvalidArgument)
		_, err = e.svc.TransferGroupBuy(context.Background(), id, e.org.ID)
		require.ErrorIs(t, err, service.ErrUnauthorized)
		after := e.snapshot(t, id)
		assert.Equal(t, cur.CreatorID, after.CreatorID)
		assert.ElementsMatch(t, cur.ManagerIDs, after.ManagerIDs)

		other := e.create(t, nil) // a hidden draft of the organizer
		_, err = e.svc.TransferGroupBuy(e.strangerCtx, other, e.stranger.ID)
		require.ErrorIs(t, err, service.ErrNotFound)
		e.put(t, other, lcState{"open", groupbuy.GroupBuyStatusActive, nil})
		_, err = e.svc.TransferGroupBuy(e.strangerCtx, other, e.stranger.ID)
		require.ErrorIs(t, err, service.ErrPermissionDenied)
	})
}

func TestRule_GB15_OpenRequiresAtLeastOnePickupOption(t *testing.T) {
	e := newLCEnv(t)
	id := e.ready(t)
	_, _, err := e.update(id, func(in *service.GroupBuySettingsInput) { in.PickupOptions = nil })
	require.NoError(t, err, "a draft may have none")

	_, err = e.statusRPC(e.orgCtx, id, groupbuy.GroupBuyStatusActive)
	require.ErrorIs(t, err, service.ErrFailedPrecondition)
	assert.Contains(t, err.Error(), "取貨方式")
	assert.Equal(t, groupbuy.GroupBuyStatusDraft, e.snapshot(t, id).Status)

	_, _, err = e.update(id, func(in *service.GroupBuySettingsInput) {
		in.PickupOptions = []service.PickupOptionInput{{Type: groupbuy.PickupTypeSelf}}
	})
	require.NoError(t, err)
	_, err = e.statusRPC(e.orgCtx, id, groupbuy.GroupBuyStatusActive)
	require.NoError(t, err)
}

func TestRule_GB16_OpenRequiresAtLeastOnePaymentMethod(t *testing.T) {
	e := newLCEnv(t)
	id := e.ready(t)
	_, _, err := e.update(id, func(in *service.GroupBuySettingsInput) {
		in.Payment = &service.PaymentSettingsInput{}
	})
	require.NoError(t, err, "a draft may have none")

	_, err = e.statusRPC(e.orgCtx, id, groupbuy.GroupBuyStatusActive)
	require.ErrorIs(t, err, service.ErrFailedPrecondition)
	assert.Contains(t, err.Error(), "付款方式")
	assert.Equal(t, groupbuy.GroupBuyStatusDraft, e.snapshot(t, id).Status)

	for name, pay := range map[string]*service.PaymentSettingsInput{
		"cash only":     {CashEnabled: true},
		"transfer only": {TransferEnabled: true, TransferInstructions: "台銀 004-123"},
	} {
		t.Run(name, func(t *testing.T) {
			_, _, err := e.update(id, func(in *service.GroupBuySettingsInput) { in.Payment = pay })
			require.NoError(t, err)
			_, err = e.statusRPC(e.orgCtx, id, groupbuy.GroupBuyStatusActive)
			require.NoError(t, err)
			e.put(t, id, lcState{"draft", groupbuy.GroupBuyStatusDraft, nil})
		})
	}
}

func TestUpdateGroupBuyStatus_OpenRequiresAProduct(t *testing.T) {
	e := newLCEnv(t)
	id := e.create(t, nil)
	_, err := e.statusRPC(e.orgCtx, id, groupbuy.GroupBuyStatusActive)
	require.ErrorIs(t, err, service.ErrFailedPrecondition)
	assert.Contains(t, err.Error(), "商品")

	_, err = e.svc.AddProduct(e.orgCtx, id, service.ProductInput{Name: "抹茶", PriceOriginal: "300"})
	require.NoError(t, err)
	_, err = e.statusRPC(e.orgCtx, id, groupbuy.GroupBuyStatusActive)
	require.NoError(t, err)

	// A member's proposed product is not one everyone can order (PX-18), so
	// alone it opens nothing.
	private := e.create(t, nil)
	p, err := e.svc.AddProduct(e.orgCtx, private, service.ProductInput{Name: "抹茶", PriceOriginal: "300"})
	require.NoError(t, err)
	require.NoError(t, e.db.Exec(`UPDATE products SET proposed_by = ? WHERE id = ?`, e.org.ID, p.ID).Error)
	_, err = e.statusRPC(e.orgCtx, private, groupbuy.GroupBuyStatusActive)
	require.ErrorIs(t, err, service.ErrFailedPrecondition)

	// Taking proposals, it opens with no product at all.
	proposals := e.create(t, withProxy(true, 20))
	_, err = e.statusRPC(e.orgCtx, proposals, groupbuy.GroupBuyStatusActive)
	require.NoError(t, err)
}
