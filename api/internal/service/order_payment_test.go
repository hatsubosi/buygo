package service_test

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/hatsubosi/buygo/api/internal/domain/domainerr"
	"github.com/hatsubosi/buygo/api/internal/domain/groupbuy"
	"github.com/hatsubosi/buygo/api/internal/domain/payment"
	"github.com/hatsubosi/buygo/api/internal/service"
	"github.com/hatsubosi/buygo/api/internal/testutil/fixtures"
)

func withTransfer() shopOption {
	return func(in *service.GroupBuySettingsInput) {
		in.Payment = &service.PaymentSettingsInput{CashEnabled: true, TransferEnabled: true, TransferInstructions: "郵局"}
	}
}

func withPaymentTiming(pt groupbuy.PaymentTiming) shopOption {
	return func(in *service.GroupBuySettingsInput) { in.PaymentTiming = pt }
}

// cash is a valid member payment of amount, paid an hour before orderT0.
func cash(amount int64) service.PaymentInput {
	at := orderT0.Add(-time.Hour)
	return service.PaymentInput{Method: payment.MethodCash, Amount: amount, PaidAt: &at}
}

func transfer(last5 string, amount int64) service.PaymentInput {
	in := cash(amount)
	in.Method, in.AccountLast5 = payment.MethodTransfer, last5
	return in
}

// ordered gives a new buyer an order with one S shirt (25) and returns it.
func (sh *shop) ordered(t *testing.T) (context.Context, *groupbuy.Order) {
	t.Helper()
	_, ctx := sh.buyer(t)
	return ctx, sh.save(t, ctx, sh.order(want(sh.s, 1))).Order
}

func (sh *shop) addPayment(t *testing.T, ctx context.Context, orderID string, in service.PaymentInput) *service.OrderView {
	t.Helper()
	v, err := sh.svc.AddMyPayment(ctx, orderID, in)
	require.NoError(t, err)
	return v
}

func (sh *shop) setPaymentStatus(t *testing.T, id string, st payment.RecordStatus) {
	t.Helper()
	require.NoError(t, sh.db.Exec(`UPDATE payments SET status = ? WHERE id = ?`, string(st), id).Error)
}

func TestRule_PY03_MultiplePaymentRecords(t *testing.T) {
	sh := newShop(t, withTransfer())
	ctx, o := sh.ordered(t)

	sh.addPayment(t, ctx, o.ID, cash(10))
	sh.clk.Advance(time.Minute)
	v := sh.addPayment(t, ctx, o.ID, transfer("01234", 15))

	require.Len(t, v.Order.Payments, 2)
	first, second := v.Order.Payments[0], v.Order.Payments[1]
	assert.Equal(t, payment.MethodCash, first.Method)
	assert.Equal(t, payment.MethodTransfer, second.Method)
	assert.Equal(t, "01234", second.AccountLast5)
	for _, p := range v.Order.Payments {
		assert.Equal(t, payment.RecordPending, p.Status, "a member's record starts pending")
		assert.Equal(t, v.Order.UserID, p.RecordedBy)
		assert.Equal(t, orderT0.Add(-time.Hour), p.PaidAt.UTC())
	}
	assert.Equal(t, int64(25), v.Amounts.Summary.Pending)
	assert.Zero(t, v.Amounts.Summary.Confirmed)
	assert.Equal(t, payment.StatusUnpaid, v.Amounts.Summary.Status)
}

func TestRule_PY04_UserEditsOnlyOwnPendingPayments(t *testing.T) {
	sh := newShop(t, withTransfer())
	ctx, o := sh.ordered(t)
	v := sh.addPayment(t, ctx, o.ID, cash(10))
	id := v.Order.Payments[0].ID

	v, err := sh.svc.UpdateMyPayment(ctx, id, transfer("98765", 20))
	require.NoError(t, err)
	require.Len(t, v.Order.Payments, 1)
	p := v.Order.Payments[0]
	assert.Equal(t, id, p.ID)
	assert.Equal(t, payment.MethodTransfer, p.Method)
	assert.Equal(t, "98765", p.AccountLast5)
	assert.Equal(t, int64(20), p.Amount)
	assert.Equal(t, payment.RecordPending, p.Status)

	// Someone else's record is not found, whatever its state.
	_, otherCtx := sh.buyer(t)
	_, err = sh.svc.UpdateMyPayment(otherCtx, id, cash(1))
	assert.ErrorIs(t, err, domainerr.ErrNotFound)
	_, err = sh.svc.DeleteMyPayment(otherCtx, id)
	assert.ErrorIs(t, err, domainerr.ErrNotFound)

	// Confirmed and rejected records are the managers' now.
	for _, st := range []payment.RecordStatus{payment.RecordConfirmed, payment.RecordRejected} {
		sh.setPaymentStatus(t, id, st)
		_, err = sh.svc.UpdateMyPayment(ctx, id, cash(5))
		assert.ErrorIs(t, err, domainerr.ErrFailedPrecondition, "update %s", st)
		_, err = sh.svc.DeleteMyPayment(ctx, id)
		assert.ErrorIs(t, err, domainerr.ErrFailedPrecondition, "delete %s", st)
	}
	var amount int64
	require.NoError(t, sh.db.Raw(`SELECT amount FROM payments WHERE id = ?`, id).Scan(&amount).Error)
	assert.Equal(t, int64(20), amount, "nothing changed")

	sh.setPaymentStatus(t, id, payment.RecordPending)
	v, err = sh.svc.DeleteMyPayment(ctx, id)
	require.NoError(t, err)
	assert.Empty(t, v.Order.Payments)
	_, err = sh.svc.DeleteMyPayment(ctx, id)
	assert.ErrorIs(t, err, domainerr.ErrNotFound, "already gone")
}

func TestRule_PY05_PaymentValidation(t *testing.T) {
	sh := newShop(t) // cash only
	ctx, o := sh.ordered(t)
	future := orderT0.Add(time.Second)
	now := orderT0

	bad := map[string]service.PaymentInput{
		"method not offered": transfer("12345", 10),
		"no method":          {Amount: 10, PaidAt: &now},
		"zero amount":        cash(0),
		"negative amount":    cash(-5),
		"no paid_at":         {Method: payment.MethodCash, Amount: 10},
		"paid_at in future":  {Method: payment.MethodCash, Amount: 10, PaidAt: &future},
	}
	for name, in := range bad {
		_, err := sh.svc.AddMyPayment(ctx, o.ID, in)
		assert.ErrorIs(t, err, domainerr.ErrInvalidArgument, name)
	}

	tsh := newShopIn(t, sh.db, "transfer-shop", withTransfer())
	tctx, to := tsh.ordered(t)
	for _, last5 := range []string{"", "1234", "123456", "12a45", "１２３４５"} {
		_, err := tsh.svc.AddMyPayment(tctx, to.ID, transfer(last5, 10))
		assert.ErrorIs(t, err, domainerr.ErrInvalidArgument, "last5 %q", last5)
	}
	tv := tsh.addPayment(t, tctx, to.ID, transfer("00000", 10))
	assert.Equal(t, "00000", tv.Order.Payments[0].AccountLast5)

	osh := newShopIn(t, sh.db, "transfer-only", func(in *service.GroupBuySettingsInput) {
		in.Payment = &service.PaymentSettingsInput{TransferEnabled: true, TransferInstructions: "郵局"}
	})
	octx, oo := osh.ordered(t)
	_, err := osh.svc.AddMyPayment(octx, oo.ID, cash(10))
	assert.ErrorIs(t, err, domainerr.ErrInvalidArgument, "cash not offered")

	// Cash drops whatever last five digits it carries; paid exactly now is fine.
	in := service.PaymentInput{Method: payment.MethodCash, AccountLast5: "12345", Amount: 10, PaidAt: &now}
	v := sh.addPayment(t, ctx, o.ID, in)
	assert.Empty(t, v.Order.Payments[0].AccountLast5)
	var stored *string
	require.NoError(t, sh.db.Raw(`SELECT account_last5 FROM payments WHERE id = ?`, v.Order.Payments[0].ID).Scan(&stored).Error)
	assert.Nil(t, stored, "stored as NULL")

	// The same checks on update.
	_, err = sh.svc.UpdateMyPayment(ctx, v.Order.Payments[0].ID, cash(0))
	assert.ErrorIs(t, err, domainerr.ErrInvalidArgument)

	// At most 10 pending at once; confirmed and rejected ones do not count.
	for range 9 {
		v = sh.addPayment(t, ctx, o.ID, cash(1))
	}
	require.Len(t, v.Order.Payments, 10)
	_, err = sh.svc.AddMyPayment(ctx, o.ID, cash(1))
	assert.ErrorIs(t, err, domainerr.ErrFailedPrecondition)
	sh.setPaymentStatus(t, v.Order.Payments[0].ID, payment.RecordConfirmed)
	sh.setPaymentStatus(t, v.Order.Payments[1].ID, payment.RecordRejected)
	v = sh.addPayment(t, ctx, o.ID, cash(1))
	v = sh.addPayment(t, ctx, o.ID, cash(1))
	assert.Len(t, v.Order.Payments, 12)
	_, err = sh.svc.AddMyPayment(ctx, o.ID, cash(1))
	assert.ErrorIs(t, err, domainerr.ErrFailedPrecondition)
}

// PY-11: the payment timing only drives hints; a member can report a
// payment whenever, including under "pay at delivery" before anything
// arrived.
func TestRule_PY11_PaymentTimingDoesNotAffectAmounts_Reporting(t *testing.T) {
	sh := newShop(t, withPaymentTiming(groupbuy.PaymentTimingAtDelivery))
	ctx, o := sh.ordered(t)
	v := sh.addPayment(t, ctx, o.ID, cash(25))
	assert.Equal(t, int64(25), v.Amounts.Summary.Pending)
}

// Members report payments for orders of closed and archived group buys
// too (A-6b), as long as the order is theirs.
func TestAddMyPayment_AnyGroupBuyStatus(t *testing.T) {
	sh := newShop(t)
	ctx, o := sh.ordered(t)
	for _, st := range []string{"closed", "archived"} {
		require.NoError(t, sh.db.Exec(`UPDATE group_buys SET status = ? WHERE id = ?`, st, sh.gb.ID).Error)
		v := sh.addPayment(t, ctx, o.ID, cash(5))
		assert.NotEmpty(t, v.Order.Payments, st)
	}
}

func TestRule_AZ01_ForeignIdsRejected_MyPayments(t *testing.T) {
	sh := newShop(t)
	ctx, o := sh.ordered(t)
	_, otherCtx := sh.buyer(t)

	// Someone else's order.
	_, err := sh.svc.AddMyPayment(otherCtx, o.ID, cash(5))
	assert.ErrorIs(t, err, domainerr.ErrNotFound)
	_, err = sh.svc.AddMyPayment(ctx, fixtures.ID("no-such-order"), cash(5))
	assert.ErrorIs(t, err, domainerr.ErrNotFound)

	// A registration's payment record through the group-buy RPCs.
	regID, payID := fixtures.ID("reg-1"), fixtures.ID("reg-pay-1")
	require.NoError(t, sh.db.Exec(`INSERT INTO registrations (id) VALUES (?)`, regID).Error)
	require.NoError(t, sh.db.Exec(`INSERT INTO payments (id, registration_id, method, amount, paid_at, status, recorded_by, created_at)
		VALUES (?, ?, 'cash', 10, ?, 'pending', ?, ?)`, payID, regID, orderT0, o.UserID, orderT0).Error)
	_, err = sh.svc.UpdateMyPayment(ctx, payID, cash(5))
	assert.ErrorIs(t, err, domainerr.ErrNotFound)
	_, err = sh.svc.DeleteMyPayment(ctx, payID)
	assert.ErrorIs(t, err, domainerr.ErrNotFound)

	_, err = sh.svc.AddMyPayment(t.Context(), o.ID, cash(5))
	assert.ErrorIs(t, err, domainerr.ErrUnauthorized)
}

// OR-12 (A-3c): the conditions in their order, and what a cancel removes.
// The cost-share condition comes with stage 4 (4-6).
func TestRule_OR12_CancelConditionsAndRemoval(t *testing.T) {
	sh := newShop(t)
	ctx, o := sh.ordered(t)
	sh.save(t, ctx, sh.change(want(sh.s, 1), want(sh.m, 2)))
	pay := sh.addPayment(t, ctx, o.ID, cash(5)).Order.Payments[0].ID

	// Not open beats the rest.
	sh.setItemStatus(t, o.ID, sh.s.ID, "ordered")
	sh.setPaymentStatus(t, pay, payment.RecordConfirmed)
	require.NoError(t, sh.db.Exec(`UPDATE group_buys SET status = 'closed' WHERE id = ?`, sh.gb.ID).Error)
	err := sh.svc.CancelOrder(ctx, o.ID)
	requireReason(t, err, domainerr.ErrFailedPrecondition, domainerr.ReasonNotOpen)

	// An ordered item next, with no reason.
	require.NoError(t, sh.db.Exec(`UPDATE group_buys SET status = 'open' WHERE id = ?`, sh.gb.ID).Error)
	err = sh.svc.CancelOrder(ctx, o.ID)
	require.ErrorIs(t, err, domainerr.ErrFailedPrecondition)
	_, hasReason := domainerr.ReasonOf(err)
	assert.False(t, hasReason)

	// A failed item does not block; the confirmed payment does.
	sh.setItemStatus(t, o.ID, sh.s.ID, "failed")
	err = sh.svc.CancelOrder(ctx, o.ID)
	requireReason(t, err, domainerr.ErrFailedPrecondition, domainerr.ReasonHasConfirmedPayment)
	assert.Equal(t, 1, sh.orderCount(t))

	// Someone else cannot cancel it.
	_, otherCtx := sh.buyer(t)
	assert.ErrorIs(t, sh.svc.CancelOrder(otherCtx, o.ID), domainerr.ErrNotFound)

	// A pending or rejected payment does not block; the order, its items and
	// its payments go.
	sh.setPaymentStatus(t, pay, payment.RecordRejected)
	sh.addPayment(t, ctx, o.ID, cash(5))
	require.NoError(t, sh.svc.CancelOrder(ctx, o.ID))
	assert.Zero(t, sh.orderCount(t))
	var items, payments int
	require.NoError(t, sh.db.Raw(`SELECT count(*) FROM order_items WHERE order_id = ?`, o.ID).Scan(&items).Error)
	require.NoError(t, sh.db.Raw(`SELECT count(*) FROM payments WHERE order_id = ?`, o.ID).Scan(&payments).Error)
	assert.Zero(t, items)
	assert.Zero(t, payments)
	v, err := sh.svc.GetMyGroupBuyOrder(ctx, sh.gb.ID)
	require.NoError(t, err)
	assert.Nil(t, v)

	assert.ErrorIs(t, sh.svc.CancelOrder(ctx, o.ID), domainerr.ErrNotFound, "already gone")

	// Cancelling frees the capacity it held, and a new order can be placed.
	sh.save(t, ctx, sh.order(want(sh.s, 1)))
}

func TestListManagerGroupBuys_PendingPaymentCount(t *testing.T) {
	sh := newShop(t)
	ctx, o := sh.ordered(t)
	v := sh.addPayment(t, ctx, o.ID, cash(1))
	sh.addPayment(t, ctx, o.ID, cash(2))
	ctx2, o2 := sh.ordered(t)
	sh.addPayment(t, ctx2, o2.ID, cash(3))
	v2 := sh.addPayment(t, ctx2, o2.ID, cash(4))
	sh.setPaymentStatus(t, v.Order.Payments[0].ID, payment.RecordConfirmed)
	sh.setPaymentStatus(t, v2.Order.Payments[1].ID, payment.RecordRejected)

	list, _, err := sh.svc.ListManagerGroupBuys(sh.orgCtx, false, 0, 0)
	require.NoError(t, err)
	require.Len(t, list, 1)
	assert.Equal(t, sh.gb.ID, list[0].GroupBuy.ID)
	assert.Equal(t, 2, list[0].PendingPaymentCount)
}
