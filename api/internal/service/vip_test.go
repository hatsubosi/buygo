package service_test

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"

	"github.com/hatsubosi/buygo/api/internal/domain/account"
	"github.com/hatsubosi/buygo/api/internal/domain/auth"
	"github.com/hatsubosi/buygo/api/internal/domain/domainerr"
	"github.com/hatsubosi/buygo/api/internal/domain/groupbuy"
	"github.com/hatsubosi/buygo/api/internal/domain/payment"
	"github.com/hatsubosi/buygo/api/internal/domain/user"
	"github.com/hatsubosi/buygo/api/internal/service"
	"github.com/hatsubosi/buygo/api/internal/testutil/fixtures"
	"github.com/hatsubosi/buygo/api/internal/testutil/pgtest"
)

// The shop of newShop at rate 0.25 sells the snack at 10 and a shirt at 25;
// at the VIP rate 0.2 they cost a VIP 8 and 20.

func (sh *shop) vipRate(t *testing.T, rate string) {
	t.Helper()
	_, _, err := sh.svc.SetGroupBuyVipRate(sh.orgCtx, sh.gb.ID, rate)
	require.NoError(t, err)
}

func (sh *shop) addVip(t *testing.T, userID string) {
	t.Helper()
	require.NoError(t, sh.svc.AddGroupBuyVip(sh.orgCtx, sh.gb.ID, userID))
}

func (sh *shop) removeVip(t *testing.T, userID string) {
	t.Helper()
	require.NoError(t, sh.svc.RemoveGroupBuyVip(sh.orgCtx, sh.gb.ID, userID))
}

// lines is the order's lines as "spec price×quantity", oldest first; a
// whole-order line has no price.
func (sh *shop) lines(t *testing.T, orderID string) []string {
	t.Helper()
	var rows []struct {
		Name      string
		UnitPrice *int64
		Quantity  int
	}
	require.NoError(t, sh.db.Raw(`SELECT COALESCE(NULLIF(s.name, ''), p.name) AS name, oi.unit_price, oi.quantity
		FROM order_items oi JOIN product_specs s ON s.id = oi.spec_id JOIN products p ON p.id = s.product_id
		WHERE oi.order_id = ? ORDER BY oi.ordered_at, name`, orderID).Scan(&rows).Error)
	out := []string{}
	for _, r := range rows {
		price := "-"
		if r.UnitPrice != nil {
			price = fmt.Sprint(*r.UnitPrice)
		}
		out = append(out, fmt.Sprintf("%s %s×%d", r.Name, price, r.Quantity))
	}
	return out
}

// vipPrices is "price/vip price" of the product named name and of each of its
// specs ("-" for no VIP price), read from the tables.
func vipPrices(t *testing.T, db *gorm.DB, groupBuyID, name string) []string {
	t.Helper()
	var rows []struct {
		Row           string
		PriceFinal    int64
		VipPriceFinal *int64
	}
	require.NoError(t, db.Raw(`SELECT '' AS row, price_final, vip_price_final FROM products WHERE group_buy_id = @g AND name = @n
		UNION ALL SELECT s.name, s.price_final, s.vip_price_final FROM product_specs s JOIN products p ON p.id = s.product_id
		WHERE p.group_buy_id = @g AND p.name = @n ORDER BY row`, map[string]any{"g": groupBuyID, "n": name}).Scan(&rows).Error)
	out := []string{}
	for _, r := range rows {
		vip := "-"
		if r.VipPriceFinal != nil {
			vip = fmt.Sprint(*r.VipPriceFinal)
		}
		out = append(out, fmt.Sprintf("%s=%d/%s", r.Row, r.PriceFinal, vip))
	}
	return out
}

// shopSettings are newShop's settings again, as an UpdateGroupBuy sends them.
func shopSettings(change ...shopOption) service.GroupBuySettingsInput {
	in := snackSettings("0.25", groupbuy.RoundingConfig{Method: groupbuy.RoundingMethodRound})
	in.Title = "shop"
	in.Payment = &service.PaymentSettingsInput{CashEnabled: true}
	in.PickupOptions = []service.PickupOptionInput{
		{Type: groupbuy.PickupTypeSelf},
		{Type: groupbuy.PickupTypeHome, Fee: 80},
		{Type: groupbuy.PickupTypeStore, Fee: 60, InfoMode: groupbuy.PickupInfoModeCollect},
	}
	for _, c := range change {
		c(&in)
	}
	return in
}

func withRate(rate string, rounding groupbuy.RoundingConfig) shopOption {
	return func(in *service.GroupBuySettingsInput) { in.ExchangeRate, in.Rounding = rate, &rounding }
}

func TestRule_VP01_VipPriceComputed(t *testing.T) {
	sh := newShop(t)
	// Set before the rate: no VIP price anywhere.
	assert.Equal(t, []string{"=25/-", "M=25/-", "S=25/-"}, vipPrices(t, sh.db, sh.gb.ID, "shirt"))
	sh.vipRate(t, "0.2")
	assert.Equal(t, []string{"=25/20", "M=25/20", "S=25/20"}, vipPrices(t, sh.db, sh.gb.ID, "shirt"))

	// A spec with its own original price converts that one.
	p, err := sh.svc.AddProduct(sh.orgCtx, sh.gb.ID, service.ProductInput{Name: "own", PriceOriginal: "100",
		Specs: []service.SpecInput{{Name: "a"}, {Name: "b", PriceOriginal: "200"}}})
	require.NoError(t, err)
	assert.Equal(t, []string{"=25/20", "a=25/20", "b=50/40"}, vipPrices(t, sh.db, sh.gb.ID, "own"))

	// A rate of the product's own: no VIP price; removed, it is back.
	specs := []service.SpecInput{{ID: p.Specs[0].ID, Name: "a"}, {ID: p.Specs[1].ID, Name: "b", PriceOriginal: "200"}}
	_, err = sh.svc.UpdateProduct(sh.orgCtx, p.ID, service.ProductInput{Name: "own", PriceOriginal: "100", ExchangeRate: "0.3", Specs: specs}, nil)
	require.NoError(t, err)
	assert.Equal(t, []string{"=30/-", "a=30/-", "b=60/-"}, vipPrices(t, sh.db, sh.gb.ID, "own"))
	_, err = sh.svc.UpdateProduct(sh.orgCtx, p.ID, service.ProductInput{Name: "own", PriceOriginal: "100", Specs: specs}, nil)
	require.NoError(t, err)
	assert.Equal(t, []string{"=25/20", "a=25/20", "b=50/40"}, vipPrices(t, sh.db, sh.gb.ID, "own"))

	// The same for a product without variants, whose default spec an update
	// with no specs keeps as it was loaded.
	plain, err := sh.svc.AddProduct(sh.orgCtx, sh.gb.ID, service.ProductInput{Name: "plain", PriceOriginal: "100"})
	require.NoError(t, err)
	_, err = sh.svc.UpdateProduct(sh.orgCtx, plain.ID, service.ProductInput{Name: "plain", PriceOriginal: "100", ExchangeRate: "0.3"}, nil)
	require.NoError(t, err)
	assert.Equal(t, []string{"=30/-", "=30/-"}, vipPrices(t, sh.db, sh.gb.ID, "plain"))

	// Price 0 is a VIP price of 0, not "none".
	_, err = sh.svc.AddProduct(sh.orgCtx, sh.gb.ID, service.ProductInput{Name: "free", PriceOriginal: "0"})
	require.NoError(t, err)
	assert.Equal(t, []string{"=0/0", "=0/0"}, vipPrices(t, sh.db, sh.gb.ID, "free"))

	// The VIP rate may be higher than the normal one.
	sh.vipRate(t, "0.5")
	assert.Equal(t, []string{"=25/50", "M=25/50", "S=25/50"}, vipPrices(t, sh.db, sh.gb.ID, "shirt"))
}

// A product's own rounding (and no own rate) rounds its VIP price too
// (decision: the same rounding as that product's normal price).
func TestRule_VP01_VipPriceComputed_ProductRounding(t *testing.T) {
	sh := newShop(t, withRate("0.215", groupbuy.RoundingConfig{Method: groupbuy.RoundingMethodCeil, Digit: 2}))
	sh.vipRate(t, "0.21")
	_, err := sh.svc.AddProduct(sh.orgCtx, sh.gb.ID, service.ProductInput{Name: "units", PriceOriginal: "1000",
		Rounding: &groupbuy.RoundingConfig{Method: groupbuy.RoundingMethodFloor}})
	require.NoError(t, err)
	// 1000 × 0.215 = 215 and 1000 × 0.21 = 210, floored to whole dollars; by
	// the group buy's rounding the VIP would pay 300.
	assert.Equal(t, []string{"=215/210", "=215/210"}, vipPrices(t, sh.db, sh.gb.ID, "units"))
}

func TestRule_VP02_EveryPriceWriteStoresVipPrice(t *testing.T) {
	sh := newShop(t)
	sh.vipRate(t, "0.2")
	assert.Equal(t, []string{"=10/8", "=10/8"}, vipPrices(t, sh.db, sh.gb.ID, "snack"), "VIP-rate change")

	added, err := sh.svc.AddProduct(sh.orgCtx, sh.gb.ID, service.ProductInput{Name: "added", PriceOriginal: "100",
		Specs: []service.SpecInput{{Name: "a", PriceOriginal: "200"}}})
	require.NoError(t, err)
	assert.Equal(t, []string{"=25/20", "a=50/40"}, vipPrices(t, sh.db, sh.gb.ID, "added"), "add")

	_, err = sh.svc.BatchAddProducts(sh.orgCtx, sh.gb.ID, []service.ProductInput{{Name: "batch", PriceOriginal: "100"}}, false)
	require.NoError(t, err)
	assert.Equal(t, []string{"=25/20", "=25/20"}, vipPrices(t, sh.db, sh.gb.ID, "batch"), "batch add")

	_, err = sh.svc.UpdateProduct(sh.orgCtx, added.ID, service.ProductInput{Name: "added", PriceOriginal: "300",
		Specs: []service.SpecInput{{ID: added.Specs[0].ID, Name: "a", PriceOriginal: "400"}, {Name: "b"}}}, nil)
	require.NoError(t, err)
	assert.Equal(t, []string{"=75/60", "a=100/80", "b=75/60"}, vipPrices(t, sh.db, sh.gb.ID, "added"), "update, new spec included")

	// The normal rate changes price_final only.
	_, repriced, err := sh.svc.UpdateGroupBuy(sh.orgCtx, sh.gb.ID,
		shopSettings(withRate("0.3", groupbuy.RoundingConfig{Method: groupbuy.RoundingMethodRound})))
	require.NoError(t, err)
	assert.NotEmpty(t, repriced)
	assert.Equal(t, []string{"=30/20", "=30/20"}, vipPrices(t, sh.db, sh.gb.ID, "batch"), "rate change")

	// The rounding changes both: 100 × 0.2 = 20 down to tens stays 20.
	_, _, err = sh.svc.UpdateGroupBuy(sh.orgCtx, sh.gb.ID,
		shopSettings(withRate("0.33", groupbuy.RoundingConfig{Method: groupbuy.RoundingMethodCeil, Digit: 2})))
	require.NoError(t, err)
	assert.Equal(t, []string{"=100/100", "=100/100"}, vipPrices(t, sh.db, sh.gb.ID, "batch"), "rounding change")

	v, changed, err := sh.svc.SetGroupBuyVipRate(sh.orgCtx, sh.gb.ID, "")
	require.NoError(t, err)
	assert.Nil(t, v.GroupBuy.VIPExchangeRate)
	assert.NotEmpty(t, changed, "clearing reprices")
	for _, name := range []string{"snack", "shirt", "added", "batch"} {
		for _, row := range vipPrices(t, sh.db, sh.gb.ID, name) {
			assert.True(t, strings.HasSuffix(row, "/-"), "%s %s", name, row)
		}
	}
}

// A converted VIP price past money.MaxAmount rejects the write, as a normal
// one does.
func TestRule_VP02_EveryPriceWriteStoresVipPrice_Limit(t *testing.T) {
	for _, mode := range []groupbuy.PricingMode{groupbuy.PricingModePerItem, groupbuy.PricingModeWholeOrder} {
		t.Run(fmt.Sprintf("mode %d", mode), func(t *testing.T) {
			sh := newShop(t, withPricing(mode))
			_, err := sh.svc.AddProduct(sh.orgCtx, sh.gb.ID, service.ProductInput{Name: "dear", PriceOriginal: "1000000000"})
			require.NoError(t, err)
			_, _, err = sh.svc.SetGroupBuyVipRate(sh.orgCtx, sh.gb.ID, "2")
			assert.ErrorIs(t, err, service.ErrInvalidArgument)
			assert.ErrorContains(t, err, "換算後的 VIP 價", "only the VIP price passes the limit")
			assert.Equal(t, []string{"=10/-", "=10/-"}, vipPrices(t, sh.db, sh.gb.ID, "snack"), "nothing changed")

			sh.vipRate(t, "0.9")
			_, err = sh.svc.AddProduct(sh.orgCtx, sh.gb.ID, service.ProductInput{Name: "dearer", PriceOriginal: "2000000000"})
			assert.ErrorIs(t, err, service.ErrInvalidArgument, "900000000 normal at 0.25, 1800000000 for a VIP")
			assert.ErrorContains(t, err, "換算後的 VIP 價")
		})
	}
}

func TestRule_VP03_NewLinesUseVipPrice(t *testing.T) {
	for _, by := range []string{"member", "manager"} {
		t.Run(by, func(t *testing.T) {
			sh := newShop(t)
			sh.vipRate(t, "0.2")
			u, ctx := sh.buyer(t)
			// other is a member who is not on the list: always the normal price.
			_, otherCtx := sh.buyer(t)
			var orderID string
			save := func(items ...service.DesiredQuantity) {
				t.Helper()
				sh.clk.Advance(time.Minute)
				switch {
				case by == "manager":
					var contact *service.ContactInput
					if orderID == "" {
						contact = &lineContact
					}
					v, _ := sh.mustAdjust(t, u, contact, items...)
					orderID = v.Order.ID
				case orderID == "":
					orderID = sh.save(t, ctx, sh.order(items...)).Order.ID
				default:
					sh.save(t, ctx, sh.change(items...))
				}
			}

			save(want(sh.s, 2))
			assert.Equal(t, []string{"S 25×2"}, sh.lines(t, orderID))
			sh.addVip(t, u.ID)
			assert.Equal(t, []string{"S 25×2"}, sh.lines(t, orderID), "joining the list changes no line")
			save(want(sh.s, 3))
			assert.Equal(t, []string{"S 25×2", "S 20×1"}, sh.lines(t, orderID))
			save(want(sh.m, 1))
			assert.Equal(t, []string{"S 25×2", "S 20×1", "M 20×1"}, sh.lines(t, orderID))
			save(want(sh.s, 1))
			assert.Equal(t, []string{"S 25×1", "M 20×1"}, sh.lines(t, orderID), "the latest lines go first")
			sh.removeVip(t, u.ID)
			assert.Equal(t, []string{"S 25×1", "M 20×1"}, sh.lines(t, orderID))
			save(want(sh.m, 2))
			assert.Equal(t, []string{"S 25×1", "M 20×1", "M 25×1"}, sh.lines(t, orderID))

			other := sh.save(t, otherCtx, sh.order(want(sh.s, 1))).Order
			assert.Equal(t, []string{"S 25×1"}, sh.lines(t, other.ID))
			// A VIP rate change changes prices only.
			sh.addVip(t, u.ID)
			sh.vipRate(t, "0.1")
			assert.Equal(t, []string{"S 25×1", "M 20×1", "M 25×1"}, sh.lines(t, orderID))
			save(want(sh.m, 3))
			assert.Equal(t, []string{"S 25×1", "M 20×1", "M 25×1", "M 10×1"}, sh.lines(t, orderID))
		})
	}
}

// A product with its own rate has no VIP price: the VIP pays the normal one.
func TestRule_VP03_NewLinesUseVipPrice_NoVipPrice(t *testing.T) {
	sh := newShop(t)
	sh.vipRate(t, "0.2")
	own, err := sh.svc.AddProduct(sh.orgCtx, sh.gb.ID, service.ProductInput{Name: "own", PriceOriginal: "100", ExchangeRate: "0.3"})
	require.NoError(t, err)
	u, ctx := sh.buyer(t)
	sh.addVip(t, u.ID)
	o := sh.save(t, ctx, sh.order(want(own.Specs[0], 1))).Order
	assert.Equal(t, []string{"own 30×1"}, sh.lines(t, o.ID))
}

// The VIP price of a new line comes from the spec row as locked, not from the
// products read before the lock.
func TestRule_VP11_ConcurrentVipChangeAndSave_LockedPrice(t *testing.T) {
	pgtest.FailOnDeadlock(t, pgtest.New(t))
	sh := newShop(t)
	sh.vipRate(t, "0.2")
	u, ctx := sh.buyer(t)
	sh.addVip(t, u.ID)

	tx := sh.db.Begin()
	t.Cleanup(func() { tx.Rollback() })
	require.NoError(t, tx.Exec(`UPDATE product_specs SET vip_price_final = 7 WHERE id = ?`, sh.s.ID).Error)
	done := make(chan error, 1)
	go func() {
		_, _, err := sh.svc.SaveMyOrder(ctx, sh.order(want(sh.s, 1)))
		done <- err
	}()
	require.Eventually(t, func() bool { return sh.lockWaiters(t) == 1 }, 10*time.Second, 10*time.Millisecond)
	require.NoError(t, tx.Commit().Error)
	require.NoError(t, <-done)
	var price int64
	require.NoError(t, sh.db.Raw(`SELECT unit_price FROM order_items WHERE spec_id = ?`, sh.s.ID).Scan(&price).Error)
	assert.Equal(t, int64(7), price)
}

// VIP list changes, VIP rate changes, re-pricing and product saves against
// members' saves: every line is wholly at one price, and nothing deadlocks.
func TestRule_VP11_ConcurrentVipChangeAndSave(t *testing.T) {
	pgtest.FailOnDeadlock(t, pgtest.New(t))
	sh := newShop(t)
	sh.vipRate(t, "0.2")
	type member struct {
		u   *user.User
		ctx context.Context
		id  string
	}
	members := make([]member, 6)
	for i := range members {
		u, ctx := sh.buyer(t)
		members[i] = member{u: u, ctx: ctx, id: sh.save(t, ctx, sh.order(want(sh.s, 1))).Order.ID}
	}
	shirtInput := func(price string) service.ProductInput {
		return service.ProductInput{Name: "shirt", PriceOriginal: price,
			Specs: []service.SpecInput{{ID: sh.s.ID, Name: "S"}, {ID: sh.m.ID, Name: "M"}}}
	}
	var wg sync.WaitGroup
	errs := make(chan error, 200)
	run := func(f func() error) {
		wg.Add(1)
		go func() {
			defer wg.Done()
			errs <- f()
		}()
	}
	for round := range 4 {
		for _, m := range members {
			run(func() error {
				_, _, err := sh.svc.SaveMyOrder(m.ctx, sh.change(want(sh.s, 2+round), want(sh.m, 1+round)))
				return err
			})
			run(func() error {
				err := sh.svc.AddGroupBuyVip(sh.orgCtx, sh.gb.ID, m.u.ID)
				if round%2 == 1 {
					err = sh.svc.RemoveGroupBuyVip(sh.orgCtx, sh.gb.ID, m.u.ID)
					if errorsIsNotFound(err) {
						err = nil
					}
				}
				return err
			})
		}
		run(func() error { _, err := sh.svc.RepriceOrders(sh.orgCtx, sh.gb.ID, false); return err })
		run(func() error {
			_, err := sh.svc.UpdateProduct(sh.orgCtx, sh.s.ProductID, shirtInput("100"), nil)
			return err
		})
		run(func() error {
			_, _, err := sh.svc.SetGroupBuyVipRate(sh.orgCtx, sh.gb.ID, []string{"0.2", "0.16"}[round%2])
			return err
		})
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		assert.NoError(t, err)
	}
	// Normal 25; VIP 20 at 0.2 and 16 at 0.16. Nothing else exists.
	for _, m := range members {
		for _, line := range sh.lines(t, m.id) {
			assert.Regexp(t, `^[SM] (25|20|16)×\d+$`, line)
		}
	}
	// With everything settled, one re-pricing puts each line on the price of
	// its member as listed now.
	_, err := sh.svc.RepriceOrders(sh.orgCtx, sh.gb.ID, false)
	require.NoError(t, err)
	var vip int64
	require.NoError(t, sh.db.Raw(`SELECT vip_price_final FROM product_specs WHERE id = ?`, sh.s.ID).Scan(&vip).Error)
	for _, m := range members {
		var listed bool
		require.NoError(t, sh.db.Raw(`SELECT EXISTS (SELECT 1 FROM group_buy_vips WHERE group_buy_id = ? AND user_id = ?)`, sh.gb.ID, m.u.ID).Scan(&listed).Error)
		price := int64(25)
		if listed {
			price = vip
		}
		for _, line := range sh.lines(t, m.id) {
			assert.Contains(t, line, fmt.Sprintf(" %d×", price), "listed=%v", listed)
		}
	}
}

func TestRule_VP04_RepriceUsesEachMembersPrice(t *testing.T) {
	sh := newShop(t)
	sh.vipRate(t, "0.2")
	// joins: ordered at the normal price, then listed. leaves: ordered as a
	// VIP, then removed. stays: never listed.
	joins, joinsCtx := sh.buyer(t)
	leaves, leavesCtx := sh.buyer(t)
	_, staysCtx := sh.buyer(t)
	sh.addVip(t, leaves.ID)
	a := sh.save(t, joinsCtx, sh.order(want(sh.s, 2))).Order.ID
	b := sh.save(t, leavesCtx, sh.order(want(sh.s, 2))).Order.ID
	c := sh.save(t, staysCtx, sh.order(want(sh.s, 2))).Order.ID
	require.Equal(t, []string{"S 20×2"}, sh.lines(t, b))
	sh.addVip(t, joins.ID)
	sh.removeVip(t, leaves.ID)

	changes := func(r *service.RepriceResult) map[string]int64 {
		out := map[string]int64{}
		for _, row := range r.Rows {
			out[row.OrderID] = row.PayableChange
		}
		return out
	}
	preview, err := sh.svc.RepriceOrders(sh.orgCtx, sh.gb.ID, true)
	require.NoError(t, err)
	assert.Equal(t, map[string]int64{a: -10, b: 10, c: 0}, changes(preview))
	applied, err := sh.svc.RepriceOrders(sh.orgCtx, sh.gb.ID, false)
	require.NoError(t, err)
	assert.Equal(t, preview.Rows, applied.Rows)
	assert.Equal(t, preview.NewGoodsTotal, applied.NewGoodsTotal)
	assert.Equal(t, []string{"S 20×2"}, sh.lines(t, a))
	assert.Equal(t, []string{"S 25×2"}, sh.lines(t, b), "an ex-VIP's lines rise to the normal price")
	assert.Equal(t, []string{"S 25×2"}, sh.lines(t, c))

	// The VIP price alone changes (the normal one does not).
	sh.vipRate(t, "0.16")
	applied, err = sh.svc.RepriceOrders(sh.orgCtx, sh.gb.ID, false)
	require.NoError(t, err)
	assert.Equal(t, map[string]int64{a: -8, b: 0, c: 0}, changes(applied))
	assert.Equal(t, []string{"S 16×2"}, sh.lines(t, a))
}

func TestRule_VP05_WholeOrderFollowsVipStatus(t *testing.T) {
	sh := newShop(t, withPricing(groupbuy.PricingModeWholeOrder))
	sh.vipRate(t, "0.2")
	u, ctx := sh.buyer(t)
	o := sh.save(t, ctx, sh.order(want(sh.s, 4))).Order
	paid := sh.addPayment(t, ctx, o.ID, cash(80))
	_, err := sh.svc.ConfirmPayment(sh.orgCtx, paid.Order.Payments[0].ID, 80)
	require.NoError(t, err)
	cost := sh.addCost(t, costInput("30", groupbuy.SplitByAmount))
	sh.confirmShare(t, cost.ID)

	amounts := func() groupbuy.OrderAmounts {
		t.Helper()
		v, err := sh.svc.GetOrder(sh.orgCtx, o.ID)
		require.NoError(t, err)
		return v.Amounts
	}
	// 400 yen × 0.25 = 100, the share 30.
	assert.Equal(t, int64(100), amounts().Goods)
	assert.Equal(t, payment.StatusPartial, amounts().Summary.Status)
	sh.addVip(t, u.ID)
	assert.Equal(t, int64(80), amounts().Goods)
	assert.Equal(t, int64(110), amounts().Summary.Payable, "the confirmed share stays")
	assert.Equal(t, int64(30), amounts().Summary.Difference)
	assert.Equal(t, []string{"S -×4"}, sh.lines(t, o.ID))
	sh.vipRate(t, "0.125")
	assert.Equal(t, int64(50), amounts().Goods)
	assert.Equal(t, int64(80), amounts().Summary.Payable)
	assert.Equal(t, payment.StatusPaid, amounts().Summary.Status)
	sh.removeVip(t, u.ID)
	assert.Equal(t, int64(100), amounts().Goods)
	assert.Equal(t, int64(130), amounts().Summary.Payable)
}

func TestRule_OR21_VipOrderCap(t *testing.T) {
	for _, mode := range []groupbuy.PricingMode{groupbuy.PricingModePerItem, groupbuy.PricingModeWholeOrder} {
		t.Run(fmt.Sprintf("mode %d", mode), func(t *testing.T) {
			sh := newShop(t, withPricing(mode))
			// 100,000,000 yen: 25,000,000 normal, 200,000,000 for a VIP.
			dear, err := sh.svc.AddProduct(sh.orgCtx, sh.gb.ID, service.ProductInput{Name: "dear", PriceOriginal: "100000000"})
			require.NoError(t, err)
			sh.vipRate(t, "2")
			vip, vipCtx := sh.buyer(t)
			sh.addVip(t, vip.ID)
			_, normalCtx := sh.buyer(t)

			_, _, err = sh.svc.SaveMyOrder(vipCtx, sh.order(want(dear.Specs[0], 6)))
			assert.ErrorIs(t, err, service.ErrInvalidArgument, "1,200,000,000 at the VIP rate")
			sh.save(t, vipCtx, sh.order(want(dear.Specs[0], 5)))
			sh.save(t, normalCtx, sh.order(want(dear.Specs[0], 6)))

			// A cheaper VIP rate lets a VIP buy what others cannot. A new order:
			// the lines of the one above keep their dearer price.
			sh.vipRate(t, "0.1")
			cheap, cheapCtx := sh.buyer(t)
			sh.addVip(t, cheap.ID)
			sh.save(t, cheapCtx, sh.order(want(dear.Specs[0], 41)))
			_, _, err = sh.svc.SaveMyOrder(normalCtx, sh.change(want(dear.Specs[0], 41)))
			assert.ErrorIs(t, err, service.ErrInvalidArgument)
		})
	}
}

func TestRule_VP06_SplitProfitTotalsUseVipGoods(t *testing.T) {
	for _, mode := range []groupbuy.PricingMode{groupbuy.PricingModePerItem, groupbuy.PricingModeWholeOrder} {
		t.Run(fmt.Sprintf("mode %d", mode), func(t *testing.T) {
			e := newAccEnv(t)
			sh := e.shop
			if mode == groupbuy.PricingModeWholeOrder {
				require.NoError(t, sh.db.Exec(`UPDATE group_buys SET pricing_mode = 'whole_order' WHERE id = ?`, sh.gb.ID).Error)
			}
			sh.vipRate(t, "0.2")
			vip, vipCtx := sh.buyer(t)
			sh.addVip(t, vip.ID)
			_, normalCtx := sh.buyer(t)
			a := sh.save(t, vipCtx, sh.order(want(sh.s, 4))).Order.ID    // 80
			b := sh.save(t, normalCtx, sh.order(want(sh.s, 4))).Order.ID // 100

			jpy := costInput("1000", groupbuy.SplitByAmount)
			jpy.Currency = "JPY"
			cost := sh.addCost(t, jpy)
			preview := sh.preview(t, cost.ID)
			assert.Equal(t, int64(250), preview.AmountTWD, "costs convert at the normal rate")
			// 250 split 80 : 100.
			assert.Equal(t, map[string]int64{a: 111, b: 139}, byOrder(preview.Shares))

			profit, err := sh.svc.GetProfitSummary(sh.orgCtx, sh.gb.ID)
			require.NoError(t, err)
			assert.Equal(t, int64(180), profit.Summary.GoodsRevenue)
			assert.Equal(t, int64(200), profit.Summary.GoodsCost, "800 yen at the normal rate")
			assert.Equal(t, "0.25", profit.Summary.RateUsed.String())
			assert.Equal(t, int64(250), profit.Summary.OtherCosts)

			list, err := sh.svc.ListGroupBuyOrders(sh.orgCtx, service.ListOrdersInput{GroupBuyID: sh.gb.ID})
			require.NoError(t, err)
			assert.Equal(t, int64(180), list.PaymentTotals.PayableTotal)
			assert.Equal(t, int64(180), list.PaymentTotals.UnpaidAmount)

			todos, err := service.NewHomeService(sh.svc, nil).GetMyTodos(vipCtx)
			require.NoError(t, err)
			require.NotEmpty(t, todos)
			assert.Equal(t, int64(80), todos[0].Amount)

			// Paid at the VIP price and received, the VIP owes nothing.
			e.settle(t, vipCtx, a)
			assert.Equal(t, int64(80), sh.payable(t, a))
			assert.Empty(t, e.blockers(t, vipCtx))
			// The other paid 80 of 100: still in the way of deleting.
			e.exec(t, `UPDATE order_items SET status = 'delivered' WHERE order_id = ?`, b)
			fixtures.Payment(t, sh.db, "b-"+sh.gb.ID, fixtures.PaymentRow{OrderID: b, Status: "confirmed", Amount: 80, RecordedBy: sh.org.ID})
			blockers := e.blockers(t, normalCtx)
			require.Len(t, blockers, 1)
			assert.Equal(t, account.OrderNotPaid, blockers[0].Kind)
		})
	}
}

// vipCalls are the calls that write the VIP rate and list, for the
// permission tests.
func (sh *shop) vipWrites(ctx context.Context, groupBuyID, userID string) map[string]func() error {
	return map[string]func() error{
		"rate":   func() error { _, _, err := sh.svc.SetGroupBuyVipRate(ctx, groupBuyID, "0.2"); return err },
		"add":    func() error { return sh.svc.AddGroupBuyVip(ctx, groupBuyID, userID) },
		"remove": func() error { return sh.svc.RemoveGroupBuyVip(ctx, groupBuyID, userID) },
		"from favourites": func() error {
			return sh.svc.AddGroupBuyVipsFromFavorites(ctx, groupBuyID, []string{userID})
		},
	}
}

func (sh *shop) vipState(t *testing.T) string {
	t.Helper()
	var s string
	require.NoError(t, sh.db.Raw(`SELECT COALESCE(vip_exchange_rate::text, '-') || ' ' ||
		COALESCE((SELECT string_agg(user_id::text, ',' ORDER BY user_id) FROM group_buy_vips WHERE group_buy_id = g.id), '-')
		FROM group_buys g WHERE id = ?`, sh.gb.ID).Scan(&s).Error)
	return s
}

func TestRule_VP07_OnlyCreatorEdits(t *testing.T) {
	sh := newShop(t)
	manager, managerCtx := sh.buyer(t)
	fixtures.GroupBuyManager(t, sh.db, sh.gb.ID, manager.ID)
	member, memberCtx := sh.buyer(t)
	sysadmin := fixtures.User(t, sh.db, "root", user.RoleSysAdmin)
	listed, _ := sh.buyer(t)
	sh.addVip(t, listed.ID)
	fixtures.FavoriteVip(t, sh.db, sh.org.ID, listed.ID)
	fixtures.FavoriteVip(t, sh.db, manager.ID, listed.ID)
	before := sh.vipState(t)

	for name, ctx := range map[string]context.Context{"manager": managerCtx, "member": memberCtx} {
		for call, f := range sh.vipWrites(ctx, sh.gb.ID, listed.ID) {
			assert.ErrorIs(t, f(), service.ErrPermissionDenied, "%s: %s", name, call)
		}
	}
	for call, f := range sh.vipWrites(context.Background(), sh.gb.ID, listed.ID) {
		assert.ErrorIs(t, f(), service.ErrUnauthorized, call)
	}
	assert.Equal(t, before, sh.vipState(t))
	_, _, err := sh.svc.ListGroupBuyVips(context.Background(), sh.gb.ID, 0, 0)
	assert.ErrorIs(t, err, service.ErrUnauthorized, "nor read without signing in")

	// Managers read the list; members do not.
	users, total, err := sh.svc.ListGroupBuyVips(managerCtx, sh.gb.ID, 0, 0)
	require.NoError(t, err)
	assert.Equal(t, 1, total)
	assert.Equal(t, listed.ID, users[0].ID)
	_, _, err = sh.svc.ListGroupBuyVips(memberCtx, sh.gb.ID, 0, 0)
	assert.ErrorIs(t, err, service.ErrPermissionDenied)

	// The creator, managers and suspended people may be VIPs; a sysadmin acts
	// as the creator (GB-12); adding twice is fine.
	sh.addVip(t, sh.org.ID)
	sh.addVip(t, manager.ID)
	require.NoError(t, sh.db.Exec(`UPDATE users SET suspended_at = now() WHERE id = ?`, member.ID).Error)
	require.NoError(t, sh.svc.AddGroupBuyVip(fixtures.AuthContext(sysadmin), sh.gb.ID, member.ID))
	sh.addVip(t, member.ID)
	_, total, err = sh.svc.ListGroupBuyVips(sh.orgCtx, sh.gb.ID, 1, 0)
	require.NoError(t, err)
	assert.Equal(t, 4, total)

	// A deleted or unknown user, and removing someone who is not listed.
	gone := fixtures.User(t, sh.db, "gone", user.RoleUser)
	require.NoError(t, sh.db.Exec(`UPDATE users SET deleted_at = now(), role = 'user', email = NULL, notify_activity = false, notify_deadline = false WHERE id = ?`, gone.ID).Error)
	assert.ErrorIs(t, sh.svc.AddGroupBuyVip(sh.orgCtx, sh.gb.ID, gone.ID), domainerr.ErrNotFound)
	assert.ErrorIs(t, sh.svc.AddGroupBuyVip(sh.orgCtx, sh.gb.ID, fixtures.ID("nobody")), domainerr.ErrNotFound)
	assert.ErrorIs(t, sh.svc.RemoveGroupBuyVip(sh.orgCtx, sh.gb.ID, gone.ID), domainerr.ErrNotFound)

	// An access token acts as its owner.
	token := auth.NewContext(context.Background(), auth.Identity{UserID: sh.org.ID, Role: sh.org.Role, ViaToken: true})
	require.NoError(t, sh.svc.AddGroupBuyVipsFromFavorites(token, sh.gb.ID, []string{listed.ID}))
	_, _, err = sh.svc.SetGroupBuyVipRate(token, sh.gb.ID, "0.2")
	require.NoError(t, err)
	// Only from one's own list, and nobody is added otherwise.
	stranger := fixtures.User(t, sh.db, "not-listed", user.RoleUser)
	state := sh.vipState(t)
	err = sh.svc.AddGroupBuyVipsFromFavorites(sh.orgCtx, sh.gb.ID, []string{listed.ID, stranger.ID})
	assert.ErrorIs(t, err, domainerr.ErrNotFound)
	assert.ErrorIs(t, sh.svc.AddGroupBuyVipsFromFavorites(sh.orgCtx, sh.gb.ID, nil), service.ErrInvalidArgument)
	assert.Equal(t, state, sh.vipState(t))

	for _, rate := range []string{"0", "-1", "1.1234567", "abc"} {
		_, _, err := sh.svc.SetGroupBuyVipRate(sh.orgCtx, sh.gb.ID, rate)
		assert.ErrorIs(t, err, domainerr.ErrInvalidArgument, rate)
	}

	// Archived: nothing is written, and the list can still be read.
	sh.setStatus(t, "archived")
	for call, f := range sh.vipWrites(sh.orgCtx, sh.gb.ID, listed.ID) {
		assert.ErrorIs(t, f(), service.ErrFailedPrecondition, "archived: %s", call)
	}
	assert.Equal(t, state, sh.vipState(t))
	_, _, err = sh.svc.ListGroupBuyVips(managerCtx, sh.gb.ID, 0, 0)
	assert.NoError(t, err)
}

func TestRule_AZ01_ForeignIdsRejected_Vips(t *testing.T) {
	sh := newShop(t)
	other := newShopIn(t, sh.db, "vip-other")
	target := fixtures.User(t, sh.db, "target", user.RoleUser)
	fixtures.FavoriteVip(t, sh.db, other.org.ID, target.ID)
	sh.addVip(t, target.ID)
	before := sh.vipState(t)

	// The organizer of another group buy.
	for call, f := range sh.vipWrites(other.orgCtx, sh.gb.ID, target.ID) {
		assert.ErrorIs(t, f(), service.ErrPermissionDenied, call)
	}
	_, _, err := sh.svc.ListGroupBuyVips(other.orgCtx, sh.gb.ID, 0, 0)
	assert.ErrorIs(t, err, service.ErrPermissionDenied)
	// A draft they cannot see, and one that does not exist, look the same.
	sh.setStatus(t, "draft")
	for _, id := range []string{sh.gb.ID, fixtures.ID("no-such-gb")} {
		for call, f := range sh.vipWrites(other.orgCtx, id, target.ID) {
			assert.ErrorIs(t, f(), domainerr.ErrNotFound, call)
		}
		_, _, err = sh.svc.ListGroupBuyVips(other.orgCtx, id, 0, 0)
		assert.ErrorIs(t, err, domainerr.ErrNotFound)
	}
	assert.Equal(t, before, sh.vipState(t))
}

func TestRule_VP09_ManagerUpdateKeepsVipRate(t *testing.T) {
	sh := newShop(t)
	sh.vipRate(t, "0.2")
	manager, managerCtx := sh.buyer(t)
	fixtures.GroupBuyManager(t, sh.db, sh.gb.ID, manager.ID)

	v, _, err := sh.svc.UpdateGroupBuy(managerCtx, sh.gb.ID,
		shopSettings(withRate("0.3", groupbuy.RoundingConfig{Method: groupbuy.RoundingMethodRound})))
	require.NoError(t, err)
	require.NotNil(t, v.GroupBuy.VIPExchangeRate)
	assert.Equal(t, "0.2", v.GroupBuy.VIPExchangeRate.String())
	assert.Equal(t, []string{"=12/8", "=12/8"}, vipPrices(t, sh.db, sh.gb.ID, "snack"))

	krw := shopSettings(func(in *service.GroupBuySettingsInput) { in.SourceCurrency = "KRW" })
	for _, ctx := range []context.Context{sh.orgCtx, managerCtx} {
		_, _, err = sh.svc.UpdateGroupBuy(ctx, sh.gb.ID, krw)
		require.ErrorIs(t, err, service.ErrFailedPrecondition)
		assert.Contains(t, err.Error(), "請先清掉 VIP 匯率")
	}
	sh.vipRate(t, "")
	_, _, err = sh.svc.UpdateGroupBuy(managerCtx, sh.gb.ID, krw)
	require.NoError(t, err)
}

func TestRule_VP10_FavoriteVipsNeedManager(t *testing.T) {
	e := newAccEnv(t)
	sh := e.shop
	target := fixtures.User(t, sh.db, "target", user.RoleUser)
	plain := fixtures.User(t, sh.db, "plain", user.RoleUser)
	plainCtx := fixtures.AuthContext(plain)
	fixtures.FavoriteVip(t, sh.db, plain.ID, target.ID)

	// Someone who manages nothing learns no name from an ID.
	_, _, err := e.svcUsers.ListFavoriteVips(plainCtx, 0, 0)
	assert.ErrorIs(t, err, service.ErrPermissionDenied)
	assert.ErrorIs(t, e.svcUsers.AddFavoriteVip(plainCtx, target.ID), service.ErrPermissionDenied)
	assert.ErrorIs(t, e.svcUsers.RemoveFavoriteVip(plainCtx, target.ID), service.ErrPermissionDenied)
	_, _, err = e.svcUsers.ListFavoriteVips(context.Background(), 0, 0)
	assert.ErrorIs(t, err, service.ErrUnauthorized)

	// A manager of one group buy may.
	fixtures.GroupBuyManager(t, sh.db, sh.gb.ID, plain.ID)
	require.NoError(t, e.svcUsers.RemoveFavoriteVip(plainCtx, target.ID))
	require.NoError(t, e.svcUsers.AddFavoriteVip(plainCtx, target.ID))
	require.NoError(t, e.svcUsers.AddFavoriteVip(plainCtx, target.ID), "twice is fine")
	users, total, err := e.svcUsers.ListFavoriteVips(plainCtx, 0, 0)
	require.NoError(t, err)
	assert.Equal(t, 1, total)
	assert.Equal(t, target.ID, users[0].ID)
	_, total, err = e.svcUsers.ListFavoriteVips(sh.orgCtx, 0, 0)
	require.NoError(t, err)
	assert.Zero(t, total, "each their own list")

	assert.ErrorIs(t, e.svcUsers.AddFavoriteVip(sh.orgCtx, sh.org.ID), service.ErrInvalidArgument)
	assert.ErrorIs(t, e.svcUsers.AddFavoriteVip(sh.orgCtx, fixtures.ID("nobody")), domainerr.ErrNotFound)
}

func TestRule_VP10_FavoriteVipsNeedManager_Cap50Concurrent(t *testing.T) {
	pgtest.FailOnDeadlock(t, pgtest.New(t))
	e := newAccEnv(t)
	sh := e.shop
	for i := range 48 {
		fixtures.FavoriteVip(t, sh.db, sh.org.ID, fixtures.User(t, sh.db, fmt.Sprintf("fav-%d", i), user.RoleUser).ID)
	}
	ids := make([]string, 8)
	for i := range ids {
		ids[i] = fixtures.User(t, sh.db, fmt.Sprintf("late-%d", i), user.RoleUser).ID
	}
	added := concurrently(t, len(ids), func(i int) error { return e.svcUsers.AddFavoriteVip(sh.orgCtx, ids[i]) },
		domainerr.ErrFailedPrecondition)
	assert.Equal(t, 2, added)
	assert.Equal(t, 50, e.count(t, `SELECT count(*) FROM favorite_vips WHERE owner_id = ?`, sh.org.ID))
}

// concurrently runs f(0) to f(n-1) at once; every failure must be refused.
// It returns how many succeeded.
func concurrently(t *testing.T, n int, f func(i int) error, refused error) int {
	t.Helper()
	errs := make([]error, n)
	start := make(chan struct{})
	var wg sync.WaitGroup
	for i := range n {
		wg.Add(1)
		go func() {
			defer wg.Done()
			<-start
			errs[i] = f(i)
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
		assert.ErrorIs(t, err, refused)
	}
	return ok
}

func TestRule_VP10_FavoriteVipsNeedManager_VipCap200Concurrent(t *testing.T) {
	pgtest.FailOnDeadlock(t, pgtest.New(t))
	sh := newShop(t)
	require.NoError(t, sh.db.Exec(`INSERT INTO users (id, display_name)
		SELECT gen_random_uuid(), 'bulk-' || i FROM generate_series(1, 198) i`).Error)
	require.NoError(t, sh.db.Exec(`INSERT INTO group_buy_vips (group_buy_id, user_id)
		SELECT ?, id FROM users WHERE display_name LIKE 'bulk-%'`, sh.gb.ID).Error)
	ids := make([]string, 10)
	for i := range ids {
		ids[i] = fixtures.User(t, sh.db, fmt.Sprintf("late-%d", i), user.RoleUser).ID
		fixtures.FavoriteVip(t, sh.db, sh.org.ID, ids[i])
	}
	added := concurrently(t, len(ids), func(i int) error { return sh.svc.AddGroupBuyVip(sh.orgCtx, sh.gb.ID, ids[i]) },
		domainerr.ErrFailedPrecondition)
	assert.Equal(t, 2, added)
	count := func() (n int) {
		require.NoError(t, sh.db.Raw(`SELECT count(*) FROM group_buy_vips WHERE group_buy_id = ?`, sh.gb.ID).Scan(&n).Error)
		return n
	}
	assert.Equal(t, 200, count())

	// Full: someone already listed is still no error, and a batch that does
	// not fit adds nobody.
	var listed []string
	require.NoError(t, sh.db.Raw(`SELECT user_id FROM group_buy_vips WHERE group_buy_id = ? AND user_id IN ?`, sh.gb.ID, ids).Scan(&listed).Error)
	require.NoError(t, sh.svc.AddGroupBuyVip(sh.orgCtx, sh.gb.ID, listed[0]))
	require.NoError(t, sh.svc.AddGroupBuyVipsFromFavorites(sh.orgCtx, sh.gb.ID, listed))
	assert.ErrorIs(t, sh.svc.AddGroupBuyVipsFromFavorites(sh.orgCtx, sh.gb.ID, ids), domainerr.ErrFailedPrecondition)
	assert.Equal(t, 200, count())
	sh.removeVip(t, listed[0])
	rest := slices.DeleteFunc(slices.Clone(ids), func(id string) bool { return slices.Contains(listed, id) })
	assert.ErrorIs(t, sh.svc.AddGroupBuyVipsFromFavorites(sh.orgCtx, sh.gb.ID, rest[:2]), domainerr.ErrFailedPrecondition)
	assert.Equal(t, 199, count())
}

func TestRule_AU15_DeletedVipKeepsAmounts(t *testing.T) {
	e := newAccEnv(t)
	sh := e.shop
	require.NoError(t, sh.db.Exec(`UPDATE group_buys SET pricing_mode = 'whole_order' WHERE id = ?`, sh.gb.ID).Error)
	sh.vipRate(t, "0.2")
	// ordered has an order; listedOnly is a VIP of a group buy without one.
	vip, ctx := sh.buyer(t)
	sh.addVip(t, vip.ID)
	o := sh.save(t, ctx, sh.order(want(sh.s, 4))).Order.ID
	other := newShopIn(t, sh.db, "au15-other")
	other.addVip(t, vip.ID)
	fixtures.FavoriteVip(t, sh.db, sh.org.ID, vip.ID)
	fixtures.FavoriteVip(t, sh.db, vip.ID, sh.org.ID)
	e.settle(t, ctx, o)
	require.Equal(t, int64(80), sh.payable(t, o))

	require.NoError(t, e.accounts.DeleteMe(ctx, vip.DisplayName))

	assert.Equal(t, int64(80), sh.payable(t, o), "the payable of a settled order does not rise")
	assert.Equal(t, 1, e.count(t, `SELECT count(*) FROM group_buy_vips WHERE user_id = ? AND group_buy_id = ?`, vip.ID, sh.gb.ID))
	assert.Equal(t, 1, e.count(t, `SELECT count(*) FROM group_buy_vips WHERE user_id = ?`, vip.ID))
	assert.Zero(t, e.count(t, `SELECT count(*) FROM favorite_vips WHERE user_id = ? OR owner_id = ?`, vip.ID, vip.ID))
}

// Removing the row would raise the whole-order amount of a settled order, and
// a deleted user cannot be added back.
func TestRule_VP07_DeletedVipWithOrderCannotBeRemoved(t *testing.T) {
	for _, mode := range []groupbuy.PricingMode{groupbuy.PricingModePerItem, groupbuy.PricingModeWholeOrder} {
		t.Run(fmt.Sprintf("mode %d", mode), func(t *testing.T) {
			e := newAccEnv(t)
			sh := e.shop
			if mode == groupbuy.PricingModeWholeOrder {
				require.NoError(t, sh.db.Exec(`UPDATE group_buys SET pricing_mode = 'whole_order' WHERE id = ?`, sh.gb.ID).Error)
			}
			sh.vipRate(t, "0.2")
			vip, ctx := sh.buyer(t)
			sh.addVip(t, vip.ID)
			o := sh.save(t, ctx, sh.order(want(sh.s, 4))).Order.ID
			e.settle(t, ctx, o)
			require.Equal(t, int64(80), sh.payable(t, o))
			require.NoError(t, e.accounts.DeleteMe(ctx, vip.DisplayName))

			err := sh.svc.RemoveGroupBuyVip(sh.orgCtx, sh.gb.ID, vip.ID)

			require.ErrorIs(t, err, service.ErrFailedPrecondition)
			assert.ErrorContains(t, err, "這是已刪除的使用者，而且在這個團購有訂單，不能從 VIP 名單移除")
			assert.Equal(t, int64(80), sh.payable(t, o))
			assert.Equal(t, 1, e.count(t, `SELECT count(*) FROM group_buy_vips WHERE user_id = ?`, vip.ID))
		})
	}
}

// Keeping the row (the test above) does not freeze the amount: a deleted VIP
// follows the VIP rate like any other.
func TestRule_VP07_RateChangeReachesADeletedVip(t *testing.T) {
	// deletedVip has a settled order of 4 shirts at the VIP rate 0.2 (80; 100
	// at the normal rate) and has deleted the account.
	deletedVip := func(t *testing.T, mode groupbuy.PricingMode) (*shop, string) {
		t.Helper()
		e := newAccEnv(t)
		sh := e.shop
		if mode == groupbuy.PricingModeWholeOrder {
			require.NoError(t, sh.db.Exec(`UPDATE group_buys SET pricing_mode = 'whole_order' WHERE id = ?`, sh.gb.ID).Error)
		}
		sh.vipRate(t, "0.2")
		vip, ctx := sh.buyer(t)
		sh.addVip(t, vip.ID)
		o := sh.save(t, ctx, sh.order(want(sh.s, 4))).Order.ID
		e.settle(t, ctx, o)
		require.Equal(t, int64(80), sh.payable(t, o))
		require.NoError(t, e.accounts.DeleteMe(ctx, vip.DisplayName))
		return sh, o
	}

	t.Run("whole order", func(t *testing.T) {
		sh, o := deletedVip(t, groupbuy.PricingModeWholeOrder)
		sh.vipRate(t, "0.16")
		assert.Equal(t, int64(64), sh.payable(t, o))
		sh.vipRate(t, "")
		assert.Equal(t, int64(100), sh.payable(t, o))
	})
	t.Run("per item", func(t *testing.T) {
		sh, o := deletedVip(t, groupbuy.PricingModePerItem)
		sh.vipRate(t, "0.16")
		assert.Equal(t, int64(80), sh.payable(t, o), "a line keeps its price until it is re-priced")
		_, err := sh.svc.RepriceOrders(sh.orgCtx, sh.gb.ID, false)
		require.NoError(t, err)
		assert.Equal(t, int64(64), sh.payable(t, o))
	})
}

// A caller told to clear the VIP rate first would raise the VIPs' whole-order
// amounts and then learn that the currency cannot change at all.
func TestRule_VP09_OrderRuleAnswersFirst(t *testing.T) {
	sh := newShop(t)
	sh.vipRate(t, "0.2")
	krw := shopSettings(func(in *service.GroupBuySettingsInput) { in.SourceCurrency = "KRW" })

	_, _, err := sh.svc.UpdateGroupBuy(sh.orgCtx, sh.gb.ID, krw)
	require.ErrorIs(t, err, service.ErrFailedPrecondition)
	assert.ErrorContains(t, err, "請先清掉 VIP 匯率", "without an order")

	_, ctx := sh.buyer(t)
	sh.save(t, ctx, sh.order(want(sh.s, 1)))
	_, _, err = sh.svc.UpdateGroupBuy(sh.orgCtx, sh.gb.ID, krw)
	require.ErrorIs(t, err, service.ErrFailedPrecondition)
	assert.ErrorContains(t, err, "團購已經有人下單，計價方式與來源幣別不能再改", "with an order")
}

// errorsIsNotFound is for a removal that another goroutine already made.
func errorsIsNotFound(err error) bool { return errors.Is(err, domainerr.ErrNotFound) }
