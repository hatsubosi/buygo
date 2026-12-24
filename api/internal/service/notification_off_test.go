package service_test

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/hatsubosi/buygo/api/internal/domain/groupbuy"
	"github.com/hatsubosi/buygo/api/internal/service"
)

// A site that sends no mail records nothing at any place that would.
func TestRule_NT08_MailOffAtEveryWritePoint(t *testing.T) {
	sh := newShop(t, withStoreLink(""))
	ctx, o := sh.ordered(t)
	_, stored := sh.buyer(t)
	s := sh.storeOrder(t, stored)
	sh.addPayment(t, ctx, o.ID, cash(1))
	cost := sh.addCost(t, costInput("100", groupbuy.SplitByAmount))
	sh.confirmShare(t, cost.ID)
	_, err := sh.svc.AddOrderAdjustment(sh.orgCtx, o.ID, "包材", 20)
	require.NoError(t, err)
	require.NoError(t, sh.db.Exec(`UPDATE product_specs SET price_final = 300 WHERE id = ?`, sh.s.ID).Error)
	_, err = sh.svc.RepriceOrders(sh.orgCtx, sh.gb.ID, false)
	require.NoError(t, err)
	require.NoError(t, sh.move(groupbuy.OrderItemStatusUnordered, groupbuy.OrderItemStatusArrivedDomestic,
		service.SpecLine{SpecID: sh.s.ID, Quantity: 1}))
	require.NoError(t, sh.orderLink(s.ID, "https://store.example/one"))
	require.NoError(t, sh.orderLink(s.ID, ""))
	require.NoError(t, sh.sharedLink(storeURL))
	assert.Empty(t, outbox(t, sh.db), "group buy writes")

	// The bundle writes: appointing, changing, ordering early, closing, the
	// job and a late write (BD-47, BD-48).
	f := newFigures(t, nil)
	f.appoint(t, f.p.ID, f.org.ID)
	mine := f.appoint(t, f.p.ID, f.other)
	_, err = f.changeOwner(asPreviewed(f.previewOwner(t, mine, f.owner), f.owner))
	require.NoError(t, err)
	_, err = f.early(f.seen())
	require.NoError(t, err)
	f.passDeadline(t)
	require.NotZero(t, f.job(t))
	require.Contains(t, f.fallen(t, mine), "A 220×1", "the box settled")
	assert.Empty(t, outbox(t, f.db), "bundle writes")

	closing := newFigures(t, nil)
	closing.to(t, groupbuy.GroupBuyStatusEnded)
	require.NotEmpty(t, closing.fallen(t, closing.id))
	assert.Empty(t, outbox(t, closing.db), "closing")

	e := newRegEnv(t, nil)
	u, mctx := e.member(t)
	reg := e.register(t, mctx, seat(e.items[0], 1))
	_, err = e.events.AddMyRegistrationPayment(mctx, reg.Registration.ID, e.cash(1))
	require.NoError(t, err)
	_, err = e.events.AdjustRegistration(e.orgCtx, service.AdjustRegistrationInput{EventID: e.evID, UserID: u.ID,
		Items: []service.RegistrationItemInput{seat(e.items[0], 1), seat(e.items[1], 1)}})
	require.NoError(t, err)
	assert.Empty(t, outbox(t, e.db), "registration writes")

	for _, k := range runKinds {
		t.Run(k.name, func(t *testing.T) {
			e := newEvEnv(t)
			id := k.create(t, e)
			f := favorites(t, e, e.org.ID, 1)
			require.NoError(t, k.add(e, e.orgCtx, id, f[0].ID))
			require.NoError(t, k.transfer(e, e.orgCtx, id, e.plain.ID))
			assert.Empty(t, outbox(t, e.db))
		})
	}
}
