package service_test

import (
	"context"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/hatsubosi/buygo/api/internal/domain/domainerr"
	"github.com/hatsubosi/buygo/api/internal/domain/groupbuy"
	"github.com/hatsubosi/buygo/api/internal/domain/user"
	"github.com/hatsubosi/buygo/api/internal/service"
	"github.com/hatsubosi/buygo/api/internal/testutil/fixtures"
	"github.com/hatsubosi/buygo/api/internal/testutil/pgtest"
)

const (
	stUnordered = groupbuy.OrderItemStatusUnordered
	stOrdered   = groupbuy.OrderItemStatusOrdered
	stArrivedOS = groupbuy.OrderItemStatusArrivedOverseas
	stShippedOS = groupbuy.OrderItemStatusShippedOverseas
	stDomestic  = groupbuy.OrderItemStatusArrivedDomestic
	stDelivered = groupbuy.OrderItemStatusDelivered
	stFailed    = groupbuy.OrderItemStatusFailed
)

func line(spec *groupbuy.ProductSpec, qty int) service.SpecLine {
	return service.SpecLine{SpecID: spec.ID, Quantity: qty}
}

func (sh *shop) advanceInput(from, to groupbuy.OrderItemStatus, lines ...service.SpecLine) service.AdvanceInput {
	return service.AdvanceInput{GroupBuyID: sh.gb.ID, From: from, To: to, Lines: lines}
}

// buyerOrder places an order for a new buyer one minute after the previous
// one (so ordered_at gives the order of the buyers) and returns the buyer
// and the order ID.
func (sh *shop) buyerOrder(t *testing.T, items ...service.DesiredQuantity) (*user.User, string) {
	t.Helper()
	sh.clk.Advance(time.Minute)
	u, ctx := sh.buyer(t)
	return u, sh.save(t, ctx, sh.order(items...)).Order.ID
}

func (sh *shop) advance(t *testing.T, from, to groupbuy.OrderItemStatus, lines ...service.SpecLine) []*groupbuy.Allocation {
	t.Helper()
	got, err := sh.svc.AdvanceStatus(sh.orgCtx, sh.advanceInput(from, to, lines...))
	require.NoError(t, err)
	return got
}

type fullItemRow struct {
	ID        string
	OrderID   string
	ProductID string
	SpecID    string
	Quantity  int
	Status    string
	UnitPrice *int64
	OrderedAt time.Time
}

// allItems reads every item of the group buy, by order time then ID.
func (sh *shop) allItems(t *testing.T) []fullItemRow {
	t.Helper()
	var rows []fullItemRow
	require.NoError(t, sh.db.Raw(`SELECT oi.id, oi.order_id, oi.product_id, oi.spec_id, oi.quantity, oi.status, oi.unit_price, oi.ordered_at
		FROM order_items oi JOIN orders o ON o.id = oi.order_id
		WHERE o.group_buy_id = ? ORDER BY oi.ordered_at, oi.id`, sh.gb.ID).Scan(&rows).Error)
	return rows
}

// quantityIn sums the spec's quantity in the status, straight from the table.
func (sh *shop) quantityIn(t *testing.T, spec *groupbuy.ProductSpec, st groupbuy.OrderItemStatus) int {
	t.Helper()
	var n int64
	require.NoError(t, sh.db.Raw(`SELECT COALESCE(sum(quantity), 0) FROM order_items WHERE spec_id = ? AND status = ?`,
		spec.ID, string(st)).Scan(&n).Error)
	return int(n)
}

// moved is one allocation as the tests compare it.
type moved struct {
	OrderID string
	Qty     int
	Split   bool
	Left    int
}

func movedOf(as []*groupbuy.Allocation) []moved {
	out := make([]moved, 0, len(as))
	for _, a := range as {
		out = append(out, moved{OrderID: a.OrderID, Qty: a.Quantity, Split: a.Split, Left: a.LeftBehind})
	}
	return out
}

func positive(as []*groupbuy.Allocation) []*groupbuy.Allocation {
	var out []*groupbuy.Allocation
	for _, a := range as {
		if a.Quantity > 0 {
			out = append(out, a)
		}
	}
	return out
}

func TestRule_IT01_StatusOnlyMovesForwardMaySkip(t *testing.T) {
	sh := newShop(t)
	_, o := sh.buyerOrder(t, want(sh.s, 2))

	// Skipping steps is allowed: unordered straight to arrived domestic.
	sh.advance(t, stUnordered, stDomestic, line(sh.s, 1))
	// And from a middle status.
	sh.advance(t, stUnordered, stOrdered, line(sh.s, 1))
	sh.advance(t, stOrdered, stShippedOS, line(sh.s, 1))
	assert.Equal(t, 1, sh.quantityIn(t, sh.s, stDomestic))
	assert.Equal(t, 1, sh.quantityIn(t, sh.s, stShippedOS))

	before := sh.items(t, o)
	rejected := []struct{ from, to groupbuy.OrderItemStatus }{
		{stDomestic, stOrdered},       // backwards
		{stShippedOS, stShippedOS},    // not later
		{stShippedOS, stArrivedOS},    // backwards
		{stDomestic, stDelivered},     // from must be before arrived domestic
		{stDelivered, stFailed},       // never from delivered
		{stFailed, stOrdered},         // never from failed
		{stUnordered, stUnordered},    // not later
		{"", stOrdered},               // missing
		{stOrdered, ""},               // missing
		{"bogus", stOrdered},          // unknown
		{stUnordered, stFailed},       // failing is FailSpecItems, not an advance
		{stUnordered, stDelivered},    // IT-13
		{stArrivedOS, "arrived_moon"}, // unknown
	}
	for _, c := range rejected {
		_, err := sh.svc.AdvanceStatus(sh.orgCtx, sh.advanceInput(c.from, c.to, line(sh.s, 1)))
		assert.ErrorIs(t, err, domainerr.ErrInvalidArgument, "%s → %s", c.from, c.to)
	}
	assert.Equal(t, before, sh.items(t, o), "a rejected advance changes nothing")
}

func TestRule_IT02_AdvanceIsAllOrNothing(t *testing.T) {
	sh := newShop(t)
	sh.buyerOrder(t, want(sh.s, 2), want(sh.m, 1))
	sh.buyerOrder(t, want(sh.s, 1))
	before := sh.allItems(t)

	// S has 3 unordered, M only 1: the M line fails, so S does not move either.
	_, err := sh.svc.AdvanceStatus(sh.orgCtx, sh.advanceInput(stUnordered, stOrdered, line(sh.s, 3), line(sh.m, 2)))
	requireReason(t, err, domainerr.ErrResourceExhausted, domainerr.ReasonQuantityExceeded)
	d, _ := domainerr.DetailOf(err)
	assert.Equal(t, sh.m.ID, d.SpecID)
	assert.Equal(t, 1, d.Remaining)
	assert.Equal(t, before, sh.allItems(t), "nothing moved")

	// The same request with enough of both moves both.
	got := sh.advance(t, stUnordered, stOrdered, line(sh.s, 3), line(sh.m, 1))
	assert.Len(t, got, 3)
	assert.Equal(t, 3, sh.quantityIn(t, sh.s, stOrdered))
	assert.Equal(t, 1, sh.quantityIn(t, sh.m, stOrdered))
	assert.Zero(t, sh.quantityIn(t, sh.s, stUnordered))
}

func TestRule_IT03_AdvanceAllocatesByOrderedAt(t *testing.T) {
	sh := newShop(t)
	_, first := sh.buyerOrder(t, want(sh.s, 1))
	_, second := sh.buyerOrder(t, want(sh.s, 1))
	_, third := sh.buyerOrder(t, want(sh.s, 1))
	// The third buyer's item gets the first buyer's time: a tie, broken by
	// item ID.
	require.NoError(t, sh.db.Exec(`UPDATE order_items SET ordered_at = (SELECT ordered_at FROM order_items WHERE order_id = ?)
		WHERE order_id = ?`, first, third).Error)
	var tied []string
	require.NoError(t, sh.db.Raw(`SELECT order_id FROM order_items WHERE order_id IN (?, ?) ORDER BY id`, first, third).Scan(&tied).Error)

	got := sh.advance(t, stUnordered, stOrdered, line(sh.s, 2))
	assert.Equal(t, []moved{{OrderID: tied[0], Qty: 1}, {OrderID: tied[1], Qty: 1}}, movedOf(got))
	assert.Equal(t, stUnordered, groupbuy.OrderItemStatus(sh.items(t, second)[0].Status), "the later order waits")

	// The preview of the rest follows the same order.
	preview, err := sh.svc.PreviewAdvance(sh.orgCtx, sh.advanceInput(stUnordered, stOrdered, line(sh.s, 1)))
	require.NoError(t, err)
	assert.Equal(t, []moved{{OrderID: second, Qty: 1}}, movedOf(preview))
}

func TestRule_IT04_PartialAdvanceSplitsItem(t *testing.T) {
	sh := newShop(t)
	buyer, o1 := sh.buyerOrder(t, want(sh.s, 3))
	_, o2 := sh.buyerOrder(t, want(sh.s, 2))
	orig := sh.items(t, o1)[0]

	// 4 of 5: the first order's 3 move, the second order's item is split 1 / 1.
	preview, err := sh.svc.PreviewAdvance(sh.orgCtx, sh.advanceInput(stUnordered, stOrdered, line(sh.s, 4)))
	require.NoError(t, err)
	assert.Equal(t, []moved{{OrderID: o1, Qty: 3}, {OrderID: o2, Qty: 1, Split: true, Left: 1}}, movedOf(preview))
	assert.Equal(t, 2, preview[1].ItemQuantity)
	assert.Equal(t, buyer.ID, preview[0].User.ID)
	assert.Equal(t, buyer.DisplayName, preview[0].User.DisplayName)
	assert.Equal(t, sh.s.ID, preview[0].SpecID)
	assert.True(t, preview[0].OrderedAt.Equal(orig.OrderedAt))

	got := sh.advance(t, stUnordered, stOrdered, line(sh.s, 4))
	assert.Equal(t, movedOf(preview), movedOf(got))

	items := sh.items(t, o2)
	require.Len(t, items, 2, "the item is split in two")
	byStatus := map[string]itemRow{}
	for _, it := range items {
		byStatus[it.Status] = it
	}
	left, advanced := byStatus[string(stUnordered)], byStatus[string(stOrdered)]
	assert.Equal(t, 1, left.Quantity, "the rest stays behind")
	assert.Equal(t, 1, advanced.Quantity)
	assert.True(t, advanced.OrderedAt.Equal(left.OrderedAt), "the new item keeps the order time")
	assert.Equal(t, left.UnitPrice, advanced.UnitPrice, "and the unit price")
	assert.NotNil(t, advanced.UnitPrice)
	assert.Equal(t, left.SpecID, advanced.SpecID)

	var products []string
	require.NoError(t, sh.db.Raw(`SELECT DISTINCT product_id FROM order_items WHERE order_id = ?`, o2).Scan(&products).Error)
	assert.Len(t, products, 1, "and the product")
}

func TestRule_IT05_AdvanceRejectsOverQuantity(t *testing.T) {
	sh := newShop(t)
	sh.buyerOrder(t, want(sh.s, 2))
	sh.buyerOrder(t, want(sh.s, 1))
	sh.advance(t, stUnordered, stOrdered, line(sh.s, 2))
	before := sh.allItems(t)

	for name, call := range map[string]func(context.Context, service.AdvanceInput) ([]*groupbuy.Allocation, error){
		"preview": sh.svc.PreviewAdvance,
		"advance": sh.svc.AdvanceStatus,
	} {
		_, err := call(sh.orgCtx, sh.advanceInput(stUnordered, stOrdered, line(sh.s, 2)))
		requireReason(t, err, domainerr.ErrResourceExhausted, domainerr.ReasonQuantityExceeded)
		d, _ := domainerr.DetailOf(err)
		assert.Equal(t, sh.s.ID, d.SpecID, name)
		assert.Equal(t, 1, d.Remaining, name+": what the source status has")

		// A spec with nothing in the source status.
		_, err = call(sh.orgCtx, sh.advanceInput(stUnordered, stOrdered, line(sh.m, 1)))
		requireReason(t, err, domainerr.ErrResourceExhausted, domainerr.ReasonQuantityExceeded)
		d, _ = domainerr.DetailOf(err)
		assert.Equal(t, sh.m.ID, d.SpecID, name)
		assert.Zero(t, d.Remaining, name)
	}
	assert.Equal(t, before, sh.allItems(t))
}

// TestAdvance_LinesValidated covers A-7's input rules: at least one line, each
// quantity above 0, no spec twice.
func TestAdvance_LinesValidated(t *testing.T) {
	sh := newShop(t)
	sh.buyerOrder(t, want(sh.s, 2))
	before := sh.allItems(t)
	for name, lines := range map[string][]service.SpecLine{
		"no lines":     nil,
		"zero":         {line(sh.s, 0)},
		"negative":     {line(sh.s, -1)},
		"same spec 2×": {line(sh.s, 1), line(sh.s, 1)},
		"missing spec": {{Quantity: 1}},
	} {
		for _, call := range []func(context.Context, service.AdvanceInput) ([]*groupbuy.Allocation, error){sh.svc.PreviewAdvance, sh.svc.AdvanceStatus} {
			_, err := call(sh.orgCtx, sh.advanceInput(stUnordered, stOrdered, lines...))
			assert.ErrorIs(t, err, domainerr.ErrInvalidArgument, name)
		}
	}
	assert.Equal(t, before, sh.allItems(t))
}

func TestRule_IT06_ConcurrentAdvanceDoesNotDoubleAllocate(t *testing.T) {
	pgtest.FailOnDeadlock(t, pgtest.New(t))
	sh := newShop(t)
	for range 5 {
		sh.buyerOrder(t, want(sh.s, 1))
	}
	// Two managers, each sending the same advance of all 5 several times at
	// once, so the transactions really overlap (A-7: one wins, the others
	// find nothing left).
	mgr := fixtures.User(t, sh.db, "it06-manager", user.RoleUser)
	fixtures.GroupBuyManager(t, sh.db, sh.gb.ID, mgr.ID)
	managers := []context.Context{sh.orgCtx, fixtures.AuthContext(mgr)}
	const n = 8

	errs := make([]error, n)
	start := make(chan struct{})
	var wg sync.WaitGroup
	for i := range n {
		wg.Add(1)
		go func() {
			defer wg.Done()
			<-start
			_, errs[i] = sh.svc.AdvanceStatus(managers[i%2], sh.advanceInput(stUnordered, stOrdered, line(sh.s, 5)))
		}()
	}
	close(start)
	wg.Wait()

	ok := 0
	for _, err := range errs {
		if err == nil {
			ok++
			continue
		}
		requireReason(t, err, domainerr.ErrResourceExhausted, domainerr.ReasonQuantityExceeded)
		d, _ := domainerr.DetailOf(err)
		assert.Zero(t, d.Remaining)
	}
	assert.Equal(t, 1, ok, "one advance wins")
	assert.Equal(t, 5, sh.quantityIn(t, sh.s, stOrdered))
	assert.Zero(t, sh.quantityIn(t, sh.s, stUnordered))
	assert.Len(t, sh.allItems(t), 5, "no item was split or duplicated")
}

func TestRule_IT07_PreviewMatchesAdvanceAndWritesNothing(t *testing.T) {
	sh := newShop(t)
	_, o1 := sh.buyerOrder(t, want(sh.s, 2), want(sh.m, 1))
	_, o2 := sh.buyerOrder(t, want(sh.s, 3), want(sh.m, 2))
	_, o3 := sh.buyerOrder(t, want(sh.s, 1))
	in := sh.advanceInput(stUnordered, stArrivedOS, line(sh.s, 4), line(sh.m, 1))

	before := sh.allItems(t)
	preview, err := sh.svc.PreviewAdvance(sh.orgCtx, in)
	require.NoError(t, err)
	assert.Equal(t, before, sh.allItems(t), "a preview writes nothing")

	// Every item of the listed specs in the source status, in allocation
	// order (specs by ID): the ones not reached have quantity 0.
	sRows := []moved{{OrderID: o1, Qty: 2}, {OrderID: o2, Qty: 2, Split: true, Left: 1}, {OrderID: o3, Left: 1}}
	mRows := []moved{{OrderID: o1, Qty: 1}, {OrderID: o2, Left: 2}}
	wantRows := append(append([]moved{}, sRows...), mRows...)
	if sh.m.ID < sh.s.ID {
		wantRows = append(append([]moved{}, mRows...), sRows...)
	}
	assert.Equal(t, wantRows, movedOf(preview))
	for _, a := range preview {
		assert.Equal(t, a.ItemQuantity-a.Quantity, a.LeftBehind)
		assert.False(t, a.OrderedAt.IsZero())
		require.NotNil(t, a.User)
		assert.NotEmpty(t, a.User.DisplayName)
	}

	got, err := sh.svc.AdvanceStatus(sh.orgCtx, in)
	require.NoError(t, err)
	assert.Equal(t, positive(preview), got, "the advance moves exactly what the preview showed")
}

func TestRule_IT13_AdvanceCannotTargetDelivered(t *testing.T) {
	sh := newShop(t)
	_, o := sh.buyerOrder(t, want(sh.s, 1))
	sh.advance(t, stUnordered, stDomestic, line(sh.s, 1))
	for _, call := range []func(context.Context, service.AdvanceInput) ([]*groupbuy.Allocation, error){sh.svc.PreviewAdvance, sh.svc.AdvanceStatus} {
		for _, from := range []groupbuy.OrderItemStatus{stUnordered, stShippedOS, stDomestic} {
			_, err := call(sh.orgCtx, sh.advanceInput(from, stDelivered, line(sh.s, 1)))
			assert.ErrorIs(t, err, domainerr.ErrInvalidArgument, "from %s", from)
		}
	}
	assert.Equal(t, string(stDomestic), sh.items(t, o)[0].Status)
}

func TestRule_IT14_SpecSummaryMatchesItems(t *testing.T) {
	sh := newShop(t)
	_, o1 := sh.buyerOrder(t, want(sh.s, 3), want(sh.snack, 2))
	sh.buyerOrder(t, want(sh.s, 2), want(sh.m, 1))
	_, o3 := sh.buyerOrder(t, want(sh.m, 1))
	sh.advance(t, stUnordered, stOrdered, line(sh.s, 4), line(sh.m, 2))
	sh.advance(t, stOrdered, stDomestic, line(sh.s, 2))
	sh.setItemStatus(t, o1, sh.snack.ID, string(stFailed))
	sh.setItemStatus(t, o3, sh.m.ID, string(stFailed)) // o3 now has no live item
	fixtures.Payment(t, sh.db, "it14-pending", fixtures.PaymentRow{OrderID: o1, Status: "pending", Method: "cash", Amount: 10, PaidAt: orderT0, RecordedBy: sh.org.ID})
	fixtures.Payment(t, sh.db, "it14-confirmed", fixtures.PaymentRow{OrderID: o1, Status: "confirmed", Method: "cash", Amount: 10, PaidAt: orderT0, RecordedBy: sh.org.ID})

	sum, err := sh.svc.GetSpecSummary(sh.orgCtx, sh.gb.ID)
	require.NoError(t, err)

	type key struct {
		spec   string
		status groupbuy.OrderItemStatus
	}
	var rows []struct {
		SpecID string
		Status string
		Qty    int
	}
	require.NoError(t, sh.db.Raw(`SELECT spec_id, status, sum(quantity) AS qty FROM order_items oi JOIN orders o ON o.id = oi.order_id
		WHERE o.group_buy_id = ? GROUP BY spec_id, status`, sh.gb.ID).Scan(&rows).Error)
	fromItems := map[key]int{}
	for _, r := range rows {
		fromItems[key{r.SpecID, groupbuy.OrderItemStatus(r.Status)}] = r.Qty
	}
	fromSummary := map[key]int{}
	for _, r := range sum.Rows {
		for st, q := range r.Quantities {
			assert.Positive(t, q, "only non-zero quantities")
			fromSummary[key{r.SpecID, st}] = q
		}
	}
	assert.Equal(t, fromItems, fromSummary)
	assert.Equal(t, 2, fromSummary[key{sh.s.ID, stDomestic}])
	assert.Equal(t, 2, fromSummary[key{sh.snack.ID, stFailed}], "failed items are their own status")

	assert.Equal(t, 2, sum.BuyerCount, "orders with at least one non-failed item")
	assert.Equal(t, 1, sum.PendingPaymentCount)
}

func TestGetSpecSummary_ListsEverySpecInOrder(t *testing.T) {
	sh := newShop(t)
	sh.buyerOrder(t, want(sh.s, 1))

	sum, err := sh.svc.GetSpecSummary(sh.orgCtx, sh.gb.ID)
	require.NoError(t, err)
	require.Len(t, sum.Rows, 3, "every spec, ordered or not")
	// Products by sort order (snack was added first), then specs by sort order.
	assert.Equal(t, []string{sh.snack.ID, sh.s.ID, sh.m.ID}, []string{sum.Rows[0].SpecID, sum.Rows[1].SpecID, sum.Rows[2].SpecID})

	snack := sum.Rows[0]
	assert.Empty(t, snack.Quantities, "nobody ordered it")
	assert.True(t, snack.IsDefault)
	assert.Equal(t, "snack", snack.ProductName)
	require.NotNil(t, snack.MaxQuantity)
	assert.Equal(t, 5, *snack.MaxQuantity)
	assert.Equal(t, "S", sum.Rows[1].SpecName)
	assert.Equal(t, "shirt", sum.Rows[1].ProductName)
	assert.Nil(t, sum.Rows[1].MaxQuantity)
	assert.False(t, sum.Rows[1].IsDefault)
	assert.Equal(t, map[groupbuy.OrderItemStatus]int{stUnordered: 1}, sum.Rows[1].Quantities)
	assert.Empty(t, sum.Rows[2].Quantities)
	assert.Less(t, sum.Rows[0].ProductSortOrder, sum.Rows[1].ProductSortOrder)
	assert.Less(t, sum.Rows[1].SpecSortOrder, sum.Rows[2].SpecSortOrder)
	assert.Equal(t, 1, sum.BuyerCount)
	assert.Zero(t, sum.PendingPaymentCount)
}

func TestRule_OR16_SaveCannotRemoveItemsAdvancedConcurrently(t *testing.T) {
	pgtest.FailOnDeadlock(t, pgtest.New(t))
	sh := newShop(t)
	_, ctx := sh.buyer(t)
	o := sh.save(t, ctx, sh.order(want(sh.s, 3))).Order.ID

	// The member lowers 3 to 1 while a manager moves all 3 to ordered.
	var saveErr, advErr error
	start := make(chan struct{})
	var wg sync.WaitGroup
	wg.Add(2)
	go func() {
		defer wg.Done()
		<-start
		_, _, saveErr = sh.svc.SaveMyOrder(ctx, sh.change(want(sh.s, 1)))
	}()
	go func() {
		defer wg.Done()
		<-start
		_, advErr = sh.svc.AdvanceStatus(sh.orgCtx, sh.advanceInput(stUnordered, stOrdered, line(sh.s, 3)))
	}()
	close(start)
	wg.Wait()

	items := sh.items(t, o)
	t.Logf("advance first: %v", advErr == nil)
	if advErr == nil {
		// The advance went first: the save may not take ordered items away.
		requireReason(t, saveErr, domainerr.ErrFailedPrecondition, domainerr.ReasonBelowLocked)
		assert.Equal(t, 3, sh.quantityIn(t, sh.s, stOrdered))
		assert.Zero(t, sh.quantityIn(t, sh.s, stUnordered))
	} else {
		// The save went first: only 1 is left, so the advance of 3 is refused.
		require.NoError(t, saveErr)
		requireReason(t, advErr, domainerr.ErrResourceExhausted, domainerr.ReasonQuantityExceeded)
		assert.Zero(t, sh.quantityIn(t, sh.s, stOrdered))
		assert.Equal(t, 1, sh.quantityIn(t, sh.s, stUnordered))
	}
	total := 0
	for _, it := range items {
		total += it.Quantity
	}
	assert.True(t, total == 3 || total == 1, "no item is lost or doubled: %d", total)
}

func TestAdvance_ArchivedGroupBuyRejected(t *testing.T) {
	sh := newShop(t)
	sh.buyerOrder(t, want(sh.s, 1))
	require.NoError(t, sh.db.Exec(`UPDATE group_buys SET status = 'archived', archived_at = now() WHERE id = ?`, sh.gb.ID).Error)
	before := sh.allItems(t)

	_, err := sh.svc.AdvanceStatus(sh.orgCtx, sh.advanceInput(stUnordered, stOrdered, line(sh.s, 1)))
	assert.ErrorIs(t, err, domainerr.ErrFailedPrecondition)
	assert.Equal(t, before, sh.allItems(t))
	// Reading is still fine.
	_, err = sh.svc.PreviewAdvance(sh.orgCtx, sh.advanceInput(stUnordered, stOrdered, line(sh.s, 1)))
	assert.NoError(t, err)
	_, err = sh.svc.GetSpecSummary(sh.orgCtx, sh.gb.ID)
	assert.NoError(t, err)
}

// TestPreviewAdvance_FailedTakesLatestFirst: with to_status FAILED the
// preview follows A-8 (what FailSpecItems will do): any source status but
// delivered and failed, latest order time first.
func TestPreviewAdvance_FailedTakesLatestFirst(t *testing.T) {
	sh := newShop(t)
	_, o1 := sh.buyerOrder(t, want(sh.s, 2))
	_, o2 := sh.buyerOrder(t, want(sh.s, 2))
	sh.advance(t, stUnordered, stDomestic, line(sh.s, 4))
	before := sh.allItems(t)

	got, err := sh.svc.PreviewAdvance(sh.orgCtx, sh.advanceInput(stDomestic, stFailed, line(sh.s, 3)))
	require.NoError(t, err)
	assert.Equal(t, []moved{{OrderID: o2, Qty: 2}, {OrderID: o1, Qty: 1, Split: true, Left: 1}}, movedOf(got))
	assert.Equal(t, before, sh.allItems(t))

	for _, from := range []groupbuy.OrderItemStatus{stDelivered, stFailed} {
		_, err = sh.svc.PreviewAdvance(sh.orgCtx, sh.advanceInput(from, stFailed, line(sh.s, 1)))
		assert.ErrorIs(t, err, domainerr.ErrInvalidArgument, "from %s", from)
	}
}

func TestFulfillment_Unauthenticated(t *testing.T) {
	sh := newShop(t)
	ctx := context.Background()
	_, err := sh.svc.GetSpecSummary(ctx, sh.gb.ID)
	assert.ErrorIs(t, err, domainerr.ErrUnauthorized)
	_, err = sh.svc.PreviewAdvance(ctx, sh.advanceInput(stUnordered, stOrdered, line(sh.s, 1)))
	assert.ErrorIs(t, err, domainerr.ErrUnauthorized)
	_, err = sh.svc.AdvanceStatus(ctx, sh.advanceInput(stUnordered, stOrdered, line(sh.s, 1)))
	assert.ErrorIs(t, err, domainerr.ErrUnauthorized)
}

func TestRule_AZ01_ForeignIdsRejected_Fulfillment(t *testing.T) {
	sh := newShop(t)
	other := newShopIn(t, sh.db, "other")
	sh.buyerOrder(t, want(sh.s, 1))
	victim, _ := other.buyerOrder(t, want(other.s, 2))
	otherBefore := other.allItems(t)

	calls := map[string]func(context.Context, service.AdvanceInput) ([]*groupbuy.Allocation, error){
		"preview": sh.svc.PreviewAdvance,
		"advance": sh.svc.AdvanceStatus,
	}
	summary := func(ctx context.Context, in service.AdvanceInput) ([]*groupbuy.Allocation, error) {
		_, err := sh.svc.GetSpecSummary(ctx, in.GroupBuyID)
		return nil, err
	}

	// A's manager, B's spec inside A's request: the whole request is
	// NotFound and says nothing about B's members.
	for name, call := range calls {
		got, err := call(sh.orgCtx, sh.advanceInput(stUnordered, stOrdered, line(sh.s, 1), line(other.s, 1)))
		require.ErrorIs(t, err, domainerr.ErrNotFound, name)
		assert.Empty(t, got, name)
		assert.NotContains(t, err.Error(), victim.DisplayName, name)
	}

	// A's manager naming B, which is open (they can see it): PermissionDenied.
	calls["summary"] = summary
	inB := other.advanceInput(stUnordered, stOrdered, line(other.s, 1))
	for name, call := range calls {
		got, err := call(sh.orgCtx, inB)
		assert.ErrorIs(t, err, domainerr.ErrPermissionDenied, name)
		assert.Empty(t, got, name)
	}
	// A plain member of B is no manager either.
	_, memberCtx := other.buyer(t)
	for name, call := range calls {
		_, err := call(memberCtx, inB)
		assert.ErrorIs(t, err, domainerr.ErrPermissionDenied, name)
	}
	assert.Equal(t, otherBefore, other.allItems(t), "B is untouched")

	// B as a draft nobody else can see: NotFound.
	draft := newShopIn(t, sh.db, "draft")
	_, err := draft.svc.UpdateGroupBuyStatus(draft.orgCtx, draft.gb.ID, groupbuy.GroupBuyStatusDraft, nil, false)
	require.NoError(t, err)
	for name, call := range calls {
		_, err := call(sh.orgCtx, draft.advanceInput(stUnordered, stOrdered, line(draft.s, 1)))
		assert.ErrorIs(t, err, domainerr.ErrNotFound, name)
	}
	// A group buy that does not exist.
	for name, call := range calls {
		_, err := call(sh.orgCtx, service.AdvanceInput{GroupBuyID: fixtures.ID("no-such-gb"), From: stUnordered, To: stOrdered,
			Lines: []service.SpecLine{line(sh.s, 1)}})
		assert.ErrorIs(t, err, domainerr.ErrNotFound, name)
	}
	// A spec that does not exist.
	for name, call := range calls {
		if name == "summary" {
			continue
		}
		_, err := call(sh.orgCtx, sh.advanceInput(stUnordered, stOrdered, service.SpecLine{SpecID: fixtures.ID("no-such-spec"), Quantity: 1}))
		assert.ErrorIs(t, err, domainerr.ErrNotFound, name)
	}
}

// TestAdvance_WaitsForArchive: AdvanceStatus takes the group buy row FOR
// SHARE before it checks the status (algorithms.md, layer 1), so an
// archive that commits while the advance waits is seen and nothing moves.
func TestAdvance_WaitsForArchive(t *testing.T) {
	pgtest.FailOnDeadlock(t, pgtest.New(t))
	sh := newShop(t)
	sh.buyerOrder(t, want(sh.s, 2))
	before := sh.allItems(t)

	tx := sh.db.Begin()
	require.NoError(t, tx.Error)
	require.NoError(t, tx.Exec(`SELECT id FROM group_buys WHERE id = ? FOR UPDATE`, sh.gb.ID).Error)
	require.NoError(t, tx.Exec(`UPDATE group_buys SET status = 'archived', archived_at = now() WHERE id = ?`, sh.gb.ID).Error)

	done := make(chan error, 1)
	go func() {
		_, err := sh.svc.AdvanceStatus(sh.orgCtx, sh.advanceInput(stUnordered, stOrdered, line(sh.s, 2)))
		done <- err
	}()
	// Wait until the advance is blocked on the group buy row lock.
	deadline := time.Now().Add(10 * time.Second)
	for {
		var waiting int64
		require.NoError(t, sh.db.Raw(`SELECT count(*) FROM pg_stat_activity
			WHERE wait_event_type = 'Lock' AND query LIKE '%FROM group_buys WHERE id = % FOR SHARE%'`).Scan(&waiting).Error)
		if waiting > 0 {
			break
		}
		select {
		case err := <-done:
			t.Fatalf("the advance finished without waiting for the lock: %v", err)
		default:
		}
		require.True(t, time.Now().Before(deadline), "the advance never waited for the group buy lock")
		time.Sleep(10 * time.Millisecond)
	}
	require.NoError(t, tx.Commit().Error)

	assert.ErrorIs(t, <-done, domainerr.ErrFailedPrecondition)
	assert.Equal(t, before, sh.allItems(t), "nothing moved in the archived group buy")
}

// TestFulfillment_StatusAndRoleAccess: a sysadmin may run any group buy's
// fulfillment; ended and draft group buys advance like open ones (A-7: only
// archived is refused).
func TestFulfillment_StatusAndRoleAccess(t *testing.T) {
	sh := newShop(t)
	sh.buyerOrder(t, want(sh.s, 3))
	admin := fixtures.User(t, sh.db, "fulfil-admin", user.RoleSysAdmin)
	adminCtx := fixtures.AuthContext(admin)

	_, err := sh.svc.GetSpecSummary(adminCtx, sh.gb.ID)
	require.NoError(t, err)
	_, err = sh.svc.AdvanceStatus(adminCtx, sh.advanceInput(stUnordered, stOrdered, line(sh.s, 1)))
	require.NoError(t, err)

	for _, status := range []string{"closed", "draft"} {
		require.NoError(t, sh.db.Exec(`UPDATE group_buys SET `+fixtures.StatusTo+` WHERE id = ?`, status, sh.gb.ID).Error)
		_, err = sh.svc.AdvanceStatus(sh.orgCtx, sh.advanceInput(stUnordered, stOrdered, line(sh.s, 1)))
		require.NoError(t, err, status)
	}
	assert.Equal(t, 3, sh.quantityIn(t, sh.s, stOrdered))
}

// TestPreviewAdvance_FailedFromEveryLiveStatus: a FAILED preview may start
// from every status but delivered and failed.
func TestPreviewAdvance_FailedFromEveryLiveStatus(t *testing.T) {
	sh := newShop(t)
	sh.buyerOrder(t, want(sh.s, 5))
	sh.advance(t, stUnordered, stOrdered, line(sh.s, 4))
	sh.advance(t, stOrdered, stArrivedOS, line(sh.s, 3))
	sh.advance(t, stArrivedOS, stShippedOS, line(sh.s, 2))
	sh.advance(t, stShippedOS, stDomestic, line(sh.s, 1))
	for _, from := range []groupbuy.OrderItemStatus{stUnordered, stOrdered, stArrivedOS, stShippedOS, stDomestic} {
		got, err := sh.svc.PreviewAdvance(sh.orgCtx, sh.advanceInput(from, stFailed, line(sh.s, 1)))
		require.NoError(t, err, from)
		require.Len(t, got, 1, from)
		assert.Equal(t, 1, got[0].Quantity, from)
	}
	// Unauthenticated comes before the status check.
	_, err := sh.svc.PreviewAdvance(context.Background(), sh.advanceInput(stDelivered, stFailed, line(sh.s, 1)))
	assert.ErrorIs(t, err, domainerr.ErrUnauthorized)
}

// advanceStatements places `orders` orders that each want 2 of every one of
// `specs` specs, advances all but one piece of each spec (so every spec has
// whole moves and one split), and counts the statements the advance runs.
func advanceStatements(t *testing.T, specs, orders int) int64 {
	t.Helper()
	sh := newShop(t)
	all := []*groupbuy.ProductSpec{sh.s, sh.m}
	if specs > 2 {
		names := make([]string, specs-2)
		for i := range names {
			names[i] = "x" + string(rune('a'+i))
		}
		all = append(all, sh.addProduct(t, "10", names...)...)
	}
	require.Len(t, all, specs)
	var wants []service.DesiredQuantity
	for _, sp := range all {
		wants = append(wants, want(sp, 2))
	}
	for range orders {
		sh.buyerOrder(t, wants...)
	}
	lines := make([]service.SpecLine, len(all))
	for i, sp := range all {
		lines[i] = line(sp, 2*orders-1)
	}
	n := countStatements(t, sh.db)
	before := n.Load()
	got := sh.advance(t, stUnordered, stOrdered, lines...)
	statements := n.Load() - before
	assert.Len(t, got, specs*orders)
	for _, sp := range all {
		assert.Equal(t, 2*orders-1, sh.quantityIn(t, sp, stOrdered))
		assert.Equal(t, 1, sh.quantityIn(t, sp, stUnordered))
	}
	return statements
}

func TestAdvance_StatementCountDoesNotGrowWithSpecsOrItems(t *testing.T) {
	small := advanceStatements(t, 2, 3)
	large := advanceStatements(t, 6, 12)
	t.Logf("statements: %d for 2 specs x 3 orders, %d for 6 specs x 12 orders", small, large)
	assert.Equal(t, small, large, "the same number of statements for 2 specs x 3 orders and 6 specs x 12 orders")
	assert.Positive(t, small)
	assert.LessOrEqual(t, large, int64(20))
}

func TestAdvance_SpecIDCaseDoesNotMatter(t *testing.T) {
	sh := newShop(t)
	_, first := sh.buyerOrder(t, want(sh.s, 2))
	sh.buyerOrder(t, want(sh.s, 2))
	upper := service.SpecLine{SpecID: strings.ToUpper(sh.s.ID), Quantity: 3}

	preview, err := sh.svc.PreviewAdvance(sh.orgCtx, sh.advanceInput(stUnordered, stOrdered, upper))
	require.NoError(t, err)
	require.Len(t, preview, 2)
	assert.Equal(t, first, preview[0].OrderID)

	got, err := sh.svc.AdvanceStatus(sh.orgCtx, sh.advanceInput(stUnordered, stOrdered, upper))
	require.NoError(t, err)
	assert.Equal(t, movedOf(preview), movedOf(got))
	assert.Equal(t, 3, sh.quantityIn(t, sh.s, stOrdered))
}
