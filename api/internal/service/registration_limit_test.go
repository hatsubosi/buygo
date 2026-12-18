package service_test

import (
	"math"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/hatsubosi/buygo/api/internal/domain/event"
	"github.com/hatsubosi/buygo/api/internal/domain/money"
	"github.com/hatsubosi/buygo/api/internal/service"
)

// adjustReg is a manager's AdjustRegistration for the member, with a contact
// so that it creates the registration when there is none.
func (e *regEnv) adjustReg(userID string, items ...service.RegistrationItemInput) error {
	in := e.adjust(userID, items...)
	in.Contact = &lineContact
	_, err := e.events.AdjustRegistration(e.orgCtx, in)
	return err
}

// RG-16: one item of a registration holds at most 100,000 seats, however
// the quantity is set.
func TestRule_RG16_ItemQuantityBounded(t *testing.T) {
	e := newRegEnv(t, func(in *service.EventInput) {
		in.Items[1].Price = 1
		in.Items[0].Price = money.MaxAmount
		in.Items[0].AllowMultiple = true
		in.Items[0].MaxParticipants = nil
	})
	cheap, dear := e.items[1], e.items[0]

	u, ctx := e.member(t)
	v := e.register(t, ctx, seat(cheap, event.MaxItemQuantity))
	assert.EqualValues(t, 100_000, v.Subtotal, "100,000 is accepted")

	_, _, err := e.events.SaveMyRegistration(ctx, e.registration(seat(cheap, event.MaxItemQuantity+1)))
	assert.ErrorIs(t, err, service.ErrInvalidArgument, "100,001 is refused")
	assert.ErrorContains(t, err, "100,000")
	assert.Equal(t, event.MaxItemQuantity, e.seats(t, cheap.ID), "the registration is unchanged")

	assert.ErrorIs(t, e.adjustReg(u.ID, seat(cheap, event.MaxItemQuantity+1)), service.ErrInvalidArgument,
		"the manager's edit is bound too")
	assert.Equal(t, event.MaxItemQuantity, e.seats(t, cheap.ID))

	other, octx := e.member(t)
	_, _, err = e.events.SaveMyRegistration(octx, e.registration(seat(cheap, math.MaxInt32), seat(dear, math.MaxInt32)))
	assert.ErrorIs(t, err, service.ErrInvalidArgument)
	assert.ErrorIs(t, e.adjustReg(other.ID, seat(cheap, math.MaxInt32), seat(dear, math.MaxInt32)), service.ErrInvalidArgument)
	assert.Equal(t, 1, e.registrationCount(t, e.evID), "no registration was made for them")
}

// RG-17: the total of one registration is at most money.MaxAmount, after
// any save.
func TestRule_RG17_RegistrationTotalBounded(t *testing.T) {
	e := newRegEnv(t, func(in *service.EventInput) {
		in.Items[1].Price = money.MaxAmount
		in.Items[1].MaxParticipants = nil
	})
	small, dear := e.items[0], e.items[1] // 300 and 1,000,000,000

	u, ctx := e.member(t)
	v := e.register(t, ctx, seat(dear, 1))
	assert.EqualValues(t, money.MaxAmount, v.Subtotal, "exactly the limit is accepted")

	_, _, err := e.events.SaveMyRegistration(ctx, e.registration(seat(dear, 2)))
	assert.ErrorIs(t, err, service.ErrInvalidArgument, "more of the same item")
	assert.ErrorContains(t, err, "1,000,000,000")
	_, _, err = e.events.SaveMyRegistration(ctx, e.registration(seat(dear, 1), seat(small, 1)))
	assert.ErrorIs(t, err, service.ErrInvalidArgument, "one more item, 300 over")
	assert.Equal(t, 1, e.seats(t, dear.ID), "the registration is unchanged")
	assert.Equal(t, 0, e.seats(t, small.ID))

	assert.ErrorIs(t, e.adjustReg(u.ID, seat(dear, 1), seat(small, 1)), service.ErrInvalidArgument,
		"the manager's edit is bound too")
	assert.Equal(t, 0, e.seats(t, small.ID))

	other, octx := e.member(t)
	_, _, err = e.events.SaveMyRegistration(octx, e.registration(seat(dear, 5)))
	assert.ErrorIs(t, err, service.ErrInvalidArgument)
	require.ErrorIs(t, e.adjustReg(other.ID, seat(dear, 5)), service.ErrInvalidArgument)
	assert.Equal(t, 1, e.registrationCount(t, e.evID))
}
