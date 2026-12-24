package service_test

import (
	"context"
	"sort"
	"strings"
	"sync"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/hatsubosi/buygo/api/internal/domain/domainerr"
	"github.com/hatsubosi/buygo/api/internal/domain/groupbuy"
	"github.com/hatsubosi/buygo/api/internal/service"
	"github.com/hatsubosi/buygo/api/internal/testutil/fixtures"
	"github.com/hatsubosi/buygo/api/internal/testutil/pgtest"
)

// boxShop is a shop with the bundle box: A, two a bundle, 250 each, and B,
// one a bundle, 125 (rate 0.25).
type boxShop struct {
	*shop
	p    *groupbuy.Product
	a, b *groupbuy.ProductSpec
}

func newBoxShop(t *testing.T, change ...func(*service.ProductInput)) *boxShop {
	t.Helper()
	return addBox(t, newShop(t), change...)
}

func addBox(t *testing.T, sh *shop, change ...func(*service.ProductInput)) *boxShop {
	t.Helper()
	p, err := sh.svc.AddProduct(sh.orgCtx, sh.gb.ID, bundleBox(change...))
	require.NoError(t, err)
	out := &boxShop{shop: sh, p: p}
	out.a, out.b = p.Specs[0], p.Specs[1]
	return out
}

func claim(bundle string, spec *groupbuy.ProductSpec, qty int) service.DesiredQuantity {
	return service.DesiredQuantity{SpecID: spec.ID, Quantity: qty, BundleID: bundle}
}

// opening is a first save that opens one bundle with these pieces.
func (sh *boxShop) opening(id string, pieces ...service.DesiredQuantity) service.SaveMyOrderInput {
	in := sh.order()
	in.OpenBundles = []service.NewBundle{{ID: id, ProductID: sh.p.ID, Pieces: pieces}}
	return in
}

// openBy has ctx's member open a bundle and returns its ID.
func (sh *boxShop) openBy(t *testing.T, ctx context.Context, pieces ...service.DesiredQuantity) string {
	t.Helper()
	id := uuid.NewString()
	sh.save(t, ctx, sh.opening(id, pieces...))
	return id
}

// member saves ctx's order with these wants.
func (sh *boxShop) member(ctx context.Context, items ...service.DesiredQuantity) error {
	_, _, err := sh.svc.SaveMyOrder(ctx, sh.order(items...))
	return err
}

// bundles is every bundle of the box as "number owner-matches self".
type bundleState struct {
	ID         string
	Number     int
	OwnerID    string
	SelfOpened bool
}

func (sh *boxShop) bundles(t *testing.T) []bundleState {
	t.Helper()
	var out []bundleState
	require.NoError(t, sh.db.Raw(`SELECT id, number, owner_id, self_opened FROM bundles WHERE product_id = ? ORDER BY number`, sh.p.ID).Scan(&out).Error)
	return out
}

// held is "spec×n" of the lines in the bundle, per user.
func (sh *boxShop) held(t *testing.T, bundle string) []string {
	t.Helper()
	var out []string
	require.NoError(t, sh.db.Raw(`SELECT concat(o.user_id, ':', s.name, '×', sum(oi.quantity))
		FROM order_items oi JOIN orders o ON o.id = oi.order_id JOIN product_specs s ON s.id = oi.spec_id
		WHERE oi.bundle_id = ? AND oi.status <> 'failed' GROUP BY o.user_id, s.name ORDER BY 1`, bundle).Scan(&out).Error)
	return out
}

func holds(userID string, what ...string) []string {
	out := []string{}
	for _, w := range what {
		out = append(out, userID+":"+w)
	}
	return out
}

func (sh *boxShop) settle(t *testing.T, bundle string) {
	t.Helper()
	require.NoError(t, sh.db.Exec(`UPDATE bundles SET settled_at = ? WHERE id = ?`, sh.clk.Now(), bundle).Error)
}

func TestRule_BD09_MemberOpensWithAPiece(t *testing.T) {
	sh := newBoxShop(t)
	u, ctx := sh.buyer(t)
	id := uuid.NewString()
	v := sh.save(t, ctx, sh.opening(id, want(sh.a, 1), want(sh.b, 1)))
	assert.Equal(t, []bundleState{{ID: id, Number: 1, OwnerID: u.ID, SelfOpened: true}}, sh.bundles(t))
	assert.Equal(t, holds(u.ID, "A×1", "B×1"), sh.held(t, id))
	require.Len(t, v.Order.Items, 2)
	for _, it := range v.Order.Items {
		assert.Equal(t, []any{id, 1, false, false}, []any{it.BundleID, it.BundleNumber, it.BundleSettled, it.BundleFallback})
	}
	require.Len(t, v.Order.OwnedBundles, 1)
	assert.Equal(t, id, v.Order.OwnedBundles[0].ID)

	// The next one is number 2, also of the same member.
	second := sh.openBy(t, ctx, want(sh.b, 1))
	require.Len(t, sh.bundles(t), 2)
	assert.Equal(t, 2, sh.bundles(t)[1].Number)
	assert.Equal(t, holds(u.ID, "B×1"), sh.held(t, second))

	before := sh.bundles(t)
	other := addBox(t, sh.shop, func(in *service.ProductInput) { in.Name = "另一盒" })
	for name, pieces := range map[string][]service.DesiredQuantity{
		"no piece":                   nil,
		"only zero":                  {want(sh.a, 0)},
		"a piece naming a bundle":    {claim(id, sh.a, 1)},
		"a spec of another product":  {want(other.a, 1)},
		"an ordinary spec":           {want(sh.snack, 1)},
		"the same spec twice":        {want(sh.a, 1), want(sh.a, 1)},
		"more than the bundle holds": {want(sh.a, 3)},
	} {
		_, _, err := sh.svc.SaveMyOrder(ctx, sh.opening(uuid.NewString(), pieces...))
		require.Error(t, err, name)
		if name == "no piece" || name == "only zero" {
			requireNoReason(t, err, service.ErrInvalidArgument)
		}
		assert.Equal(t, before, sh.bundles(t), name)
	}
}

func TestRule_BD09_OnlyWhereMembersMay(t *testing.T) {
	managers := newBoxShop(t, func(in *service.ProductInput) { in.Bundle.Opening = groupbuy.BundleOpeningManagers })
	_, ctx := managers.buyer(t)
	_, _, err := managers.svc.SaveMyOrder(ctx, managers.opening(uuid.NewString(), want(managers.a, 1)))
	require.ErrorIs(t, err, domainerr.ErrFailedPrecondition)
	assert.Empty(t, managers.bundles(t))
	assert.Zero(t, managers.orderCount(t))

	sh := newBoxShop(t)
	_, ctx = sh.buyer(t)
	ordinary := sh.opening(uuid.NewString(), want(sh.snack, 1))
	ordinary.OpenBundles[0].ProductID = sh.snack.ProductID
	_, _, err = sh.svc.SaveMyOrder(ctx, ordinary)
	require.ErrorIs(t, err, domainerr.ErrInvalidArgument)

	elsewhere := addBox(t, newShopIn(t, sh.db, "elsewhere"))
	foreign := sh.opening(uuid.NewString(), want(elsewhere.a, 1))
	foreign.OpenBundles[0].ProductID = elsewhere.p.ID
	_, _, err = sh.svc.SaveMyOrder(ctx, foreign)
	require.ErrorIs(t, err, service.ErrNotFound)

	sh.setStatus(t, "closed")
	_, _, err = sh.svc.SaveMyOrder(ctx, sh.opening(uuid.NewString(), want(sh.a, 1)))
	requireReason(t, err, domainerr.ErrFailedPrecondition, domainerr.ReasonNotOpen)
	assert.Empty(t, sh.bundles(t))
}

func TestRule_BD10_RetryOpensOnce(t *testing.T) {
	sh := newBoxShop(t)
	u, ctx := sh.buyer(t)
	id := uuid.NewString()
	in := sh.opening(id, want(sh.a, 1))
	first := sh.save(t, ctx, in)
	again := sh.save(t, ctx, in)
	assert.Equal(t, first.Order.ID, again.Order.ID)
	require.Len(t, sh.bundles(t), 1)
	assert.Equal(t, holds(u.ID, "A×1"), sh.held(t, id))

	_, other := sh.buyer(t)
	_, _, err := sh.svc.SaveMyOrder(other, in)
	requireReason(t, err, domainerr.ErrAborted, domainerr.ReasonConflict)
	second := addBox(t, sh.shop, func(in *service.ProductInput) { in.Name = "另一盒" })
	_, _, err = sh.svc.SaveMyOrder(ctx, second.opening(id, want(second.a, 1)))
	requireReason(t, err, domainerr.ErrAborted, domainerr.ReasonConflict)
	require.Len(t, sh.bundles(t), 1)
	assert.Empty(t, second.bundles(t))

	// P5: the same request twice at once opens one bundle and claims once.
	pgtest.FailOnDeadlock(t, sh.db)
	for round := range 20 {
		who, whoCtx := sh.buyer(t)
		bundle := uuid.NewString()
		req := sh.opening(bundle, want(sh.a, 1))
		errs := released(2, func(int) error { _, _, err := sh.svc.SaveMyOrder(whoCtx, req); return err })
		require.Equal(t, []error{nil, nil}, errs, "round %d", round)
		require.Equal(t, holds(who.ID, "A×1"), sh.held(t, bundle), "round %d", round)
		require.NoError(t, sh.db.Exec(`DELETE FROM order_items WHERE bundle_id = ?`, bundle).Error)
		require.NoError(t, sh.db.Exec(`DELETE FROM bundles WHERE id = ?`, bundle).Error)
	}
}

// released runs n calls released released and returns their errors.
func released(n int, call func(i int) error) []error {
	errs := make([]error, n)
	start := make(chan struct{})
	var wg sync.WaitGroup
	for i := range n {
		wg.Add(1)
		go func() {
			defer wg.Done()
			<-start
			errs[i] = call(i)
		}()
	}
	close(start)
	wg.Wait()
	return errs
}

// P4: five open at once where one place is left.
func TestRule_BD11_MaxBundlesUnderConcurrency(t *testing.T) {
	sh := newBoxShop(t)
	ctxs := make([]context.Context, 5)
	for i := range ctxs {
		_, ctxs[i] = sh.buyer(t)
	}
	_, opener := sh.buyer(t)
	for range 3 {
		sh.openBy(t, opener, want(sh.b, 1))
	}
	pgtest.FailOnDeadlock(t, sh.db)
	for round := range 20 {
		ids := []string{uuid.NewString(), uuid.NewString(), uuid.NewString(), uuid.NewString(), uuid.NewString()}
		errs := released(5, func(i int) error {
			_, _, err := sh.svc.SaveMyOrder(ctxs[i], sh.opening(ids[i], want(sh.a, 1)))
			return err
		})
		won := 0
		for _, err := range errs {
			if err == nil {
				won++
				continue
			}
			requireReason(t, err, domainerr.ErrResourceExhausted, domainerr.ReasonBundleLimit)
		}
		require.Equal(t, 1, won, "round %d", round)
		got := sh.bundles(t)
		require.Len(t, got, 4, "round %d", round)
		assert.Equal(t, []int{1, 2, 3, 4}, []int{got[0].Number, got[1].Number, got[2].Number, got[3].Number})
		require.NoError(t, sh.db.Exec(`DELETE FROM order_items WHERE bundle_id = ?`, got[3].ID).Error)
		require.NoError(t, sh.db.Exec(`DELETE FROM bundles WHERE id = ?`, got[3].ID).Error)
	}
	// A failed bundle holds no place.
	require.NoError(t, sh.db.Exec(`UPDATE bundles SET failed_at = now() WHERE number = 1`).Error)
	sh.openBy(t, ctxs[0], want(sh.a, 1))
	got := sh.bundles(t)
	require.Len(t, got, 4)
	assert.Equal(t, 4, got[3].Number)
}

// P33: two group buys, the same two new IDs in opposite order.
func TestBundleSameIDsAcrossGroupBuys(t *testing.T) {
	sh := newBoxShop(t)
	other := addBox(t, newShopIn(t, sh.db, "other"))
	_, ctx := sh.buyer(t)
	_, otherCtx := other.buyer(t)
	pgtest.FailOnDeadlock(t, sh.db)
	for round := range 20 {
		x, y := uuid.NewString(), uuid.NewString()
		two := func(s *boxShop, first, second string) service.SaveMyOrderInput {
			in := s.opening(first, want(s.a, 1))
			in.OpenBundles = append(in.OpenBundles, service.NewBundle{ID: second, ProductID: s.p.ID, Pieces: []service.DesiredQuantity{want(s.b, 1)}})
			return in
		}
		errs := released(2, func(i int) error {
			s, c, in := sh, ctx, two(sh, x, y)
			if i == 1 {
				s, c, in = other, otherCtx, two(other, y, x)
			}
			_, _, err := s.svc.SaveMyOrder(c, in)
			return err
		})
		if errs[0] != nil {
			errs[0], errs[1] = errs[1], errs[0]
		}
		require.NoError(t, errs[0], "round %d", round)
		requireReason(t, errs[1], domainerr.ErrAborted, domainerr.ReasonConflict)
		require.NoError(t, sh.db.Exec(`DELETE FROM order_items WHERE bundle_id IN (?, ?)`, x, y).Error)
		require.NoError(t, sh.db.Exec(`DELETE FROM bundles WHERE id IN (?, ?)`, x, y).Error)
	}
}

func TestRule_BD13_OwnerAlwaysHasAnOrder(t *testing.T) {
	sh := newBoxShop(t)
	u, ctx := sh.buyer(t)
	sh.openBy(t, ctx, want(sh.a, 1))
	var missing int64
	require.NoError(t, sh.db.Raw(`SELECT count(*) FROM bundles b JOIN products p ON p.id = b.product_id
		WHERE NOT EXISTS (SELECT 1 FROM orders o WHERE o.group_buy_id = p.group_buy_id AND o.user_id = b.owner_id)`).Scan(&missing).Error)
	assert.Zero(t, missing)
	assert.Equal(t, u.ID, sh.bundles(t)[0].OwnerID)

	// Nobody becomes an owner without an order that can be made: a contact
	// that does not stand is refused, by either way of opening.
	before := sh.snapshot(t)
	other, otherCtx := sh.buyer(t)
	blank := service.ContactInput{Platform: "line", Handle: "  "}
	_, err := sh.svc.OpenBundle(sh.orgCtx, service.OpenBundleInput{ID: uuid.NewString(), ProductID: sh.p.ID, UserID: other.ID, Contact: &blank})
	require.ErrorIs(t, err, service.ErrInvalidArgument)
	// Nor is a member without an order appointed with no contact at all.
	_, err = sh.svc.OpenBundle(sh.orgCtx, service.OpenBundleInput{ID: uuid.NewString(), ProductID: sh.p.ID, UserID: other.ID})
	require.ErrorIs(t, err, service.ErrInvalidArgument)
	in := sh.opening(uuid.NewString(), want(sh.a, 1))
	in.Contact = blank
	_, _, err = sh.svc.SaveMyOrder(otherCtx, in)
	require.ErrorIs(t, err, service.ErrInvalidArgument)
	assert.Equal(t, before, sh.snapshot(t))
}

func TestRule_BD14_WorstCaseWithinOrderCap(t *testing.T) {
	// A bundle of two pieces at 400,000,000 each is within the limit alone.
	sh := addBox(t, newShop(t), func(in *service.ProductInput) {
		in.PriceOriginal = "3200000000"
		in.Specs = []service.SpecInput{
			{Name: "A", PriceOriginal: "1600000000", BundleQuantity: intp(1)},
			{Name: "B", PriceOriginal: "1600000000", BundleQuantity: intp(1)},
		}
	})
	_, ctx := sh.buyer(t)
	_, friend := sh.buyer(t)
	mine := sh.openBy(t, ctx, want(sh.a, 1))
	theirs := sh.openBy(t, friend, want(sh.a, 1))
	tooMuch := func(err error) {
		t.Helper()
		require.ErrorIs(t, err, domainerr.ErrInvalidArgument)
		assert.Contains(t, err.Error(), "1,000,000,000")
	}
	// A second bundle of one's own could come to 1,600,000,000 though it holds 800,000,000.
	_, _, err := sh.svc.SaveMyOrder(ctx, sh.opening(uuid.NewString(), want(sh.a, 1)))
	tooMuch(err)
	// A claim in someone else's counts beside all of one's own bundle.
	tooMuch(sh.member(ctx, claim(theirs, sh.b, 1)))
	require.Len(t, sh.bundles(t), 2)
	// Filling one's own bundle is what the worst case already counts.
	require.NoError(t, sh.member(ctx, claim(mine, sh.b, 1)))
}

func TestRule_BD14_WorstCaseCountsSettledUntilOrdered(t *testing.T) {
	sh := addBox(t, newShop(t), func(in *service.ProductInput) {
		in.PriceOriginal = "3200000000"
		in.Specs = []service.SpecInput{
			{Name: "A", PriceOriginal: "1600000000", BundleQuantity: intp(1)},
			{Name: "B", PriceOriginal: "1600000000", BundleQuantity: intp(1)},
		}
	})
	_, ctx := sh.buyer(t)
	_, friend := sh.buyer(t)
	mine := sh.openBy(t, ctx, want(sh.a, 1))
	theirs := sh.openBy(t, friend, want(sh.a, 1))
	sh.settle(t, mine)
	require.ErrorIs(t, sh.member(ctx, claim(theirs, sh.b, 1)), domainerr.ErrInvalidArgument, "settled and not yet ordered")
	require.NoError(t, sh.db.Exec(`UPDATE bundles SET ordered_at = now() WHERE id = ?`, mine).Error)
	require.NoError(t, sh.member(ctx, claim(theirs, sh.b, 1)), "once ordered what is there is all there will be")
}

func TestRule_BD15_ForeignBundleLooksMissing(t *testing.T) {
	sh := newBoxShop(t)
	elsewhere := addBox(t, newShopIn(t, sh.db, "elsewhere"))
	second := addBox(t, sh.shop, func(in *service.ProductInput) { in.Name = "另一盒" })
	_, ctx := sh.buyer(t)
	_, far := elsewhere.buyer(t)
	foreign := elsewhere.openBy(t, far, want(elsewhere.a, 1))
	neighbour := second.openBy(t, ctx, want(second.a, 1))

	missing := sh.member(ctx, claim(uuid.NewString(), sh.a, 1))
	require.ErrorIs(t, missing, service.ErrNotFound)
	for name, bundle := range map[string]string{"another group buy's": foreign, "another product's": neighbour} {
		err := sh.member(ctx, claim(bundle, sh.a, 1))
		require.Error(t, err, name)
		assert.Equal(t, missing.Error(), err.Error(), name)
		wd, _ := domainerr.DetailOf(missing)
		gd, _ := domainerr.DetailOf(err)
		assert.Equal(t, wd, gd, name)
	}
	// An ordinary spec takes no bundle.
	mine := sh.openBy(t, ctx, want(sh.a, 1))
	require.ErrorIs(t, sh.member(ctx, claim(mine, sh.snack, 1)), domainerr.ErrInvalidArgument)
	require.NoError(t, sh.db.Exec(`UPDATE bundles SET failed_at = now() WHERE id = ?`, mine).Error)
	require.ErrorIs(t, sh.member(ctx, claim(mine, sh.b, 1)), domainerr.ErrFailedPrecondition, "a failed bundle")
}

// P1: two members after the last piece of one bundle.
func TestRule_BD16_LastPieceUnderConcurrency(t *testing.T) {
	sh := newBoxShop(t)
	_, owner := sh.buyer(t)
	_, x := sh.buyer(t)
	_, y := sh.buyer(t)
	pgtest.FailOnDeadlock(t, sh.db)
	for round := range 20 {
		id := sh.openBy(t, owner, want(sh.a, 1))
		ctxs := []context.Context{x, y}
		errs := released(2, func(i int) error { return sh.member(ctxs[i], claim(id, sh.b, 1)) })
		if errs[0] != nil {
			errs[0], errs[1] = errs[1], errs[0]
		}
		require.NoError(t, errs[0], "round %d", round)
		requireReason(t, errs[1], domainerr.ErrResourceExhausted, domainerr.ReasonQuantityExceeded)
		d, _ := domainerr.DetailOf(errs[1])
		require.Equal(t, []any{sh.b.ID, id, 0}, []any{d.SpecID, d.BundleID, d.Remaining}, "round %d", round)
		require.NoError(t, sh.db.Exec(`DELETE FROM order_items WHERE bundle_id = ?`, id).Error)
		require.NoError(t, sh.db.Exec(`DELETE FROM bundles WHERE id = ?`, id).Error)
	}
	// What is left is what the box holds less everyone's claims.
	id := sh.openBy(t, owner, want(sh.a, 1))
	err := sh.member(x, claim(id, sh.a, 2))
	requireReason(t, err, domainerr.ErrResourceExhausted, domainerr.ReasonQuantityExceeded)
	d, _ := domainerr.DetailOf(err)
	assert.Equal(t, 1, d.Remaining)
}

func TestRule_BD17_PerPersonAcrossBundles(t *testing.T) {
	sh := newBoxShop(t, func(in *service.ProductInput) { in.Specs[0].PerPersonLimit = intp(2) })
	u, ctx := sh.buyer(t)
	_, friend := sh.buyer(t)
	one := sh.openBy(t, ctx, want(sh.a, 1))
	two := sh.openBy(t, friend, want(sh.b, 1))
	require.NoError(t, sh.member(ctx, claim(two, sh.a, 1)))
	// A third is over, whichever bundle it is in; so is both at once.
	requireReason(t, sh.member(ctx, claim(one, sh.a, 2)), domainerr.ErrResourceExhausted, domainerr.ReasonPerPersonLimit)
	requireReason(t, sh.member(ctx, claim(two, sh.a, 2)), domainerr.ErrResourceExhausted, domainerr.ReasonPerPersonLimit)
	_, third := sh.buyer(t)
	_, _, err := sh.svc.SaveMyOrder(third, sh.order(claim(one, sh.a, 1), claim(two, sh.a, 1)))
	require.NoError(t, err)
	assert.Equal(t, holds(u.ID, "A×1"), filterUser(sh.held(t, one), u.ID))
	// Moving one from a bundle to another in one request stays within it.
	four := sh.openBy(t, friend, want(sh.b, 1))
	require.NoError(t, sh.member(ctx, claim(two, sh.a, 0), claim(four, sh.a, 1)))

	// A manager may go over, and is told.
	_, over, err := sh.svc.AdjustOrder(sh.orgCtx, service.AdjustOrderInput{GroupBuyID: sh.gb.ID, UserID: u.ID,
		Items: []service.DesiredQuantity{claim(four, sh.a, 2)}})
	require.NoError(t, err)
	assert.Equal(t, []string{sh.a.ID}, over)
}

// What fell to the owner is not their claim: it takes nothing of their limit.
func TestRule_BD17_FallenPiecesDoNotCount(t *testing.T) {
	sh := newBoxShop(t, func(in *service.ProductInput) { in.Specs[0].PerPersonLimit = intp(2) })
	_, ctx := sh.buyer(t)
	_, friend := sh.buyer(t)
	one := sh.openBy(t, ctx, want(sh.a, 2))
	sh.exec(t, `UPDATE order_items SET bundle_fallback = true WHERE bundle_id = ?`, one)
	two := sh.openBy(t, friend, want(sh.b, 1))
	require.NoError(t, sh.member(ctx, claim(two, sh.a, 2)), "the whole limit is still free")
	three := sh.openBy(t, friend, want(sh.b, 1))
	requireReason(t, sh.member(ctx, claim(three, sh.a, 1)), domainerr.ErrResourceExhausted, domainerr.ReasonPerPersonLimit)
}

func filterUser(rows []string, userID string) []string {
	out := []string{}
	for _, r := range rows {
		if strings.HasPrefix(r, userID+":") {
			out = append(out, r)
		}
	}
	sort.Strings(out)
	return out
}

func TestRule_BD18_NoChangeAfterSettle(t *testing.T) {
	sh := newBoxShop(t)
	owner, ctx := sh.buyer(t)
	u, other := sh.buyer(t)
	id := sh.openBy(t, ctx, want(sh.a, 1))
	require.NoError(t, sh.member(other, claim(id, sh.b, 1)))
	sh.settle(t, id)
	before := sh.held(t, id)
	for name, c := range map[string]struct {
		ctx context.Context
		w   service.DesiredQuantity
	}{
		"a claim":            {other, claim(id, sh.a, 1)},
		"an unclaim":         {other, claim(id, sh.b, 0)},
		"the owner's claim":  {ctx, claim(id, sh.a, 2)},
		"the owner's return": {ctx, claim(id, sh.a, 0)},
	} {
		requireReason(t, sh.member(c.ctx, c.w), domainerr.ErrFailedPrecondition, domainerr.ReasonBundleSettled)
		assert.Equal(t, before, sh.held(t, id), name)
	}
	_, _, err := sh.svc.AdjustOrder(sh.orgCtx, service.AdjustOrderInput{GroupBuyID: sh.gb.ID, UserID: u.ID,
		Items: []service.DesiredQuantity{claim(id, sh.b, 0)}})
	requireReason(t, err, domainerr.ErrFailedPrecondition, domainerr.ReasonBundleSettled)
	// Sending what is already held changes nothing and is fine.
	require.NoError(t, sh.member(other, claim(id, sh.b, 1), want(sh.snack, 1)))
	// The settled piece keeps the order from being cancelled.
	var orderID string
	require.NoError(t, sh.db.Raw(`SELECT id FROM orders WHERE user_id = ?`, u.ID).Scan(&orderID).Error)
	err = sh.svc.CancelOrder(other, orderID)
	requireReason(t, err, domainerr.ErrFailedPrecondition, domainerr.ReasonBundleSettled)
	_ = owner
}

func TestRule_BD18_LateUnclaimAtTheDeadline(t *testing.T) {
	sh := newBoxShop(t)
	_, ctx := sh.buyer(t)
	_, other := sh.buyer(t)
	id := sh.openBy(t, ctx, want(sh.a, 1))
	require.NoError(t, sh.member(other, claim(id, sh.b, 1)))
	require.NoError(t, sh.db.Exec(`UPDATE group_buys SET deadline = ? WHERE id = ?`, sh.clk.Now(), sh.gb.ID).Error)
	before := sh.held(t, id)
	requireReason(t, sh.member(other, claim(id, sh.b, 0)), domainerr.ErrFailedPrecondition, domainerr.ReasonNotOpen)
	assert.Equal(t, before, sh.held(t, id))
}

func TestRule_BD19_ClaimPriceLikeAnyLine(t *testing.T) {
	sh := newBoxShop(t)
	owner, ctx := sh.buyer(t)
	vip, vipCtx := sh.buyer(t)
	id := sh.openBy(t, ctx, want(sh.a, 1))
	sh.vipRate(t, "0.2")
	sh.addVip(t, vip.ID)
	require.NoError(t, sh.member(vipCtx, claim(id, sh.b, 1)))
	_, _, err := sh.svc.UpdateGroupBuy(sh.orgCtx, sh.gb.ID, shopSettings(withRate("0.3", groupbuy.RoundingConfig{Method: groupbuy.RoundingMethodRound})))
	require.NoError(t, err)
	require.NoError(t, sh.member(ctx, claim(id, sh.a, 2)))
	prices := func(userID string) []int64 {
		var out []int64
		require.NoError(t, sh.db.Raw(`SELECT unit_price FROM order_items oi JOIN orders o ON o.id = oi.order_id
			WHERE o.user_id = ? ORDER BY unit_price`, userID).Scan(&out).Error)
		return out
	}
	assert.Equal(t, []int64{250, 300}, prices(owner.ID), "each line keeps the price it was claimed at")
	assert.Equal(t, []int64{100}, prices(vip.ID))
}

func TestRule_BD20_SelfOpenedKeepsOne(t *testing.T) {
	sh := newBoxShop(t)
	u, ctx := sh.buyer(t)
	id := sh.openBy(t, ctx, want(sh.a, 1))
	require.NoError(t, sh.member(ctx, want(sh.snack, 1)))
	requireReason(t, sh.member(ctx, claim(id, sh.a, 0)), domainerr.ErrFailedPrecondition, domainerr.ReasonBundleOwner)
	_, _, err := sh.svc.AdjustOrder(sh.orgCtx, service.AdjustOrderInput{GroupBuyID: sh.gb.ID, UserID: u.ID,
		Items: []service.DesiredQuantity{claim(id, sh.a, 0)}})
	requireReason(t, err, domainerr.ErrFailedPrecondition, domainerr.ReasonBundleOwner)
	assert.Equal(t, holds(u.ID, "A×1"), sh.held(t, id))
	// Trading one piece for another keeps one.
	require.NoError(t, sh.member(ctx, claim(id, sh.a, 0), claim(id, sh.b, 1)))
	assert.Equal(t, holds(u.ID, "B×1"), sh.held(t, id))

	// An appointed owner may hold none.
	appointed := sh.rawBundle(t, sh.p.ID, u.ID, 2, false)
	require.NoError(t, sh.member(ctx, claim(appointed, sh.a, 1)))
	require.NoError(t, sh.member(ctx, claim(appointed, sh.a, 0)))
	assert.Empty(t, sh.held(t, appointed))
}

func TestRule_BD22_OwnerCannotCancelOrder(t *testing.T) {
	sh := newBoxShop(t)
	_, ctx := sh.buyer(t)
	v := sh.save(t, ctx, sh.opening(uuid.NewString(), want(sh.a, 1)))
	assert.False(t, v.CanCancel)
	err := sh.svc.CancelOrder(ctx, v.Order.ID)
	requireReason(t, err, domainerr.ErrFailedPrecondition, domainerr.ReasonBundleOwner)
	assert.Contains(t, err.Error(), "第 1 套")
	require.Len(t, sh.bundles(t), 1)

	// P3: claiming in a bundle while its owner cancels the order.
	_, other := sh.buyer(t)
	id := sh.bundles(t)[0].ID
	pgtest.FailOnDeadlock(t, sh.db)
	for round := range 20 {
		errs := released(2, func(i int) error {
			if i == 0 {
				return sh.svc.CancelOrder(ctx, v.Order.ID)
			}
			return sh.member(other, claim(id, sh.b, 1))
		})
		requireReason(t, errs[0], domainerr.ErrFailedPrecondition, domainerr.ReasonBundleOwner)
		require.NoError(t, errs[1], "round %d", round)
		require.NoError(t, sh.member(other, claim(id, sh.b, 0)))
	}
}

func TestRule_BD22_EmptyOwnerOrderIsKept(t *testing.T) {
	sh := newBoxShop(t)
	u, ctx := sh.buyer(t)
	require.NoError(t, sh.member(ctx, want(sh.snack, 1)))
	sh.rawBundle(t, sh.p.ID, u.ID, 1, false)
	view, cancelled, err := sh.svc.SaveMyOrder(ctx, sh.change(want(sh.snack, 0)))
	require.NoError(t, err)
	require.False(t, cancelled)
	assert.Empty(t, view.Order.Items)
	assert.Equal(t, 1, sh.orderCount(t))
}

// P25: a product gaining a piece while its first bundle is opened.
func TestBundleOpenAgainstProductUpdate(t *testing.T) {
	sh := newShop(t)
	_, ctx := sh.buyer(t)
	pgtest.FailOnDeadlock(t, sh.db)
	for round := range 20 {
		box := addBox(t, sh)
		in := bundleInputs(box.p)
		in.PriceOriginal = "2600"
		in.Specs = append(in.Specs, service.SpecInput{Name: "C", PriceOriginal: "100", BundleQuantity: intp(1)})
		id := uuid.NewString()
		errs := released(2, func(i int) error {
			if i == 0 {
				_, err := sh.svc.UpdateProduct(sh.orgCtx, box.p.ID, in, nil)
				return err
			}
			_, _, err := sh.svc.SaveMyOrder(ctx, box.opening(id, want(box.a, 1)))
			return err
		})
		var pieces, opened int64
		require.NoError(t, sh.db.Raw(`SELECT count(*) FROM product_specs WHERE product_id = ?`, box.p.ID).Scan(&pieces).Error)
		require.NoError(t, sh.db.Raw(`SELECT count(*) FROM bundles WHERE product_id = ?`, box.p.ID).Scan(&opened).Error)
		switch {
		case errs[1] != nil: // the piece came first and the opener saw an older list
			requireReason(t, errs[1], domainerr.ErrAborted, domainerr.ReasonConflict)
			require.NoError(t, errs[0], "round %d", round)
			require.Equal(t, []int64{3, 0}, []int64{pieces, opened}, "round %d", round)
		case errs[0] != nil: // opened first: the pieces are frozen
			require.ErrorIs(t, errs[0], domainerr.ErrFailedPrecondition, "round %d", round)
			require.Equal(t, []int64{2, 1}, []int64{pieces, opened}, "round %d", round)
		default:
			require.Equal(t, []int64{3, 1}, []int64{pieces, opened}, "round %d", round)
		}
		require.NoError(t, sh.db.Exec(`DELETE FROM order_items WHERE bundle_id = ?`, id).Error)
		require.NoError(t, sh.db.Exec(`DELETE FROM bundles WHERE id = ?`, id).Error)
	}
	_ = fixtures.ID
}

// inOrder runs first and then second against each other with the arrival
// order fixed: a third transaction holds the product row, which first needs
// only after it has its spec locks (to write the product, or for the key share
// of the bundle's foreign key), and second waits behind those locks.
func (sh *boxShop) inOrder(t *testing.T, productID string, first, second func() error) (firstErr, secondErr error) {
	t.Helper()
	tx := sh.db.Begin()
	require.NoError(t, tx.Error)
	defer tx.Rollback()
	require.NoError(t, tx.Exec(`SELECT id FROM products WHERE id = ? FOR UPDATE`, productID).Error)
	one, two := make(chan error, 1), make(chan error, 1)
	go func() { one <- first() }()
	sh.waitBlockedBy(t, 1)
	go func() { two <- second() }()
	sh.waitBlockedBy(t, 2)
	require.NoError(t, tx.Commit().Error)
	return <-one, <-two
}

// P25, each order of arrival.
func TestBundleOpenAgainstProductUpdate_EachOrder(t *testing.T) {
	setup := func(t *testing.T) (sh *boxShop, update, open func() error, counts func() []int64) {
		sh = newBoxShop(t)
		pgtest.FailOnDeadlock(t, sh.db)
		_, ctx := sh.buyer(t)
		in := bundleInputs(sh.p)
		in.PriceOriginal = "2600"
		in.Specs = append(in.Specs, service.SpecInput{Name: "C", PriceOriginal: "100", BundleQuantity: intp(1)})
		update = func() error { _, err := sh.svc.UpdateProduct(sh.orgCtx, sh.p.ID, in, nil); return err }
		save := sh.opening(uuid.NewString(), want(sh.a, 1))
		open = func() error { _, _, err := sh.svc.SaveMyOrder(ctx, save); return err }
		counts = func() []int64 {
			return []int64{int64(sh.count(t, `SELECT count(*) FROM product_specs WHERE product_id = ?`, sh.p.ID)),
				int64(len(sh.bundles(t)))}
		}
		return sh, update, open, counts
	}
	t.Run("update first", func(t *testing.T) {
		sh, update, open, counts := setup(t)
		updateErr, openErr := sh.inOrder(t, sh.p.ID, update, open)
		require.NoError(t, updateErr)
		requireReason(t, openErr, domainerr.ErrAborted, domainerr.ReasonConflict)
		assert.Equal(t, []int64{3, 0}, counts(), "pieces and bundles")
	})
	t.Run("open first", func(t *testing.T) {
		sh, update, open, counts := setup(t)
		openErr, updateErr := sh.inOrder(t, sh.p.ID, open, update)
		require.NoError(t, openErr)
		require.ErrorIs(t, updateErr, domainerr.ErrFailedPrecondition)
		assert.Equal(t, []int64{2, 1}, counts(), "pieces and bundles")
	})
}

// The owner's three amounts (design: claimed, fallen and both) come from the
// same pricing as the order's goods, and always add up.
func TestOwnerAmounts(t *testing.T) {
	for name, mode := range map[string]groupbuy.PricingMode{"per item": groupbuy.PricingModePerItem, "whole order": groupbuy.PricingModeWholeOrder} {
		t.Run(name, func(t *testing.T) {
			sh := addBox(t, newShop(t, withPricing(mode)))
			_, ctx := sh.buyer(t)
			_, other := sh.buyer(t)
			require.NoError(t, sh.member(ctx, want(sh.snack, 1)))
			id := uuid.NewString()
			in := sh.change()
			in.OpenBundles = []service.NewBundle{{ID: id, ProductID: sh.p.ID, Pieces: []service.DesiredQuantity{want(sh.a, 1)}}}
			sh.save(t, ctx, in)
			require.NoError(t, sh.member(other, claim(id, sh.b, 1)))
			v, err := sh.svc.GetMyGroupBuyOrder(ctx, sh.gb.ID)
			require.NoError(t, err)
			require.Len(t, v.Bundles, 1)
			b := v.Bundles[0]
			// Two of A, one claimed; B claimed by the other member: one A falls.
			assert.Equal(t, []any{id, 1, 1, int64(250), int64(250), int64(500), true, false},
				[]any{b.ID, b.Number, b.Unclaimed, b.FallAmount, b.ClaimedAmount, b.OwnerTotal, b.OthersClaimed, b.CanCancel})
			assert.Equal(t, int64(250), v.BundlesFallTotal)
			assert.Equal(t, sh.p.Name, b.ProductName)
		})
	}
}

// A bundle piece carries no proxy fee, whatever the group buy charges on
// proposed products; whole-order pricing pins no price either (BD-19).
func TestRule_BD19_NoProxyFeeOnPieces(t *testing.T) {
	for name, c := range map[string]struct {
		mode  groupbuy.PricingMode
		fee   service.ProxySettingsInput
		price string
	}{
		"fixed":                {groupbuy.PricingModePerItem, fixedFee(30), "250"},
		"percent":              {groupbuy.PricingModePerItem, percentFee("10"), "250"},
		"whole order, fixed":   {groupbuy.PricingModeWholeOrder, fixedFee(30), "none"},
		"whole order, percent": {groupbuy.PricingModeWholeOrder, percentFee("10"), "none"},
	} {
		t.Run(name, func(t *testing.T) {
			sh := addBox(t, newShop(t, withPricing(c.mode), func(in *service.GroupBuySettingsInput) { in.Proxy = &c.fee }))
			_, ctx := sh.buyer(t)
			_, friend := sh.buyer(t)
			id := sh.openBy(t, ctx, want(sh.a, 1))
			require.NoError(t, sh.member(friend, claim(id, sh.a, 1)))

			var specFees []string
			require.NoError(t, sh.db.Raw(`SELECT concat(proxy_fee_final, '/', COALESCE(vip_proxy_fee_final::text, 'none'))
				FROM product_specs WHERE product_id = ?`, sh.p.ID).Scan(&specFees).Error)
			assert.Equal(t, []string{"0/none", "0/none"}, specFees)
			var lines []string
			require.NoError(t, sh.db.Raw(`SELECT concat(COALESCE(unit_price::text, 'none'), '+', unit_fee)
				FROM order_items WHERE bundle_id = ?`, id).Scan(&lines).Error)
			assert.Equal(t, []string{c.price + "+0", c.price + "+0"}, lines)
		})
	}
}
