package service_test

import (
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"

	"github.com/hatsubosi/buygo/api/internal/adapter/repository/postgres"
	"github.com/hatsubosi/buygo/api/internal/domain/notify"
	"github.com/hatsubosi/buygo/api/internal/service"
)

type outboxRow struct {
	Kind, UserID, ContextID, SubjectID, Outcome string
	CreatedAt, NotBefore                        time.Time
	Attempts, Deferrals                         int
}

func outbox(t *testing.T, db *gorm.DB) []outboxRow {
	t.Helper()
	var rows []outboxRow
	require.NoError(t, db.Raw(`SELECT kind, coalesce(user_id::text, '') AS user_id, context_id, subject_id,
		coalesce(outcome, '') AS outcome, created_at, not_before, attempts, deferrals
		FROM notifications ORDER BY created_at, kind, id`).Scan(&rows).Error)
	return rows
}

// mailing makes the shop's writes record mail notifications.
func (sh *shop) mailing() *shop {
	sh.svc = service.NewGroupBuyService(postgres.NewGroupBuyRepository(sh.db), sh.clk.Now, service.WithMail())
	return sh
}

// forgetReports drops the rows that tell the people running it of a reported
// payment (NT-24), for tests about what comes after.
func forgetReports(t *testing.T, db *gorm.DB) {
	t.Helper()
	require.NoError(t, db.Exec(`DELETE FROM notifications WHERE kind = 'payment_reported'`).Error)
}

// reported is a new buyer's order with one payment they reported, with
// nobody left to be told of the report.
func (sh *shop) reported(t *testing.T, amount int64) (buyerID, orderID, paymentID string) {
	t.Helper()
	ctx, o := sh.ordered(t)
	v := sh.addPayment(t, ctx, o.ID, cash(amount))
	forgetReports(t, sh.db)
	return o.UserID, o.ID, v.Order.Payments[len(v.Order.Payments)-1].ID
}

func TestRule_NT04_GroupBuyPaymentReview(t *testing.T) {
	sh := newShop(t).mailing()
	ctx, o := sh.ordered(t)
	buyer, order := o.UserID, o.ID
	pay := sh.addPayment(t, ctx, order, cash(25)).Order.Payments[0].ID
	assert.Equal(t, []string{sh.org.ID}, told(t, sh.db, notify.KindPaymentReported), "reporting tells whoever runs it, not the member")
	forgetReports(t, sh.db)

	_, err := sh.svc.ConfirmPayment(sh.orgCtx, pay, 24)
	require.Error(t, err)
	assert.Empty(t, outbox(t, sh.db), "a refused write records nothing")

	_, err = sh.svc.ConfirmPayment(sh.orgCtx, pay, 25)
	require.NoError(t, err)
	want := outboxRow{Kind: "payment_confirmed", UserID: buyer, ContextID: order, SubjectID: pay,
		CreatedAt: sh.clk.Now(), NotBefore: sh.clk.Now().Add(10 * time.Minute)}
	rows := outbox(t, sh.db)
	require.Len(t, rows, 1)
	assert.True(t, rows[0].CreatedAt.Equal(want.CreatedAt) && rows[0].NotBefore.Equal(want.NotBefore), "%+v", rows[0])
	rows[0].CreatedAt, rows[0].NotBefore = want.CreatedAt, want.NotBefore
	assert.Equal(t, want, rows[0])

	_, err = sh.svc.RejectPayment(sh.orgCtx, pay, "no such transfer")
	require.NoError(t, err)
	rows = outbox(t, sh.db)
	require.Len(t, rows, 2)
	assert.ElementsMatch(t, []string{"payment_confirmed", "payment_rejected"}, []string{rows[0].Kind, rows[1].Kind})

	// What a manager records for the member is not their report.
	require.NoError(t, sh.db.Exec(`DELETE FROM notifications`).Error)
	_, other := sh.ordered(t)
	v, err := sh.svc.AddOrderPayment(sh.orgCtx, other.ID, cash(25))
	require.NoError(t, err)
	_, err = sh.svc.RejectPayment(sh.orgCtx, v.Order.Payments[0].ID, "")
	require.NoError(t, err)
	_, err = sh.svc.ConfirmPayment(sh.orgCtx, v.Order.Payments[0].ID, 25)
	require.NoError(t, err)
	assert.Empty(t, outbox(t, sh.db), "recorded by a manager")
}

// Without mail nothing is recorded (NT-08).
func TestRule_NT08_MailOffRecordsNothing(t *testing.T) {
	sh := newShop(t)
	_, _, pay := sh.reported(t, 25)
	_, err := sh.svc.ConfirmPayment(sh.orgCtx, pay, 25)
	require.NoError(t, err)
	_, err = sh.svc.RejectPayment(sh.orgCtx, pay, "")
	require.NoError(t, err)
	assert.Empty(t, outbox(t, sh.db))

	e := newRegEnv(t, nil)
	_, ctx := e.member(t)
	reg := e.register(t, ctx, seat(e.items[0], 1))
	v, err := e.events.AddMyRegistrationPayment(ctx, reg.Registration.ID, e.cash(300))
	require.NoError(t, err)
	_, err = e.events.ConfirmRegistrationPayment(e.orgCtx, v.Registration.Payments[0].ID, 300)
	require.NoError(t, err)
	assert.Empty(t, outbox(t, e.db))
}

func (e *regEnv) cash(amount int64) service.PaymentInput {
	at := e.clk.Now().Add(-time.Hour)
	in := cash(amount)
	in.PaidAt = &at
	return in
}

func (e *regEnv) mailing() *regEnv {
	e.events = service.NewEventService(postgres.NewEventRepository(e.db), e.clk.Now,
		service.WithEventImageStore(e.bucket.Store), service.WithEventMail())
	return e
}

func TestRule_NT04_EventPaymentReview(t *testing.T) {
	e := newRegEnv(t, nil).mailing()
	u, ctx := e.member(t)
	reg := e.register(t, ctx, seat(e.items[0], 1))
	v, err := e.events.AddMyRegistrationPayment(ctx, reg.Registration.ID, e.cash(300))
	require.NoError(t, err)
	pay := v.Registration.Payments[0].ID
	forgetReports(t, e.db)

	_, err = e.events.RejectRegistrationPayment(e.orgCtx, pay, "")
	require.NoError(t, err)
	_, err = e.events.ConfirmRegistrationPayment(e.orgCtx, pay, 300)
	require.NoError(t, err)
	rows := outbox(t, e.db)
	require.Len(t, rows, 2)
	for _, r := range rows {
		assert.Equal(t, []string{u.ID, reg.Registration.ID, pay}, []string{r.UserID, r.ContextID, r.SubjectID})
	}
	assert.ElementsMatch(t, []string{string(notify.KindPaymentConfirmed), string(notify.KindPaymentRejected)},
		[]string{rows[0].Kind, rows[1].Kind})

	// A manager's own record, and anything on a walk-in registration.
	require.NoError(t, e.db.Exec(`DELETE FROM notifications`).Error)
	_, ctx2 := e.member(t)
	other := e.register(t, ctx2, seat(e.items[0], 1))
	walk := e.walkIn(t, "walk "+uuid.NewString()[:8], seat(e.items[0], 1))
	for _, id := range []string{other.Registration.ID, walk.Registration.ID} {
		v, err := e.events.AddRegistrationPayment(e.orgCtx, id, e.cash(300))
		require.NoError(t, err)
		_, err = e.events.RejectRegistrationPayment(e.orgCtx, v.Registration.Payments[0].ID, "")
		require.NoError(t, err)
		_, err = e.events.ConfirmRegistrationPayment(e.orgCtx, v.Registration.Payments[0].ID, 300)
		require.NoError(t, err)
	}
	assert.Empty(t, outbox(t, e.db))
}
