package service_test

import (
	"context"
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
	"github.com/hatsubosi/buygo/api/internal/testutil/pgtest"
)

// setGroupBuy writes a group buy's status, deadline and created_at straight
// into the table.
func setGroupBuy(t *testing.T, db *gorm.DB, gb *groupbuy.GroupBuy, status string, deadline *time.Time, createdAt time.Time) {
	t.Helper()
	require.NoError(t, db.Exec(`UPDATE group_buys SET `+fixtures.StatusTo+`, deadline = ?, created_at = ? WHERE id = ?`,
		status, deadline, createdAt, gb.ID).Error)
}

func at(d time.Duration) *time.Time {
	v := orderT0.Add(d)
	return &v
}

type fakeEvents struct{ f *service.Featured }

func (e fakeEvents) FeaturedEvent(context.Context, time.Time) (*service.Featured, error) {
	return e.f, nil
}

func (fakeEvents) RegistrationTodos(context.Context) ([]*service.Todo, error) { return nil, nil }
func (fakeEvents) ConfirmTodos(context.Context) ([]*service.Todo, error)      { return nil, nil }

func TestRule_HM01_FeaturedSelection(t *testing.T) {
	db := pgtest.New(t)
	newGB := func(name string) *shop { return newShopIn(t, db, name) }
	home := func(sh *shop, events service.EventHomeSource) *service.HomeService {
		return service.NewHomeService(sh.svc, events)
	}

	// Nothing is open: drafts, closed and archived ones never feature, and
	// the answer is empty.
	draft, closed, archived := newGB("draft"), newGB("closed"), newGB("archived")
	setGroupBuy(t, db, draft.gb, "draft", at(time.Hour), orderT0)
	setGroupBuy(t, db, closed.gb, "closed", at(time.Hour), orderT0)
	setGroupBuy(t, db, archived.gb, "archived", at(time.Hour), orderT0)
	got, err := home(draft, nil).GetHomeFeatured(context.Background())
	require.NoError(t, err)
	assert.Nil(t, got, "nothing open, no events")

	// A past deadline is skipped even while the stored status is open.
	past := newGB("past")
	setGroupBuy(t, db, past.gb, "open", at(-time.Minute), orderT0)
	got, err = home(draft, nil).GetHomeFeatured(context.Background())
	require.NoError(t, err)
	assert.Nil(t, got)

	// With no deadline anywhere the newest wins.
	older, newer := newGB("older"), newGB("newer")
	setGroupBuy(t, db, older.gb, "open", nil, orderT0.Add(-2*time.Hour))
	setGroupBuy(t, db, newer.gb, "open", nil, orderT0.Add(-time.Hour))
	got, err = home(draft, nil).GetHomeFeatured(context.Background())
	require.NoError(t, err)
	require.NotNil(t, got)
	assert.Equal(t, newer.gb.ID, got.GroupBuyID)

	// One with a deadline beats any without, and the nearest deadline wins.
	far, near := newGB("far"), newGB("near")
	setGroupBuy(t, db, far.gb, "open", at(48*time.Hour), orderT0)
	setGroupBuy(t, db, near.gb, "open", at(2*time.Hour), orderT0.Add(-3*time.Hour))
	got, err = home(draft, nil).GetHomeFeatured(context.Background())
	require.NoError(t, err)
	require.NotNil(t, got)
	assert.Equal(t, near.gb.ID, got.GroupBuyID)
	assert.Empty(t, got.EventID)
	assert.Equal(t, "near", got.Title)
	assert.Equal(t, 2, got.ItemCount, "snack and shirt")
	require.NotNil(t, got.Deadline)
	assert.True(t, got.Deadline.Equal(*at(2 * time.Hour)))
	assert.Equal(t, "User near-organizer", got.CreatorDisplayName)

	// The event source is asked only when no group buy is open.
	ev := fakeEvents{&service.Featured{EventID: "event-1", Title: "event"}}
	got, err = home(draft, ev).GetHomeFeatured(context.Background())
	require.NoError(t, err)
	assert.Equal(t, near.gb.ID, got.GroupBuyID)
	for _, sh := range []*shop{older, newer, far, near} {
		setGroupBuy(t, db, sh.gb, "closed", nil, orderT0)
	}
	got, err = home(draft, ev).GetHomeFeatured(context.Background())
	require.NoError(t, err)
	require.NotNil(t, got)
	assert.Equal(t, "event-1", got.EventID)
}

func todoKinds(todos []*service.Todo) []groupbuy.TodoKind {
	out := []groupbuy.TodoKind{}
	for _, td := range todos {
		out = append(out, td.Kind)
	}
	return out
}

func TestRule_HM02_TodosOnlyOwnAndActionable(t *testing.T) {
	db := pgtest.New(t)
	todos := func(sh *shop, ctx context.Context) []*service.Todo {
		t.Helper()
		got, err := service.NewHomeService(sh.svc, nil).GetMyTodos(ctx)
		require.NoError(t, err)
		return got
	}
	none := []groupbuy.TodoKind{}
	pick := []groupbuy.TodoKind{groupbuy.TodoChoosePickup}
	pay := []groupbuy.TodoKind{groupbuy.TodoPayDifference}
	fill := []groupbuy.TodoKind{groupbuy.TodoFillStoreSystem}
	delivery := withPaymentTiming(groupbuy.PaymentTimingAtDelivery)

	t.Run("choose pickup", func(t *testing.T) {
		// At-order timing: the pickup is asked for right away.
		sh := newShopIn(t, db, "pick-at-order", delivery)
		u := fixtures.User(t, db, "pick-1", user.RoleUser)
		fixtures.Order(t, db, "pick-o1", sh.gb.ID, u.ID)
		assert.Equal(t, pick, todoKinds(todos(sh, fixtures.AuthContext(u))))
		got := todos(sh, fixtures.AuthContext(u))
		assert.Equal(t, sh.gb.ID, got[0].GroupBuyID)
		assert.Equal(t, "pick-at-order", got[0].Title)
		fixtures.OrderPickup(t, db, fixtures.ID("pick-o1"), groupbuy.PickupTypeSelf)
		assert.Equal(t, none, todoKinds(todos(sh, fixtures.AuthContext(u))), "chosen")

		// At-arrival timing: only once an item arrived domestically.
		sh = newShopIn(t, db, "pick-at-arrival", delivery, withPickupTiming(groupbuy.PickupTimingAtArrival))
		_, ctx := sh.buyer(t)
		o := sh.save(t, ctx, sh.change(want(sh.s, 1)))
		// Paid in full, so that an arrival adds no payment todo.
		fixtures.Payment(t, db, "pick-paid", fixtures.PaymentRow{OrderID: o.Order.ID, Status: "confirmed", Amount: 25, RecordedBy: o.Order.UserID})
		assert.Equal(t, none, todoKinds(todos(sh, ctx)), "nothing arrived")
		sh.setItemStatus(t, o.Order.ID, sh.s.ID, "ordered")
		assert.Equal(t, none, todoKinds(todos(sh, ctx)), "ordered is not arrived")
		sh.setItemStatus(t, o.Order.ID, sh.s.ID, "arrived_domestic")
		assert.Equal(t, pick, todoKinds(todos(sh, ctx)), "one item arrived")
	})

	t.Run("pay difference", func(t *testing.T) {
		// Paid at order: owed from the start, with the amount.
		sh := newShopIn(t, db, "pay-at-order")
		_, ctx := sh.buyer(t)
		o := sh.save(t, ctx, sh.order(want(sh.s, 1)))
		got := todos(sh, ctx)
		require.Len(t, got, 1)
		assert.Equal(t, groupbuy.TodoPayDifference, got[0].Kind)
		assert.Equal(t, int64(25), got[0].Amount)
		assert.Equal(t, sh.gb.ID, got[0].GroupBuyID)
		// What was reported and waits to be confirmed is not asked for again:
		// a partial report leaves the rest, a full one ends the todo, and a
		// rejected one brings it back.
		sh.addPayment(t, ctx, o.Order.ID, cash(10))
		got = todos(sh, ctx)
		require.Len(t, got, 1)
		assert.Equal(t, int64(15), got[0].Amount, "10 reported")
		sh.addPayment(t, ctx, o.Order.ID, cash(15))
		assert.Equal(t, none, todoKinds(todos(sh, ctx)), "all reported")
		require.NoError(t, db.Exec(`UPDATE payments SET status = 'rejected', reject_reason = 'x' WHERE order_id = ? AND amount = 15`, o.Order.ID).Error)
		got = todos(sh, ctx)
		require.Len(t, got, 1, "rejected")
		assert.Equal(t, int64(15), got[0].Amount)
		// Reporting more than is owed does not go below nothing.
		sh.addPayment(t, ctx, o.Order.ID, cash(40))
		assert.Equal(t, none, todoKinds(todos(sh, ctx)), "reported too much")
		fixtures.Payment(t, db, "pay-confirmed", fixtures.PaymentRow{OrderID: o.Order.ID, Status: "confirmed", Amount: 25, RecordedBy: o.Order.UserID})
		require.NoError(t, db.Exec(`UPDATE payments SET status = 'rejected' WHERE order_id = ? AND id <> ?`, o.Order.ID, fixtures.ID("pay-confirmed")).Error)
		assert.Equal(t, none, todoKinds(todos(sh, ctx)), "paid in full")
		// A partial payment leaves the rest.
		require.NoError(t, db.Exec(`UPDATE payments SET amount = 10 WHERE id = ?`, fixtures.ID("pay-confirmed")).Error)
		got = todos(sh, ctx)
		require.Len(t, got, 1)
		assert.Equal(t, int64(15), got[0].Amount)

		// Paid at delivery: due once an item arrived domestically or was delivered.
		sh = newShopIn(t, db, "pay-at-delivery", delivery)
		_, ctx = sh.buyer(t)
		o = sh.save(t, ctx, sh.order(want(sh.s, 1)))
		assert.Equal(t, none, todoKinds(todos(sh, ctx)), "nothing arrived")
		sh.setItemStatus(t, o.Order.ID, sh.s.ID, "arrived_overseas")
		assert.Equal(t, none, todoKinds(todos(sh, ctx)), "overseas is not enough")
		sh.setItemStatus(t, o.Order.ID, sh.s.ID, "arrived_domestic")
		assert.Equal(t, pay, todoKinds(todos(sh, ctx)))
		sh.setItemStatus(t, o.Order.ID, sh.s.ID, "delivered")
		assert.Equal(t, pay, todoKinds(todos(sh, ctx)))
	})

	t.Run("fill store system", func(t *testing.T) {
		sh := newShopIn(t, db, "store", delivery, withStoreLink(storeURL))
		_, ctx := sh.buyer(t)
		o := sh.save(t, ctx, sh.order(want(sh.s, 1)))
		assert.Equal(t, none, todoKinds(todos(sh, ctx)), "self pickup has no link")
		sh.mustPick(t, ctx, o.Order.ID, storePickup)
		assert.Equal(t, fill, todoKinds(todos(sh, ctx)))
		require.NoError(t, db.Exec(`UPDATE orders SET pickup_external_done_at = ? WHERE id = ?`, orderT0, o.Order.ID).Error)
		assert.Equal(t, none, todoKinds(todos(sh, ctx)), "done")

		// Store pickup collected here (no external link) has nothing to fill.
		sh = newShopIn(t, db, "store-collect", delivery)
		_, ctx = sh.buyer(t)
		o = sh.save(t, ctx, sh.order(want(sh.s, 1)))
		sh.mustPick(t, ctx, o.Order.ID, storePickup)
		assert.Equal(t, none, todoKinds(todos(sh, ctx)), "no link")
	})

	t.Run("all three on one order", func(t *testing.T) {
		sh := newShopIn(t, db, "all-three", withStoreLink(storeURL))
		u := fixtures.User(t, db, "all-user", user.RoleUser)
		fixtures.Order(t, db, "all-o", sh.gb.ID, u.ID, fixtures.OrderLine{ProductID: sh.s.ProductID, SpecID: sh.s.ID, Quantity: 1, UnitPrice: ptr(int64(25))})
		ctx := fixtures.AuthContext(u)
		assert.Equal(t, []groupbuy.TodoKind{groupbuy.TodoChoosePickup, groupbuy.TodoPayDifference}, todoKinds(todos(sh, ctx)))
		require.NoError(t, db.Exec(`UPDATE orders SET pickup_type = 'store' WHERE id = ?`, fixtures.ID("all-o")).Error)
		assert.Equal(t, []groupbuy.TodoKind{groupbuy.TodoPayDifference, groupbuy.TodoFillStoreSystem}, todoKinds(todos(sh, ctx)))
	})

	t.Run("only the caller's own, newest order first", func(t *testing.T) {
		a := newShopIn(t, db, "own-a")
		b := newShopIn(t, db, "own-b")
		me := fixtures.User(t, db, "own-me", user.RoleUser)
		other := fixtures.User(t, db, "own-other", user.RoleUser)
		line := func(sh *shop) fixtures.OrderLine {
			return fixtures.OrderLine{ProductID: sh.s.ProductID, SpecID: sh.s.ID, Quantity: 1, UnitPrice: ptr(int64(25))}
		}
		fixtures.OrderAt(t, db, "own-oa", a.gb.ID, me.ID, orderT0, line(a))
		fixtures.OrderAt(t, db, "own-ob", b.gb.ID, me.ID, orderT0.Add(time.Hour), line(b))
		fixtures.OrderAt(t, db, "own-xa", a.gb.ID, other.ID, orderT0, line(a))
		for _, o := range []string{"own-oa", "own-ob"} {
			fixtures.OrderPickup(t, db, fixtures.ID(o), groupbuy.PickupTypeSelf)
		}
		got := todos(a, fixtures.AuthContext(me))
		require.Len(t, got, 2)
		assert.Equal(t, b.gb.ID, got[0].GroupBuyID, "newest order first")
		assert.Equal(t, a.gb.ID, got[1].GroupBuyID)
		// A caller with no order gets an empty list, not nil.
		nobody := fixtures.User(t, db, "own-nobody", user.RoleUser)
		assert.Equal(t, none, todoKinds(todos(a, fixtures.AuthContext(nobody))))
		assert.NotNil(t, todos(a, fixtures.AuthContext(nobody)))
	})

	t.Run("archived group buy is not listed", func(t *testing.T) {
		sh := newShopIn(t, db, "archived-owed")
		_, ctx := sh.buyer(t)
		sh.save(t, ctx, sh.order(want(sh.s, 1)))
		assert.Equal(t, pay, todoKinds(todos(sh, ctx)))
		require.NoError(t, db.Exec(`UPDATE group_buys SET status = 'archived', archived_at = now() WHERE id = ?`, sh.gb.ID).Error)
		assert.Equal(t, none, todoKinds(todos(sh, ctx)))
	})

	t.Run("guest", func(t *testing.T) {
		sh := newShopIn(t, db, "guest")
		_, err := service.NewHomeService(sh.svc, nil).GetMyTodos(context.Background())
		assert.ErrorIs(t, err, domainerr.ErrUnauthorized)
	})
}

// The home page's card says so when members may propose, since it may have no
// listed product to count (PX-01).
func TestRule_PX01_FeaturedSaysItTakesProposals(t *testing.T) {
	db := pgtest.New(t)
	sh := newShopIn(t, db, "taking")
	setGroupBuy(t, db, sh.gb, "open", at(time.Hour), orderT0)
	home := service.NewHomeService(sh.svc, nil)

	for _, open := range []bool{false, true} {
		require.NoError(t, db.Exec(`UPDATE group_buys SET proposals_open = ? WHERE id = ?`, open, sh.gb.ID).Error)
		got, err := home.GetHomeFeatured(context.Background())
		require.NoError(t, err)
		require.NotNil(t, got)
		assert.Equal(t, open, got.TakesProposals)
	}
}
