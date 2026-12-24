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

	"github.com/hatsubosi/buygo/api/internal/domain/groupbuy"
	"github.com/hatsubosi/buygo/api/internal/domain/payment"
	"github.com/hatsubosi/buygo/api/internal/domain/user"
	"github.com/hatsubosi/buygo/api/internal/service"
	"github.com/hatsubosi/buygo/api/internal/testutil/pgtest"
)

func percentFee(p string) service.ProxySettingsInput {
	return service.ProxySettingsInput{ProposalsOpen: true, FeeKind: groupbuy.ProxyFeeKindPercent, FeePercent: p}
}

func fixedFee(amount int64) service.ProxySettingsInput {
	return service.ProxySettingsInput{ProposalsOpen: true, FeeKind: groupbuy.ProxyFeeKindFixed, FeeAmount: amount}
}

// feeShop is the shop of the fee examples: JPY at 0.215 rounded up to whole
// dollars, home delivery 60, proposals open with the given fee. It keeps the
// settings it was made with, to send them again changed.
type feeShop struct {
	*shop
	settings service.GroupBuySettingsInput
}

func newFeeShop(t *testing.T, mode groupbuy.PricingMode, fee service.ProxySettingsInput) *feeShop {
	t.Helper()
	fs := &feeShop{}
	fs.shop = newShop(t, withPricing(mode), func(in *service.GroupBuySettingsInput) {
		in.ExchangeRate = "0.215"
		in.Rounding = &groupbuy.RoundingConfig{Method: groupbuy.RoundingMethodCeil}
		in.Proxy = &fee
		in.PickupOptions[1].Fee = 60
		fs.settings = *in
	})
	return fs
}

// resend sends the group buy's settings again with change applied and returns
// the names of the products it repriced.
func (fs *feeShop) resend(t *testing.T, change func(*service.GroupBuySettingsInput)) []string {
	t.Helper()
	change(&fs.settings)
	_, repriced, err := fs.svc.UpdateGroupBuy(fs.orgCtx, fs.gb.ID, fs.settings)
	require.NoError(t, err)
	return productNames(repriced)
}

func (fs *feeShop) rate(t *testing.T, rate string) []string {
	t.Helper()
	return fs.resend(t, func(in *service.GroupBuySettingsInput) { in.ExchangeRate = rate })
}

func (fs *feeShop) fee(t *testing.T, fee service.ProxySettingsInput) []string {
	t.Helper()
	return fs.resend(t, func(in *service.GroupBuySettingsInput) { in.Proxy = &fee })
}

// acceptYen lets the member propose asked × quantity of a thing and the
// organizer accept it as price × accepted.
func (fs *feeShop) acceptYen(t *testing.T, member context.Context, asked string, quantity int, price string, accepted int) (*groupbuy.Proposal, *service.OrderView) {
	t.Helper()
	p := fs.mustPropose(t, member, func(in *service.ProposeInput) {
		in.Proposal.PriceOriginal, in.Proposal.Quantity = asked, quantity
	})
	return fs.accept(t, p, func(in *service.AcceptProposalInput) { in.PriceOriginal, in.Quantity = price, accepted })
}

// getOrder is the order as its organizer reads it.
func (sh *shop) getOrder(t *testing.T, orderID string) *service.OrderView {
	t.Helper()
	v, err := sh.svc.GetOrder(sh.orgCtx, orderID)
	require.NoError(t, err)
	return v
}

func (sh *shop) wantMoney(t *testing.T, orderID string, goods, fee, payable int64, msg string) {
	t.Helper()
	a := sh.getOrder(t, orderID).Amounts
	assert.Equal(t, []int64{goods, fee, payable}, []int64{a.Goods, a.ProxyFee, a.Summary.Payable}, "goods, fee, payable: %s", msg)
}

// feeLines is "quantity@unit price/unit fee status" of every line of the order,
// oldest first; a line without a unit price shows "-".
func (sh *shop) feeLines(t *testing.T, orderID string) []string {
	t.Helper()
	var rows []struct {
		Quantity  int
		UnitPrice *int64
		UnitFee   int64
		Status    string
	}
	require.NoError(t, sh.db.Raw(`SELECT quantity, unit_price, unit_fee, status FROM order_items
		WHERE order_id = ? ORDER BY ordered_at, status, id`, orderID).Scan(&rows).Error)
	var out []string
	for _, r := range rows {
		price := "-"
		if r.UnitPrice != nil {
			price = fmt.Sprint(*r.UnitPrice)
		}
		out = append(out, fmt.Sprintf("%d@%s/%d %s", r.Quantity, price, r.UnitFee, r.Status))
	}
	return out
}

// specFee is the spec's price and fee as stored, the VIP ones after "vip".
func (sh *shop) specFee(t *testing.T, specID string) string {
	t.Helper()
	var r struct {
		PriceFinal       int64
		ProxyFeeFinal    int64
		VIPPriceFinal    *int64 `gorm:"column:vip_price_final"`
		VIPProxyFeeFinal *int64 `gorm:"column:vip_proxy_fee_final"`
	}
	require.NoError(t, sh.db.Raw(`SELECT price_final, proxy_fee_final, vip_price_final, vip_proxy_fee_final FROM product_specs WHERE id = ?`, specID).Scan(&r).Error)
	out := fmt.Sprintf("%d/%d", r.PriceFinal, r.ProxyFeeFinal)
	if r.VIPPriceFinal != nil && r.VIPProxyFeeFinal != nil {
		out += fmt.Sprintf(" vip %d/%d", *r.VIPPriceFinal, *r.VIPProxyFeeFinal)
	} else if r.VIPPriceFinal != nil || r.VIPProxyFeeFinal != nil {
		out += " vip half set"
	}
	return out
}

// splitOneThousand previews a cost of 1,000 split by amount and returns each
// order's share.
func (sh *shop) splitOneThousand(t *testing.T) map[string]int64 {
	t.Helper()
	c, err := sh.svc.AddCost(sh.orgCtx, sh.gb.ID, groupbuy.CostInput{Kind: groupbuy.CostKindOther, Name: "freight-" + uuid.NewString()[:8],
		Amount: "1000", Currency: "TWD", Shared: true, SplitMethod: groupbuy.SplitByAmount})
	require.NoError(t, err)
	preview, err := sh.svc.PreviewCostShare(sh.orgCtx, c.Cost.ID)
	require.NoError(t, err)
	require.NoError(t, sh.svc.DeleteCost(sh.orgCtx, c.Cost.ID))
	out := map[string]int64{}
	for _, s := range preview.Shares {
		out[s.OrderID] = s.Amount
	}
	return out
}

// example1 is the start of the first worked example: a member proposes
// ¥12,800 × 3, the organizer accepts ¥12,650 × 2, and shipping is 60.
type example1 struct {
	*feeShop
	member  *user.User
	ctx     context.Context
	orderID string
	product string
	spec    string
}

func newExample1(t *testing.T, before ...func(fs *feeShop, member *user.User)) *example1 {
	t.Helper()
	fs := newFeeShop(t, groupbuy.PricingModePerItem, percentFee("3"))
	u, ctx := fs.buyer(t)
	for _, b := range before {
		b(fs, u)
	}
	p, v := fs.acceptYen(t, ctx, "12800", 3, "12650", 2)
	setShippingFee(t, fs.db, v.Order.ID, 60)
	return &example1{feeShop: fs, member: u, ctx: ctx, orderID: v.Order.ID, product: p.ProductID, spec: v.Order.Items[0].SpecID}
}

// adjustTo has the organizer set the member's quantity of the proposed spec.
func (e *example1) adjustTo(t *testing.T, quantity int) {
	t.Helper()
	e.clk.Advance(time.Minute)
	_, _, err := e.svc.AdjustOrder(e.orgCtx, service.AdjustOrderInput{GroupBuyID: e.gb.ID, UserID: e.member.ID,
		Items: []service.DesiredQuantity{{SpecID: e.spec, Quantity: quantity}}})
	require.NoError(t, err)
}

// otherOrder is another member's order of listed goods worth 4,560.
func (e *example1) otherOrder(t *testing.T) string {
	t.Helper()
	specs := e.addProduct(t, "21209.30")
	_, ctx := e.buyer(t)
	return e.save(t, ctx, e.order(want(specs[0], 1))).Order.ID
}

func TestRule_PX25_UnitFeePinnedAtAccept(t *testing.T) {
	e := newExample1(t)
	// ¥12,650 × 0.215 = 2,719.75 → 2,720; 3% of it = 81.6 → 82.
	assert.Equal(t, "2720/82", e.specFee(t, e.spec))
	assert.Equal(t, []string{"2@2720/82 unordered"}, e.feeLines(t, e.orderID))
	e.wantMoney(t, e.orderID, 5440, 164, 5664, "accepted")

	// Weights 5,440 : 4,560, the fee left out (PX-30).
	other := e.otherOrder(t)
	assert.Equal(t, map[string]int64{e.orderID: 544, other: 456}, e.splitOneThousand(t))

	// 0.22: the spec moves to 2,783 and 83.49 → 84, the line stays.
	assert.Contains(t, e.rate(t, "0.22"), "限定玩偶")
	assert.Equal(t, "2783/84", e.specFee(t, e.spec))
	assert.Equal(t, []string{"2@2720/82 unordered"}, e.feeLines(t, e.orderID))
	e.wantMoney(t, e.orderID, 5440, 164, 5664, "rate changed")

	e.adjustTo(t, 3)
	assert.Equal(t, []string{"2@2720/82 unordered", "1@2783/84 unordered"}, e.feeLines(t, e.orderID))
	e.wantMoney(t, e.orderID, 8223, 248, 8531, "one more at the current price and fee")

	// Nor does a change of rounding, VIP rate or fee setting touch a line,
	// and saving the proposed product keeps its fee.
	e.resend(t, func(in *service.GroupBuySettingsInput) {
		in.Rounding = &groupbuy.RoundingConfig{Method: groupbuy.RoundingMethodFloor, Digit: 1}
	})
	_, _, err := e.svc.SetGroupBuyVipRate(e.orgCtx, e.gb.ID, "0.21")
	require.NoError(t, err)
	assert.Contains(t, e.fee(t, fixedFee(500)), "限定玩偶")
	assert.Equal(t, "2780/500 vip 2650/500", e.specFee(t, e.spec))
	e.wantMoney(t, e.orderID, 8223, 248, 8531, "settings changed")

	// 5%, floored at the tens like the group buy's prices now: 139 and 132.5.
	e.fee(t, percentFee("5"))
	assert.Equal(t, "2780/130 vip 2650/130", e.specFee(t, e.spec))
	updated, err := e.svc.UpdateProduct(e.orgCtx, e.product, service.ProductInput{Name: "renamed", PriceOriginal: "12650",
		Specs: []service.SpecInput{{ID: e.spec, Name: "紅"}}}, nil)
	require.NoError(t, err)
	assert.Equal(t, int64(130), updated.Specs[0].ProxyFeeFinal)
	assert.Equal(t, "2780/130 vip 2650/130", e.specFee(t, e.spec))
	e.wantMoney(t, e.orderID, 8223, 248, 8531, "product saved")
	// A new price moves the spec's fee with it: 20,000 × 0.22 = 4,400 → 220;
	// VIP 4,200 → 210. The lines stay.
	_, err = e.svc.UpdateProduct(e.orgCtx, e.product, service.ProductInput{Name: "renamed", PriceOriginal: "20000",
		Specs: []service.SpecInput{{ID: e.spec, Name: "紅"}}}, nil)
	require.NoError(t, err)
	assert.Equal(t, "4400/220 vip 4200/210", e.specFee(t, e.spec))
	e.wantMoney(t, e.orderID, 8223, 248, 8531, "product price changed")
}

func TestRule_PX26_RepriceMovesFeeWithPrice(t *testing.T) {
	e := newExample1(t)
	e.rate(t, "0.22")
	e.adjustTo(t, 3)
	// Part of the first line is ordered: both halves carry its fee.
	e.advance(t, groupbuy.OrderItemStatusUnordered, groupbuy.OrderItemStatusOrdered, service.SpecLine{SpecID: e.spec, Quantity: 1})
	assert.Equal(t, []string{"1@2720/82 ordered", "1@2720/82 unordered", "1@2783/84 unordered"}, e.feeLines(t, e.orderID))
	e.wantMoney(t, e.orderID, 8223, 248, 8531, "split")

	preview, err := e.svc.RepriceOrders(e.orgCtx, e.gb.ID, true)
	require.NoError(t, err)
	assert.Equal(t, []int64{8223, 8349, 248, 252}, []int64{preview.OldGoodsTotal, preview.NewGoodsTotal, preview.OldProxyFeeTotal, preview.NewProxyFeeTotal})
	require.Len(t, preview.Rows, 1)
	assert.Equal(t, []int64{8531, 8661, 130}, []int64{preview.Rows[0].OldPayable, preview.Rows[0].NewPayable, preview.Rows[0].PayableChange})
	e.wantMoney(t, e.orderID, 8223, 248, 8531, "a preview writes nothing")

	applied, err := e.svc.RepriceOrders(e.orgCtx, e.gb.ID, false)
	require.NoError(t, err)
	assert.Equal(t, preview.Rows, applied.Rows)
	assert.Equal(t, []int64{8223, 8349, 248, 252}, []int64{applied.OldGoodsTotal, applied.NewGoodsTotal, applied.OldProxyFeeTotal, applied.NewProxyFeeTotal})
	assert.Equal(t, []string{"1@2783/84 ordered", "1@2783/84 unordered", "1@2783/84 unordered"}, e.feeLines(t, e.orderID))
	e.wantMoney(t, e.orderID, 8349, 252, 8661, "re-priced")

	var unordered string
	require.NoError(t, e.db.Raw(`SELECT id FROM order_items WHERE order_id = ? AND status = 'unordered' LIMIT 1`, e.orderID).Scan(&unordered).Error)
	one := 1
	_, err = e.svc.FailOrderItem(e.orgCtx, unordered, &one)
	require.NoError(t, err)
	e.wantMoney(t, e.orderID, 5566, 168, 5794, "one failed")

	// A fee that changes while the price does not is re-priced too.
	e.fee(t, percentFee("5"))
	moved, err := e.svc.RepriceOrders(e.orgCtx, e.gb.ID, false)
	require.NoError(t, err)
	assert.Equal(t, []int64{5566, 5566, 168, 280}, []int64{moved.OldGoodsTotal, moved.NewGoodsTotal, moved.OldProxyFeeTotal, moved.NewProxyFeeTotal})
	e.wantMoney(t, e.orderID, 5566, 280, 5906, "fee only")
}

// A VIP proposer's price and fee are computed from the VIP rate.
func TestRule_PX26_VIPFee(t *testing.T) {
	e := newExample1(t, func(fs *feeShop, u *user.User) {
		_, _, err := fs.svc.SetGroupBuyVipRate(fs.orgCtx, fs.gb.ID, "0.21")
		require.NoError(t, err)
		require.NoError(t, fs.svc.AddGroupBuyVip(fs.orgCtx, fs.gb.ID, u.ID))
	})
	// 12,650 × 0.21 = 2,656.5 → 2,657; 3% = 79.71 → 80.
	assert.Equal(t, "2720/82 vip 2657/80", e.specFee(t, e.spec))
	assert.Equal(t, []string{"2@2657/80 unordered"}, e.feeLines(t, e.orderID))
	e.wantMoney(t, e.orderID, 5314, 160, 5534, "VIP")
	e.adjustTo(t, 3)
	assert.Equal(t, []string{"2@2657/80 unordered", "1@2657/80 unordered"}, e.feeLines(t, e.orderID))
	e.wantMoney(t, e.orderID, 7971, 240, 8271, "VIP, one more")

	_, _, err := e.svc.SetGroupBuyVipRate(e.orgCtx, e.gb.ID, "0.22")
	require.NoError(t, err)
	e.wantMoney(t, e.orderID, 7971, 240, 8271, "VIP rate changed")
	preview, err := e.svc.RepriceOrders(e.orgCtx, e.gb.ID, true)
	require.NoError(t, err)
	assert.Equal(t, []int64{240, 252}, []int64{preview.OldProxyFeeTotal, preview.NewProxyFeeTotal})
	_, err = e.svc.RepriceOrders(e.orgCtx, e.gb.ID, false)
	require.NoError(t, err)
	e.wantMoney(t, e.orderID, 8349, 252, 8661, "VIP re-priced")
}

// example2 is the second worked example, in whole-order pricing: a listed
// thing of ¥3,000 and a proposed one of ¥12,650 × 2, delivered home.
func newExample2(t *testing.T, fee service.ProxySettingsInput) (*feeShop, context.Context, string, string) {
	t.Helper()
	fs := newFeeShop(t, groupbuy.PricingModeWholeOrder, fee)
	_, ctx := fs.buyer(t)
	p, v := fs.acceptYen(t, ctx, "12800", 3, "12650", 2)
	listed := fs.addProduct(t, "3000")
	in := fs.order(want(listed[0], 1))
	in.Pickup = &service.PickupInput{Type: groupbuy.PickupTypeHome, RecipientName: "王小明", RecipientPhone: "0912345678", Address: "台北市中正區一號"}
	saved := fs.save(t, ctx, in)
	require.Equal(t, v.Order.ID, saved.Order.ID)
	require.Equal(t, int64(60), saved.Order.ShippingFee)
	return fs, ctx, saved.Order.ID, p.ProductID
}

func (sh *shop) payInFull(t *testing.T, orderID string, amount int64) {
	t.Helper()
	v, err := sh.svc.AddOrderPayment(sh.orgCtx, orderID, service.PaymentInput{Method: payment.MethodCash, Amount: amount, PaidAt: ptr(sh.clk.Now())})
	require.NoError(t, err)
	require.Equal(t, payment.StatusPaid, v.Amounts.Summary.Status)
}

func (sh *shop) owes(t *testing.T, orderID string, difference int64) {
	t.Helper()
	assert.Equal(t, difference, sh.getOrder(t, orderID).Amounts.Summary.Difference)
}

func TestRule_PX27_WholeOrderFee(t *testing.T) {
	fs, _, orderID, _ := newExample2(t, percentFee("3"))
	// 28,300 × 0.215 = 6,084.5 → 6,085; the proposed 25,300 → 5,439.5 →
	// 5,440; 3% = 163.2 → 164.
	fs.wantMoney(t, orderID, 6085, 164, 6309, "0.215")
	assert.ElementsMatch(t, []string{"2@-/0 unordered", "1@-/0 unordered"}, fs.feeLines(t, orderID), "nothing stored on a line")
	fs.payInFull(t, orderID, 6309)

	// 0.22: 6,226; 5,566; 166.98 → 167.
	fs.rate(t, "0.22")
	fs.wantMoney(t, orderID, 6226, 167, 6453, "0.22")
	fs.owes(t, orderID, 144)
}

func TestRule_PX27_SettingChangeMovesAcceptedFee(t *testing.T) {
	fs, _, orderID, _ := newExample2(t, percentFee("3"))
	fs.payInFull(t, orderID, 6309)
	fs.fee(t, percentFee("5"))
	fs.wantMoney(t, orderID, 6085, 272, 6417, "5%")
	fs.owes(t, orderID, 108)

	fs.fee(t, fixedFee(100))
	fs.wantMoney(t, orderID, 6085, 200, 6345, "100 a piece")
	fs.rate(t, "0.22")
	fs.wantMoney(t, orderID, 6226, 200, 6486, "a fixed fee ignores the rate")

	fs.fee(t, service.ProxySettingsInput{ProposalsOpen: true})
	fs.wantMoney(t, orderID, 6226, 0, 6286, "no fee")
}

// The VIP's fee in whole-order pricing is computed from the VIP rate.
func TestRule_PX27_WholeOrderVIPFee(t *testing.T) {
	fs, ctx, orderID, _ := newExample2(t, percentFee("3"))
	_, _, err := fs.svc.SetGroupBuyVipRate(fs.orgCtx, fs.gb.ID, "0.2")
	require.NoError(t, err)
	v, err := fs.svc.GetMyGroupBuyOrder(ctx, fs.gb.ID)
	require.NoError(t, err)
	fs.wantMoney(t, orderID, 6085, 164, 6309, "not a VIP yet")
	require.NoError(t, fs.svc.AddGroupBuyVip(fs.orgCtx, fs.gb.ID, v.Order.UserID))
	// 28,300 × 0.2 = 5,660; 25,300 × 0.2 = 5,060; 3% = 151.8 → 152.
	fs.wantMoney(t, orderID, 5660, 152, 5872, "VIP")
}

// Whole-order pricing charges no fee per unit, so a proposed spec carries
// none: the figure would not add up to the fee on the order.
func TestRule_PX27_NoPerUnitFeeUnderWholeOrder(t *testing.T) {
	fs, ctx, orderID, productID := newExample2(t, percentFee("3"))
	fees := func() []any {
		t.Helper()
		view, err := fs.svc.GetGroupBuy(fs.orgCtx, fs.gb.ID)
		require.NoError(t, err)
		for _, p := range view.GroupBuy.Products {
			if p.ID == productID {
				sp := p.Specs[0]
				return []any{sp.ProxyFeeFinal, sp.VIPProxyFeeFinal}
			}
		}
		t.Fatal("no proposed product")
		return nil
	}
	none := []any{int64(0), (*int64)(nil)}
	assert.Equal(t, none, fees(), "after accept")
	_, _, err := fs.svc.SetGroupBuyVipRate(fs.orgCtx, fs.gb.ID, "0.2")
	require.NoError(t, err)
	assert.Equal(t, none, fees(), "with a VIP price")
	fs.fee(t, percentFee("5"))
	assert.Equal(t, none, fees(), "with another fee")
	fs.fee(t, percentFee("3"))

	// Per-item pricing, reachable once no line is left (GB-17), has it again.
	v := fs.getOrder(t, orderID)
	var drop []service.DesiredQuantity
	for _, it := range v.Order.Items {
		drop = append(drop, service.DesiredQuantity{SpecID: it.SpecID, Quantity: 0})
	}
	_, cancelled, err := fs.svc.SaveMyOrder(ctx, fs.order(drop...))
	require.NoError(t, err)
	require.True(t, cancelled)
	fs.resend(t, func(in *service.GroupBuySettingsInput) { in.PricingMode = groupbuy.PricingModePerItem })
	vipFee := int64(76)
	assert.Equal(t, []any{int64(82), &vipFee}, fees(), "per item")
}

func TestRule_PX32_ConvertDropsFee(t *testing.T) {
	e := newExample1(t)
	e.payInFull(t, e.orderID, 5664)
	profit := func() []int64 {
		p, err := e.svc.GetProfitSummary(e.orgCtx, e.gb.ID)
		require.NoError(t, err)
		return []int64{p.Summary.GoodsRevenue, p.Summary.ProxyFeeRevenue, p.Summary.Revenue, p.Summary.ShippingCollected}
	}
	assert.Equal(t, []int64{5440, 164, 5604, 60}, profit())

	_, err := e.svc.ConvertProposedProduct(e.orgCtx, e.product)
	require.NoError(t, err)
	assert.Equal(t, "2720/0", e.specFee(t, e.spec))
	assert.Equal(t, []string{"2@2720/0 unordered"}, e.feeLines(t, e.orderID))
	e.wantMoney(t, e.orderID, 5440, 0, 5500, "converted")
	summary := e.getOrder(t, e.orderID).Amounts.Summary
	assert.Equal(t, []any{payment.StatusOverpaid, int64(-164)}, []any{summary.Status, summary.Difference})
	assert.Equal(t, []int64{5440, 0, 5440, 60}, profit())

	// The fee does not come back with a re-pricing or a rate change, and
	// another member orders without one.
	e.fee(t, percentFee("5"))
	assert.Equal(t, "2720/0", e.specFee(t, e.spec))
	_, ctx := e.buyer(t)
	theirs := e.save(t, ctx, e.order(service.DesiredQuantity{SpecID: e.spec, Quantity: 1}))
	assert.Equal(t, []string{"1@2720/0 unordered"}, e.feeLines(t, theirs.Order.ID))
	e.wantMoney(t, theirs.Order.ID, 2720, 0, 2720, "listed now")
}

func TestRule_PX32_ConvertDropsWholeOrderFee(t *testing.T) {
	fs, _, orderID, product := newExample2(t, percentFee("3"))
	fs.wantMoney(t, orderID, 6085, 164, 6309, "before")
	before := rowsJSON(t, fs.db, without+`order_items r`, "{}")
	_, err := fs.svc.ConvertProposedProduct(fs.orgCtx, product)
	require.NoError(t, err)
	fs.wantMoney(t, orderID, 6085, 0, 6145, "converted")
	assert.Equal(t, before, rowsJSON(t, fs.db, without+`order_items r`, "{}"))
}

// noFeeLeft fails if a line or a spec of the product still has a fee.
func (sh *shop) noFeeLeft(t *testing.T, productID string, round int) {
	t.Helper()
	require.Zero(t, sh.scalar(t, `SELECT count(*) FROM order_items WHERE product_id = ? AND unit_fee <> 0`, productID), "round %d: lines", round)
	require.Zero(t, sh.scalar(t, `SELECT count(*) FROM product_specs WHERE product_id = ? AND (proxy_fee_final <> 0 OR vip_proxy_fee_final IS NOT NULL)`, productID), "round %d: specs", round)
}

func TestRule_PX32_ConvertWhileOrdersSave(t *testing.T) {
	pgtest.FailOnDeadlock(t, pgtest.New(t))
	fs := newFeeShop(t, groupbuy.PricingModePerItem, percentFee("3"))
	u, ctx := fs.buyer(t)
	for i := range 50 {
		p, v := fs.acceptYen(t, ctx, "12650", 2, "12650", 2)
		spec := ""
		require.NoError(t, fs.db.Raw(`SELECT id FROM product_specs WHERE product_id = ?`, p.ProductID).Scan(&spec).Error)
		require.NotEmpty(t, v.Order.ID)
		other := func() error {
			_, _, err := fs.svc.AdjustOrder(fs.orgCtx, service.AdjustOrderInput{GroupBuyID: fs.gb.ID, UserID: u.ID,
				Items: []service.DesiredQuantity{{SpecID: spec, Quantity: 3}}})
			return err
		}
		if i%2 == 1 {
			in := fs.order(service.DesiredQuantity{SpecID: spec, Quantity: 1})
			other = func() error { _, _, err := fs.svc.SaveMyOrder(ctx, in); return err }
		}
		convErr, saveErr := both(
			func() error { _, err := fs.svc.ConvertProposedProduct(fs.orgCtx, p.ProductID); return err },
			other)
		require.NoError(t, convErr, "round %d", i)
		require.NoError(t, saveErr, "round %d", i)
		fs.noFeeLeft(t, p.ProductID, i)
	}
}

// A line pinned by a save that holds the spec while the conversion starts is
// zeroed too.
func TestRule_PX32_ConvertZeroesALineWrittenMeanwhile(t *testing.T) {
	pgtest.FailOnDeadlock(t, pgtest.New(t))
	e := newExample1(t)
	err := e.behind(t,
		func(tx *gorm.DB) { exec(t, tx, `SELECT 1 FROM product_specs WHERE id = ? FOR UPDATE`, e.spec) },
		func() error { _, err := e.svc.ConvertProposedProduct(e.orgCtx, e.product); return err },
		func(tx *gorm.DB) {
			exec(t, tx, `INSERT INTO order_items (id, order_id, product_id, spec_id, quantity, unit_price, unit_fee, status, ordered_at)
				VALUES (?, ?, ?, ?, 1, 2720, 82, 'unordered', now())`, uuid.NewString(), e.orderID, e.product, e.spec)
		})
	require.NoError(t, err)
	e.noFeeLeft(t, e.product, 0)
}

// PX-28: one sum wherever an order is shown, the fee in it once, never on a
// failed line and never part of the goods.
func TestRule_PX28_PayableHasFee(t *testing.T) {
	for _, mode := range []groupbuy.PricingMode{groupbuy.PricingModePerItem, groupbuy.PricingModeWholeOrder} {
		t.Run(fmt.Sprintf("mode %d", mode), func(t *testing.T) {
			fs := newFeeShop(t, mode, percentFee("3"))
			u, ctx := fs.buyer(t)
			// Listed: shirt M, 100 yen → 21.5 → 22.
			_, v := fs.acceptYen(t, ctx, "12650", 3, "12650", 3)
			_, _ = fs.acceptYen(t, ctx, "1000", 1, "1000", 1)
			in := fs.order(want(fs.m, 2))
			in.Pickup = &service.PickupInput{Type: groupbuy.PickupTypeSelf}
			fs.save(t, ctx, in)
			orderID := v.Order.ID
			proposed := v.Order.Items[0].SpecID
			// One of the three is ordered (a split), the 1,000-yen thing fails.
			fs.advance(t, groupbuy.OrderItemStatusUnordered, groupbuy.OrderItemStatusOrdered, service.SpecLine{SpecID: proposed, Quantity: 1})
			var failing string
			require.NoError(t, fs.db.Raw(`SELECT i.id FROM order_items i JOIN product_specs s ON s.id = i.spec_id
				WHERE i.order_id = ? AND s.price_original IS NULL AND i.spec_id NOT IN (?, ?)`, orderID, proposed, fs.m.ID).Scan(&failing).Error)
			_, err := fs.svc.FailOrderItem(fs.orgCtx, failing, nil)
			require.NoError(t, err)

			// Per item 3 × 2,720 + 2 × 22 = 8,204 and 3 × 82; whole-order
			// (37,950 + 200) × 0.215 = 8,202.25 → 8,203 and 3% of 8,160 → 245.
			goods, fee := int64(8204), int64(246)
			if mode == groupbuy.PricingModeWholeOrder {
				goods, fee = 8203, 245
			}
			single := fs.getOrder(t, orderID)
			assert.Equal(t, []int64{goods, fee, goods + fee}, []int64{single.Amounts.Goods, single.Amounts.ProxyFee, single.Amounts.Summary.Payable})

			mine, _, err := fs.svc.GetMyOrders(ctx, 20, 0)
			require.NoError(t, err)
			require.Len(t, mine, 1)
			assert.Equal(t, single.Amounts, mine[0].Amounts, "the member's list")
			own, err := fs.svc.GetMyGroupBuyOrder(ctx, fs.gb.ID)
			require.NoError(t, err)
			assert.Equal(t, single.Amounts, own.Amounts)

			list, err := fs.svc.ListGroupBuyOrders(fs.orgCtx, service.ListOrdersInput{GroupBuyID: fs.gb.ID})
			require.NoError(t, err)
			require.Len(t, list.Orders, 1)
			assert.Equal(t, single.Amounts, list.Orders[0].Amounts, "the manager's list")
			assert.Equal(t, single.Amounts.Summary.Payable, list.PaymentTotals.PayableTotal, "payment totals")
			assert.Equal(t, single.Amounts.Summary.Payable, list.PaymentTotals.UnpaidAmount)
			require.NotEmpty(t, u.ID)
		})
	}
}

// PX-29: the 1,000,000,000 cap of one order covers goods and fee.
func TestRule_PX29_BoundCoversFee(t *testing.T) {
	for _, mode := range []groupbuy.PricingMode{groupbuy.PricingModePerItem, groupbuy.PricingModeWholeOrder} {
		t.Run(fmt.Sprintf("mode %d", mode), func(t *testing.T) {
			// One ¥12,650 piece: goods 2,720, fee 999,990,000; 7,280 left.
			fs := newFeeShop(t, mode, fixedFee(999_990_000))
			u, ctx := fs.buyer(t)
			_, v := fs.acceptYen(t, ctx, "12650", 1, "12650", 1)
			proposed := v.Order.Items[0].SpecID
			listed := fs.addProduct(t, "3000") // 645 each
			second := fs.mustPropose(t, ctx)
			before := fs.reviewData(t)

			refused := func(name string, err error) {
				t.Helper()
				require.ErrorIs(t, err, service.ErrInvalidArgument, name)
				assert.ErrorContains(t, err, "1,000,000,000", name)
				assert.Equal(t, before, fs.reviewData(t), name)
			}
			in := fs.order(want(listed[0], 12))
			_, _, err := fs.svc.SaveMyOrder(ctx, in)
			refused("the member's save", err)
			_, _, err = fs.svc.AdjustOrder(fs.orgCtx, service.AdjustOrderInput{GroupBuyID: fs.gb.ID, UserID: u.ID,
				Items: []service.DesiredQuantity{{SpecID: proposed, Quantity: 2}}})
			refused("the manager's adjust", err)
			_, _, err = fs.svc.AcceptProposal(fs.orgCtx, accepting(second))
			refused("accepting", err)

			// 11 × 645 = 7,095 still fits.
			fs.save(t, ctx, fs.order(want(listed[0], 11)))
		})
	}
}

// PX-30: splitting a cost by amount weighs goods only.
func TestRule_PX30_SplitWeightLeavesFeeOut(t *testing.T) {
	for _, mode := range []groupbuy.PricingMode{groupbuy.PricingModePerItem, groupbuy.PricingModeWholeOrder} {
		t.Run(fmt.Sprintf("mode %d", mode), func(t *testing.T) {
			fs := newFeeShop(t, mode, fixedFee(5000))
			_, ctx := fs.buyer(t)
			_, mine := fs.acceptYen(t, ctx, "12650", 2, "12650", 2)
			listed := fs.addProduct(t, "21209.30")
			_, other := fs.buyer(t)
			theirs := fs.save(t, other, fs.order(want(listed[0], 1))).Order.ID
			require.Equal(t, int64(10000), mine.Amounts.ProxyFee)
			// Goods 5,440 (whole-order 25,300 × 0.215 → 5,440) and 4,560.
			assert.Equal(t, map[string]int64{mine.Order.ID: 544, theirs: 456}, fs.splitOneThousand(t))
		})
	}
}

// PX-31: the fees are income.
func TestRule_PX31_ProfitCountsFee(t *testing.T) {
	for _, mode := range []groupbuy.PricingMode{groupbuy.PricingModePerItem, groupbuy.PricingModeWholeOrder} {
		t.Run(fmt.Sprintf("mode %d", mode), func(t *testing.T) {
			fs := newFeeShop(t, mode, percentFee("3"))
			_, ctx := fs.buyer(t)
			fs.acceptYen(t, ctx, "12650", 2, "12650", 2)
			_, ctx2 := fs.buyer(t)
			fs.acceptYen(t, ctx2, "12650", 1, "12650", 1)
			p, err := fs.svc.GetProfitSummary(fs.orgCtx, fs.gb.ID)
			require.NoError(t, err)
			// 5,440 + 2,720 goods; 164 + 82 fees; the goods cost 37,950 × 0.215.
			assert.Equal(t, []int64{8160, 246, 8406, 8159, 247},
				[]int64{p.Summary.GoodsRevenue, p.Summary.ProxyFeeRevenue, p.Summary.Revenue, p.Summary.GoodsCost, p.Summary.Profit})
		})
	}
}

// PX-24: what the fee setting accepts, and what it reads back as.
func TestRule_PX24_FeeSettings(t *testing.T) {
	e := newGBEnv(t)
	read := func(id string) groupbuy.ProxyFee { return e.snapshot(t, id).ProxyFee }
	none := groupbuy.ProxyFee{Kind: groupbuy.ProxyFeeKindNone}

	// PX-01: not sent, nothing is charged.
	plain := e.create(t, nil)
	assert.Equal(t, none.Kind, read(plain).Kind)

	with := func(p service.ProxySettingsInput) func(*service.GroupBuySettingsInput) {
		return func(in *service.GroupBuySettingsInput) { in.Proxy = &p }
	}
	for _, c := range []struct {
		in      service.ProxySettingsInput
		kind    groupbuy.ProxyFeeKind
		amount  int64
		percent string
	}{
		{service.ProxySettingsInput{}, groupbuy.ProxyFeeKindNone, 0, "0"},
		{service.ProxySettingsInput{FeeKind: groupbuy.ProxyFeeKindNone}, groupbuy.ProxyFeeKindNone, 0, "0"},
		{fixedFee(1), groupbuy.ProxyFeeKindFixed, 1, "0"},
		{fixedFee(1_000_000_000), groupbuy.ProxyFeeKindFixed, 1_000_000_000, "0"},
		{percentFee("0.01"), groupbuy.ProxyFeeKindPercent, 0, "0.01"},
		{percentFee("2.5"), groupbuy.ProxyFeeKindPercent, 0, "2.5"},
		{percentFee("100"), groupbuy.ProxyFeeKindPercent, 0, "100"},
	} {
		id := e.create(t, with(c.in))
		got := read(id)
		assert.Equal(t, []any{c.kind, c.amount, c.percent}, []any{got.Kind, got.Amount, got.Percent.String()}, "%+v", c.in)
	}

	id := e.create(t, with(percentFee("3")))
	kind := func(k groupbuy.ProxyFeeKind, amount int64, percent string) service.ProxySettingsInput {
		return service.ProxySettingsInput{FeeKind: k, FeeAmount: amount, FeePercent: percent}
	}
	const off, fixed, percent = groupbuy.ProxyFeeKindNone, groupbuy.ProxyFeeKindFixed, groupbuy.ProxyFeeKindPercent
	for name, bad := range map[string]service.ProxySettingsInput{
		"fixed 0":                 kind(fixed, 0, ""),
		"fixed negative":          kind(fixed, -1, ""),
		"fixed above the limit":   kind(fixed, 1_000_000_001, ""),
		"fixed with a percent":    kind(fixed, 5, "3"),
		"percent empty":           kind(percent, 0, ""),
		"percent 0":               kind(percent, 0, "0"),
		"percent 0.00":            kind(percent, 0, "0.00"),
		"percent three decimals":  kind(percent, 0, "3.005"),
		"percent above 100":       kind(percent, 0, "100.01"),
		"percent negative":        kind(percent, 0, "-1"),
		"percent with a sign":     kind(percent, 0, "3%"),
		"percent with an amount":  kind(percent, 5, "3"),
		"none with an amount":     kind(off, 5, ""),
		"none with a percent":     kind(off, 0, "3"),
		"unspecified with amount": kind(0, 5, ""),
		"no such kind":            kind(3, 0, ""),
		"negative kind":           kind(-1, 0, ""),
	} {
		_, _, err := e.update(id, with(bad))
		require.ErrorIs(t, err, service.ErrInvalidArgument, name)
		_, err = e.svc.CreateGroupBuy(e.orgCtx, withSettings(with(bad)))
		require.ErrorIs(t, err, service.ErrInvalidArgument, name)
	}
	assert.True(t, read(id).Percent.Equal(decimal.NewFromInt(3)))

	// Not sent, an update leaves it.
	_, _, err := e.update(id, nil)
	require.NoError(t, err)
	assert.Equal(t, percent, read(id).Kind)
	_, _, err = e.update(id, with(fixedFee(7)))
	require.NoError(t, err)
	assert.Equal(t, []any{fixed, int64(7), "0"}, []any{read(id).Kind, read(id).Amount, read(id).Percent.String()})
}

// VP-08: the VIP fee is hidden with the VIP price.
func TestRule_PX25_VIPFeeHiddenLikeVIPPrice(t *testing.T) {
	e := newExample1(t)
	_, _, err := e.svc.SetGroupBuyVipRate(e.orgCtx, e.gb.ID, "0.21")
	require.NoError(t, err)
	vip := func(ctx context.Context) (price, fee *int64) {
		v, err := e.svc.GetGroupBuy(ctx, e.gb.ID)
		require.NoError(t, err)
		for _, p := range v.GroupBuy.Products {
			if p.ID == e.product {
				return p.Specs[0].VIPPriceFinal, p.Specs[0].VIPProxyFeeFinal
			}
		}
		t.Fatal("no proposed product")
		return nil, nil
	}
	price, fee := vip(e.ctx)
	assert.Nil(t, price)
	assert.Nil(t, fee)
	price, fee = vip(e.orgCtx)
	assert.Equal(t, []*int64{ptr[int64](2657), ptr[int64](80)}, []*int64{price, fee})
}

// Converting one product touches that product's lines only.
func TestRule_PX32_ConvertLeavesOtherProductsFees(t *testing.T) {
	fs := newFeeShop(t, groupbuy.PricingModePerItem, percentFee("3"))
	_, first := fs.buyer(t)
	_, second := fs.buyer(t)
	converted, _ := fs.acceptYen(t, first, "12650", 2, "12650", 2)
	_, theirs := fs.acceptYen(t, second, "12650", 2, "12650", 2)
	payable := theirs.Amounts.Summary.Payable

	_, err := fs.svc.ConvertProposedProduct(fs.orgCtx, converted.ProductID)
	require.NoError(t, err)
	assert.Equal(t, []string{"2@2720/82 unordered"}, fs.feeLines(t, theirs.Order.ID))
	assert.Equal(t, payable, fs.getOrder(t, theirs.Order.ID).Amounts.Summary.Payable)
}

// The VIP's fee goes with the other one, so a VIP ordering the listed
// product pays none.
func TestRule_PX32_ConvertDropsVIPFee(t *testing.T) {
	e := newExample1(t)
	_, _, err := e.svc.SetGroupBuyVipRate(e.orgCtx, e.gb.ID, "0.2")
	require.NoError(t, err)
	vipSet := `SELECT count(*) FROM product_specs WHERE id = ? AND vip_proxy_fee_final <> 0`
	require.Equal(t, 1, e.scalar(t, vipSet, e.spec))

	_, err = e.svc.ConvertProposedProduct(e.orgCtx, e.product)
	require.NoError(t, err)
	assert.Zero(t, e.scalar(t, vipSet, e.spec))

	vip, ctx := e.buyer(t)
	require.NoError(t, e.svc.AddGroupBuyVip(e.orgCtx, e.gb.ID, vip.ID))
	theirs := e.save(t, ctx, e.order(service.DesiredQuantity{SpecID: e.spec, Quantity: 1}))
	assert.Zero(t, theirs.Amounts.ProxyFee)
}

// A failed line loses its fee too: it is a line of a listed product.
func TestRule_PX32_ConvertZeroesFailedLines(t *testing.T) {
	e := newExample1(t)
	e.setItemStatus(t, e.orderID, e.spec, "failed")
	require.Equal(t, []string{"2@2720/82 failed"}, e.feeLines(t, e.orderID))

	_, err := e.svc.ConvertProposedProduct(e.orgCtx, e.product)
	require.NoError(t, err)
	assert.Equal(t, []string{"2@2720/0 failed"}, e.feeLines(t, e.orderID))
}
