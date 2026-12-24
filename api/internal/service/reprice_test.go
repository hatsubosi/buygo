package service_test

import (
	"context"
	"testing"
	"time"

	"github.com/shopspring/decimal"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/hatsubosi/buygo/api/internal/domain/domainerr"
	"github.com/hatsubosi/buygo/api/internal/domain/groupbuy"
	"github.com/hatsubosi/buygo/api/internal/domain/user"
	"github.com/hatsubosi/buygo/api/internal/service"
	"github.com/hatsubosi/buygo/api/internal/testutil/fixtures"
	"github.com/hatsubosi/buygo/api/internal/testutil/pgtest"
)

// unitPrices reads every order item's unit price of the group buy, by item.
func (sh *shop) unitPrices(t *testing.T) map[string]int64 {
	t.Helper()
	var rows []struct {
		ID        string
		UnitPrice int64
	}
	require.NoError(t, sh.db.Raw(`SELECT oi.id, oi.unit_price FROM order_items oi JOIN orders o ON o.id = oi.order_id
		WHERE o.group_buy_id = ?`, sh.gb.ID).Scan(&rows).Error)
	out := map[string]int64{}
	for _, r := range rows {
		out[r.ID] = r.UnitPrice
	}
	return out
}

func (sh *shop) setPriceFinal(t *testing.T, spec *groupbuy.ProductSpec, price int64) {
	t.Helper()
	require.NoError(t, sh.db.Exec(`UPDATE product_specs SET price_final = ? WHERE id = ?`, price, spec.ID).Error)
}

// repriceShop has two orders bought at 25 a shirt and 10 a snack:
//   - a: 2 S shirts (50), paid 50 and confirmed;
//   - b: 1 M shirt (25), 2 snacks that failed (unit price 10), 20 pending.
//
// Then the prices become 30 a shirt and 12 a snack.
func repriceShop(t *testing.T) (*shop, [2]string) {
	t.Helper()
	sh := newShop(t)
	_, ctxA := sh.buyer(t)
	a := sh.save(t, ctxA, sh.order(want(sh.s, 2))).Order
	pa := sh.addPayment(t, ctxA, a.ID, cash(50))
	_, err := sh.svc.ConfirmPayment(sh.orgCtx, pa.Order.Payments[0].ID, 50)
	require.NoError(t, err)
	_, ctxB := sh.buyer(t)
	b := sh.save(t, ctxB, sh.order(want(sh.m, 1), want(sh.snack, 2))).Order
	require.NoError(t, sh.db.Exec(`UPDATE order_items SET status = 'failed' WHERE order_id = ? AND spec_id = ?`, b.ID, sh.snack.ID).Error)
	sh.addPayment(t, ctxB, b.ID, cash(20))

	sh.setPriceFinal(t, sh.s, 30)
	sh.setPriceFinal(t, sh.m, 30)
	sh.setPriceFinal(t, sh.snack, 12)
	return sh, [2]string{a.ID, b.ID}
}

// nameAgainstIDs renames the members of the two orders so that their
// names sort the other way round from the order IDs.
func (sh *shop) nameAgainstIDs(t *testing.T, ids [2]string) {
	t.Helper()
	names := map[bool]string{true: "Z", false: "A"}
	for i, id := range ids {
		lower := id < ids[1-i]
		require.NoError(t, sh.db.Exec(`UPDATE users SET display_name = ? WHERE id = (SELECT user_id FROM orders WHERE id = ?)`,
			names[lower], id).Error)
	}
}

func TestRule_CO07_RepricePreviewAndApply(t *testing.T) {
	sh, ids := repriceShop(t)
	// Another group buy in the same database, its shirt also re-priced.
	other := newShopIn(t, sh.db, "reprice-other")
	_, ctxO := other.buyer(t)
	otherOrder := other.save(t, ctxO, other.order(want(other.s, 1))).Order.ID
	other.setPriceFinal(t, other.s, 40)
	before := sh.unitPrices(t)

	preview, err := sh.svc.RepriceOrders(sh.orgCtx, sh.gb.ID, true)
	require.NoError(t, err)
	assert.False(t, preview.Written)
	assert.Equal(t, before, sh.unitPrices(t), "a dry run writes nothing")
	// Goods 50 + 25 before, 60 + 30 after; the failed snacks count in neither.
	assert.Equal(t, int64(75), preview.OldGoodsTotal)
	assert.Equal(t, int64(90), preview.NewGoodsTotal)
	want := []service.RepriceRow{
		// a: 50 -> 60, 50 confirmed, owes 10 more.
		{OrderID: ids[0], OldPayable: 50, NewPayable: 60, PayableChange: 10, Confirmed: 50, NewDifference: 10, Pending: 0},
		// b: 25 -> 30, nothing confirmed, 20 pending.
		{OrderID: ids[1], OldPayable: 25, NewPayable: 30, PayableChange: 5, Confirmed: 0, NewDifference: 30, Pending: 20},
	}
	// By member name, not order ID: name the members against the IDs.
	sh.nameAgainstIDs(t, ids)
	preview, err = sh.svc.RepriceOrders(sh.orgCtx, sh.gb.ID, true)
	require.NoError(t, err)
	if ids[0] < ids[1] {
		want[0], want[1] = want[1], want[0]
	}
	require.Len(t, preview.Rows, 2)
	for i, r := range preview.Rows {
		require.NotNil(t, r.User, "row %d", i)
		got := *r
		got.User = nil
		assert.Equal(t, want[i], got, "row %d, by member name", i)
	}

	applied, err := sh.svc.RepriceOrders(sh.orgCtx, sh.gb.ID, false)
	require.NoError(t, err)
	assert.True(t, applied.Written)
	assert.Equal(t, preview.OldGoodsTotal, applied.OldGoodsTotal)
	assert.Equal(t, preview.NewGoodsTotal, applied.NewGoodsTotal)
	assert.Equal(t, preview.Rows, applied.Rows, "applying gives what the preview of the same data gave")

	after := sh.unitPrices(t)
	var failedPrices, livePrices []int64
	var failedIDs []string
	require.NoError(t, sh.db.Raw(`SELECT id FROM order_items WHERE order_id = ? AND status = 'failed'`, ids[1]).Scan(&failedIDs).Error)
	require.Len(t, failedIDs, 1)
	for id, p := range after {
		if id == failedIDs[0] {
			failedPrices = append(failedPrices, p)
		} else {
			livePrices = append(livePrices, p)
		}
	}
	assert.Equal(t, []int64{10}, failedPrices, "a failed item keeps its unit price")
	assert.Equal(t, []int64{30, 30}, livePrices)
	assert.Equal(t, int64(60), sh.payable(t, ids[0]))
	var otherPrice int64
	require.NoError(t, sh.db.Raw(`SELECT unit_price FROM order_items WHERE order_id = ?`, otherOrder).Scan(&otherPrice).Error)
	assert.Equal(t, int64(25), otherPrice, "another group buy's items are left alone")
	assert.Equal(t, int64(30), sh.payable(t, ids[1]))

	// Nothing left to change.
	again, err := sh.svc.RepriceOrders(sh.orgCtx, sh.gb.ID, true)
	require.NoError(t, err)
	for _, r := range again.Rows {
		assert.Zero(t, r.PayableChange)
	}
	assert.Equal(t, again.OldGoodsTotal, again.NewGoodsTotal)

	// An archived group buy is not re-priced, not even as a dry run.
	sh.setStatus(t, "archived")
	for _, dry := range []bool{true, false} {
		_, err = sh.svc.RepriceOrders(sh.orgCtx, sh.gb.ID, dry)
		assert.ErrorIs(t, err, domainerr.ErrFailedPrecondition, "archived, dry run %v", dry)
	}
}

func TestRule_CO07_RepriceRefusedForWholeOrderPricing(t *testing.T) {
	sh := newShop(t, withPricing(groupbuy.PricingModeWholeOrder))
	_, ctx := sh.buyer(t)
	sh.save(t, ctx, sh.order(want(sh.s, 1)))
	for _, dry := range []bool{true, false} {
		_, err := sh.svc.RepriceOrders(sh.orgCtx, sh.gb.ID, dry)
		assert.ErrorIs(t, err, domainerr.ErrFailedPrecondition, "dry run %v", dry)
	}
}

func TestRule_CO08_ProfitSummaryFormula(t *testing.T) {
	sh := newShop(t) // JPY at 0.25: shirts 100 -> 25, snack 40 -> 10
	ua := fixtures.User(t, sh.db, "profit-a", user.RoleUser)
	ub := fixtures.User(t, sh.db, "profit-b", user.RoleUser)
	p25, p10 := int64(25), int64(10)
	o1 := fixtures.OrderAt(t, sh.db, "profit-o1", sh.gb.ID, ua.ID, sh.clk.Now(),
		fixtures.OrderLine{ProductID: sh.s.ProductID, SpecID: sh.s.ID, Quantity: 2, UnitPrice: &p25, Status: groupbuy.OrderItemStatusOrdered})
	o2 := fixtures.OrderAt(t, sh.db, "profit-o2", sh.gb.ID, ub.ID, sh.clk.Now(),
		fixtures.OrderLine{ProductID: sh.m.ProductID, SpecID: sh.m.ID, Quantity: 1, UnitPrice: &p25},
		fixtures.OrderLine{ProductID: sh.snack.ProductID, SpecID: sh.snack.ID, Quantity: 1, UnitPrice: &p10},
		fixtures.OrderLine{ProductID: sh.snack.ProductID, SpecID: sh.snack.ID, Quantity: 2, UnitPrice: &p10, Status: groupbuy.OrderItemStatusFailed})
	setShippingFee(t, sh.db, o1, 80)
	addAdjustment(t, sh.db, "profit-adj", o1, -5, sh.org.ID)
	fixtures.Payment(t, sh.db, "profit-pay", fixtures.PaymentRow{OrderID: o1, Status: "confirmed", Amount: 100, RecordedBy: ua.ID, ConfirmedBy: sh.org.ID})
	fixtures.Payment(t, sh.db, "profit-pending", fixtures.PaymentRow{OrderID: o2, Status: "pending", Amount: 7, RecordedBy: ub.ID})
	// A shared TWD 30 per head, confirmed (15 each), and an unshared JPY 1001.
	shared := sh.addCost(t, costInput("30", groupbuy.SplitPerHead))
	sh.confirmShare(t, shared.ID)
	sh.clk.Advance(time.Minute) // costs list by creation time
	jpy := costInput("1001", groupbuy.SplitByAmount)
	jpy.Currency, jpy.Shared = "JPY", false
	sh.addCost(t, jpy)

	got, err := sh.svc.GetProfitSummary(sh.orgCtx, sh.gb.ID)
	require.NoError(t, err)
	assert.True(t, dec("0.25").Equal(got.Summary.RateUsed), "the quote rate, %s", got.Summary.RateUsed)
	got.Summary.RateUsed = decimal.Decimal{}
	// Revenue: goods 2 x 25 + 25 + 10 = 85 (the failed snacks out), shares
	// 15 + 15 = 30, adjustments -5; the shipping fee is not revenue.
	// Cost at the quote rate: (2 x 100 + 100 + 40) x 0.25 = 85; costs
	// 30 + 1001 x 0.25 = 250.25 -> 250.
	assert.Equal(t, groupbuy.ProfitSummary{
		GoodsRevenue: 85, ShareRevenue: 30, Adjustments: -5, Revenue: 110,
		GoodsCost: 85, OtherCosts: 280, Cost: 365, Profit: -255,
		ShippingCollected: 80, ConfirmedPayments: 100,
		UsedQuoteRate: true,
	}, got.Summary)
	require.Len(t, got.Costs, 2)
	assert.Equal(t, int64(30), got.Costs[0].AmountTWD)
	assert.Equal(t, int64(30), groupbuy.SharesTotal(got.Costs[0].Cost.ConfirmedShares))
	assert.Equal(t, int64(250), got.Costs[1].AmountTWD)

	// With the actual rate 0.2725: goods cost 340 x 0.2725 = 92.65 -> 93,
	// rounded once over all orders; the JPY cost 272.7725 -> 273.
	require.NoError(t, sh.db.Exec(`UPDATE group_buys SET actual_exchange_rate = 0.2725 WHERE id = ?`, sh.gb.ID).Error)
	got, err = sh.svc.GetProfitSummary(sh.orgCtx, sh.gb.ID)
	require.NoError(t, err)
	assert.Equal(t, int64(93), got.Summary.GoodsCost)
	assert.Equal(t, int64(303), got.Summary.OtherCosts)
	assert.Equal(t, int64(396), got.Summary.Cost)
	assert.Equal(t, int64(110-396), got.Summary.Profit)
	assert.True(t, dec("0.2725").Equal(got.Summary.RateUsed))
	assert.False(t, got.Summary.UsedQuoteRate)
}

// Goods cost is rounded once over the whole group buy (A-11): two orders
// of one item at 10 yen are 2.5 each at 0.25, which would be 3 + 3 = 6 if
// each order were rounded; 20 x 0.25 = 5.
func TestRule_CO08_GoodsCostRoundedOnce(t *testing.T) {
	sh := newShop(t)
	p := int64(3)
	for _, name := range []string{"once-a", "once-b"} {
		u := fixtures.User(t, sh.db, name, user.RoleUser)
		fixtures.OrderAt(t, sh.db, name+"-order", sh.gb.ID, u.ID, sh.clk.Now(),
			fixtures.OrderLine{ProductID: sh.snack.ProductID, SpecID: sh.snack.ID, Quantity: 1, UnitPrice: &p})
	}
	require.NoError(t, sh.db.Exec(`UPDATE products SET price_original = 10 WHERE id = ?`, sh.snack.ProductID).Error)
	got, err := sh.svc.GetProfitSummary(sh.orgCtx, sh.gb.ID)
	require.NoError(t, err)
	assert.Equal(t, int64(5), got.Summary.GoodsCost)
}

func TestRule_AZ01_ForeignIdsRejected_RepriceAndProfit(t *testing.T) {
	db := newShop(t).db
	sh := newShopIn(t, db, "az-shop")
	other := newShopIn(t, db, "az-other")
	// Both have an order whose prices a re-pricing that got through would change.
	for _, s := range []*shop{sh, other} {
		s.buyerOrder(t, want(s.s, 2))
		s.setPriceFinal(t, s.s, 30)
	}
	_, member := sh.buyer(t)
	before, otherBefore := sh.itemPrices(t), other.itemPrices(t)

	calls := map[string]func(ctx context.Context, id string) error{
		"RepriceOrders dry run": func(ctx context.Context, id string) error {
			_, err := sh.svc.RepriceOrders(ctx, id, true)
			return err
		},
		"RepriceOrders": func(ctx context.Context, id string) error {
			_, err := sh.svc.RepriceOrders(ctx, id, false)
			return err
		},
		"GetProfitSummary": func(ctx context.Context, id string) error {
			_, err := sh.svc.GetProfitSummary(ctx, id)
			return err
		},
	}
	for name, call := range calls {
		assert.ErrorIs(t, call(sh.orgCtx, fixtures.ID("no-such-group-buy")), domainerr.ErrNotFound, name)
		assert.ErrorIs(t, call(member, sh.gb.ID), domainerr.ErrPermissionDenied, "%s: a member (CO-09)", name)
		assert.ErrorIs(t, call(context.Background(), sh.gb.ID), domainerr.ErrUnauthorized, "%s: logged out", name)
	}
	// Another organizer's group buy: a draft is invisible (NotFound), an
	// active one is visible but not theirs (PermissionDenied).
	for _, phase := range []struct {
		status string
		want   error
	}{
		{"draft", domainerr.ErrNotFound},
		{"open", domainerr.ErrPermissionDenied},
	} {
		other.setStatus(t, phase.status)
		for name, call := range calls {
			assert.ErrorIs(t, call(sh.orgCtx, other.gb.ID), phase.want, "%s: another organizer's group buy while %s", name, phase.status)
		}
		assert.Equal(t, otherBefore, other.itemPrices(t), "the other group buy's prices are unchanged while %s", phase.status)
	}
	assert.Equal(t, before, sh.itemPrices(t), "refused callers changed no price")
}

// itemPrices is every order item of the group buy with its unit price and
// status, to compare before and after.
func (sh *shop) itemPrices(t *testing.T) string {
	t.Helper()
	var s string
	require.NoError(t, sh.db.Raw(`
		SELECT coalesce(string_agg(i.id::text || '|' || coalesce(i.unit_price::text, '-') || '|' || i.status, ',' ORDER BY i.id), '')
		FROM order_items i JOIN orders o ON o.id = i.order_id WHERE o.group_buy_id = ?`, sh.gb.ID).Scan(&s).Error)
	return s
}

// Applying locks every spec, then every order of the group buy before it
// writes (A-10, algorithms.md rule 1): while another transaction holds
// one, it waits.
func TestRepriceOrders_WaitsForLocks(t *testing.T) {
	pgtest.FailOnDeadlock(t, pgtest.New(t))
	t.Run("spec", func(t *testing.T) {
		sh, _ := repriceShop(t)
		waitsFor(t, sh, `SELECT id FROM product_specs WHERE id = ? FOR UPDATE`, sh.snack.ID)
	})
	t.Run("order", func(t *testing.T) {
		sh, ids := repriceShop(t)
		waitsFor(t, sh, `SELECT id FROM orders WHERE id = ? FOR UPDATE`, ids[1])
	})
}

// waitsFor holds the row lock that sql takes while re-pricing sh, and
// fails unless re-pricing waits for it.
func waitsFor(t *testing.T, sh *shop, sql, id string) {
	t.Helper()
	tx := sh.db.Begin()
	require.NoError(t, tx.Error)
	defer tx.Rollback()
	require.NoError(t, tx.Exec(sql, id).Error)

	done := make(chan error, 1)
	go func() {
		_, err := sh.svc.RepriceOrders(sh.orgCtx, sh.gb.ID, false)
		done <- err
	}()
	select {
	case err := <-done:
		t.Fatalf("re-pricing finished while the row was locked: %v", err)
	case <-time.After(300 * time.Millisecond):
	}
	require.NoError(t, tx.Commit().Error)
	select {
	case err := <-done:
		require.NoError(t, err)
	case <-time.After(10 * time.Second):
		t.Fatal("re-pricing did not finish after the lock was released")
	}
}
