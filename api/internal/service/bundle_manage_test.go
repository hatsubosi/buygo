package service_test

import (
	"context"
	"fmt"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/hatsubosi/buygo/api/internal/domain/domainerr"
	"github.com/hatsubosi/buygo/api/internal/domain/groupbuy"
	"github.com/hatsubosi/buygo/api/internal/domain/user"
	"github.com/hatsubosi/buygo/api/internal/service"
	"github.com/hatsubosi/buygo/api/internal/testutil/fixtures"
	"github.com/hatsubosi/buygo/api/internal/testutil/pgtest"
)

// appoint has the organizer open a bundle for u, with a contact.
func (sh *boxShop) appoint(userID string) (string, error) {
	id := uuid.NewString()
	_, err := sh.svc.OpenBundle(sh.orgCtx, service.OpenBundleInput{ID: id, ProductID: sh.p.ID, UserID: userID, Contact: &lineContact})
	return id, err
}

func (sh *boxShop) list(t *testing.T, ctx context.Context) []*service.BundleView {
	t.Helper()
	views, total, err := sh.svc.ListBundles(ctx, service.ListBundlesInput{GroupBuyID: sh.gb.ID})
	require.NoError(t, err)
	require.Len(t, views, total)
	return views
}

func (sh *boxShop) count(t *testing.T, sql string, args ...any) int {
	t.Helper()
	var n int
	require.NoError(t, sh.db.Raw(sql, args...).Scan(&n).Error)
	return n
}

// snapshot is every bundle, order and line of the database.
func (sh *boxShop) snapshot(t *testing.T) []string {
	t.Helper()
	var out []string
	require.NoError(t, sh.db.Raw(`SELECT b::text FROM bundles b UNION ALL SELECT o::text FROM orders o
		UNION ALL SELECT i::text FROM order_items i ORDER BY 1`).Scan(&out).Error)
	return out
}

func TestRule_BD12_ManagerAppointsAnOwner(t *testing.T) {
	sh := newBoxShop(t, func(in *service.ProductInput) { in.Bundle.Opening = groupbuy.BundleOpeningManagers })
	u, ctx := sh.buyer(t)
	id := uuid.NewString()
	in := service.OpenBundleInput{ID: id, ProductID: sh.p.ID, UserID: u.ID}

	_, err := sh.svc.OpenBundle(sh.orgCtx, in)
	require.ErrorIs(t, err, domainerr.ErrInvalidArgument, "no order and no contact")
	assert.Zero(t, sh.orderCount(t))

	in.Contact = &lineContact
	v, err := sh.svc.OpenBundle(sh.orgCtx, in)
	require.NoError(t, err)
	assert.Equal(t, []bundleState{{ID: id, Number: 1, OwnerID: u.ID}}, sh.bundles(t))
	assert.Equal(t, u.ID, v.Owner.UserID)
	assert.Equal(t, 3, v.Unclaimed)
	assert.Empty(t, sh.held(t, id), "nobody has to claim first")
	assert.Equal(t, 1, sh.orderCount(t), "BD-13")

	// A retry is the same bundle; the order's contact stays the member's.
	in.Contact = &service.ContactInput{Platform: "line", Handle: "@other"}
	again, err := sh.svc.OpenBundle(sh.orgCtx, in)
	require.NoError(t, err)
	assert.Equal(t, id, again.Bundle.ID)
	require.Len(t, sh.bundles(t), 1)
	assert.Equal(t, 1, sh.count(t, `SELECT count(*) FROM orders WHERE user_id = ? AND contact_handle = '@buyer'`, u.ID))

	// Someone else's ID is a conflict; themselves need no claim either.
	other, _ := sh.buyer(t)
	_, err = sh.svc.OpenBundle(sh.orgCtx, service.OpenBundleInput{ID: id, ProductID: sh.p.ID, UserID: other.ID, Contact: &lineContact})
	requireReason(t, err, domainerr.ErrAborted, domainerr.ReasonConflict)
	assert.Equal(t, 1, sh.orderCount(t), "nothing is left of the refused one")
	_, err = sh.appoint(sh.org.ID)
	require.NoError(t, err)

	// An appointed owner may hold nothing (BD-20).
	require.NoError(t, sh.member(ctx, claim(id, sh.a, 1)))
	require.NoError(t, sh.member(ctx, claim(id, sh.a, 0)))

	suspended := fixtures.User(t, sh.db, "suspended", user.RoleUser)
	require.NoError(t, sh.db.Exec(`UPDATE users SET suspended_at = now() WHERE id = ?`, suspended.ID).Error)
	_, err = sh.appoint(suspended.ID)
	require.ErrorIs(t, err, domainerr.ErrFailedPrecondition)
	_, err = sh.appoint(uuid.NewString())
	require.ErrorIs(t, err, service.ErrNotFound)
	// A deleted user is gone, whether or not an order of theirs is left.
	leftOrder, leftCtx := sh.buyer(t)
	sh.save(t, leftCtx, sh.order(want(sh.snack, 1)))
	for name, deleted := range map[string]*user.User{
		"no order":      fixtures.User(t, sh.db, "deleted", user.RoleUser),
		"an order left": leftOrder,
	} {
		require.NoError(t, sh.db.Exec(`UPDATE users SET display_name = '已刪除的使用者', email = NULL, notify_activity = false,
			notify_deadline = false, deleted_at = now() WHERE id = ?`, deleted.ID).Error)
		_, err = sh.appoint(deleted.ID)
		require.ErrorIs(t, err, service.ErrNotFound, "a deleted user, %s", name)
	}

	_, err = sh.svc.OpenBundle(sh.orgCtx, service.OpenBundleInput{ID: uuid.NewString(), ProductID: sh.snack.ProductID, UserID: u.ID})
	require.ErrorIs(t, err, domainerr.ErrInvalidArgument, "not a bundle")

	for range 2 {
		_, err = sh.appoint(other.ID)
		require.NoError(t, err)
	}
	_, err = sh.appoint(other.ID)
	requireReason(t, err, domainerr.ErrResourceExhausted, domainerr.ReasonBundleLimit)
	require.Len(t, sh.bundles(t), 4)

	sh.setStatus(t, "closed")
	_, err = sh.appoint(u.ID)
	requireReason(t, err, domainerr.ErrFailedPrecondition, domainerr.ReasonNotOpen)
}

func TestRule_BD21_OwnerCancelsWhileAlone(t *testing.T) {
	sh := newBoxShop(t)
	u, ctx := sh.buyer(t)
	_, friend := sh.buyer(t)
	first := sh.openBy(t, ctx, want(sh.a, 2), want(sh.b, 1))
	second := sh.openBy(t, ctx, want(sh.a, 1))
	require.NoError(t, sh.member(friend, claim(second, sh.b, 1)))

	_, _, err := sh.svc.CancelMyBundle(friend, first)
	require.ErrorIs(t, err, service.ErrPermissionDenied, "not the owner")
	_, _, err = sh.svc.CancelMyBundle(sh.orgCtx, first)
	require.ErrorIs(t, err, service.ErrPermissionDenied, "nor is the organizer")
	_, _, err = sh.svc.CancelMyBundle(ctx, second)
	requireReason(t, err, domainerr.ErrFailedPrecondition, domainerr.ReasonBundleOwner)
	require.Len(t, sh.bundles(t), 2)
	assert.Equal(t, holds(u.ID, "A×2", "B×1"), sh.held(t, first))

	v, cancelled, err := sh.svc.CancelMyBundle(ctx, first)
	require.NoError(t, err)
	require.False(t, cancelled)
	assert.Empty(t, sh.held(t, first))
	require.Len(t, sh.bundles(t), 1)
	require.Len(t, v.Order.Items, 1)
	require.Len(t, v.Order.OwnedBundles, 1)
	_, _, err = sh.svc.CancelMyBundle(ctx, first)
	require.ErrorIs(t, err, service.ErrNotFound)

	sh.settle(t, second)
	_, _, err = sh.svc.CancelMyBundle(ctx, second)
	requireReason(t, err, domainerr.ErrFailedPrecondition, domainerr.ReasonBundleSettled)
	require.NoError(t, sh.db.Exec(`UPDATE bundles SET settled_at = NULL`).Error)
	require.NoError(t, sh.member(friend, claim(second, sh.b, 0)))

	// The last thing in the order takes the order with it, under OR-12.
	paid := sh.addPayment(t, ctx, v.Order.ID, cash(5))
	require.NoError(t, sh.db.Exec(`UPDATE payments SET status = 'confirmed', confirmed_at = now() WHERE order_id = ?`, paid.Order.ID).Error)
	_, _, err = sh.svc.CancelMyBundle(ctx, second)
	requireReason(t, err, domainerr.ErrFailedPrecondition, domainerr.ReasonHasConfirmedPayment)
	require.Len(t, sh.bundles(t), 1, "nothing at all is written")
	assert.Equal(t, holds(u.ID, "A×1"), sh.held(t, second))
	require.NoError(t, sh.db.Exec(`UPDATE payments SET status = 'pending', confirmed_at = NULL`).Error)

	sh.setStatus(t, "closed")
	_, _, err = sh.svc.CancelMyBundle(ctx, second)
	requireReason(t, err, domainerr.ErrFailedPrecondition, domainerr.ReasonNotOpen)
	sh.setStatus(t, "open")
	v, cancelled, err = sh.svc.CancelMyBundle(ctx, second)
	require.NoError(t, err)
	assert.True(t, cancelled)
	assert.Nil(t, v)
	assert.Empty(t, sh.bundles(t))
	assert.Zero(t, sh.count(t, `SELECT count(*) FROM orders WHERE user_id = ?`, u.ID))
}

func TestRule_BD40_AdjustOnlyBeforeSettle(t *testing.T) {
	sh := newBoxShop(t)
	_, ctx := sh.buyer(t)
	id := sh.openBy(t, ctx, want(sh.a, 1))
	u, _ := sh.buyer(t)
	adjust := func(qty int) error {
		_, _, err := sh.svc.AdjustOrder(sh.orgCtx, service.AdjustOrderInput{GroupBuyID: sh.gb.ID, UserID: u.ID,
			Items: []service.DesiredQuantity{claim(id, sh.a, qty)}, Contact: &lineContact})
		return err
	}
	require.NoError(t, adjust(1))
	assert.Contains(t, sh.held(t, id), u.ID+":A×1")

	sh.setStatus(t, "closed")
	requireReason(t, adjust(0), domainerr.ErrFailedPrecondition, domainerr.ReasonNotOpen)
	require.NoError(t, adjust(1), "nothing changes")
	sh.setStatus(t, "open")
	sh.settle(t, id)
	requireReason(t, adjust(0), domainerr.ErrFailedPrecondition, domainerr.ReasonBundleSettled)
	assert.Contains(t, sh.held(t, id), u.ID+":A×1")

	// Nor can what fell to the owner be taken away as their claim.
	require.NoError(t, sh.db.Exec(`UPDATE bundles SET settled_at = NULL`).Error)
	require.NoError(t, sh.db.Exec(`UPDATE order_items SET bundle_fallback = true WHERE bundle_id = ?
		AND order_id = (SELECT id FROM orders WHERE user_id = ?)`, id, u.ID).Error)
	require.NoError(t, adjust(0))
	assert.Contains(t, sh.held(t, id), u.ID+":A×1")
}

func TestRule_BD43_NamesForSignedInReaders(t *testing.T) {
	sh := newBoxShop(t)
	owner, ctx := sh.buyer(t)
	id := sh.openBy(t, ctx, want(sh.a, 1))
	friend, friendCtx := sh.buyer(t)
	sh.clk.Advance(time.Second) // shares are listed by when they were claimed
	require.NoError(t, sh.member(friendCtx, claim(id, sh.a, 1)))
	_, stranger := sh.buyer(t)

	seen := sh.list(t, stranger)
	require.Len(t, seen, 1)
	v := seen[0]
	assert.Equal(t, service.BundlePerson{DisplayName: owner.DisplayName}, v.Owner)
	assert.Equal(t, 1, v.Unclaimed)
	require.Len(t, v.Pieces, 2)
	assert.Equal(t, []any{sh.a.ID, 2, 0}, []any{v.Pieces[0].SpecID, v.Pieces[0].Total, v.Pieces[0].Unclaimed})
	assert.Equal(t, []service.BundleShare{
		{Person: service.BundlePerson{DisplayName: owner.DisplayName}, Quantity: 1},
		{Person: service.BundlePerson{DisplayName: friend.DisplayName}, Quantity: 1},
	}, v.Pieces[0].Shares)
	assert.Equal(t, []any{sh.b.ID, 1, 1}, []any{v.Pieces[1].SpecID, v.Pieces[1].Total, v.Pieces[1].Unclaimed})

	mine := sh.list(t, friendCtx)[0]
	assert.True(t, mine.Pieces[0].Shares[1].Person.Me)
	assert.False(t, mine.Owner.Me)

	managed := sh.list(t, sh.orgCtx)[0]
	assert.Equal(t, owner.ID, managed.Owner.UserID)
	assert.NotEmpty(t, managed.Owner.OrderID)
	share := managed.Pieces[0].Shares[1]
	assert.Equal(t, []any{friend.ID, groupbuy.OrderItemStatusUnordered, int64(250), int64(250)},
		[]any{share.Person.UserID, share.Status, *share.UnitPrice, *share.Amount})
	assert.NotEmpty(t, share.ItemID)

	require.NoError(t, sh.db.Exec(`UPDATE users SET display_name = '已刪除的使用者', email = NULL, notify_activity = false,
		notify_deadline = false, deleted_at = now() WHERE id = ?`, friend.ID).Error)
	assert.Equal(t, "已刪除的使用者", sh.list(t, stranger)[0].Pieces[0].Shares[1].Person.DisplayName)

	_, _, err := sh.svc.ListBundles(context.Background(), service.ListBundlesInput{GroupBuyID: sh.gb.ID})
	require.ErrorIs(t, err, service.ErrUnauthorized)

	// Who cannot read the group buy gets nothing; an archived one stays
	// readable to those with an order.
	for _, st := range []string{"draft", "archived"} {
		sh.setStatus(t, st)
		_, _, err = sh.svc.ListBundles(stranger, service.ListBundlesInput{GroupBuyID: sh.gb.ID})
		require.ErrorIs(t, err, service.ErrNotFound, st)
	}
	require.Len(t, sh.list(t, ctx), 1)
}

func TestRule_BD45_AmountsOnlyForOwnerAndManagers(t *testing.T) {
	sh := newBoxShop(t)
	owner, ctx := sh.buyer(t)
	id := sh.openBy(t, ctx, want(sh.a, 1))
	_, friend := sh.buyer(t)
	require.NoError(t, sh.member(friend, claim(id, sh.a, 1)))
	_, stranger := sh.buyer(t)

	money := func(ctx context.Context) []any {
		v := sh.list(t, ctx)[0]
		return []any{v.Money, v.ClaimedAmount, v.FallAmount, v.OwnerTotal}
	}
	assert.Equal(t, []any{true, int64(250), int64(125), int64(375)}, money(ctx))
	assert.Equal(t, []any{true, int64(250), int64(125), int64(375)}, money(sh.orgCtx))
	assert.Equal(t, []any{false, int64(0), int64(0), int64(0)}, money(friend))
	before := sh.list(t, stranger)

	// Whether the owner is a VIP does not show to anyone else.
	_, _, err := sh.svc.SetGroupBuyVipRate(sh.orgCtx, sh.gb.ID, "0.2")
	require.NoError(t, err)
	require.NoError(t, sh.svc.AddGroupBuyVip(sh.orgCtx, sh.gb.ID, owner.ID))
	assert.Equal(t, before, sh.list(t, stranger))
	assert.NotEqual(t, []any{true, int64(250), int64(125), int64(375)}, money(ctx))
}

// The owner's amounts are of one moment: read while the owner, alone in the
// bundle, moves a claim between one and two, they are always those of one of
// the two states, never a total that did not exist.
func TestRule_BD45_OwnerAmountsNeverMixTwoMoments(t *testing.T) {
	sh := newBoxShop(t)
	_, ctx := sh.buyer(t)
	id := sh.openBy(t, ctx, want(sh.a, 1))
	pgtest.FailOnDeadlock(t, sh.db)

	stop := make(chan struct{})
	writer := make(chan error, 1)
	go func() {
		for qty := 2; ; qty = 3 - qty {
			select {
			case <-stop:
				writer <- nil
				return
			default:
			}
			if err := sh.member(ctx, claim(id, sh.a, qty)); err != nil {
				writer <- err
				return
			}
		}
	}()
	real := [][3]int64{{250, 375, 625}, {500, 125, 625}}
	seen := map[[3]int64]int{}
	for range 1000 {
		views, _, err := sh.svc.ListBundles(ctx, service.ListBundlesInput{GroupBuyID: sh.gb.ID})
		require.NoError(t, err)
		require.Len(t, views, 1)
		seen[[3]int64{views[0].ClaimedAmount, views[0].FallAmount, views[0].OwnerTotal}]++
	}
	close(stop)
	require.NoError(t, <-writer)
	for got, n := range seen {
		assert.Contains(t, real, got, "%d reads of claimed, fallen and total", n)
	}
	assert.Len(t, seen, len(real), "the claim moved while it was read")
}

func TestRule_BD46_BundleOfAnotherGroupBuy(t *testing.T) {
	sh := newBoxShop(t)
	_, ctx := sh.buyer(t)
	sh.openBy(t, ctx, want(sh.a, 1))
	other := addBox(t, newShopIn(t, sh.db, "other"))
	for _, productID := range []string{other.p.ID, sh.snack.ProductID, uuid.NewString()} {
		_, _, err := sh.svc.ListBundles(ctx, service.ListBundlesInput{GroupBuyID: sh.gb.ID, ProductID: productID})
		require.ErrorIs(t, err, service.ErrNotFound)
	}
	views, total, err := sh.svc.ListBundles(ctx, service.ListBundlesInput{GroupBuyID: other.gb.ID})
	require.NoError(t, err)
	assert.Zero(t, total)
	assert.Empty(t, views)
}

func TestRule_AZ01_ForeignIdsRejected_OpenedBundles(t *testing.T) {
	sh := newBoxShop(t)
	u, ctx := sh.buyer(t)
	id := sh.openBy(t, ctx, want(sh.a, 1))
	other := newShopIn(t, sh.db, "other")
	before := sh.snapshot(t)

	open := func(ctx context.Context, productID string) error {
		_, err := sh.svc.OpenBundle(ctx, service.OpenBundleInput{ID: uuid.NewString(), ProductID: productID, UserID: u.ID, Contact: &lineContact})
		return err
	}
	cancel := func(ctx context.Context, bundleID string) error {
		_, _, err := sh.svc.CancelMyBundle(ctx, bundleID)
		return err
	}
	require.ErrorIs(t, open(context.Background(), sh.p.ID), service.ErrUnauthorized)
	require.ErrorIs(t, cancel(context.Background(), id), service.ErrUnauthorized)
	require.ErrorIs(t, open(sh.orgCtx, uuid.NewString()), service.ErrNotFound)
	require.ErrorIs(t, cancel(ctx, uuid.NewString()), service.ErrNotFound)
	require.ErrorIs(t, open(other.orgCtx, sh.p.ID), service.ErrPermissionDenied)
	require.ErrorIs(t, open(ctx, sh.p.ID), service.ErrPermissionDenied, "the owner manages nothing")
	require.ErrorIs(t, cancel(other.orgCtx, id), service.ErrPermissionDenied)
	sh.setStatus(t, "draft")
	require.ErrorIs(t, open(other.orgCtx, sh.p.ID), service.ErrNotFound)
	require.ErrorIs(t, cancel(other.orgCtx, id), service.ErrNotFound)
	sh.setStatus(t, "open")
	assert.Equal(t, before, sh.snapshot(t))
}

// P2: claiming from a bundle against its owner cancelling it.
func TestRule_BD21_CancelAgainstClaim(t *testing.T) {
	sh := newBoxShop(t, func(in *service.ProductInput) { in.Bundle.MaxBundles = 99 })
	owner, ctx := sh.buyer(t)
	pgtest.FailOnDeadlock(t, sh.db)
	for round := range 20 {
		_, friend := sh.buyer(t)
		id := sh.openBy(t, ctx, want(sh.a, 1))
		errs := released(2, func(i int) error {
			if i == 0 {
				return sh.member(friend, claim(id, sh.a, 1))
			}
			_, _, err := sh.svc.CancelMyBundle(ctx, id)
			return err
		})
		if errs[0] == nil {
			requireReason(t, errs[1], domainerr.ErrFailedPrecondition, domainerr.ReasonBundleOwner)
			require.Len(t, sh.held(t, id), 2, "round %d", round)
			require.Contains(t, sh.held(t, id), owner.ID+":A×1", "round %d", round)
		} else {
			require.ErrorIs(t, errs[0], service.ErrNotFound, "round %d", round)
			require.NoError(t, errs[1], "round %d", round)
			require.Empty(t, sh.held(t, id), "round %d", round)
		}
	}
}

// P26: deleting the product against appointing an owner of a bundle of it.
func TestBundleDeleteProductAgainstOpen(t *testing.T) {
	sh := newBoxShop(t)
	u, _ := sh.buyer(t)
	pgtest.FailOnDeadlock(t, sh.db)
	for round := range 20 {
		box := addBox(t, sh.shop, func(in *service.ProductInput) { in.Name = fmt.Sprintf("盒 %d", round) })
		errs := released(2, func(i int) error {
			if i == 0 {
				return sh.svc.DeleteProduct(sh.orgCtx, box.p.ID)
			}
			_, err := box.appoint(u.ID)
			return err
		})
		if errs[0] == nil {
			require.ErrorIs(t, errs[1], service.ErrNotFound, "round %d", round)
		} else {
			require.ErrorIs(t, errs[0], domainerr.ErrFailedPrecondition, "round %d", round)
			require.NoError(t, errs[1], "round %d", round)
			require.Len(t, box.bundles(t), 1)
		}
	}
}

// P26, each order of arrival.
func TestBundleDeleteProductAgainstOpen_EachOrder(t *testing.T) {
	setup := func(t *testing.T) (sh *boxShop, remove, appoint func() error) {
		sh = newBoxShop(t)
		pgtest.FailOnDeadlock(t, sh.db)
		u, _ := sh.buyer(t)
		remove = func() error { return sh.svc.DeleteProduct(sh.orgCtx, sh.p.ID) }
		appoint = func() error { _, err := sh.appoint(u.ID); return err }
		return sh, remove, appoint
	}
	t.Run("delete first", func(t *testing.T) {
		sh, remove, appoint := setup(t)
		removeErr, appointErr := sh.inOrder(t, sh.p.ID, remove, appoint)
		require.NoError(t, removeErr)
		require.ErrorIs(t, appointErr, service.ErrNotFound)
		assert.Zero(t, sh.count(t, `SELECT count(*) FROM products WHERE id = ?`, sh.p.ID))
		assert.Empty(t, sh.bundles(t))
		assert.Zero(t, sh.orderCount(t), "nothing is left of the appointment")
	})
	t.Run("appointment first", func(t *testing.T) {
		sh, remove, appoint := setup(t)
		appointErr, removeErr := sh.inOrder(t, sh.p.ID, appoint, remove)
		require.NoError(t, appointErr)
		require.ErrorIs(t, removeErr, domainerr.ErrFailedPrecondition)
		assert.Len(t, sh.bundles(t), 1)
	})
}
