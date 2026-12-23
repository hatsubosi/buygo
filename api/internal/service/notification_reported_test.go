package service_test

import (
	"context"
	"slices"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/hatsubosi/buygo/api/internal/domain/groupbuy"
	"github.com/hatsubosi/buygo/api/internal/domain/notify"
	"github.com/hatsubosi/buygo/api/internal/domain/user"
	"github.com/hatsubosi/buygo/api/internal/service"
	"github.com/hatsubosi/buygo/api/internal/testutil/fixtures"
)

func (sh *shop) helper(t *testing.T, name string) (*user.User, context.Context) {
	t.Helper()
	u := fixtures.User(t, sh.db, name, user.RoleUser)
	fixtures.GroupBuyManager(t, sh.db, sh.gb.ID, u.ID)
	return u, fixtures.AuthContext(u)
}

func (e *regEnv) helper(t *testing.T, name string) (*user.User, context.Context) {
	t.Helper()
	u := fixtures.User(t, e.db, name, user.RoleUser)
	require.NoError(t, e.db.Exec(`INSERT INTO event_managers (event_id, user_id) VALUES (?, ?)`, e.evID, u.ID).Error)
	return u, fixtures.AuthContext(u)
}

// A newly reported payment tells the creator and every manager; editing or
// deleting it, and a payment a manager records, tell nobody.
func TestRule_NT24_PaymentReported(t *testing.T) {
	sh := newShop(t).mailing()
	helper, helperCtx := sh.helper(t, "helper")
	ctx, o := sh.ordered(t)

	var paymentID string
	atomicNotice(t, sh.db, notify.KindPaymentReported, []string{sh.org.ID, helper.ID},
		func() any { return len(sh.myOrder(t, ctx).Order.Payments) },
		func() error {
			v, err := sh.svc.AddMyPayment(ctx, o.ID, cash(10))
			if err == nil {
				paymentID = v.Order.Payments[0].ID
			}
			return err
		})
	for _, r := range outbox(t, sh.db) {
		assert.Equal(t, []string{sh.gb.ID, sh.gb.ID}, []string{r.ContextID, r.SubjectID})
	}

	require.NoError(t, sh.db.Exec(`DELETE FROM notifications`).Error)
	_, err := sh.svc.UpdateMyPayment(ctx, paymentID, cash(11))
	require.NoError(t, err)
	_, err = sh.svc.DeleteMyPayment(ctx, paymentID)
	require.NoError(t, err)
	_, err = sh.svc.AddOrderPayment(sh.orgCtx, o.ID, cash(12))
	require.NoError(t, err)
	assert.Empty(t, outbox(t, sh.db))

	// A manager who reports on their own order is not told about it.
	own := sh.save(t, helperCtx, sh.order(want(sh.m, 1))).Order
	sh.addPayment(t, helperCtx, own.ID, cash(1))
	assert.Equal(t, []string{sh.org.ID}, told(t, sh.db, notify.KindPaymentReported))
}

func TestRule_NT24_EventPaymentReported(t *testing.T) {
	e := newRegEnv(t, nil).mailing()
	helper, _ := e.helper(t, "helper")
	_, ctx := e.member(t)
	reg := e.register(t, ctx, seat(e.items[0], 1)).Registration.ID

	var paymentID string
	atomicNotice(t, e.db, notify.KindPaymentReported, []string{e.org.ID, helper.ID},
		func() any { return e.paymentCount(t) },
		func() error {
			v, err := e.events.AddMyRegistrationPayment(ctx, reg, e.cash(10))
			if err == nil {
				paymentID = v.Registration.Payments[0].ID
			}
			return err
		})
	require.NoError(t, e.db.Exec(`DELETE FROM notifications`).Error)
	_, err := e.events.UpdateMyRegistrationPayment(ctx, paymentID, e.cash(11))
	require.NoError(t, err)
	assert.Empty(t, outbox(t, e.db))
}

func (e *regEnv) paymentCount(t *testing.T) (n int) {
	t.Helper()
	require.NoError(t, e.db.Raw(`SELECT count(*) FROM payments`).Scan(&n).Error)
	return n
}

// The letter counts what waits now, archived ones too.
func TestRule_NT24_PaymentReportedLetter(t *testing.T) {
	sh, e := mailShop(t, 0)
	e.confirm(t, sh.org.ID, "organizer@example.com")
	ctx, o := sh.ordered(t)
	sh.addPayment(t, ctx, o.ID, cash(1))
	sh.addPayment(t, ctx, o.ID, cash(2))
	require.NoError(t, sh.db.Exec(`UPDATE group_buys SET status = 'archived', archived_at = now()`).Error)
	sh.clk.Advance(notify.Delay)
	require.Equal(t, 1, e.send(t))
	m := e.mailer.calls[0]
	assert.Equal(t, "「shop」有付款待確認", m.Subject)
	assert.Contains(t, m.Body, "有 2 筆付款待確認。\n")
	assert.Contains(t, m.Body, siteOrigin+"/manage/g/"+sh.gb.ID+"/payments\n")
}

func TestRule_NT24_EventPaymentReportedLetter(t *testing.T) {
	ev := newRegEnv(t, nil).mailing()
	e := newMailEnv(t, ev.db, ev.clk, 0)
	e.confirm(t, ev.org.ID, "organizer@example.com")
	_, ctx := ev.member(t)
	reg := ev.register(t, ctx, seat(ev.items[0], 1)).Registration.ID
	_, err := ev.events.AddMyRegistrationPayment(ctx, reg, ev.cash(1))
	require.NoError(t, err)
	ev.clk.Advance(notify.Delay)
	require.Equal(t, 1, e.send(t))
	assert.Contains(t, e.mailer.calls[0].Body, "有 1 筆付款待確認。\n")
	assert.Contains(t, e.mailer.calls[0].Body, siteOrigin+"/manage/e/"+ev.evID+"/payments\n")
}

func TestRule_NT24_PaymentReportedCheckedWhenSent(t *testing.T) {
	for name, change := range map[string]string{
		"nothing waits":   `UPDATE payments SET status = 'confirmed', confirmed_at = now()`,
		"no longer helps": `DELETE FROM group_buy_managers`,
	} {
		t.Run(name, func(t *testing.T) {
			sh, e := mailShop(t, 0)
			helper, _ := sh.helper(t, "helper")
			e.confirm(t, helper.ID, "helper@example.com")
			ctx, o := sh.ordered(t)
			sh.addPayment(t, ctx, o.ID, cash(1))
			require.NoError(t, sh.db.Exec(change).Error)
			sh.clk.Advance(notify.Delay)
			assert.Equal(t, 0, e.send(t))
			assert.Equal(t, "skipped", rowFor(t, sh, helper.ID).Outcome)
		})
	}
}

// The home page of the people running it counts what waits for them,
// archived ones too; it is computed, so it goes when they confirm.
func TestRule_HM02_PaymentsToConfirm(t *testing.T) {
	e := newRegEnv(t, nil)
	sh := newShopIn(t, e.db, "run")
	home := service.NewHomeService(sh.svc, e.events)
	confirmTodos := func(ctx context.Context) []service.Todo {
		t.Helper()
		all, err := home.GetMyTodos(ctx)
		require.NoError(t, err)
		var out []service.Todo
		for _, todo := range all {
			if todo.Kind == groupbuy.TodoConfirmPayments {
				out = append(out, *todo)
			}
		}
		return out
	}
	helper, helperCtx := sh.helper(t, "helper")
	_, evHelperCtx := e.helper(t, "event-helper")
	ctx, o := sh.ordered(t)
	paid := sh.addPayment(t, ctx, o.ID, cash(1)).Order.Payments[0]
	sh.addPayment(t, ctx, o.ID, cash(2))
	_, member := e.member(t)
	reg := e.register(t, member, seat(e.items[0], 1)).Registration.ID
	e.pay(t, member, reg, e.cash(3))

	shopTodo := service.Todo{Kind: groupbuy.TodoConfirmPayments, GroupBuyID: sh.gb.ID, Title: "run", Count: 2}
	evTodo := service.Todo{Kind: groupbuy.TodoConfirmPayments, EventID: e.evID, Title: e.eventRow(t, e.evID).Title, Count: 1}
	assert.Equal(t, []service.Todo{shopTodo}, confirmTodos(helperCtx))
	assert.Equal(t, []service.Todo{evTodo}, confirmTodos(evHelperCtx))
	assert.Empty(t, confirmTodos(ctx), "the member is not running it")
	assert.Empty(t, confirmTodos(e.adminCtx), "nor is a sysadmin who was not added")

	require.NoError(t, sh.db.Exec(`UPDATE group_buys SET status = 'archived', archived_at = now()`).Error)
	require.NoError(t, sh.db.Exec(`UPDATE events SET status = 'archived', archived_at = now()`).Error)
	assert.Equal(t, []service.Todo{shopTodo}, confirmTodos(helperCtx))
	assert.Equal(t, []service.Todo{evTodo}, confirmTodos(evHelperCtx))

	_, err := sh.svc.ConfirmPayment(helperCtx, paid.ID, 1)
	require.NoError(t, err)
	shopTodo.Count = 1
	assert.Equal(t, []service.Todo{shopTodo}, confirmTodos(fixtures.AuthContext(helper)))
}

// An event's to-do counts the payments still waiting, not the confirmed or the
// rejected ones.
func TestRule_HM02_OnlyPendingEventPayments(t *testing.T) {
	e := newRegEnv(t, nil)
	sh := newShopIn(t, e.db, "run")
	home := service.NewHomeService(sh.svc, e.events)
	_, helperCtx := e.helper(t, "event-helper")
	_, member := e.member(t)
	reg := e.register(t, member, seat(e.items[0], 1)).Registration.ID
	var ids []string
	for i := range 3 {
		v := e.pay(t, member, reg, e.cash(int64(i+1)))
		for _, p := range v.Registration.Payments {
			if !slices.Contains(ids, p.ID) {
				ids = append(ids, p.ID)
			}
		}
	}
	require.Len(t, ids, 3)
	_, err := e.events.ConfirmRegistrationPayment(e.orgCtx, ids[0], 1)
	require.NoError(t, err)
	_, err = e.events.RejectRegistrationPayment(e.orgCtx, ids[1], "")
	require.NoError(t, err)
	todos, err := home.GetMyTodos(helperCtx)
	require.NoError(t, err)
	require.Len(t, todos, 1)
	assert.Equal(t, 1, todos[0].Count)
}
