package service_test

import (
	"context"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/hatsubosi/buygo/api/internal/domain/groupbuy"
	"github.com/hatsubosi/buygo/api/internal/domain/notify"
	"github.com/hatsubosi/buygo/api/internal/service"
)

// linkShop is a mailing shop in external-link mode with no link yet.
func linkShop(t *testing.T) *shop { return newShop(t, withStoreLink("")).mailing() }

func mailShopWith(t *testing.T, opts ...shopOption) (*shop, *mailEnv) {
	t.Helper()
	sh := newShop(t, opts...).mailing()
	return sh, newMailEnv(t, sh.db, sh.clk, 0)
}

func (sh *shop) sharedLink(url string) error {
	in := snackSettings("0.25", groupbuy.RoundingConfig{Method: groupbuy.RoundingMethodRound})
	in.Title = sh.gb.Title
	in.Payment = &service.PaymentSettingsInput{CashEnabled: true}
	in.PickupOptions = []service.PickupOptionInput{
		{Type: groupbuy.PickupTypeSelf},
		{Type: groupbuy.PickupTypeHome, Fee: 80},
		{Type: groupbuy.PickupTypeStore, Fee: 60, InfoMode: groupbuy.PickupInfoModeExternalLink, ExternalURL: url},
	}
	_, _, err := sh.svc.UpdateGroupBuy(sh.orgCtx, sh.gb.ID, in)
	return err
}

func (sh *shop) orderLink(orderID, url string) error {
	_, err := sh.svc.SetOrderPickup(sh.orgCtx, service.SetOrderPickupInput{OrderID: orderID, ExternalURL: &url})
	return err
}

func (sh *shop) storeOrder(t *testing.T, ctx context.Context) *groupbuy.Order {
	t.Helper()
	o := sh.save(t, ctx, sh.order(want(sh.s, 1))).Order
	sh.mustPick(t, ctx, o.ID, storePickup)
	return o
}

// The link of an order goes from none to one: the manager gives it, or moves
// the order to a store pickup that has one.
func TestRule_NT21_StoreLinkOfAnOrder(t *testing.T) {
	sh := linkShop(t)
	_, ctx := sh.buyer(t)
	o := sh.storeOrder(t, ctx)
	own := sh.storeOrder(t, sh.orgCtx)
	require.Empty(t, outbox(t, sh.db), "nothing to fill in yet")

	atomicNotice(t, sh.db, notify.KindStoreLink, []string{o.UserID},
		func() any { return sh.myOrder(t, ctx).PickupExternalURL },
		func() error { return sh.orderLink(o.ID, "https://store.example/one") })
	assert.Equal(t, o.ID, outbox(t, sh.db)[0].ContextID)

	require.NoError(t, sh.db.Exec(`DELETE FROM notifications`).Error)
	require.NoError(t, sh.orderLink(o.ID, "https://store.example/two"))
	require.NoError(t, sh.orderLink(o.ID, ""))
	require.NoError(t, sh.orderLink(own.ID, "https://store.example/mine"))
	assert.Empty(t, outbox(t, sh.db), "a link changed or taken away, and the manager's own")

	_, ctx2 := sh.buyer(t)
	self := sh.save(t, ctx2, sh.order(want(sh.m, 1))).Order
	require.NoError(t, sh.orderLink(self.ID, "https://store.example/later"))
	assert.Empty(t, outbox(t, sh.db), "a self pickup has no use for it")
	_, err := sh.svc.SetOrderPickup(sh.orgCtx, service.SetOrderPickupInput{OrderID: self.ID, Pickup: storePickup})
	require.NoError(t, err)
	assert.Equal(t, []string{self.UserID}, told(t, sh.db, notify.KindStoreLink))
}

// Setting the shared link tells every store order that had none.
func TestRule_NT21_StoreLinkOfTheGroupBuy(t *testing.T) {
	sh := linkShop(t)
	_, ctx := sh.buyer(t)
	o := sh.storeOrder(t, ctx)
	_, ctx2 := sh.buyer(t)
	o2 := sh.storeOrder(t, ctx2)
	_, ctx3 := sh.buyer(t)
	has := sh.storeOrder(t, ctx3)
	require.NoError(t, sh.orderLink(has.ID, "https://store.example/own"))
	_, ctx4 := sh.buyer(t)
	sh.save(t, ctx4, sh.order(want(sh.m, 1))) // self pickup
	sh.storeOrder(t, sh.orgCtx)
	require.NoError(t, sh.db.Exec(`DELETE FROM notifications`).Error)

	atomicNotice(t, sh.db, notify.KindStoreLink, []string{o.UserID, o2.UserID},
		func() any { return sh.myOrder(t, ctx).PickupExternalURL },
		func() error { return sh.sharedLink(storeURL) })

	require.NoError(t, sh.db.Exec(`DELETE FROM notifications`).Error)
	require.NoError(t, sh.sharedLink("https://store.example/moved"))
	require.NoError(t, sh.sharedLink(""))
	assert.Empty(t, outbox(t, sh.db))
}

func TestRule_NT21_StoreLinkLetter(t *testing.T) {
	sh, e := mailShopWith(t, withStoreLink(""))
	_, ctx := sh.buyer(t)
	o := sh.storeOrder(t, ctx)
	e.confirm(t, o.UserID, "member@example.com")
	require.NoError(t, sh.sharedLink(storeURL))
	sh.clk.Advance(notify.Delay)
	require.Equal(t, 1, e.send(t))
	m := e.mailer.calls[0]
	assert.Equal(t, "「shop」請填超商資料", m.Subject)
	assert.Contains(t, m.Body, "超商取貨連結已經有了。請到超商系統填寫取貨資料，填完到網站回報。\n")
	assert.Contains(t, m.Body, siteOrigin+"/g/"+sh.gb.ID+"/order\n")
	assert.NotContains(t, m.Body, storeURL)
}

func TestRule_NT21_StoreLinkCheckedWhenSent(t *testing.T) {
	for name, change := range map[string]string{
		"filled in since": `UPDATE orders SET pickup_external_done_at = now()`,
		"link gone":       `UPDATE pickup_options SET external_url = ''`,
		"moved":           `UPDATE orders SET pickup_type = 'self'`,
		"archived":        `UPDATE group_buys SET status = 'archived', archived_at = now()`,
	} {
		t.Run(name, func(t *testing.T) {
			sh, e := mailShopWith(t, withStoreLink(""))
			_, ctx := sh.buyer(t)
			o := sh.storeOrder(t, ctx)
			e.confirm(t, o.UserID, "member@example.com")
			require.NoError(t, sh.sharedLink(storeURL))
			require.NoError(t, sh.db.Exec(change).Error)
			sh.clk.Advance(notify.Delay)
			assert.Equal(t, 0, e.send(t))
			rows := outbox(t, sh.db)
			require.Len(t, rows, 1)
			assert.Equal(t, "skipped", rows[0].Outcome)
		})
	}
}
