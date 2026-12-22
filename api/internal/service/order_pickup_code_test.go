package service_test

import (
	"context"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/hatsubosi/buygo/api/internal/domain/user"
	"github.com/hatsubosi/buygo/api/internal/service"
	"github.com/hatsubosi/buygo/api/internal/testutil/fixtures"
)

// pickupCode reads the order's code straight from the table.
func (sh *shop) pickupCode(t *testing.T, orderID string) string {
	t.Helper()
	var code string
	require.NoError(t, sh.db.Raw(`SELECT pickup_code FROM orders WHERE id = ?`, orderID).Scan(&code).Error)
	return code
}

// QR-03: every order gets its own random code when it is created, by the
// member or by a manager, and nothing changes it afterwards. Which responses
// carry it is the handler's converter.
func TestRule_QR03_PickupCodeOnlyToOwner(t *testing.T) {
	sh := newShop(t)
	_, ctx := sh.buyer(t)
	v := sh.save(t, ctx, sh.order(want(sh.s, 1)))
	code := v.Order.PickupCode
	assert.GreaterOrEqual(t, len(code), 22)
	assert.Equal(t, code, sh.pickupCode(t, v.Order.ID))

	// A manager creates an order for someone else: it has a code too.
	u, uctx := sh.buyer(t)
	made, _ := sh.mustAdjust(t, u, &lineContact, want(sh.m, 1))
	assert.GreaterOrEqual(t, len(made.Order.PickupCode), 22)
	assert.NotEqual(t, code, made.Order.PickupCode, "one per order")

	// Never changes: the member's saves, the manager's adjustment.
	again := sh.save(t, ctx, sh.change(want(sh.s, 2)))
	assert.Equal(t, code, again.Order.PickupCode)
	owner := again.Order.UserID
	_, _, err := sh.svc.AdjustOrder(sh.orgCtx, service.AdjustOrderInput{GroupBuyID: sh.gb.ID, UserID: owner,
		Items: []service.DesiredQuantity{want(sh.s, 3)}, Contact: &lineContact})
	require.NoError(t, err)
	assert.Equal(t, code, sh.pickupCode(t, v.Order.ID))

	got, err := sh.svc.GetMyGroupBuyOrder(ctx, sh.gb.ID)
	require.NoError(t, err)
	assert.Equal(t, code, got.Order.PickupCode)
	mine, _, err := sh.svc.GetMyOrders(uctx, 0, 0)
	require.NoError(t, err)
	require.Len(t, mine, 1)
	assert.Equal(t, made.Order.PickupCode, mine[0].Order.PickupCode)
}

// QR-04 and AZ-01: only the people who run the order's group buy find it by
// its code; an unknown code and a caller who does not run that group buy get
// the very same NotFound, so a code says nothing to someone who guesses it.
func TestRule_QR04_LookupByCodeManagersOnly(t *testing.T) {
	sh := newShop(t)
	_, ownerCtx := sh.buyer(t)
	o := sh.save(t, ownerCtx, sh.order(want(sh.s, 1))).Order
	code := o.PickupCode
	require.NotEmpty(t, code)

	manager := fixtures.User(t, sh.db, "qr-manager", user.RoleUser)
	fixtures.GroupBuyManager(t, sh.db, sh.gb.ID, manager.ID)
	admin := fixtures.User(t, sh.db, "qr-admin", user.RoleSysAdmin)
	// Runs a group buy of their own, not this one.
	elsewhere := newShopIn(t, sh.db, "elsewhere")
	_, member := sh.buyer(t)

	find := func(ctx context.Context, code string) (string, string, error) {
		return sh.svc.GetOrderByPickupCode(ctx, code)
	}
	found := func(when string) {
		for name, ctx := range map[string]context.Context{
			"creator": sh.orgCtx, "manager": fixtures.AuthContext(manager), "sysadmin": fixtures.AuthContext(admin),
		} {
			gbID, orderID, err := find(ctx, code)
			require.NoError(t, err, name+" "+when)
			assert.Equal(t, sh.gb.ID, gbID, name+" "+when)
			assert.Equal(t, o.ID, orderID, name+" "+when)
		}
	}
	found("while open")

	// Everyone else, and a code nobody has: one error, same text.
	_, _, want := find(sh.orgCtx, "no-such-code-no-such-code")
	require.ErrorIs(t, want, service.ErrNotFound)
	for name, c := range map[string]struct {
		ctx  context.Context
		code string
	}{
		"another group buy's manager": {elsewhere.orgCtx, code},
		"the order's owner":           {ownerCtx, code},
		"ordinary member":             {member, code},
		"empty code":                  {sh.orgCtx, ""},
		"unknown code":                {fixtures.AuthContext(admin), "AAAAAAAAAAAAAAAAAAAAAA"},
	} {
		gbID, orderID, err := find(c.ctx, c.code)
		require.ErrorIs(t, err, service.ErrNotFound, name)
		assert.Equal(t, want.Error(), err.Error(), name)
		assert.Equal(t, want, err, name, "one shared error value")
		assert.Empty(t, gbID+orderID, name)
	}

	// Not signed in is a different question, answered before any lookup.
	for _, c := range []string{code, "no-such-code-no-such-code", ""} {
		_, _, err := find(context.Background(), c)
		assert.ErrorIs(t, err, service.ErrUnauthorized, c)
	}

	// An archived group buy can still be read.
	sh.setStatus(t, "archived")
	found("archived")
}
