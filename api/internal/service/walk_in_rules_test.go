package service_test

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/hatsubosi/buygo/api/internal/domain/lifecycle"
	"github.com/hatsubosi/buygo/api/internal/domain/payment"
	"github.com/hatsubosi/buygo/api/internal/service"
)

// A walk-in is a registration: the event cannot go back to draft or be
// deleted with one, exactly as with a member's (GB-09, GB-10).
func TestRule_GB10_EventWithOnlyAWalkIn(t *testing.T) {
	e := newRegEnv(t, nil)
	withMember := newRegEnvIn(t, e.evEnv)
	_, ctx := e.member(t)
	withMember.register(t, ctx, seat(withMember.items[0], 1))
	e.walkIn(t, "w", seat(e.items[0], 1))
	before := e.allRows(t, e.evID)

	refusal := func(err error) string {
		t.Helper()
		require.ErrorIs(t, err, service.ErrFailedPrecondition)
		return err.Error()
	}
	draft := func(id string) error {
		_, err := e.events.UpdateEventStatus(e.orgCtx, id, lifecycle.Draft, nil, false)
		return err
	}
	assert.Equal(t, refusal(draft(withMember.evID)), refusal(draft(e.evID)))
	assert.Equal(t, refusal(e.events.DeleteEvent(e.orgCtx, withMember.evID)), refusal(e.events.DeleteEvent(e.orgCtx, e.evID)))
	assert.Equal(t, lifecycle.Open, e.eventRow(t, e.evID).Status)
	assert.Equal(t, before, e.allRows(t, e.evID))
}

// An update that takes the second item away takes its discount away too.
func TestRule_RG06_WalkInDiscountDropsOnUpdate(t *testing.T) {
	e := newRegEnv(t, nil)
	r := e.walkIn(t, "w", seat(e.items[0], 1), seat(e.items[1], 1))
	require.EqualValues(t, 100, r.Registration.DiscountAmount)
	v, err := e.events.UpdateWalkInRegistration(e.orgCtx, r.Registration.ID, walkInInput("w", seat(e.items[0], 1)))
	require.NoError(t, err)
	assert.Zero(t, v.Registration.DiscountAmount)
	assert.EqualValues(t, 300, v.Subtotal)
	assert.EqualValues(t, 300, v.Summary.Payable)
	assert.EqualValues(t, 300, v.Summary.Difference)
	var stored int64
	require.NoError(t, e.db.Raw(`SELECT discount_amount FROM registrations WHERE id = ?`, r.Registration.ID).Scan(&stored).Error)
	assert.Zero(t, stored)
}

// The money of the event includes what walk-ins owe and paid.
func TestRule_PY15_PaymentTotals_WalkIn(t *testing.T) {
	e := newRegEnv(t, nil)
	_, ctx := e.member(t)
	member := e.register(t, ctx, seat(e.items[0], 1)).Registration
	walkIn := e.walkIn(t, "w", seat(e.items[0], 1)).Registration
	for _, id := range []string{member.ID, walkIn.ID} {
		_, err := e.events.AddRegistrationPayment(e.orgCtx, id, e.regCash(300))
		require.NoError(t, err)
	}
	got := e.list(t, e.orgCtx, service.ListRegistrationsInput{})
	assert.Equal(t, payment.Tally{ConfirmedAmount: 600, PayableTotal: 600}, got.PaymentTotals)
}

// The managed list's registration count includes walk-ins.
func TestRule_RG21_ManagedListCountsWalkIns(t *testing.T) {
	e := newRegEnv(t, nil)
	_, ctx := e.member(t)
	e.register(t, ctx, seat(e.items[0], 1))
	e.walkIn(t, "w", seat(e.items[0], 1))
	managed, _, err := e.events.ListManagerEvents(e.orgCtx, false, 0, 0)
	require.NoError(t, err)
	require.Len(t, managed, 1)
	assert.Equal(t, 2, managed[0].RegistrationCount)
}

// A name has no control characters and something to see; a note keeps its
// line breaks but no other control characters. A NUL would reach PostgreSQL.
func TestRule_RG21_WalkInNameCharacters(t *testing.T) {
	e := newRegEnv(t, nil)
	r := e.walkIn(t, "w", seat(e.items[1], 1)).Registration
	before := e.allRows(t, e.evID)
	in := func(name, note string) service.WalkInInput {
		v := walkInInput(name, seat(e.items[1], 1))
		v.Note = note
		return v
	}
	for name, bad := range map[string]service.WalkInInput{
		"NUL in the name":        in("a\x00b", ""),
		"line break in the name": in("a\nb", ""),
		"DEL in the name":        in("a\x7f", ""),
		"C1 in the name":         in("a\u0085b", ""),
		"zero-width spaces only": in("\u200b\u200c\u200d", ""),
		"BOM only":               in("\ufeff", ""),
		"spaces and zero-width":  in(" \u200b \u200b ", ""),
		"Hangul fillers only":    in("\u3164\u115f\u1160\uffa0", ""),
		"blank braille only":     in("\u2800", ""),
		"line separator":         in("a\u2028b", ""),
		"paragraph separator":    in("a\u2029b", ""),
		"NUL in the note":        in("a", "x\x00"),
		"escape in the note":     in("a", "x\x1by"),
	} {
		_, err := e.events.AddWalkInRegistration(e.orgCtx, e.evID, bad)
		assert.ErrorIs(t, err, service.ErrInvalidArgument, "add: "+name)
		_, err = e.events.UpdateWalkInRegistration(e.orgCtx, r.ID, bad)
		assert.ErrorIs(t, err, service.ErrInvalidArgument, "update: "+name)
	}
	assert.Equal(t, before, e.allRows(t, e.evID))

	// A joiner inside a visible name stays, and so do a note's line breaks.
	v, err := e.events.UpdateWalkInRegistration(e.orgCtx, r.ID, in("👩\u200d🍳", "一\r\n二\t三"))
	require.NoError(t, err)
	assert.Equal(t, "👩\u200d🍳", v.Registration.WalkInName)
	assert.Equal(t, "一\r\n二\t三", v.Registration.Note)
}
