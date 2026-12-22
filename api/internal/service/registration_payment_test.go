package service_test

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/hatsubosi/buygo/api/internal/domain/domainerr"
	"github.com/hatsubosi/buygo/api/internal/domain/lifecycle"
	"github.com/hatsubosi/buygo/api/internal/domain/payment"
	"github.com/hatsubosi/buygo/api/internal/service"
	"github.com/hatsubosi/buygo/api/internal/testutil/fixtures"
)

// regCash is a valid member payment of amount, paid an hour before the
// env's clock.
func (e *regEnv) regCash(amount int64) service.PaymentInput {
	at := e.clk.Now().Add(-time.Hour)
	return service.PaymentInput{Method: payment.MethodCash, Amount: amount, PaidAt: &at}
}

func (e *regEnv) regTransfer(last5 string, amount int64) service.PaymentInput {
	in := e.regCash(amount)
	in.Method, in.AccountLast5 = payment.MethodTransfer, last5
	return in
}

// registered gives a new member a registration for one 上午場 seat (300).
func (e *regEnv) registered(t *testing.T) (context.Context, *service.RegistrationView) {
	t.Helper()
	_, ctx := e.member(t)
	return ctx, e.register(t, ctx, seat(e.items[0], 1))
}

func (e *regEnv) pay(t *testing.T, ctx context.Context, regID string, in service.PaymentInput) *service.RegistrationView {
	t.Helper()
	v, err := e.events.AddMyRegistrationPayment(ctx, regID, in)
	require.NoError(t, err)
	e.clk.Advance(time.Minute)
	return v
}

func (e *regEnv) paymentStatus(t *testing.T, id string) string {
	t.Helper()
	var st string
	require.NoError(t, e.db.Raw(`SELECT status FROM payments WHERE id = ?`, id).Scan(&st).Error)
	return st
}

// RG-11: a registration's payable is its items less the discount, and its
// payment records follow the group-buy rules PY-03 to PY-10, run here once
// each on registrations.
func TestRule_RG11_PayableAndSharedPaymentRules(t *testing.T) {
	e := newRegEnv(t, nil)
	e.manage(t)

	cases := []struct {
		name string
		run  func(t *testing.T)
	}{
		{"PY03 several records, a member's start pending", func(t *testing.T) {
			ctx, r := e.registered(t)
			e.pay(t, ctx, r.Registration.ID, e.regCash(100))
			v := e.pay(t, ctx, r.Registration.ID, e.regTransfer("01234", 50))
			require.Len(t, v.Registration.Payments, 2)
			for _, p := range v.Registration.Payments {
				assert.Equal(t, payment.RecordPending, p.Status)
				assert.Equal(t, v.Registration.UserID, p.RecordedBy)
				assert.Equal(t, r.Registration.ID, p.RegistrationID)
			}
			assert.Equal(t, "01234", v.Registration.Payments[1].AccountLast5)
			assert.Equal(t, payment.Summary{Payable: 300, Pending: 150, Difference: 300, Status: payment.StatusUnpaid}, v.Summary)
		}},
		{"PY04 only one's own pending records", func(t *testing.T) {
			ctx, r := e.registered(t)
			id := e.pay(t, ctx, r.Registration.ID, e.regCash(100)).Registration.Payments[0].ID
			v, err := e.events.UpdateMyRegistrationPayment(ctx, id, e.regTransfer("98765", 120))
			require.NoError(t, err)
			p := v.Registration.Payments[0]
			assert.Equal(t, id, p.ID)
			assert.Equal(t, int64(120), p.Amount)
			assert.Equal(t, "98765", p.AccountLast5)

			_, other := e.member(t)
			_, err = e.events.UpdateMyRegistrationPayment(other, id, e.regCash(1))
			assert.ErrorIs(t, err, service.ErrNotFound)
			_, err = e.events.DeleteMyRegistrationPayment(other, id)
			assert.ErrorIs(t, err, service.ErrNotFound)
			_, err = e.events.AddMyRegistrationPayment(other, r.Registration.ID, e.regCash(1))
			assert.ErrorIs(t, err, service.ErrNotFound, "someone else's registration")

			for _, st := range []string{"confirmed", "rejected"} {
				require.NoError(t, e.db.Exec(`UPDATE payments SET status = ? WHERE id = ?`, st, id).Error)
				_, err = e.events.UpdateMyRegistrationPayment(ctx, id, e.regCash(5))
				assert.ErrorIs(t, err, service.ErrFailedPrecondition, "update %s", st)
				_, err = e.events.DeleteMyRegistrationPayment(ctx, id)
				assert.ErrorIs(t, err, service.ErrFailedPrecondition, "delete %s", st)
			}
			require.NoError(t, e.db.Exec(`UPDATE payments SET status = 'pending' WHERE id = ?`, id).Error)
			v, err = e.events.DeleteMyRegistrationPayment(ctx, id)
			require.NoError(t, err)
			assert.Empty(t, v.Registration.Payments)
			_, err = e.events.DeleteMyRegistrationPayment(ctx, id)
			assert.ErrorIs(t, err, service.ErrNotFound, "already gone")
		}},
		{"PY05 validation and at most 10 pending", func(t *testing.T) {
			ctx, r := e.registered(t)
			id := r.Registration.ID
			future := e.clk.Now().Add(time.Second)
			for name, in := range map[string]service.PaymentInput{
				"no method":   {Amount: 10, PaidAt: e.regCash(1).PaidAt},
				"zero":        e.regCash(0),
				"negative":    e.regCash(-5),
				"no paid_at":  {Method: payment.MethodCash, Amount: 10},
				"future":      {Method: payment.MethodCash, Amount: 10, PaidAt: &future},
				"bad last5":   e.regTransfer("12a45", 10),
				"short last5": e.regTransfer("1234", 10),
			} {
				_, err := e.events.AddMyRegistrationPayment(ctx, id, in)
				assert.ErrorIs(t, err, service.ErrInvalidArgument, name)
			}
			in := e.regCash(10)
			in.AccountLast5 = "12345"
			v := e.pay(t, ctx, id, in)
			assert.Empty(t, v.Registration.Payments[0].AccountLast5, "cash keeps no digits")
			for range 9 {
				v = e.pay(t, ctx, id, e.regCash(1))
			}
			_, err := e.events.AddMyRegistrationPayment(ctx, id, e.regCash(1))
			assert.ErrorIs(t, err, service.ErrFailedPrecondition, "an 11th pending one")
			_, err = e.events.RejectRegistrationPayment(e.orgCtx, v.Registration.Payments[0].ID, "")
			require.NoError(t, err)
			e.pay(t, ctx, id, e.regCash(1))

			// A method the event does not take.
			e.setEvent(t, func(in *service.EventInput) {
				in.Settings.Payment = &service.PaymentSettingsInput{CashEnabled: true}
			})
			_, err = e.events.AddMyRegistrationPayment(ctx, id, e.regTransfer("12345", 1))
			assert.ErrorIs(t, err, service.ErrInvalidArgument, "transfer not offered")
			e.setEvent(t, func(in *service.EventInput) {
				in.Settings.Payment = &service.PaymentSettingsInput{CashEnabled: true, TransferEnabled: true, TransferInstructions: "郵局"}
			})
		}},
		{"PY06 status from confirmed total and payable", func(t *testing.T) {
			ctx, r := e.registered(t)
			id := r.Registration.ID
			want := []payment.Status{payment.StatusPartial, payment.StatusPaid, payment.StatusOverpaid}
			for i, amount := range []int64{100, 200, 1} {
				p := e.pay(t, ctx, id, e.regCash(amount)).Registration.Payments[i]
				v, err := e.events.ConfirmRegistrationPayment(e.orgCtx, p.ID, amount)
				require.NoError(t, err)
				assert.Equal(t, want[i], v.Summary.Status, "after %d", amount)
			}
		}},
		{"PY07 confirm and reject per record", func(t *testing.T) {
			ctx, r := e.registered(t)
			v := e.pay(t, ctx, r.Registration.ID, e.regCash(100))
			v = e.pay(t, ctx, r.Registration.ID, e.regCash(50))
			p1, p2 := v.Registration.Payments[0], v.Registration.Payments[1]

			v, err := e.events.ConfirmRegistrationPayment(e.mgrCtx, p1.ID, 100)
			require.NoError(t, err)
			got := payment.Find(v.Registration.Payments, p1.ID)
			assert.Equal(t, payment.RecordConfirmed, got.Status)
			assert.Equal(t, e.manager.ID, got.ConfirmedBy)
			require.NotNil(t, got.ConfirmedAt)
			assert.True(t, got.ConfirmedAt.Equal(e.clk.Now()))
			assert.Equal(t, "pending", e.paymentStatus(t, p2.ID), "one record at a time")

			// The member changed the amount meanwhile.
			_, err = e.events.UpdateMyRegistrationPayment(ctx, p2.ID, e.regCash(60))
			require.NoError(t, err)
			_, err = e.events.ConfirmRegistrationPayment(e.orgCtx, p2.ID, 50)
			requireReason(t, err, service.ErrAborted, domainerr.ReasonConflict)
			assert.Equal(t, "pending", e.paymentStatus(t, p2.ID))

			v, err = e.events.RejectRegistrationPayment(e.orgCtx, p2.ID, "  沒收到  ")
			require.NoError(t, err)
			got = payment.Find(v.Registration.Payments, p2.ID)
			assert.Equal(t, payment.RecordRejected, got.Status)
			assert.Equal(t, "沒收到", got.RejectReason)
			_, err = e.events.RejectRegistrationPayment(e.orgCtx, p2.ID, "")
			assert.ErrorIs(t, err, service.ErrFailedPrecondition, "already rejected")

			// Confirmed → rejected clears the confirmation; rejected → confirmed.
			v, err = e.events.RejectRegistrationPayment(e.orgCtx, p1.ID, "")
			require.NoError(t, err)
			got = payment.Find(v.Registration.Payments, p1.ID)
			assert.Equal(t, payment.RecordRejected, got.Status)
			assert.Nil(t, got.ConfirmedAt)
			assert.Empty(t, got.ConfirmedBy)
			assert.Zero(t, v.Summary.Confirmed)
			v, err = e.events.ConfirmRegistrationPayment(e.orgCtx, p1.ID, 100)
			require.NoError(t, err)
			assert.Equal(t, int64(100), v.Summary.Confirmed)
			_, err = e.events.ConfirmRegistrationPayment(e.orgCtx, p1.ID, 100)
			assert.ErrorIs(t, err, service.ErrFailedPrecondition, "already confirmed")
			_, err = e.events.RejectRegistrationPayment(e.orgCtx, p1.ID, string(make([]rune, 201)))
			assert.ErrorIs(t, err, service.ErrInvalidArgument, "reason too long")

			// Only the people who run the event.
			_, err = e.events.ConfirmRegistrationPayment(e.strangerCtx, p2.ID, 60)
			assert.ErrorIs(t, err, service.ErrNotFound, "someone else's payment record (AZ-01)")
			_, err = e.events.RejectRegistrationPayment(ctx, p1.ID, "")
			assert.ErrorIs(t, err, service.ErrPermissionDenied, "not the registrant either")
			v, err = e.events.ConfirmRegistrationPayment(e.adminCtx, p2.ID, 60)
			require.NoError(t, err, "a sysadmin may")
			assert.Equal(t, int64(160), v.Summary.Confirmed)
		}},
		{"PY08 a manager's record is confirmed", func(t *testing.T) {
			_, r := e.registered(t)
			v, err := e.events.AddRegistrationPayment(e.mgrCtx, r.Registration.ID, e.regTransfer("12345", 300))
			require.NoError(t, err)
			require.Len(t, v.Registration.Payments, 1)
			p := v.Registration.Payments[0]
			assert.Equal(t, payment.RecordConfirmed, p.Status)
			assert.Equal(t, e.manager.ID, p.RecordedBy)
			assert.Equal(t, e.manager.ID, p.ConfirmedBy)
			require.NotNil(t, p.ConfirmedAt)
			assert.Equal(t, payment.StatusPaid, v.Summary.Status)
			for name, in := range map[string]service.PaymentInput{
				"zero":      e.regCash(0),
				"bad last5": e.regTransfer("12a45", 5),
			} {
				_, err := e.events.AddRegistrationPayment(e.orgCtx, r.Registration.ID, in)
				assert.ErrorIs(t, err, service.ErrInvalidArgument, name)
			}
			_, err = e.events.AddRegistrationPayment(e.strangerCtx, r.Registration.ID, e.regCash(5))
			assert.ErrorIs(t, err, service.ErrPermissionDenied)
		}},
		{"PY09 a negative manager record is a refund", func(t *testing.T) {
			ctx, r := e.registered(t)
			p := e.pay(t, ctx, r.Registration.ID, e.regCash(400)).Registration.Payments[0]
			v, err := e.events.ConfirmRegistrationPayment(e.orgCtx, p.ID, 400)
			require.NoError(t, err)
			assert.Equal(t, payment.StatusOverpaid, v.Summary.Status)
			v, err = e.events.AddRegistrationPayment(e.orgCtx, r.Registration.ID, e.regCash(-100))
			require.NoError(t, err)
			assert.Equal(t, payment.Summary{Payable: 300, Confirmed: 300, Status: payment.StatusPaid}, v.Summary)
			_, err = e.events.AddMyRegistrationPayment(ctx, r.Registration.ID, e.regCash(-100))
			assert.ErrorIs(t, err, service.ErrInvalidArgument, "a member cannot")
		}},
		{"PY10 a payable change recomputes, records stay", func(t *testing.T) {
			ctx, r := e.registered(t)
			v, err := e.events.AddRegistrationPayment(e.orgCtx, r.Registration.ID, e.regCash(300))
			require.NoError(t, err)
			assert.Equal(t, payment.StatusPaid, v.Summary.Status)
			// Adding 下午場 (500) with the two-item discount (100): 700.
			v = e.register(t, ctx, seat(e.items[0], 1), seat(e.items[1], 1))
			assert.Equal(t, payment.Summary{Payable: 700, Confirmed: 300, Difference: 400, Status: payment.StatusPartial}, v.Summary)
			require.Len(t, v.Registration.Payments, 1)
			assert.Equal(t, int64(300), v.Registration.Payments[0].Amount)
			assert.Equal(t, payment.RecordConfirmed, v.Registration.Payments[0].Status)
		}},
	}
	for _, c := range cases {
		t.Run(c.name, c.run)
	}
}

// A-6b: members report payments whatever the event's status, as long as the
// registration is theirs.
func TestAddMyRegistrationPayment_AnyEventStatus(t *testing.T) {
	e := newRegEnv(t, nil)
	ctx, r := e.registered(t)
	for _, st := range []string{"closed", "archived"} {
		require.NoError(t, e.db.Exec(`UPDATE events SET `+fixtures.StatusTo+` WHERE id = ?`, st, e.evID).Error)
		v := e.pay(t, ctx, r.Registration.ID, e.regCash(5))
		assert.NotEmpty(t, v.Registration.Payments, st)
	}
	_, err := e.events.AddMyRegistrationPayment(t.Context(), r.Registration.ID, e.regCash(5))
	assert.ErrorIs(t, err, service.ErrUnauthorized)
}

// PY-14: the same on an archived event. Its managers confirm and reject what
// members report after archiving, and record payments themselves.
func TestRule_PY14_ManagerPaymentWrites_ArchivedEvent(t *testing.T) {
	e := newRegEnv(t, nil)
	e.manage(t)
	ctx, r := e.registered(t)
	require.NoError(t, e.db.Exec(`UPDATE events SET `+fixtures.StatusTo+` WHERE id = ?`, "archived", e.evID).Error)
	v := e.pay(t, ctx, r.Registration.ID, e.regCash(5))
	v = e.pay(t, ctx, r.Registration.ID, e.regCash(7))
	p1, p2 := v.Registration.Payments[0], v.Registration.Payments[1]

	_, err := e.events.ConfirmRegistrationPayment(e.orgCtx, p1.ID, p1.Amount)
	require.NoError(t, err)
	assert.Equal(t, "confirmed", e.paymentStatus(t, p1.ID))
	_, err = e.events.RejectRegistrationPayment(e.mgrCtx, p2.ID, "沒收到")
	require.NoError(t, err)
	assert.Equal(t, "rejected", e.paymentStatus(t, p2.ID))
	v, err = e.events.AddRegistrationPayment(e.mgrCtx, r.Registration.ID, e.regCash(3))
	require.NoError(t, err)
	assert.Len(t, v.Registration.Payments, 3)
}

// AZ-01: an order's payment record through the registration RPCs is not
// found, and so are unknown registrations; nothing changes.
func TestRule_AZ01_ForeignIdsRejected_RegistrationPayments(t *testing.T) {
	e := newRegEnv(t, nil)
	e.manage(t)
	ctx, r := e.registered(t)

	gbID := e.create(t, nil)
	orderID := fixtures.Order(t, e.db, "order-1", gbID, e.plain.ID)
	payID := fixtures.Payment(t, e.db, "order-pay-1", fixtures.PaymentRow{OrderID: orderID, Status: "pending",
		Method: "cash", Amount: 10, PaidAt: gbStart, RecordedBy: e.plain.ID})
	plainCtx := fixtures.AuthContext(e.plain)

	_, err := e.events.ConfirmRegistrationPayment(e.orgCtx, payID, 10)
	assert.ErrorIs(t, err, service.ErrNotFound, "confirm")
	_, err = e.events.RejectRegistrationPayment(e.orgCtx, payID, "")
	assert.ErrorIs(t, err, service.ErrNotFound, "reject")
	_, err = e.events.UpdateMyRegistrationPayment(plainCtx, payID, e.regCash(5))
	assert.ErrorIs(t, err, service.ErrNotFound, "update")
	_, err = e.events.DeleteMyRegistrationPayment(plainCtx, payID)
	assert.ErrorIs(t, err, service.ErrNotFound, "delete")
	assert.Equal(t, "pending", e.paymentStatus(t, payID))
	var amount int64
	require.NoError(t, e.db.Raw(`SELECT amount FROM payments WHERE id = ?`, payID).Scan(&amount).Error)
	assert.Equal(t, int64(10), amount)

	for _, id := range []string{orderID, fixtures.ID("no-such-registration")} {
		_, err = e.events.AddMyRegistrationPayment(ctx, id, e.regCash(5))
		assert.ErrorIs(t, err, service.ErrNotFound)
		_, err = e.events.AddRegistrationPayment(e.orgCtx, id, e.regCash(5))
		assert.ErrorIs(t, err, service.ErrNotFound)
	}
	_, err = e.events.ConfirmRegistrationPayment(e.orgCtx, fixtures.ID("no-such-payment"), 5)
	assert.ErrorIs(t, err, service.ErrNotFound)

	// A registration of an event the caller cannot see is not found for a
	// stranger either way.
	require.NoError(t, e.db.Exec(`UPDATE events SET status = 'draft' WHERE id = ?`, e.evID).Error)
	_, err = e.events.AddRegistrationPayment(e.strangerCtx, r.Registration.ID, e.regCash(5))
	assert.ErrorIs(t, err, service.ErrNotFound)

	// Another organizer's event B, with a member's registration and a pending
	// payment record: A's organizer and A's manager run neither. B is hidden
	// while a draft (NotFound) and visible but not theirs once open
	// (PermissionDenied), as for group buys; B's payment record is someone
	// else's, so its ID is NotFound either way (AZ-01).
	e.putEvent(t, e.evID, lifecycle.Open, nil)
	f := e.foreignEvent(t)
	type call struct {
		name   string
		record bool // the request carries a payment record ID
		run    func(ctx context.Context) error
	}
	calls := []call{
		{"ConfirmRegistrationPayment", true, func(ctx context.Context) error {
			_, err := e.events.ConfirmRegistrationPayment(ctx, f.payID, 300)
			return err
		}},
		{"RejectRegistrationPayment", true, func(ctx context.Context) error {
			_, err := e.events.RejectRegistrationPayment(ctx, f.payID, "")
			return err
		}},
		{"AddRegistrationPayment", false, func(ctx context.Context) error {
			_, err := e.events.AddRegistrationPayment(ctx, f.regID, e.regCash(5))
			return err
		}},
	}
	for _, phase := range []struct {
		status lifecycle.Status
		want   error
	}{{lifecycle.Draft, service.ErrNotFound}, {lifecycle.Open, service.ErrPermissionDenied}} {
		e.putEvent(t, f.evID, phase.status, nil)
		before := e.registrationState(t, f.evID)
		for _, who := range []struct {
			name string
			ctx  context.Context
		}{{"creator of A", e.orgCtx}, {"manager of A", e.mgrCtx}} {
			for _, c := range calls {
				want := phase.want
				if c.record {
					want = service.ErrNotFound
				}
				assert.ErrorIs(t, c.run(who.ctx), want, "%s by the %s while B is %s", c.name, who.name, phase.status.Text())
			}
		}
		assert.Equal(t, before, e.registrationState(t, f.evID), "B's payment status, amount and count are unchanged while %s", phase.status.Text())
		assert.Equal(t, "pending", e.paymentStatus(t, f.payID))
	}
}

// manage makes the env's manager a manager of its event.
func (e *regEnv) manage(t *testing.T) {
	t.Helper()
	fixtures.EventManager(t, e.db, e.evID, e.manager.ID)
}
