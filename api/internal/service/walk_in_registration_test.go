package service_test

import (
	"context"
	"errors"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"

	"github.com/hatsubosi/buygo/api/internal/domain/domainerr"
	"github.com/hatsubosi/buygo/api/internal/domain/event"
	"github.com/hatsubosi/buygo/api/internal/domain/lifecycle"
	"github.com/hatsubosi/buygo/api/internal/domain/payment"
	"github.com/hatsubosi/buygo/api/internal/service"
	"github.com/hatsubosi/buygo/api/internal/testutil/fixtures"
	"github.com/hatsubosi/buygo/api/internal/testutil/pgtest"
)

// Walk-in registrations (RG-21 to RG-23): a person at the venue with no
// account, added and changed by the people who run the event.

func walkInInput(name string, items ...service.RegistrationItemInput) service.WalkInInput {
	return service.WalkInInput{Name: name, Items: items}
}

func (e *regEnv) walkIn(t *testing.T, name string, items ...service.RegistrationItemInput) *service.RegistrationView {
	t.Helper()
	v, err := e.events.AddWalkInRegistration(e.orgCtx, e.evID, walkInInput(name, items...))
	require.NoError(t, err)
	return v
}

// allRows is every registration of the event with its items and payment
// records, to compare before and after a refused call.
func (e *regEnv) allRows(t *testing.T, eventID string) string {
	t.Helper()
	return rowsJSON(t, e.db, `SELECT COALESCE(jsonb_agg(jsonb_build_object('r', to_jsonb(r),
		'items', (SELECT jsonb_agg(to_jsonb(i) ORDER BY i.event_item_id) FROM registration_items i WHERE i.registration_id = r.id),
		'payments', (SELECT jsonb_agg(to_jsonb(p) ORDER BY p.id) FROM payments p WHERE p.registration_id = r.id)) ORDER BY r.id), '[]')::text
		FROM registrations r WHERE r.event_id = ?`, eventID)
}

func TestRule_RG21_AddWalkIn(t *testing.T) {
	t.Run("the row has a name, no user and no contact", func(t *testing.T) {
		e := newRegEnv(t, nil)
		in := walkInInput("  小安  ", seat(e.items[0], 1), seat(e.items[1], 2))
		in.Note = "坐前面"
		v, err := e.events.AddWalkInRegistration(e.orgCtx, e.evID, in)
		require.NoError(t, err)
		r := v.Registration
		assert.True(t, r.WalkIn())
		assert.Equal(t, "小安", r.WalkInName)
		assert.Empty(t, r.UserID)
		assert.Nil(t, r.User)
		assert.Empty(t, r.ContactPlatform)
		assert.Empty(t, r.ContactHandle)
		assert.Equal(t, "坐前面", r.Note)
		assert.Nil(t, r.NoticeAgreedAt, "no notice agreement, though the event has a notice")
		assert.NotEmpty(t, r.CheckinCode)
		assert.EqualValues(t, 1300, v.Subtotal)
		assert.EqualValues(t, 100, r.DiscountAmount, "RG-06")
		assert.Equal(t, map[string]int{e.items[0].ID: 1, e.items[1].ID: 2}, quantities(r))
		var nulls bool
		require.NoError(t, e.db.Raw(`SELECT user_id IS NULL AND contact_platform IS NULL AND contact_handle IS NULL
			FROM registrations WHERE id = ?`, r.ID).Scan(&nulls).Error)
		assert.True(t, nulls)

		// The same name is another person; no note is stored as NULL.
		again := e.walkIn(t, "小安", seat(e.items[1], 1))
		assert.NotEqual(t, r.ID, again.Registration.ID)
		assert.NotEqual(t, r.CheckinCode, again.Registration.CheckinCode)
		var noNote bool
		require.NoError(t, e.db.Raw(`SELECT note IS NULL FROM registrations WHERE id = ?`, again.Registration.ID).Scan(&noNote).Error)
		assert.True(t, noNote)
		assert.Equal(t, 2, e.registrationCount(t, e.evID))
		// A member's own registration stands beside it (RG-01).
		_, ctx := e.member(t)
		e.register(t, ctx, seat(e.items[0], 1))
		assert.Equal(t, 3, e.registrationCount(t, e.evID))
	})

	t.Run("who", func(t *testing.T) {
		e := newRegEnv(t, nil)
		e.manage(t)
		in := walkInInput("現場的人", seat(e.items[1], 1))
		for name, ctx := range map[string]context.Context{"creator": e.orgCtx, "manager": e.mgrCtx, "sysadmin": e.adminCtx} {
			_, err := e.events.AddWalkInRegistration(ctx, e.evID, in)
			assert.NoError(t, err, name)
		}
		before := e.allRows(t, e.evID)
		_, err := e.events.AddWalkInRegistration(context.Background(), e.evID, in)
		assert.ErrorIs(t, err, service.ErrUnauthorized)
		// The permission comes first, whatever else is wrong with the request.
		_, err = e.events.AddWalkInRegistration(e.strangerCtx, e.evID, walkInInput(""))
		assert.ErrorIs(t, err, service.ErrPermissionDenied)
		_, ctx := e.member(t)
		_, err = e.events.AddWalkInRegistration(ctx, e.evID, in)
		assert.ErrorIs(t, err, service.ErrPermissionDenied, "a member")
		e.putEvent(t, e.evID, lifecycle.Draft, nil)
		_, err = e.events.AddWalkInRegistration(e.strangerCtx, e.evID, in)
		assert.ErrorIs(t, err, service.ErrNotFound)
		_, err = e.events.AddWalkInRegistration(e.orgCtx, fixtures.ID("no-such-event"), in)
		assert.ErrorIs(t, err, service.ErrNotFound)
		assert.Equal(t, before, e.allRows(t, e.evID))
	})

	t.Run("any status but archived", func(t *testing.T) {
		e := newRegEnv(t, nil)
		past := gbStart.Add(-time.Hour)
		for _, c := range []struct {
			status   lifecycle.Status
			deadline *time.Time
		}{{lifecycle.Draft, nil}, {lifecycle.Open, nil}, {lifecycle.Open, &past}, {lifecycle.Closed, nil}} {
			e.putEvent(t, e.evID, c.status, c.deadline)
			e.walkIn(t, "a", seat(e.items[1], 1))
		}
		e.putEvent(t, e.evID, lifecycle.Archived, nil)
		before := e.allRows(t, e.evID)
		_, err := e.events.AddWalkInRegistration(e.orgCtx, e.evID, walkInInput("a", seat(e.items[1], 1)))
		assert.ErrorIs(t, err, service.ErrFailedPrecondition)
		_, err = e.events.AddWalkInRegistration(e.orgCtx, e.evID, walkInInput("", seat(&event.Item{ID: fixtures.ID("x")}, 1)))
		assert.ErrorIs(t, err, service.ErrFailedPrecondition, "before the items and the input")
		assert.Equal(t, before, e.allRows(t, e.evID))
	})

	t.Run("input, seats and totals", func(t *testing.T) {
		one := 1
		e := newRegEnv(t, func(in *service.EventInput) {
			in.Items = append(in.Items, service.EventItemInput{Name: "晚場", Price: 10, MaxParticipants: &one})
		})
		bad := map[string]service.WalkInInput{
			"no name":        walkInInput("", seat(e.items[1], 1)),
			"blank name":     walkInInput(" 　 ", seat(e.items[1], 1)),
			"name of 51":     walkInInput(strings.Repeat("字", 51), seat(e.items[1], 1)),
			"note of 501":    {Name: "a", Note: strings.Repeat("註", 501), Items: []service.RegistrationItemInput{seat(e.items[1], 1)}},
			"no items":       walkInInput("a"),
			"item twice":     walkInInput("a", seat(e.items[1], 1), seat(e.items[1], 2)),
			"no seat":        walkInInput("a", seat(e.items[1], 0)),
			"one seat item":  walkInInput("a", seat(e.items[0], 2)),
			"over RG-16":     walkInInput("a", seat(e.items[1], 100_001)),
			"over the total": walkInInput("a", seat(e.items[1], 100_000)),
		}
		e.setEvent(t, func(in *service.EventInput) { in.Items[1].Price = 1_000_000 })
		for name, in := range bad {
			_, err := e.events.AddWalkInRegistration(e.orgCtx, e.evID, in)
			assert.ErrorIs(t, err, service.ErrInvalidArgument, name)
		}
		assert.Zero(t, e.registrationCount(t, e.evID))
		_, err := e.events.AddWalkInRegistration(e.orgCtx, e.evID, service.WalkInInput{Name: strings.Repeat("字", 50),
			Note: strings.Repeat("註", 500), Items: []service.RegistrationItemInput{seat(e.items[2], 1)}})
		require.NoError(t, err, "the limits themselves")
		_, err = e.events.AddWalkInRegistration(e.orgCtx, e.evID, walkInInput("b", seat(e.items[2], 1)))
		requireReason(t, err, domainerr.ErrResourceExhausted, domainerr.ReasonQuantityExceeded)
		assert.Equal(t, 1, e.registrationCount(t, e.evID), "a refused add leaves no row")
	})
}

func TestRule_RG03_ItemCapIsHardUnderConcurrency_WalkIns(t *testing.T) {
	pgtest.FailOnDeadlock(t, pgtest.New(t))
	three := 3
	e := newRegEnv(t, func(in *service.EventInput) { in.Items[1].MaxParticipants = &three })
	item := e.items[1]
	ctxs := make([]context.Context, 5)
	for i := range ctxs {
		_, ctxs[i] = e.member(t)
	}
	errs := make([]error, 10)
	start := make(chan struct{})
	var wg sync.WaitGroup
	for i := range errs {
		wg.Add(1)
		go func() {
			defer wg.Done()
			<-start
			if i < 5 {
				_, _, errs[i] = e.events.SaveMyRegistration(ctxs[i], e.registration(seat(item, 1)))
			} else {
				_, errs[i] = e.events.AddWalkInRegistration(e.orgCtx, e.evID, walkInInput("w", seat(item, 1)))
			}
		}()
	}
	close(start)
	wg.Wait()
	ok := 0
	for _, err := range errs {
		if err == nil {
			ok++
			continue
		}
		requireReason(t, err, domainerr.ErrResourceExhausted, domainerr.ReasonQuantityExceeded)
	}
	assert.Equal(t, 3, ok)
	assert.Equal(t, 3, e.seats(t, item.ID))
	assert.Equal(t, 3, e.registrationCount(t, e.evID))
}

func TestRule_RG22_UpdateAndRemoveWalkIn(t *testing.T) {
	t.Run("name, items and note; prices kept, discount recomputed", func(t *testing.T) {
		e := newRegEnv(t, nil)
		e.manage(t)
		r := e.walkIn(t, "阿明", seat(e.items[0], 1)).Registration
		assert.Zero(t, r.DiscountAmount)
		e.setEvent(t, func(in *service.EventInput) { in.Items[0].Price = 999 })
		e.clk.Advance(time.Minute)
		in := walkInInput(" 阿明明 ", seat(e.items[0], 1), seat(e.items[1], 2))
		in.Note = "素食"
		v, err := e.events.UpdateWalkInRegistration(e.mgrCtx, r.ID, in)
		require.NoError(t, err)
		got := v.Registration
		assert.Equal(t, r.ID, got.ID)
		assert.Equal(t, "阿明明", got.WalkInName)
		assert.Equal(t, "素食", got.Note)
		assert.Equal(t, r.CheckinCode, got.CheckinCode)
		assert.EqualValues(t, 1300, v.Subtotal, "the kept item keeps its price (RG-07)")
		assert.EqualValues(t, 100, got.DiscountAmount)
		assert.True(t, got.UpdatedAt.After(r.UpdatedAt))

		// Only the name: the discount is still today's (RG-06).
		e.setEvent(t, func(in *service.EventInput) { in.Discounts[0].DiscountAmount = 250 })
		v, err = e.events.UpdateWalkInRegistration(e.orgCtx, r.ID, walkInInput("明", seat(e.items[0], 1), seat(e.items[1], 2)))
		require.NoError(t, err)
		assert.EqualValues(t, 250, v.Registration.DiscountAmount)
		assert.Empty(t, v.Registration.Note, "the note is replaced whole")
		assert.Equal(t, 1, e.registrationCount(t, e.evID))
	})

	t.Run("refusals change nothing", func(t *testing.T) {
		e := newRegEnv(t, nil)
		other := newRegEnvIn(t, e.evEnv)
		u, ctx := e.member(t)
		member := e.register(t, ctx, seat(e.items[0], 1)).Registration
		r := e.walkIn(t, "w", seat(e.items[0], 1), seat(e.items[1], 3)).Registration
		e.setAttended(t, r.ID, e.items[1].ID, 2)
		before := e.allRows(t, e.evID)
		ok := walkInInput("改名", seat(e.items[0], 1), seat(e.items[1], 3))

		_, err := e.events.UpdateWalkInRegistration(context.Background(), r.ID, ok)
		assert.ErrorIs(t, err, service.ErrUnauthorized)
		_, err = e.events.UpdateWalkInRegistration(e.strangerCtx, r.ID, walkInInput(""))
		assert.ErrorIs(t, err, service.ErrPermissionDenied)
		_, err = e.events.UpdateWalkInRegistration(e.orgCtx, fixtures.ID("no-such-registration"), ok)
		assert.ErrorIs(t, err, service.ErrNotFound)
		// A member's registration is not a walk-in, whatever else is wrong.
		_, err = e.events.UpdateWalkInRegistration(e.orgCtx, member.ID, ok)
		assert.ErrorIs(t, err, service.ErrFailedPrecondition)
		_, err = e.events.UpdateWalkInRegistration(e.orgCtx, member.ID, walkInInput("", seat(other.items[0], 1)))
		assert.ErrorIs(t, err, service.ErrFailedPrecondition)
		assert.Equal(t, u.ID, member.UserID)
		_, err = e.events.UpdateWalkInRegistration(e.orgCtx, r.ID, walkInInput("", seat(other.items[0], 1)))
		assert.ErrorIs(t, err, service.ErrNotFound, "a foreign item before the input")
		_, err = e.events.UpdateWalkInRegistration(e.orgCtx, r.ID, walkInInput("", seat(e.items[1], 3)))
		assert.ErrorIs(t, err, service.ErrInvalidArgument)
		_, err = e.events.UpdateWalkInRegistration(e.orgCtx, r.ID, walkInInput("w"))
		assert.ErrorIs(t, err, service.ErrInvalidArgument, "no items: the way to remove is RemoveRegistration")
		_, err = e.events.UpdateWalkInRegistration(e.orgCtx, r.ID, walkInInput("w", seat(e.items[0], 1), seat(e.items[1], 1)))
		requireReason(t, err, domainerr.ErrFailedPrecondition, domainerr.ReasonBelowAttended)
		_, err = e.events.UpdateWalkInRegistration(e.orgCtx, r.ID, walkInInput("w", seat(e.items[0], 1)))
		requireReason(t, err, domainerr.ErrFailedPrecondition, domainerr.ReasonBelowAttended)
		requireReason(t, e.events.RemoveRegistration(e.orgCtx, r.ID), domainerr.ErrFailedPrecondition, domainerr.ReasonBelowAttended)
		assert.Equal(t, before, e.allRows(t, e.evID))

		e.putEvent(t, e.evID, lifecycle.Archived, nil)
		_, err = e.events.UpdateWalkInRegistration(e.orgCtx, r.ID, ok)
		assert.ErrorIs(t, err, service.ErrFailedPrecondition, "archived (RG-20)")
		_, err = e.events.UpdateWalkInRegistration(e.orgCtx, r.ID, walkInInput("", seat(other.items[0], 1)))
		assert.ErrorIs(t, err, service.ErrFailedPrecondition, "archived before the items and the input")
		assert.ErrorIs(t, e.events.RemoveRegistration(e.orgCtx, r.ID), service.ErrFailedPrecondition)
		assert.Equal(t, before, e.allRows(t, e.evID))
	})

	t.Run("remove", func(t *testing.T) {
		e := newRegEnv(t, nil)
		r := e.walkIn(t, "w", seat(e.items[0], 1)).Registration
		v, err := e.events.AddRegistrationPayment(e.orgCtx, r.ID, e.regCash(300))
		require.NoError(t, err)
		require.Len(t, v.Registration.Payments, 1)
		requireReason(t, e.events.RemoveRegistration(e.orgCtx, r.ID), domainerr.ErrFailedPrecondition, domainerr.ReasonHasConfirmedPayment)
		_, err = e.events.AddRegistrationPayment(e.orgCtx, r.ID, e.regCash(-300))
		require.NoError(t, err)
		require.NoError(t, e.events.RemoveRegistration(e.orgCtx, r.ID))
		assert.Zero(t, e.registrationCount(t, e.evID))
		assert.Zero(t, e.seats(t, e.items[0].ID))
		assert.ErrorIs(t, e.events.RemoveRegistration(e.orgCtx, r.ID), service.ErrNotFound)
		_, err = e.events.UpdateWalkInRegistration(e.orgCtx, r.ID, walkInInput("w", seat(e.items[0], 1)))
		assert.ErrorIs(t, err, service.ErrNotFound)
	})
}

func TestRule_RG22_UpdateVersusRemove(t *testing.T) {
	pgtest.FailOnDeadlock(t, pgtest.New(t))
	e := newRegEnv(t, nil)
	for range 20 {
		r := e.walkIn(t, "w", seat(e.items[1], 1)).Registration
		var updateErr, removeErr error
		start := make(chan struct{})
		var wg sync.WaitGroup
		wg.Add(2)
		go func() {
			defer wg.Done()
			<-start
			// Another item too: what the removal has locked changes under it.
			_, updateErr = e.events.UpdateWalkInRegistration(e.orgCtx, r.ID, walkInInput("x", seat(e.items[0], 1), seat(e.items[1], 1)))
		}()
		go func() {
			defer wg.Done()
			<-start
			removeErr = e.events.RemoveRegistration(e.orgCtx, r.ID)
		}()
		close(start)
		wg.Wait()
		require.NoError(t, removeErr)
		if updateErr != nil {
			require.ErrorIs(t, updateErr, service.ErrNotFound)
		}
		require.Zero(t, e.registrationCount(t, e.evID), "an update never brings a removed walk-in back")
	}
}

// RG-23: nobody owns a walk-in. Every RPC that takes a registration or
// payment ID answers as it does for another member's, code and message.
func TestRule_RG23_WalkInAnswersLikeAnotherMembers(t *testing.T) {
	e := newRegEnv(t, nil)
	e.manage(t)
	_, memberCtx := e.member(t)

	type target struct{ regID, payID string }
	// pair is another member's registration and a walk-in, alike: one seat
	// and one pending payment of 300 each.
	pair := func(t *testing.T) (member, walkIn target) {
		t.Helper()
		row := func(userID string) target {
			t.Helper()
			id := uuid.NewString()
			code := strings.ReplaceAll(id, "-", "")
			if userID == "" {
				require.NoError(t, e.db.Exec(`INSERT INTO registrations (id, event_id, walk_in_name, checkin_code) VALUES (?, ?, 'w', ?)`,
					id, e.evID, code).Error)
			} else {
				require.NoError(t, e.db.Exec(`INSERT INTO registrations (id, event_id, user_id, contact_platform, contact_handle, checkin_code)
					VALUES (?, ?, ?, 'line', '@o', ?)`, id, e.evID, userID, code).Error)
			}
			fixtures.RegistrationItem(t, e.db, id, e.items[1].ID, 1, 500)
			by := userID
			if by == "" {
				by = e.org.ID
			}
			return target{regID: id, payID: fixtures.RegistrationPayment(t, e.db, "pay-"+id, id, fixtures.PaymentRow{
				Status: "pending", Method: "cash", Amount: 300, PaidAt: gbStart, RecordedBy: by})}
		}
		owner, _ := e.member(t)
		return row(owner.ID), row("")
	}
	type answer struct {
		kind         error
		text, reason string
	}
	answerOf := func(err error) answer {
		if err == nil {
			return answer{}
		}
		a := answer{text: err.Error()}
		for _, k := range []error{service.ErrUnauthorized, service.ErrNotFound, service.ErrPermissionDenied,
			service.ErrFailedPrecondition, service.ErrInvalidArgument, service.ErrAborted, service.ErrResourceExhausted} {
			if errors.Is(err, k) {
				a.kind = k
			}
		}
		a.reason, _ = domainerr.ReasonOf(err)
		return a
	}
	calls := map[string]func(ctx context.Context, x target) error{
		"CancelRegistration": func(ctx context.Context, x target) error { return e.events.CancelRegistration(ctx, x.regID) },
		"AddMyRegistrationPayment": func(ctx context.Context, x target) error {
			_, err := e.events.AddMyRegistrationPayment(ctx, x.regID, e.regCash(5))
			return err
		},
		"UpdateMyRegistrationPayment": func(ctx context.Context, x target) error {
			_, err := e.events.UpdateMyRegistrationPayment(ctx, x.payID, e.regCash(5))
			return err
		},
		"DeleteMyRegistrationPayment": func(ctx context.Context, x target) error {
			_, err := e.events.DeleteMyRegistrationPayment(ctx, x.payID)
			return err
		},
		"AddRegistrationPayment": func(ctx context.Context, x target) error {
			_, err := e.events.AddRegistrationPayment(ctx, x.regID, e.regCash(5))
			return err
		},
		"ConfirmRegistrationPayment": func(ctx context.Context, x target) error {
			_, err := e.events.ConfirmRegistrationPayment(ctx, x.payID, 300)
			return err
		},
		"RejectRegistrationPayment": func(ctx context.Context, x target) error {
			_, err := e.events.RejectRegistrationPayment(ctx, x.payID, "no")
			return err
		},
		"RemoveRegistration": func(ctx context.Context, x target) error { return e.events.RemoveRegistration(ctx, x.regID) },
		"SetAttendance": func(ctx context.Context, x target) error {
			_, err := e.events.SetAttendance(ctx, x.regID, []service.AttendanceInput{attend(e.items[1].ID, 1, 0)})
			return err
		},
		// For those who run the event the two differ by design (RG-22).
		"UpdateWalkInRegistration": func(ctx context.Context, x target) error {
			_, err := e.events.UpdateWalkInRegistration(ctx, x.regID, walkInInput("y", seat(e.items[1], 1)))
			return err
		},
	}
	for _, status := range []lifecycle.Status{lifecycle.Open, lifecycle.Closed, lifecycle.Draft, lifecycle.Archived} {
		e.putEvent(t, e.evID, status, nil)
		for who, ctx := range map[string]context.Context{
			"manager": e.mgrCtx, "sysadmin": e.adminCtx,
			"stranger": e.strangerCtx, "another registrant": memberCtx, "signed out": context.Background(),
		} {
			runs := who == "manager" || who == "sysadmin"
			for name, call := range calls {
				msg := name + " by " + who + " while " + status.Text()
				member, walkIn := pair(t)
				if name == "UpdateWalkInRegistration" && runs {
					// The one difference for those who run the event (RG-22).
					before := e.allRows(t, e.evID)
					onMember := answerOf(call(ctx, member))
					assert.Equal(t, before, e.allRows(t, e.evID), msg+": the member's row")
					onWalkIn := answerOf(call(ctx, walkIn))
					if status == lifecycle.Archived {
						assert.Equal(t, service.ErrFailedPrecondition, onWalkIn.kind, msg)
						assert.Equal(t, onWalkIn, onMember, msg+": archived comes first")
					} else {
						assert.Equal(t, answer{}, onWalkIn, msg)
						assert.Equal(t, service.ErrFailedPrecondition, onMember.kind, msg)
					}
					continue
				}
				if name == "UpdateWalkInRegistration" {
					// The same call on the two rows.
					assert.Equal(t, answerOf(call(ctx, member)), answerOf(call(ctx, walkIn)), msg+": same call")
					member, walkIn = pair(t)
				}
				// What a non-manager gets for another member's Update is what
				// RemoveRegistration gives them (RG-22).
				want := calls[name]
				if name == "UpdateWalkInRegistration" {
					want = calls["RemoveRegistration"]
				}
				expected := answerOf(want(ctx, member))
				before := e.allRows(t, e.evID)
				got := answerOf(call(ctx, walkIn))
				assert.Equal(t, expected, got, msg)
				if !runs {
					assert.NotNil(t, got.kind, msg+": refused")
					assert.Equal(t, before, e.allRows(t, e.evID), msg+": nothing changed")
				}
				if who == "sysadmin" {
					_, other := pair(t)
					assert.Equal(t, answerOf(call(e.mgrCtx, other)), got, msg+": as a manager")
				}
			}
		}
	}

	// A missing ID and another member's are one answer wherever another
	// member's is NotFound, and every call has such a case.
	notFound := map[string]bool{}
	for _, status := range []lifecycle.Status{lifecycle.Open, lifecycle.Draft} {
		e.putEvent(t, e.evID, status, nil)
		for who, ctx := range map[string]context.Context{"stranger": e.strangerCtx, "another registrant": memberCtx} {
			for name, call := range calls {
				member, _ := pair(t)
				got := answerOf(call(ctx, member))
				if got.kind != service.ErrNotFound {
					continue
				}
				notFound[name] = true
				missing := target{regID: uuid.NewString(), payID: uuid.NewString()}
				assert.Equal(t, got, answerOf(call(ctx, missing)), name+" by "+who+" while "+status.Text()+": missing ID")
			}
		}
	}
	assert.Len(t, notFound, len(calls))

	// A walk-in's check-in code, read from the table, answers like a code
	// nobody has to everyone who does not run the event (QR-02).
	for _, status := range []lifecycle.Status{lifecycle.Open, lifecycle.Closed, lifecycle.Draft, lifecycle.Archived} {
		e.putEvent(t, e.evID, status, nil)
		_, walkIn := pair(t)
		var code string
		require.NoError(t, e.db.Raw(`SELECT checkin_code FROM registrations WHERE id = ?`, walkIn.regID).Scan(&code).Error)
		for who, ctx := range map[string]context.Context{
			"stranger": e.strangerCtx, "another registrant": memberCtx, "signed out": context.Background(),
		} {
			msg := "code lookup by " + who + " while " + status.Text()
			_, unknown := e.events.GetRegistrationByCheckinCode(ctx, "no-such-code-no-such-code")
			require.Error(t, unknown, msg)
			v, err := e.events.GetRegistrationByCheckinCode(ctx, code)
			assert.Nil(t, v, msg)
			assert.Equal(t, answerOf(unknown), answerOf(err), msg)
		}
		v, err := e.events.GetRegistrationByCheckinCode(e.mgrCtx, code)
		require.NoError(t, err)
		assert.Equal(t, walkIn.regID, v.Registration.ID)
	}

	// The "My..." reads never hand out a walk-in: it is nobody's.
	e.putEvent(t, e.evID, lifecycle.Open, nil)
	_, ctx := e.member(t)
	mine, total, err := e.events.GetMyRegistrations(ctx, 50, 0)
	require.NoError(t, err)
	assert.Zero(t, total)
	assert.Empty(t, mine)
	one, err := e.events.GetMyEventRegistration(ctx, e.evID)
	require.NoError(t, err)
	assert.Nil(t, one)
	walkIns := rowsJSON(t, e.db, `SELECT jsonb_agg(to_jsonb(r) ORDER BY r.id)::text FROM registrations r WHERE r.event_id = ? AND r.user_id IS NULL`, e.evID)
	v, _, err := e.events.SaveMyRegistration(ctx, e.registration(seat(e.items[1], 1)))
	require.NoError(t, err)
	assert.False(t, v.Registration.WalkIn())
	_, _, err = e.events.SaveMyRegistration(ctx, e.registration())
	require.NoError(t, err)
	assert.Equal(t, walkIns, rowsJSON(t, e.db, `SELECT jsonb_agg(to_jsonb(r) ORDER BY r.id)::text FROM registrations r WHERE r.event_id = ? AND r.user_id IS NULL`, e.evID))
}

func TestRule_AZ01_ForeignIdsRejected_WalkIn(t *testing.T) {
	e := newRegEnv(t, nil)
	e.manage(t)
	f := e.foreignEvent(t)
	creator := fixtures.AuthContext(e.eventRow(t, f.evID).Creator)
	theirs, err := e.events.AddWalkInRegistration(creator, f.evID, walkInInput("他們的", seat(f.items[0], 1)))
	require.NoError(t, err)
	mine := e.walkIn(t, "我的", seat(e.items[0], 1)).Registration
	in := walkInInput("改", seat(f.items[1], 1))

	for _, phase := range []struct {
		status lifecycle.Status
		want   error
	}{{lifecycle.Draft, service.ErrNotFound}, {lifecycle.Open, service.ErrPermissionDenied}} {
		e.putEvent(t, f.evID, phase.status, nil)
		a, b := e.allRows(t, e.evID), e.allRows(t, f.evID)
		for who, ctx := range map[string]context.Context{"creator of A": e.orgCtx, "manager of A": e.mgrCtx} {
			msg := who + " while B is " + phase.status.Text()
			_, err := e.events.AddWalkInRegistration(ctx, f.evID, in)
			assert.ErrorIs(t, err, phase.want, msg)
			_, err = e.events.UpdateWalkInRegistration(ctx, theirs.Registration.ID, in)
			assert.ErrorIs(t, err, phase.want, msg)
			assert.ErrorIs(t, e.events.RemoveRegistration(ctx, theirs.Registration.ID), phase.want, msg)
			_, err = e.events.SetAttendance(ctx, theirs.Registration.ID, []service.AttendanceInput{attend(f.items[0].ID, 1, 0)})
			assert.ErrorIs(t, err, phase.want, msg)
			// B's items on A's walk-ins, also listed after one of A's own.
			_, err = e.events.AddWalkInRegistration(ctx, e.evID, walkInInput("a", seat(e.items[0], 1), seat(f.items[1], 1)))
			assert.ErrorIs(t, err, service.ErrNotFound, msg)
			_, err = e.events.AddWalkInRegistration(ctx, e.evID, walkInInput("a", seat(f.items[1], 1)))
			assert.ErrorIs(t, err, service.ErrNotFound, msg)
			_, err = e.events.UpdateWalkInRegistration(ctx, mine.ID, walkInInput("a", seat(e.items[0], 1), seat(f.items[1], 1)))
			assert.ErrorIs(t, err, service.ErrNotFound, msg)
		}
		assert.Equal(t, a, e.allRows(t, e.evID))
		assert.Equal(t, b, e.allRows(t, f.evID))
	}
}

func TestRule_PY14_ManagerPaymentWrites_WalkIn(t *testing.T) {
	e := newRegEnv(t, nil)
	r := e.walkIn(t, "付現的人", seat(e.items[0], 1)).Registration
	require.NoError(t, e.db.Exec(`UPDATE events SET `+fixtures.StatusTo+` WHERE id = ?`, "archived", e.evID).Error)
	v, err := e.events.AddRegistrationPayment(e.orgCtx, r.ID, e.regCash(100))
	require.NoError(t, err)
	assert.True(t, v.Registration.WalkIn())
	assert.Equal(t, "付現的人", v.Registration.WalkInName)
	require.Len(t, v.Registration.Payments, 1)
	p := v.Registration.Payments[0]
	v, err = e.events.RejectRegistrationPayment(e.orgCtx, p.ID, "沒收到")
	require.NoError(t, err)
	assert.Equal(t, payment.RecordRejected, v.Registration.Payments[0].Status)
	v, err = e.events.ConfirmRegistrationPayment(e.orgCtx, p.ID, 100)
	require.NoError(t, err)
	assert.Equal(t, payment.RecordConfirmed, v.Registration.Payments[0].Status)
	assert.EqualValues(t, 100, v.Summary.Confirmed)
	assert.True(t, v.Registration.WalkIn())
}

func TestRule_AT01_AttendanceOnWalkIn(t *testing.T) {
	e := newRegEnv(t, nil)
	r := e.walkIn(t, "w", seat(e.items[1], 2)).Registration
	v, err := e.events.SetAttendance(e.orgCtx, r.ID, []service.AttendanceInput{attend(e.items[1].ID, 2, 0)})
	require.NoError(t, err)
	assert.Equal(t, r.ID, v.Registration.ID)
	assert.True(t, v.Registration.WalkIn())
	assert.Equal(t, 2, v.Registration.Item(e.items[1].ID).AttendedQuantity)
	require.NotNil(t, v.Registration.Item(e.items[1].ID).AttendedBy)
}

func TestRule_PY16_SearchMatchesWalkInName(t *testing.T) {
	e := newRegEnv(t, nil)
	_, ctx := e.member(t)
	member := e.register(t, ctx, seat(e.items[1], 1)).Registration
	w := e.walkIn(t, "Kevin Lin", seat(e.items[1], 2)).Registration
	got := e.list(t, e.orgCtx, service.ListRegistrationsInput{EventID: e.evID, Query: " kevin "})
	assert.Equal(t, []string{w.ID}, ids(got.Registrations))
	assert.Equal(t, 2, got.TotalCount, "walk-ins are counted")
	assert.Equal(t, 2, got.Attendance[1].RegistrationCount)
	assert.Equal(t, 3, got.Attendance[1].RegisteredQuantity)
	all := e.list(t, e.orgCtx, service.ListRegistrationsInput{EventID: e.evID})
	assert.ElementsMatch(t, []string{member.ID, w.ID}, ids(all.Registrations))
	assert.Equal(t, 3, e.eventRow(t, e.evID).Items[1].RegisteredQuantity)
}

func TestRule_EV04_WalkInNameCleared(t *testing.T) {
	const rows = `SELECT jsonb_agg(to_jsonb(r) ORDER BY r.id)::text FROM registrations r WHERE r.event_id = ? AND r.user_id IS NOT NULL`
	e := newRegEnv(t, nil)
	_, ctx := e.member(t)
	in := e.registration(seat(e.items[0], 1))
	in.Contact.Note = "成員的備註"
	_, _, err := e.events.SaveMyRegistration(ctx, in)
	require.NoError(t, err)
	members := rowsJSON(t, e.db, rows, e.evID)
	walkIn := walkInInput("王小明", seat(e.items[0], 1))
	walkIn.Note = "電話 0912"
	v, err := e.events.AddWalkInRegistration(e.orgCtx, e.evID, walkIn)
	require.NoError(t, err)
	id := v.Registration.ID
	plain := e.walkIn(t, "無備註", seat(e.items[1], 1)).Registration.ID
	row := func(id string) (name string, note *string, updated time.Time) {
		t.Helper()
		require.NoError(t, e.db.Raw(`SELECT walk_in_name, note, updated_at FROM registrations WHERE id = ?`, id).Row().Scan(&name, &note, &updated))
		return
	}
	_, _, updated := row(id)
	// Two other events with a walk-in each: one stays open, one is archived too late.
	noted := func() *regEnv {
		t.Helper()
		other := newRegEnvIn(t, e.evEnv)
		in := walkInInput("別場的人", seat(other.items[0], 1))
		in.Note = "別場的備註"
		_, err := e.events.AddWalkInRegistration(e.orgCtx, other.evID, in)
		require.NoError(t, err)
		return other
	}
	open, late := noted(), noted()
	openRows := e.allRows(t, open.evID)
	// lockedForClearing counts the events one run selected, seen as row locks.
	locks := 0
	require.NoError(t, e.db.Callback().Row().Register("test:event_locks", func(db *gorm.DB) {
		if strings.Contains(db.Statement.SQL.String(), "FROM events WHERE id =") {
			locks++
		}
	}))
	to := func(st lifecycle.Status) {
		t.Helper()
		_, err := e.events.UpdateEventStatus(e.orgCtx, e.evID, st, nil, false)
		require.NoError(t, err)
	}
	clear := func() int64 {
		t.Helper()
		n, err := e.svc.ClearArchivedPersonalData(context.Background(), e.clk.Now())
		require.NoError(t, err)
		return n
	}

	to(lifecycle.Archived)
	e.clk.Advance(keepFor - time.Second)
	assert.Zero(t, clear(), "one second short")
	to(lifecycle.Closed)
	e.clk.Advance(keepFor)
	assert.Zero(t, clear(), "restored")
	to(lifecycle.Archived)
	e.clk.Advance(keepFor)
	_, err = e.events.UpdateEventStatus(e.orgCtx, late.evID, lifecycle.Archived, nil, false)
	require.NoError(t, err)
	lateRows := e.allRows(t, late.evID)
	locks = 0
	assert.EqualValues(t, 1, clear(), "selected with no payment at all")
	assert.Equal(t, 1, locks)
	assert.Equal(t, openRows, e.allRows(t, open.evID), "an open event is left alone")
	assert.Equal(t, lateRows, e.allRows(t, late.evID), "archived less than 90 days ago")
	for _, w := range []string{id, plain} {
		name, note, _ := row(w)
		assert.Empty(t, name)
		assert.Nil(t, note)
	}
	_, _, after := row(id)
	assert.True(t, updated.Equal(after), "updated_at stays")
	assert.Equal(t, members, rowsJSON(t, e.db, rows, e.evID), "a member's row is left alone")
	locks = 0
	assert.Zero(t, clear(), "a second run writes nothing")
	assert.Zero(t, locks, "nor selects the event again: names are gone, a member's note does not count")
	got := e.list(t, e.orgCtx, service.ListRegistrationsInput{EventID: e.evID})
	walkIns := 0
	for _, r := range got.Registrations {
		if r.Registration.WalkIn() {
			walkIns++
		}
	}
	assert.Equal(t, 2, walkIns, "still walk-ins")

	// A note alone is enough to be selected (a name cleared by hand).
	require.NoError(t, e.db.Exec(`UPDATE registrations SET note = 'x' WHERE id = ?`, id).Error)
	assert.EqualValues(t, 1, clear())
	_, note, _ := row(id)
	assert.Nil(t, note)
}
