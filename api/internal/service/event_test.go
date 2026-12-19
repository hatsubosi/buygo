package service_test

import (
	"context"
	"fmt"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/hatsubosi/buygo/api/internal/adapter/repository/postgres"
	"github.com/hatsubosi/buygo/api/internal/domain/event"
	"github.com/hatsubosi/buygo/api/internal/domain/lifecycle"
	"github.com/hatsubosi/buygo/api/internal/domain/user"
	"github.com/hatsubosi/buygo/api/internal/service"
	"github.com/hatsubosi/buygo/api/internal/testutil/fixtures"
)

// evEnv adds an event service to the invite people: the organizer creates
// events, the manager runs them with them, the admin is a sysadmin, the
// stranger an organizer with no part, plain a member.
type evEnv struct {
	*invEnv
	events *service.EventService
}

func newEvEnv(t *testing.T) *evEnv {
	t.Helper()
	e := &evEnv{invEnv: newInvEnv(t)}
	e.events = service.NewEventService(postgres.NewEventRepository(e.db), e.clk.Now, service.WithEventImageStore(e.bucket.Store))
	return e
}

var evDay = gbStart.Add(30 * 24 * time.Hour)

// evInput is a complete event: both payment methods, two items, a discount.
func evInput() service.EventInput {
	max := 10
	return service.EventInput{
		Settings: service.EventSettingsInput{
			Title:             "春季講座",
			Description:       "兩場講座",
			StartTime:         evDay,
			EndTime:           evDay.Add(8 * time.Hour),
			Location:          "台北",
			TimeZone:          "Asia/Taipei",
			AllowModification: true,
			NoticeText:        "請準時",
			Payment:           &service.PaymentSettingsInput{CashEnabled: true, TransferEnabled: true, TransferInstructions: "郵局 12345"},
		},
		Items: []service.EventItemInput{
			{Name: "上午場", Price: 300, MaxParticipants: &max},
			{Name: "下午場", Price: 500, AllowMultiple: true},
		},
		Discounts: []service.EventDiscountInput{{MinDistinctItems: 2, DiscountAmount: 100}},
	}
}

func withEvent(change func(*service.EventInput)) service.EventInput {
	in := evInput()
	if change != nil {
		change(&in)
	}
	return in
}

// createEvent makes a draft from evInput changed by change, as the organizer.
func (e *evEnv) createEvent(t *testing.T, change func(*service.EventInput)) *service.EventView {
	t.Helper()
	v, err := e.events.CreateEvent(e.orgCtx, withEvent(change))
	require.NoError(t, err)
	return v
}

// readyEvent is a draft that may be opened, with the manager added.
func (e *evEnv) readyEvent(t *testing.T) string {
	t.Helper()
	id := e.createEvent(t, nil).Event.ID
	fixtures.EventManager(t, e.db, id, e.manager.ID)
	return id
}

func (e *evEnv) putEvent(t *testing.T, id string, status lifecycle.Status, deadline *time.Time) {
	t.Helper()
	require.NoError(t, e.db.Exec(`UPDATE events SET `+fixtures.StatusTo+`, registration_deadline = ?, updated_at = ? WHERE id = ?`,
		status.Text(), deadline, gbStart.Add(-24*time.Hour), id).Error)
}

func (e *evEnv) eventRow(t *testing.T, id string) *event.Event {
	t.Helper()
	v, err := e.events.GetEvent(e.adminCtx, id)
	require.NoError(t, err)
	return v.Event
}

// inputOf is the update input that keeps an event as it is.
func inputOf(ev *event.Event) service.EventInput {
	in := service.EventInput{Settings: service.EventSettingsInput{
		Title: ev.Title, Description: ev.Description, CoverImageKey: ev.CoverImageKey,
		StartTime: ev.StartTime, EndTime: ev.EndTime, Location: ev.Location, TimeZone: ev.TimeZone,
		RegistrationDeadline: ev.RegistrationDeadline, AllowModification: ev.AllowModification,
		NoticeText: ev.NoticeText,
		Payment: &service.PaymentSettingsInput{CashEnabled: ev.CashEnabled, TransferEnabled: ev.TransferEnabled,
			TransferInstructions: ev.TransferInstructions},
		OrganizerContacts: ev.OrganizerContacts.Items, OrganizerVisibility: ev.OrganizerContacts.Visibility,
		Visibility: ev.Visibility,
	}}
	for _, it := range ev.Items {
		in.Items = append(in.Items, service.EventItemInput{ID: it.ID, Name: it.Name, Price: it.Price,
			StartTime: it.StartTime, EndTime: it.EndTime, MinParticipants: it.MinParticipants,
			MaxParticipants: it.MaxParticipants, AllowMultiple: it.AllowMultiple})
	}
	for _, d := range ev.Discounts {
		in.Discounts = append(in.Discounts, service.EventDiscountInput{MinDistinctItems: d.MinDistinctItems, DiscountAmount: d.DiscountAmount})
	}
	return in
}

func eventManagerIDs(t *testing.T, e *evEnv, id string) []string {
	t.Helper()
	return e.eventRow(t, id).ManagerIDs
}

// TestRule_EV01_EventLifecycleMirrorsGroupBuy is the event side of GB-02 to
// GB-13 and GB-19, one subtest per group buy rule.
func TestRule_EV01_EventLifecycleMirrorsGroupBuy(t *testing.T) {
	e := newEvEnv(t)

	t.Run("GB-02 status transitions", func(t *testing.T) {
		id := e.readyEvent(t)
		past := gbStart.Add(-time.Hour)
		type state struct {
			name     string
			status   lifecycle.Status
			deadline *time.Time
		}
		states := []state{
			{"draft", lifecycle.Draft, nil},
			{"open", lifecycle.Open, nil},
			{"closed", lifecycle.Closed, nil},
			{"archived", lifecycle.Archived, nil},
			{"open but past deadline", lifecycle.Open, &past},
		}
		actors := []struct {
			name    string
			ctx     context.Context
			creator bool
		}{{"creator", e.orgCtx, true}, {"manager", e.mgrCtx, false}, {"sysadmin", e.adminCtx, true}}
		want := func(s state, to lifecycle.Status, creator bool) error {
			if s.status == lifecycle.Open && s.deadline != nil && to == lifecycle.Closed {
				return nil
			}
			from := lifecycle.Effective(s.status, s.deadline, gbStart)
			if (from == lifecycle.Archived || to == lifecycle.Archived) && !creator {
				return service.ErrPermissionDenied
			}
			switch {
			case from == lifecycle.Draft && to == lifecycle.Open,
				from == lifecycle.Open && to == lifecycle.Closed,
				from == lifecycle.Closed && to == lifecycle.Open,
				from == lifecycle.Open && to == lifecycle.Draft,
				from == lifecycle.Closed && to == lifecycle.Draft,
				from != lifecycle.Archived && to == lifecycle.Archived,
				from == lifecycle.Archived && to == lifecycle.Closed:
			default:
				return service.ErrFailedPrecondition
			}
			if to == lifecycle.Open && s.deadline != nil {
				return service.ErrFailedPrecondition // GB-04
			}
			return nil
		}
		for _, s := range states {
			for _, to := range []lifecycle.Status{lifecycle.Draft, lifecycle.Open, lifecycle.Closed, lifecycle.Archived} {
				for _, a := range actors {
					t.Run(fmt.Sprintf("%s to %s by %s", s.name, to.Text(), a.name), func(t *testing.T) {
						e.putEvent(t, id, s.status, s.deadline)
						v, err := e.events.UpdateEventStatus(a.ctx, id, to, nil, false)
						got := e.eventRow(t, id)
						if expected := want(s, to, a.creator); expected != nil {
							require.ErrorIs(t, err, expected)
							assert.Equal(t, s.status, got.Status, "a rejected change writes nothing")
							assert.True(t, got.UpdatedAt.Before(gbStart))
							return
						}
						require.NoError(t, err)
						assert.Equal(t, to, got.Status)
						assert.Equal(t, to, v.EffectiveStatus)
						assert.True(t, v.CanManage)
						assert.Equal(t, a.creator, v.IsCreator)
						assert.True(t, got.UpdatedAt.Equal(gbStart))
					})
				}
			}
		}
		t.Run("unknown target is invalid", func(t *testing.T) {
			_, err := e.events.UpdateEventStatus(e.orgCtx, id, lifecycle.Unspecified, nil, false)
			require.ErrorIs(t, err, service.ErrInvalidArgument)
		})
		t.Run("opening needs an item and a payment method", func(t *testing.T) {
			noItems := e.createEvent(t, func(in *service.EventInput) { in.Items = nil; in.Discounts = nil }).Event.ID
			_, err := e.events.UpdateEventStatus(e.orgCtx, noItems, lifecycle.Open, nil, false)
			require.ErrorIs(t, err, service.ErrFailedPrecondition)
			noPay := e.createEvent(t, func(in *service.EventInput) {
				in.Settings.Payment = &service.PaymentSettingsInput{}
			}).Event.ID
			_, err = e.events.UpdateEventStatus(e.orgCtx, noPay, lifecycle.Open, nil, false)
			require.ErrorIs(t, err, service.ErrFailedPrecondition)
		})
		t.Run("back to draft only without registrations", func(t *testing.T) {
			e.putEvent(t, id, lifecycle.Open, nil)
			fixtures.Registration(t, e.db, "gb02-reg", id, e.plain.ID)
			_, err := e.events.UpdateEventStatus(e.orgCtx, id, lifecycle.Draft, nil, false)
			require.ErrorIs(t, err, service.ErrFailedPrecondition)
			assert.Equal(t, lifecycle.Open, e.eventRow(t, id).Status)
		})
	})

	t.Run("GB-03 a passed deadline counts as closed", func(t *testing.T) {
		id := e.readyEvent(t)
		soon := gbStart.Add(time.Hour)
		e.putEvent(t, id, lifecycle.Open, &soon)
		v, err := e.events.GetEvent(context.Background(), id)
		require.NoError(t, err)
		assert.Equal(t, lifecycle.Open, v.EffectiveStatus)
		e.clk.Advance(time.Hour)
		defer e.clk.Set(gbStart)
		v, err = e.events.GetEvent(context.Background(), id)
		require.NoError(t, err)
		assert.Equal(t, lifecycle.Open, v.Event.Status, "the stored status does not change")
		assert.Equal(t, lifecycle.Closed, v.EffectiveStatus)
	})

	t.Run("GB-04 reopening needs a future or no deadline", func(t *testing.T) {
		id := e.readyEvent(t)
		past := gbStart.Add(-time.Hour)
		e.putEvent(t, id, lifecycle.Closed, &past)
		_, err := e.events.UpdateEventStatus(e.orgCtx, id, lifecycle.Open, nil, false)
		require.ErrorIs(t, err, service.ErrFailedPrecondition)
		later := gbStart.Add(48 * time.Hour)
		v, err := e.events.UpdateEventStatus(e.orgCtx, id, lifecycle.Open, &later, false)
		require.NoError(t, err)
		assert.True(t, v.Event.RegistrationDeadline.Equal(later))
		e.putEvent(t, id, lifecycle.Closed, &past)
		v, err = e.events.UpdateEventStatus(e.orgCtx, id, lifecycle.Open, nil, true)
		require.NoError(t, err)
		assert.Nil(t, v.Event.RegistrationDeadline)
		_, err = e.events.UpdateEventStatus(e.orgCtx, id, lifecycle.Closed, &later, false)
		require.ErrorIs(t, err, service.ErrInvalidArgument, "a deadline only with opening")
	})

	t.Run("GB-05 and GB-06 who sees which status", func(t *testing.T) {
		id := e.readyEvent(t)
		for _, s := range []lifecycle.Status{lifecycle.Draft, lifecycle.Open, lifecycle.Closed, lifecycle.Archived} {
			e.putEvent(t, id, s, nil)
			public := s == lifecycle.Open || s == lifecycle.Closed
			for _, ctx := range []context.Context{context.Background(), e.strangerCtx, fixtures.AuthContext(e.plain)} {
				_, err := e.events.GetEvent(ctx, id)
				if public {
					require.NoError(t, err, s.Text())
				} else {
					require.ErrorIs(t, err, service.ErrNotFound, s.Text())
				}
			}
			for _, ctx := range []context.Context{e.orgCtx, e.mgrCtx, e.adminCtx} {
				_, err := e.events.GetEvent(ctx, id)
				require.NoError(t, err, s.Text())
			}
			list, _, err := e.events.ListEvents(context.Background(), 0, 0)
			require.NoError(t, err)
			listed := false
			for _, v := range list {
				listed = listed || v.Event.ID == id
			}
			assert.Equal(t, public, listed, s.Text())
		}
		_, err := e.events.GetEvent(context.Background(), fixtures.ID("no-such-event"))
		require.ErrorIs(t, err, service.ErrNotFound)
	})

	t.Run("GB-07 and GB-08 invite links", func(t *testing.T) {
		id := e.createEvent(t, nil).Event.ID
		inv, token, err := e.events.CreateEventManagerInvite(e.orgCtx, id, nil)
		require.NoError(t, err)
		assert.True(t, inv.ExpiresAt.Equal(gbStart.Add(7*inviteDay)))
		assert.NotContains(t, fmt.Sprint(e.inviteHash(t, inv.ID)), token, "only the hash is stored")

		target, err := e.accept(e.plain, token)
		require.NoError(t, err)
		assert.Equal(t, id, target.EventID)
		assert.Empty(t, target.GroupBuyID)
		assert.Contains(t, eventManagerIDs(t, e, id), e.plain.ID)

		other := fixtures.User(t, e.db, "gb08-other", user.RoleUser)
		_, err = e.accept(other, token)
		require.ErrorIs(t, err, service.ErrFailedPrecondition, "used once")

		// Already a manager: nothing happens and the invite is not used up.
		inv2, token2, err := e.events.CreateEventManagerInvite(e.orgCtx, id, nil)
		require.NoError(t, err)
		_, err = e.accept(e.plain, token2)
		require.NoError(t, err)
		assert.Nil(t, e.row(t, inv2.ID).UsedAt)
		_, err = e.accept(e.org, token2)
		require.NoError(t, err)
		assert.Nil(t, e.row(t, inv2.ID).UsedAt, "the creator does not use it up either")

		// Revoked and expired invites are refused.
		require.NoError(t, e.events.RevokeEventManagerInvite(e.orgCtx, inv2.ID))
		require.NoError(t, e.events.RevokeEventManagerInvite(e.orgCtx, inv2.ID), "twice is fine")
		_, err = e.accept(other, token2)
		require.ErrorIs(t, err, service.ErrFailedPrecondition)
		in3 := gbStart.Add(time.Hour)
		_, token3, err := e.events.CreateEventManagerInvite(e.orgCtx, id, &in3)
		require.NoError(t, err)
		e.clk.Advance(time.Hour)
		_, err = e.accept(other, token3)
		e.clk.Set(gbStart)
		require.ErrorIs(t, err, service.ErrFailedPrecondition)
		assert.NotContains(t, eventManagerIDs(t, e, id), other.ID)

		// A used invite cannot be revoked; the expiry is checked.
		require.ErrorIs(t, e.events.RevokeEventManagerInvite(e.orgCtx, inv.ID), service.ErrFailedPrecondition)
		tooLate := gbStart.Add(31 * inviteDay)
		_, _, err = e.events.CreateEventManagerInvite(e.orgCtx, id, &tooLate)
		require.ErrorIs(t, err, service.ErrInvalidArgument)

		// Managers see the invites; the used one names who used it.
		v, err := e.events.GetEvent(e.orgCtx, id)
		require.NoError(t, err)
		require.NotEmpty(t, v.Invites)
		found := false
		for _, i := range v.Invites {
			if i.ID == inv.ID {
				found = true
				require.NotNil(t, i.UsedBy)
				assert.Equal(t, e.plain.ID, i.UsedBy.ID)
			}
			assert.NotEqual(t, inv2.ID, i.ID, "revoked invites are not listed")
		}
		assert.True(t, found)
	})

	t.Run("GB-09 managers cannot manage managers, archive, delete or transfer", func(t *testing.T) {
		id := e.readyEvent(t)
		_, _, err := e.events.CreateEventManagerInvite(e.mgrCtx, id, nil)
		require.ErrorIs(t, err, service.ErrPermissionDenied)
		other := fixtures.User(t, e.db, "gb09-other", user.RoleUser)
		fixtures.EventManager(t, e.db, id, other.ID)
		require.ErrorIs(t, e.events.RemoveEventManager(e.mgrCtx, id, other.ID), service.ErrPermissionDenied)
		_, err = e.events.UpdateEventStatus(e.mgrCtx, id, lifecycle.Archived, nil, false)
		require.ErrorIs(t, err, service.ErrPermissionDenied)
		require.ErrorIs(t, e.events.DeleteEvent(e.mgrCtx, id), service.ErrPermissionDenied)
		_, err = e.events.TransferEvent(e.mgrCtx, id, e.manager.ID)
		require.ErrorIs(t, err, service.ErrPermissionDenied)
		_, err = e.events.AddEventManagersFromFavorites(e.mgrCtx, id, []string{other.ID})
		require.ErrorIs(t, err, service.ErrPermissionDenied)
		// What managers may do.
		in := inputOf(e.eventRow(t, id))
		in.Settings.Title = "經理改的標題"
		v, err := e.events.UpdateEvent(e.mgrCtx, id, in)
		require.NoError(t, err)
		assert.Equal(t, "經理改的標題", v.Event.Title)
		_, err = e.events.UpdateEventStatus(e.mgrCtx, id, lifecycle.Open, nil, false)
		require.NoError(t, err)
		assert.Contains(t, eventManagerIDs(t, e, id), other.ID)
	})

	t.Run("GB-10 delete only without registrations", func(t *testing.T) {
		id := e.readyEvent(t)
		fixtures.Registration(t, e.db, "gb10-reg", id, e.plain.ID)
		require.ErrorIs(t, e.events.DeleteEvent(e.orgCtx, id), service.ErrFailedPrecondition)
		e.eventRow(t, id)
		empty := e.readyEvent(t)
		require.NoError(t, e.events.DeleteEvent(e.orgCtx, empty))
		_, err := e.events.GetEvent(e.adminCtx, empty)
		require.ErrorIs(t, err, service.ErrNotFound)
		require.ErrorIs(t, e.events.DeleteEvent(e.strangerCtx, id), service.ErrNotFound, "a draft they cannot see")
		e.putEvent(t, id, lifecycle.Open, nil)
		require.ErrorIs(t, e.events.DeleteEvent(e.strangerCtx, id), service.ErrPermissionDenied, "public but not theirs")
	})

	t.Run("GB-11 transfer makes the old creator a manager", func(t *testing.T) {
		id := e.readyEvent(t)
		v, err := e.events.TransferEvent(e.orgCtx, id, e.manager.ID)
		require.NoError(t, err)
		assert.Equal(t, e.manager.ID, v.Event.CreatorID)
		assert.True(t, v.CanManage, "the old creator still runs it")
		assert.False(t, v.IsCreator)
		got := e.eventRow(t, id)
		assert.Equal(t, e.manager.ID, got.CreatorID)
		assert.Contains(t, got.ManagerIDs, e.org.ID)
		assert.NotContains(t, got.ManagerIDs, e.manager.ID)
		_, err = e.events.TransferEvent(e.mgrCtx, id, fixtures.ID("nobody"))
		require.ErrorIs(t, err, service.ErrNotFound)
		_, err = e.events.TransferEvent(e.mgrCtx, id, e.manager.ID)
		require.ErrorIs(t, err, service.ErrInvalidArgument, "already the creator")
	})

	t.Run("GB-12 a sysadmin acts as the creator", func(t *testing.T) {
		id := e.readyEvent(t)
		_, _, err := e.events.CreateEventManagerInvite(e.adminCtx, id, nil)
		require.NoError(t, err)
		_, err = e.events.UpdateEventStatus(e.adminCtx, id, lifecycle.Archived, nil, false)
		require.NoError(t, err)
		_, err = e.events.UpdateEventStatus(e.adminCtx, id, lifecycle.Closed, nil, false)
		require.NoError(t, err)
		require.NoError(t, e.events.RemoveEventManager(e.adminCtx, id, e.manager.ID))
		v, err := e.events.TransferEvent(e.adminCtx, id, e.stranger.ID)
		require.NoError(t, err)
		assert.True(t, v.IsCreator)
		all, total, err := e.events.ListAllEvents(e.adminCtx, "", 0, 0)
		require.NoError(t, err)
		assert.Equal(t, len(all), total)
		_, _, err = e.events.ListAllEvents(e.orgCtx, "", 0, 0)
		require.ErrorIs(t, err, service.ErrPermissionDenied)
	})

	t.Run("GB-13 only organizers create; demoted ones keep running theirs", func(t *testing.T) {
		_, err := e.events.CreateEvent(fixtures.AuthContext(e.plain), evInput())
		require.ErrorIs(t, err, service.ErrPermissionDenied)
		_, err = e.events.CreateEvent(context.Background(), evInput())
		require.ErrorIs(t, err, service.ErrUnauthorized)
		v, err := e.events.CreateEvent(e.adminCtx, evInput())
		require.NoError(t, err)
		assert.Equal(t, lifecycle.Draft, v.Event.Status)

		demoted := fixtures.User(t, e.db, "gb13-demoted", user.RoleOrganizer)
		dv, err := e.events.CreateEvent(fixtures.AuthContext(demoted), evInput())
		require.NoError(t, err)
		require.NoError(t, e.db.Exec(`UPDATE users SET role = 'user' WHERE id = ?`, demoted.ID).Error)
		demoted.Role = user.RoleUser
		ctx := fixtures.AuthContext(demoted)
		_, err = e.events.CreateEvent(ctx, evInput())
		require.ErrorIs(t, err, service.ErrPermissionDenied)
		_, err = e.events.UpdateEventStatus(ctx, dv.Event.ID, lifecycle.Open, nil, false)
		require.NoError(t, err)
		mine, _, err := e.events.ListManagerEvents(ctx, false, 0, 0)
		require.NoError(t, err)
		require.Len(t, mine, 1)
		assert.Equal(t, dv.Event.ID, mine[0].Event.ID)
	})

	t.Run("GB-19 the transfer instructions are private", func(t *testing.T) {
		id := e.readyEvent(t)
		e.putEvent(t, id, lifecycle.Open, nil)
		registered := fixtures.User(t, e.db, "gb19-registered", user.RoleUser)
		fixtures.Registration(t, e.db, "gb19-reg", id, registered.ID)

		see := func(ctx context.Context) *service.EventView {
			v, err := e.events.GetEvent(ctx, id)
			require.NoError(t, err)
			return v
		}
		for _, ctx := range []context.Context{context.Background(), fixtures.AuthContext(e.plain), e.strangerCtx} {
			v := see(ctx)
			assert.Empty(t, v.Event.TransferInstructions)
			assert.True(t, v.Event.CashEnabled && v.Event.TransferEnabled, "which methods are on stays public")
			assert.Empty(t, v.Event.ManagerIDs)
			assert.Nil(t, v.Invites)
			assert.Zero(t, v.RegistrationCount)
		}
		v := see(fixtures.AuthContext(registered))
		assert.Equal(t, "郵局 12345", v.Event.TransferInstructions)
		assert.Empty(t, v.Event.ManagerIDs)
		for _, ctx := range []context.Context{e.orgCtx, e.mgrCtx, e.adminCtx} {
			v := see(ctx)
			assert.Equal(t, "郵局 12345", v.Event.TransferInstructions)
			assert.Equal(t, []string{e.manager.ID}, v.Event.ManagerIDs)
			assert.Equal(t, 1, v.RegistrationCount)
			assert.Zero(t, v.PendingPaymentCount, "no payment records in this test")
		}
		list, _, err := e.events.ListEvents(fixtures.AuthContext(registered), 0, 0)
		require.NoError(t, err)
		for _, lv := range list {
			assert.Empty(t, lv.Event.TransferInstructions, "lists never carry it")
		}
	})
}

func TestRule_EV02_AllEventSettingsEditable(t *testing.T) {
	e := newEvEnv(t)
	id := e.readyEvent(t)
	_, err := e.events.UpdateEventStatus(e.orgCtx, id, lifecycle.Open, nil, false)
	require.NoError(t, err)

	deadline := gbStart.Add(72 * time.Hour)
	in := inputOf(e.eventRow(t, id))
	in.Settings = service.EventSettingsInput{
		Title: "改過的講座", Description: "新的說明", StartTime: evDay.Add(time.Hour), EndTime: evDay.Add(10 * time.Hour),
		Location: "台中", TimeZone: "Europe/London", RegistrationDeadline: &deadline, AllowModification: false, NoticeText: "新的注意事項",
		Payment: &service.PaymentSettingsInput{CashEnabled: false, TransferEnabled: true, TransferInstructions: "新帳號"},
	}
	e.clk.Advance(time.Minute)
	defer e.clk.Set(gbStart)
	v, err := e.events.UpdateEvent(e.orgCtx, id, in)
	require.NoError(t, err)
	got := e.eventRow(t, id)
	for _, ev := range []*event.Event{v.Event, got} {
		assert.Equal(t, "改過的講座", ev.Title)
		assert.Equal(t, "新的說明", ev.Description)
		assert.Equal(t, "台中", ev.Location)
		assert.Equal(t, "Europe/London", ev.TimeZone)
		assert.True(t, ev.StartTime.Equal(evDay.Add(time.Hour)))
		assert.True(t, ev.EndTime.Equal(evDay.Add(10*time.Hour)))
		require.NotNil(t, ev.RegistrationDeadline)
		assert.True(t, ev.RegistrationDeadline.Equal(deadline))
		assert.False(t, ev.AllowModification)
		assert.Equal(t, "新的注意事項", ev.NoticeText)
		assert.False(t, ev.CashEnabled)
		assert.True(t, ev.TransferEnabled)
		assert.Equal(t, "新帳號", ev.TransferInstructions)
	}
	assert.True(t, got.UpdatedAt.Equal(gbStart.Add(time.Minute)))

	t.Run("an open event keeps a payment method", func(t *testing.T) {
		off := inputOf(e.eventRow(t, id))
		off.Settings.Payment = &service.PaymentSettingsInput{}
		_, err := e.events.UpdateEvent(e.orgCtx, id, off)
		require.ErrorIs(t, err, service.ErrFailedPrecondition)
		assert.True(t, e.eventRow(t, id).TransferEnabled, "nothing written")
		off.Settings.Payment = nil
		_, err = e.events.UpdateEvent(e.orgCtx, id, off)
		require.ErrorIs(t, err, service.ErrFailedPrecondition, "a missing payment section is both off")
	})

	t.Run("a draft may turn both off", func(t *testing.T) {
		draft := e.createEvent(t, nil).Event.ID
		off := inputOf(e.eventRow(t, draft))
		off.Settings.Payment = &service.PaymentSettingsInput{}
		v, err := e.events.UpdateEvent(e.orgCtx, draft, off)
		require.NoError(t, err)
		assert.False(t, v.Event.CashEnabled || v.Event.TransferEnabled)
	})

	t.Run("a deadline that would quietly reopen is refused (GB-18)", func(t *testing.T) {
		past := gbStart.Add(-time.Hour)
		e.putEvent(t, id, lifecycle.Open, &past)
		reopen := inputOf(e.eventRow(t, id))
		reopen.Settings.RegistrationDeadline = nil
		_, err := e.events.UpdateEvent(e.orgCtx, id, reopen)
		require.ErrorIs(t, err, service.ErrFailedPrecondition)
		e.putEvent(t, id, lifecycle.Open, nil)
	})

	t.Run("archived events cannot be edited", func(t *testing.T) {
		e.putEvent(t, id, lifecycle.Archived, nil)
		_, err := e.events.UpdateEvent(e.orgCtx, id, inputOf(e.eventRow(t, id)))
		require.ErrorIs(t, err, service.ErrFailedPrecondition)
		e.putEvent(t, id, lifecycle.Open, nil)
	})

	t.Run("invalid settings", func(t *testing.T) {
		cases := map[string]func(*service.EventInput){
			"empty title":       func(in *service.EventInput) { in.Settings.Title = " " },
			"end before start":  func(in *service.EventInput) { in.Settings.EndTime = in.Settings.StartTime.Add(-time.Minute) },
			"no start":          func(in *service.EventInput) { in.Settings.StartTime = time.Time{} },
			"long location":     func(in *service.EventInput) { in.Settings.Location = string(make([]rune, 201)) },
			"item without name": func(in *service.EventInput) { in.Items[0].Name = "" },
			"negative price":    func(in *service.EventInput) { in.Items[0].Price = -1 },
			"zero minimum":      func(in *service.EventInput) { z := 0; in.Items[0].MinParticipants = &z },
			"negative maximum":  func(in *service.EventInput) { n := -1; in.Items[0].MaxParticipants = &n },
			"item ends first": func(in *service.EventInput) {
				s, f := evDay, evDay.Add(-time.Hour)
				in.Items[0].StartTime, in.Items[0].EndTime = &s, &f
			},
			"one-item discount":     func(in *service.EventInput) { in.Discounts[0].MinDistinctItems = 1 },
			"zero discount":         func(in *service.EventInput) { in.Discounts[0].DiscountAmount = 0 },
			"long transfer details": func(in *service.EventInput) { in.Settings.Payment.TransferInstructions = string(make([]rune, 1001)) },
		}
		for name, change := range cases {
			_, err := e.events.CreateEvent(e.orgCtx, withEvent(change))
			require.ErrorIs(t, err, service.ErrInvalidArgument, name)
		}
	})
}

func TestRule_EV03_ItemCapAndDeleteGuards(t *testing.T) {
	e := newEvEnv(t)
	id := e.readyEvent(t)
	ev := e.eventRow(t, id)
	morning, afternoon := ev.Items[0], ev.Items[1]
	reg := fixtures.Registration(t, e.db, "ev03-reg", id, e.plain.ID)
	fixtures.RegistrationItem(t, e.db, reg, morning.ID, 1, 300)
	reg2 := fixtures.Registration(t, e.db, "ev03-reg2", id, e.manager.ID)
	fixtures.RegistrationItem(t, e.db, reg2, morning.ID, 1, 300)

	ev = e.eventRow(t, id)
	assert.Equal(t, 2, ev.Items[0].RegisteredQuantity)
	require.NotNil(t, ev.Items[0].Remaining())
	assert.Equal(t, 8, *ev.Items[0].Remaining())

	t.Run("the cap cannot go below the seats taken", func(t *testing.T) {
		in := inputOf(ev)
		one := 1
		in.Items[0].MaxParticipants = &one
		_, err := e.events.UpdateEvent(e.orgCtx, id, in)
		require.ErrorIs(t, err, service.ErrFailedPrecondition)
		assert.Equal(t, 10, *e.eventRow(t, id).Items[0].MaxParticipants)
		two := 2
		in.Items[0].MaxParticipants = &two
		v, err := e.events.UpdateEvent(e.orgCtx, id, in)
		require.NoError(t, err)
		assert.Equal(t, 2, *v.Event.Items[0].MaxParticipants)
		assert.Equal(t, morning.ID, v.Event.Items[0].ID, "matched by id")
	})

	t.Run("an item someone registered for cannot be deleted", func(t *testing.T) {
		in := inputOf(e.eventRow(t, id))
		in.Items = in.Items[1:]
		_, err := e.events.UpdateEvent(e.orgCtx, id, in)
		require.ErrorIs(t, err, service.ErrFailedPrecondition)
		assert.Len(t, e.eventRow(t, id).Items, 2)
	})

	t.Run("unregistered items are deleted, new ones added, order kept", func(t *testing.T) {
		in := inputOf(e.eventRow(t, id))
		in.Items = []service.EventItemInput{{Name: "晚場", Price: 200}, in.Items[0]}
		v, err := e.events.UpdateEvent(e.orgCtx, id, in)
		require.NoError(t, err)
		require.Len(t, v.Event.Items, 2)
		assert.Equal(t, "晚場", v.Event.Items[0].Name)
		assert.NotEmpty(t, v.Event.Items[0].ID)
		assert.Equal(t, morning.ID, v.Event.Items[1].ID)
		for _, it := range e.eventRow(t, id).Items {
			assert.NotEqual(t, afternoon.ID, it.ID)
		}
	})

	t.Run("an id that is not an item of this event is refused", func(t *testing.T) {
		other := e.createEvent(t, nil).Event
		before := e.eventRow(t, id)
		in := inputOf(before)
		in.Items[0].ID = other.Items[0].ID
		_, err := e.events.UpdateEvent(e.orgCtx, id, in)
		require.ErrorIs(t, err, service.ErrNotFound)
		in = inputOf(before)
		in.Items[0].ID = fixtures.ID("no-such-item")
		_, err = e.events.UpdateEvent(e.orgCtx, id, in)
		require.ErrorIs(t, err, service.ErrNotFound)
		in = inputOf(before)
		in.Items[1].ID = in.Items[0].ID
		_, err = e.events.UpdateEvent(e.orgCtx, id, in)
		require.ErrorIs(t, err, service.ErrInvalidArgument, "the same id twice")
		assert.Equal(t, other.Items[0].Name, e.eventRow(t, other.ID).Items[0].Name)
	})

	t.Run("discounts are replaced", func(t *testing.T) {
		in := inputOf(e.eventRow(t, id))
		in.Discounts = []service.EventDiscountInput{{MinDistinctItems: 3, DiscountAmount: 50}, {MinDistinctItems: 2, DiscountAmount: 20}}
		v, err := e.events.UpdateEvent(e.orgCtx, id, in)
		require.NoError(t, err)
		require.Len(t, v.Event.Discounts, 2)
		assert.Equal(t, 2, v.Event.Discounts[0].MinDistinctItems)
		assert.Equal(t, int64(50), v.Event.Discounts[1].DiscountAmount)
	})
}

func TestEventLists(t *testing.T) {
	e := newEvEnv(t)
	a := e.readyEvent(t)
	e.clk.Advance(time.Minute)
	b := e.readyEvent(t)
	e.clk.Advance(time.Minute)
	c := e.readyEvent(t)
	e.clk.Set(gbStart)
	far, near := gbStart.Add(72*time.Hour), gbStart.Add(24*time.Hour)
	e.putEvent(t, a, lifecycle.Open, &far)
	e.putEvent(t, b, lifecycle.Open, &near)
	e.putEvent(t, c, lifecycle.Closed, nil)
	d := e.createEvent(t, func(in *service.EventInput) { in.Settings.Title = "另一個主題" }).Event.ID

	list, total, err := e.events.ListEvents(context.Background(), 0, 0)
	require.NoError(t, err)
	assert.Equal(t, 3, total)
	ids := []string{}
	for _, v := range list {
		ids = append(ids, v.Event.ID)
	}
	assert.Equal(t, []string{b, a, c}, ids, "open by nearest deadline, then closed")

	mine, total, err := e.events.ListManagerEvents(e.mgrCtx, false, 0, 0)
	require.NoError(t, err)
	assert.Equal(t, 3, total, "the manager runs a, b, c but not d")
	assert.Equal(t, c, mine[0].Event.ID, "newest first")

	e.putEvent(t, a, lifecycle.Archived, nil)
	mine, _, err = e.events.ListManagerEvents(e.orgCtx, false, 0, 0)
	require.NoError(t, err)
	assert.Len(t, mine, 3)
	mine, _, err = e.events.ListManagerEvents(e.orgCtx, true, 0, 0)
	require.NoError(t, err)
	assert.Len(t, mine, 4)

	minimum := 2
	in := inputOf(e.eventRow(t, d))
	in.Items[0].MinParticipants = &minimum
	_, err = e.events.UpdateEvent(e.orgCtx, d, in)
	require.NoError(t, err)
	mine, _, err = e.events.ListManagerEvents(e.orgCtx, true, 0, 0)
	require.NoError(t, err)
	for _, m := range mine {
		if m.Event.ID == d {
			assert.Equal(t, []string{"上午場"}, m.ItemsBelowMinimum)
		}
	}

	found, total, err := e.events.ListAllEvents(e.adminCtx, "主題", 0, 0)
	require.NoError(t, err)
	assert.Equal(t, 1, total)
	assert.Equal(t, d, found[0].Event.ID)
	_, _, err = e.events.ListManagerEvents(context.Background(), false, 0, 0)
	require.ErrorIs(t, err, service.ErrUnauthorized)
}

func TestEventDiscountRulesOnePerCount(t *testing.T) {
	e := newEvEnv(t)
	_, err := e.events.CreateEvent(e.orgCtx, withEvent(func(in *service.EventInput) {
		in.Discounts = []service.EventDiscountInput{{MinDistinctItems: 2, DiscountAmount: 100}, {MinDistinctItems: 2, DiscountAmount: 150}}
	}))
	assert.ErrorIs(t, err, service.ErrInvalidArgument)
}
