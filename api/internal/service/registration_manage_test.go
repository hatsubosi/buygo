package service_test

import (
	"context"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/hatsubosi/buygo/api/internal/domain/domainerr"
	"github.com/hatsubosi/buygo/api/internal/domain/event"
	"github.com/hatsubosi/buygo/api/internal/domain/lifecycle"
	"github.com/hatsubosi/buygo/api/internal/domain/payment"
	"github.com/hatsubosi/buygo/api/internal/domain/user"
	"github.com/hatsubosi/buygo/api/internal/service"
	"github.com/hatsubosi/buygo/api/internal/testutil/fixtures"
	"github.com/hatsubosi/buygo/api/internal/testutil/pgtest"
)

func (e *regEnv) list(t *testing.T, ctx context.Context, in service.ListRegistrationsInput) *service.RegistrationList {
	t.Helper()
	in.EventID = e.evID
	got, err := e.events.ListEventRegistrations(ctx, in)
	require.NoError(t, err)
	return got
}

func ids(views []*service.RegistrationView) []string {
	out := []string{}
	for _, v := range views {
		out = append(out, v.Registration.ID)
	}
	return out
}

func (e *regEnv) adjust(userID string, items ...service.RegistrationItemInput) service.AdjustRegistrationInput {
	return service.AdjustRegistrationInput{EventID: e.evID, UserID: userID, Items: items}
}

func attend(itemID string, to, expected int) service.AttendanceInput {
	return service.AttendanceInput{EventItemID: itemID, Attended: to, Expected: expected}
}

// RG-09: the people who run an event change anyone's registration at any
// time, still within the caps; creating one for a member needs a contact
// and skips the notice.
func TestRule_RG09_ManagerAdjustsAnytimeWithinCap(t *testing.T) {
	e := newRegEnv(t, func(in *service.EventInput) {
		in.Items[0].MaxParticipants = new(int)
		*in.Items[0].MaxParticipants = 2
		in.Settings.AllowModification = false
	})
	e.manage(t)
	ctx := t.Context()
	u, mctx := e.member(t)
	mine := e.register(t, mctx, seat(e.items[0], 1))
	e.putEvent(t, e.evID, lifecycle.Closed, nil)

	// Closed and not modifiable for members: a manager still adds an item.
	v, err := e.events.AdjustRegistration(e.mgrCtx, e.adjust(u.ID, seat(e.items[0], 1), seat(e.items[1], 3)))
	require.NoError(t, err)
	assert.Equal(t, mine.Registration.ID, v.Registration.ID)
	assert.Equal(t, map[string]int{e.items[0].ID: 1, e.items[1].ID: 3}, quantities(v.Registration))
	assert.Equal(t, int64(100), v.Registration.DiscountAmount, "recomputed on the manager's save")
	assert.Equal(t, mine.Registration.ContactHandle, v.Registration.ContactHandle, "kept without a contact")
	assert.Equal(t, mine.Registration.CheckinCode, v.Registration.CheckinCode)

	// Creating one for someone else: a contact is required, the notice is not.
	other := fixtures.User(t, e.db, "walk-in", user.RoleUser)
	_, err = e.events.AdjustRegistration(e.orgCtx, e.adjust(other.ID, seat(e.items[0], 1)))
	assert.ErrorIs(t, err, service.ErrInvalidArgument, "no contact for a new one")
	in := e.adjust(other.ID, seat(e.items[0], 1))
	in.Contact = &lineContact
	v, err = e.events.AdjustRegistration(e.orgCtx, in)
	require.NoError(t, err)
	assert.Equal(t, other.ID, v.Registration.UserID)
	assert.NotEmpty(t, v.Registration.CheckinCode, "a check-in code like a member's own")
	assert.NotEqual(t, mine.Registration.CheckinCode, v.Registration.CheckinCode)
	assert.Nil(t, v.Registration.NoticeAgreedAt)

	// The cap (2) is full now: a third seat is refused, and nothing changed.
	third := fixtures.User(t, e.db, "third", user.RoleUser)
	in = e.adjust(third.ID, seat(e.items[0], 1))
	in.Contact = &lineContact
	_, err = e.events.AdjustRegistration(e.orgCtx, in)
	requireReason(t, err, service.ErrResourceExhausted, domainerr.ReasonQuantityExceeded)
	assert.Equal(t, 2, e.seats(t, e.items[0].ID))
	assert.Equal(t, 2, e.registrationCount(t, e.evID))

	// An empty list does not remove: that is RemoveRegistration.
	_, err = e.events.AdjustRegistration(e.orgCtx, e.adjust(u.ID))
	assert.ErrorIs(t, err, service.ErrInvalidArgument)
	_, err = e.events.AdjustRegistration(e.orgCtx, e.adjust(u.ID, seat(e.items[0], 1), seat(e.items[0], 1)))
	assert.ErrorIs(t, err, service.ErrInvalidArgument, "the same item twice")
	in = e.adjust(fixtures.ID("nobody"), seat(e.items[0], 1))
	in.Contact = &lineContact
	_, err = e.events.AdjustRegistration(e.orgCtx, in)
	assert.ErrorIs(t, err, service.ErrNotFound, "no such user")

	// Only the people who run it; anonymous callers are not even asked.
	_, err = e.events.AdjustRegistration(e.strangerCtx, e.adjust(u.ID, seat(e.items[0], 1)))
	assert.ErrorIs(t, err, service.ErrPermissionDenied)
	_, err = e.events.AdjustRegistration(mctx, e.adjust(u.ID, seat(e.items[0], 1)))
	assert.ErrorIs(t, err, service.ErrPermissionDenied, "a member adjusting themself")
	_, err = e.events.AdjustRegistration(ctx, e.adjust(u.ID, seat(e.items[0], 1)))
	assert.ErrorIs(t, err, service.ErrUnauthorized)
}

// RG-10, the manager's half: RemoveRegistration ignores RG-08 but needs the
// confirmed payments to sum to 0, then no seat arrived; items and payments
// go with it.
func TestRule_RG10_CancelConditions_ManagerRemove(t *testing.T) {
	e := newRegEnv(t, func(in *service.EventInput) { in.Settings.AllowModification = false })
	e.manage(t)
	ctx, r := e.registered(t)
	id := r.Registration.ID
	e.putEvent(t, e.evID, lifecycle.Closed, nil)

	pay := e.pay(t, ctx, id, e.regCash(300)).Registration.Payments[0]
	_, err := e.events.ConfirmRegistrationPayment(e.orgCtx, pay.ID, 300)
	require.NoError(t, err)
	e.setAttended(t, id, e.items[0].ID, 1)

	err = e.events.RemoveRegistration(e.mgrCtx, id)
	requireReason(t, err, service.ErrFailedPrecondition, domainerr.ReasonHasConfirmedPayment)
	_, err = e.events.AddRegistrationPayment(e.orgCtx, id, e.regCash(-300))
	require.NoError(t, err)
	err = e.events.RemoveRegistration(e.mgrCtx, id)
	requireReason(t, err, service.ErrFailedPrecondition, domainerr.ReasonBelowAttended)
	assert.Equal(t, 1, e.registrationCount(t, e.evID))

	_, err = e.events.SetAttendance(e.mgrCtx, id, []service.AttendanceInput{attend(e.items[0].ID, 0, 1)})
	require.NoError(t, err)
	assert.ErrorIs(t, e.events.RemoveRegistration(e.strangerCtx, id), service.ErrPermissionDenied)
	assert.ErrorIs(t, e.events.RemoveRegistration(ctx, id), service.ErrPermissionDenied, "the member uses CancelRegistration")
	require.NoError(t, e.events.RemoveRegistration(e.mgrCtx, id), "a refund that sums to 0 is enough")
	assert.Zero(t, e.registrationCount(t, e.evID))
	var left int
	require.NoError(t, e.db.Raw(`SELECT count(*) FROM payments WHERE registration_id = ?`, id).Scan(&left).Error)
	assert.Zero(t, left, "payments removed with it")
	assert.Zero(t, e.seats(t, e.items[0].ID))
	assert.ErrorIs(t, e.events.RemoveRegistration(e.mgrCtx, id), service.ErrNotFound, "already gone")
}

// RG-20: an archived event freezes its registrations for the people who run
// it too: no registering someone, no changing, no removing. Money (PY-14)
// and attendance (AT-01) have their own rules.
func TestRule_RG20_ArchivedEventFreezesRegistrations(t *testing.T) {
	e := newRegEnv(t, nil)
	e.manage(t)
	u, mctx := e.member(t)
	mine := e.register(t, mctx, seat(e.items[0], 1))
	id := mine.Registration.ID
	walkIn := fixtures.User(t, e.db, "walk-in", user.RoleUser)
	e.putEvent(t, e.evID, lifecycle.Archived, nil)
	before := e.registrationState(t, e.evID)

	for _, caller := range []struct {
		who string
		ctx context.Context
	}{{"organizer", e.orgCtx}, {"manager", e.mgrCtx}} {
		// Changing an existing registration.
		_, err := e.events.AdjustRegistration(caller.ctx, e.adjust(u.ID, seat(e.items[0], 1), seat(e.items[1], 2)))
		assert.ErrorIs(t, err, service.ErrFailedPrecondition, "%s changes a registration", caller.who)
		// Registering someone who has none.
		in := e.adjust(walkIn.ID, seat(e.items[0], 1))
		in.Contact = &lineContact
		_, err = e.events.AdjustRegistration(caller.ctx, in)
		assert.ErrorIs(t, err, service.ErrFailedPrecondition, "%s registers someone", caller.who)
		assert.Equal(t, 1, e.registrationCount(t, e.evID), "no registration appeared for %s", caller.who)
		// Removing one nothing else would refuse.
		assert.ErrorIs(t, e.events.RemoveRegistration(caller.ctx, id), service.ErrFailedPrecondition, "%s removes a registration", caller.who)
		assert.Equal(t, 1, e.registrationCount(t, e.evID), "still there for %s", caller.who)
		assert.Equal(t, before, e.registrationState(t, e.evID), "registrations and items unchanged for %s", caller.who)
	}

	// The permission check comes first: an archived event is hidden from
	// people who do not run it, so a stranger gets NotFound, not the freeze.
	_, err := e.events.AdjustRegistration(e.strangerCtx, e.adjust(u.ID, seat(e.items[0], 1), seat(e.items[1], 2)))
	assert.ErrorIs(t, err, service.ErrNotFound)
	assert.NotErrorIs(t, err, service.ErrFailedPrecondition)
	err = e.events.RemoveRegistration(e.strangerCtx, id)
	assert.ErrorIs(t, err, service.ErrNotFound)
	assert.NotErrorIs(t, err, service.ErrFailedPrecondition)
	assert.Equal(t, before, e.registrationState(t, e.evID))

	// Money stays open (PY-14).
	v, err := e.events.AddRegistrationPayment(e.mgrCtx, id, e.regCash(5))
	require.NoError(t, err)
	assert.Len(t, v.Registration.Payments, 1)
}

// RG-13: filtering by item lists only those who registered for it.
func TestRule_RG13_FilterRegistrationsByItem(t *testing.T) {
	e := newRegEnv(t, nil)
	_, c1 := e.member(t)
	a := e.register(t, c1, seat(e.items[0], 1))
	e.clk.Advance(time.Minute)
	_, c2 := e.member(t)
	b := e.register(t, c2, seat(e.items[1], 2))
	e.clk.Advance(time.Minute)
	_, c3 := e.member(t)
	c := e.register(t, c3, seat(e.items[0], 1), seat(e.items[1], 1))

	got := e.list(t, e.orgCtx, service.ListRegistrationsInput{EventItemID: e.items[0].ID})
	assert.Equal(t, []string{a.Registration.ID, c.Registration.ID}, ids(got.Registrations))
	assert.Equal(t, 2, got.Total)
	assert.Equal(t, 3, got.TotalCount, "counts are for the whole event")
	got = e.list(t, e.orgCtx, service.ListRegistrationsInput{EventItemID: e.items[1].ID})
	assert.Equal(t, []string{b.Registration.ID, c.Registration.ID}, ids(got.Registrations))
	got = e.list(t, e.orgCtx, service.ListRegistrationsInput{})
	assert.Equal(t, []string{a.Registration.ID, b.Registration.ID, c.Registration.ID}, ids(got.Registrations), "oldest first")
	got = e.list(t, e.orgCtx, service.ListRegistrationsInput{Limit: 1, Offset: 1})
	assert.Equal(t, []string{b.Registration.ID}, ids(got.Registrations))
	assert.Equal(t, 3, got.Total)

	// The query matches display names and contact handles, any case.
	got = e.list(t, e.orgCtx, service.ListRegistrationsInput{Query: "MEMBER-2"})
	assert.Equal(t, []string{b.Registration.ID}, ids(got.Registrations))
	got = e.list(t, e.orgCtx, service.ListRegistrationsInput{Query: lineContact.Handle})
	assert.Len(t, got.Registrations, 3)

	_, err := e.events.ListEventRegistrations(e.orgCtx, service.ListRegistrationsInput{EventID: e.evID, EventItemID: fixtures.ID("no-such-item")})
	assert.ErrorIs(t, err, service.ErrNotFound, "an item of no event, or of another")
}

// The payments page's filters (A-14b): one registration with a pending
// record, one overpaid, one with neither; each filter returns its one,
// the counts are the whole event's.
func TestListEventRegistrations_PaymentFilters(t *testing.T) {
	e := newRegEnv(t, nil)
	e.manage(t)
	pctx, pending := e.registered(t)
	e.pay(t, pctx, pending.Registration.ID, e.regCash(100))
	_, over := e.registered(t)
	_, err := e.events.AddRegistrationPayment(e.orgCtx, over.Registration.ID, e.regCash(400))
	require.NoError(t, err)
	e.clk.Advance(time.Minute)
	_, none := e.registered(t)

	got := e.list(t, e.mgrCtx, service.ListRegistrationsInput{PaymentPendingOnly: true})
	assert.Equal(t, []string{pending.Registration.ID}, ids(got.Registrations))
	got = e.list(t, e.mgrCtx, service.ListRegistrationsInput{OverpaidOnly: true})
	assert.Equal(t, []string{over.Registration.ID}, ids(got.Registrations))
	assert.Equal(t, payment.StatusOverpaid, got.Registrations[0].Summary.Status)
	got = e.list(t, e.mgrCtx, service.ListRegistrationsInput{NotFullyPaidOnly: true})
	assert.Equal(t, []string{pending.Registration.ID, none.Registration.ID}, ids(got.Registrations), "oldest first")
	got = e.list(t, e.mgrCtx, service.ListRegistrationsInput{PaymentPendingOnly: true, OverpaidOnly: true})
	assert.Empty(t, got.Registrations, "filters combine as an intersection")
	assert.Equal(t, 3, got.TotalCount)
	assert.Equal(t, 1, got.PaymentPendingCount)
	assert.Equal(t, 1, got.OverpaidCount)
	assert.Equal(t, 2, got.NotFullyPaidCount)

	// The event's own pending count: right for those who run it, 0 for others.
	v, err := e.events.GetEvent(e.mgrCtx, e.evID)
	require.NoError(t, err)
	assert.Equal(t, 1, v.PendingPaymentCount)
	v, err = e.events.GetEvent(pctx, e.evID)
	require.NoError(t, err)
	assert.Zero(t, v.PendingPaymentCount)
	managed, _, err := e.events.ListManagerEvents(e.mgrCtx, false, 0, 0)
	require.NoError(t, err)
	require.Len(t, managed, 1)
	assert.Equal(t, 1, managed[0].PendingPaymentCount)
}

// AT-01: the people who run the event record arrived seats, 0 up to the
// quantity, with when and by whom; a stale expected value is Aborted; an
// archived event is closed to it.
func TestRule_AT01_AttendanceWithinQuantity(t *testing.T) {
	e := newRegEnv(t, nil)
	e.manage(t)
	_, ctx := e.member(t)
	r := e.register(t, ctx, seat(e.items[0], 1), seat(e.items[1], 3))
	id := r.Registration.ID
	e.putEvent(t, e.evID, lifecycle.Closed, nil)
	e.clk.Advance(time.Hour)

	v, err := e.events.SetAttendance(e.mgrCtx, id, []service.AttendanceInput{attend(e.items[1].ID, 2, 0)})
	require.NoError(t, err)
	line := v.Registration.Item(e.items[1].ID)
	assert.Equal(t, 2, line.AttendedQuantity)
	require.NotNil(t, line.AttendedAt)
	assert.True(t, line.AttendedAt.Equal(e.clk.Now()))
	require.NotNil(t, line.AttendedBy)
	assert.Equal(t, e.manager.ID, line.AttendedBy.ID)
	assert.Zero(t, v.Registration.Item(e.items[0].ID).AttendedQuantity, "items not listed are left alone")

	// Another helper saw 0: refused, nothing written.
	_, err = e.events.SetAttendance(e.orgCtx, id, []service.AttendanceInput{attend(e.items[0].ID, 1, 0), attend(e.items[1].ID, 3, 0)})
	requireReason(t, err, service.ErrAborted, domainerr.ReasonConflict)
	v, err = e.events.GetMyEventRegistration(ctx, e.evID)
	require.NoError(t, err)
	assert.Zero(t, v.Registration.Item(e.items[0].ID).AttendedQuantity, "the whole request rolled back")

	for name, entries := range map[string][]service.AttendanceInput{
		"none":           nil,
		"the same twice": {attend(e.items[0].ID, 1, 0), attend(e.items[0].ID, 1, 0)},
		"over quantity":  {attend(e.items[1].ID, 4, 2)},
		"negative":       {attend(e.items[1].ID, -1, 2)},
		"over one seat":  {attend(e.items[0].ID, 2, 0)},
	} {
		_, err := e.events.SetAttendance(e.orgCtx, id, entries)
		assert.ErrorIs(t, err, service.ErrInvalidArgument, name)
	}
	_, err = e.events.SetAttendance(e.orgCtx, id, []service.AttendanceInput{attend(fixtures.ID("no-item"), 1, 0)})
	assert.ErrorIs(t, err, service.ErrNotFound, "an item the registration does not have")

	// Unchanged values are not rewritten: who and when stay.
	e.clk.Advance(time.Hour)
	v, err = e.events.SetAttendance(e.orgCtx, id, []service.AttendanceInput{attend(e.items[1].ID, 2, 2), attend(e.items[0].ID, 1, 0)})
	require.NoError(t, err)
	assert.Equal(t, e.manager.ID, v.Registration.Item(e.items[1].ID).AttendedBy.ID)
	assert.Equal(t, e.org.ID, v.Registration.Item(e.items[0].ID).AttendedBy.ID)

	_, err = e.events.SetAttendance(ctx, id, []service.AttendanceInput{attend(e.items[0].ID, 0, 1)})
	assert.ErrorIs(t, err, service.ErrPermissionDenied, "the member only sees it")
	e.putEvent(t, e.evID, lifecycle.Archived, nil)
	_, err = e.events.SetAttendance(e.orgCtx, id, []service.AttendanceInput{attend(e.items[0].ID, 0, 1)})
	assert.ErrorIs(t, err, service.ErrFailedPrecondition, "archived")
}

// AT-01: two helpers add one at the same moment, both having seen 0: one
// succeeds, the other is Aborted, and the count is 1.
func TestRule_AT01_ConcurrentAttendance(t *testing.T) {
	pgtest.FailOnDeadlock(t, pgtest.New(t))
	e := newRegEnv(t, nil)
	e.manage(t)
	_, ctx := e.member(t)
	r := e.register(t, ctx, seat(e.items[1], 3))
	errs := make([]error, 2)
	var wg sync.WaitGroup
	start := make(chan struct{})
	for i, c := range []context.Context{e.orgCtx, e.mgrCtx} {
		wg.Go(func() {
			<-start
			_, errs[i] = e.events.SetAttendance(c, r.Registration.ID, []service.AttendanceInput{attend(e.items[1].ID, 1, 0)})
		})
	}
	close(start)
	wg.Wait()
	ok := 0
	for _, err := range errs {
		if err == nil {
			ok++
			continue
		}
		requireReason(t, err, service.ErrAborted, domainerr.ReasonConflict)
	}
	assert.Equal(t, 1, ok)
	v, err := e.events.GetMyEventRegistration(ctx, e.evID)
	require.NoError(t, err)
	assert.Equal(t, 1, v.Registration.Item(e.items[1].ID).AttendedQuantity)
}

// AT-02, the manager's half: a manager's change cannot go below the seats
// arrived either.
func TestRule_AT02_CannotReduceBelowAttended_Manager(t *testing.T) {
	e := newRegEnv(t, nil)
	e.manage(t)
	u, ctx := e.member(t)
	e.register(t, ctx, seat(e.items[0], 1), seat(e.items[1], 3))
	r, err := e.events.GetMyEventRegistration(ctx, e.evID)
	require.NoError(t, err)
	_, err = e.events.SetAttendance(e.mgrCtx, r.Registration.ID, []service.AttendanceInput{attend(e.items[1].ID, 2, 0), attend(e.items[0].ID, 1, 0)})
	require.NoError(t, err)

	_, err = e.events.AdjustRegistration(e.mgrCtx, e.adjust(u.ID, seat(e.items[0], 1), seat(e.items[1], 1)))
	requireReason(t, err, service.ErrFailedPrecondition, domainerr.ReasonBelowAttended)
	_, err = e.events.AdjustRegistration(e.mgrCtx, e.adjust(u.ID, seat(e.items[1], 3)))
	requireReason(t, err, service.ErrFailedPrecondition, domainerr.ReasonBelowAttended)
	v, err := e.events.AdjustRegistration(e.mgrCtx, e.adjust(u.ID, seat(e.items[0], 1), seat(e.items[1], 2)))
	require.NoError(t, err, "down to exactly what arrived")
	assert.Equal(t, 2, v.Registration.Item(e.items[1].ID).Quantity)
}

// AT-03: members see their arrived seats; the list can show only those not
// fully arrived, with per-item totals for the whole event, an item nobody
// registered included as 0.
func TestRule_AT03_AttendanceVisibleAndFilterable(t *testing.T) {
	e := newRegEnv(t, func(in *service.EventInput) {
		in.Items = append(in.Items, service.EventItemInput{Name: "晚場", Price: 200})
	})
	_, c1 := e.member(t)
	a := e.register(t, c1, seat(e.items[0], 1), seat(e.items[1], 2))
	e.clk.Advance(time.Minute)
	_, c2 := e.member(t)
	b := e.register(t, c2, seat(e.items[1], 1))
	_, err := e.events.SetAttendance(e.orgCtx, a.Registration.ID, []service.AttendanceInput{attend(e.items[0].ID, 1, 0), attend(e.items[1].ID, 2, 0)})
	require.NoError(t, err)

	mine, err := e.events.GetMyEventRegistration(c1, e.evID)
	require.NoError(t, err)
	assert.Equal(t, 2, mine.Registration.Item(e.items[1].ID).AttendedQuantity)

	got := e.list(t, e.orgCtx, service.ListRegistrationsInput{NotFullyAttendedOnly: true})
	assert.Equal(t, []string{b.Registration.ID}, ids(got.Registrations))
	assert.Equal(t, 1, got.NotFullyAttendedCount)
	assert.Equal(t, 2, got.TotalCount)
	got = e.list(t, e.orgCtx, service.ListRegistrationsInput{NotFullyAttendedOnly: true, EventItemID: e.items[0].ID})
	assert.Empty(t, got.Registrations, "only that item is looked at")
	assert.Equal(t, []service.ItemAttendance{
		{EventItemID: e.items[0].ID, ItemName: "上午場", RegistrationCount: 1, RegisteredQuantity: 1, AttendedQuantity: 1},
		{EventItemID: e.items[1].ID, ItemName: "下午場", RegistrationCount: 2, RegisteredQuantity: 3, AttendedQuantity: 2},
		{EventItemID: e.items[2].ID, ItemName: "晚場"},
	}, got.Attendance, "the whole event, whatever the filters")
}

// registrationState is every registration of the event with its items
// (quantity, attended) and payment records (status, amount), to compare
// before and after a refused call.
func (e *regEnv) registrationState(t *testing.T, eventID string) string {
	t.Helper()
	var s string
	require.NoError(t, e.db.Raw(`
		SELECT coalesce(string_agg(
			r.id::text || '|' || r.user_id::text || '|' || r.discount_amount::text || '|' || r.updated_at::text ||
			'|items:' || coalesce((SELECT string_agg(i.event_item_id::text || ':' || i.quantity::text || ':' || i.attended_quantity::text, ','
				ORDER BY i.event_item_id) FROM registration_items i WHERE i.registration_id = r.id), '') ||
			'|payments:' || coalesce((SELECT string_agg(p.id::text || ':' || p.status || ':' || p.amount::text, ','
				ORDER BY p.id) FROM payments p WHERE p.registration_id = r.id), ''),
			';' ORDER BY r.id), '')
		FROM registrations r WHERE r.event_id = ?`, eventID).Scan(&s).Error)
	return s
}

// foreign is an open event of another organizer, with a member's
// registration for one seat and a pending payment record of 300 on it.
type foreign struct {
	evID, regID, userID, payID string
	items                      []*event.Item
	ownerCtx                   context.Context
}

func (e *regEnv) foreignEvent(t *testing.T) *foreign {
	t.Helper()
	creator := fixtures.User(t, e.db, "foreign-creator", user.RoleOrganizer)
	v, err := e.events.CreateEvent(fixtures.AuthContext(creator), evInput())
	require.NoError(t, err)
	f := &foreign{evID: v.Event.ID}
	e.putEvent(t, f.evID, lifecycle.Open, nil)
	f.items = e.eventRow(t, f.evID).Items
	owner, ownerCtx := e.member(t)
	f.ownerCtx, f.userID = ownerCtx, owner.ID
	in := e.registration(seat(f.items[0], 1))
	in.EventID = f.evID
	r, _, err := e.events.SaveMyRegistration(ownerCtx, in)
	require.NoError(t, err)
	f.regID = r.Registration.ID
	f.payID = fixtures.RegistrationPayment(t, e.db, "foreign-pay", f.regID, fixtures.PaymentRow{Status: "pending", Method: "cash",
		Amount: 300, PaidAt: gbStart, RecordedBy: owner.ID})
	return f
}

// AZ-01 on the manager RPCs: another event's registration is not found when
// that event is hidden from the caller, and refused when it is visible but
// not theirs to run.
func TestRule_AZ01_ForeignIdsRejected_ManagedRegistrations(t *testing.T) {
	e := newRegEnv(t, nil)
	_, ctx := e.member(t)
	r := e.register(t, ctx, seat(e.items[0], 1))
	id := r.Registration.ID
	entries := []service.AttendanceInput{attend(e.items[0].ID, 1, 0)}
	in := service.ListRegistrationsInput{EventID: e.evID}
	before := e.registrationState(t, e.evID)
	// A change that would show: another seat on the second item.
	change := e.adjust(r.Registration.UserID, seat(e.items[0], 1), seat(e.items[1], 2))

	// Visible (open), not the stranger's to run.
	_, err := e.events.ListEventRegistrations(e.strangerCtx, in)
	assert.ErrorIs(t, err, service.ErrPermissionDenied)
	_, err = e.events.AdjustRegistration(e.strangerCtx, change)
	assert.ErrorIs(t, err, service.ErrPermissionDenied)
	assert.ErrorIs(t, e.events.RemoveRegistration(e.strangerCtx, id), service.ErrPermissionDenied)
	_, err = e.events.SetAttendance(e.strangerCtx, id, entries)
	assert.ErrorIs(t, err, service.ErrPermissionDenied)
	assert.Equal(t, before, e.registrationState(t, e.evID), "the stranger changed nothing while open")

	// Hidden (draft).
	e.putEvent(t, e.evID, lifecycle.Draft, nil)
	_, err = e.events.ListEventRegistrations(e.strangerCtx, in)
	assert.ErrorIs(t, err, service.ErrNotFound)
	_, err = e.events.AdjustRegistration(e.strangerCtx, change)
	assert.ErrorIs(t, err, service.ErrNotFound)
	assert.ErrorIs(t, e.events.RemoveRegistration(e.strangerCtx, id), service.ErrNotFound)
	_, err = e.events.SetAttendance(e.strangerCtx, id, entries)
	assert.ErrorIs(t, err, service.ErrNotFound)
	assert.Equal(t, before, e.registrationState(t, e.evID), "the stranger changed nothing while a draft")

	// Unknown IDs, and nothing changed by any of the refusals.
	_, err = e.events.ListEventRegistrations(e.orgCtx, service.ListRegistrationsInput{EventID: fixtures.ID("no-such-event")})
	assert.ErrorIs(t, err, service.ErrNotFound)
	assert.ErrorIs(t, e.events.RemoveRegistration(e.orgCtx, fixtures.ID("no-such-registration")), service.ErrNotFound)
	_, err = e.events.SetAttendance(e.orgCtx, fixtures.ID("no-such-registration"), entries)
	assert.ErrorIs(t, err, service.ErrNotFound)
	_, err = e.events.AdjustRegistration(e.orgCtx, service.AdjustRegistrationInput{EventID: fixtures.ID("no-such-event"), UserID: r.Registration.UserID,
		Items: []service.RegistrationItemInput{seat(e.items[0], 1)}})
	assert.ErrorIs(t, err, service.ErrNotFound)
	assert.Equal(t, 1, e.registrationCount(t, e.evID))
	assert.Equal(t, 1, e.seats(t, e.items[0].ID))
	assert.Equal(t, before, e.registrationState(t, e.evID), "unknown IDs changed nothing")

	// An item of another event in an adjustment.
	other := newRegEnvIn(t, e.evEnv)
	otherBefore := other.registrationState(t, other.evID)
	_, err = e.events.AdjustRegistration(e.orgCtx, e.adjust(r.Registration.UserID, seat(other.items[0], 1)))
	assert.ErrorIs(t, err, service.ErrNotFound)
	_, err = e.events.AdjustRegistration(e.orgCtx, e.adjust(r.Registration.UserID, seat(e.items[0], 1), seat(other.items[1], 1)))
	assert.ErrorIs(t, err, service.ErrNotFound)
	assert.Equal(t, before, e.registrationState(t, e.evID), "the registration's items are unchanged")
	assert.Equal(t, otherBefore, other.registrationState(t, other.evID), "the other event is unchanged")
	assert.Zero(t, other.seats(t, other.items[0].ID))

	// Event A's organizer with the registration of event B, an organizer's
	// event of their own: hidden while a draft, visible but not theirs once open.
	f := e.foreignEvent(t)
	fEntries := []service.AttendanceInput{attend(f.items[0].ID, 1, 0)}
	fChange := service.AdjustRegistrationInput{EventID: f.evID, UserID: f.userID,
		Items: []service.RegistrationItemInput{seat(f.items[0], 1), seat(f.items[1], 2)}}
	e.putEvent(t, e.evID, lifecycle.Open, nil)
	e.manage(t)
	for _, phase := range []struct {
		status lifecycle.Status
		want   error
	}{{lifecycle.Draft, service.ErrNotFound}, {lifecycle.Open, service.ErrPermissionDenied}} {
		e.putEvent(t, f.evID, phase.status, nil)
		fBefore, aBefore := e.registrationState(t, f.evID), e.registrationState(t, e.evID)
		for _, caller := range []struct {
			who string
			ctx context.Context
		}{{"creator of A", e.orgCtx}, {"manager of A", e.mgrCtx}} {
			who, c := caller.who, caller.ctx
			msg := who + " while B is " + phase.status.Text()
			assert.ErrorIs(t, e.events.RemoveRegistration(c, f.regID), phase.want, "RemoveRegistration: "+msg)
			_, err = e.events.SetAttendance(c, f.regID, fEntries)
			assert.ErrorIs(t, err, phase.want, "SetAttendance: "+msg)
			_, err = e.events.AdjustRegistration(c, fChange)
			assert.ErrorIs(t, err, phase.want, "AdjustRegistration: "+msg)
			_, err = e.events.ListEventRegistrations(c, service.ListRegistrationsInput{EventID: f.evID})
			assert.ErrorIs(t, err, phase.want, "ListEventRegistrations: "+msg)
		}
		assert.Equal(t, fBefore, e.registrationState(t, f.evID), "B's registrations, items, attendance and payments are unchanged while %s", phase.status.Text())
		assert.Equal(t, aBefore, e.registrationState(t, e.evID), "A is unchanged while B is %s", phase.status.Text())
	}
}

// QR-02: only the people who run the registration's event find it by its
// code; an unknown code and a caller who does not run the event get the very
// same NotFound, so a code says nothing to someone who guesses it.
func TestRule_QR02_LookupByCodeManagersOnly(t *testing.T) {
	e := newRegEnv(t, nil)
	e.manage(t)
	owner, ownerCtx := e.member(t)
	_, otherCtx := e.member(t)
	v := e.register(t, ownerCtx, seat(e.items[0], 1))
	code := v.Registration.CheckinCode

	// Another event's manager: runs an event of their own, not this one.
	elsewhere := e.createEvent(t, nil).Event.ID
	otherMgr := fixtures.User(t, e.db, "other-event-mgr", user.RoleUser)
	fixtures.EventManager(t, e.db, elsewhere, otherMgr.ID)

	// The creator and an added manager find it, with the payments and totals.
	for name, ctx := range map[string]context.Context{"creator": e.orgCtx, "manager": e.mgrCtx} {
		got, err := e.events.GetRegistrationByCheckinCode(ctx, code)
		require.NoError(t, err, name)
		assert.Equal(t, v.Registration.ID, got.Registration.ID, name)
		assert.Equal(t, owner.ID, got.Registration.UserID, name)
		assert.Equal(t, v.Subtotal, got.Subtotal, name)
	}

	// Everyone else, and a code nobody has: one error, same text.
	_, want := e.events.GetRegistrationByCheckinCode(e.orgCtx, "no-such-code-no-such-code")
	require.ErrorIs(t, want, service.ErrNotFound)
	for name, c := range map[string]struct {
		ctx  context.Context
		code string
	}{
		"other event's manager": {fixtures.AuthContext(otherMgr), code},
		"ordinary member":       {otherCtx, code},
		"stranger":              {e.strangerCtx, code},
		"the registrant":        {ownerCtx, code},
		"random code":           {e.mgrCtx, "AAAAAAAAAAAAAAAAAAAAAA"},
		"empty code":            {e.mgrCtx, ""},
	} {
		_, err := e.events.GetRegistrationByCheckinCode(c.ctx, c.code)
		require.ErrorIs(t, err, service.ErrNotFound, name)
		assert.Equal(t, want.Error(), err.Error(), name)
		assert.Equal(t, want, err, name, "one shared error value")
	}

	// Not signed in is a different question, answered before any lookup.
	_, err := e.events.GetRegistrationByCheckinCode(context.Background(), code)
	assert.ErrorIs(t, err, service.ErrUnauthorized)
}

// RG-18: a manager cannot create a registration for a suspended person
// (like AJ-03 for orders); the registration a suspended person already has
// stays adjustable, and a deleted person is still "no such user".
func TestRule_RG18_NoNewRegistrationForSuspendedPerson(t *testing.T) {
	e := newRegEnv(t, nil)
	e.manage(t)
	u, mctx := e.member(t)
	mine := e.register(t, mctx, seat(e.items[0], 1))

	// Suspended, with no registration: refused for the organizer and for a
	// manager alike, and nothing is written.
	gone := fixtures.User(t, e.db, "suspended", user.RoleUser)
	require.NoError(t, e.db.Exec(`UPDATE users SET suspended_at = ? WHERE id = ?`, time.Now(), gone.ID).Error)
	before := e.seats(t, e.items[0].ID)
	regs := e.registrationCount(t, e.evID)
	for _, ctx := range []context.Context{e.orgCtx, e.mgrCtx} {
		in := e.adjust(gone.ID, seat(e.items[0], 1))
		in.Contact = &lineContact
		_, err := e.events.AdjustRegistration(ctx, in)
		assert.ErrorIs(t, err, service.ErrFailedPrecondition)
		assert.Contains(t, err.Error(), "已被停權")
	}
	assert.Equal(t, before, e.seats(t, e.items[0].ID), "seats unchanged")
	assert.Equal(t, regs, e.registrationCount(t, e.evID), "no registration written")
	var items int
	require.NoError(t, e.db.Raw(`SELECT count(*) FROM registration_items ri JOIN registrations r ON r.id = ri.registration_id WHERE r.user_id = ?`, gone.ID).Scan(&items).Error)
	assert.Zero(t, items)

	// Suspended after registering: the managers can still fix it.
	require.NoError(t, e.db.Exec(`UPDATE users SET suspended_at = ? WHERE id = ?`, time.Now(), u.ID).Error)
	v, err := e.events.AdjustRegistration(e.orgCtx, e.adjust(u.ID, seat(e.items[0], 1), seat(e.items[1], 2)))
	require.NoError(t, err)
	assert.Equal(t, mine.Registration.ID, v.Registration.ID)
	assert.Equal(t, map[string]int{e.items[0].ID: 1, e.items[1].ID: 2}, quantities(v.Registration))

	// A deleted person is not found, as before.
	deleted := fixtures.User(t, e.db, "deleted", user.RoleUser)
	require.NoError(t, e.db.Exec(`UPDATE users SET display_name = '已刪除的使用者', email = NULL, notify_activity = false, notify_deadline = false, deleted_at = ? WHERE id = ?`, time.Now(), deleted.ID).Error)
	in := e.adjust(deleted.ID, seat(e.items[0], 1))
	in.Contact = &lineContact
	_, err = e.events.AdjustRegistration(e.orgCtx, in)
	assert.ErrorIs(t, err, service.ErrNotFound)
}

// RG-18 rests on the suspension locking the user row: a new registration
// whose insert waits for that lock reads the suspension once it commits.
// A third transaction holds the person's session, which the suspension
// deletes after locking the row, so both are under way at once.
func TestRule_RG18_SuspensionWhileRegistrationWaits(t *testing.T) {
	pgtest.FailOnDeadlock(t, pgtest.New(t))
	e := newRegEnv(t, nil)
	u := fixtures.User(t, e.db, "rg18-race", user.RoleUser)
	session := uuid.NewString()
	require.NoError(t, e.db.Exec(`INSERT INTO sessions (id, token_hash, user_id, created_at, last_seen_at, expires_at) VALUES (?, 'rg18', ?, now(), now(), now())`, session, u.ID).Error)
	regs := e.registrationCount(t, e.evID)

	t0 := e.db.Begin()
	t.Cleanup(func() { t0.Rollback() })
	require.NoError(t, t0.Exec(`SELECT id FROM sessions WHERE id = ? FOR UPDATE`, session).Error)
	suspended := inBackground(func() error { _, err := e.users.SetUserSuspended(e.adminCtx, u.ID, true); return err })
	lockWaits(t, e.db, 1) // holds the user row, waits on t0 for the session
	created := inBackground(func() error {
		in := e.adjust(u.ID, seat(e.items[0], 1))
		in.Contact = &lineContact
		_, err := e.events.AdjustRegistration(e.orgCtx, in)
		return err
	})
	lockWaits(t, e.db, 2) // the insert's foreign key waits for the user row
	require.NoError(t, t0.Commit().Error)

	require.NoError(t, <-suspended)
	err := <-created
	require.ErrorIs(t, err, service.ErrFailedPrecondition)
	assert.Contains(t, err.Error(), "已被停權")
	assert.Equal(t, regs, e.registrationCount(t, e.evID), "no registration written")
}
