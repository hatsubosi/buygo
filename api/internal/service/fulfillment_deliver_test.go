package service_test

import (
	"context"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"

	"github.com/hatsubosi/buygo/api/internal/domain/domainerr"
	"github.com/hatsubosi/buygo/api/internal/domain/groupbuy"
	"github.com/hatsubosi/buygo/api/internal/domain/user"
	"github.com/hatsubosi/buygo/api/internal/service"
	"github.com/hatsubosi/buygo/api/internal/testutil/fixtures"
	"github.com/hatsubosi/buygo/api/internal/testutil/orderrow"
)

// deliver hands the items (all domestic ones when none are listed) of the
// order to its member as the organizer.
func (sh *shop) deliver(t *testing.T, orderID string, itemIDs ...string) *service.OrderView {
	t.Helper()
	v, err := sh.svc.MarkOrderDelivered(sh.orgCtx, orderID, itemIDs)
	require.NoError(t, err)
	return v
}

// statuses maps each item of the order, by spec, to its status.
func (sh *shop) statuses(t *testing.T, orderID string) map[string]string {
	t.Helper()
	out := map[string]string{}
	for _, r := range sh.items(t, orderID) {
		out[r.SpecID+"/"+r.Status] = r.Status
	}
	return out
}

func TestRule_IT11_DeliverPerOrder(t *testing.T) {
	sh := newShop(t)
	_, o1 := sh.buyerOrder(t, want(sh.s, 2), want(sh.m, 1))
	_, o2 := sh.buyerOrder(t, want(sh.s, 1))
	sh.advance(t, stUnordered, stDomestic, line(sh.s, 3))
	sh.advance(t, stUnordered, stOrdered, line(sh.m, 1))

	// By default: every item of this order that arrived domestically, and
	// only this order's.
	v := sh.deliver(t, o1)
	assert.Equal(t, o1, v.Order.ID)
	assert.Equal(t, map[string]string{sh.s.ID + "/delivered": "delivered", sh.m.ID + "/ordered": "ordered"}, sh.statuses(t, o1))
	assert.Equal(t, map[string]string{sh.s.ID + "/arrived_domestic": "arrived_domestic"}, sh.statuses(t, o2), "other orders do not change")
	for _, it := range v.Order.Items {
		if it.SpecID == sh.s.ID {
			assert.Equal(t, stDelivered, it.Status, "the response shows the new state")
		}
	}

	// Nothing left to hand over by default.
	_, err := sh.svc.MarkOrderDelivered(sh.orgCtx, o1, nil)
	assert.ErrorIs(t, err, domainerr.ErrFailedPrecondition)

	// Listing items: only those, even if others are domestic too.
	sh.clk.Advance(time.Minute)
	sh.advance(t, stOrdered, stDomestic, line(sh.m, 1))
	sh.deliver(t, o1, sh.itemID(t, o1, sh.m, stDomestic))
	assert.Equal(t, map[string]string{sh.s.ID + "/delivered": "delivered", sh.m.ID + "/delivered": "delivered"}, sh.statuses(t, o1))
	assert.Equal(t, string(stDomestic), sh.items(t, o2)[0].Status)

	// The money does not move: delivering is not paying.
	got, err := sh.svc.OrderAmounts(context.Background(), o2)
	require.NoError(t, err)
	assert.Equal(t, int64(25), got.Summary.Payable)
}

func TestRule_IT12_CannotDeliverUnorderedItems(t *testing.T) {
	sh := newShop(t)
	_, o := sh.buyerOrder(t, want(sh.s, 1), want(sh.m, 1), want(sh.snack, 1))
	sh.advance(t, stUnordered, stOrdered, line(sh.s, 1))
	unordered := sh.itemID(t, o, sh.m, stUnordered)
	valid := sh.itemID(t, o, sh.s, stOrdered)
	before := sh.items(t, o)

	// Unordered: refused, and the whole request with it (the valid item stays).
	_, err := sh.svc.MarkOrderDelivered(sh.orgCtx, o, []string{unordered})
	assert.ErrorIs(t, err, domainerr.ErrFailedPrecondition)
	_, err = sh.svc.MarkOrderDelivered(sh.orgCtx, o, []string{valid, unordered})
	assert.ErrorIs(t, err, domainerr.ErrFailedPrecondition)
	assert.Equal(t, before, sh.items(t, o))

	// Failed and delivered are terminal.
	sh.advance(t, stUnordered, stDomestic, line(sh.snack, 1))
	snack := sh.itemID(t, o, sh.snack, stDomestic)
	sh.deliver(t, o, snack)
	_, err = sh.svc.MarkOrderDelivered(sh.orgCtx, o, []string{snack})
	assert.ErrorIs(t, err, domainerr.ErrFailedPrecondition, "delivered")
	_, err = sh.svc.FailOrderItem(sh.orgCtx, unordered, nil)
	require.NoError(t, err)
	_, err = sh.svc.MarkOrderDelivered(sh.orgCtx, o, []string{unordered})
	assert.ErrorIs(t, err, domainerr.ErrFailedPrecondition, "failed")

	// By default nothing is deliverable: the ordered shirt has not arrived.
	_, err = sh.svc.MarkOrderDelivered(sh.orgCtx, o, nil)
	assert.ErrorIs(t, err, domainerr.ErrFailedPrecondition)

	// The same item twice is a malformed request.
	_, err = sh.svc.MarkOrderDelivered(sh.orgCtx, o, []string{valid, valid})
	assert.ErrorIs(t, err, domainerr.ErrInvalidArgument)
	assert.Equal(t, string(stOrdered), sh.itemStatus(t, valid))

	// An archived group buy does not change.
	require.NoError(t, sh.db.Exec(`UPDATE group_buys SET status = 'archived', archived_at = now() WHERE id = ?`, sh.gb.ID).Error)
	_, err = sh.svc.MarkOrderDelivered(sh.orgCtx, o, []string{valid})
	assert.ErrorIs(t, err, domainerr.ErrFailedPrecondition)
	assert.Equal(t, string(stOrdered), sh.itemStatus(t, valid))
}

func (sh *shop) itemStatus(t *testing.T, itemID string) string {
	t.Helper()
	var st string
	require.NoError(t, sh.db.Raw(`SELECT status FROM order_items WHERE id = ?`, itemID).Scan(&st).Error)
	return st
}

func TestRule_IT16_OverseasHandoverManagerOnly(t *testing.T) {
	sh := newShop(t)
	_, ctx := sh.buyer(t)
	o := sh.save(t, ctx, sh.order(want(sh.s, 1), want(sh.m, 1))).Order.ID
	memberOther, otherCtx := sh.buyer(t)
	_ = memberOther
	sh.save(t, otherCtx, sh.order(want(sh.s, 1)))
	sh.advance(t, stUnordered, stArrivedOS, line(sh.s, 2))
	item := sh.itemID(t, o, sh.s, stArrivedOS)
	before := sh.items(t, o)

	// A member of the same group buy sees it but does not run it: the
	// owner of the order included.
	for _, c := range []context.Context{ctx, otherCtx} {
		_, err := sh.svc.MarkOrderDelivered(c, o, []string{item})
		assert.ErrorIs(t, err, domainerr.ErrPermissionDenied)
	}
	assert.Equal(t, before, sh.items(t, o), "nothing changed")

	// The manager hands an item over that is still overseas.
	v := sh.deliver(t, o, item)
	assert.Equal(t, stDelivered, itemByID(v.Order, item).Status)
	assert.Equal(t, string(stDelivered), sh.itemStatus(t, item))
	// The unordered shirt M stays as it was; nothing is recorded on the order.
	assert.Equal(t, string(stUnordered), sh.itemStatus(t, sh.itemID(t, o, sh.m, stUnordered)))
	// The per-head cost share includes this order too: tested with the cost shares.

	// Overseas handover works from every status before domestic arrival,
	// and a delivered order still counts as a head in a per-head share.
	t.Run("from every overseas status", func(t *testing.T) {
		sh := newShop(t)
		orders := map[groupbuy.OrderItemStatus]string{}
		for _, st := range []groupbuy.OrderItemStatus{stOrdered, stShippedOS, stArrivedOS} {
			_, id := sh.buyerOrder(t, want(sh.s, 1))
			sh.advance(t, stUnordered, st, line(sh.s, 1))
			orders[st] = id
		}
		_, waiting := sh.buyerOrder(t, want(sh.s, 1)) // never delivered
		for st, id := range orders {
			item := sh.itemID(t, id, sh.s, st)
			v := sh.deliver(t, id, item)
			assert.Equal(t, stDelivered, itemByID(v.Order, item).Status, "delivered from %v", st)
			assert.Equal(t, string(stDelivered), sh.itemStatus(t, item), "delivered from %v", st)
		}

		c := sh.addCost(t, costInput("400", groupbuy.SplitPerHead))
		shares := byOrder(sh.confirmShare(t, c.ID).Cost.ConfirmedShares)
		assert.Equal(t, map[string]int64{
			orders[stOrdered]: 100, orders[stShippedOS]: 100, orders[stArrivedOS]: 100, waiting: 100,
		}, shares, "every head pays, the overseas-delivered ones included")
	})
}

func itemByID(o *groupbuy.Order, id string) *groupbuy.OrderItem {
	for _, it := range o.Items {
		if it.ID == id {
			return it
		}
	}
	return nil
}

func TestRule_OR14_ManagersReadOrderDetails(t *testing.T) {
	sh := newShop(t, withTransfer())
	other := newShopIn(t, sh.db, "other")
	owner, ctx := sh.buyer(t)
	in := sh.order(want(sh.s, 1))
	in.Contact = service.ContactInput{Platform: "line", Handle: "@owner-line", Note: "晚上才收得到"}
	in.Pickup = &service.PickupInput{Type: groupbuy.PickupTypeHome, RecipientName: "王小明", RecipientPhone: "0912345678", Address: "台北市中正區1號"}
	o := sh.save(t, ctx, in).Order.ID
	sh.addPayment(t, ctx, o, transfer("12345", 25))

	got, err := sh.svc.GetOrder(sh.orgCtx, o)
	require.NoError(t, err)
	assert.Equal(t, o, got.Order.ID)
	assert.Equal(t, owner.ID, got.Order.User.ID)
	assert.Equal(t, "@owner-line", got.Order.ContactHandle)
	assert.Equal(t, "晚上才收得到", got.Order.Note)
	assert.Equal(t, "王小明", got.Order.RecipientName)
	assert.Equal(t, "0912345678", got.Order.RecipientPhone)
	assert.Equal(t, "台北市中正區1號", got.Order.Address)
	require.Len(t, got.Order.Payments, 1)
	assert.Equal(t, "12345", got.Order.Payments[0].AccountLast5)
	assert.Equal(t, int64(25), got.Amounts.Goods)
	assert.Equal(t, int64(105), got.Amounts.Summary.Payable, "25 goods + 80 delivery")
	assert.Equal(t, int64(25), got.Amounts.Summary.Pending)

	// The sysadmin reads it too; a co-manager as well.
	admin := fixtures.User(t, sh.db, "sysadmin", user.RoleSysAdmin)
	_, err = sh.svc.GetOrder(fixtures.AuthContext(admin), o)
	require.NoError(t, err)
	comanager := fixtures.User(t, sh.db, "co-manager", user.RoleOrganizer)
	fixtures.GroupBuyManager(t, sh.db, sh.gb.ID, comanager.ID)
	_, err = sh.svc.GetOrder(fixtures.AuthContext(comanager), o)
	require.NoError(t, err)

	// The manager of another group buy sees that this one exists but does
	// not run it; so does a member, the buyer of this very order included
	// (they have their own screen, GetMyGroupBuyOrder).
	_, err = sh.svc.GetOrder(other.orgCtx, o)
	assert.ErrorIs(t, err, domainerr.ErrPermissionDenied)
	_, err = sh.svc.GetOrder(ctx, o)
	assert.ErrorIs(t, err, domainerr.ErrPermissionDenied)
	_, err = sh.svc.GetOrder(context.Background(), o)
	assert.ErrorIs(t, err, domainerr.ErrUnauthorized)
	_, err = sh.svc.GetOrder(sh.orgCtx, fixtures.ID("no-such-order"))
	assert.ErrorIs(t, err, domainerr.ErrNotFound)
}

func TestListManagerGroupBuys_DeliverableOrderCount(t *testing.T) {
	sh := newShop(t)
	other := newShopIn(t, sh.db, "other")
	_, o1 := sh.buyerOrder(t, want(sh.s, 1), want(sh.m, 1))
	_, o2 := sh.buyerOrder(t, want(sh.s, 1))
	_, o3 := sh.buyerOrder(t, want(sh.m, 1))
	other.buyerOrder(t, want(other.s, 1))
	count := func() int {
		list, _, err := sh.svc.ListManagerGroupBuys(sh.orgCtx, false, 0, 0)
		require.NoError(t, err)
		require.Len(t, list, 1)
		return list[0].DeliverableOrderCount
	}
	assert.Zero(t, count())

	// An order counts once however many of its items arrived.
	sh.advance(t, stUnordered, stDomestic, line(sh.s, 2), line(sh.m, 2))
	assert.Equal(t, 3, count(), "o1 has two items there, o2 one, o3 one")
	other.advance(t, stUnordered, stDomestic, line(other.s, 1))
	assert.Equal(t, 3, count(), "another group buy's orders do not count")

	// Delivered and failed items do not count; the other item still does.
	sh.deliver(t, o2)
	assert.Equal(t, 2, count())
	_, err := sh.svc.FailOrderItem(sh.orgCtx, sh.itemID(t, o3, sh.m, stDomestic), nil)
	require.NoError(t, err)
	assert.Equal(t, 1, count())
	sh.deliver(t, o1, sh.itemID(t, o1, sh.s, stDomestic))
	assert.Equal(t, 1, count(), "o1 still has the M shirt")
	sh.deliver(t, o1)
	assert.Zero(t, count())
}

// listShop builds the six-order group buy the list tests read, oldest first:
//
//	A deliverable (S arrived domestic), pays in full
//	B no pickup chosen, nothing paid
//	C store pickup via the store's system, not yet filled in; pays in full
//	D the same, filled in; pays in full
//	E a payment record waits for confirmation; nothing confirmed
//	F paid more than payable
type listShop struct {
	*shop
	a, b, c, d, e, f string
}

func newListShop(t *testing.T) *listShop {
	t.Helper()
	sh := newShop(t, withStoreLink("https://store.example/form"))
	ls := &listShop{shop: sh}
	confirm := func(order string, name string, amount int64) {
		fixtures.Payment(t, sh.db, name, fixtures.PaymentRow{OrderID: order, Status: orderrow.PaymentConfirmed,
			Amount: amount, RecordedBy: sh.org.ID, ConfirmedBy: sh.org.ID})
	}
	place := func(pickup groupbuy.PickupType) string {
		sh.clk.Advance(time.Minute)
		_, ctx := sh.buyer(t)
		in := sh.order(want(sh.s, 1))
		in.Pickup = &service.PickupInput{Type: pickup}
		return sh.save(t, ctx, in).Order.ID
	}
	ls.a = place(groupbuy.PickupTypeSelf)
	ls.b = place(groupbuy.PickupTypeSelf)
	require.NoError(t, sh.db.Exec(`UPDATE orders SET pickup_type = NULL, shipping_fee = 0 WHERE id = ?`, ls.b).Error)
	ls.c = place(groupbuy.PickupTypeStore)
	ls.d = place(groupbuy.PickupTypeStore)
	require.NoError(t, sh.db.Exec(`UPDATE orders SET pickup_external_done_at = now() WHERE id = ?`, ls.d).Error)
	ls.e = place(groupbuy.PickupTypeSelf)
	ls.f = place(groupbuy.PickupTypeSelf)

	confirm(ls.a, "pay-a", 25)
	confirm(ls.c, "pay-c", 85)
	confirm(ls.d, "pay-d", 85)
	confirm(ls.f, "pay-f", 100)
	fixtures.Payment(t, sh.db, "pay-e", fixtures.PaymentRow{OrderID: ls.e, Amount: 10, RecordedBy: sh.org.ID})
	// Only A has goods that arrived; the S unit of the others is unordered.
	require.NoError(t, sh.db.Exec(`UPDATE order_items SET status = 'arrived_domestic' WHERE order_id = ?`, ls.a).Error)
	return ls
}

func (ls *listShop) list(t *testing.T, in service.ListOrdersInput) *service.OrderList {
	t.Helper()
	in.GroupBuyID = ls.gb.ID
	got, err := ls.svc.ListGroupBuyOrders(ls.orgCtx, in)
	require.NoError(t, err)
	return got
}

func orderIDs(l *service.OrderList) []string {
	out := make([]string, 0, len(l.Orders))
	for _, v := range l.Orders {
		out = append(out, v.Order.ID)
	}
	return out
}

func TestListGroupBuyOrders_OldestFirstWithThreeCreationTimes(t *testing.T) {
	sh := newShop(t)
	// Created newest-last by the clock, but the IDs are drawn at random: the
	// result must follow created_at.
	_, o1 := sh.buyerOrder(t, want(sh.s, 1))
	sh.clk.Advance(time.Hour)
	_, o2 := sh.buyerOrder(t, want(sh.s, 1))
	sh.clk.Advance(time.Hour)
	_, o3 := sh.buyerOrder(t, want(sh.s, 1))

	got, err := sh.svc.ListGroupBuyOrders(sh.orgCtx, service.ListOrdersInput{GroupBuyID: sh.gb.ID})
	require.NoError(t, err)
	assert.Equal(t, []string{o1, o2, o3}, orderIDs(got))
	assert.Equal(t, 3, got.Total)
	assert.True(t, got.Orders[0].Order.CreatedAt.Before(got.Orders[1].Order.CreatedAt))
	assert.True(t, got.Orders[1].Order.CreatedAt.Before(got.Orders[2].Order.CreatedAt))
	assert.NotEmpty(t, got.Orders[0].Order.User.DisplayName, "member names come with the list")
	assert.Equal(t, int64(25), got.Orders[0].Amounts.Summary.Payable)

	// Paging uses the same order and reports the unpaged total.
	page, err := sh.svc.ListGroupBuyOrders(sh.orgCtx, service.ListOrdersInput{GroupBuyID: sh.gb.ID, Limit: 1, Offset: 1})
	require.NoError(t, err)
	assert.Equal(t, []string{o2}, orderIDs(page))
	assert.Equal(t, 3, page.Total)
	assert.Equal(t, 3, page.FilterCounts[groupbuy.OrderFilterAll])
}

func TestListGroupBuyOrders_Filters(t *testing.T) {
	ls := newListShop(t)
	all := []string{ls.a, ls.b, ls.c, ls.d, ls.e, ls.f}
	cases := []struct {
		name   string
		filter groupbuy.OrderFilter
		match  []string
	}{
		{"deliverable", groupbuy.OrderFilterDeliverable, []string{ls.a}},
		{"not fully paid", groupbuy.OrderFilterNotFullyPaid, []string{ls.b, ls.e}},
		{"no pickup chosen", groupbuy.OrderFilterNoPickupChosen, []string{ls.b}},
		{"store system pending", groupbuy.OrderFilterStoreSystemPending, []string{ls.c}},
		{"payment pending", groupbuy.OrderFilterPaymentPending, []string{ls.e}},
		{"overpaid", groupbuy.OrderFilterOverpaid, []string{ls.f}},
		{"all", groupbuy.OrderFilterAll, all},
	}
	for _, c := range cases {
		got := ls.list(t, service.ListOrdersInput{Filter: c.filter})
		assert.Equal(t, c.match, orderIDs(got), c.name)
		assert.Equal(t, len(c.match), got.Total, c.name)
		// The counts do not depend on the filter chosen.
		assert.Equal(t, map[groupbuy.OrderFilter]int{
			groupbuy.OrderFilterAll: 6, groupbuy.OrderFilterDeliverable: 1, groupbuy.OrderFilterNotFullyPaid: 2,
			groupbuy.OrderFilterNoPickupChosen: 1, groupbuy.OrderFilterStoreSystemPending: 1,
			groupbuy.OrderFilterPaymentPending: 1, groupbuy.OrderFilterOverpaid: 1,
		}, got.FilterCounts, c.name)
	}
	// Index 0 is the total of the group buy, and every filter has a key.
	got := ls.list(t, service.ListOrdersInput{Filter: groupbuy.OrderFilterOverpaid})
	assert.Equal(t, ls.orderCount(t), got.FilterCounts[groupbuy.OrderFilterAll])
	assert.Len(t, got.FilterCounts, 7)

	// A delivered item no longer makes an order deliverable.
	ls.deliver(t, ls.a)
	got = ls.list(t, service.ListOrdersInput{Filter: groupbuy.OrderFilterDeliverable})
	assert.Empty(t, got.Orders)
	assert.Zero(t, got.FilterCounts[groupbuy.OrderFilterDeliverable])
	assert.Equal(t, 6, got.FilterCounts[groupbuy.OrderFilterAll])

	// Store pickup that collects the details here has nothing to fill in at
	// the store's system (PK-05), so C no longer waits.
	require.NoError(t, ls.db.Exec(`UPDATE pickup_options SET info_mode = 'collect', external_url = NULL
		WHERE group_buy_id = ? AND type = 'store'`, ls.gb.ID).Error)
	got = ls.list(t, service.ListOrdersInput{Filter: groupbuy.OrderFilterStoreSystemPending})
	assert.Empty(t, got.Orders)
	assert.Zero(t, got.FilterCounts[groupbuy.OrderFilterStoreSystemPending])
}

func TestListGroupBuyOrders_QueryNarrowsRowsNotCounts(t *testing.T) {
	ls := newListShop(t)
	// Buyers are named "<title>-buyer-<letter>", in creation order.
	require.NoError(t, ls.db.Exec(`UPDATE orders SET contact_handle = '@100%_sure' WHERE id = ?`, ls.c).Error)

	byName := ls.list(t, service.ListOrdersInput{Query: "BUYER-c"})
	assert.Equal(t, []string{ls.b}, orderIDs(byName), "case-insensitive; the second buyer is c")
	assert.Equal(t, 1, byName.Total)
	assert.Equal(t, 6, byName.FilterCounts[groupbuy.OrderFilterAll], "counts ignore the query")
	assert.Equal(t, 2, byName.FilterCounts[groupbuy.OrderFilterNotFullyPaid])

	byHandle := ls.list(t, service.ListOrdersInput{Query: "@100%_SURE"})
	assert.Equal(t, []string{ls.c}, orderIDs(byHandle))
	// % and _ are plain characters, not wildcards.
	assert.Equal(t, []string{ls.c}, orderIDs(ls.list(t, service.ListOrdersInput{Query: "%"})), "only the handle holding a percent sign")
	assert.Empty(t, ls.list(t, service.ListOrdersInput{Query: "@1%sure"}).Orders)
	assert.Empty(t, ls.list(t, service.ListOrdersInput{Query: "1_0"}).Orders)
	assert.Empty(t, ls.list(t, service.ListOrdersInput{Query: "no-one-is-called-this"}).Orders)

	// The query and the filter combine; the total is what matches both.
	both := ls.list(t, service.ListOrdersInput{Query: "@buyer", Filter: groupbuy.OrderFilterNotFullyPaid})
	assert.Equal(t, []string{ls.b, ls.e}, orderIDs(both))
	assert.Equal(t, 2, both.Total)
	none := ls.list(t, service.ListOrdersInput{Query: "@100%", Filter: groupbuy.OrderFilterNotFullyPaid})
	assert.Empty(t, none.Orders)
	assert.Equal(t, 2, none.FilterCounts[groupbuy.OrderFilterNotFullyPaid])
}

// countStatements counts the SQL statements db runs from now on.
func countStatements(t *testing.T, db *gorm.DB) *atomic.Int64 {
	t.Helper()
	var n atomic.Int64
	count := func(*gorm.DB) { n.Add(1) }
	require.NoError(t, db.Callback().Query().Register("test:count_query", count))
	require.NoError(t, db.Callback().Raw().Register("test:count_raw", count))
	require.NoError(t, db.Callback().Row().Register("test:count_row", count))
	require.NoError(t, db.Callback().Create().Register("test:count_create", count))
	require.NoError(t, db.Callback().Update().Register("test:count_update", count))
	require.NoError(t, db.Callback().Delete().Register("test:count_delete", count))
	return &n
}

func TestListGroupBuyOrders_StatementCountDoesNotGrowWithOrders(t *testing.T) {
	sh := newShop(t, withTransfer())
	n := countStatements(t, sh.db)
	place := func(count int) {
		for range count {
			ctx, o := sh.ordered(t)
			sh.addPayment(t, ctx, o.ID, cash(5))
		}
	}
	measure := func() (int64, *service.OrderList) {
		before := n.Load()
		got, err := sh.svc.ListGroupBuyOrders(sh.orgCtx, service.ListOrdersInput{GroupBuyID: sh.gb.ID, Limit: 100})
		require.NoError(t, err)
		return n.Load() - before, got
	}

	place(5)
	small, got := measure()
	require.Len(t, got.Orders, 5)
	place(45)
	large, got := measure()
	require.Len(t, got.Orders, 50)
	assert.Equal(t, 50, got.Total)
	assert.Equal(t, small, large, "the same number of statements for 5 and for 50 orders")
	assert.Positive(t, small)
	assert.LessOrEqual(t, large, int64(16)) // 14, then one more batched read each for tracking numbers and for which orders are VIPs'
	for _, v := range got.Orders {
		assert.Equal(t, int64(5), v.Amounts.Summary.Pending, "the amounts come from the aggregate")
		assert.Len(t, v.Order.Payments, 1)
	}
}

func TestRule_AZ01_ForeignIdsRejected_ManagerOrders(t *testing.T) {
	sh := newShop(t)
	other := newShopIn(t, sh.db, "other")
	_, mine1 := sh.buyerOrder(t, want(sh.s, 1))
	_, mine2 := sh.buyerOrder(t, want(sh.s, 1))
	victim, theirs := other.buyerOrder(t, want(other.s, 2))
	sh.advance(t, stUnordered, stDomestic, line(sh.s, 2))
	other.advance(t, stUnordered, stDomestic, line(other.s, 2))
	theirItem := other.itemID(t, theirs, other.s, stDomestic)
	mine1Item := sh.itemID(t, mine1, sh.s, stDomestic)
	mine2Item := sh.itemID(t, mine2, sh.s, stDomestic)
	otherBefore := other.allItems(t)
	mineBefore := sh.allItems(t)

	// B is open: A's manager can see it, not run it.
	_, err := sh.svc.GetOrder(sh.orgCtx, theirs)
	assert.ErrorIs(t, err, domainerr.ErrPermissionDenied)
	_, err = sh.svc.MarkOrderDelivered(sh.orgCtx, theirs, nil)
	assert.ErrorIs(t, err, domainerr.ErrPermissionDenied)
	_, err = sh.svc.MarkOrderDelivered(sh.orgCtx, theirs, []string{theirItem})
	assert.ErrorIs(t, err, domainerr.ErrPermissionDenied)
	_, err = sh.svc.ListGroupBuyOrders(sh.orgCtx, service.ListOrdersInput{GroupBuyID: other.gb.ID})
	assert.ErrorIs(t, err, domainerr.ErrPermissionDenied)
	_, err = sh.svc.MarkOrderDelivered(fixtures.AuthContext(victim), theirs, nil)
	assert.ErrorIs(t, err, domainerr.ErrPermissionDenied, "the buyer is no manager")
	assert.Equal(t, otherBefore, other.allItems(t), "B is untouched")

	// An item of another order of the same group buy: the whole request is
	// NotFound, the valid item included.
	_, err = sh.svc.MarkOrderDelivered(sh.orgCtx, mine1, []string{mine2Item})
	assert.ErrorIs(t, err, domainerr.ErrNotFound)
	_, err = sh.svc.MarkOrderDelivered(sh.orgCtx, mine1, []string{mine1Item, mine2Item})
	assert.ErrorIs(t, err, domainerr.ErrNotFound)
	// An item of B inside A's request.
	_, err = sh.svc.MarkOrderDelivered(sh.orgCtx, mine1, []string{mine1Item, theirItem})
	assert.ErrorIs(t, err, domainerr.ErrNotFound)
	_, err = sh.svc.MarkOrderDelivered(sh.orgCtx, mine1, []string{fixtures.ID("no-such-item")})
	assert.ErrorIs(t, err, domainerr.ErrNotFound)
	assert.Equal(t, mineBefore, sh.allItems(t), "A is untouched by the rejected requests")
	assert.Equal(t, otherBefore, other.allItems(t), "B is untouched")

	// B as a draft nobody else can see: NotFound, same as a missing ID.
	require.NoError(t, sh.db.Exec(`UPDATE group_buys SET status = 'draft' WHERE id = ?`, other.gb.ID).Error)
	_, err = sh.svc.GetOrder(sh.orgCtx, theirs)
	assert.ErrorIs(t, err, domainerr.ErrNotFound)
	_, err = sh.svc.MarkOrderDelivered(sh.orgCtx, theirs, []string{theirItem})
	assert.ErrorIs(t, err, domainerr.ErrNotFound)
	_, err = sh.svc.ListGroupBuyOrders(sh.orgCtx, service.ListOrdersInput{GroupBuyID: other.gb.ID})
	assert.ErrorIs(t, err, domainerr.ErrNotFound)
	assert.Equal(t, otherBefore, other.allItems(t), "B is untouched")

	// IDs that do not exist; no login.
	_, err = sh.svc.GetOrder(sh.orgCtx, fixtures.ID("no-such-order"))
	assert.ErrorIs(t, err, domainerr.ErrNotFound)
	_, err = sh.svc.MarkOrderDelivered(sh.orgCtx, fixtures.ID("no-such-order"), nil)
	assert.ErrorIs(t, err, domainerr.ErrNotFound)
	_, err = sh.svc.ListGroupBuyOrders(sh.orgCtx, service.ListOrdersInput{GroupBuyID: fixtures.ID("no-such-gb")})
	assert.ErrorIs(t, err, domainerr.ErrNotFound)
	_, err = sh.svc.MarkOrderDelivered(context.Background(), mine1, nil)
	assert.ErrorIs(t, err, domainerr.ErrUnauthorized)
	_, err = sh.svc.ListGroupBuyOrders(context.Background(), service.ListOrdersInput{GroupBuyID: sh.gb.ID})
	assert.ErrorIs(t, err, domainerr.ErrUnauthorized)
	assert.Equal(t, mineBefore, sh.allItems(t))
}
