package service_test

import (
	"context"
	"fmt"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/shopspring/decimal"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"

	"github.com/hatsubosi/buygo/api/internal/adapter/repository/postgres"
	"github.com/hatsubosi/buygo/api/internal/domain/domainerr"
	"github.com/hatsubosi/buygo/api/internal/domain/groupbuy"
	"github.com/hatsubosi/buygo/api/internal/domain/payment"
	"github.com/hatsubosi/buygo/api/internal/domain/user"
	"github.com/hatsubosi/buygo/api/internal/service"
	"github.com/hatsubosi/buygo/api/internal/testutil/fixtures"
	"github.com/hatsubosi/buygo/api/internal/testutil/pgtest"
)

// amountSetup is a JPY group buy at 0.25, rounded to whole dollars, in the
// given pricing mode, with:
//   - "plain": 10 yen, its default spec (2.5 → 3 per unit per item);
//   - "colors": 100 yen, spec "red" at the product's price (25) and spec
//     "gold" at its own 1458 yen (364.5 → 365).
type amountSetup struct {
	db    *gorm.DB
	svc   *service.GroupBuyService
	gb    *groupbuy.GroupBuy
	org   *user.User
	plain *groupbuy.ProductSpec
	red   *groupbuy.ProductSpec
	gold  *groupbuy.ProductSpec
}

func newAmountSetup(t *testing.T, db *gorm.DB, title string, mode groupbuy.PricingMode) *amountSetup {
	t.Helper()
	svc := service.NewGroupBuyService(postgres.NewGroupBuyRepository(db), time.Now)
	org := fixtures.User(t, db, "organizer-"+title, user.RoleOrganizer)
	ctx := fixtures.AuthContext(org)

	in := snackSettings("0.25", groupbuy.RoundingConfig{Method: groupbuy.RoundingMethodRound})
	in.Title = title
	in.PricingMode = mode
	created, err := svc.CreateGroupBuy(ctx, in)
	require.NoError(t, err)

	plain, err := svc.AddProduct(ctx, created.GroupBuy.ID, service.ProductInput{Name: "plain", PriceOriginal: "10"})
	require.NoError(t, err)
	colors, err := svc.AddProduct(ctx, created.GroupBuy.ID, service.ProductInput{Name: "colors", PriceOriginal: "100",
		Specs: []service.SpecInput{{Name: "red"}, {Name: "gold", PriceOriginal: "1458"}}})
	require.NoError(t, err)
	s := &amountSetup{db: db, svc: svc, gb: created.GroupBuy, org: org, plain: plain.Specs[0]}
	for _, sp := range colors.Specs {
		switch sp.Name {
		case "red":
			s.red = sp
		case "gold":
			s.gold = sp
		}
	}
	require.NotNil(t, s.red)
	require.NotNil(t, s.gold)
	return s
}

// line is an order item of spec in the group buy's pricing mode: per item
// it carries the spec's current price, whole-order none (A-3).
func (s *amountSetup) line(spec *groupbuy.ProductSpec, qty int, status groupbuy.OrderItemStatus) fixtures.OrderLine {
	l := fixtures.OrderLine{ProductID: spec.ProductID, SpecID: spec.ID, Quantity: qty, Status: status}
	if s.gb.PricingMode == groupbuy.PricingModePerItem {
		p := spec.PriceFinal
		l.UnitPrice = &p
	}
	return l
}

func (s *amountSetup) pay(t *testing.T, name, orderID, status string, amount int64, by string) {
	t.Helper()
	fixtures.Payment(t, s.db, name, fixtures.PaymentRow{OrderID: orderID, Status: status, Amount: amount, RecordedBy: by})
}

func setShippingFee(t *testing.T, db *gorm.DB, orderID string, fee int64) {
	t.Helper()
	require.NoError(t, db.Exec(`UPDATE orders SET shipping_fee = ? WHERE id = ?`, fee, orderID).Error)
}

func addAdjustment(t *testing.T, db *gorm.DB, name, orderID string, amount int64, by string) {
	t.Helper()
	require.NoError(t, db.Exec(`INSERT INTO order_adjustments (id, order_id, label, amount, created_by) VALUES (?, ?, ?, ?, ?)`,
		fixtures.ID(name), orderID, name, amount, by).Error)
}

// addCostShares records a confirmed shared cost of the group buy with the
// given share per order.
func addCostShares(t *testing.T, db *gorm.DB, name, groupBuyID string, shares map[string]int64) {
	t.Helper()
	require.NoError(t, db.Exec(`INSERT INTO group_buy_costs (id, group_buy_id, kind, name, amount, currency, shared, share_confirmed_at)
		VALUES (?, ?, 'other', ?, 100, 'TWD', true, now())`, fixtures.ID(name), groupBuyID, name).Error)
	for orderID, amount := range shares {
		require.NoError(t, db.Exec(`INSERT INTO cost_shares (cost_id, order_id, amount) VALUES (?, ?, ?)`,
			fixtures.ID(name), orderID, amount).Error)
	}
}

func TestRule_PY10_PayableChangeRecomputesStatusAndDifference(t *testing.T) {
	db := pgtest.New(t)
	s := newAmountSetup(t, db, "py10", groupbuy.PricingModePerItem)
	buyer := fixtures.User(t, db, "buyer", user.RoleUser)
	orderID := fixtures.Order(t, db, "order", s.gb.ID, buyer.ID,
		s.line(s.gold, 1, groupbuy.OrderItemStatusOrdered),
		s.line(s.red, 2, groupbuy.OrderItemStatusOrdered))
	// 365 + 2 × 25 = 415, paid in full.
	s.pay(t, "paid", orderID, "confirmed", 415, buyer.ID)

	got, err := s.svc.OrderAmounts(context.Background(), orderID)
	require.NoError(t, err)
	assert.Equal(t, payment.Summary{Payable: 415, Confirmed: 415, Status: payment.StatusPaid}, got.Summary)

	// The gold item fails: 50 is payable, 365 is to be refunded.
	require.NoError(t, db.Exec(`UPDATE order_items SET status = 'failed' WHERE spec_id = ?`, s.gold.ID).Error)
	got, err = s.svc.OrderAmounts(context.Background(), orderID)
	require.NoError(t, err)
	assert.Equal(t, int64(50), got.Goods)
	assert.Equal(t, payment.Summary{Payable: 50, Confirmed: 415, Difference: -365, Status: payment.StatusOverpaid}, got.Summary)

	// A shipping fee raises it past what was paid: 50 + 400 = 450.
	setShippingFee(t, db, orderID, 400)
	got, err = s.svc.OrderAmounts(context.Background(), orderID)
	require.NoError(t, err)
	assert.Equal(t, payment.Summary{Payable: 450, Confirmed: 415, Difference: 35, Status: payment.StatusPartial}, got.Summary)

	// The payment record itself was never touched.
	var rows []struct {
		Amount int64
		Status string
	}
	require.NoError(t, db.Raw(`SELECT amount, status FROM payments WHERE order_id = ?`, orderID).Scan(&rows).Error)
	assert.Equal(t, []struct {
		Amount int64
		Status string
	}{{415, "confirmed"}}, rows)
}

func TestRule_PY11_PaymentTimingDoesNotAffectAmounts(t *testing.T) {
	db := pgtest.New(t)
	s := newAmountSetup(t, db, "py11", groupbuy.PricingModePerItem)
	buyer := fixtures.User(t, db, "buyer", user.RoleUser)
	orderID := fixtures.Order(t, db, "order", s.gb.ID, buyer.ID, s.line(s.red, 4, groupbuy.OrderItemStatusUnordered))
	s.pay(t, "part", orderID, "confirmed", 60, buyer.ID)
	s.pay(t, "waiting", orderID, "pending", 40, buyer.ID)

	amounts := func() (groupbuy.OrderAmounts, groupbuy.OrderAmounts) {
		single, err := s.svc.OrderAmounts(context.Background(), orderID)
		require.NoError(t, err)
		list, err := s.svc.ListOrderAmounts(context.Background(), s.gb.ID)
		require.NoError(t, err)
		return single, list[orderID]
	}
	atOrder, atOrderList := amounts()
	require.NoError(t, db.Exec(`UPDATE group_buys SET payment_timing = 'at_delivery', payment_timing_changed_at = now() WHERE id = ?`, s.gb.ID).Error)
	atDelivery, atDeliveryList := amounts()

	want := groupbuy.OrderAmounts{Goods: 100, Summary: payment.Summary{
		Payable: 100, Confirmed: 60, Pending: 40, Difference: 40, Status: payment.StatusPartial}}
	assert.Equal(t, want, atOrder)
	assert.Equal(t, want, atDelivery)
	assert.Equal(t, want, atOrderList)
	assert.Equal(t, want, atDeliveryList)
}

func TestAmounts_ListMatchesSingle(t *testing.T) {
	db := pgtest.New(t)
	for _, mode := range []groupbuy.PricingMode{groupbuy.PricingModePerItem, groupbuy.PricingModeWholeOrder} {
		t.Run(fmt.Sprintf("mode %d", mode), func(t *testing.T) {
			s := newAmountSetup(t, db, fmt.Sprintf("list-%d", mode), mode)
			other := newAmountSetup(t, db, fmt.Sprintf("other-%d", mode), mode)
			buyer := func(n int) *user.User {
				return fixtures.User(t, db, fmt.Sprintf("buyer-%d-%d", mode, n), user.RoleUser)
			}
			order := func(n int, lines ...fixtures.OrderLine) (string, *user.User) {
				b := buyer(n)
				return fixtures.Order(t, db, fmt.Sprintf("order-%d-%d", mode, n), s.gb.ID, b.ID, lines...), b
			}
			ordered, failed := groupbuy.OrderItemStatusOrdered, groupbuy.OrderItemStatusFailed

			// 1: items in every state, a shipping fee, all four kinds of payment.
			o1, b1 := order(1,
				s.line(s.plain, 4, groupbuy.OrderItemStatusUnordered),
				s.line(s.red, 2, ordered),
				s.line(s.gold, 1, groupbuy.OrderItemStatusArrivedDomestic),
				s.line(s.gold, 2, failed),
				s.line(s.plain, 1, groupbuy.OrderItemStatusDelivered))
			setShippingFee(t, db, o1, 60)
			s.pay(t, fmt.Sprintf("p-%d-1a", mode), o1, "confirmed", 200, b1.ID)
			s.pay(t, fmt.Sprintf("p-%d-1b", mode), o1, "pending", 150, b1.ID)
			s.pay(t, fmt.Sprintf("p-%d-1c", mode), o1, "rejected", 999, b1.ID)
			s.pay(t, fmt.Sprintf("p-%d-1d", mode), o1, "confirmed", -30, s.org.ID)
			addAdjustment(t, db, fmt.Sprintf("adj-%d-1a", mode), o1, 40, s.org.ID)
			addAdjustment(t, db, fmt.Sprintf("adj-%d-1b", mode), o1, -15, s.org.ID)
			// 2: only failed items, overpaid.
			o2, b2 := order(2, s.line(s.red, 5, failed))
			s.pay(t, fmt.Sprintf("p-%d-2", mode), o2, "confirmed", 125, b2.ID)
			// 3: no items at all, no payments; a discount cannot make it negative.
			o3, b3 := order(3)
			addAdjustment(t, db, fmt.Sprintf("adj-%d-3", mode), o3, -50, s.org.ID)
			// 4: paid exactly.
			o4, b4 := order(4, s.line(s.plain, 3, ordered))
			single4, err := s.svc.OrderAmounts(context.Background(), o4)
			require.NoError(t, err)
			s.pay(t, fmt.Sprintf("p-%d-4", mode), o4, "confirmed", single4.Summary.Payable, b4.ID)
			// Confirmed cost shares: o3's cannot lift it above 0 (-50 + 20).
			addCostShares(t, db, fmt.Sprintf("cost-%d", mode), s.gb.ID, map[string]int64{o1: 33, o2: 10, o3: 20})
			// 5: a VIP's order, at the VIP rate 0.2 (VP-03): 10 yen = 2, red 20,
			// gold 292 (291.6).
			orgCtx := fixtures.AuthContext(s.org)
			_, _, err = s.svc.SetGroupBuyVipRate(orgCtx, s.gb.ID, "0.2")
			require.NoError(t, err)
			vipLine := func(spec *groupbuy.ProductSpec, qty int, price int64) fixtures.OrderLine {
				l := s.line(spec, qty, ordered)
				if l.UnitPrice != nil {
					l.UnitPrice = &price
				}
				return l
			}
			o5, b5 := order(5, vipLine(s.plain, 4, 2), vipLine(s.gold, 2, 292), vipLine(s.red, 2, 20))
			require.NoError(t, s.svc.AddGroupBuyVip(orgCtx, s.gb.ID, b5.ID))
			// Being a VIP of another group buy changes nothing here.
			require.NoError(t, s.svc.AddGroupBuyVip(fixtures.AuthContext(other.org), other.gb.ID, b1.ID))
			// An order of another group buy stays out of the list.
			ob := buyer(99)
			otherOrder := fixtures.Order(t, db, fmt.Sprintf("other-order-%d", mode), other.gb.ID, ob.ID, other.line(other.gold, 1, ordered))
			fixtures.Payment(t, db, fmt.Sprintf("p-%d-other", mode), fixtures.PaymentRow{OrderID: otherOrder, Status: "confirmed", Amount: 7, RecordedBy: ob.ID})

			// 6: proposed products with a fee beside listed ones (PX-28), one of
			// them the VIP's: lines pin 4 and 30 a piece, the specs now carry 5
			// and 31, the VIP fee 3.
			o6, b6 := order(6, s.line(s.plain, 2, ordered))
			b7 := buyer(7)
			require.NoError(t, s.svc.AddGroupBuyVip(orgCtx, s.gb.ID, b7.ID))
			require.NoError(t, db.Exec(`UPDATE group_buys SET proxy_fee_kind = 'fixed', proxy_fee_amount = 7 WHERE id = ?`, s.gb.ID).Error)
			proposed := func(u *user.User, name string) (string, string) {
				p, err := s.svc.AddProduct(orgCtx, s.gb.ID, service.ProductInput{Name: name, PriceOriginal: "1000"})
				require.NoError(t, err)
				require.NoError(t, db.Exec(`UPDATE products SET proposed_by = ? WHERE id = ?`, u.ID, p.ID).Error)
				require.NoError(t, db.Exec(`UPDATE product_specs SET proxy_fee_final = 31, vip_proxy_fee_final = 3 WHERE product_id = ?`, p.ID).Error)
				return p.ID, p.Specs[0].ID
			}
			pinned := func(orderID, productID, specID string, qty int, status groupbuy.OrderItemStatus, fee int64) {
				var price any
				if mode == groupbuy.PricingModePerItem {
					price = 200
				} else {
					fee = 0
				}
				require.NoError(t, db.Exec(`INSERT INTO order_items (id, order_id, product_id, spec_id, quantity, unit_price, unit_fee, status, ordered_at)
					VALUES (?, ?, ?, ?, ?, ?, ?, ?, now())`, uuid.NewString(), orderID, productID, specID, qty, price, fee, string(status)).Error)
			}
			prod, spec := proposed(b6, "figure")
			pinned(o6, prod, spec, 3, ordered, 30)
			pinned(o6, prod, spec, 1, groupbuy.OrderItemStatusUnordered, 4)
			pinned(o6, prod, spec, 2, failed, 30)
			o7, _ := func() (string, *user.User) {
				return fixtures.Order(t, db, fmt.Sprintf("order-%d-7", mode), s.gb.ID, b7.ID), b7
			}()
			vipProd, vipSpec := proposed(b7, "vip figure")
			pinned(o7, vipProd, vipSpec, 2, ordered, 3)

			list, err := s.svc.ListOrderAmounts(context.Background(), s.gb.ID)
			require.NoError(t, err)
			assert.ElementsMatch(t, []string{o1, o2, o3, o4, o5, o6, o7}, keys(list))
			for _, id := range []string{o1, o2, o3, o4, o5, o6, o7} {
				single, err := s.svc.OrderAmounts(context.Background(), id)
				require.NoError(t, err)
				assert.Equal(t, single, list[id], "order %s", id)
			}
			// The sums themselves agree too, the ones no amount above uses
			// (re-pricing's ItemsAtFinal) included.
			repo := postgres.NewGroupBuyRepository(db)
			_, totals, err := repo.ListOrderTotals(context.Background(), s.gb.ID)
			require.NoError(t, err)
			for id, u := range map[string]*user.User{o1: b1, o2: b2, o3: b3, o4: b4, o5: b5, o6: b6, o7: b7} {
				o, gb, err := repo.GetUserOrder(context.Background(), s.gb.ID, u.ID)
				require.NoError(t, err)
				single, err := gb.OrderTotals(o)
				require.NoError(t, err)
				listed := totals[id]
				assert.True(t, single.ItemsAtOriginal.Equal(listed.ItemsAtOriginal), "order %s: %s vs %s", id, single.ItemsAtOriginal, listed.ItemsAtOriginal)
				single.ItemsAtOriginal, listed.ItemsAtOriginal = decimal.Zero, decimal.Zero
				assert.True(t, single.ProposedAtOriginal.Equal(listed.ProposedAtOriginal), "order %s: %s vs %s", id, single.ProposedAtOriginal, listed.ProposedAtOriginal)
				single.ProposedAtOriginal, listed.ProposedAtOriginal = decimal.Zero, decimal.Zero
				assert.Equal(t, single, listed, "order %s", id)
			}
			// 4 plain at 3 + 2 red at 25 + 1 gold at 365 + 1 plain at 3 (the
			// failed golds out); whole-order items have current prices too.
			assert.Equal(t, int64(4*3+2*25+365+3), totals[o1].ItemsAtFinal)
			assert.Equal(t, int64(4*2+2*292+2*20), totals[o5].ItemsAtFinal)
			// The failed figures out of every fee sum; the VIP's current fee.
			assert.Equal(t, int64(4*31), totals[o6].FeesAtFinal)
			assert.Equal(t, int64(2*3), totals[o7].FeesAtFinal)
			assert.Equal(t, []int64{4, 2}, []int64{totals[o6].ProposedQuantity, totals[o7].ProposedQuantity})
			assert.True(t, decimal.NewFromInt(4000).Equal(totals[o6].ProposedAtOriginal), totals[o6].ProposedAtOriginal.String())
			fee6, fee7 := int64(3*30+4), int64(2*3)
			if mode == groupbuy.PricingModeWholeOrder {
				fee6, fee7 = 4*7, 2*7
			}
			assert.Equal(t, []int64{fee6, fee7}, []int64{list[o6].ProxyFee, list[o7].ProxyFee})
			assert.Zero(t, list[o1].ProxyFee)
			assert.True(t, totals[o5].VIP)
			assert.False(t, totals[o1].VIP)
			if mode == groupbuy.PricingModePerItem {
				assert.Equal(t, int64(632), list[o5].Goods)
			} else {
				// (40 + 2916 + 200) × 0.2 = 631.2.
				assert.Equal(t, int64(631), list[o5].Goods)
			}

			// The amounts themselves, so that "both agree" is not "both wrong".
			single1, err := s.svc.OrderAmounts(context.Background(), o1)
			require.NoError(t, err)
			if mode == groupbuy.PricingModePerItem {
				// 4 × 3 + 2 × 25 + 365 + 1 × 3 = 430.
				assert.Equal(t, int64(430), single1.Goods)
			} else {
				// (5 × 10 + 2 × 100 + 1458) × 0.25 = 427, rounded once. Rounding
				// each spec would give 12.5 → 13, 50, 364.5 → 365 = 428; each
				// line 10 + 50 + 365 + 2.5 → 3 = 428; each unit 430.
				assert.Equal(t, int64(427), single1.Goods)
			}
			assert.Equal(t, single1.Goods+60+40-15+33, single1.Summary.Payable)
			assert.Equal(t, int64(170), single1.Summary.Confirmed)
			assert.Equal(t, int64(150), single1.Summary.Pending)
			assert.Equal(t, single1.Summary.Payable-170, single1.Summary.Difference)
			assert.Equal(t, payment.StatusPartial, single1.Summary.Status)

			assert.Equal(t, groupbuy.OrderAmounts{Summary: payment.Summary{Payable: 10, Confirmed: 125, Difference: -115, Status: payment.StatusOverpaid}}, list[o2])
			assert.Equal(t, groupbuy.OrderAmounts{Summary: payment.Summary{Status: payment.StatusPaid}}, list[o3])
			assert.Equal(t, payment.StatusPaid, list[o4].Summary.Status)
		})
	}
}

func TestOrderAmounts_NotFound(t *testing.T) {
	db := pgtest.New(t)
	svc := service.NewGroupBuyService(postgres.NewGroupBuyRepository(db), time.Now)
	_, err := svc.OrderAmounts(context.Background(), fixtures.ID("no-such-order"))
	assert.ErrorIs(t, err, domainerr.ErrNotFound)

	list, err := svc.ListOrderAmounts(context.Background(), fixtures.ID("no-such-group-buy"))
	assert.ErrorIs(t, err, domainerr.ErrNotFound)
	assert.Nil(t, list)
}

func keys[V any](m map[string]V) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	return out
}
