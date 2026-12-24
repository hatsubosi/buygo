package service_test

import (
	"context"
	"slices"
	"sync"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/hatsubosi/buygo/api/internal/domain/groupbuy"
	"github.com/hatsubosi/buygo/api/internal/domain/notify"
	"github.com/hatsubosi/buygo/api/internal/testutil/pgtest"
)

// together starts every call at once and reports each one's error.
func together(calls ...func() error) []error {
	errs := make([]error, len(calls))
	start := make(chan struct{})
	var wg sync.WaitGroup
	for i, call := range calls {
		wg.Add(1)
		go func() {
			defer wg.Done()
			<-start
			errs[i] = call()
		}()
	}
	close(start)
	wg.Wait()
	return errs
}

// buyers orders one item for each of n new members.
func (sh *shop) buyers(t *testing.T, n int) (ctxs []context.Context, orders []*groupbuy.Order) {
	t.Helper()
	for range n {
		ctx, o := sh.ordered(t)
		ctxs, orders = append(ctxs, ctx), append(orders, o)
	}
	return ctxs, orders
}

// Reports of one group buy write the same rows for the same people: they
// queue on them in one order.
func TestRule_NT24_ReportsAtOnce(t *testing.T) {
	pgtest.FailOnDeadlock(t, pgtest.New(t))
	sh := newShop(t).mailing()
	helper, _ := sh.helper(t, "helper")
	second, _ := sh.helper(t, "second")
	ctxs, orders := sh.buyers(t, 6)
	want := []string{sh.org.ID, helper.ID, second.ID}
	slices.Sort(want)

	for range 10 {
		require.NoError(t, sh.db.Exec(`DELETE FROM notifications`).Error)
		require.NoError(t, sh.db.Exec(`DELETE FROM payments`).Error)
		var calls []func() error
		for i := range orders {
			calls = append(calls, func() error {
				_, err := sh.svc.AddMyPayment(ctxs[i], orders[i].ID, cash(1))
				return err
			})
		}
		for _, err := range together(calls...) {
			require.NoError(t, err)
		}
		assert.Equal(t, want, told(t, sh.db, notify.KindPaymentReported), "one row each")
	}
}

// A share confirmed while members report payments: both write the outbox
// last, so neither waits for the other in a circle.
func TestRule_NT17_CostShareWhileReporting(t *testing.T) {
	pgtest.FailOnDeadlock(t, pgtest.New(t))
	sh := newShop(t).mailing()
	helper, _ := sh.helper(t, "helper")
	ctxs, orders := sh.buyers(t, 4)
	c := sh.addCost(t, costInput("400", groupbuy.SplitByAmount))
	running := []string{sh.org.ID, helper.ID}
	slices.Sort(running)
	var members []string
	for _, o := range orders {
		members = append(members, o.UserID)
	}
	slices.Sort(members)

	for range 10 {
		require.NoError(t, sh.db.Exec(`DELETE FROM notifications`).Error)
		require.NoError(t, sh.db.Exec(`DELETE FROM payments`).Error)
		calls := []func() error{func() error {
			_, err := sh.svc.ConfirmCostShare(sh.orgCtx, c.ID)
			return err
		}}
		for i := range orders {
			calls = append(calls, func() error {
				_, err := sh.svc.AddMyPayment(ctxs[i], orders[i].ID, cash(1))
				return err
			})
		}
		for _, err := range together(calls...) {
			require.NoError(t, err)
		}
		assert.Equal(t, members, told(t, sh.db, notify.KindAmountDue))
		assert.Equal(t, running, told(t, sh.db, notify.KindPaymentReported))
		_, err := sh.svc.UnconfirmCostShare(sh.orgCtx, c.ID)
		require.NoError(t, err)
	}
}
