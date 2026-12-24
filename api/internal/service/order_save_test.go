package service_test

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"

	"github.com/hatsubosi/buygo/api/internal/adapter/repository/postgres"
	"github.com/hatsubosi/buygo/api/internal/domain/domainerr"
	"github.com/hatsubosi/buygo/api/internal/domain/groupbuy"
	"github.com/hatsubosi/buygo/api/internal/domain/payment"
	"github.com/hatsubosi/buygo/api/internal/domain/user"
	"github.com/hatsubosi/buygo/api/internal/service"
	"github.com/hatsubosi/buygo/api/internal/testutil/clock"
	"github.com/hatsubosi/buygo/api/internal/testutil/fixtures"
	"github.com/hatsubosi/buygo/api/internal/testutil/pgtest"
)

var orderT0 = time.Date(2026, 12, 1, 10, 0, 0, 0, time.UTC)

// shop is an open JPY group buy at 0.25 (rounded half up) with self pickup
// (free), home delivery (80) and store pickup (60), and:
//   - "snack": 40 yen (10 dollars), its default spec, at most 5 in all and 3 per person;
//   - "shirt": 100 yen (25 dollars), specs "S" and "M", no limits.
type shop struct {
	db      *gorm.DB
	clk     *clock.Fake
	svc     *service.GroupBuyService
	org     *user.User
	gb      *groupbuy.GroupBuy
	snack   *groupbuy.ProductSpec
	s, m    *groupbuy.ProductSpec
	orgCtx  context.Context
	buyerNo int
}

type shopOption func(*service.GroupBuySettingsInput)

func withNotice(text string) shopOption {
	return func(in *service.GroupBuySettingsInput) { in.NoticeText = text }
}

func withPickupTiming(t groupbuy.PickupTiming) shopOption {
	return func(in *service.GroupBuySettingsInput) { in.PickupTiming = t }
}

func withPricing(m groupbuy.PricingMode) shopOption {
	return func(in *service.GroupBuySettingsInput) { in.PricingMode = m }
}

func withStoreLink(url string) shopOption {
	return func(in *service.GroupBuySettingsInput) {
		for i := range in.PickupOptions {
			if in.PickupOptions[i].Type == groupbuy.PickupTypeStore {
				in.PickupOptions[i].InfoMode = groupbuy.PickupInfoModeExternalLink
				in.PickupOptions[i].ExternalURL = url
			}
		}
	}
}

func newShop(t *testing.T, opts ...shopOption) *shop {
	t.Helper()
	db := pgtest.New(t)
	return newShopIn(t, db, "shop", opts...)
}

func newShopIn(t *testing.T, db *gorm.DB, name string, opts ...shopOption) *shop {
	t.Helper()
	clk := clock.New(orderT0)
	svc := service.NewGroupBuyService(postgres.NewGroupBuyRepository(db), clk.Now)
	org := fixtures.User(t, db, name+"-organizer", user.RoleOrganizer)
	ctx := fixtures.AuthContext(org)

	in := snackSettings("0.25", groupbuy.RoundingConfig{Method: groupbuy.RoundingMethodRound})
	in.Title = name
	in.Payment = &service.PaymentSettingsInput{CashEnabled: true}
	in.PickupOptions = []service.PickupOptionInput{
		{Type: groupbuy.PickupTypeSelf},
		{Type: groupbuy.PickupTypeHome, Fee: 80},
		{Type: groupbuy.PickupTypeStore, Fee: 60, InfoMode: groupbuy.PickupInfoModeCollect},
	}
	for _, o := range opts {
		o(&in)
	}
	created, err := svc.CreateGroupBuy(ctx, in)
	require.NoError(t, err)
	gbID := created.GroupBuy.ID

	five, three := 5, 3
	snack, err := svc.AddProduct(ctx, gbID, service.ProductInput{Name: "snack", PriceOriginal: "40",
		Specs: []service.SpecInput{{MaxQuantity: &five, PerPersonLimit: &three}}})
	require.NoError(t, err)
	shirt, err := svc.AddProduct(ctx, gbID, service.ProductInput{Name: "shirt", PriceOriginal: "100",
		Specs: []service.SpecInput{{Name: "S"}, {Name: "M"}}})
	require.NoError(t, err)
	_, err = svc.UpdateGroupBuyStatus(ctx, gbID, groupbuy.GroupBuyStatusActive, nil, false)
	require.NoError(t, err)
	view, err := svc.GetGroupBuy(ctx, gbID)
	require.NoError(t, err)

	sh := &shop{db: db, clk: clk, svc: svc, org: org, gb: view.GroupBuy, snack: snack.Specs[0], orgCtx: ctx}
	for _, sp := range shirt.Specs {
		switch sp.Name {
		case "S":
			sh.s = sp
		case "M":
			sh.m = sp
		}
	}
	require.NotNil(t, sh.s)
	require.NotNil(t, sh.m)
	return sh
}

func (sh *shop) buyer(t *testing.T) (*user.User, context.Context) {
	t.Helper()
	sh.buyerNo++
	u := fixtures.User(t, sh.db, sh.gb.Title+"-buyer-"+string(rune('a'+sh.buyerNo)), user.RoleUser)
	return u, fixtures.AuthContext(u)
}

func want(spec *groupbuy.ProductSpec, qty int) service.DesiredQuantity {
	return service.DesiredQuantity{SpecID: spec.ID, Quantity: qty}
}

var lineContact = service.ContactInput{Platform: "line", Handle: "@buyer"}

// order builds a first-save request: contact, self pickup, the given wants.
func (sh *shop) order(items ...service.DesiredQuantity) service.SaveMyOrderInput {
	return service.SaveMyOrderInput{
		GroupBuyID: sh.gb.ID,
		Items:      items,
		Contact:    lineContact,
		Pickup:     &service.PickupInput{Type: groupbuy.PickupTypeSelf},
	}
}

// change builds a later save: contact and wants only.
func (sh *shop) change(items ...service.DesiredQuantity) service.SaveMyOrderInput {
	return service.SaveMyOrderInput{GroupBuyID: sh.gb.ID, Items: items, Contact: lineContact}
}

func (sh *shop) save(t *testing.T, ctx context.Context, in service.SaveMyOrderInput) *service.OrderView {
	t.Helper()
	v, cancelled, err := sh.svc.SaveMyOrder(ctx, in)
	require.NoError(t, err)
	require.False(t, cancelled)
	require.NotNil(t, v)
	return v
}

type itemRow struct {
	SpecID    string
	Quantity  int
	Status    string
	UnitPrice *int64
	OrderedAt time.Time
}

// items reads the order's items straight from the table, oldest first.
func (sh *shop) items(t *testing.T, orderID string) []itemRow {
	t.Helper()
	var rows []itemRow
	require.NoError(t, sh.db.Raw(`SELECT spec_id, quantity, status, unit_price, ordered_at FROM order_items
		WHERE order_id = ? ORDER BY ordered_at, id`, orderID).Scan(&rows).Error)
	return rows
}

func (sh *shop) orderCount(t *testing.T) int {
	t.Helper()
	var n int64
	require.NoError(t, sh.db.Raw(`SELECT count(*) FROM orders WHERE group_buy_id = ?`, sh.gb.ID).Scan(&n).Error)
	return int(n)
}

func (sh *shop) setItemStatus(t *testing.T, orderID, specID, status string) {
	t.Helper()
	require.NoError(t, sh.db.Exec(`UPDATE order_items SET status = ? WHERE order_id = ? AND spec_id = ?`, status, orderID, specID).Error)
}

// requireReason asserts the error is sentinel (which fixes the Connect code,
// A-17) and carries reason.
func requireReason(t *testing.T, err error, sentinel error, reason string) {
	t.Helper()
	require.Error(t, err)
	assert.ErrorIs(t, err, sentinel)
	got, _ := domainerr.ReasonOf(err)
	assert.Equal(t, reason, got)
}

func TestRule_OR01_OneOrderPerUserPerGroupBuy(t *testing.T) {
	pgtest.FailOnDeadlock(t, pgtest.New(t))
	sh := newShop(t)
	buyer, ctx := sh.buyer(t)

	const n = 8
	var wg sync.WaitGroup
	errs := make([]error, n)
	for i := range n {
		wg.Add(1)
		go func() {
			defer wg.Done()
			_, _, errs[i] = sh.svc.SaveMyOrder(ctx, sh.order(want(sh.s, 2)))
		}()
	}
	wg.Wait()
	for i, err := range errs {
		assert.NoError(t, err, "save %d", i)
	}

	var orders []string
	require.NoError(t, sh.db.Raw(`SELECT id FROM orders WHERE group_buy_id = ? AND user_id = ?`, sh.gb.ID, buyer.ID).Scan(&orders).Error)
	require.Len(t, orders, 1)
	var total int64
	require.NoError(t, sh.db.Raw(`SELECT COALESCE(sum(quantity), 0) FROM order_items WHERE order_id = ?`, orders[0]).Scan(&total).Error)
	assert.Equal(t, int64(2), total, "every save asked for 2 in all")

	// A second save is the same order.
	v := sh.save(t, ctx, sh.change(want(sh.s, 3)))
	assert.Equal(t, orders[0], v.Order.ID)
}

// Two first saves by one user on different specs do not queue on a spec
// lock, so they race on the order insert: still one order, both succeed.
func TestRule_OR01_FirstSavesOnDifferentSpecs(t *testing.T) {
	db := pgtest.New(t)
	pgtest.FailOnDeadlock(t, db)
	for i := range 5 {
		sh := newShopIn(t, db, fmt.Sprintf("race%d", i))
		_, ctx := sh.buyer(t)
		var wg sync.WaitGroup
		errs := make([]error, 2)
		start := make(chan struct{})
		for j, spec := range []*groupbuy.ProductSpec{sh.s, sh.m} {
			wg.Add(1)
			go func() {
				defer wg.Done()
				<-start
				_, _, errs[j] = sh.svc.SaveMyOrder(ctx, sh.order(want(spec, 1)))
			}()
		}
		close(start)
		wg.Wait()
		require.NoError(t, errs[0])
		require.NoError(t, errs[1])
		require.Equal(t, 1, sh.orderCount(t))
	}
}

func TestRule_OR02_SaveRejectedWhenNotOpen(t *testing.T) {
	sh := newShop(t)
	_, ctx := sh.buyer(t)

	setStatus := func(status string, deadline *time.Time) {
		require.NoError(t, sh.db.Exec(`UPDATE group_buys SET `+fixtures.StatusTo+`, deadline = ? WHERE id = ?`, status, deadline, sh.gb.ID).Error)
	}

	setStatus("closed", nil)
	_, _, err := sh.svc.SaveMyOrder(ctx, sh.order(want(sh.s, 1)))
	requireReason(t, err, domainerr.ErrFailedPrecondition, domainerr.ReasonNotOpen)

	past := orderT0.Add(-time.Minute)
	setStatus("open", &past)
	_, _, err = sh.svc.SaveMyOrder(ctx, sh.order(want(sh.s, 1)))
	requireReason(t, err, domainerr.ErrFailedPrecondition, domainerr.ReasonNotOpen)

	// Drafts and archived group buys are invisible to members.
	setStatus("draft", nil)
	_, _, err = sh.svc.SaveMyOrder(ctx, sh.order(want(sh.s, 1)))
	assert.ErrorIs(t, err, domainerr.ErrNotFound)
	setStatus("archived", nil)
	_, _, err = sh.svc.SaveMyOrder(ctx, sh.order(want(sh.s, 1)))
	assert.ErrorIs(t, err, domainerr.ErrNotFound)
	assert.Zero(t, sh.orderCount(t))

	future := orderT0.Add(time.Hour)
	setStatus("open", &future)
	sh.save(t, ctx, sh.order(want(sh.s, 1)))
	assert.Equal(t, 1, sh.orderCount(t))
}

func TestRule_OR03_SaveConvertsDesiredTotalsToItemChanges(t *testing.T) {
	sh := newShop(t)
	_, ctx := sh.buyer(t)

	v := sh.save(t, ctx, sh.order(want(sh.s, 2), want(sh.m, 1)))
	sh.clk.Advance(time.Minute)
	// More S, fewer M (to none), snack added; the request does not list
	// what stays.
	sh.save(t, ctx, sh.change(want(sh.s, 5), want(sh.m, 0), want(sh.snack, 1)))
	rows := sh.items(t, v.Order.ID)
	totals := map[string]int{}
	for _, r := range rows {
		totals[r.SpecID] += r.Quantity
	}
	assert.Equal(t, map[string]int{sh.s.ID: 5, sh.snack.ID: 1}, totals)

	// A spec left out of the request keeps its quantity.
	sh.save(t, ctx, sh.change(want(sh.m, 4)))
	totals = map[string]int{}
	for _, r := range sh.items(t, v.Order.ID) {
		totals[r.SpecID] += r.Quantity
	}
	assert.Equal(t, map[string]int{sh.s.ID: 5, sh.m.ID: 4, sh.snack.ID: 1}, totals)

	// Negative quantities are rejected.
	_, _, err := sh.svc.SaveMyOrder(ctx, sh.change(want(sh.s, -1)))
	assert.ErrorIs(t, err, domainerr.ErrInvalidArgument)
}

func TestRule_OR04_AddingMoreCreatesNewItemWithNewTime(t *testing.T) {
	sh := newShop(t)
	_, ctx := sh.buyer(t)
	v := sh.save(t, ctx, sh.order(want(sh.s, 2)))
	first := sh.items(t, v.Order.ID)
	require.Len(t, first, 1)
	assert.True(t, first[0].OrderedAt.Equal(orderT0))

	sh.clk.Advance(time.Hour)
	sh.save(t, ctx, sh.change(want(sh.s, 5)))
	rows := sh.items(t, v.Order.ID)
	require.Len(t, rows, 2)
	assert.Equal(t, 2, rows[0].Quantity)
	assert.True(t, rows[0].OrderedAt.Equal(orderT0), "the first item keeps its time")
	assert.Equal(t, 3, rows[1].Quantity)
	assert.True(t, rows[1].OrderedAt.Equal(orderT0.Add(time.Hour)))
	assert.Equal(t, "unordered", rows[1].Status)
}

func TestRule_OR05_ReducingTakesFromLatestUnorderedFirst(t *testing.T) {
	sh := newShop(t)
	_, ctx := sh.buyer(t)
	v := sh.save(t, ctx, sh.order(want(sh.s, 2))) // t0: 2
	sh.clk.Advance(time.Hour)
	sh.save(t, ctx, sh.change(want(sh.s, 5))) // t1: 3
	sh.clk.Advance(time.Hour)
	sh.save(t, ctx, sh.change(want(sh.s, 9))) // t2: 4

	// Down to 4: t2's 4 go, then 1 of t1's 3.
	sh.save(t, ctx, sh.change(want(sh.s, 4)))
	rows := sh.items(t, v.Order.ID)
	require.Len(t, rows, 2)
	assert.Equal(t, []int{2, 2}, []int{rows[0].Quantity, rows[1].Quantity})
	assert.True(t, rows[1].OrderedAt.Equal(orderT0.Add(time.Hour)))

	// The earliest item is ordered: reducing skips it and takes the later one.
	require.NoError(t, sh.db.Exec(`UPDATE order_items SET status = 'ordered' WHERE order_id = ? AND ordered_at = ?`, v.Order.ID, orderT0).Error)
	sh.save(t, ctx, sh.change(want(sh.s, 3)))
	rows = sh.items(t, v.Order.ID)
	require.Len(t, rows, 2)
	assert.Equal(t, itemRow{SpecID: sh.s.ID, Quantity: 2, Status: "ordered"}, itemRow{SpecID: rows[0].SpecID, Quantity: rows[0].Quantity, Status: rows[0].Status})
	assert.Equal(t, 1, rows[1].Quantity)
	assert.Equal(t, "unordered", rows[1].Status)

	// A failed item neither counts nor is touched.
	require.NoError(t, sh.db.Exec(`UPDATE order_items SET status = 'failed' WHERE order_id = ? AND status = 'unordered'`, v.Order.ID).Error)
	sh.save(t, ctx, sh.change(want(sh.s, 4)))
	rows = sh.items(t, v.Order.ID)
	require.Len(t, rows, 3)
	assert.Equal(t, "failed", rows[1].Status)
	assert.Equal(t, 1, rows[1].Quantity)
	assert.Equal(t, 2, rows[2].Quantity, "4 wanted, 2 ordered, the failed 1 does not count")
}

func TestRule_OR06_CannotGoBelowLockedQuantity(t *testing.T) {
	sh := newShop(t)
	_, ctx := sh.buyer(t)
	v := sh.save(t, ctx, sh.order(want(sh.s, 3)))
	sh.setItemStatus(t, v.Order.ID, sh.s.ID, "arrived_domestic")
	sh.clk.Advance(time.Minute)
	sh.save(t, ctx, sh.change(want(sh.s, 5)))

	_, _, err := sh.svc.SaveMyOrder(ctx, sh.change(want(sh.s, 2)))
	requireReason(t, err, domainerr.ErrFailedPrecondition, domainerr.ReasonBelowLocked)
	d, _ := domainerr.DetailOf(err)
	assert.Equal(t, sh.s.ID, d.SpecID)

	// Exactly the locked quantity is fine: the unordered 2 go.
	sh.save(t, ctx, sh.change(want(sh.s, 3)))
	rows := sh.items(t, v.Order.ID)
	require.Len(t, rows, 1)
	assert.Equal(t, "arrived_domestic", rows[0].Status)
}

func TestRule_OR08_PerPersonLimitEnforced(t *testing.T) {
	sh := newShop(t)
	_, ctx := sh.buyer(t)
	_, _, err := sh.svc.SaveMyOrder(ctx, sh.order(want(sh.snack, 4)))
	requireReason(t, err, domainerr.ErrResourceExhausted, domainerr.ReasonPerPersonLimit)
	d, _ := domainerr.DetailOf(err)
	assert.Equal(t, sh.snack.ID, d.SpecID)
	assert.Zero(t, sh.orderCount(t), "nothing is left behind")

	v := sh.save(t, ctx, sh.order(want(sh.snack, 3)))
	_, _, err = sh.svc.SaveMyOrder(ctx, sh.change(want(sh.snack, 4)))
	requireReason(t, err, domainerr.ErrResourceExhausted, domainerr.ReasonPerPersonLimit)

	// Failed items do not count toward the limit.
	sh.setItemStatus(t, v.Order.ID, sh.snack.ID, "failed")
	sh.save(t, ctx, sh.change(want(sh.snack, 3)))

	// The total cap (5 over everyone) is a separate check: 3 of it are
	// taken, another buyer can have 2 but not 3.
	_, ctx2 := sh.buyer(t)
	_, _, err = sh.svc.SaveMyOrder(ctx2, sh.order(want(sh.snack, 3)))
	requireReason(t, err, domainerr.ErrResourceExhausted, domainerr.ReasonQuantityExceeded)
	d, _ = domainerr.DetailOf(err)
	assert.Equal(t, sh.snack.ID, d.SpecID)
	assert.Equal(t, 2, d.Remaining)
	sh.save(t, ctx2, sh.order(want(sh.snack, 2)))
}

func TestRule_OR09_UnitPricePinnedAtAdd(t *testing.T) {
	sh := newShop(t)
	_, ctx := sh.buyer(t)
	v := sh.save(t, ctx, sh.order(want(sh.s, 1)))
	require.Equal(t, int64(25), sh.s.PriceFinal)

	// The organizer raises the price to 200 yen (50 dollars).
	_, err := sh.svc.UpdateProduct(sh.orgCtx, sh.s.ProductID, service.ProductInput{Name: "shirt", PriceOriginal: "200",
		Specs: []service.SpecInput{{ID: sh.s.ID, Name: "S"}, {ID: sh.m.ID, Name: "M"}}}, nil)
	require.NoError(t, err)
	sh.clk.Advance(time.Minute)
	v = sh.save(t, ctx, sh.change(want(sh.s, 2)))

	rows := sh.items(t, v.Order.ID)
	require.Len(t, rows, 2)
	require.NotNil(t, rows[0].UnitPrice)
	require.NotNil(t, rows[1].UnitPrice)
	assert.Equal(t, int64(25), *rows[0].UnitPrice, "pinned before the change")
	assert.Equal(t, int64(50), *rows[1].UnitPrice, "the price when added")
	assert.Equal(t, int64(75), v.Amounts.Goods)

	// Whole-order pricing pins nothing.
	whole := newShopIn(t, sh.db, "whole", withPricing(groupbuy.PricingModeWholeOrder))
	_, ctx = whole.buyer(t)
	v = whole.save(t, ctx, whole.order(want(whole.s, 1)))
	rows = whole.items(t, v.Order.ID)
	require.Len(t, rows, 1)
	assert.Nil(t, rows[0].UnitPrice)
	assert.Equal(t, int64(25), v.Amounts.Goods)
}

func TestRule_OR10_NoticeAgreementRequiredOnce(t *testing.T) {
	sh := newShop(t, withNotice("Read me"))
	_, ctx := sh.buyer(t)

	_, _, err := sh.svc.SaveMyOrder(ctx, sh.order(want(sh.s, 1)))
	requireReason(t, err, domainerr.ErrInvalidArgument, domainerr.ReasonNoticeRequired)
	assert.Zero(t, sh.orderCount(t))

	in := sh.order(want(sh.s, 1))
	in.NoticeAgreed = true
	v := sh.save(t, ctx, in)
	require.NotNil(t, v.Order.NoticeAgreedAt)
	assert.True(t, v.Order.NoticeAgreedAt.Equal(orderT0))

	// Later saves need no agreement, also after the notice changes.
	require.NoError(t, sh.db.Exec(`UPDATE group_buys SET notice_text = 'Read me again' WHERE id = ?`, sh.gb.ID).Error)
	sh.clk.Advance(time.Hour)
	v = sh.save(t, ctx, sh.change(want(sh.s, 2)))
	assert.True(t, v.Order.NoticeAgreedAt.Equal(orderT0), "the first agreement stays")

	// An order a manager created has no agreement: the member's first own
	// save needs it.
	other, otherCtx := sh.buyer(t)
	managed := fixtures.Order(t, sh.db, "managed", sh.gb.ID, other.ID, fixtures.OrderLine{ProductID: sh.s.ProductID, SpecID: sh.s.ID, Quantity: 1, UnitPrice: ptr(int64(25))})
	fixtures.OrderPickup(t, sh.db, managed, groupbuy.PickupTypeSelf)
	_, _, err = sh.svc.SaveMyOrder(otherCtx, sh.change(want(sh.s, 2)))
	requireReason(t, err, domainerr.ErrInvalidArgument, domainerr.ReasonNoticeRequired)
	agreed := sh.change(want(sh.s, 2))
	agreed.NoticeAgreed = true
	v = sh.save(t, otherCtx, agreed)
	assert.Equal(t, managed, v.Order.ID)
	assert.NotNil(t, v.Order.NoticeAgreedAt)

	// No notice, no agreement needed.
	plain := newShopIn(t, sh.db, "plain")
	_, plainCtx := plain.buyer(t)
	v = plain.save(t, plainCtx, plain.order(want(plain.s, 1)))
	assert.Nil(t, v.Order.NoticeAgreedAt)
}

func TestRule_OR11_ContactRequired(t *testing.T) {
	sh := newShop(t)
	_, ctx := sh.buyer(t)
	for name, c := range map[string]service.ContactInput{
		"no platform":      {Handle: "@x"},
		"unknown platform": {Platform: "fax", Handle: "@x"},
		"no handle":        {Platform: "line"},
		"blank handle":     {Platform: "line", Handle: "   "},
	} {
		in := sh.order(want(sh.s, 1))
		in.Contact = c
		_, _, err := sh.svc.SaveMyOrder(ctx, in)
		assert.ErrorIs(t, err, domainerr.ErrInvalidArgument, name)
	}
	assert.Zero(t, sh.orderCount(t))

	v := sh.save(t, ctx, sh.order(want(sh.s, 1)))
	assert.Equal(t, "line", v.Order.ContactPlatform)
	assert.Equal(t, "@buyer", v.Order.ContactHandle)
	assert.Empty(t, v.Order.Note, "the note is optional")

	// Every save replaces the whole contact, and needs it.
	in := sh.change()
	in.Contact = service.ContactInput{Platform: "discord", Handle: "buyer#1", Note: "after 6pm"}
	v = sh.save(t, ctx, in)
	assert.Equal(t, "discord", v.Order.ContactPlatform)
	assert.Equal(t, "after 6pm", v.Order.Note)
	in.Contact = service.ContactInput{}
	_, _, err := sh.svc.SaveMyOrder(ctx, in)
	assert.ErrorIs(t, err, domainerr.ErrInvalidArgument)
}

func TestRule_OR13_SavingEmptyOrderCancelsIt(t *testing.T) {
	sh := newShop(t)
	buyer, ctx := sh.buyer(t)
	v := sh.save(t, ctx, sh.order(want(sh.s, 1), want(sh.m, 2)))

	// Only contact: nothing is cancelled.
	sh.save(t, ctx, sh.change())

	got, cancelled, err := sh.svc.SaveMyOrder(ctx, sh.change(want(sh.s, 0), want(sh.m, 0)))
	require.NoError(t, err)
	assert.True(t, cancelled)
	assert.Nil(t, got)
	assert.Zero(t, sh.orderCount(t))

	// With a confirmed payment the whole save is refused.
	v = sh.save(t, ctx, sh.order(want(sh.s, 1)))
	fixtures.Payment(t, sh.db, "paid", fixtures.PaymentRow{OrderID: v.Order.ID, Status: "confirmed", Amount: 25, RecordedBy: buyer.ID})
	_, _, err = sh.svc.SaveMyOrder(ctx, sh.change(want(sh.s, 0)))
	requireReason(t, err, domainerr.ErrFailedPrecondition, domainerr.ReasonHasConfirmedPayment)
	assert.Len(t, sh.items(t, v.Order.ID), 1, "rolled back")

	// A failed item keeps the order: it is not empty.
	_, otherCtx := sh.buyer(t)
	o2 := sh.save(t, otherCtx, sh.order(want(sh.s, 1), want(sh.m, 1)))
	sh.setItemStatus(t, o2.Order.ID, sh.m.ID, "failed")
	got, cancelled, err = sh.svc.SaveMyOrder(otherCtx, sh.change(want(sh.s, 0)))
	require.NoError(t, err)
	assert.False(t, cancelled)
	require.NotNil(t, got)
	assert.Len(t, got.Order.Items, 1)

	// An empty order a manager left is not cancelled by a contact-only save.
	third, thirdCtx := sh.buyer(t)
	empty := fixtures.Order(t, sh.db, "empty", sh.gb.ID, third.ID)
	fixtures.OrderPickup(t, sh.db, empty, groupbuy.PickupTypeSelf)
	got = sh.save(t, thirdCtx, sh.change())
	assert.Equal(t, empty, got.Order.ID)
}

func TestRule_OR14_OrderPrivateToOwnerAndManagers(t *testing.T) {
	sh := newShop(t)
	owner, ctx := sh.buyer(t)
	mine := sh.save(t, ctx, sh.order(want(sh.s, 1)))
	_, otherCtx := sh.buyer(t)

	got, err := sh.svc.GetMyGroupBuyOrder(otherCtx, sh.gb.ID)
	require.NoError(t, err)
	assert.Nil(t, got, "the other user has no order here, and never sees the owner's")
	list, total, err := sh.svc.GetMyOrders(otherCtx, 0, 0)
	require.NoError(t, err)
	assert.Empty(t, list)
	assert.Zero(t, total)

	got, err = sh.svc.GetMyGroupBuyOrder(ctx, sh.gb.ID)
	require.NoError(t, err)
	require.NotNil(t, got)
	assert.Equal(t, mine.Order.ID, got.Order.ID)
	assert.Equal(t, owner.ID, got.Order.UserID)

	_, err = sh.svc.GetMyGroupBuyOrder(context.Background(), sh.gb.ID)
	assert.ErrorIs(t, err, domainerr.ErrUnauthorized)
}

func TestRule_OR15_UserCannotSetItemStatus(t *testing.T) {
	sh := newShop(t)
	_, ctx := sh.buyer(t)
	v := sh.save(t, ctx, sh.order(want(sh.s, 2)))
	sh.setItemStatus(t, v.Order.ID, sh.s.ID, "ordered")
	sh.clk.Advance(time.Minute)
	v = sh.save(t, ctx, sh.change(want(sh.s, 3)))
	rows := sh.items(t, v.Order.ID)
	require.Len(t, rows, 2)
	assert.Equal(t, "ordered", rows[0].Status, "a save never moves an item")
	assert.Equal(t, "unordered", rows[1].Status, "added items always start unordered")
	// The request carries no status at all (DesiredQuantity is spec and quantity).
}

func TestRule_OR17_DuplicateSpecInRequestRejected(t *testing.T) {
	sh := newShop(t)
	_, ctx := sh.buyer(t)
	_, _, err := sh.svc.SaveMyOrder(ctx, sh.order(want(sh.s, 1), want(sh.m, 1), want(sh.s, 2)))
	assert.ErrorIs(t, err, domainerr.ErrInvalidArgument)
	_, noReason := domainerr.ReasonOf(err)
	assert.False(t, noReason, "no reason for this input error (A-17)")
	assert.Zero(t, sh.orderCount(t))
}

func TestRule_OR18_TextLengthLimits(t *testing.T) {
	sh := newShop(t)
	zh := func(n int) string { return strings.Repeat("台", n) }
	home := func(addr, name, phone string) *service.PickupInput {
		return &service.PickupInput{Type: groupbuy.PickupTypeHome, Address: addr, RecipientName: name, RecipientPhone: phone}
	}
	cases := []struct {
		name string
		edit func(*service.SaveMyOrderInput)
		ok   bool
	}{
		{"address 200", func(in *service.SaveMyOrderInput) { in.Pickup = home(zh(200), "王", "0912") }, true},
		{"address 201", func(in *service.SaveMyOrderInput) { in.Pickup = home(zh(201), "王", "0912") }, false},
		{"recipient 50", func(in *service.SaveMyOrderInput) { in.Pickup = home("台北", zh(50), "0912") }, true},
		{"recipient 51", func(in *service.SaveMyOrderInput) { in.Pickup = home("台北", zh(51), "0912") }, false},
		{"phone 51", func(in *service.SaveMyOrderInput) { in.Pickup = home("台北", "王", strings.Repeat("9", 51)) }, false},
		{"store 50", func(in *service.SaveMyOrderInput) {
			in.Pickup = &service.PickupInput{Type: groupbuy.PickupTypeStore, StoreBrand: zh(50), StoreName: zh(50), RecipientName: "王", RecipientPhone: "0912"}
		}, true},
		{"store brand 51", func(in *service.SaveMyOrderInput) {
			in.Pickup = &service.PickupInput{Type: groupbuy.PickupTypeStore, StoreBrand: zh(51), StoreName: "店", RecipientName: "王", RecipientPhone: "0912"}
		}, false},
		{"store name 51", func(in *service.SaveMyOrderInput) {
			in.Pickup = &service.PickupInput{Type: groupbuy.PickupTypeStore, StoreBrand: "7", StoreName: zh(51), RecipientName: "王", RecipientPhone: "0912"}
		}, false},
		{"note 500", func(in *service.SaveMyOrderInput) { in.Contact.Note = zh(500) }, true},
		{"note 501", func(in *service.SaveMyOrderInput) { in.Contact.Note = zh(501) }, false},
		{"handle 100", func(in *service.SaveMyOrderInput) { in.Contact.Handle = zh(100) }, true},
		{"handle 101", func(in *service.SaveMyOrderInput) { in.Contact.Handle = zh(101) }, false},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			_, bctx := sh.buyer(t)
			in := sh.order(want(sh.s, 1))
			c.edit(&in)
			_, _, err := sh.svc.SaveMyOrder(bctx, in)
			if c.ok {
				assert.NoError(t, err)
			} else {
				assert.ErrorIs(t, err, domainerr.ErrInvalidArgument)
			}
		})
	}
}

func TestRule_PK03_PickupRequiredAtOrderWhenTimingAtOrder(t *testing.T) {
	sh := newShop(t)
	_, ctx := sh.buyer(t)
	_, _, err := sh.svc.SaveMyOrder(ctx, sh.change(want(sh.s, 1)))
	requireReason(t, err, domainerr.ErrInvalidArgument, domainerr.ReasonPickupRequired)
	assert.Zero(t, sh.orderCount(t))

	in := sh.order(want(sh.s, 1))
	in.Pickup = &service.PickupInput{Type: groupbuy.PickupTypeHome, Address: "台北市", RecipientName: "王", RecipientPhone: "0912"}
	v := sh.save(t, ctx, in)
	assert.Equal(t, groupbuy.PickupTypeHome, v.Order.PickupType)
	assert.Equal(t, int64(80), v.Order.ShippingFee, "the fee is recorded with the choice")
	assert.Equal(t, int64(25+80), v.Amounts.Summary.Payable)

	// Later saves keep the pickup without sending it.
	v = sh.save(t, ctx, sh.change(want(sh.s, 2)))
	assert.Equal(t, groupbuy.PickupTypeHome, v.Order.PickupType)
	assert.Equal(t, "台北市", v.Order.Address)

	// A type the group buy does not offer, or missing fields, is rejected.
	in = sh.change()
	in.Pickup = &service.PickupInput{Type: groupbuy.PickupTypeStore}
	_, _, err = sh.svc.SaveMyOrder(ctx, in)
	assert.ErrorIs(t, err, domainerr.ErrInvalidArgument)
	require.NoError(t, sh.db.Exec(`DELETE FROM pickup_options WHERE group_buy_id = ? AND type = 'store'`, sh.gb.ID).Error)
	in.Pickup = &service.PickupInput{Type: groupbuy.PickupTypeStore, StoreBrand: "7", StoreName: "店", RecipientName: "王", RecipientPhone: "0912"}
	_, _, err = sh.svc.SaveMyOrder(ctx, in)
	assert.ErrorIs(t, err, domainerr.ErrInvalidArgument)

	// Changing to self pickup clears the address and the fee.
	in.Pickup = &service.PickupInput{Type: groupbuy.PickupTypeSelf, Address: "ignored"}
	v = sh.save(t, ctx, in)
	assert.Equal(t, groupbuy.PickupTypeSelf, v.Order.PickupType)
	assert.Empty(t, v.Order.Address)
	assert.Empty(t, v.Order.RecipientName)
	assert.Zero(t, v.Order.ShippingFee)
}

func TestSaveMyOrder_PickupAtArrivalRejectsPickup(t *testing.T) {
	sh := newShop(t, withPickupTiming(groupbuy.PickupTimingAtArrival))
	_, ctx := sh.buyer(t)
	_, _, err := sh.svc.SaveMyOrder(ctx, sh.order(want(sh.s, 1)))
	assert.ErrorIs(t, err, domainerr.ErrInvalidArgument)
	_, hasReason := domainerr.ReasonOf(err)
	assert.False(t, hasReason)
	assert.Zero(t, sh.orderCount(t))

	v := sh.save(t, ctx, sh.change(want(sh.s, 1)))
	assert.Equal(t, groupbuy.PickupTypeUnspecified, v.Order.PickupType)
	assert.Zero(t, v.Order.ShippingFee)
}

func TestSaveMyOrder_StoreLinkModeClearsFields(t *testing.T) {
	sh := newShop(t, withStoreLink("https://store.example/fill"))
	_, ctx := sh.buyer(t)
	in := sh.order(want(sh.s, 1))
	in.Pickup = &service.PickupInput{Type: groupbuy.PickupTypeStore, StoreBrand: "7", RecipientName: "王"}
	v := sh.save(t, ctx, in)
	assert.Equal(t, groupbuy.PickupTypeStore, v.Order.PickupType)
	assert.Empty(t, v.Order.StoreBrand)
	assert.Empty(t, v.Order.RecipientName)
	assert.Equal(t, "https://store.example/fill", v.PickupExternalURL, "the group-wide link applies")
}

func TestSaveMyOrder_FirstSaveWithoutQuantityRejected(t *testing.T) {
	sh := newShop(t)
	_, ctx := sh.buyer(t)
	for _, in := range []service.SaveMyOrderInput{sh.order(), sh.order(want(sh.s, 0), want(sh.m, 0))} {
		_, _, err := sh.svc.SaveMyOrder(ctx, in)
		assert.ErrorIs(t, err, domainerr.ErrInvalidArgument)
	}
	assert.Zero(t, sh.orderCount(t))
}

func TestSaveMyOrder_Unauthenticated(t *testing.T) {
	sh := newShop(t)
	_, _, err := sh.svc.SaveMyOrder(context.Background(), sh.order(want(sh.s, 1)))
	assert.ErrorIs(t, err, domainerr.ErrUnauthorized)
	_, _, err = sh.svc.SaveMyOrder(context.Background(), service.SaveMyOrderInput{GroupBuyID: fixtures.ID("nope")})
	assert.ErrorIs(t, err, domainerr.ErrUnauthorized)

	_, ctx := sh.buyer(t)
	_, _, err = sh.svc.SaveMyOrder(ctx, service.SaveMyOrderInput{GroupBuyID: fixtures.ID("nope"), Items: []service.DesiredQuantity{want(sh.s, 1)}, Contact: lineContact})
	assert.ErrorIs(t, err, domainerr.ErrNotFound)
}

func TestRule_AZ01_ForeignIdsRejected_SaveMyOrder(t *testing.T) {
	sh := newShop(t)
	other := newShopIn(t, sh.db, "other")
	_, ctx := sh.buyer(t)

	_, _, err := sh.svc.SaveMyOrder(ctx, sh.order(want(sh.s, 1), want(other.s, 1)))
	assert.ErrorIs(t, err, domainerr.ErrNotFound)
	_, _, err = sh.svc.SaveMyOrder(ctx, sh.order(service.DesiredQuantity{SpecID: fixtures.ID("no-such-spec"), Quantity: 1}))
	assert.ErrorIs(t, err, domainerr.ErrNotFound)
	assert.Zero(t, sh.orderCount(t))
	assert.Zero(t, other.orderCount(t), "the other group buy is untouched")
}

func TestOrderHints_CanEditItems(t *testing.T) {
	sh := newShop(t)
	_, ctx := sh.buyer(t)
	v := sh.save(t, ctx, sh.order(want(sh.s, 1)))
	assert.True(t, v.CanEditItems)

	deadline := orderT0.Add(time.Hour)
	require.NoError(t, sh.db.Exec(`UPDATE group_buys SET deadline = ? WHERE id = ?`, deadline, sh.gb.ID).Error)
	got, err := sh.svc.GetMyGroupBuyOrder(ctx, sh.gb.ID)
	require.NoError(t, err)
	assert.True(t, got.CanEditItems)
	sh.clk.Set(deadline)
	got, err = sh.svc.GetMyGroupBuyOrder(ctx, sh.gb.ID)
	require.NoError(t, err)
	assert.False(t, got.CanEditItems, "past the deadline")
}

func TestOrderHints_CanCancel(t *testing.T) {
	sh := newShop(t)
	buyer, ctx := sh.buyer(t)
	v := sh.save(t, ctx, sh.order(want(sh.s, 1), want(sh.m, 1)))
	assert.True(t, v.CanCancel)

	get := func() *service.OrderView {
		got, err := sh.svc.GetMyGroupBuyOrder(ctx, sh.gb.ID)
		require.NoError(t, err)
		return got
	}
	sh.setItemStatus(t, v.Order.ID, sh.m.ID, "failed")
	assert.True(t, get().CanCancel, "failed items do not block")
	sh.setItemStatus(t, v.Order.ID, sh.s.ID, "ordered")
	assert.False(t, get().CanCancel, "an item is ordered")
	sh.setItemStatus(t, v.Order.ID, sh.s.ID, "unordered")
	fixtures.Payment(t, sh.db, "pending", fixtures.PaymentRow{OrderID: v.Order.ID, Amount: 25, RecordedBy: buyer.ID})
	assert.True(t, get().CanCancel, "a pending payment does not block")
	fixtures.Payment(t, sh.db, "confirmed", fixtures.PaymentRow{OrderID: v.Order.ID, Status: "confirmed", Amount: 25, RecordedBy: buyer.ID})
	assert.False(t, get().CanCancel, "a confirmed payment blocks")
	require.NoError(t, sh.db.Exec(`DELETE FROM payments WHERE order_id = ?`, v.Order.ID).Error)
	require.NoError(t, sh.db.Exec(`UPDATE group_buys SET status = 'closed' WHERE id = ?`, sh.gb.ID).Error)
	assert.False(t, get().CanCancel, "not open")
}

func TestOrderHints_NeedsPickupChoice(t *testing.T) {
	sh := newShop(t)
	_, ctx := sh.buyer(t)
	v := sh.save(t, ctx, sh.order(want(sh.s, 1)))
	assert.False(t, v.NeedsPickupChoice, "chosen")

	// A manager-made order without pickup in an at-order group buy.
	other, otherCtx := sh.buyer(t)
	fixtures.Order(t, sh.db, "made", sh.gb.ID, other.ID, fixtures.OrderLine{ProductID: sh.s.ProductID, SpecID: sh.s.ID, Quantity: 1, UnitPrice: ptr(int64(25))})
	got, err := sh.svc.GetMyGroupBuyOrder(otherCtx, sh.gb.ID)
	require.NoError(t, err)
	assert.True(t, got.NeedsPickupChoice)

	later := newShopIn(t, sh.db, "later", withPickupTiming(groupbuy.PickupTimingAtArrival))
	_, laterCtx := later.buyer(t)
	lv := later.save(t, laterCtx, later.change(want(later.s, 1), want(later.m, 1)))
	assert.False(t, lv.NeedsPickupChoice, "nothing arrived yet")
	later.setItemStatus(t, lv.Order.ID, later.m.ID, "arrived_domestic")
	got, err = later.svc.GetMyGroupBuyOrder(laterCtx, later.gb.ID)
	require.NoError(t, err)
	assert.True(t, got.NeedsPickupChoice, "an item arrived")
}

func TestOrderHints_PaymentTimingChanged(t *testing.T) {
	sh := newShop(t)
	_, ctx := sh.buyer(t)
	v := sh.save(t, ctx, sh.order(want(sh.s, 1)))
	assert.False(t, v.PaymentTimingChanged)
	assert.Equal(t, groupbuy.PaymentTimingAtOrder, v.GroupBuy.PaymentTiming)

	get := func() bool {
		got, err := sh.svc.GetMyGroupBuyOrder(ctx, sh.gb.ID)
		require.NoError(t, err)
		return got.PaymentTimingChanged
	}
	require.NoError(t, sh.db.Exec(`UPDATE group_buys SET payment_timing_changed_at = ? WHERE id = ?`, orderT0.Add(-time.Hour), sh.gb.ID).Error)
	assert.False(t, get(), "changed before the order")
	require.NoError(t, sh.db.Exec(`UPDATE group_buys SET payment_timing_changed_at = ? WHERE id = ?`, orderT0, sh.gb.ID).Error)
	assert.False(t, get(), "not later than the order")
	require.NoError(t, sh.db.Exec(`UPDATE group_buys SET payment_timing_changed_at = ? WHERE id = ?`, orderT0.Add(time.Second), sh.gb.ID).Error)
	assert.True(t, get(), "changed after the order")
}

func TestGetMyOrders_ActionableFirstThenNewest(t *testing.T) {
	db := pgtest.New(t)
	a := newShopIn(t, db, "a")
	b := newShopIn(t, db, "b")
	c := newShopIn(t, db, "c")
	d := newShopIn(t, db, "d")
	me := fixtures.User(t, db, "me", user.RoleUser)
	ctx := fixtures.AuthContext(me)

	// a: oldest, unpaid at-order → to act on (owes).
	fixtures.OrderAt(t, db, "oa", a.gb.ID, me.ID, orderT0, fixtures.OrderLine{ProductID: a.s.ProductID, SpecID: a.s.ID, Quantity: 1, UnitPrice: ptr(int64(25))})
	fixtures.OrderPickup(t, db, fixtures.ID("oa"), groupbuy.PickupTypeSelf)
	// b: paid in full, pickup chosen → nothing to do.
	fixtures.OrderAt(t, db, "ob", b.gb.ID, me.ID, orderT0.Add(time.Hour), fixtures.OrderLine{ProductID: b.s.ProductID, SpecID: b.s.ID, Quantity: 1, UnitPrice: ptr(int64(25))})
	fixtures.OrderPickup(t, db, fixtures.ID("ob"), groupbuy.PickupTypeSelf)
	fixtures.Payment(t, db, "pb", fixtures.PaymentRow{OrderID: fixtures.ID("ob"), Status: "confirmed", Amount: 25, RecordedBy: me.ID})
	// c: newest, nothing to pay, but no pickup in an at-order group buy → to act on.
	fixtures.OrderAt(t, db, "oc", c.gb.ID, me.ID, orderT0.Add(2*time.Hour))
	// d: owes, but archived → listed, not first.
	fixtures.OrderAt(t, db, "od", d.gb.ID, me.ID, orderT0.Add(3*time.Hour), fixtures.OrderLine{ProductID: d.s.ProductID, SpecID: d.s.ID, Quantity: 1, UnitPrice: ptr(int64(25))})
	fixtures.OrderPickup(t, db, fixtures.ID("od"), groupbuy.PickupTypeSelf)
	require.NoError(t, db.Exec(`UPDATE group_buys SET status = 'archived', archived_at = now() WHERE id = ?`, d.gb.ID).Error)

	list, total, err := a.svc.GetMyOrders(ctx, 0, 0)
	require.NoError(t, err)
	assert.Equal(t, 4, total)
	var ids []string
	for _, v := range list {
		ids = append(ids, v.Order.ID)
	}
	assert.Equal(t, []string{fixtures.ID("oc"), fixtures.ID("oa"), fixtures.ID("od"), fixtures.ID("ob")}, ids)
	assert.Equal(t, payment.StatusPaid, list[3].Amounts.Summary.Status)
	assert.Equal(t, "b", list[3].GroupBuy.Title)

	// Paging keeps the order.
	page, total, err := a.svc.GetMyOrders(ctx, 2, 1)
	require.NoError(t, err)
	assert.Equal(t, 4, total)
	require.Len(t, page, 2)
	assert.Equal(t, fixtures.ID("oa"), page[0].Order.ID)
	assert.Equal(t, fixtures.ID("od"), page[1].Order.ID)

	// Once all of a's amount is reported there is nothing to do on it.
	fixtures.Payment(t, db, "pa", fixtures.PaymentRow{OrderID: fixtures.ID("oa"), Status: "pending", Amount: 25, RecordedBy: me.ID})
	list, _, err = a.svc.GetMyOrders(ctx, 0, 0)
	require.NoError(t, err)
	ids = nil
	for _, v := range list {
		ids = append(ids, v.Order.ID)
	}
	assert.Equal(t, []string{fixtures.ID("oc"), fixtures.ID("od"), fixtures.ID("ob"), fixtures.ID("oa")}, ids)

	_, _, err = a.svc.GetMyOrders(context.Background(), 0, 0)
	assert.ErrorIs(t, err, domainerr.ErrUnauthorized)
}

func TestGetMyGroupBuyOrder_Visibility(t *testing.T) {
	sh := newShop(t)
	_, ctx := sh.buyer(t)
	got, err := sh.svc.GetMyGroupBuyOrder(ctx, sh.gb.ID)
	require.NoError(t, err)
	assert.Nil(t, got, "no order yet")
	v := sh.save(t, ctx, sh.order(want(sh.s, 1)))

	// The owner still sees the order after the group buy is archived.
	require.NoError(t, sh.db.Exec(`UPDATE group_buys SET status = 'archived', archived_at = now() WHERE id = ?`, sh.gb.ID).Error)
	got, err = sh.svc.GetMyGroupBuyOrder(ctx, sh.gb.ID)
	require.NoError(t, err)
	require.NotNil(t, got)
	assert.Equal(t, v.Order.ID, got.Order.ID)

	// Someone without an order there gets NotFound, as for any invisible group buy.
	_, otherCtx := sh.buyer(t)
	_, err = sh.svc.GetMyGroupBuyOrder(otherCtx, sh.gb.ID)
	assert.ErrorIs(t, err, domainerr.ErrNotFound)
	_, err = sh.svc.GetMyGroupBuyOrder(otherCtx, fixtures.ID("no-such-gb"))
	assert.ErrorIs(t, err, domainerr.ErrNotFound)
}

func TestOrderView_Details(t *testing.T) {
	sh := newShop(t)
	buyer, ctx := sh.buyer(t)
	require.NoError(t, sh.db.Exec(`UPDATE pickup_options SET note = '面交（限雙北）' WHERE group_buy_id = ? AND type = 'self'`, sh.gb.ID).Error)
	v := sh.save(t, ctx, sh.order(want(sh.s, 2), want(sh.snack, 1)))
	assert.Equal(t, sh.gb.Title, v.GroupBuy.Title)
	require.NotNil(t, v.Order.User)
	assert.Equal(t, buyer.ID, v.Order.User.ID)
	assert.Equal(t, "面交（限雙北）", v.PickupNote)
	assert.Equal(t, int64(2*25+10), v.Amounts.Goods)
	require.Len(t, v.Order.Items, 2)
	names := map[string]string{}
	for _, it := range v.Order.Items {
		p, s := v.ItemNames(it)
		names[it.SpecID] = p + "/" + s
	}
	assert.Equal(t, map[string]string{sh.s.ID: "shirt/S", sh.snack.ID: "snack/"}, names)
}

func TestGroupBuyLock_RevertToDraftVsFirstOrder(t *testing.T) {
	db := pgtest.New(t)
	pgtest.FailOnDeadlock(t, db)
	for i := range 20 {
		sh := newShopIn(t, db, fmt.Sprintf("race-%d", i))
		_, ctx := sh.buyer(t)
		var wg sync.WaitGroup
		var saveErr, revertErr error
		wg.Add(2)
		go func() {
			defer wg.Done()
			_, _, saveErr = sh.svc.SaveMyOrder(ctx, sh.order(want(sh.s, 1)))
		}()
		go func() {
			defer wg.Done()
			_, revertErr = sh.svc.UpdateGroupBuyStatus(sh.orgCtx, sh.gb.ID, groupbuy.GroupBuyStatusDraft, nil, false)
		}()
		wg.Wait()

		switch {
		case revertErr == nil:
			assert.ErrorIs(t, saveErr, domainerr.ErrNotFound, "run %d: reverted first, the order must fail", i)
		case saveErr == nil:
			assert.True(t, errors.Is(revertErr, domainerr.ErrFailedPrecondition), "run %d: ordered first, revert must fail: %v", i, revertErr)
		default:
			t.Fatalf("run %d: both failed: save %v, revert %v", i, saveErr, revertErr)
		}
		var bad int64
		require.NoError(t, sh.db.Raw(`SELECT count(*) FROM group_buys g WHERE g.id = ? AND g.status = 'draft'
			AND EXISTS (SELECT 1 FROM orders o WHERE o.group_buy_id = g.id)`, sh.gb.ID).Scan(&bad).Error)
		require.Zero(t, bad, "run %d: a draft group buy with an order", i)
	}
}

// The response is computed from the products as they are when the save
// commits: a price change that commits while the save waits on the spec
// lock shows in the save's own amounts (whole-order pricing pins nothing).
func TestSaveMyOrder_ResponseSeesChangesCommittedWhileWaiting(t *testing.T) {
	pgtest.FailOnDeadlock(t, pgtest.New(t))
	sh := newShop(t, withPricing(groupbuy.PricingModeWholeOrder))
	_, ctx := sh.buyer(t)
	tx := sh.db.Begin()
	require.NoError(t, tx.Exec(`SELECT id FROM product_specs WHERE id = ? FOR UPDATE`, sh.s.ID).Error)
	require.NoError(t, tx.Exec(`UPDATE products SET price_original = 200, name = 'renamed' WHERE id = ?`, sh.s.ProductID).Error)
	done := make(chan struct{})
	var v *service.OrderView
	var err error
	go func() {
		defer close(done)
		v, _, err = sh.svc.SaveMyOrder(ctx, sh.order(want(sh.s, 1)))
	}()
	time.Sleep(300 * time.Millisecond) // let the save block on the spec lock
	require.NoError(t, tx.Commit().Error)
	<-done
	require.NoError(t, err)
	again, err := sh.svc.GetMyGroupBuyOrder(ctx, sh.gb.ID)
	require.NoError(t, err)
	assert.Equal(t, int64(50), again.Amounts.Goods, "200 × 0.25")
	assert.Equal(t, again.Amounts.Goods, v.Amounts.Goods)
	product, _ := v.ItemNames(v.Order.Items[0])
	assert.Equal(t, "renamed", product)
}

func TestRule_PR13_OrderTakesPriceOfItsSpec(t *testing.T) {
	sh := newShop(t)
	// lotion: the 150ml spec follows the product's 1000 yen, the 300ml spec
	// has its own 2000 yen; at 0.25 they convert to 250 and 500 dollars.
	p, err := sh.svc.AddProduct(sh.orgCtx, sh.gb.ID, lotion())
	require.NoError(t, err)
	small, big := specByName(t, p, "150ml"), specByName(t, p, "300ml")
	require.EqualValues(t, 250, small.PriceFinal)
	require.EqualValues(t, 500, big.PriceFinal)

	_, ctx := sh.buyer(t)
	v := sh.save(t, ctx, sh.order(want(small, 2), want(big, 3)))

	unit := map[string]int64{}
	for _, r := range sh.items(t, v.Order.ID) {
		require.NotNil(t, r.UnitPrice)
		unit[r.SpecID] = *r.UnitPrice
	}
	assert.Equal(t, int64(250), unit[small.ID], "the spec that follows its product")
	assert.Equal(t, int64(500), unit[big.ID], "the spec with its own price")
	assert.Equal(t, int64(2*250+3*500), v.Amounts.Goods)
}
