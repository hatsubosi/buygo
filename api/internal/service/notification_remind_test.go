package service_test

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"

	"github.com/hatsubosi/buygo/api/internal/domain/notify"
	"github.com/hatsubosi/buygo/api/internal/service"
	"github.com/hatsubosi/buygo/api/internal/testutil/fixtures"
)

func (sh *shop) remind(t *testing.T) int {
	t.Helper()
	n, err := sh.svc.RemindUnpaidGroupBuy(sh.orgCtx, sh.gb.ID)
	require.NoError(t, err)
	return n
}

// reachable confirms every address, so a reminder can reach anybody.
func reachable(t *testing.T, db *gorm.DB) {
	t.Helper()
	require.NoError(t, db.Exec(`UPDATE users SET email_confirmed_at = now() WHERE deleted_at IS NULL`).Error)
}

func (sh *shop) remindedAt(t *testing.T) *time.Time {
	t.Helper()
	var row struct{ UnpaidRemindedAt *time.Time }
	require.NoError(t, sh.db.Raw(`SELECT unpaid_reminded_at FROM group_buys WHERE id = ?`, sh.gb.ID).Scan(&row).Error)
	return row.UnpaidRemindedAt
}

// One row for every order with something not reported, due at once: not for
// one paid or reported in full, and not for the manager's own.
func TestRule_NT19_RemindUnpaid(t *testing.T) {
	sh := newShop(t).mailing()
	// Payment at delivery: the home page asks for nothing yet, the button does.
	require.NoError(t, sh.db.Exec(`UPDATE group_buys SET payment_timing = 'at_delivery'`).Error)
	_, unpaid := sh.ordered(t)
	ctx, part := sh.ordered(t)
	sh.addPayment(t, ctx, part.ID, cash(1))
	ctx, reported := sh.ordered(t)
	sh.addPayment(t, ctx, reported.ID, cash(sh.payable(t, reported.ID)))
	sh.save(t, sh.orgCtx, sh.order(want(sh.m, 1)))

	forgetReports(t, sh.db)
	reachable(t, sh.db)
	assert.Equal(t, 2, sh.remind(t))
	assert.ElementsMatch(t, []string{unpaid.UserID, part.UserID}, told(t, sh.db, notify.KindAmountDueReminder))
	for _, r := range outbox(t, sh.db) {
		assert.Equal(t, sh.clk.Now().Unix(), r.NotBefore.Unix())
		assert.Equal(t, r.ContextID, r.SubjectID)
	}
	require.NotNil(t, sh.remindedAt(t))
	assert.Equal(t, sh.clk.Now().Unix(), sh.remindedAt(t).Unix())
}

func TestRule_NT19_OnceADay(t *testing.T) {
	sh := newShop(t).mailing()
	assert.Equal(t, 0, sh.remind(t))
	assert.Nil(t, sh.remindedAt(t), "a press that told nobody does not use up the day")
	sh.ordered(t)
	reachable(t, sh.db)
	assert.Equal(t, 1, sh.remind(t))
	first := *sh.remindedAt(t)

	sh.clk.Advance(24*time.Hour - time.Second)
	_, err := sh.svc.RemindUnpaidGroupBuy(sh.orgCtx, sh.gb.ID)
	require.ErrorIs(t, err, service.ErrFailedPrecondition)
	assert.Equal(t, first, *sh.remindedAt(t))
	sh.clk.Advance(time.Second)
	assert.Equal(t, 1, sh.remind(t))
}

func TestRule_NT19_Refused(t *testing.T) {
	sh := newShop(t).mailing()
	other := newShopIn(t, sh.db, "other").mailing()
	_, o := sh.ordered(t)
	unchanged := func() {
		assert.Empty(t, outbox(t, sh.db))
		assert.Nil(t, sh.remindedAt(t))
	}
	for name, c := range map[string]struct {
		ctx  context.Context
		id   string
		want error
	}{
		"signed out":          {context.Background(), sh.gb.ID, service.ErrUnauthorized},
		"another's organizer": {other.orgCtx, sh.gb.ID, service.ErrPermissionDenied},
		"a member":            {fixtures.AuthContext(o.User), sh.gb.ID, service.ErrPermissionDenied},
		"unknown id":          {sh.orgCtx, fixtures.ID("no-such-gb"), service.ErrNotFound},
	} {
		_, err := sh.svc.RemindUnpaidGroupBuy(c.ctx, c.id)
		assert.ErrorIs(t, err, c.want, name)
		unchanged()
	}
	for status, sql := range map[string]string{
		"draft":    `UPDATE group_buys SET status = 'draft' WHERE id = ?`,
		"archived": `UPDATE group_buys SET status = 'archived', archived_at = now() WHERE id = ?`,
	} {
		require.NoError(t, sh.db.Exec(`UPDATE group_buys SET status = 'closed', archived_at = NULL`).Error)
		require.NoError(t, sh.db.Exec(sql, sh.gb.ID).Error)
		_, err := sh.svc.RemindUnpaidGroupBuy(sh.orgCtx, sh.gb.ID)
		assert.ErrorIs(t, err, service.ErrFailedPrecondition, status)
		unchanged()
	}
	require.NoError(t, sh.db.Exec(`UPDATE group_buys SET status = 'closed', archived_at = NULL`).Error)

	off := newShopIn(t, sh.db, "quiet")
	off.ordered(t)
	_, err := off.svc.RemindUnpaidGroupBuy(off.orgCtx, off.gb.ID)
	assert.ErrorIs(t, err, service.ErrFailedPrecondition, "a site that sends no mail")
	assert.Empty(t, outbox(t, sh.db))
}

func TestRule_NT19_OneTransaction(t *testing.T) {
	sh := newShop(t).mailing()
	_, o := sh.ordered(t)
	reachable(t, sh.db)
	atomicNotice(t, sh.db, notify.KindAmountDueReminder, []string{o.UserID},
		func() any { return sh.remindedAt(t) },
		func() error { _, err := sh.svc.RemindUnpaidGroupBuy(sh.orgCtx, sh.gb.ID); return err })
}

// Like confirming a payment, it is open to an access token (TK-05 does not
// name it).
func TestRule_NT19_AccessToken(t *testing.T) {
	sh := newShop(t).mailing()
	sh.ordered(t)
	reachable(t, sh.db)
	n, err := sh.svc.RemindUnpaidGroupBuy(tokenContext(sh.org), sh.gb.ID)
	require.NoError(t, err)
	assert.Equal(t, 1, n)
}

func TestRule_NT19_Letter(t *testing.T) {
	for name, c := range map[string]struct {
		change string
		sent   int
	}{
		"still unpaid": {`SELECT 1`, 1},
		"archived":     {`UPDATE group_buys SET status = 'archived', archived_at = now()`, 0},
		"draft":        {`UPDATE group_buys SET status = 'draft'`, 0},
		"paid since":   {`INSERT INTO payments (id, order_id, method, amount, paid_at, status, recorded_by, created_at) SELECT gen_random_uuid(), id, 'cash', 100000, now(), 'pending', user_id, now() FROM orders`, 0},
	} {
		t.Run(name, func(t *testing.T) {
			sh, e := mailShop(t, 0)
			require.NoError(t, sh.db.Exec(`UPDATE group_buys SET payment_timing = 'at_delivery'`).Error)
			_, o := sh.ordered(t)
			e.confirm(t, o.UserID, "member@example.com")
			sh.remind(t)
			require.NoError(t, sh.db.Exec(c.change).Error)
			require.Equal(t, c.sent, e.send(t))
			if c.sent == 1 {
				assert.Equal(t, "「shop」有款項要補", e.mailer.calls[0].Subject)
				assert.Contains(t, e.mailer.calls[0].Body, "目前應補 "+twdOf(sh.payable(t, o.ID))+"。")
			}
		})
	}
}

// The people who run a group buy are told whether the button can work.
func TestRule_NT19_View(t *testing.T) {
	sh := newShop(t).mailing()
	ctx, _ := sh.ordered(t)
	reachable(t, sh.db)
	sh.remind(t)
	v, err := sh.svc.GetGroupBuy(sh.orgCtx, sh.gb.ID)
	require.NoError(t, err)
	assert.True(t, v.MailEnabled)
	require.NotNil(t, v.GroupBuy.UnpaidRemindedAt)
	v, err = sh.svc.GetGroupBuy(ctx, sh.gb.ID)
	require.NoError(t, err)
	assert.False(t, v.MailEnabled)
	assert.Nil(t, v.GroupBuy.UnpaidRemindedAt)
}

func TestRule_NT19_RemindUnpaidEvent(t *testing.T) {
	ev := newRegEnv(t, nil).mailing()
	e := newMailEnv(t, ev.db, ev.clk, 0)
	u, ctx := ev.member(t)
	e.confirm(t, u.ID, "member@example.com")
	reg := ev.register(t, ctx, seat(ev.items[0], 1))
	_, paidCtx := ev.member(t)
	_, err := ev.events.AddMyRegistrationPayment(paidCtx, ev.register(t, paidCtx, seat(ev.items[0], 1)).Registration.ID,
		ev.cash(100000))
	require.NoError(t, err)
	forgetReports(t, ev.db)
	ev.walkIn(t, "現場", seat(ev.items[0], 1))

	remindedAt := func() any {
		v, err := ev.events.GetEvent(ev.orgCtx, ev.evID)
		require.NoError(t, err)
		return v.Event.UnpaidRemindedAt
	}
	for name, c := range map[string]struct {
		ctx  context.Context
		id   string
		want error
	}{
		"signed out": {context.Background(), ev.evID, service.ErrUnauthorized},
		"a member":   {ctx, ev.evID, service.ErrPermissionDenied},
		"stranger":   {ev.strangerCtx, ev.evID, service.ErrPermissionDenied},
		"unknown id": {ev.orgCtx, fixtures.ID("no-such-event"), service.ErrNotFound},
	} {
		_, err := ev.events.RemindUnpaidEvent(c.ctx, c.id)
		assert.ErrorIs(t, err, c.want, name)
	}
	assert.Empty(t, outbox(t, ev.db))
	require.Nil(t, remindedAt())

	atomicNotice(t, ev.db, notify.KindAmountDueReminder, []string{u.ID}, remindedAt,
		func() error { _, err := ev.events.RemindUnpaidEvent(ev.orgCtx, ev.evID); return err })
	_, err = ev.events.RemindUnpaidEvent(ev.orgCtx, ev.evID)
	require.ErrorIs(t, err, service.ErrFailedPrecondition, "once a day")
	v, err := ev.events.GetEvent(ev.orgCtx, ev.evID)
	require.NoError(t, err)
	assert.True(t, v.MailEnabled)
	require.Equal(t, 1, e.send(t))
	assert.Equal(t, "「春季講座」有款項要補", e.mailer.calls[0].Subject)
	assert.Contains(t, e.mailer.calls[0].Body, siteOrigin+"/e/"+ev.evID+"\n")
	assert.Contains(t, e.mailer.calls[0].Body, "目前應補 "+twdOf(reg.Registration.Summary().Unreported())+"。")

	require.NoError(t, ev.db.Exec(`UPDATE events SET status = 'archived', archived_at = now(), unpaid_reminded_at = NULL WHERE id = ?`, ev.evID).Error)
	_, err = ev.events.RemindUnpaidEvent(ev.orgCtx, ev.evID)
	require.ErrorIs(t, err, service.ErrFailedPrecondition, "archived")
}

// Only those who can be mailed now are counted and recorded. When nobody who
// owes can be, the press is refused and the day is not used up.
func TestRule_NT19_OnlyTheReachable(t *testing.T) {
	cannot := map[string]string{
		"unconfirmed":  `UPDATE users SET email_confirmed_at = NULL WHERE id = ?`,
		"switched off": `UPDATE users SET notify_activity = false WHERE id = ?`,
		"suspended":    `UPDATE users SET suspended_at = now() WHERE id = ?`,
		"deleted": `UPDATE users SET deleted_at = now(), email = NULL, email_confirmed_at = NULL,
			notify_activity = false, notify_deadline = false WHERE id = ?`,
		"no address":    `UPDATE users SET email = '', email_confirmed_at = NULL WHERE id = ?`,
		"empty address": `UPDATE users SET email = '' WHERE id = ?`,
	}
	t.Run("group buy", func(t *testing.T) {
		sh := newShop(t).mailing()
		var out []string
		for _, change := range cannot {
			_, o := sh.ordered(t)
			require.NoError(t, sh.db.Exec(`UPDATE users SET email_confirmed_at = now() WHERE id = ?`, o.UserID).Error)
			require.NoError(t, sh.db.Exec(change, o.UserID).Error)
			out = append(out, o.UserID)
		}
		_, err := sh.svc.RemindUnpaidGroupBuy(sh.orgCtx, sh.gb.ID)
		require.ErrorIs(t, err, service.ErrFailedPrecondition)
		assert.ErrorContains(t, err, "還沒付清的人都收不到通知信")
		assert.Empty(t, outbox(t, sh.db))
		assert.Nil(t, sh.remindedAt(t))

		_, o := sh.ordered(t)
		require.NoError(t, sh.db.Exec(`UPDATE users SET email_confirmed_at = now() WHERE id = ?`, o.UserID).Error)
		assert.Equal(t, 1, sh.remind(t))
		assert.Equal(t, []string{o.UserID}, told(t, sh.db, notify.KindAmountDueReminder))
		assert.NotNil(t, sh.remindedAt(t))
		assert.Len(t, out, len(cannot))
	})
	t.Run("event", func(t *testing.T) {
		ev := newRegEnv(t, nil).mailing()
		u, ctx := ev.member(t)
		ev.register(t, ctx, seat(ev.items[0], 1))
		_, err := ev.events.RemindUnpaidEvent(ev.orgCtx, ev.evID)
		require.ErrorIs(t, err, service.ErrFailedPrecondition)
		assert.ErrorContains(t, err, "還沒付清的人都收不到通知信")
		assert.Empty(t, outbox(t, ev.db))
		v, err := ev.events.GetEvent(ev.orgCtx, ev.evID)
		require.NoError(t, err)
		assert.Nil(t, v.Event.UnpaidRemindedAt)

		reachable(t, ev.db)
		n, err := ev.events.RemindUnpaidEvent(ev.orgCtx, ev.evID)
		require.NoError(t, err)
		assert.Equal(t, 1, n)
		assert.Equal(t, []string{u.ID}, told(t, ev.db, notify.KindAmountDueReminder))
	})
}
