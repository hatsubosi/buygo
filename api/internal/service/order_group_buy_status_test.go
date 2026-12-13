package service_test

import (
	"fmt"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/hatsubosi/buygo/api/internal/domain/groupbuy"
	"github.com/hatsubosi/buygo/api/internal/domain/user"
	"github.com/hatsubosi/buygo/api/internal/service"
	"github.com/hatsubosi/buygo/api/internal/testutil/fixtures"
	"github.com/hatsubosi/buygo/api/internal/testutil/pgtest"
)

// orderOf is the member's order in sh, as the list shows it.
func orderOf(t *testing.T, views []*service.OrderView, sh *shop) *service.OrderView {
	t.Helper()
	for _, v := range views {
		if v.Order.GroupBuyID == sh.gb.ID {
			return v
		}
	}
	require.FailNow(t, "no order of this group buy in the list")
	return nil
}

func TestRule_OR19_OrderCarriesGroupBuyStatus(t *testing.T) {
	db := pgtest.New(t)
	member := fixtures.User(t, db, "or19-member", user.RoleUser)
	ctx := fixtures.AuthContext(member)
	order := func(name string) *shop {
		sh := newShopIn(t, db, name)
		_, _, err := sh.svc.SaveMyOrder(ctx, sh.order(want(sh.s, 1)))
		require.NoError(t, err)
		return sh
	}

	open := order("open")
	withDeadline := order("with-deadline")
	setGroupBuy(t, db, withDeadline.gb, "open", at(2*time.Hour), orderT0)
	passed := order("passed")
	setGroupBuy(t, db, passed.gb, "open", at(-time.Minute), orderT0)
	closed := order("closed")
	setGroupBuy(t, db, closed.gb, "closed", at(time.Hour), orderT0)
	archived := order("archived")
	setGroupBuy(t, db, archived.gb, "archived", nil, orderT0)

	views, total, err := open.svc.GetMyOrders(ctx, 100, 0)
	require.NoError(t, err)
	require.Equal(t, 5, total)

	cases := []struct {
		name     string
		sh       *shop
		status   groupbuy.GroupBuyStatus
		deadline *time.Time
	}{
		{"open, no deadline", open, groupbuy.GroupBuyStatusActive, nil},
		{"open, deadline ahead", withDeadline, groupbuy.GroupBuyStatusActive, at(2 * time.Hour)},
		{"open, deadline passed counts as closed", passed, groupbuy.GroupBuyStatusEnded, at(-time.Minute)},
		{"closed by hand", closed, groupbuy.GroupBuyStatusEnded, at(time.Hour)},
		{"archived", archived, groupbuy.GroupBuyStatusArchived, nil},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			v := orderOf(t, views, c.sh)
			assert.Equal(t, c.status, v.GroupBuyStatus)
			if c.deadline == nil {
				assert.Nil(t, v.GroupBuy.Deadline)
			} else if assert.NotNil(t, v.GroupBuy.Deadline) {
				assert.True(t, c.deadline.Equal(*v.GroupBuy.Deadline))
			}
		})
	}
}

// Reading a member's orders (and their todos) costs the same number of
// statements for 2 orders as for 12, each in its own group buy.
func TestRule_OR19_ListStatementsDoNotGrowWithOrders(t *testing.T) {
	db := pgtest.New(t)
	member := fixtures.User(t, db, "or19-count-member", user.RoleUser)
	ctx := fixtures.AuthContext(member)
	n := countStatements(t, db)
	var first *shop
	made := 0
	place := func(count int) {
		for range count {
			made++
			sh := newShopIn(t, db, fmt.Sprintf("count-%d", made))
			if first == nil {
				first = sh
			}
			_, _, err := sh.svc.SaveMyOrder(ctx, sh.order(want(sh.s, 1), want(sh.snack, 1)))
			require.NoError(t, err)
		}
	}
	type reads struct{ orders, todos int64 }
	measure := func(want int) reads {
		var r reads
		before := n.Load()
		views, total, err := first.svc.GetMyOrders(ctx, 100, 0)
		require.NoError(t, err)
		require.Equal(t, want, total)
		require.Len(t, views, want)
		r.orders = n.Load() - before

		before = n.Load()
		_, err = service.NewHomeService(first.svc, nil).GetMyTodos(ctx)
		require.NoError(t, err)
		r.todos = n.Load() - before
		return r
	}

	place(2)
	small := measure(2)
	place(10)
	large := measure(12)
	t.Logf("statements for 2 orders %+v, for 12 orders %+v", small, large)
	assert.Equal(t, small, large, "the same number of statements for 2 and for 12 orders")
	assert.Positive(t, small.orders)
	assert.Positive(t, small.todos)
}

// The group buys the list loads in a batch hold what GetGroupBuy loads.
func TestRule_OR19_ListedGroupBuysEqualGetGroupBuy(t *testing.T) {
	db := pgtest.New(t)
	member := fixtures.User(t, db, "or19-equal-member", user.RoleUser)
	ctx := fixtures.AuthContext(member)
	a := newShopIn(t, db, "equal-a", withTransfer())
	b := newShopIn(t, db, "equal-b")
	other := fixtures.User(t, db, "or19-equal-other", user.RoleUser)
	otherCtx := fixtures.AuthContext(other)

	// Ordered quantities of both group buys come from several buyers, and a
	// failed line does not count.
	for _, sh := range []*shop{a, b} {
		_, _, err := sh.svc.SaveMyOrder(ctx, sh.order(want(sh.s, 2), want(sh.snack, 1)))
		require.NoError(t, err)
	}
	_, _, err := a.svc.SaveMyOrder(otherCtx, a.order(want(a.m, 3), want(a.snack, 2)))
	require.NoError(t, err)
	require.NoError(t, db.Exec(`UPDATE order_items SET status = 'failed' WHERE spec_id = ?`, a.m.ID).Error)

	views, _, err := a.svc.GetMyOrders(ctx, 100, 0)
	require.NoError(t, err)
	require.Len(t, views, 2)
	for _, sh := range []*shop{a, b} {
		got := orderOf(t, views, sh).GroupBuy
		want, err := sh.svc.GetGroupBuy(ctx, sh.gb.ID)
		require.NoError(t, err)
		assert.Equal(t, want.GroupBuy, got, sh.gb.Title)
	}
	listed := orderOf(t, views, a).GroupBuy
	require.NotEmpty(t, listed.Products)
	require.NotEmpty(t, listed.PickupOptions)
	assert.Equal(t, 3, listed.Products[0].Specs[0].OrderedQuantity, "snack: two buyers, 1 + 2")
}
