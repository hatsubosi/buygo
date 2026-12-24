package service_test

import (
	"context"
	"sort"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/hatsubosi/buygo/api/internal/domain/domainerr"
	"github.com/hatsubosi/buygo/api/internal/domain/groupbuy"
	"github.com/hatsubosi/buygo/api/internal/domain/money"
	"github.com/hatsubosi/buygo/api/internal/domain/user"
	"github.com/hatsubosi/buygo/api/internal/service"
	"github.com/hatsubosi/buygo/api/internal/testutil/fixtures"
	"github.com/hatsubosi/buygo/api/internal/testutil/pgtest"
)

// costInput is a shared TWD cost split by method.
func costInput(amount string, method groupbuy.SplitMethod) groupbuy.CostInput {
	return groupbuy.CostInput{Kind: groupbuy.CostKindInternationalShipping, Name: "國際運費",
		Amount: amount, Currency: "TWD", Shared: true, SplitMethod: method}
}

func (sh *shop) addCost(t *testing.T, in groupbuy.CostInput) *groupbuy.Cost {
	t.Helper()
	v, err := sh.svc.AddCost(sh.orgCtx, sh.gb.ID, in)
	require.NoError(t, err)
	return v.Cost
}

func (sh *shop) preview(t *testing.T, costID string) *service.CostSharePreview {
	t.Helper()
	p, err := sh.svc.PreviewCostShare(sh.orgCtx, costID)
	require.NoError(t, err)
	return p
}

func (sh *shop) confirmShare(t *testing.T, costID string) *service.CostView {
	t.Helper()
	v, err := sh.svc.ConfirmCostShare(sh.orgCtx, costID)
	require.NoError(t, err)
	return v
}

func (sh *shop) listedCost(t *testing.T, costID string) *service.CostView {
	t.Helper()
	costs, _, err := sh.svc.ListCosts(sh.orgCtx, sh.gb.ID, 50, 0)
	require.NoError(t, err)
	for _, c := range costs {
		if c.Cost.ID == costID {
			return c
		}
	}
	t.Fatalf("cost %s not listed", costID)
	return nil
}

func (sh *shop) payable(t *testing.T, orderID string) int64 {
	t.Helper()
	v, err := sh.svc.GetOrder(sh.orgCtx, orderID)
	require.NoError(t, err)
	return v.Amounts.Summary.Payable
}

func byOrder(shares []*groupbuy.CostShare) map[string]int64 {
	out := map[string]int64{}
	for _, s := range shares {
		out[s.OrderID] = s.Amount
	}
	return out
}

func (sh *shop) countShares(t *testing.T) int64 {
	t.Helper()
	var n int64
	require.NoError(t, sh.db.Raw(`SELECT count(*) FROM cost_shares`).Scan(&n).Error)
	return n
}

// splitOrders are three orders whose goods are 1000, 2000 and 3000, with
// 1, 4 and 2 items, by members named a, b and c.
type splitOrders struct {
	ids   [3]string
	users [3]*user.User
}

func (sh *shop) splitOrders(t *testing.T) splitOrders {
	t.Helper()
	var so splitOrders
	lines := []struct {
		qty   int
		price int64
	}{{1, 1000}, {4, 500}, {2, 1500}}
	for i, l := range lines {
		name := sh.gb.Title + "-" + string(rune('a'+i))
		so.users[i] = fixtures.User(t, sh.db, name, user.RoleUser)
		price := l.price
		so.ids[i] = fixtures.OrderAt(t, sh.db, name+"-order", sh.gb.ID, so.users[i].ID, sh.clk.Now(),
			fixtures.OrderLine{ProductID: sh.snack.ProductID, SpecID: sh.snack.ID, Quantity: l.qty, UnitPrice: &price})
	}
	return so
}

func TestRule_CO01_UnsharedCostDoesNotAffectPayable(t *testing.T) {
	sh := newShop(t)
	so := sh.splitOrders(t)
	before := sh.payable(t, so.ids[0])
	require.Equal(t, int64(1000), before)

	unshared := costInput("1950", groupbuy.SplitByAmount)
	unshared.Shared = false
	c := sh.addCost(t, unshared)
	assert.False(t, c.Shared, "a cost is not shared unless asked")
	sh.addCost(t, costInput("1950", groupbuy.SplitByAmount)) // shared, not confirmed

	assert.Equal(t, before, sh.payable(t, so.ids[0]))
	list, err := sh.svc.ListGroupBuyOrders(sh.orgCtx, service.ListOrdersInput{GroupBuyID: sh.gb.ID})
	require.NoError(t, err)
	for _, v := range list.Orders {
		if v.Order.ID == so.ids[0] {
			assert.Equal(t, before, v.Amounts.Summary.Payable)
		}
	}

	// An unshared cost cannot be confirmed.
	_, err = sh.svc.ConfirmCostShare(sh.orgCtx, c.ID)
	assert.ErrorIs(t, err, domainerr.ErrFailedPrecondition)
	assert.Zero(t, sh.countShares(t))
}

// CO-10: bills come in after a group buy is archived. Its costs are still
// recorded, edited and deleted, and their sharing confirmed and taken back.
func TestRule_CO10_CostsStayOpen_ArchivedGroupBuy(t *testing.T) {
	sh := newShop(t)
	so := sh.splitOrders(t)
	before := sh.payable(t, so.ids[0])
	sh.setStatus(t, "archived")

	c := sh.addCost(t, costInput("1950", groupbuy.SplitByAmount))
	_, err := sh.svc.UpdateCost(sh.orgCtx, c.ID, costInput("3900", groupbuy.SplitPerHead))
	require.NoError(t, err)
	sh.confirmShare(t, c.ID)
	assert.Greater(t, sh.payable(t, so.ids[0]), before, "the confirmed share is part of the payable")
	_, err = sh.svc.UnconfirmCostShare(sh.orgCtx, c.ID)
	require.NoError(t, err)
	assert.Equal(t, before, sh.payable(t, so.ids[0]))
	require.NoError(t, sh.svc.DeleteCost(sh.orgCtx, c.ID))
	costs, _, err := sh.svc.ListCosts(sh.orgCtx, sh.gb.ID, 50, 0)
	require.NoError(t, err)
	assert.Empty(t, costs)
}

func TestRule_CO06_CostCurrencyAndConversion(t *testing.T) {
	sh := newShop(t) // source currency JPY, quoted rate 0.25

	in := costInput("1001", groupbuy.SplitByAmount)
	in.Currency = "USD"
	_, err := sh.svc.AddCost(sh.orgCtx, sh.gb.ID, in)
	assert.ErrorIs(t, err, domainerr.ErrInvalidArgument, "only TWD or the source currency")

	// 1001 x 0.25 = 250.25 -> 250; 1002 x 0.25 = 250.5 -> 251; TWD 10.5 -> 11.
	in.Currency = "JPY"
	low, err := sh.svc.AddCost(sh.orgCtx, sh.gb.ID, in)
	require.NoError(t, err)
	assert.Equal(t, int64(250), low.AmountTWD)
	in.Amount = "1002"
	half, err := sh.svc.AddCost(sh.orgCtx, sh.gb.ID, in)
	require.NoError(t, err)
	assert.Equal(t, int64(251), half.AmountTWD)
	twd, err := sh.svc.AddCost(sh.orgCtx, sh.gb.ID, costInput("10.5", groupbuy.SplitByAmount))
	require.NoError(t, err)
	assert.Equal(t, int64(11), twd.AmountTWD)

	// With an actual rate, that one converts: 1002 x 0.3 = 300.6 -> 301.
	require.NoError(t, sh.db.Exec(`UPDATE group_buys SET actual_exchange_rate = 0.3 WHERE id = ?`, sh.gb.ID).Error)
	assert.Equal(t, int64(301), sh.listedCost(t, half.Cost.ID).AmountTWD)
	assert.Equal(t, int64(11), sh.listedCost(t, twd.Cost.ID).AmountTWD)

	// The amount is a decimal string with up to two decimals, above 0.
	for _, bad := range []string{"", "0", "0.00", "-1", "1,950", "1.234", "1e3", " 5", "+5", ".5", "5.", "１０"} {
		_, err := sh.svc.AddCost(sh.orgCtx, sh.gb.ID, costInput(bad, groupbuy.SplitByAmount))
		assert.ErrorIs(t, err, domainerr.ErrInvalidArgument, "amount %q", bad)
	}
	// Kind and name are required.
	noKind := costInput("1", groupbuy.SplitByAmount)
	noKind.Kind = ""
	_, err = sh.svc.AddCost(sh.orgCtx, sh.gb.ID, noKind)
	assert.ErrorIs(t, err, domainerr.ErrInvalidArgument)
	noName := costInput("1", groupbuy.SplitByAmount)
	noName.Name = "  "
	_, err = sh.svc.AddCost(sh.orgCtx, sh.gb.ID, noName)
	assert.ErrorIs(t, err, domainerr.ErrInvalidArgument)

	// An edit is checked the same way and keeps the cost.
	in.Currency = "USD"
	_, err = sh.svc.UpdateCost(sh.orgCtx, low.Cost.ID, in)
	assert.ErrorIs(t, err, domainerr.ErrInvalidArgument)
	upd, err := sh.svc.UpdateCost(sh.orgCtx, low.Cost.ID, costInput("99.99", groupbuy.SplitPerHead))
	require.NoError(t, err)
	assert.Equal(t, low.Cost.ID, upd.Cost.ID)
	assert.Equal(t, "TWD", upd.Cost.Currency)
	assert.Equal(t, groupbuy.SplitPerHead, upd.Cost.SplitMethod)
	assert.Equal(t, int64(100), upd.AmountTWD)

	// In TWD a cost stays within money.MaxAmount, also when the rate
	// changes later: 1,000,000,000.49 rounds to the limit, .5 goes over;
	// JPY 4,000,000,002 x 0.25 = 1,000,000,000.5 goes over.
	_, err = sh.svc.AddCost(sh.orgCtx, sh.gb.ID, costInput("1000000000.5", groupbuy.SplitByAmount))
	assert.ErrorIs(t, err, domainerr.ErrInvalidArgument)
	top, err := sh.svc.AddCost(sh.orgCtx, sh.gb.ID, costInput("1000000000.49", groupbuy.SplitByAmount))
	require.NoError(t, err)
	assert.Equal(t, money.MaxAmount, top.AmountTWD)
	over := costInput("4000000002", groupbuy.SplitByAmount)
	over.Currency = "JPY"
	_, err = sh.svc.AddCost(sh.orgCtx, sh.gb.ID, over)
	assert.ErrorIs(t, err, domainerr.ErrInvalidArgument)
	over.Amount = "3000000000"
	big, err := sh.svc.AddCost(sh.orgCtx, sh.gb.ID, over) // 3e9 x 0.3 = 9e8
	require.NoError(t, err)
	require.NoError(t, sh.db.Exec(`UPDATE group_buys SET actual_exchange_rate = 0.4 WHERE id = ?`, sh.gb.ID).Error)
	_, err = sh.svc.PreviewCostShare(sh.orgCtx, big.Cost.ID)
	assert.ErrorIs(t, err, domainerr.ErrInvalidArgument, "3e9 x 0.4 is over the limit")
	_, err = sh.svc.ConfirmCostShare(sh.orgCtx, big.Cost.ID)
	assert.ErrorIs(t, err, domainerr.ErrInvalidArgument)

	// No split method given means by amount.
	def := costInput("1", "")
	got, err := sh.svc.AddCost(sh.orgCtx, sh.gb.ID, def)
	require.NoError(t, err)
	assert.Equal(t, groupbuy.SplitByAmount, got.Cost.SplitMethod)
}

// A group buy's settings cannot leave a cost in a currency it no longer
// uses, nor push one over the limit (A-9, CO-06, A-2).
func TestRule_CO06_SettingsKeepCostsConvertible(t *testing.T) {
	sh := newShop(t)
	settings := snackSettings("0.25", groupbuy.RoundingConfig{Method: groupbuy.RoundingMethodRound})
	created, err := sh.svc.CreateGroupBuy(sh.orgCtx, settings)
	require.NoError(t, err)
	gbID := created.GroupBuy.ID
	jpy := costInput("3000000000", groupbuy.SplitByAmount) // x 0.25 = 750,000,000
	jpy.Currency = "JPY"
	c, err := sh.svc.AddCost(sh.orgCtx, gbID, jpy)
	require.NoError(t, err)

	usd := settings
	usd.SourceCurrency = "USD"
	_, _, err = sh.svc.UpdateGroupBuy(sh.orgCtx, gbID, usd)
	assert.ErrorIs(t, err, domainerr.ErrFailedPrecondition, "a JPY cost pins the source currency")
	_, _, err = sh.svc.UpdateGroupBuy(sh.orgCtx, gbID, snackSettings("0.5", groupbuy.RoundingConfig{Method: groupbuy.RoundingMethodRound}))
	assert.ErrorIs(t, err, domainerr.ErrInvalidArgument, "3e9 x 0.5 is over the limit")
	view, err := sh.svc.GetGroupBuy(sh.orgCtx, gbID)
	require.NoError(t, err)
	assert.Equal(t, "JPY", view.GroupBuy.SourceCurrency)
	assert.Equal(t, "0.25", view.GroupBuy.ExchangeRate.String())

	// A TWD cost does not pin it.
	require.NoError(t, sh.svc.DeleteCost(sh.orgCtx, c.Cost.ID))
	_, err = sh.svc.AddCost(sh.orgCtx, gbID, costInput("100", groupbuy.SplitByAmount))
	require.NoError(t, err)
	_, _, err = sh.svc.UpdateGroupBuy(sh.orgCtx, gbID, usd)
	require.NoError(t, err)
}

func TestRule_CO02_PreviewShareWritesNothing(t *testing.T) {
	sh := newShop(t)
	so := sh.splitOrders(t)
	c := sh.addCost(t, costInput("1950", groupbuy.SplitByAmount))

	first := sh.preview(t, c.ID)
	require.Len(t, first.Shares, 3)
	for i, s := range first.Shares {
		assert.Equal(t, so.ids[i], s.OrderID, "by member name, as confirmed shares")
	}
	second := sh.preview(t, c.ID)
	assert.Equal(t, first, second)
	assert.Zero(t, sh.countShares(t))
	listed := sh.listedCost(t, c.ID)
	assert.Nil(t, listed.Cost.ShareConfirmedAt)
	assert.Empty(t, listed.Cost.ConfirmedShares)
	assert.Equal(t, c.UpdatedAt, listed.Cost.UpdatedAt)
}

func TestRule_CO03_SplitMethods(t *testing.T) {
	sh := newShop(t)
	so := sh.splitOrders(t)

	// Orders that take no part: one with only a failed item, one emptied.
	failedUser := fixtures.User(t, sh.db, "shop-failed", user.RoleUser)
	price := int64(700)
	failed := fixtures.OrderAt(t, sh.db, "shop-failed-order", sh.gb.ID, failedUser.ID, sh.clk.Now(),
		fixtures.OrderLine{ProductID: sh.snack.ProductID, SpecID: sh.snack.ID, Quantity: 3, UnitPrice: &price, Status: groupbuy.OrderItemStatusFailed})
	emptyUser := fixtures.User(t, sh.db, "shop-empty", user.RoleUser)
	empty := fixtures.OrderAt(t, sh.db, "shop-empty-order", sh.gb.ID, emptyUser.ID, sh.clk.Now())

	cases := []struct {
		method groupbuy.SplitMethod
		want   [3]int64
	}{
		// 1950 x 1000/6000 = 325, x 2000/6000 = 650, x 3000/6000 = 975.
		{groupbuy.SplitByAmount, [3]int64{325, 650, 975}},
		// 1950 / 3 = 650 each.
		{groupbuy.SplitPerHead, [3]int64{650, 650, 650}},
		// Quantities 1, 4, 2 (W = 7): 278.57 -> 279, 1114.29 -> 1114, 557.14 -> 557.
		{groupbuy.SplitByQuantity, [3]int64{279, 1114, 557}},
	}
	for _, tc := range cases {
		c := sh.addCost(t, costInput("1950", tc.method))
		p := sh.preview(t, c.ID)
		assert.Equal(t, int64(1950), p.AmountTWD, "%s", tc.method)
		got := byOrder(p.Shares)
		assert.Equal(t, map[string]int64{so.ids[0]: tc.want[0], so.ids[1]: tc.want[1], so.ids[2]: tc.want[2]}, got, "%s", tc.method)
		assert.NotContains(t, got, failed)
		assert.NotContains(t, got, empty)
		assert.Equal(t, tc.want[0]+tc.want[1]+tc.want[2], p.SharesTotal, "%s", tc.method)
	}

	// Each share is rounded on its own, half up, so the sum may miss T:
	// 100 per head over 3 is 33.33 -> 33 each, 99 in all.
	c := sh.addCost(t, costInput("100", groupbuy.SplitPerHead))
	p := sh.preview(t, c.ID)
	assert.Equal(t, int64(100), p.AmountTWD)
	assert.Equal(t, int64(99), p.SharesTotal)
	// 1 per head over 3 is 0.33 -> 0 each; 2 is 0.67 -> 1 each.
	c = sh.addCost(t, costInput("2", groupbuy.SplitPerHead))
	assert.Equal(t, int64(3), sh.preview(t, c.ID).SharesTotal)
}

func TestRule_CO03_NobodyToShareWith(t *testing.T) {
	sh := newShop(t)
	c := sh.addCost(t, costInput("1950", groupbuy.SplitByAmount))

	p := sh.preview(t, c.ID)
	assert.Empty(t, p.Shares, "W == 0: nobody takes part")
	assert.Zero(t, p.SharesTotal)
	_, err := sh.svc.ConfirmCostShare(sh.orgCtx, c.ID)
	assert.ErrorIs(t, err, domainerr.ErrFailedPrecondition)
	assert.Nil(t, sh.listedCost(t, c.ID).Cost.ShareConfirmedAt)

	// By amount with only zero-priced goods: W == 0 as well.
	u := fixtures.User(t, sh.db, "shop-free", user.RoleUser)
	zero := int64(0)
	fixtures.OrderAt(t, sh.db, "shop-free-order", sh.gb.ID, u.ID, sh.clk.Now(),
		fixtures.OrderLine{ProductID: sh.snack.ProductID, SpecID: sh.snack.ID, Quantity: 1, UnitPrice: &zero})
	assert.Empty(t, sh.preview(t, c.ID).Shares)
	_, err = sh.svc.ConfirmCostShare(sh.orgCtx, c.ID)
	assert.ErrorIs(t, err, domainerr.ErrFailedPrecondition)
}

func TestRule_CO04_ConfirmedSharesAreFrozen(t *testing.T) {
	sh := newShop(t)
	so := sh.splitOrders(t)
	c := sh.addCost(t, costInput("1950", groupbuy.SplitByAmount))

	sh.clk.Advance(time.Minute)
	v := sh.confirmShare(t, c.ID)
	require.NotNil(t, v.Cost.ShareConfirmedAt)
	assert.Equal(t, sh.clk.Now(), v.Cost.ShareConfirmedAt.UTC())
	frozen := []int64{325, 650, 975}
	require.Len(t, v.Cost.ConfirmedShares, 3)
	for i, s := range v.Cost.ConfirmedShares {
		// By member name: a, b, c.
		assert.Equal(t, so.ids[i], s.OrderID)
		assert.Equal(t, so.users[i].ID, s.User.ID)
		assert.Equal(t, so.users[i].DisplayName, s.User.DisplayName)
		assert.Equal(t, frozen[i], s.Amount)
	}
	assert.Equal(t, so.ids[0], v.Cost.ConfirmedShares[0].OrderID)

	// The shares join each payable, in both amount paths.
	assert.Equal(t, int64(1000+325), sh.payable(t, so.ids[0]))
	assert.Equal(t, int64(3000+975), sh.payable(t, so.ids[2]))
	list, err := sh.svc.ListGroupBuyOrders(sh.orgCtx, service.ListOrdersInput{GroupBuyID: sh.gb.ID})
	require.NoError(t, err)
	for _, ov := range list.Orders {
		single := sh.payable(t, ov.Order.ID)
		assert.Equal(t, single, ov.Amounts.Summary.Payable, "list and single agree for %s", ov.Order.ID)
	}

	// The order changes, a new order comes: the frozen shares stay.
	require.NoError(t, sh.db.Exec(`UPDATE order_items SET unit_price = 5000 WHERE order_id = ?`, so.ids[0]).Error)
	newcomer := fixtures.User(t, sh.db, "shop-d", user.RoleUser)
	price := int64(6000)
	late := fixtures.OrderAt(t, sh.db, "shop-d-order", sh.gb.ID, newcomer.ID, sh.clk.Now(),
		fixtures.OrderLine{ProductID: sh.snack.ProductID, SpecID: sh.snack.ID, Quantity: 1, UnitPrice: &price})

	listed := sh.listedCost(t, c.ID)
	assert.Equal(t, frozen, []int64{listed.Cost.ConfirmedShares[0].Amount, listed.Cost.ConfirmedShares[1].Amount, listed.Cost.ConfirmedShares[2].Amount})
	assert.Len(t, listed.Cost.ConfirmedShares, 3)
	assert.Equal(t, groupbuy.SharesTotal(listed.Cost.ConfirmedShares), int64(325+650+975))
	assert.Equal(t, int64(0), sh.payable(t, late)-6000, "the newcomer has no share")

	// Listed by member name, whatever the order IDs: name the members so
	// that names sort against order IDs.
	ids := append([]string(nil), so.ids[:]...)
	sort.Strings(ids)
	owner := map[string]*user.User{so.ids[0]: so.users[0], so.ids[1]: so.users[1], so.ids[2]: so.users[2]}
	for i, id := range ids {
		require.NoError(t, sh.db.Exec(`UPDATE users SET display_name = ? WHERE id = ?`, string(rune('Z'-i)), owner[id].ID).Error)
	}
	listed = sh.listedCost(t, c.ID)
	for i, s := range listed.Cost.ConfirmedShares {
		assert.Equal(t, ids[len(ids)-1-i], s.OrderID, "share %d by name, not by order ID", i)
	}

	// The preview is computed now: 1950 over 5000, 2000, 3000, 6000.
	p := byOrder(sh.preview(t, c.ID).Shares)
	assert.Equal(t, map[string]int64{so.ids[0]: 609, so.ids[1]: 244, so.ids[2]: 366, late: 731}, p)
}

func TestRule_CO03_OverseasHandoverStillShares(t *testing.T) {
	sh := newShop(t)
	so := sh.splitOrders(t)
	// The first order's goods were handed over overseas (IT-16).
	require.NoError(t, sh.db.Exec(`UPDATE order_items SET status = 'delivered' WHERE order_id = ?`, so.ids[0]).Error)

	c := sh.addCost(t, costInput("1950", groupbuy.SplitPerHead))
	v := sh.confirmShare(t, c.ID)
	assert.Equal(t, map[string]int64{so.ids[0]: 650, so.ids[1]: 650, so.ids[2]: 650}, byOrder(v.Cost.ConfirmedShares))
}

func TestRule_CO05_ConfirmedCostLockedUntilUnconfirmed(t *testing.T) {
	sh := newShop(t)
	so := sh.splitOrders(t)
	c := sh.addCost(t, costInput("1950", groupbuy.SplitByAmount))
	sh.confirmShare(t, c.ID)

	_, err := sh.svc.UpdateCost(sh.orgCtx, c.ID, costInput("100", groupbuy.SplitByAmount))
	assert.ErrorIs(t, err, domainerr.ErrFailedPrecondition)
	// Changing only the split method is refused too, and nothing changes.
	_, err = sh.svc.UpdateCost(sh.orgCtx, c.ID, costInput("1950", groupbuy.SplitPerHead))
	assert.ErrorIs(t, err, domainerr.ErrFailedPrecondition, "split method of a confirmed cost")
	assert.Equal(t, groupbuy.SplitByAmount, sh.listedCost(t, c.ID).Cost.SplitMethod)
	assert.ErrorIs(t, sh.svc.DeleteCost(sh.orgCtx, c.ID), domainerr.ErrFailedPrecondition)
	_, err = sh.svc.ConfirmCostShare(sh.orgCtx, c.ID)
	assert.ErrorIs(t, err, domainerr.ErrFailedPrecondition, "confirmed twice")
	assert.Equal(t, int64(1000+325), sh.payable(t, so.ids[0]))

	// Unconfirming drops the shares and each payable loses its share.
	u, err := sh.svc.UnconfirmCostShare(sh.orgCtx, c.ID)
	require.NoError(t, err)
	assert.Nil(t, u.Cost.ShareConfirmedAt)
	assert.Empty(t, u.Cost.ConfirmedShares)
	assert.Zero(t, sh.countShares(t))
	assert.Equal(t, int64(1000), sh.payable(t, so.ids[0]))
	_, err = sh.svc.UnconfirmCostShare(sh.orgCtx, c.ID)
	assert.ErrorIs(t, err, domainerr.ErrFailedPrecondition, "not confirmed")

	// Then it can change, be confirmed again, and be deleted once unconfirmed.
	_, err = sh.svc.UpdateCost(sh.orgCtx, c.ID, costInput("300", groupbuy.SplitPerHead))
	require.NoError(t, err)
	v := sh.confirmShare(t, c.ID)
	assert.Equal(t, int64(300), groupbuy.SharesTotal(v.Cost.ConfirmedShares))
	_, err = sh.svc.UnconfirmCostShare(sh.orgCtx, c.ID)
	require.NoError(t, err)
	require.NoError(t, sh.svc.DeleteCost(sh.orgCtx, c.ID))
	costs, _, err := sh.svc.ListCosts(sh.orgCtx, sh.gb.ID, 50, 0)
	require.NoError(t, err)
	assert.Empty(t, costs)
}

func TestRule_OR12_CancelBlockedByConfirmedShare(t *testing.T) {
	sh := newShop(t)
	so := sh.splitOrders(t)
	ctx := fixtures.AuthContext(so.users[0])
	c := sh.addCost(t, costInput("1950", groupbuy.SplitByAmount))
	sh.confirmShare(t, c.ID)

	v, err := sh.svc.GetMyGroupBuyOrder(ctx, sh.gb.ID)
	require.NoError(t, err)
	assert.False(t, v.CanCancel)
	err = sh.svc.CancelOrder(ctx, so.ids[0])
	assert.ErrorIs(t, err, domainerr.ErrFailedPrecondition)
	assert.Equal(t, domainerr.ReasonHasConfirmedShare, reasonOf(err))
	// Emptying the order is a cancellation and is blocked the same way.
	fixtures.OrderPickup(t, sh.db, so.ids[0], groupbuy.PickupTypeSelf)
	_, _, err = sh.svc.SaveMyOrder(ctx, sh.change(want(sh.snack, 0)))
	assert.ErrorIs(t, err, domainerr.ErrFailedPrecondition)
	assert.Equal(t, domainerr.ReasonHasConfirmedShare, reasonOf(err))

	_, err = sh.svc.UnconfirmCostShare(sh.orgCtx, c.ID)
	require.NoError(t, err)
	v, err = sh.svc.GetMyGroupBuyOrder(ctx, sh.gb.ID)
	require.NoError(t, err)
	assert.True(t, v.CanCancel)

	// A share that rounded to 0 owes nothing and does not block: 1 per
	// head over 3 is 0.33 -> 0 each.
	tiny := sh.addCost(t, costInput("1", groupbuy.SplitPerHead))
	conf := sh.confirmShare(t, tiny.ID)
	assert.Equal(t, int64(0), groupbuy.SharesTotal(conf.Cost.ConfirmedShares))
	v, err = sh.svc.GetMyGroupBuyOrder(ctx, sh.gb.ID)
	require.NoError(t, err)
	assert.True(t, v.CanCancel)
	require.NoError(t, sh.svc.CancelOrder(ctx, so.ids[0]))
}

func TestRule_CO09_CostsVisibleToManagersOnly(t *testing.T) {
	sh := newShop(t)
	so := sh.splitOrders(t)
	c := sh.addCost(t, costInput("1950", groupbuy.SplitByAmount))
	sh.confirmShare(t, c.ID)
	member := fixtures.AuthContext(so.users[0])

	_, _, err := sh.svc.ListCosts(member, sh.gb.ID, 50, 0)
	assert.ErrorIs(t, err, domainerr.ErrPermissionDenied)
	_, err = sh.svc.AddCost(member, sh.gb.ID, costInput("1", groupbuy.SplitByAmount))
	assert.ErrorIs(t, err, domainerr.ErrPermissionDenied)

	// The member sees only their own share, on their order.
	v, err := sh.svc.GetMyGroupBuyOrder(member, sh.gb.ID)
	require.NoError(t, err)
	require.Len(t, v.Order.CostShares, 1)
	assert.Equal(t, groupbuy.OrderCostShare{CostID: c.ID, CostName: "國際運費", Amount: 325}, *v.Order.CostShares[0])

	// A sysadmin who does not manage the group buy reads costs, confirmed
	// shares and the profit summary.
	admin := fixtures.AuthContext(fixtures.User(t, sh.db, "shop-sysadmin", user.RoleSysAdmin))
	adminCosts, _, err := sh.svc.ListCosts(admin, sh.gb.ID, 50, 0)
	require.NoError(t, err)
	require.Len(t, adminCosts, 1)
	assert.Equal(t, c.ID, adminCosts[0].Cost.ID)
	assert.Equal(t, int64(1950), groupbuy.SharesTotal(adminCosts[0].Cost.ConfirmedShares), "confirmed shares")
	_, err = sh.svc.GetProfitSummary(admin, sh.gb.ID)
	assert.NoError(t, err, "profit summary")

	// A manager the creator added manages costs too.
	mgr := fixtures.User(t, sh.db, "shop-manager", user.RoleUser)
	require.NoError(t, sh.db.Exec(`INSERT INTO group_buy_managers (group_buy_id, user_id) VALUES (?, ?)`, sh.gb.ID, mgr.ID).Error)
	costs, _, err := sh.svc.ListCosts(fixtures.AuthContext(mgr), sh.gb.ID, 50, 0)
	require.NoError(t, err)
	assert.Len(t, costs, 1)
}

func TestRule_AZ01_ForeignIdsRejected_Costs(t *testing.T) {
	db := newShop(t).db
	sh := newShopIn(t, db, "az-shop")
	c := sh.addCost(t, costInput("100", groupbuy.SplitPerHead))
	// An order, so that a confirmation that got through would write shares.
	sh.buyerOrder(t, want(sh.s, 1))

	// Another organizer's group buy: a draft is invisible (NotFound), an
	// active one is visible but not theirs (PermissionDenied).
	other := newShopIn(t, db, "az-other")
	otherCost := other.addCost(t, costInput("100", groupbuy.SplitPerHead))
	// A member who can see the open group buy but does not manage it.
	_, member := sh.buyer(t)
	before, otherBefore := sh.costState(t), other.costState(t)

	calls := map[string]func(ctx context.Context, id string) error{
		"UpdateCost": func(ctx context.Context, id string) error {
			_, err := sh.svc.UpdateCost(ctx, id, costInput("1", groupbuy.SplitPerHead))
			return err
		},
		"DeleteCost": func(ctx context.Context, id string) error { return sh.svc.DeleteCost(ctx, id) },
		"PreviewCostShare": func(ctx context.Context, id string) error {
			_, err := sh.svc.PreviewCostShare(ctx, id)
			return err
		},
		"ConfirmCostShare": func(ctx context.Context, id string) error {
			_, err := sh.svc.ConfirmCostShare(ctx, id)
			return err
		},
		"UnconfirmCostShare": func(ctx context.Context, id string) error {
			_, err := sh.svc.UnconfirmCostShare(ctx, id)
			return err
		},
	}
	for name, call := range calls {
		assert.ErrorIs(t, call(sh.orgCtx, fixtures.ID("no-such-cost")), domainerr.ErrNotFound, name)
		assert.ErrorIs(t, call(member, c.ID), domainerr.ErrPermissionDenied, "%s: a member", name)
		assert.ErrorIs(t, call(context.Background(), c.ID), domainerr.ErrUnauthorized, "%s: logged out", name)
	}
	for _, phase := range []struct {
		status string
		want   error
	}{
		{"draft", domainerr.ErrNotFound},
		{"open", domainerr.ErrPermissionDenied},
	} {
		other.setStatus(t, phase.status)
		for name, call := range calls {
			assert.ErrorIs(t, call(sh.orgCtx, otherCost.ID), phase.want, "%s: another organizer's group buy while %s", name, phase.status)
		}
		_, _, err := sh.svc.ListCosts(sh.orgCtx, other.gb.ID, 50, 0)
		assert.ErrorIs(t, err, phase.want, "ListCosts while %s", phase.status)
		_, err = sh.svc.AddCost(sh.orgCtx, other.gb.ID, costInput("1", groupbuy.SplitPerHead))
		assert.ErrorIs(t, err, phase.want, "AddCost while %s", phase.status)
		assert.Len(t, other.costRows(t), 1, "nothing written to the other group buy while %s", phase.status)
		assert.Equal(t, otherBefore, other.costState(t), "the other group buy's costs and shares are unchanged while %s", phase.status)
	}
	assert.Equal(t, before, sh.costState(t), "refused callers changed nothing")
}

// costState is every cost of the group buy with its amount, sharing,
// confirmation and number of shares, to compare before and after.
func (sh *shop) costState(t *testing.T) string {
	t.Helper()
	var s string
	require.NoError(t, sh.db.Raw(`
		SELECT coalesce(string_agg(
			c.id::text || '|' || c.amount::text || '|' || c.shared::text || '|' || c.split_method || '|' ||
			(c.share_confirmed_at IS NOT NULL)::text || '|' ||
			(SELECT count(*) FROM cost_shares s WHERE s.cost_id = c.id)::text,
			',' ORDER BY c.id), '')
		FROM group_buy_costs c WHERE c.group_buy_id = ?`, sh.gb.ID).Scan(&s).Error)
	return s
}

func (sh *shop) costRows(t *testing.T) []string {
	t.Helper()
	var ids []string
	require.NoError(t, sh.db.Raw(`SELECT id FROM group_buy_costs WHERE group_buy_id = ?`, sh.gb.ID).Scan(&ids).Error)
	return ids
}

// A cancellation and a confirmation of a share never both succeed: the
// confirmation locks every order of the group buy, the cancellation its
// own, and each checks under the lock (A-3c, A-9).
func TestCostShare_ConfirmAndCancelAreExclusive(t *testing.T) {
	pgtest.FailOnDeadlock(t, pgtest.New(t))
	sh := newShop(t)
	cancelledFirst := 0
	// Odd rounds hold the cancellation back, even ones the confirmation,
	// by growing amounts, so that either can win.
	for round := range 8 {
		so := sh.splitOrders(t)
		c := sh.addCost(t, costInput("1950", groupbuy.SplitPerHead))
		var wg sync.WaitGroup
		start := make(chan struct{})
		var cancelErr, confirmErr error
		wg.Add(2)
		go func() {
			defer wg.Done()
			<-start
			if round%2 == 1 {
				time.Sleep(time.Duration(round) * 2 * time.Millisecond)
			}
			cancelErr = sh.svc.CancelOrder(fixtures.AuthContext(so.users[0]), so.ids[0])
		}()
		go func() {
			defer wg.Done()
			<-start
			if round%2 == 0 {
				time.Sleep(time.Duration(round) * 2 * time.Millisecond)
			}
			_, confirmErr = sh.svc.ConfirmCostShare(sh.orgCtx, c.ID)
		}()
		close(start)
		wg.Wait()
		require.NoError(t, confirmErr, "round %d", round)

		var shares int64
		require.NoError(t, sh.db.Raw(`SELECT count(*) FROM cost_shares WHERE cost_id = ? AND order_id = ?`, c.ID, so.ids[0]).Scan(&shares).Error)
		var orders int64
		require.NoError(t, sh.db.Raw(`SELECT count(*) FROM orders WHERE id = ?`, so.ids[0]).Scan(&orders).Error)
		if cancelErr == nil {
			cancelledFirst++
			assert.Zero(t, orders, "round %d: cancelled", round)
			assert.Zero(t, shares, "round %d: a cancelled order has no share", round)
		} else {
			assert.Equal(t, domainerr.ReasonHasConfirmedShare, reasonOf(cancelErr), "round %d", round)
			assert.Equal(t, int64(1), orders, "round %d", round)
			assert.Equal(t, int64(1), shares, "round %d", round)
		}
		// Clear the way for the next round's orders.
		_, err := sh.svc.UnconfirmCostShare(sh.orgCtx, c.ID)
		require.NoError(t, err)
		require.NoError(t, sh.db.Exec(`DELETE FROM orders WHERE group_buy_id = ?`, sh.gb.ID).Error)
		sh.gb.Title = sh.gb.Title + "x" // fresh member names
	}
	t.Logf("cancel vs confirm: %d cancelled first, %d confirmed first", cancelledFirst, 8-cancelledFirst)
}

// Two confirmations of one cost at once: the cost row lock queues them,
// and the second sees it confirmed (A-9).
func TestCostShare_ConcurrentConfirmsConfirmOnce(t *testing.T) {
	pgtest.FailOnDeadlock(t, pgtest.New(t))
	sh := newShop(t)
	sh.splitOrders(t)
	for round := range 5 {
		c := sh.addCost(t, costInput("1950", groupbuy.SplitPerHead))
		errs := make([]error, 2)
		var wg sync.WaitGroup
		start := make(chan struct{})
		for i := range errs {
			wg.Add(1)
			go func() {
				defer wg.Done()
				<-start
				_, errs[i] = sh.svc.ConfirmCostShare(sh.orgCtx, c.ID)
			}()
		}
		close(start)
		wg.Wait()
		ok := 0
		for _, err := range errs {
			if err == nil {
				ok++
			} else {
				assert.ErrorIs(t, err, domainerr.ErrFailedPrecondition, "round %d", round)
			}
		}
		assert.Equal(t, 1, ok, "round %d", round)
		assert.Equal(t, int64(1950), groupbuy.SharesTotal(sh.listedCost(t, c.ID).Cost.ConfirmedShares), "round %d", round)
	}
}
