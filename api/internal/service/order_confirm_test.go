package service_test

import (
	"context"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/hatsubosi/buygo/api/internal/domain/domainerr"
	"github.com/hatsubosi/buygo/api/internal/domain/payment"
	"github.com/hatsubosi/buygo/api/internal/service"
	"github.com/hatsubosi/buygo/api/internal/testutil/fixtures"
	"github.com/hatsubosi/buygo/api/internal/testutil/pgtest"
)

type paymentRow struct {
	Status       string
	Amount       int64
	RejectReason *string
	ConfirmedAt  *time.Time
	ConfirmedBy  *string
	RecordedBy   string
}

func (sh *shop) payment(t *testing.T, id string) paymentRow {
	t.Helper()
	var rows []paymentRow
	require.NoError(t, sh.db.Raw(`SELECT status, amount, reject_reason, confirmed_at, confirmed_by, recorded_by
		FROM payments WHERE id = ?`, id).Scan(&rows).Error)
	require.Len(t, rows, 1)
	return rows[0]
}

func TestRule_PY07_ManagerConfirmsAndRejectsPerRecord(t *testing.T) {
	sh := newShop(t)
	ctx, o := sh.ordered(t) // 25
	v := sh.addPayment(t, ctx, o.ID, cash(10))
	sh.clk.Advance(time.Minute)
	v = sh.addPayment(t, ctx, o.ID, cash(15))
	p1, p2 := v.Order.Payments[0], v.Order.Payments[1]

	// Confirm one record, with the amount the manager saw.
	sh.clk.Advance(time.Minute)
	v, err := sh.svc.ConfirmPayment(sh.orgCtx, p1.ID, 10)
	require.NoError(t, err)
	got := sh.payment(t, p1.ID)
	assert.Equal(t, "confirmed", got.Status)
	require.NotNil(t, got.ConfirmedAt)
	assert.True(t, got.ConfirmedAt.Equal(orderT0.Add(2*time.Minute)))
	assert.Equal(t, sh.org.ID, *got.ConfirmedBy)
	assert.Equal(t, payment.Summary{Payable: 25, Confirmed: 10, Pending: 15, Difference: 15, Status: payment.StatusPartial}, v.Amounts.Summary)
	assert.Equal(t, "pending", sh.payment(t, p2.ID).Status, "one record at a time")

	// The member changed the amount meanwhile: rejected, nothing changes.
	_, err = sh.svc.UpdateMyPayment(ctx, p2.ID, cash(16))
	require.NoError(t, err)
	_, err = sh.svc.ConfirmPayment(sh.orgCtx, p2.ID, 15)
	requireReason(t, err, domainerr.ErrAborted, domainerr.ReasonConflict)
	assert.Equal(t, "pending", sh.payment(t, p2.ID).Status)

	// Reject a pending one with a reason; then a confirmed one.
	v, err = sh.svc.RejectPayment(sh.orgCtx, p2.ID, "  沒收到  ")
	require.NoError(t, err)
	got = sh.payment(t, p2.ID)
	assert.Equal(t, "rejected", got.Status)
	assert.Equal(t, "沒收到", *got.RejectReason)
	assert.Zero(t, v.Amounts.Summary.Pending, "a rejected record counts for nothing")
	_, err = sh.svc.RejectPayment(sh.orgCtx, p1.ID, "")
	require.NoError(t, err)
	got = sh.payment(t, p1.ID)
	assert.Equal(t, "rejected", got.Status)
	assert.Nil(t, got.ConfirmedAt, "confirmation cleared")
	assert.Nil(t, got.ConfirmedBy)
	assert.Nil(t, got.RejectReason, "no reason given")

	// A rejected record can be confirmed; the reason goes.
	v, err = sh.svc.ConfirmPayment(sh.orgCtx, p2.ID, 16)
	require.NoError(t, err)
	got = sh.payment(t, p2.ID)
	assert.Equal(t, "confirmed", got.Status)
	assert.Nil(t, got.RejectReason)
	assert.Equal(t, int64(16), v.Amounts.Summary.Confirmed)

	// Not from the state it is already in.
	_, err = sh.svc.ConfirmPayment(sh.orgCtx, p2.ID, 16)
	assert.ErrorIs(t, err, domainerr.ErrFailedPrecondition)
	_, err = sh.svc.RejectPayment(sh.orgCtx, p1.ID, "")
	assert.ErrorIs(t, err, domainerr.ErrFailedPrecondition)
	_, err = sh.svc.RejectPayment(sh.orgCtx, p2.ID, strings.Repeat("字", 201))
	assert.ErrorIs(t, err, domainerr.ErrInvalidArgument)
	assert.Equal(t, "confirmed", sh.payment(t, p2.ID).Status)

	// The member can no longer edit what the manager handled.
	_, err = sh.svc.UpdateMyPayment(ctx, p1.ID, cash(10))
	assert.ErrorIs(t, err, domainerr.ErrFailedPrecondition)
}

// PY-14: archiving freezes the items, not the money. A member can still
// report a payment on an archived group buy (A-6b), so its managers can still
// confirm it, reject it and record one themselves.
func TestRule_PY14_ManagerPaymentWrites_ArchivedGroupBuy(t *testing.T) {
	sh := newShop(t)
	ctx, o := sh.ordered(t) // 25
	sh.setStatus(t, "archived")
	v := sh.addPayment(t, ctx, o.ID, cash(10))
	sh.clk.Advance(time.Minute)
	v = sh.addPayment(t, ctx, o.ID, cash(15))
	p1, p2 := v.Order.Payments[0], v.Order.Payments[1]

	_, err := sh.svc.ConfirmPayment(sh.orgCtx, p1.ID, 10)
	require.NoError(t, err)
	assert.Equal(t, "confirmed", sh.payment(t, p1.ID).Status)
	_, err = sh.svc.RejectPayment(sh.orgCtx, p2.ID, "沒收到")
	require.NoError(t, err)
	assert.Equal(t, "rejected", sh.payment(t, p2.ID).Status)
	v, err = sh.svc.AddOrderPayment(sh.orgCtx, o.ID, cash(15))
	require.NoError(t, err)
	assert.Equal(t, payment.Summary{Payable: 25, Confirmed: 25, Status: payment.StatusPaid}, v.Amounts.Summary)
}

func TestRule_PY08_ManagerRecordedPaymentIsConfirmed(t *testing.T) {
	sh := newShop(t, withTransfer())
	_, o := sh.ordered(t) // 25
	sh.clk.Advance(time.Minute)

	v, err := sh.svc.AddOrderPayment(sh.orgCtx, o.ID, transfer("12345", 25))
	require.NoError(t, err)
	require.Len(t, v.Order.Payments, 1)
	p := v.Order.Payments[0]
	assert.Equal(t, payment.RecordConfirmed, p.Status)
	assert.Equal(t, sh.org.ID, p.RecordedBy)
	assert.Equal(t, sh.org.ID, p.ConfirmedBy)
	require.NotNil(t, p.ConfirmedAt)
	assert.True(t, p.ConfirmedAt.Equal(orderT0.Add(time.Minute)))
	assert.Equal(t, "12345", p.AccountLast5)
	assert.Equal(t, payment.StatusPaid, v.Amounts.Summary.Status)

	// The payment checks still hold (PY-05), the amount only may not be 0.
	future := orderT0.Add(time.Hour)
	for name, in := range map[string]service.PaymentInput{
		"zero":       cash(0),
		"no paid_at": {Method: payment.MethodCash, Amount: 5},
		"future":     {Method: payment.MethodCash, Amount: 5, PaidAt: &future},
		"bad last5":  transfer("12a45", 5),
		"no method":  {Amount: 5, PaidAt: cash(5).PaidAt},
	} {
		_, err := sh.svc.AddOrderPayment(sh.orgCtx, o.ID, in)
		assert.ErrorIs(t, err, domainerr.ErrInvalidArgument, name)
	}
	in := cash(5)
	in.AccountLast5 = "99999"
	sh.clk.Advance(time.Minute)
	v, err = sh.svc.AddOrderPayment(sh.orgCtx, o.ID, in)
	require.NoError(t, err)
	assert.Empty(t, v.Order.Payments[1].AccountLast5, "cash keeps no digits")
	assert.Len(t, v.Order.Payments, 2)
}

func TestRule_PY09_NegativeManagerPaymentRecordsRefund(t *testing.T) {
	sh := newShop(t)
	ctx, o := sh.ordered(t) // 25
	p := sh.addPayment(t, ctx, o.ID, cash(40)).Order.Payments[0]
	v, err := sh.svc.ConfirmPayment(sh.orgCtx, p.ID, 40)
	require.NoError(t, err)
	assert.Equal(t, payment.StatusOverpaid, v.Amounts.Summary.Status)
	assert.Equal(t, int64(-15), v.Amounts.Summary.Difference)

	sh.clk.Advance(time.Minute)
	v, err = sh.svc.AddOrderPayment(sh.orgCtx, o.ID, cash(-15))
	require.NoError(t, err)
	assert.Equal(t, payment.Summary{Payable: 25, Confirmed: 25, Status: payment.StatusPaid}, v.Amounts.Summary)
	assert.Equal(t, int64(-15), v.Order.Payments[1].Amount)

	// A member still cannot report a negative amount.
	_, err = sh.svc.AddMyPayment(ctx, o.ID, cash(-15))
	assert.ErrorIs(t, err, domainerr.ErrInvalidArgument)
}

// PY-12 (A-3c, A-6b): cancelling an order and confirming its payment both
// lock the order row first, so they never both succeed.
func TestRule_PY12_CancelAndConfirmPaymentAreExclusive(t *testing.T) {
	pgtest.FailOnDeadlock(t, pgtest.New(t))
	sh := newShop(t)
	const n = 8
	type pair struct {
		ctx     context.Context
		orderID string
		payID   string
	}
	pairs := make([]pair, n)
	for i := range pairs {
		ctx, o := sh.ordered(t)
		p := sh.addPayment(t, ctx, o.ID, cash(25)).Order.Payments[0]
		pairs[i] = pair{ctx: ctx, orderID: o.ID, payID: p.ID}
	}

	cancelErrs := make([]error, n)
	confirmErrs := make([]error, n)
	start := make(chan struct{})
	var wg sync.WaitGroup
	for i, p := range pairs {
		wg.Add(2)
		go func() {
			defer wg.Done()
			<-start
			cancelErrs[i] = sh.svc.CancelOrder(p.ctx, p.orderID)
		}()
		go func() {
			defer wg.Done()
			<-start
			// Cancelling takes more statements before it locks the order;
			// starting the confirmations a little later, by different
			// amounts, lets either side win.
			time.Sleep(time.Duration(i) * 4 * time.Millisecond)
			_, confirmErrs[i] = sh.svc.ConfirmPayment(sh.orgCtx, p.payID, 25)
		}()
	}
	close(start)
	wg.Wait()

	cancelled, confirmed := 0, 0
	for i, p := range pairs {
		var orders, payments int64
		require.NoError(t, sh.db.Raw(`SELECT count(*) FROM orders WHERE id = ?`, p.orderID).Scan(&orders).Error)
		require.NoError(t, sh.db.Raw(`SELECT count(*) FROM payments WHERE id = ?`, p.payID).Scan(&payments).Error)
		switch {
		case cancelErrs[i] == nil:
			cancelled++
			assert.Error(t, confirmErrs[i], "order %d: both succeeded", i)
			if !assert.ErrorIs(t, confirmErrs[i], domainerr.ErrNotFound) {
				requireReason(t, confirmErrs[i], domainerr.ErrAborted, domainerr.ReasonConflict)
			}
			assert.Zero(t, orders)
			assert.Zero(t, payments)
		case confirmErrs[i] == nil:
			confirmed++
			requireReason(t, cancelErrs[i], domainerr.ErrFailedPrecondition, domainerr.ReasonHasConfirmedPayment)
			assert.Equal(t, int64(1), orders)
			assert.Equal(t, "confirmed", sh.payment(t, p.payID).Status)
		default:
			t.Errorf("order %d: neither succeeded: cancel %v, confirm %v", i, cancelErrs[i], confirmErrs[i])
		}
	}
	t.Logf("PY-12: %d cancelled first, %d confirmed first", cancelled, confirmed)
	assert.Equal(t, n, cancelled+confirmed)
}

func TestRule_AZ01_ForeignIdsRejected_ManagerPayments(t *testing.T) {
	sh := newShop(t)
	other := newShopIn(t, sh.db, "other")
	theirCtx, theirs := other.ordered(t)
	theirPay := other.addPayment(t, theirCtx, theirs.ID, cash(25)).Order.Payments[0]
	mineCtx, mine := sh.ordered(t)
	myPay := sh.addPayment(t, mineCtx, mine.ID, cash(25)).Order.Payments[0]

	type call struct {
		name string
		run  func(ctx context.Context) error
	}
	calls := func(orderID, payID string) []call {
		return []call{
			{"ConfirmPayment", func(ctx context.Context) error {
				_, err := sh.svc.ConfirmPayment(ctx, payID, 25)
				return err
			}},
			{"RejectPayment", func(ctx context.Context) error {
				_, err := sh.svc.RejectPayment(ctx, payID, "")
				return err
			}},
			{"AddOrderPayment", func(ctx context.Context) error {
				_, err := sh.svc.AddOrderPayment(ctx, orderID, cash(5))
				return err
			}},
		}
	}
	// B is open: visible, not managed by A's organizer nor by its own buyer.
	// A payment record is someone else's to A's organizer, so its ID is
	// NotFound (AZ-01); the order ID of AddOrderPayment is visible, so
	// PermissionDenied. The buyer owns the record: PermissionDenied.
	for _, c := range calls(theirs.ID, theirPay.ID) {
		want := domainerr.ErrPermissionDenied
		if c.name != "AddOrderPayment" {
			want = domainerr.ErrNotFound
		}
		assert.ErrorIs(t, c.run(sh.orgCtx), want, c.name)
		assert.ErrorIs(t, c.run(theirCtx), domainerr.ErrPermissionDenied, c.name+" by the buyer")
		assert.ErrorIs(t, c.run(context.Background()), domainerr.ErrUnauthorized, c.name+" without login")
	}
	// The member cannot confirm their own record in A either.
	for _, c := range calls(mine.ID, myPay.ID) {
		assert.ErrorIs(t, c.run(mineCtx), domainerr.ErrPermissionDenied, c.name+" by the owner")
	}
	other.setStatus(t, "draft")
	for _, c := range calls(theirs.ID, theirPay.ID) {
		assert.ErrorIs(t, c.run(sh.orgCtx), domainerr.ErrNotFound, c.name)
	}
	assert.Equal(t, "pending", other.payment(t, theirPay.ID).Status)
	var n int64
	require.NoError(t, sh.db.Raw(`SELECT count(*) FROM payments WHERE order_id = ?`, theirs.ID).Scan(&n).Error)
	assert.Equal(t, int64(1), n, "nothing recorded on B")

	// A registration's payment record, and IDs that do not exist.
	regID := fixtures.Registration(t, sh.db, "reg-1", fixtures.Event(t, sh.db, "reg-event", sh.org.ID), sh.org.ID)
	regPay := fixtures.RegistrationPayment(t, sh.db, "reg-pay-1", regID, fixtures.PaymentRow{Amount: 25, PaidAt: orderT0, RecordedBy: sh.org.ID})
	for _, c := range calls(fixtures.ID("no-order"), regPay) {
		assert.ErrorIs(t, c.run(sh.orgCtx), domainerr.ErrNotFound, c.name)
	}
	for _, c := range calls(fixtures.ID("no-order"), fixtures.ID("no-pay"))[:2] {
		assert.ErrorIs(t, c.run(sh.orgCtx), domainerr.ErrNotFound, c.name)
	}
	assert.Equal(t, "pending", sh.payment(t, regPay).Status)
}
