package payment_test

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/hatsubosi/buygo/api/internal/domain/domainerr"
	"github.com/hatsubosi/buygo/api/internal/domain/payment"
)

var recNow = time.Date(2026, 5, 1, 10, 0, 0, 0, time.UTC)

func paid(m payment.Method, last5 string, amount int64) payment.Input {
	at := recNow
	return payment.Input{Method: m, AccountLast5: last5, Amount: amount, PaidAt: &at}
}

func TestMethods_Check(t *testing.T) {
	both := payment.Methods{Cash: true, Transfer: true}
	got, err := both.CheckMember(paid(payment.MethodCash, "12345", 5), recNow)
	require.NoError(t, err)
	assert.Empty(t, got.AccountLast5, "cash keeps no digits")
	_, err = both.CheckMember(paid(payment.MethodTransfer, "00000", 5), recNow)
	require.NoError(t, err)

	later := recNow.Add(time.Second)
	for name, c := range map[string]struct {
		m  payment.Methods
		in payment.Input
	}{
		"cash not taken":     {payment.Methods{Transfer: true}, paid(payment.MethodCash, "", 5)},
		"transfer not taken": {payment.Methods{Cash: true}, paid(payment.MethodTransfer, "12345", 5)},
		"no method":          {both, paid("", "", 5)},
		"four digits":        {both, paid(payment.MethodTransfer, "1234", 5)},
		"a letter":           {both, paid(payment.MethodTransfer, "12a45", 5)},
		"zero":               {both, paid(payment.MethodCash, "", 0)},
		"negative":           {both, paid(payment.MethodCash, "", -1)},
		"too much":           {both, paid(payment.MethodCash, "", 1<<60)},
		"no time":            {both, payment.Input{Method: payment.MethodCash, Amount: 5}},
		"later than now":     {both, payment.Input{Method: payment.MethodCash, Amount: 5, PaidAt: &later}},
	} {
		_, err := c.m.CheckMember(c.in, recNow)
		assert.ErrorIs(t, err, domainerr.ErrInvalidArgument, name)
	}
	_, err = both.CheckManager(paid(payment.MethodCash, "", -5), recNow)
	assert.NoError(t, err, "a manager may record a refund")
	_, err = both.CheckManager(paid(payment.MethodCash, "", 0), recNow)
	assert.ErrorIs(t, err, domainerr.ErrInvalidArgument, "but not 0")
}

func TestRecords_FindRoomPending(t *testing.T) {
	recs := []*payment.Record{{ID: "a", Status: payment.RecordConfirmed}, {ID: "b", Status: payment.RecordPending}}
	assert.Equal(t, "b", payment.Find(recs, "b").ID)
	assert.Nil(t, payment.Find(recs, "x"))

	r, err := payment.Pending(recs, "b")
	require.NoError(t, err)
	assert.Equal(t, "b", r.ID)
	_, err = payment.Pending(recs, "a")
	assert.ErrorIs(t, err, domainerr.ErrFailedPrecondition)
	_, err = payment.Pending(recs, "x")
	assert.ErrorIs(t, err, domainerr.ErrNotFound)

	var many []*payment.Record
	for range payment.MaxPending - 1 {
		many = append(many, &payment.Record{Status: payment.RecordPending})
	}
	many = append(many, &payment.Record{Status: payment.RecordRejected})
	assert.NoError(t, payment.CheckRoom(many, "一筆報名"), "rejected ones do not count")
	many = append(many, &payment.Record{Status: payment.RecordPending})
	assert.ErrorIs(t, payment.CheckRoom(many, "一筆報名"), domainerr.ErrFailedPrecondition)

	e := payment.Edited(recs[1], paid(payment.MethodTransfer, "12345", 9))
	assert.Equal(t, int64(9), e.Amount)
	assert.Equal(t, "b", e.ID)
	assert.Zero(t, recs[1].Amount, "a copy")
}

func TestConfirmAndReject(t *testing.T) {
	_, err := payment.Confirm(nil, 5, "m", recNow)
	assert.ErrorIs(t, err, domainerr.ErrNotFound)
	_, err = payment.Reject(nil, "")
	assert.ErrorIs(t, err, domainerr.ErrNotFound)

	rec := &payment.Record{ID: "p", Amount: 5, Status: payment.RecordRejected, RejectReason: "沒收到"}
	_, err = payment.Confirm(rec, 6, "m", recNow)
	assert.ErrorIs(t, err, domainerr.ErrAborted, "the amount moved")
	rv, err := payment.Confirm(rec, 5, "m", recNow)
	require.NoError(t, err)
	assert.Equal(t, payment.RecordConfirmed, rv.Record.Status)
	assert.Empty(t, rv.Record.RejectReason)
	assert.Equal(t, payment.RecordRejected, rv.FromStatus)
	assert.Equal(t, int64(5), rv.FromAmount)
	_, err = payment.Confirm(rv.Record, 5, "m", recNow)
	assert.ErrorIs(t, err, domainerr.ErrFailedPrecondition)

	back, err := payment.Reject(rv.Record, "  重複  ")
	require.NoError(t, err)
	assert.Equal(t, "重複", back.Record.RejectReason)
	assert.Nil(t, back.Record.ConfirmedAt)
	assert.Empty(t, back.Record.ConfirmedBy)
	_, err = payment.Reject(back.Record, "")
	assert.ErrorIs(t, err, domainerr.ErrFailedPrecondition)
	_, err = payment.Reject(rv.Record, string(make([]rune, payment.MaxRejectReasonRunes+1)))
	assert.ErrorIs(t, err, domainerr.ErrInvalidArgument)
}
