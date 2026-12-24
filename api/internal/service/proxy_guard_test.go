package service_test

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/hatsubosi/buygo/api/internal/domain/domainerr"
	"github.com/hatsubosi/buygo/api/internal/service"
	"github.com/hatsubosi/buygo/api/internal/testutil/fixtures"
)

// ownLine gives the member one of the snack and qty of their own proposed
// product, as the manager, and returns the order ID and the product's spec.
func (sh *shop) ownLine(t *testing.T, qty int) (member context.Context, orderID string, mine service.DesiredQuantity) {
	t.Helper()
	u, ctx := sh.buyer(t)
	p := sh.proposed(t, "mine", u.ID)
	sh.save(t, ctx, sh.order(want(sh.snack, 1)))
	v, _ := sh.mustAdjust(t, u, nil, want(p.Specs[0], qty))
	return ctx, v.Order.ID, want(p.Specs[0], qty)
}

func TestRule_PX16_MemberCannotRaiseOwnProposedLine(t *testing.T) {
	sh := newShop(t)
	ctx, orderID, mine := sh.ownLine(t, 2)
	with := func(n int) service.DesiredQuantity { return service.DesiredQuantity{SpecID: mine.SpecID, Quantity: n} }
	raise := func(n int, items ...service.DesiredQuantity) {
		t.Helper()
		before := sh.quantities(t, orderID)
		_, _, err := sh.svc.SaveMyOrder(ctx, sh.change(append(items, with(n))...))
		require.ErrorIs(t, err, service.ErrFailedPrecondition)
		assert.Contains(t, err.Error(), "提出的商品不能自己加量，要加請再提一筆")
		assert.Equal(t, before, sh.quantities(t, orderID), "nothing changed")
	}
	raise(3, want(sh.s, 1))
	// Unchanged is fine, and so is less, down to none; the rest of the order
	// is the member's to raise as ever.
	sh.save(t, ctx, sh.change(with(2), want(sh.snack, 2)))
	sh.save(t, ctx, sh.change(with(1)))
	raise(2)
	sh.save(t, ctx, sh.change(with(0)))
	raise(1)
	// Nor after the whole order was cancelled.
	_, cancelled, err := sh.svc.SaveMyOrder(ctx, sh.change(want(sh.snack, 0)))
	require.NoError(t, err)
	require.True(t, cancelled)
	_, _, err = sh.svc.SaveMyOrder(ctx, sh.order(with(1)))
	require.ErrorIs(t, err, service.ErrFailedPrecondition)
	assert.Zero(t, sh.orderCount(t))
}

func TestRule_PX16_ManagerCan(t *testing.T) {
	sh := newShop(t)
	_, orderID, mine := sh.ownLine(t, 1)
	var userID string
	require.NoError(t, sh.db.Raw(`SELECT user_id FROM orders WHERE id = ?`, orderID).Scan(&userID).Error)
	adjust := func(n int) {
		t.Helper()
		_, _, err := sh.svc.AdjustOrder(sh.orgCtx, service.AdjustOrderInput{GroupBuyID: sh.gb.ID, UserID: userID,
			Items: []service.DesiredQuantity{{SpecID: mine.SpecID, Quantity: n}}})
		require.NoError(t, err)
		assert.Equal(t, n, sh.quantityOf(t, orderID, mine.SpecID))
	}
	adjust(4)
	adjust(2)
	adjust(0)
	adjust(3)
}

func TestRule_PX20_OthersProposedSpecLooksMissing(t *testing.T) {
	sh := newShop(t)
	a, aCtx := sh.buyer(t)
	b, bCtx := sh.buyer(t)
	p := sh.proposed(t, "a's", a.ID)
	spec := p.Specs[0]
	missing := service.DesiredQuantity{SpecID: fixtures.ID("no-spec"), Quantity: 1}
	theirs := want(spec, 1)

	same := func(name string, call func(ctx context.Context, item service.DesiredQuantity) error, ctx context.Context) {
		t.Helper()
		ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
		defer cancel()
		wantErr := call(ctx, missing)
		require.ErrorIs(t, wantErr, domainerr.ErrNotFound, name)
		got := call(ctx, theirs)
		require.ErrorIs(t, got, domainerr.ErrNotFound, name)
		assert.Equal(t, wantErr, got, name) // same code, message and details
	}
	save := func(ctx context.Context, item service.DesiredQuantity) error {
		_, _, err := sh.svc.SaveMyOrder(ctx, sh.order(item))
		return err
	}
	adjustB := func(ctx context.Context, item service.DesiredQuantity) error {
		_, _, err := sh.svc.AdjustOrder(ctx, service.AdjustOrderInput{GroupBuyID: sh.gb.ID, UserID: b.ID,
			Contact: &lineContact, Items: []service.DesiredQuantity{item}})
		return err
	}
	same("b saves", save, bCtx)
	same("b reads it as zero", func(ctx context.Context, item service.DesiredQuantity) error {
		item.Quantity = 0
		_, _, err := sh.svc.SaveMyOrder(ctx, sh.order(item, want(sh.snack, 1)))
		return err
	}, bCtx)
	same("the manager adjusts b", adjustB, sh.orgCtx)
	// The order's owner decides, not the caller: the creator's own order may
	// not hold it either.
	same("the creator saves", save, sh.orgCtx)
	assert.Zero(t, sh.orderCount(t))

	// It does not lock the row: a transaction holding it delays nobody else.
	tx := sh.db.Begin()
	require.NoError(t, tx.Error)
	defer tx.Rollback()
	var held string
	require.NoError(t, tx.Raw(`SELECT id FROM product_specs WHERE id = ? FOR UPDATE`, spec.ID).Scan(&held).Error)
	require.Equal(t, spec.ID, held)
	ctx, cancel := context.WithTimeout(bCtx, 3*time.Second)
	defer cancel()
	require.ErrorIs(t, save(ctx, theirs), domainerr.ErrNotFound)
	require.NoError(t, tx.Rollback().Error)

	// The proposer orders it, and the manager adjusts their order.
	_, _, err := sh.svc.AdjustOrder(sh.orgCtx, service.AdjustOrderInput{GroupBuyID: sh.gb.ID, UserID: a.ID,
		Contact: &lineContact, Items: []service.DesiredQuantity{theirs}})
	require.NoError(t, err)
	sh.save(t, aCtx, sh.order(theirs))
}

func TestRule_PX21_ProposedProductWriteDoesNotRevealIt(t *testing.T) {
	sh := newShop(t)
	a, aCtx := sh.buyer(t)
	_, bCtx := sh.buyer(t)
	outsider := fixtures.User(t, sh.db, "outsider", "organizer")
	p := sh.proposed(t, "a's", a.ID)
	in := service.ProductInput{Name: "taken", PriceOriginal: "1"}
	calls := map[string]func(ctx context.Context, id string) error{
		"update": func(ctx context.Context, id string) error {
			_, err := sh.svc.UpdateProduct(ctx, id, in, nil)
			return err
		},
		"delete": func(ctx context.Context, id string) error { return sh.svc.DeleteProduct(ctx, id) },
		"convert": func(ctx context.Context, id string) error {
			_, err := sh.svc.ConvertProposedProduct(ctx, id)
			return err
		},
	}
	read := func() []string {
		var out []string
		require.NoError(t, sh.db.Raw(`SELECT name || ' ' || price_original FROM products WHERE id = ?`, p.ID).Scan(&out).Error)
		return out
	}
	before := read()
	for name, call := range calls {
		for who, ctx := range map[string]context.Context{"member": bCtx, "organizer": fixtures.AuthContext(outsider)} {
			wantErr := call(ctx, fixtures.ID("no-product"))
			require.ErrorIs(t, wantErr, service.ErrNotFound, "%s by %s", name, who)
			got := call(ctx, p.ID)
			require.ErrorIs(t, got, service.ErrNotFound, "%s by %s", name, who)
			assert.Equal(t, wantErr.Error(), got.Error(), "%s by %s", name, who)
		}
		require.ErrorIs(t, call(aCtx, p.ID), service.ErrPermissionDenied, "%s by the proposer", name)
	}
	assert.Equal(t, before, read())
	require.NoError(t, calls["update"](sh.orgCtx, p.ID))
	require.NoError(t, calls["delete"](sh.orgCtx, p.ID))
	assert.Empty(t, read())
}
