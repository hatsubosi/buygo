package service_test

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/hatsubosi/buygo/api/internal/domain/domainerr"
	"github.com/hatsubosi/buygo/api/internal/domain/groupbuy"
	"github.com/hatsubosi/buygo/api/internal/domain/payment"
	"github.com/hatsubosi/buygo/api/internal/domain/user"
	"github.com/hatsubosi/buygo/api/internal/service"
	"github.com/hatsubosi/buygo/api/internal/testutil/fixtures"
)

// adjust calls AdjustOrder as the organizer for u.
func (sh *shop) adjust(ctx context.Context, u *user.User, contact *service.ContactInput, items ...service.DesiredQuantity) (*service.OrderView, []string, error) {
	return sh.svc.AdjustOrder(ctx, service.AdjustOrderInput{GroupBuyID: sh.gb.ID, UserID: u.ID, Items: items, Contact: contact})
}

func (sh *shop) mustAdjust(t *testing.T, u *user.User, contact *service.ContactInput, items ...service.DesiredQuantity) (*service.OrderView, []string) {
	t.Helper()
	v, over, err := sh.adjust(sh.orgCtx, u, contact, items...)
	require.NoError(t, err)
	require.NotNil(t, v)
	return v, over
}

func (sh *shop) setStatus(t *testing.T, st string) {
	t.Helper()
	require.NoError(t, sh.db.Exec(`UPDATE group_buys SET `+fixtures.StatusTo+` WHERE id = ?`, st, sh.gb.ID).Error)
}

func (sh *shop) addAdjustment(t *testing.T, orderID, label string, amount int64) *service.OrderView {
	t.Helper()
	v, err := sh.svc.AddOrderAdjustment(sh.orgCtx, orderID, label, amount)
	require.NoError(t, err)
	return v
}

// quantities sums the order's non-failed quantity per spec and status.
func (sh *shop) quantities(t *testing.T, orderID string) map[string]int {
	t.Helper()
	out := map[string]int{}
	for _, it := range sh.items(t, orderID) {
		out[it.SpecID+"/"+it.Status] += it.Quantity
	}
	return out
}

func TestRule_AJ01_ManagerAdjustsUnorderedItemsEvenAfterClose(t *testing.T) {
	sh := newShop(t)
	u, ctx := sh.buyer(t)
	o := sh.save(t, ctx, sh.order(want(sh.s, 2), want(sh.m, 1))).Order
	sh.setStatus(t, "closed")

	// More of one spec, less of another, a new product: after the deadline.
	sh.clk.Advance(time.Minute)
	v, over := sh.mustAdjust(t, u, nil, want(sh.s, 3), want(sh.m, 0), want(sh.snack, 1))
	assert.Empty(t, over)
	assert.Equal(t, o.ID, v.Order.ID, "the member's own order")
	assert.Equal(t, map[string]int{sh.s.ID + "/unordered": 3, sh.snack.ID + "/unordered": 1}, sh.quantities(t, o.ID))
	assert.Equal(t, int64(3*25+10), v.Amounts.Goods, "the response carries the amounts")

	// Less: the latest unordered item goes first (A-3).
	sh.mustAdjust(t, u, nil, want(sh.s, 1))
	rows := sh.items(t, o.ID)
	require.Len(t, rows, 2)
	assert.Equal(t, sh.s.ID, rows[0].SpecID)
	assert.Equal(t, 1, rows[0].Quantity)
	assert.True(t, rows[0].OrderedAt.Equal(orderT0), "the first S item is kept, the newer one went")

	// Down to nothing: the order stays, empty (A-3 AdjustOrder point 5).
	v, _ = sh.mustAdjust(t, u, nil, want(sh.s, 0), want(sh.snack, 0))
	assert.Empty(t, v.Order.Items)
	assert.Equal(t, 1, sh.orderCount(t))

	// A draft has no orders (A-1): nothing is created there.
	draft := newShopIn(t, sh.db, "draft-shop")
	draft.setStatus(t, "draft")
	_, _, err := draft.adjust(draft.orgCtx, u, &lineContact, want(draft.s, 1))
	assert.ErrorIs(t, err, domainerr.ErrFailedPrecondition)
	assert.Zero(t, draft.orderCount(t))

	// An archived group buy is rejected.
	sh.setStatus(t, "archived")
	_, _, err = sh.adjust(sh.orgCtx, u, nil, want(sh.s, 1))
	assert.ErrorIs(t, err, domainerr.ErrFailedPrecondition)
	assert.Empty(t, sh.items(t, o.ID))
}

func TestRule_AJ02_ManagerAdjustBoundByCapNotPerPersonLimit(t *testing.T) {
	sh := newShop(t) // snack: at most 5 in all, 3 per person
	u1, ctx1 := sh.buyer(t)
	o1 := sh.save(t, ctx1, sh.order(want(sh.snack, 2))).Order
	u2, ctx2 := sh.buyer(t)
	o2 := sh.save(t, ctx2, sh.order(want(sh.snack, 1))).Order

	// Over the per-person limit: allowed, reported.
	v, over := sh.mustAdjust(t, u1, nil, want(sh.snack, 4), want(sh.s, 1))
	assert.Equal(t, []string{sh.snack.ID}, over)
	assert.Equal(t, 4, sh.quantities(t, o1.ID)[sh.snack.ID+"/unordered"])
	assert.NotNil(t, v)

	// Over the cap: 4 + 1 = 5 used, one more is too many.
	_, _, err := sh.adjust(sh.orgCtx, u2, nil, want(sh.snack, 2))
	requireReason(t, err, domainerr.ErrResourceExhausted, domainerr.ReasonQuantityExceeded)
	d, ok := domainerr.DetailOf(err)
	require.True(t, ok)
	assert.Equal(t, sh.snack.ID, d.SpecID)
	assert.Equal(t, 0, d.Remaining)
	assert.Equal(t, 1, sh.quantities(t, o2.ID)[sh.snack.ID+"/unordered"], "nothing changed")

	// Within the limit: nothing reported.
	_, over = sh.mustAdjust(t, u1, nil, want(sh.snack, 3))
	assert.Empty(t, over)
}

func TestRule_AJ03_ManagerCreatesOrderForExistingUser(t *testing.T) {
	sh := newShop(t, withNotice("先看這裡")) // pickup chosen at order time
	u, ctx := sh.buyer(t)

	// No contact: nothing created.
	_, _, err := sh.adjust(sh.orgCtx, u, nil, want(sh.s, 1))
	assert.ErrorIs(t, err, domainerr.ErrInvalidArgument)
	assert.Zero(t, sh.orderCount(t))
	// Nothing to order: nothing created.
	_, _, err = sh.adjust(sh.orgCtx, u, &lineContact, want(sh.s, 0))
	assert.ErrorIs(t, err, domainerr.ErrInvalidArgument)
	assert.Zero(t, sh.orderCount(t))

	// No notice agreement, no pickup asked for.
	v, _ := sh.mustAdjust(t, u, &lineContact, want(sh.s, 1))
	assert.Equal(t, u.ID, v.Order.UserID)
	assert.Equal(t, "@buyer", v.Order.ContactHandle)
	assert.Nil(t, v.Order.NoticeAgreedAt)
	assert.Equal(t, groupbuy.PickupTypeUnspecified, v.Order.PickupType)
	mine, err := sh.svc.GetMyGroupBuyOrder(ctx, sh.gb.ID)
	require.NoError(t, err)
	assert.Equal(t, v.Order.ID, mine.Order.ID, "the member sees it as theirs")

	// Contact only when creating: left out, the old one stays; sent, it replaces.
	v, _ = sh.mustAdjust(t, u, nil, want(sh.s, 2))
	assert.Equal(t, "@buyer", v.Order.ContactHandle)
	v, _ = sh.mustAdjust(t, u, &service.ContactInput{Platform: "discord", Handle: "  buyer#1  ", Note: "晚上"}, want(sh.s, 2))
	assert.Equal(t, "discord", v.Order.ContactPlatform)
	assert.Equal(t, "buyer#1", v.Order.ContactHandle)
	assert.Equal(t, "晚上", v.Order.Note)
	_, _, err = sh.adjust(sh.orgCtx, u, &service.ContactInput{Platform: "line"}, want(sh.s, 2))
	assert.ErrorIs(t, err, domainerr.ErrInvalidArgument, "a contact sent must still be complete")

	// Someone who does not exist, or is suspended.
	_, _, err = sh.svc.AdjustOrder(sh.orgCtx, service.AdjustOrderInput{GroupBuyID: sh.gb.ID, UserID: fixtures.ID("nobody"),
		Items: []service.DesiredQuantity{want(sh.s, 1)}, Contact: &lineContact})
	assert.ErrorIs(t, err, domainerr.ErrNotFound)
	gone, _ := sh.buyer(t)
	require.NoError(t, sh.db.Exec(`UPDATE users SET suspended_at = ? WHERE id = ?`, orderT0, gone.ID).Error)
	_, _, err = sh.adjust(sh.orgCtx, gone, &lineContact, want(sh.s, 1))
	assert.ErrorIs(t, err, domainerr.ErrFailedPrecondition)
	assert.Equal(t, 1, sh.orderCount(t))

	// A member suspended after ordering keeps an order the managers can fix.
	require.NoError(t, sh.db.Exec(`UPDATE users SET suspended_at = ? WHERE id = ?`, orderT0, u.ID).Error)
	v, _ = sh.mustAdjust(t, u, nil, want(sh.s, 1))
	assert.Equal(t, 1, sh.quantities(t, v.Order.ID)[sh.s.ID+"/unordered"])
}

func TestRule_OR10_NoticeAgreementRequiredOnce_ManagerCreated(t *testing.T) {
	sh := newShop(t, withNotice("先看這裡"))
	u, ctx := sh.buyer(t)
	created, _ := sh.mustAdjust(t, u, &lineContact, want(sh.s, 1))

	// The member's first own save asks for the agreement, and for a pickup.
	in := sh.order(want(sh.s, 2))
	_, _, err := sh.svc.SaveMyOrder(ctx, in)
	requireReason(t, err, domainerr.ErrInvalidArgument, domainerr.ReasonNoticeRequired)
	in.NoticeAgreed = true
	in.Pickup = nil
	_, _, err = sh.svc.SaveMyOrder(ctx, in)
	requireReason(t, err, domainerr.ErrInvalidArgument, domainerr.ReasonPickupRequired)
	in.Pickup = selfPickup
	v := sh.save(t, ctx, in)
	assert.Equal(t, created.Order.ID, v.Order.ID)
	require.NotNil(t, v.Order.NoticeAgreedAt)
	assert.True(t, v.Order.NoticeAgreedAt.Equal(orderT0))
}

func TestRule_AJ04_OrderedItemsQuantityLocked(t *testing.T) {
	sh := newShop(t)
	u, ctx := sh.buyer(t)
	o := sh.save(t, ctx, sh.order(want(sh.s, 2))).Order
	sh.advance(t, stUnordered, stOrdered, line(sh.s, 1))

	_, _, err := sh.adjust(sh.orgCtx, u, nil, want(sh.s, 0))
	requireReason(t, err, domainerr.ErrFailedPrecondition, domainerr.ReasonBelowLocked)
	assert.Equal(t, map[string]int{sh.s.ID + "/unordered": 1, sh.s.ID + "/ordered": 1}, sh.quantities(t, o.ID))

	// Down to the ordered part removes only the unordered one.
	sh.mustAdjust(t, u, nil, want(sh.s, 1))
	assert.Equal(t, map[string]int{sh.s.ID + "/ordered": 1}, sh.quantities(t, o.ID))
	// More adds a new unordered item; the ordered one stays as it is.
	sh.mustAdjust(t, u, nil, want(sh.s, 3))
	assert.Equal(t, map[string]int{sh.s.ID + "/unordered": 2, sh.s.ID + "/ordered": 1}, sh.quantities(t, o.ID))
}

func TestRule_AJ05_AdjustmentsAffectPayableAndVisibleToMember(t *testing.T) {
	sh := newShop(t)
	ctx, o := sh.ordered(t) // one S shirt: 25

	for _, c := range []struct {
		label  string
		amount int64
	}{{"", 10}, {"   ", 10}, {"運費補差", 0}, {strings.Repeat("字", 101), 10}} {
		_, err := sh.svc.AddOrderAdjustment(sh.orgCtx, o.ID, c.label, c.amount)
		assert.ErrorIs(t, err, domainerr.ErrInvalidArgument, "%q %d", c.label, c.amount)
	}

	v := sh.addAdjustment(t, o.ID, "  國內運費  ", 50)
	assert.Equal(t, int64(75), v.Amounts.Summary.Payable)
	sh.clk.Advance(time.Minute)
	v = sh.addAdjustment(t, o.ID, strings.Repeat("字", 100), -10)
	assert.Equal(t, int64(65), v.Amounts.Summary.Payable, "a negative one reduces what is owed")
	assert.Equal(t, int64(25), v.Amounts.Goods, "goods do not include adjustments")

	// The member reads them, oldest first, with the same amounts.
	mine := sh.myOrder(t, ctx)
	require.Len(t, mine.Order.Adjustments, 2)
	first, second := mine.Order.Adjustments[0], mine.Order.Adjustments[1]
	assert.Equal(t, "國內運費", first.Label)
	assert.Equal(t, int64(50), first.Amount)
	assert.Equal(t, int64(-10), second.Amount)
	assert.Equal(t, sh.org.ID, first.CreatedBy)
	assert.True(t, first.CreatedAt.Equal(orderT0))
	assert.Equal(t, int64(65), mine.Amounts.Summary.Payable)
	list, err := sh.svc.ListGroupBuyOrders(sh.orgCtx, service.ListOrdersInput{GroupBuyID: sh.gb.ID})
	require.NoError(t, err)
	require.Len(t, list.Orders, 1)
	assert.Equal(t, mine.Amounts, list.Orders[0].Amounts, "the list aggregate agrees")
	assert.Len(t, list.Orders[0].Order.Adjustments, 2)

	// Update: label and amount, with the same checks.
	_, err = sh.svc.UpdateOrderAdjustment(sh.orgCtx, first.ID, "國內運費", 0)
	assert.ErrorIs(t, err, domainerr.ErrInvalidArgument)
	_, err = sh.svc.UpdateOrderAdjustment(sh.orgCtx, first.ID, " ", 5)
	assert.ErrorIs(t, err, domainerr.ErrInvalidArgument)
	sh.clk.Advance(time.Minute)
	v, err = sh.svc.UpdateOrderAdjustment(sh.orgCtx, first.ID, "折扣", -5)
	require.NoError(t, err)
	assert.Equal(t, int64(25-5-10), v.Amounts.Summary.Payable)
	assert.Equal(t, "折扣", v.Order.Adjustments[0].Label)
	assert.True(t, v.Order.Adjustments[0].UpdatedAt.Equal(orderT0.Add(2*time.Minute)))

	// Delete; a second delete finds nothing.
	v, err = sh.svc.DeleteOrderAdjustment(sh.orgCtx, second.ID)
	require.NoError(t, err)
	assert.Equal(t, int64(25-5), v.Amounts.Summary.Payable)
	require.Len(t, v.Order.Adjustments, 1)
	_, err = sh.svc.DeleteOrderAdjustment(sh.orgCtx, second.ID)
	assert.ErrorIs(t, err, domainerr.ErrNotFound)
	_, err = sh.svc.UpdateOrderAdjustment(sh.orgCtx, second.ID, "x", 1)
	assert.ErrorIs(t, err, domainerr.ErrNotFound)

	// Cancelling the order takes its adjustments with it.
	require.NoError(t, sh.svc.CancelOrder(ctx, o.ID))
	var n int64
	require.NoError(t, sh.db.Raw(`SELECT count(*) FROM order_adjustments`).Scan(&n).Error)
	assert.Zero(t, n)
}

func TestRule_PY13_PayableNeverNegative(t *testing.T) {
	sh := newShop(t)
	ctx, o := sh.ordered(t) // 25
	v := sh.addAdjustment(t, o.ID, "全額折抵", -1000)
	assert.Equal(t, payment.Summary{Status: payment.StatusPaid}, v.Amounts.Summary, "payable 0, nothing to pay")

	// Money paid meanwhile is to be refunded in full.
	p := sh.addPayment(t, ctx, o.ID, cash(25)).Order.Payments[0]
	v, err := sh.svc.ConfirmPayment(sh.orgCtx, p.ID, 25)
	require.NoError(t, err)
	assert.Equal(t, payment.Summary{Confirmed: 25, Difference: -25, Status: payment.StatusOverpaid}, v.Amounts.Summary)
}

func TestSetOrderPickup_RequiredFieldsAndManagerWindow(t *testing.T) { // PK-02, PK-06
	sh := newShop(t, withPickupTiming(groupbuy.PickupTimingAtArrival))
	_, ctx := sh.buyer(t)
	in := sh.order(want(sh.s, 1))
	in.Pickup = nil
	o := sh.save(t, ctx, in).Order
	set := func(p *service.PickupInput) (*service.OrderView, error) {
		return sh.svc.SetOrderPickup(sh.orgCtx, service.SetOrderPickupInput{OrderID: o.ID, Pickup: p})
	}

	for _, p := range []*service.PickupInput{
		{Type: groupbuy.PickupTypeHome, RecipientName: "王", RecipientPhone: "0912"},
		{Type: groupbuy.PickupTypeStore, StoreBrand: "7-11", RecipientName: "王", RecipientPhone: "0912"},
		{Type: groupbuy.PickupType(9)},
	} {
		_, err := set(p)
		assert.ErrorIs(t, err, domainerr.ErrInvalidArgument, "%+v", p)
	}
	_, err := sh.svc.SetOrderPickup(sh.orgCtx, service.SetOrderPickupInput{OrderID: o.ID})
	assert.ErrorIs(t, err, domainerr.ErrInvalidArgument, "nothing to set")

	v, err := set(homePickup)
	require.NoError(t, err)
	assert.Equal(t, groupbuy.PickupTypeHome, v.Order.PickupType)
	assert.Equal(t, int64(80), v.Order.ShippingFee)
	assert.Equal(t, "台北市", v.Order.Address)
	assert.Equal(t, int64(25+80), v.Amounts.Summary.Payable)

	// After an item is delivered the member may not change it; a manager may.
	sh.advance(t, stUnordered, stDomestic, line(sh.s, 1))
	sh.deliver(t, o.ID)
	_, err = sh.pick(ctx, o.ID, selfPickup)
	assert.ErrorIs(t, err, domainerr.ErrFailedPrecondition)
	v, err = set(storePickup)
	require.NoError(t, err)
	assert.Equal(t, groupbuy.PickupTypeStore, v.Order.PickupType)
	assert.Empty(t, v.Order.Address, "the home address is cleared")
	assert.Equal(t, "信義店", v.Order.StoreName)
}

func TestSetOrderPickup_ExternalLinkModeAndIndividualLink(t *testing.T) { // PK-05
	sh := newShop(t, withStoreLink(storeURL))
	_, ctx := sh.buyer(t)
	o := sh.save(t, ctx, sh.order(want(sh.s, 1))).Order // self pickup
	set := func(in service.SetOrderPickupInput) (*service.OrderView, error) {
		in.OrderID = o.ID
		return sh.svc.SetOrderPickup(sh.orgCtx, in)
	}
	url := func(s string) *string { return &s }

	// The four fields are dropped, not rejected.
	v, err := set(service.SetOrderPickupInput{Pickup: storePickup})
	require.NoError(t, err)
	assert.Equal(t, groupbuy.PickupTypeStore, v.Order.PickupType)
	for _, f := range []string{v.Order.StoreBrand, v.Order.StoreName, v.Order.RecipientName, v.Order.RecipientPhone} {
		assert.Empty(t, f)
	}
	assert.Equal(t, storeURL, v.PickupExternalURL, "the shared link applies")

	// An individual link comes first; the pickup stays as it is.
	v, err = set(service.SetOrderPickupInput{ExternalURL: url("https://store.example/only-you")})
	require.NoError(t, err)
	assert.Equal(t, "https://store.example/only-you", v.PickupExternalURL)
	assert.Equal(t, "https://store.example/only-you", v.Order.PickupExternalURL)
	assert.Equal(t, groupbuy.PickupTypeStore, v.Order.PickupType)
	assert.Equal(t, "https://store.example/only-you", sh.myOrder(t, ctx).PickupExternalURL, "the member gets it")

	for _, bad := range []string{"http://store.example/x", "not a url", "https://" + strings.Repeat("a", 2000) + ".example"} {
		_, err = set(service.SetOrderPickupInput{ExternalURL: url(bad)})
		assert.ErrorIs(t, err, domainerr.ErrInvalidArgument, bad)
	}

	// The member reports it filled in; moving them off store pickup clears that.
	_, err = sh.svc.UpdateMyPickup(ctx, service.UpdateMyPickupInput{OrderID: o.ID, ExternalDone: true})
	require.NoError(t, err)
	v, err = set(service.SetOrderPickupInput{Pickup: selfPickup})
	require.NoError(t, err)
	assert.Nil(t, v.Order.PickupExternalDoneAt)
	assert.Empty(t, v.PickupExternalURL, "no store link applies to self pickup")
	assert.Equal(t, "https://store.example/only-you", v.Order.PickupExternalURL, "the individual link is kept")

	// An empty string clears the individual link.
	_, err = set(service.SetOrderPickupInput{Pickup: storePickup})
	require.NoError(t, err)
	v, err = set(service.SetOrderPickupInput{ExternalURL: url("")})
	require.NoError(t, err)
	assert.Empty(t, v.Order.PickupExternalURL)
	assert.Equal(t, storeURL, v.PickupExternalURL)
}

// AJ-06: an archived group buy's items are frozen, its adjustments are not:
// they are still added, edited and deleted, and the payable follows.
func TestRule_AJ06_AdjustmentsStayOpen_ArchivedGroupBuy(t *testing.T) {
	sh := newShop(t)
	u, ctx := sh.buyer(t)
	o := sh.save(t, ctx, sh.order(want(sh.s, 1))).Order // 25
	sh.setStatus(t, "archived")

	_, _, err := sh.adjust(sh.orgCtx, u, nil, want(sh.s, 2))
	assert.ErrorIs(t, err, domainerr.ErrFailedPrecondition)

	v := sh.addAdjustment(t, o.ID, "折扣", -5)
	require.Len(t, v.Order.Adjustments, 1)
	assert.Equal(t, int64(20), v.Amounts.Summary.Payable)
	v, err = sh.svc.UpdateOrderAdjustment(sh.orgCtx, v.Order.Adjustments[0].ID, "折扣", -10)
	require.NoError(t, err)
	assert.Equal(t, int64(15), v.Amounts.Summary.Payable)
	v, err = sh.svc.DeleteOrderAdjustment(sh.orgCtx, v.Order.Adjustments[0].ID)
	require.NoError(t, err)
	assert.Empty(t, v.Order.Adjustments)
	assert.Equal(t, int64(25), v.Amounts.Summary.Payable)
}

// Archiving freezes the items, not the money or the handover details.
func TestManagerOrderWrites_ArchivedGroupBuy(t *testing.T) {
	sh := newShop(t)
	u, ctx := sh.buyer(t)
	o := sh.save(t, ctx, sh.order(want(sh.s, 1))).Order
	p := sh.addPayment(t, ctx, o.ID, cash(25)).Order.Payments[0]
	sh.setStatus(t, "archived")

	_, _, err := sh.adjust(sh.orgCtx, u, nil, want(sh.s, 2))
	assert.ErrorIs(t, err, domainerr.ErrFailedPrecondition)
	_, err = sh.svc.ConfirmPayment(sh.orgCtx, p.ID, 25)
	assert.NoError(t, err)
	_, err = sh.svc.AddOrderPayment(sh.orgCtx, o.ID, cash(-5))
	assert.NoError(t, err)
	_, err = sh.svc.AddOrderAdjustment(sh.orgCtx, o.ID, "折扣", -5)
	assert.NoError(t, err)
	_, err = sh.svc.SetOrderPickup(sh.orgCtx, service.SetOrderPickupInput{OrderID: o.ID, Pickup: homePickup})
	assert.NoError(t, err)
}

func TestRule_AZ01_ForeignIdsRejected_ManagerOrderWrites(t *testing.T) {
	sh := newShop(t)
	other := newShopIn(t, sh.db, "other")
	victim, theirCtx := other.buyer(t)
	theirs := other.save(t, theirCtx, other.order(want(other.s, 1))).Order
	adj := other.addAdjustment(t, theirs.ID, "運費", 10).Order.Adjustments[0]
	mineU, mineCtx := sh.buyer(t)
	mine := sh.save(t, mineCtx, sh.order(want(sh.s, 1))).Order
	snapshot := func() string {
		var s string
		require.NoError(t, sh.db.Raw(`SELECT concat_ws('|',
			(SELECT string_agg(spec_id || ':' || quantity, ',' ORDER BY id) FROM order_items WHERE order_id = ?),
			(SELECT string_agg(label || ':' || amount, ',' ORDER BY id) FROM order_adjustments WHERE order_id = ?),
			(SELECT contact_handle || coalesce(pickup_type, '') || coalesce(pickup_external_url, '') FROM orders WHERE id = ?))`,
			theirs.ID, theirs.ID, theirs.ID).Scan(&s).Error)
		return s
	}
	before := snapshot()

	type call struct {
		name string
		run  func(ctx context.Context) error
	}
	calls := []call{
		{"AdjustOrder", func(ctx context.Context) error {
			_, _, err := sh.svc.AdjustOrder(ctx, service.AdjustOrderInput{GroupBuyID: other.gb.ID, UserID: victim.ID,
				Items: []service.DesiredQuantity{want(other.s, 2)}})
			return err
		}},
		{"SetOrderPickup", func(ctx context.Context) error {
			_, err := sh.svc.SetOrderPickup(ctx, service.SetOrderPickupInput{OrderID: theirs.ID, Pickup: homePickup})
			return err
		}},
		{"AddOrderAdjustment", func(ctx context.Context) error {
			_, err := sh.svc.AddOrderAdjustment(ctx, theirs.ID, "x", 1)
			return err
		}},
		{"UpdateOrderAdjustment", func(ctx context.Context) error {
			_, err := sh.svc.UpdateOrderAdjustment(ctx, adj.ID, "x", 1)
			return err
		}},
		{"DeleteOrderAdjustment", func(ctx context.Context) error {
			_, err := sh.svc.DeleteOrderAdjustment(ctx, adj.ID)
			return err
		}},
	}
	// B is open: A's organizer and B's own buyer see it but do not run it.
	// An adjustment's own ID is seen only by those who run B and the order's
	// owner, as a payment record's is: to anyone else it does not exist.
	_, strangerCtx := other.buyer(t)
	byAdjustmentID := map[string]bool{"UpdateOrderAdjustment": true, "DeleteOrderAdjustment": true}
	for _, c := range calls {
		foreign := domainerr.ErrPermissionDenied
		if byAdjustmentID[c.name] {
			foreign = domainerr.ErrNotFound
		}
		assert.ErrorIs(t, c.run(sh.orgCtx), foreign, c.name)
		assert.ErrorIs(t, c.run(strangerCtx), foreign, c.name+" by another buyer of B")
		assert.ErrorIs(t, c.run(theirCtx), domainerr.ErrPermissionDenied, c.name+" by the buyer")
		assert.ErrorIs(t, c.run(context.Background()), domainerr.ErrUnauthorized, c.name+" without login")
	}
	// B as a draft: NotFound.
	other.setStatus(t, "draft")
	for _, c := range calls {
		assert.ErrorIs(t, c.run(sh.orgCtx), domainerr.ErrNotFound, c.name)
	}
	assert.Equal(t, before, snapshot(), "B is untouched")

	// A spec of B inside A's AdjustOrder: the whole request is NotFound.
	_, _, err := sh.adjust(sh.orgCtx, mineU, nil, want(sh.s, 2), want(other.s, 1))
	assert.ErrorIs(t, err, domainerr.ErrNotFound)
	assert.Equal(t, map[string]int{sh.s.ID + "/unordered": 1}, sh.quantities(t, mine.ID))
	// IDs that do not exist.
	_, err = sh.svc.SetOrderPickup(sh.orgCtx, service.SetOrderPickupInput{OrderID: fixtures.ID("no-order"), Pickup: selfPickup})
	assert.ErrorIs(t, err, domainerr.ErrNotFound)
	_, err = sh.svc.AddOrderAdjustment(sh.orgCtx, fixtures.ID("no-order"), "x", 1)
	assert.ErrorIs(t, err, domainerr.ErrNotFound)
	_, err = sh.svc.UpdateOrderAdjustment(sh.orgCtx, fixtures.ID("no-adj"), "x", 1)
	assert.ErrorIs(t, err, domainerr.ErrNotFound)
	_, _, err = sh.svc.AdjustOrder(sh.orgCtx, service.AdjustOrderInput{GroupBuyID: fixtures.ID("no-gb"), UserID: mineU.ID,
		Items: []service.DesiredQuantity{want(sh.s, 1)}})
	assert.ErrorIs(t, err, domainerr.ErrNotFound)
}
