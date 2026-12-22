package service_test

import (
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/hatsubosi/buygo/api/internal/domain/groupbuy"
	"github.com/hatsubosi/buygo/api/internal/domain/notify"
	"github.com/hatsubosi/buygo/api/internal/service"
)

func (sh *shop) move(from, to groupbuy.OrderItemStatus, lines ...service.SpecLine) error {
	_, err := sh.svc.AdvanceStatus(sh.orgCtx, sh.advanceInput(from, to, lines...))
	return err
}

func (sh *shop) arrive(t *testing.T, lines ...service.SpecLine) {
	t.Helper()
	require.NoError(t, sh.move(groupbuy.OrderItemStatusUnordered, groupbuy.OrderItemStatusArrivedDomestic, lines...))
}

// One row for each order pieces of which really arrived, however many specs
// of it moved; no other step tells anyone.
func TestRule_NT20_Arrived(t *testing.T) {
	sh := newShop(t).mailing()
	_, ctx := sh.buyer(t)
	both := sh.save(t, ctx, sh.order(want(sh.s, 1), want(sh.m, 1))).Order
	sh.clk.Advance(time.Minute)
	_, first := sh.ordered(t)
	sh.clk.Advance(time.Minute)
	_, late := sh.ordered(t) // not reached: three pieces of s arrive below
	own := sh.save(t, sh.orgCtx, sh.order(want(sh.m, 1))).Order

	require.NoError(t, sh.move(groupbuy.OrderItemStatusUnordered, groupbuy.OrderItemStatusOrdered,
		service.SpecLine{SpecID: sh.s.ID, Quantity: 2}))
	require.NoError(t, sh.move(groupbuy.OrderItemStatusOrdered, groupbuy.OrderItemStatusArrivedOverseas,
		service.SpecLine{SpecID: sh.s.ID, Quantity: 2}))
	assert.Empty(t, outbox(t, sh.db), "the other steps tell nobody")
	require.NoError(t, sh.db.Exec(`UPDATE order_items SET status = 'unordered'`).Error)

	seen, err := sh.svc.PreviewAdvance(sh.orgCtx, sh.advanceInput(groupbuy.OrderItemStatusUnordered,
		groupbuy.OrderItemStatusArrivedDomestic, service.SpecLine{SpecID: sh.m.ID, Quantity: 2}))
	require.NoError(t, err, "a preview with mail on")
	assert.NotEmpty(t, seen)
	assert.Empty(t, outbox(t, sh.db), "a preview tells nobody")

	atomicNotice(t, sh.db, notify.KindArrived, []string{both.UserID, first.UserID},
		func() any {
			var n int
			require.NoError(t, sh.db.Raw(`SELECT count(*) FROM order_items WHERE status = 'arrived_domestic'`).Scan(&n).Error)
			return n
		},
		func() error {
			return sh.move(groupbuy.OrderItemStatusUnordered, groupbuy.OrderItemStatusArrivedDomestic,
				service.SpecLine{SpecID: sh.s.ID, Quantity: 2}, service.SpecLine{SpecID: sh.m.ID, Quantity: 2})
		})
	rows := outbox(t, sh.db)
	require.Len(t, rows, 2, "one for each order, and none for the manager's own")
	for _, r := range rows {
		assert.Equal(t, r.SubjectID, r.ContextID, "a letter for each order")
		assert.NotContains(t, []string{late.ID, own.ID}, r.SubjectID)
	}
}

func TestRule_NT20_ArrivedLetter(t *testing.T) {
	sh, e := mailShop(t, 0)
	require.NoError(t, sh.db.Exec(`UPDATE group_buys SET payment_timing = 'at_delivery'`).Error)
	ctx, o := sh.ordered(t)
	e.confirm(t, o.UserID, "member@example.com")
	sh.addPayment(t, ctx, o.ID, cash(1))
	sh.arrive(t, service.SpecLine{SpecID: sh.s.ID, Quantity: 1})
	sh.clk.Advance(notify.Delay)
	require.Equal(t, 1, e.send(t))
	m := e.mailer.calls[0]
	assert.Equal(t, "「shop」商品到貨了", m.Subject)
	assert.Contains(t, m.Body, "有商品到貨，可以取貨了。\n目前應補 "+twdOf(sh.payable(t, o.ID)-1)+"。付完請到網站回報。\n")
	assert.Contains(t, m.Body, siteOrigin+"/g/"+sh.gb.ID+"/order\n")
}

// Paid in full, the letter says nothing about money; with a cost share in the
// same letter the amount is said once.
func TestRule_NT20_ArrivedLetterAmount(t *testing.T) {
	sh, e := mailShop(t, 0)
	ctx, o := sh.ordered(t)
	e.confirm(t, o.UserID, "member@example.com")
	sh.addPayment(t, ctx, o.ID, cash(sh.payable(t, o.ID)))
	sh.arrive(t, service.SpecLine{SpecID: sh.s.ID, Quantity: 1})
	sh.clk.Advance(notify.Delay)
	require.Equal(t, 1, e.send(t))
	assert.NotContains(t, e.mailer.calls[0].Body, "應補")

	_, err := sh.svc.AddOrderAdjustment(sh.orgCtx, o.ID, "包材", 20)
	require.NoError(t, err)
	require.NoError(t, sh.db.Exec(`UPDATE order_items SET status = 'unordered'`).Error)
	sh.arrive(t, service.SpecLine{SpecID: sh.s.ID, Quantity: 1})
	sh.clk.Advance(notify.Delay)
	require.Equal(t, 1, e.send(t), "one letter: both rows are about this order")
	m := e.mailer.calls[1]
	assert.Equal(t, "「shop」有 2 件事", m.Subject)
	assert.Equal(t, 1, strings.Count(m.Body, "目前應補"), m.Body)
}

func TestRule_NT20_ArrivedCheckedWhenSent(t *testing.T) {
	for name, change := range map[string]string{
		"delivered since": `UPDATE order_items SET status = 'delivered'`,
		"failed since":    `UPDATE order_items SET status = 'failed'`,
		"archived":        `UPDATE group_buys SET status = 'archived', archived_at = now()`,
	} {
		t.Run(name, func(t *testing.T) {
			sh, e := mailShop(t, 0)
			_, o := sh.ordered(t)
			e.confirm(t, o.UserID, "member@example.com")
			sh.arrive(t, service.SpecLine{SpecID: sh.s.ID, Quantity: 1})
			require.NoError(t, sh.db.Exec(change).Error)
			sh.clk.Advance(notify.Delay)
			assert.Equal(t, 0, e.send(t))
			assert.Equal(t, "skipped", outbox(t, sh.db)[0].Outcome)
		})
	}
}
