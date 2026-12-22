package service_test

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/hatsubosi/buygo/api/internal/domain/user"
	"github.com/hatsubosi/buygo/api/internal/testutil/fixtures"
)

// Nobody is mailed about what they did themselves: a manager who reports a
// payment on their own order and reviews it knows already.
func TestRule_NT16_OwnAction_PaymentReview(t *testing.T) {
	sh := newShop(t).mailing()
	o := sh.save(t, sh.orgCtx, sh.order(want(sh.s, 1))).Order
	pay := sh.addPayment(t, sh.orgCtx, o.ID, cash(10)).Order.Payments[0].ID

	_, err := sh.svc.ConfirmPayment(sh.orgCtx, pay, 10)
	require.NoError(t, err)
	_, err = sh.svc.RejectPayment(sh.orgCtx, pay, "")
	require.NoError(t, err)
	assert.Empty(t, outbox(t, sh.db))

	// Somebody else's review of it is told.
	_, err = sh.svc.ConfirmPayment(fixtures.AuthContext(fixtures.User(t, sh.db, "root", user.RoleSysAdmin)), pay, 10)
	require.NoError(t, err)
	rows := outbox(t, sh.db)
	require.Len(t, rows, 1)
	assert.Equal(t, []string{"payment_confirmed", sh.org.ID}, []string{rows[0].Kind, rows[0].UserID})
}

func TestRule_NT16_OwnAction_EventPaymentReview(t *testing.T) {
	e := newRegEnv(t, nil).mailing()
	reg := e.register(t, e.orgCtx, seat(e.items[0], 1))
	v, err := e.events.AddMyRegistrationPayment(e.orgCtx, reg.Registration.ID, e.cash(300))
	require.NoError(t, err)
	pay := v.Registration.Payments[0].ID

	_, err = e.events.ConfirmRegistrationPayment(e.orgCtx, pay, 300)
	require.NoError(t, err)
	_, err = e.events.RejectRegistrationPayment(e.orgCtx, pay, "")
	require.NoError(t, err)
	assert.Empty(t, outbox(t, e.db))
}
