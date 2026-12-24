package service_test

import (
	"context"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/hatsubosi/buygo/api/internal/domain/groupbuy"
	"github.com/hatsubosi/buygo/api/internal/service"
)

// figures is the design's box: 12 figures of ¥1,000, one of each, ¥12,000 a
// box, at rate 0.22 NT$220 each. 小美 claims two (NT$440), another member
// seven, and three are left.
type figures struct {
	*shop
	p              *groupbuy.Product
	s              []*groupbuy.ProductSpec // the twelve, in order
	owner, other   string                  // user IDs
	ownerC, otherC context.Context
	id             string // the bundle
}

const (
	figureRate  = "0.22"
	figurePrice = "1000"
)

func figureBox() service.ProductInput {
	in := service.ProductInput{Name: "公仔", PriceOriginal: "12000",
		Bundle: &service.BundleInput{Opening: groupbuy.BundleOpeningMembers, MaxBundles: 100}}
	for _, name := range []string{"A", "B", "C", "D", "E", "F", "G", "H", "I", "J", "K", "L"} {
		in.Specs = append(in.Specs, service.SpecInput{Name: name, PriceOriginal: figurePrice, BundleQuantity: intp(1)})
	}
	return in
}

// newFigures sets up the box; before runs before anybody claims.
func newFigures(t *testing.T, before func(*figures), opts ...shopOption) *figures {
	t.Helper()
	opts = append([]shopOption{func(in *service.GroupBuySettingsInput) { in.ExchangeRate = figureRate }}, opts...)
	return figuresIn(t, newShop(t, opts...), figureBox(), before)
}

func figuresIn(t *testing.T, sh *shop, box service.ProductInput, before func(*figures)) *figures {
	t.Helper()
	p, err := sh.svc.AddProduct(sh.orgCtx, sh.gb.ID, box)
	require.NoError(t, err)
	f := &figures{shop: sh, p: p, s: p.Specs}
	mei, meiC := sh.buyer(t)
	aze, azeC := sh.buyer(t)
	f.owner, f.ownerC, f.other, f.otherC = mei.ID, meiC, aze.ID, azeC
	if before != nil {
		before(f)
	}
	f.id = f.open(t)
	return f
}

// open has 小美 open a box with A and B, and the other member claim C to I.
func (f *figures) open(t *testing.T) string {
	t.Helper()
	id := uuid.NewString()
	in := f.order()
	in.OpenBundles = []service.NewBundle{{ID: id, ProductID: f.p.ID,
		Pieces: []service.DesiredQuantity{want(f.s[0], 1), want(f.s[1], 1)}}}
	f.save(t, f.ownerC, in)
	var claims []service.DesiredQuantity
	for _, spec := range f.s[2:9] {
		claims = append(claims, claim(id, spec, 1))
	}
	f.save(t, f.otherC, f.order(claims...))
	return id
}

// passDeadline sets the deadline an hour ahead and moves the clock to it,
// and returns it.
func (sh *shop) passDeadline(t *testing.T) time.Time {
	t.Helper()
	at := sh.setDeadline(t, time.Hour)
	sh.clk.Set(at)
	return at
}

func (sh *shop) setDeadline(t *testing.T, ahead time.Duration) time.Time {
	t.Helper()
	at := sh.clk.Now().Add(ahead)
	require.NoError(t, sh.db.Exec(`UPDATE group_buys SET deadline = ? WHERE id = ?`, at, sh.gb.ID).Error)
	return at
}

// job runs the one-minute job once and returns how many bundles it settled.
func (sh *shop) job(t *testing.T) int {
	t.Helper()
	n, err := sh.svc.SettleDue(context.Background())
	require.NoError(t, err)
	return n
}

// fallen is every fallen line of the bundle as "spec price×quantity".
func (sh *shop) fallen(t *testing.T, bundle string) []string {
	t.Helper()
	out := []string{}
	require.NoError(t, sh.db.Raw(`SELECT concat(s.name, ' ', COALESCE(oi.unit_price::text, '-'), '×', oi.quantity)
		FROM order_items oi JOIN product_specs s ON s.id = oi.spec_id
		WHERE oi.bundle_id = ? AND oi.bundle_fallback ORDER BY 1`, bundle).Scan(&out).Error)
	return out
}

// wrongPieces is the invariant that holds whatever happened: of every live
// bundle, each piece of a settled one is held exactly its count, and nothing
// has fallen in an unsettled one. It returns what breaks it.
func (sh *shop) wrongPieces(t *testing.T) []string {
	t.Helper()
	out := []string{}
	require.NoError(t, sh.db.Raw(`SELECT concat(b.number, ' ', s.name, ': held ', COALESCE(sum(oi.quantity), 0),
			' of ', s.bundle_quantity, ', fallen ', COALESCE(sum(oi.quantity) FILTER (WHERE oi.bundle_fallback), 0),
			', settled ', b.settled_at IS NOT NULL)
		FROM bundles b JOIN product_specs s ON s.product_id = b.product_id
		LEFT JOIN order_items oi ON oi.bundle_id = b.id AND oi.spec_id = s.id AND oi.status <> 'failed'
		WHERE b.failed_at IS NULL
		GROUP BY b.id, s.id
		HAVING CASE WHEN b.settled_at IS NOT NULL THEN COALESCE(sum(oi.quantity), 0) <> s.bundle_quantity
			ELSE COALESCE(sum(oi.quantity) FILTER (WHERE oi.bundle_fallback), 0) > 0
				OR COALESCE(sum(oi.quantity), 0) > s.bundle_quantity END
		ORDER BY 1`).Scan(&out).Error)
	return out
}

func (sh *shop) orderOfUser(t *testing.T, userID string) string {
	t.Helper()
	var id string
	require.NoError(t, sh.db.Raw(`SELECT id FROM orders WHERE group_buy_id = ? AND user_id = ?`, sh.gb.ID, userID).Scan(&id).Error)
	require.NotEmpty(t, id)
	return id
}

// amounts is what one bundle comes to for its owner, and what their order
// comes to.
type amounts struct{ Payable, Claimed, Fall, Total int64 }

// owed reads the owner's amount wherever it is shown, asserts that the
// readers agree, and returns it: their order, their order list, the
// managers' order and order list, the home page and the bundle list, both as
// the owner and as a manager.
func (f *figures) owed(t *testing.T) amounts {
	t.Helper()
	orderID := f.orderOfUser(t, f.owner)
	mine, err := f.svc.GetMyGroupBuyOrder(f.ownerC, f.gb.ID)
	require.NoError(t, err)
	got := amounts{Payable: mine.Amounts.Summary.Payable}

	list, _, err := f.svc.GetMyOrders(f.ownerC, 100, 0)
	require.NoError(t, err)
	require.Equal(t, got.Payable, orderOf(t, list, f.shop).Amounts.Summary.Payable, "my orders")
	seen, err := f.svc.GetOrder(f.orgCtx, orderID)
	require.NoError(t, err)
	require.Equal(t, got.Payable, seen.Amounts.Summary.Payable, "the manager's order")
	all, err := f.svc.ListGroupBuyOrders(f.orgCtx, service.ListOrdersInput{GroupBuyID: f.gb.ID})
	require.NoError(t, err)
	found := false
	for _, v := range all.Orders {
		if v.Order.ID == orderID {
			found = true
			require.Equal(t, got.Payable, v.Amounts.Summary.Payable, "the manager's list")
		}
	}
	require.True(t, found)
	todos, err := service.NewHomeService(f.svc, nil).GetMyTodos(f.ownerC)
	require.NoError(t, err)
	home := int64(0)
	for _, td := range todos {
		if td.Kind == groupbuy.TodoPayDifference {
			home += td.Amount
		}
	}
	due := mine.Amounts.Summary.Unreported()
	if mine.GroupBuyStatus == groupbuy.GroupBuyStatusArchived {
		due = 0 // nothing to do in an archived group buy
	}
	require.Equal(t, due, home, "the home page")

	for i, ctx := range []context.Context{f.ownerC, f.orgCtx} { // the owner, a manager
		views, _, err := f.svc.ListBundles(ctx, service.ListBundlesInput{GroupBuyID: f.gb.ID, Limit: 100})
		require.NoError(t, err)
		for _, v := range views {
			if v.Bundle.ID != f.id {
				continue
			}
			require.True(t, v.Money)
			m := amounts{got.Payable, v.ClaimedAmount, v.FallAmount, v.OwnerTotal}
			if i == 0 {
				got = m
			}
			require.Equal(t, got, m, "the bundle list, reader %d", i)
		}
	}
	for _, b := range mine.Bundles {
		if b.ID == f.id {
			require.Equal(t, got, amounts{got.Payable, b.ClaimedAmount, b.FallAmount, b.OwnerTotal}, "the owned bundle of the order")
		}
	}
	return got
}

// The worked example of the design, with a VIP owner, a product with its own
// rate and whole-order pricing: what settling writes and what it comes to,
// before and after.
func TestRule_BD25_UnclaimedFallToOwnerAfterDeadline(t *testing.T) {
	for name, c := range map[string]struct {
		setup  func(t *testing.T) *figures
		before amounts
		lines  []string
		after  amounts
	}{
		"12 x NT$220": {
			setup:  func(t *testing.T) *figures { return newFigures(t, nil) },
			before: amounts{440, 440, 660, 1100},
			lines:  []string{"J 220×1", "K 220×1", "L 220×1"},
			after:  amounts{1100, 440, 660, 1100},
		},
		"a VIP owner": {
			setup: func(t *testing.T) *figures {
				return newFigures(t, func(f *figures) {
					f.vipRate(t, "0.2")
					f.addVip(t, f.owner)
				})
			},
			before: amounts{400, 400, 600, 1000},
			lines:  []string{"J 200×1", "K 200×1", "L 200×1"},
			after:  amounts{1000, 400, 600, 1000},
		},
		"a product with its own rate": {
			setup: func(t *testing.T) *figures {
				box := figureBox()
				box.ExchangeRate = "0.25"
				return figuresIn(t, newShop(t, func(in *service.GroupBuySettingsInput) { in.ExchangeRate = figureRate }), box, nil)
			},
			before: amounts{500, 500, 750, 1250},
			lines:  []string{"J 250×1", "K 250×1", "L 250×1"},
			after:  amounts{1250, 500, 750, 1250},
		},
		"whole-order pricing": {
			setup: func(t *testing.T) *figures {
				return newFigures(t, nil, withPricing(groupbuy.PricingModeWholeOrder))
			},
			before: amounts{440, 440, 660, 1100},
			lines:  []string{"J -×1", "K -×1", "L -×1"},
			after:  amounts{1100, 440, 660, 1100},
		},
	} {
		t.Run(name, func(t *testing.T) {
			f := c.setup(t)
			assert.Equal(t, c.before, f.owed(t), "before the deadline")
			assert.Zero(t, f.job(t), "open")
			at := f.setDeadline(t, time.Hour)
			f.clk.Set(at.Add(-time.Microsecond))
			assert.Zero(t, f.job(t), "the last moment before the deadline")
			assert.Empty(t, f.fallen(t, f.id))

			f.clk.Set(at)
			assert.Equal(t, 1, f.job(t), "the deadline itself")
			assert.Equal(t, c.lines, f.fallen(t, f.id))
			var rows []string
			require.NoError(t, f.db.Raw(`SELECT concat(o.user_id = ?, ' ', oi.status, ' ', oi.unit_fee, ' ', oi.bundle_id, ' ', oi.product_id, ' ',
					oi.ordered_at = ?) FROM order_items oi JOIN orders o ON o.id = oi.order_id WHERE oi.bundle_fallback`,
				f.owner, at).Scan(&rows).Error)
			line := "t unordered 0 " + f.id + " " + f.p.ID + " t"
			assert.Equal(t, []string{line, line, line}, rows, "the owner's, at the deadline")
			assert.Equal(t, 1, f.count2(t, `SELECT count(*) FROM bundles WHERE id = ? AND settled_at = ?`, f.id, at))
			assert.Equal(t, 1, f.count2(t, `SELECT count(*) FROM orders WHERE user_id = ? AND updated_at = ?`, f.owner, at))
			assert.Empty(t, f.wrongPieces(t))
			assert.Equal(t, c.after, f.owed(t), "after settling")
		})
	}
}

func (sh *shop) count2(t *testing.T, sql string, args ...any) int {
	t.Helper()
	var n int
	require.NoError(t, sh.db.Raw(sql, args...).Scan(&n).Error)
	return n
}

// The host was off for days, neither mail nor channel messages are set up:
// every bundle that is due is settled, each group buy on its own, and one
// that is broken does not hold up the others.
func TestRule_BD25_CatchesUpAfterDowntime(t *testing.T) {
	f := newFigures(t, nil)
	full := f.open(t)
	require.NoError(t, (&boxShop{shop: f.shop}).member(f.otherC, claim(full, f.s[9], 1), claim(full, f.s[10], 1), claim(full, f.s[11], 1)))
	failed := f.open(t)
	require.NoError(t, f.db.Exec(`UPDATE bundles SET failed_at = ? WHERE id = ?`, f.clk.Now(), failed).Error)
	second := figuresIn(t, newShopIn(t, f.db, "second"), figureBox(), nil)
	broken := figuresIn(t, newShopIn(t, f.db, "broken"), figureBox(), nil)
	// The group buys are taken by ID: the broken one before the other.
	if second.gb.ID < broken.gb.ID {
		second, broken = broken, second
	}
	// Its owner has no order, which nothing can do: the job says so and
	// goes on.
	require.NoError(t, f.db.Exec(`DELETE FROM order_items WHERE order_id = ?`, broken.orderOfUser(t, broken.owner)).Error)
	require.NoError(t, f.db.Exec(`DELETE FROM orders WHERE group_buy_id = ? AND user_id = ?`, broken.gb.ID, broken.owner).Error)
	require.NoError(t, f.db.Exec(`UPDATE group_buys SET status = 'closed' WHERE id = ?`, broken.gb.ID).Error)
	require.NoError(t, f.db.Exec(`UPDATE group_buys SET status = 'archived', archived_at = ? WHERE id = ?`, f.clk.Now(), second.gb.ID).Error)
	at := f.setDeadline(t, time.Hour)
	f.clk.Set(at.Add(72 * time.Hour))

	n, err := f.svc.SettleDue(context.Background())
	require.ErrorContains(t, err, broken.gb.ID)
	assert.Equal(t, 3, n)
	assert.Equal(t, []string{"J 220×1", "K 220×1", "L 220×1"}, f.fallen(t, f.id))
	assert.Empty(t, f.fallen(t, full), "all claimed")
	assert.Empty(t, f.fallen(t, failed), "a failed one is left")
	assert.Len(t, second.fallen(t, second.id), 3, "archived")
	assert.Empty(t, broken.fallen(t, broken.id))
	var states []string
	require.NoError(t, f.db.Raw(`SELECT concat(b.id, ' ', b.settled_at IS NOT NULL) FROM bundles b`).Scan(&states).Error)
	assert.ElementsMatch(t, []string{f.id + " t", full + " t", failed + " f", second.id + " t", broken.id + " f"}, states)
}

func TestRule_BD26_SettlesOnce(t *testing.T) {
	f := newFigures(t, nil)
	f.passDeadline(t)
	require.Equal(t, 1, f.job(t))
	before := f.snapshotAll(t)
	f.clk.Advance(time.Minute)
	assert.Zero(t, f.job(t))
	assert.Zero(t, f.job(t))
	assert.Equal(t, before, f.snapshotAll(t))
	assert.Equal(t, amounts{1100, 440, 660, 1100}, f.owed(t))
}

// snapshotAll is every bundle, order and line of the database.
func (sh *shop) snapshotAll(t *testing.T) []string {
	t.Helper()
	var out []string
	require.NoError(t, sh.db.Raw(`SELECT b::text FROM bundles b UNION ALL SELECT o::text FROM orders o
		UNION ALL SELECT i::text FROM order_items i ORDER BY 1`).Scan(&out).Error)
	return out
}
