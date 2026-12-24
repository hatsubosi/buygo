package service_test

import (
	"context"
	"fmt"
	"strings"
	"sync"
	"testing"
	"time"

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

// regEnv is an open event from evInput (changed by change) and people to
// register: items[0] is 上午場 (300, at most 10, one seat a person),
// items[1] 下午場 (500, several seats a person, no cap); one discount of
// 100 for two distinct items; a notice.
type regEnv struct {
	*evEnv
	evID     string
	items    []*event.Item
	memberNo int
}

func newRegEnv(t *testing.T, change func(*service.EventInput)) *regEnv {
	t.Helper()
	e := &regEnv{evEnv: newEvEnv(t)}
	e.evID = e.createEvent(t, change).Event.ID
	e.putEvent(t, e.evID, lifecycle.Open, nil)
	e.items = e.eventRow(t, e.evID).Items
	return e
}

func (e *regEnv) member(t *testing.T) (*user.User, context.Context) {
	t.Helper()
	e.memberNo++
	u := fixtures.User(t, e.db, fmt.Sprintf("member-%d", e.memberNo), user.RoleUser)
	return u, fixtures.AuthContext(u)
}

func seat(it *event.Item, n int) service.RegistrationItemInput {
	return service.RegistrationItemInput{EventItemID: it.ID, Quantity: n}
}

// registration is a SaveMyRegistration request for the env's event, with a
// contact and the notice agreed.
func (e *regEnv) registration(items ...service.RegistrationItemInput) service.SaveMyRegistrationInput {
	return service.SaveMyRegistrationInput{EventID: e.evID, Items: items, Contact: lineContact, NoticeAgreed: true}
}

func (e *regEnv) register(t *testing.T, ctx context.Context, items ...service.RegistrationItemInput) *service.RegistrationView {
	t.Helper()
	v, cancelled, err := e.events.SaveMyRegistration(ctx, e.registration(items...))
	require.NoError(t, err)
	require.False(t, cancelled)
	return v
}

// seats is the item's Σ quantity over every registration, from the table.
func (e *regEnv) seats(t *testing.T, itemID string) int {
	t.Helper()
	var n int
	require.NoError(t, e.db.Raw(`SELECT COALESCE(sum(quantity), 0) FROM registration_items WHERE event_item_id = ?`, itemID).Scan(&n).Error)
	return n
}

func (e *regEnv) registrationCount(t *testing.T, eventID string) int {
	t.Helper()
	var n int
	require.NoError(t, e.db.Raw(`SELECT count(*) FROM registrations WHERE event_id = ?`, eventID).Scan(&n).Error)
	return n
}

func (e *regEnv) setAttended(t *testing.T, regID, itemID string, n int) {
	t.Helper()
	require.NoError(t, e.db.Exec(`UPDATE registration_items SET attended_quantity = ? WHERE registration_id = ? AND event_item_id = ?`,
		n, regID, itemID).Error)
}

func (e *regEnv) payment(t *testing.T, name, regID, status string, amount int64) {
	t.Helper()
	fixtures.RegistrationPayment(t, e.db, name, regID, fixtures.PaymentRow{Status: status, Method: "cash", Amount: amount,
		PaidAt: gbStart, RecordedBy: e.plain.ID, ConfirmedBy: map[bool]string{true: e.org.ID}[status == "confirmed"]})
}

func (e *regEnv) setEvent(t *testing.T, change func(*service.EventInput)) {
	t.Helper()
	in := inputOf(e.eventRow(t, e.evID))
	change(&in)
	_, err := e.events.UpdateEvent(e.orgCtx, e.evID, in)
	require.NoError(t, err)
	e.items = e.eventRow(t, e.evID).Items
}

func quantities(r *event.Registration) map[string]int {
	out := map[string]int{}
	for _, it := range r.Items {
		out[it.EventItemID] = it.Quantity
	}
	return out
}

func TestRule_RG01_OneRegistrationPerUserPerEvent(t *testing.T) {
	pgtest.FailOnDeadlock(t, pgtest.New(t))
	e := newRegEnv(t, nil)
	u, ctx := e.member(t)
	in := e.registration(seat(e.items[0], 1), seat(e.items[1], 2))

	const n = 10
	errs := make([]error, n)
	start := make(chan struct{})
	var wg sync.WaitGroup
	for i := range n {
		wg.Add(1)
		go func() {
			defer wg.Done()
			<-start
			_, _, errs[i] = e.events.SaveMyRegistration(ctx, in)
		}()
	}
	close(start)
	wg.Wait()
	ok := 0
	for i, err := range errs {
		if err == nil {
			ok++
			continue
		}
		requireReason(t, err, domainerr.ErrAborted, domainerr.ReasonConflict)
		t.Logf("save %d: %v", i, err)
	}
	assert.Positive(t, ok)

	var regs []string
	require.NoError(t, e.db.Raw(`SELECT id FROM registrations WHERE event_id = ? AND user_id = ?`, e.evID, u.ID).Scan(&regs).Error)
	require.Len(t, regs, 1)
	v, err := e.events.GetMyEventRegistration(ctx, e.evID)
	require.NoError(t, err)
	assert.Equal(t, regs[0], v.Registration.ID)
	assert.Equal(t, map[string]int{e.items[0].ID: 1, e.items[1].ID: 2}, quantities(v.Registration))
	assert.Equal(t, 1, e.seats(t, e.items[0].ID))
	assert.Equal(t, 2, e.seats(t, e.items[1].ID))
}

func TestRule_RG02_QuantityRules(t *testing.T) {
	e := newRegEnv(t, nil)
	_, ctx := e.member(t)
	try := func(items ...service.RegistrationItemInput) error {
		_, _, err := e.events.SaveMyRegistration(ctx, e.registration(items...))
		return err
	}
	assert.ErrorIs(t, try(seat(e.items[0], 2)), service.ErrInvalidArgument, "one seat a person")
	assert.ErrorIs(t, try(seat(e.items[0], 0)), service.ErrInvalidArgument, "zero")
	assert.ErrorIs(t, try(seat(e.items[1], -1)), service.ErrInvalidArgument, "negative")
	assert.ErrorIs(t, try(seat(e.items[0], 1), seat(e.items[0], 1)), service.ErrInvalidArgument, "an item twice")
	assert.ErrorIs(t, try(), service.ErrInvalidArgument, "a first registration with nothing in it")
	_, _, err := e.events.SaveMyRegistration(ctx, service.SaveMyRegistrationInput{EventID: e.evID})
	assert.ErrorIs(t, err, service.ErrInvalidArgument, "nothing in it and no contact either")
	assert.Zero(t, e.registrationCount(t, e.evID), "rejected first saves leave nothing")

	v := e.register(t, ctx, seat(e.items[0], 1), seat(e.items[1], 3))
	assert.Equal(t, map[string]int{e.items[0].ID: 1, e.items[1].ID: 3}, quantities(v.Registration))
	assert.ErrorIs(t, try(seat(e.items[0], 2)), service.ErrInvalidArgument, "still one seat a person on a change")
}

func TestRule_RG03_ItemCapIsHardUnderConcurrency(t *testing.T) {
	pgtest.FailOnDeadlock(t, pgtest.New(t))
	cases := []struct {
		name          string
		cap, qty      int
		wantOK        int
		wantRemaining int
	}{
		{"cap 1, ten people want 1", 1, 1, 1, 0},
		{"cap 3, ten people want 2", 3, 2, 1, 1},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			e := newRegEnv(t, func(in *service.EventInput) {
				in.Items[1].MaxParticipants = &c.cap
			})
			item := e.items[1]
			ctxs := make([]context.Context, 10)
			for i := range ctxs {
				_, ctxs[i] = e.member(t)
			}
			errs := make([]error, len(ctxs))
			start := make(chan struct{})
			var wg sync.WaitGroup
			for i := range ctxs {
				wg.Add(1)
				go func() {
					defer wg.Done()
					<-start
					_, _, errs[i] = e.events.SaveMyRegistration(ctxs[i], e.registration(seat(item, c.qty)))
				}()
			}
			close(start)
			wg.Wait()

			ok := 0
			for i, err := range errs {
				if err == nil {
					ok++
					continue
				}
				requireReason(t, err, domainerr.ErrResourceExhausted, domainerr.ReasonQuantityExceeded)
				d, _ := domainerr.DetailOf(err)
				assert.Equal(t, item.ID, d.EventItemID, "save %d", i)
				assert.Empty(t, d.SpecID, "an event item, not a spec")
				assert.Equal(t, c.wantRemaining, d.Remaining, "save %d", i)
			}
			assert.Equal(t, c.wantOK, ok)
			assert.Equal(t, c.wantOK*c.qty, e.seats(t, item.ID))
			assert.Equal(t, c.wantOK, e.registrationCount(t, e.evID), "a rejected first save leaves no registration")
		})
	}
}

func TestRule_RG04_CancelFreesSeats(t *testing.T) {
	two := 2
	e := newRegEnv(t, func(in *service.EventInput) { in.Items[1].MaxParticipants = &two })
	item := e.items[1]
	_, first := e.member(t)
	_, second := e.member(t)
	v := e.register(t, first, seat(item, 2))
	_, _, err := e.events.SaveMyRegistration(second, e.registration(seat(item, 1)))
	requireReason(t, err, domainerr.ErrResourceExhausted, domainerr.ReasonQuantityExceeded)

	e.register(t, first, seat(item, 1))
	e.register(t, second, seat(item, 1))
	assert.Equal(t, 2, e.seats(t, item.ID))

	_, third := e.member(t)
	_, _, err = e.events.SaveMyRegistration(third, e.registration(seat(item, 1)))
	requireReason(t, err, domainerr.ErrResourceExhausted, domainerr.ReasonQuantityExceeded)
	require.NoError(t, e.events.CancelRegistration(first, v.Registration.ID))
	e.register(t, third, seat(item, 1))
	assert.Equal(t, 2, e.seats(t, item.ID))
}

func TestRule_RG05_MinimumIsInformationalOnly(t *testing.T) {
	five := 5
	e := newRegEnv(t, func(in *service.EventInput) { in.Items[0].MinParticipants = &five })
	_, ctx := e.member(t)
	e.register(t, ctx, seat(e.items[0], 1))

	_, err := e.events.UpdateEventStatus(e.orgCtx, e.evID, lifecycle.Closed, nil, false)
	require.NoError(t, err)
	ev := e.eventRow(t, e.evID)
	assert.True(t, ev.Items[0].BelowMinimum())
	assert.Equal(t, 1, e.seats(t, e.items[0].ID), "nothing is cancelled")
	v, err := e.events.GetMyEventRegistration(ctx, e.evID)
	require.NoError(t, err)
	require.NotNil(t, v)
}

func TestRule_RG06_DiscountByDistinctItems(t *testing.T) {
	e := newRegEnv(t, func(in *service.EventInput) {
		in.Items = append(in.Items, service.EventItemInput{Name: "晚場", Price: 200})
		in.Discounts = []service.EventDiscountInput{{MinDistinctItems: 2, DiscountAmount: 200}, {MinDistinctItems: 3, DiscountAmount: 150}}
	})
	_, ctx := e.member(t)

	v := e.register(t, ctx, seat(e.items[0], 1))
	assert.Zero(t, v.Registration.DiscountAmount, "one distinct item")
	v = e.register(t, ctx, seat(e.items[0], 1), seat(e.items[1], 3))
	assert.Equal(t, int64(200), v.Registration.DiscountAmount)
	assert.Equal(t, int64(300+3*500), v.Subtotal)
	assert.Equal(t, int64(300+1500-200), v.Summary.Payable)
	v = e.register(t, ctx, seat(e.items[0], 1), seat(e.items[1], 3), seat(e.items[2], 1))
	assert.Equal(t, int64(200), v.Registration.DiscountAmount, "the largest rule that applies, not the most specific")
	assert.Equal(t, payment.StatusUnpaid, v.Summary.Status)

	// Distinct items, not seats.
	v = e.register(t, ctx, seat(e.items[1], 5))
	assert.Zero(t, v.Registration.DiscountAmount)

	// Never more than the subtotal.
	e.setEvent(t, func(in *service.EventInput) {
		in.Discounts = []service.EventDiscountInput{{MinDistinctItems: 2, DiscountAmount: 5000}}
	})
	v = e.register(t, ctx, seat(e.items[0], 1), seat(e.items[1], 1))
	assert.Equal(t, int64(800), v.Registration.DiscountAmount)
	assert.Zero(t, v.Summary.Payable)

	// A rule change leaves a stored registration as it was; its next save
	// uses the new rules.
	e.setEvent(t, func(in *service.EventInput) {
		in.Discounts = []service.EventDiscountInput{{MinDistinctItems: 2, DiscountAmount: 50}}
	})
	got, err := e.events.GetMyEventRegistration(ctx, e.evID)
	require.NoError(t, err)
	assert.Equal(t, int64(800), got.Registration.DiscountAmount, "kept until the registration is saved again")
	v = e.register(t, ctx, seat(e.items[0], 1), seat(e.items[1], 1))
	assert.Equal(t, int64(50), v.Registration.DiscountAmount)
}

func TestRule_RG07_ItemPricePinned(t *testing.T) {
	e := newRegEnv(t, nil)
	_, ctx := e.member(t)
	e.register(t, ctx, seat(e.items[1], 1))

	e.setEvent(t, func(in *service.EventInput) {
		in.Items[0].Price = 350
		in.Items[1].Price = 800
	})
	v := e.register(t, ctx, seat(e.items[0], 1), seat(e.items[1], 4))
	assert.Equal(t, int64(500), v.Registration.Item(e.items[1].ID).UnitPrice, "kept when the quantity changes")
	assert.Equal(t, int64(350), v.Registration.Item(e.items[0].ID).UnitPrice, "a new item takes the price of now")

	// Dropped and added again: a new line at the price of now.
	e.register(t, ctx, seat(e.items[0], 1))
	v = e.register(t, ctx, seat(e.items[0], 1), seat(e.items[1], 1))
	assert.Equal(t, int64(800), v.Registration.Item(e.items[1].ID).UnitPrice)
}

func TestRule_RG08_ModifyRequiresOpenAndAllowModification(t *testing.T) {
	e := newRegEnv(t, func(in *service.EventInput) { in.Settings.AllowModification = false })
	_, ctx := e.member(t)
	try := func(ctx context.Context, items ...service.RegistrationItemInput) error {
		_, _, err := e.events.SaveMyRegistration(ctx, e.registration(items...))
		return err
	}

	past := gbStart.Add(-time.Hour)
	for _, st := range []struct {
		name     string
		status   lifecycle.Status
		deadline *time.Time
	}{{"closed", lifecycle.Closed, nil}, {"open past the deadline", lifecycle.Open, &past}} {
		e.putEvent(t, e.evID, st.status, st.deadline)
		requireReason(t, try(ctx, seat(e.items[0], 1)), service.ErrFailedPrecondition, domainerr.ReasonNotOpen)
	}
	e.putEvent(t, e.evID, lifecycle.Draft, nil)
	assert.ErrorIs(t, try(ctx, seat(e.items[0], 1)), service.ErrNotFound, "a draft is not shown to members")
	assert.ErrorIs(t, try(ctx), service.ErrNotFound, "nor is it with an empty list")

	e.putEvent(t, e.evID, lifecycle.Open, nil)
	v := e.register(t, ctx, seat(e.items[0], 1))
	assert.False(t, v.CanModify)
	assert.False(t, v.CanCancel)
	requireReason(t, try(ctx, seat(e.items[1], 1)), service.ErrFailedPrecondition, domainerr.ReasonNotModifiable)

	e.setEvent(t, func(in *service.EventInput) { in.Settings.AllowModification = true })
	v = e.register(t, ctx, seat(e.items[1], 1))
	assert.True(t, v.CanModify)
	assert.True(t, v.CanCancel)

	e.putEvent(t, e.evID, lifecycle.Closed, nil)
	requireReason(t, try(ctx, seat(e.items[1], 2)), service.ErrFailedPrecondition, domainerr.ReasonNotOpen)
	got, err := e.events.GetMyEventRegistration(ctx, e.evID)
	require.NoError(t, err)
	assert.False(t, got.CanModify)
	assert.False(t, got.CanCancel)
}

func TestRule_RG10_CancelConditions(t *testing.T) {
	e := newRegEnv(t, nil)

	t.Run("cancel removes the registration, pending payments with it", func(t *testing.T) {
		_, ctx := e.member(t)
		v := e.register(t, ctx, seat(e.items[0], 1))
		e.payment(t, "rg10-pending", v.Registration.ID, "pending", 300)
		require.NoError(t, e.events.CancelRegistration(ctx, v.Registration.ID))
		got, err := e.events.GetMyEventRegistration(ctx, e.evID)
		require.NoError(t, err)
		assert.Nil(t, got)
		assert.Zero(t, e.seats(t, e.items[0].ID))
	})

	t.Run("an empty list on a change cancels too", func(t *testing.T) {
		_, ctx := e.member(t)
		e.register(t, ctx, seat(e.items[1], 1))
		v, cancelled, err := e.events.SaveMyRegistration(ctx, e.registration())
		require.NoError(t, err)
		assert.True(t, cancelled)
		assert.Nil(t, v)
		got, err := e.events.GetMyEventRegistration(ctx, e.evID)
		require.NoError(t, err)
		assert.Nil(t, got)
	})

	t.Run("not someone else's", func(t *testing.T) {
		_, ctx := e.member(t)
		_, other := e.member(t)
		v := e.register(t, ctx, seat(e.items[1], 1))
		assert.ErrorIs(t, e.events.CancelRegistration(other, v.Registration.ID), service.ErrNotFound)
		assert.ErrorIs(t, e.events.CancelRegistration(other, fixtures.ID("no-such-registration")), service.ErrNotFound)
		got, err := e.events.GetMyEventRegistration(ctx, e.evID)
		require.NoError(t, err)
		require.NotNil(t, got)
	})

	t.Run("blocked, checked in a fixed order", func(t *testing.T) {
		_, ctx := e.member(t)
		v := e.register(t, ctx, seat(e.items[1], 2))
		id := v.Registration.ID
		e.payment(t, "rg10-confirmed", id, "confirmed", 100)
		e.setAttended(t, id, e.items[1].ID, 1)
		e.setEvent(t, func(in *service.EventInput) { in.Settings.AllowModification = false })

		requireReason(t, e.events.CancelRegistration(ctx, id), service.ErrFailedPrecondition, domainerr.ReasonNotModifiable)
		e.setEvent(t, func(in *service.EventInput) { in.Settings.AllowModification = true })

		// An empty list is the same path: closed, and without a contact, it
		// is still NOT_MODIFIABLE, as CancelRegistration says.
		e.putEvent(t, e.evID, lifecycle.Closed, nil)
		requireReason(t, e.events.CancelRegistration(ctx, id), service.ErrFailedPrecondition, domainerr.ReasonNotModifiable)
		empty := e.registration()
		empty.Contact = service.ContactInput{}
		_, _, err := e.events.SaveMyRegistration(ctx, empty)
		requireReason(t, err, service.ErrFailedPrecondition, domainerr.ReasonNotModifiable)
		e.putEvent(t, e.evID, lifecycle.Open, nil)

		requireReason(t, e.events.CancelRegistration(ctx, id), service.ErrFailedPrecondition, domainerr.ReasonHasConfirmedPayment)
		_, _, err = e.events.SaveMyRegistration(ctx, empty)
		requireReason(t, err, service.ErrFailedPrecondition, domainerr.ReasonHasConfirmedPayment)
		require.NoError(t, e.db.Exec(`UPDATE payments SET status = 'rejected', confirmed_by = NULL WHERE registration_id = ?`, id).Error)
		requireReason(t, e.events.CancelRegistration(ctx, id), service.ErrFailedPrecondition, domainerr.ReasonBelowAttended)
		got, err := e.events.GetMyEventRegistration(ctx, e.evID)
		require.NoError(t, err)
		assert.False(t, got.CanCancel, "a seat has arrived")
		assert.True(t, got.CanModify)

		e.setAttended(t, id, e.items[1].ID, 0)
		got, err = e.events.GetMyEventRegistration(ctx, e.evID)
		require.NoError(t, err)
		assert.True(t, got.CanCancel)
		require.NoError(t, e.events.CancelRegistration(ctx, id))
	})
}

func TestRule_RG12_NoticeAgreementRequiredOnce(t *testing.T) {
	e := newRegEnv(t, nil)
	_, ctx := e.member(t)
	in := e.registration(seat(e.items[0], 1))
	in.NoticeAgreed = false
	_, _, err := e.events.SaveMyRegistration(ctx, in)
	requireReason(t, err, service.ErrInvalidArgument, domainerr.ReasonNoticeRequired)

	in.NoticeAgreed = true
	v, _, err := e.events.SaveMyRegistration(ctx, in)
	require.NoError(t, err)
	require.NotNil(t, v.Registration.NoticeAgreedAt)
	agreed := *v.Registration.NoticeAgreedAt

	e.clk.Advance(time.Hour)
	e.setEvent(t, func(in *service.EventInput) { in.Settings.NoticeText = "改過的注意事項" })
	in.NoticeAgreed = false
	in.Items = append(in.Items, seat(e.items[1], 1))
	v, _, err = e.events.SaveMyRegistration(ctx, in)
	require.NoError(t, err, "agreed once is enough")
	assert.True(t, v.Registration.NoticeAgreedAt.Equal(agreed))

	// Without a notice nothing is asked.
	plain := newRegEnv(t, func(in *service.EventInput) { in.Settings.NoticeText = "" })
	_, ctx = plain.member(t)
	in = plain.registration(seat(plain.items[0], 1))
	in.NoticeAgreed = false
	v, _, err = plain.events.SaveMyRegistration(ctx, in)
	require.NoError(t, err)
	assert.Nil(t, v.Registration.NoticeAgreedAt)
}

func TestRule_RG14_ContactRequired(t *testing.T) {
	e := newRegEnv(t, nil)
	_, ctx := e.member(t)
	try := func(c service.ContactInput) error {
		in := e.registration(seat(e.items[0], 1))
		in.Contact = c
		_, _, err := e.events.SaveMyRegistration(ctx, in)
		return err
	}
	assert.ErrorIs(t, try(service.ContactInput{Platform: "line"}), service.ErrInvalidArgument, "no handle")
	assert.ErrorIs(t, try(service.ContactInput{Platform: "line", Handle: "   "}), service.ErrInvalidArgument, "blank handle")
	assert.ErrorIs(t, try(service.ContactInput{Platform: "fax", Handle: "@me"}), service.ErrInvalidArgument, "unknown platform")
	assert.ErrorIs(t, try(service.ContactInput{Platform: "line", Handle: strings.Repeat("帳", 101)}), service.ErrInvalidArgument)
	assert.ErrorIs(t, try(service.ContactInput{Platform: "line", Handle: "@me", Note: strings.Repeat("註", 501)}), service.ErrInvalidArgument)
	assert.Zero(t, e.registrationCount(t, e.evID))

	require.NoError(t, try(service.ContactInput{Platform: "discord", Handle: " " + strings.Repeat("帳", 100) + " ", Note: strings.Repeat("註", 500)}))
	v, err := e.events.GetMyEventRegistration(ctx, e.evID)
	require.NoError(t, err)
	assert.Equal(t, "discord", v.Registration.ContactPlatform)
	assert.Equal(t, strings.Repeat("帳", 100), v.Registration.ContactHandle, "trimmed")

	// Required on every save, and replaced whole.
	assert.ErrorIs(t, try(service.ContactInput{Platform: "line"}), service.ErrInvalidArgument)
	require.NoError(t, try(service.ContactInput{Platform: "line", Handle: "@new"}))
	v, err = e.events.GetMyEventRegistration(ctx, e.evID)
	require.NoError(t, err)
	assert.Equal(t, "@new", v.Registration.ContactHandle)
	assert.Empty(t, v.Registration.Note)
}

func TestRule_AT02_CannotReduceBelowAttended_Member(t *testing.T) {
	e := newRegEnv(t, nil)
	_, ctx := e.member(t)
	v := e.register(t, ctx, seat(e.items[0], 1), seat(e.items[1], 3))
	id := v.Registration.ID
	e.setAttended(t, id, e.items[1].ID, 2)
	try := func(items ...service.RegistrationItemInput) error {
		_, _, err := e.events.SaveMyRegistration(ctx, e.registration(items...))
		return err
	}

	requireReason(t, try(seat(e.items[0], 1), seat(e.items[1], 1)), service.ErrFailedPrecondition, domainerr.ReasonBelowAttended)
	requireReason(t, try(seat(e.items[0], 1)), service.ErrFailedPrecondition, domainerr.ReasonBelowAttended)
	requireReason(t, e.events.CancelRegistration(ctx, id), service.ErrFailedPrecondition, domainerr.ReasonBelowAttended)

	require.NoError(t, try(seat(e.items[1], 2)), "down to what arrived, and dropping an item nobody attended")
	got, err := e.events.GetMyEventRegistration(ctx, e.evID)
	require.NoError(t, err)
	assert.Equal(t, map[string]int{e.items[1].ID: 2}, quantities(got.Registration))
	assert.Equal(t, 2, got.Registration.Item(e.items[1].ID).AttendedQuantity, "members see what arrived")
}

func TestRule_QR01_CheckinCodeOnlyToOwner(t *testing.T) {
	e := newRegEnv(t, nil)
	_, ctx := e.member(t)
	_, other := e.member(t)
	v := e.register(t, ctx, seat(e.items[0], 1))
	code := v.Registration.CheckinCode
	assert.GreaterOrEqual(t, len(code), 22)
	w := e.register(t, other, seat(e.items[0], 1))
	assert.NotEqual(t, code, w.Registration.CheckinCode, "one per registration")

	v = e.register(t, ctx, seat(e.items[0], 1), seat(e.items[1], 1))
	assert.Equal(t, code, v.Registration.CheckinCode, "never changes")
	got, err := e.events.GetMyEventRegistration(ctx, e.evID)
	require.NoError(t, err)
	assert.Equal(t, code, got.Registration.CheckinCode)
	list, _, err := e.events.GetMyRegistrations(ctx, 0, 0)
	require.NoError(t, err)
	require.Len(t, list, 1)
	assert.Equal(t, code, list[0].Registration.CheckinCode)
}

func TestMyRegistrations(t *testing.T) {
	e := newRegEnv(t, nil)
	_, ctx := e.member(t)

	got, err := e.events.GetMyEventRegistration(ctx, e.evID)
	require.NoError(t, err)
	assert.Nil(t, got, "none yet")
	_, err = e.events.GetMyEventRegistration(ctx, fixtures.ID("no-such-event"))
	assert.ErrorIs(t, err, service.ErrNotFound)
	_, _, err = e.events.SaveMyRegistration(context.Background(), e.registration(seat(e.items[0], 1)))
	assert.ErrorIs(t, err, service.ErrUnauthorized)

	first := e.register(t, ctx, seat(e.items[0], 1))
	assert.Equal(t, "春季講座", first.Event.Title)
	e.clk.Advance(time.Minute)
	second := newRegEnvIn(t, e.evEnv)
	second.register(t, ctx, seat(second.items[1], 2))

	list, total, err := e.events.GetMyRegistrations(ctx, 0, 0)
	require.NoError(t, err)
	assert.Equal(t, 2, total)
	require.Len(t, list, 2)
	assert.Equal(t, second.evID, list[0].Registration.EventID, "newest first")
	page, total, err := e.events.GetMyRegistrations(ctx, 1, 1)
	require.NoError(t, err)
	assert.Equal(t, 2, total)
	require.Len(t, page, 1)
	assert.Equal(t, e.evID, page[0].Registration.EventID)

	// The owner keeps seeing a registration after the event is archived.
	e.putEvent(t, e.evID, lifecycle.Archived, nil)
	got, err = e.events.GetMyEventRegistration(ctx, e.evID)
	require.NoError(t, err)
	require.NotNil(t, got)
	assert.False(t, got.CanModify)
}

// newRegEnvIn opens another event from evInput in the same env.
func newRegEnvIn(t *testing.T, ev *evEnv) *regEnv {
	t.Helper()
	e := &regEnv{evEnv: ev, memberNo: 1000}
	e.evID = e.createEvent(t, nil).Event.ID
	e.putEvent(t, e.evID, lifecycle.Open, nil)
	e.items = e.eventRow(t, e.evID).Items
	return e
}

func TestRule_AZ01_ForeignIdsRejected_Registrations(t *testing.T) {
	e := newRegEnv(t, nil)
	other := newRegEnvIn(t, e.evEnv)
	_, ctx := e.member(t)

	_, _, err := e.events.SaveMyRegistration(ctx, e.registration(seat(other.items[0], 1)))
	assert.ErrorIs(t, err, service.ErrNotFound)
	_, _, err = e.events.SaveMyRegistration(ctx, e.registration(seat(e.items[0], 1), seat(other.items[1], 1)))
	assert.ErrorIs(t, err, service.ErrNotFound)
	bad := e.registration(seat(other.items[0], 5))
	bad.Contact = service.ContactInput{}
	_, _, err = e.events.SaveMyRegistration(ctx, bad)
	assert.ErrorIs(t, err, service.ErrNotFound, "checked before anything else")
	e.putEvent(t, e.evID, lifecycle.Closed, nil)
	_, _, err = e.events.SaveMyRegistration(ctx, e.registration(seat(other.items[0], 1)))
	assert.ErrorIs(t, err, service.ErrNotFound, "even on a closed event")
	assert.Zero(t, e.registrationCount(t, e.evID))
	assert.Zero(t, e.registrationCount(t, other.evID))
	assert.Zero(t, other.seats(t, other.items[0].ID), "the other event's seats are untouched")
	assert.Equal(t, 0, other.eventRow(t, other.evID).Items[1].RegisteredQuantity)
}
