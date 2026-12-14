package service_test

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/hatsubosi/buygo/api/internal/domain/groupbuy"
	"github.com/hatsubosi/buygo/api/internal/service"
	"github.com/hatsubosi/buygo/api/internal/testutil/fixtures"
)

// HM-01 with events: when no group buy is open, the registration-open event
// with the nearest deadline features, else the newest without one; drafts,
// closed, archived and past-deadline events never do.
func TestRule_HM01_FeaturedSelection_Events(t *testing.T) {
	e := newEvEnv(t)
	home := service.NewHomeService(e.svc, e.events)
	featured := func() *service.Featured {
		t.Helper()
		f, err := home.GetHomeFeatured(t.Context())
		require.NoError(t, err)
		return f
	}
	now := e.clk.Now()
	put := func(id, status string, deadline *time.Time, created time.Time) {
		t.Helper()
		require.NoError(t, e.db.Exec(`UPDATE events SET `+fixtures.StatusTo+`, registration_deadline = ?, created_at = ? WHERE id = ?`,
			status, deadline, created, id).Error)
	}
	in := func(d time.Duration) *time.Time {
		v := now.Add(d)
		return &v
	}

	draft := e.createEvent(t, nil).Event.ID
	closed := e.createEvent(t, nil).Event.ID
	past := e.createEvent(t, nil).Event.ID
	put(draft, "draft", nil, now)
	put(closed, "closed", in(time.Hour), now)
	put(past, "open", in(-time.Minute), now)
	assert.Nil(t, featured(), "nothing registration-open")

	older := e.createEvent(t, nil).Event.ID
	newer := e.createEvent(t, nil).Event.ID
	put(older, "open", nil, now.Add(-2*time.Hour))
	put(newer, "open", nil, now.Add(-time.Hour))
	assert.Equal(t, newer, featured().EventID, "no deadline anywhere: the newest")

	far := e.createEvent(t, nil).Event.ID
	near := e.createEvent(t, func(in *service.EventInput) { in.Settings.Title = "最近截止" }).Event.ID
	put(far, "open", in(48*time.Hour), now)
	put(near, "open", in(2*time.Hour), now.Add(-3*time.Hour))
	f := featured()
	require.NotNil(t, f)
	assert.Equal(t, near, f.EventID)
	assert.Empty(t, f.GroupBuyID)
	assert.Equal(t, "最近截止", f.Title)
	assert.Equal(t, 2, f.ItemCount)
	require.NotNil(t, f.Deadline)
	assert.True(t, f.Deadline.Equal(*in(2 * time.Hour)))
	assert.Equal(t, e.org.DisplayName, f.CreatorDisplayName)

	// An open group buy still comes first.
	gb := e.create(t, nil)
	e.setStatus(t, gb, groupbuy.GroupBuyStatusActive)
	assert.Equal(t, gb, featured().GroupBuyID)
}

// HM-02 with registrations: the one kind is "pay the difference", for the
// caller's own registrations only, after their orders.
func TestRule_HM02_TodosOnlyOwnAndActionable_Registrations(t *testing.T) {
	e := newRegEnv(t, nil)
	home := service.NewHomeService(e.svc, e.events)
	ctx, r := e.registered(t) // 300
	e.clk.Advance(time.Minute)
	_, ctx2 := e.member(t)
	e.register(t, ctx2, seat(e.items[0], 1))

	got, err := home.GetMyTodos(ctx)
	require.NoError(t, err)
	require.Len(t, got, 1)
	assert.Equal(t, groupbuy.TodoPayDifference, got[0].Kind)
	assert.Equal(t, e.evID, got[0].EventID)
	assert.Empty(t, got[0].GroupBuyID)
	assert.Equal(t, int64(300), got[0].Amount)
	assert.Equal(t, "春季講座", got[0].Title)

	// What was reported is not asked for again: a partial report leaves the
	// rest, a full one ends the todo, a rejected one brings it back.
	p := e.pay(t, ctx, r.Registration.ID, e.regCash(100)).Registration.Payments[0]
	got, err = home.GetMyTodos(ctx)
	require.NoError(t, err)
	require.Len(t, got, 1)
	assert.Equal(t, int64(200), got[0].Amount)
	var rest string
	for _, q := range e.pay(t, ctx, r.Registration.ID, e.regCash(200)).Registration.Payments {
		if q.ID != p.ID {
			rest = q.ID
		}
	}
	got, err = home.GetMyTodos(ctx)
	require.NoError(t, err)
	assert.Empty(t, got, "all reported")
	_, err = e.events.RejectRegistrationPayment(e.orgCtx, rest, "沒收到")
	require.NoError(t, err)
	got, err = home.GetMyTodos(ctx)
	require.NoError(t, err)
	require.Len(t, got, 1, "rejected")
	assert.Equal(t, int64(200), got[0].Amount)

	// Confirming the first changes nothing; paying in full ends it.
	_, err = e.events.ConfirmRegistrationPayment(e.orgCtx, p.ID, 100)
	require.NoError(t, err)
	got, err = home.GetMyTodos(ctx)
	require.NoError(t, err)
	assert.Equal(t, int64(200), got[0].Amount)
	_, err = e.events.AddRegistrationPayment(e.orgCtx, r.Registration.ID, e.regCash(200))
	require.NoError(t, err)
	got, err = home.GetMyTodos(ctx)
	require.NoError(t, err)
	assert.Empty(t, got)
	assert.NotNil(t, got)
}

// HM-02: a closed event still asks for what is owed; an archived one asks
// for nothing, like an archived group buy, and asks again once restored.
func TestRule_HM02_ArchivedEventIsNotListed(t *testing.T) {
	e := newRegEnv(t, nil)
	home := service.NewHomeService(e.svc, e.events)
	ctx, _ := e.registered(t)
	for _, c := range []struct {
		status string
		want   int
	}{{"open", 1}, {"closed", 1}, {"archived", 0}, {"closed", 1}} {
		require.NoError(t, e.db.Exec(`UPDATE events SET `+fixtures.StatusTo+` WHERE id = ?`, c.status, e.evID).Error)
		got, err := home.GetMyTodos(ctx)
		require.NoError(t, err)
		assert.Len(t, got, c.want, c.status)
	}
}
