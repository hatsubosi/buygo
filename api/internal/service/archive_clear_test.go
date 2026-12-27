package service_test

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"

	"github.com/hatsubosi/buygo/api/internal/domain/groupbuy"
	"github.com/hatsubosi/buygo/api/internal/domain/lifecycle"
	"github.com/hatsubosi/buygo/api/internal/domain/payment"
	"github.com/hatsubosi/buygo/api/internal/service"
	"github.com/hatsubosi/buygo/api/internal/testutil/fixtures"
	"github.com/hatsubosi/buygo/api/internal/testutil/orderrow"
	"github.com/hatsubosi/buygo/api/internal/testutil/pgtest"
)

const keepFor = 90 * 24 * time.Hour

// rowsJSON is every row of sql as one JSON text, so a comparison covers every
// column the table has, also those added later.
func rowsJSON(t *testing.T, db *gorm.DB, sql string, args ...any) string {
	t.Helper()
	var out string
	require.NoError(t, db.Raw(sql, args...).Scan(&out).Error)
	return out
}

const (
	ordersJSON = `SELECT COALESCE(jsonb_agg(to_jsonb(o) ORDER BY o.id), '[]')::text FROM orders o WHERE o.group_buy_id = ?`
	// ordersCleared is what ordersJSON must become: the same but three NULLs.
	ordersCleared = `SELECT jsonb_agg(to_jsonb(o) || '{"recipient_name": null, "recipient_phone": null, "address": null}' ORDER BY o.id)::text
		FROM orders o WHERE o.group_buy_id = ?`
	itemsJSON = `SELECT jsonb_agg(to_jsonb(i) ORDER BY i.id)::text FROM order_items i JOIN orders o ON o.id = i.order_id WHERE o.group_buy_id = ?`

	orderPayJSON    = `SELECT jsonb_agg(to_jsonb(p) ORDER BY p.id)::text FROM payments p JOIN orders o ON o.id = p.order_id WHERE o.group_buy_id = ?`
	orderPayCleared = `SELECT jsonb_agg(to_jsonb(p) || '{"account_last5": null}' ORDER BY p.id)::text
		FROM payments p JOIN orders o ON o.id = p.order_id WHERE o.group_buy_id = ?`
)

// filled is the shop with a home, a store and a self-pickup order, and
// transfer and cash payments in every status. It returns the home order's
// owner's context and ID.
func (sh *shop) filled(t *testing.T) (context.Context, string) {
	t.Helper()
	home, homeCtx := sh.buyer(t)
	in := sh.order(want(sh.s, 2))
	in.Pickup = &service.PickupInput{Type: groupbuy.PickupTypeHome, RecipientName: "王小明", RecipientPhone: "0912345678", Address: "台北市中山區 1 號"}
	in.Contact.Note = "請放管理室"
	v, _, err := sh.svc.SaveMyOrder(homeCtx, in)
	require.NoError(t, err)
	homeID := v.Order.ID

	_, storeCtx := sh.buyer(t)
	in = sh.order(want(sh.m, 1))
	in.Pickup = &service.PickupInput{Type: groupbuy.PickupTypeStore, RecipientName: "陳小美", RecipientPhone: "0987654321", StoreBrand: "7-ELEVEN", StoreName: "松江門市"}
	_, _, err = sh.svc.SaveMyOrder(storeCtx, in)
	require.NoError(t, err)
	_, selfCtx := sh.buyer(t)
	_, _, err = sh.svc.SaveMyOrder(selfCtx, sh.order(want(sh.m, 1)))
	require.NoError(t, err)

	for i, st := range []string{orderrow.PaymentPending, orderrow.PaymentConfirmed, orderrow.PaymentRejected} {
		fixtures.Payment(t, sh.db, sh.gb.ID+"-transfer-"+st, fixtures.PaymentRow{OrderID: homeID, Status: st, Method: orderrow.MethodTransfer,
			AccountLast5: "4021" + string(rune('0'+i)), Amount: 10, RecordedBy: home.ID})
	}
	fixtures.Payment(t, sh.db, sh.gb.ID+"-cash", fixtures.PaymentRow{OrderID: homeID, Amount: 5, RecordedBy: home.ID})
	return homeCtx, homeID
}

func (sh *shop) to(t *testing.T, st groupbuy.GroupBuyStatus) {
	t.Helper()
	_, err := sh.svc.UpdateGroupBuyStatus(sh.orgCtx, sh.gb.ID, st, nil, false)
	require.NoError(t, err)
}

func (sh *shop) clear(t *testing.T) int64 {
	t.Helper()
	n, err := sh.svc.ClearArchivedPersonalData(context.Background(), sh.clk.Now())
	require.NoError(t, err)
	return n
}

// personalData counts what is left of it on the shop's orders and payments.
func (sh *shop) personalData(t *testing.T) int {
	t.Helper()
	var n int
	require.NoError(t, sh.db.Raw(`SELECT
		(SELECT count(recipient_name) + count(recipient_phone) + count(address) FROM orders WHERE group_buy_id = @id) +
		(SELECT count(p.account_last5) FROM payments p JOIN orders o ON o.id = p.order_id WHERE o.group_buy_id = @id)`,
		map[string]any{"id": sh.gb.ID}).Scan(&n).Error)
	return n
}

const filledData = 5 + 3 // home 3, store 2, three transfers

func TestRule_GB22_ArchivedPersonalDataClearedAfter90Days(t *testing.T) {
	pgtest.FailOnDeadlock(t, pgtest.New(t))
	t.Run("not a second early; then only the personal data goes, once", func(t *testing.T) {
		sh := newShop(t)
		sh.filled(t)
		other := newShopIn(t, sh.db, "never-archived")
		other.filled(t)
		other.to(t, groupbuy.GroupBuyStatusEnded)
		sh.to(t, groupbuy.GroupBuyStatusArchived)
		require.Equal(t, filledData, sh.personalData(t))

		id := sh.gb.ID
		orders, items, pays := rowsJSON(t, sh.db, ordersJSON, id), rowsJSON(t, sh.db, itemsJSON, id), rowsJSON(t, sh.db, orderPayJSON, id)
		wantOrders, wantPays := rowsJSON(t, sh.db, ordersCleared, id), rowsJSON(t, sh.db, orderPayCleared, id)
		otherOrders, otherPays := rowsJSON(t, sh.db, ordersJSON, other.gb.ID), rowsJSON(t, sh.db, orderPayJSON, other.gb.ID)

		sh.clk.Advance(keepFor - time.Second)
		assert.Zero(t, sh.clear(t), "one second short of 90 days")
		assert.Equal(t, orders, rowsJSON(t, sh.db, ordersJSON, id))
		assert.Equal(t, pays, rowsJSON(t, sh.db, orderPayJSON, id))

		sh.clk.Advance(time.Second)
		assert.EqualValues(t, 1, sh.clear(t), "90 days exactly")
		assert.Zero(t, sh.personalData(t))
		assert.Equal(t, wantOrders, rowsJSON(t, sh.db, ordersJSON, id), "every other order column is as it was")
		assert.Equal(t, wantPays, rowsJSON(t, sh.db, orderPayJSON, id), "every other payment column is as it was")
		assert.Equal(t, items, rowsJSON(t, sh.db, itemsJSON, id))

		assert.Zero(t, sh.clear(t), "a second run finds nothing")
		assert.Equal(t, wantOrders, rowsJSON(t, sh.db, ordersJSON, id))
		assert.Equal(t, wantPays, rowsJSON(t, sh.db, orderPayJSON, id))

		sh.clk.Advance(10 * keepFor)
		assert.Zero(t, sh.clear(t))
		assert.Equal(t, otherOrders, rowsJSON(t, sh.db, ordersJSON, other.gb.ID), "one that is not archived is left alone")
		assert.Equal(t, otherPays, rowsJSON(t, sh.db, orderPayJSON, other.gb.ID))
	})

	t.Run("restoring stops the count, archiving again starts it over", func(t *testing.T) {
		sh := newShop(t)
		sh.filled(t)
		sh.to(t, groupbuy.GroupBuyStatusArchived)
		sh.clk.Advance(keepFor - time.Hour)
		sh.to(t, groupbuy.GroupBuyStatusEnded)
		sh.clk.Advance(keepFor)
		assert.Zero(t, sh.clear(t), "restored")

		sh.to(t, groupbuy.GroupBuyStatusArchived)
		assert.Zero(t, sh.clear(t), "archived again just now")
		sh.clk.Advance(keepFor - time.Second)
		assert.Zero(t, sh.clear(t))
		assert.Equal(t, filledData, sh.personalData(t))
		sh.clk.Advance(time.Second)
		assert.EqualValues(t, 1, sh.clear(t))
		assert.Zero(t, sh.personalData(t))
	})

	t.Run("a payment reported after the clearing is cleared by the next run", func(t *testing.T) {
		sh := newShop(t)
		_, orderID := sh.filled(t)
		sh.to(t, groupbuy.GroupBuyStatusArchived)
		sh.clk.Advance(keepFor)
		require.EqualValues(t, 1, sh.clear(t))
		fixtures.Payment(t, sh.db, "late", fixtures.PaymentRow{OrderID: orderID, Method: orderrow.MethodTransfer, AccountLast5: "12345", Amount: 10, RecordedBy: sh.org.ID})
		assert.EqualValues(t, 1, sh.clear(t))
		assert.Zero(t, sh.personalData(t))
	})

	t.Run("one being restored at the same time keeps its data", func(t *testing.T) {
		sh := newShop(t)
		sh.filled(t)
		sh.to(t, groupbuy.GroupBuyStatusArchived)
		sh.clk.Advance(keepFor)

		tx := sh.db.Begin()
		require.NoError(t, tx.Error)
		defer tx.Rollback()
		require.NoError(t, tx.Exec(`UPDATE group_buys SET status = 'closed', archived_at = NULL WHERE id = ?`, sh.gb.ID).Error)
		type result struct {
			n   int64
			err error
		}
		done := make(chan result, 1)
		go func() {
			n, err := sh.svc.ClearArchivedPersonalData(context.Background(), sh.clk.Now())
			done <- result{n, err}
		}()
		require.Eventually(t, func() bool {
			var waiting int
			return sh.db.Raw(`SELECT count(*) FROM pg_locks l JOIN pg_stat_activity a USING (pid)
				WHERE NOT l.granted AND a.datname = current_database()`).Scan(&waiting).Error == nil && waiting > 0
		}, 5*time.Second, 10*time.Millisecond, "the clearing waits for the restore")
		require.NoError(t, tx.Commit().Error)
		got := <-done
		require.NoError(t, got.err)
		assert.Zero(t, got.n)
		assert.Equal(t, filledData, sh.personalData(t))
	})

	t.Run("a restored order still reads and works", func(t *testing.T) {
		sh := newShop(t, func(in *service.GroupBuySettingsInput) { in.Payment.TransferEnabled = true })
		homeCtx, orderID := sh.filled(t)
		sh.to(t, groupbuy.GroupBuyStatusArchived)
		sh.clk.Advance(keepFor)
		require.EqualValues(t, 1, sh.clear(t))
		sh.to(t, groupbuy.GroupBuyStatusEnded)

		v, err := sh.svc.GetOrder(sh.orgCtx, orderID)
		require.NoError(t, err)
		assert.Equal(t, groupbuy.PickupTypeHome, v.Order.PickupType)
		assert.EqualValues(t, 80, v.Order.ShippingFee)
		_, err = sh.svc.ConfirmPayment(sh.orgCtx, fixtures.ID(sh.gb.ID+"-transfer-rejected"), 10)
		require.NoError(t, err, "a transfer without its digits can still be confirmed")

		// Editing a pending one asks for the digits again.
		pending, paidAt := fixtures.ID(sh.gb.ID+"-transfer-pending"), sh.clk.Now().Add(-time.Hour)
		edit := service.PaymentInput{Method: payment.MethodTransfer, Amount: 20, PaidAt: &paidAt}
		_, err = sh.svc.UpdateMyPayment(homeCtx, pending, edit)
		require.ErrorIs(t, err, service.ErrInvalidArgument)
		edit.AccountLast5 = "12345"
		_, err = sh.svc.UpdateMyPayment(homeCtx, pending, edit)
		require.NoError(t, err)

		// Reopened, the member may change the items without choosing a pickup again.
		sh.to(t, groupbuy.GroupBuyStatusActive)
		v, _, err = sh.svc.SaveMyOrder(homeCtx, sh.change(want(sh.s, 3)))
		require.NoError(t, err)
		assert.Equal(t, groupbuy.PickupTypeHome, v.Order.PickupType)
		assert.EqualValues(t, 80, v.Order.ShippingFee)

		v, err = sh.svc.SetOrderPickup(sh.orgCtx, service.SetOrderPickupInput{OrderID: orderID, Pickup: &service.PickupInput{
			Type: groupbuy.PickupTypeHome, RecipientName: "王小明", RecipientPhone: "0912345678", Address: "主辦人填的"}})
		require.NoError(t, err)
		assert.Equal(t, "主辦人填的", v.Order.Address)

		_, err = sh.svc.UpdateMyPickup(homeCtx, service.UpdateMyPickupInput{OrderID: orderID, Pickup: &service.PickupInput{Type: groupbuy.PickupTypeHome}})
		require.Error(t, err, "the same type still needs its fields")
		v, err = sh.svc.UpdateMyPickup(homeCtx, service.UpdateMyPickupInput{OrderID: orderID, Pickup: &service.PickupInput{Type: groupbuy.PickupTypeHome,
			RecipientName: "王小明", RecipientPhone: "0912345678", Address: "新地址"}})
		require.NoError(t, err)
		assert.Equal(t, "新地址", v.Order.Address)
		assert.EqualValues(t, 80, v.Order.ShippingFee)
	})
}

func TestRule_EV04_ArchivedAccountDigitsClearedAfter90Days(t *testing.T) {
	const (
		regsJSON = `SELECT jsonb_agg(to_jsonb(r) ORDER BY r.id)::text FROM registrations r WHERE r.event_id = ?`
		payJSON  = `SELECT jsonb_agg(to_jsonb(p) ORDER BY p.id)::text FROM payments p JOIN registrations r ON r.id = p.registration_id WHERE r.event_id = ?`
		cleared  = `SELECT jsonb_agg(to_jsonb(p) || '{"account_last5": null}' ORDER BY p.id)::text
			FROM payments p JOIN registrations r ON r.id = p.registration_id WHERE r.event_id = ?`
	)
	e := newRegEnv(t, nil)
	u, ctx := e.member(t)
	// Another event, never archived, with a transfer of its own.
	otherID := e.createEvent(t, nil).Event.ID
	fixtures.RegistrationPayment(t, e.db, "other-ev", fixtures.Registration(t, e.db, "other-reg", otherID, u.ID), fixtures.PaymentRow{
		Method: orderrow.MethodTransfer, AccountLast5: "55555", Amount: 10, RecordedBy: u.ID})
	otherPays := rowsJSON(t, e.db, payJSON, otherID)
	reg := e.register(t, ctx, seat(e.items[0], 1)).Registration
	for i, st := range []string{orderrow.PaymentPending, orderrow.PaymentConfirmed} {
		fixtures.RegistrationPayment(t, e.db, "ev-"+st, reg.ID, fixtures.PaymentRow{Status: st, Method: orderrow.MethodTransfer,
			AccountLast5: "4021" + string(rune('0'+i)), Amount: 10, RecordedBy: u.ID})
	}
	rejected := fixtures.RegistrationPayment(t, e.db, "ev-rejected", reg.ID, fixtures.PaymentRow{Status: orderrow.PaymentRejected,
		Method: orderrow.MethodTransfer, AccountLast5: "40219", Amount: 10, RecordedBy: u.ID})
	require.NoError(t, e.db.Exec(`UPDATE payments SET reject_reason = '金額不符' WHERE id = ?`, rejected).Error)
	to := func(st lifecycle.Status) {
		t.Helper()
		_, err := e.events.UpdateEventStatus(e.orgCtx, e.evID, st, nil, false)
		require.NoError(t, err)
	}
	clear := func() int64 {
		t.Helper()
		n, err := e.svc.ClearArchivedPersonalData(context.Background(), e.clk.Now())
		require.NoError(t, err)
		return n
	}

	regs, pays := rowsJSON(t, e.db, regsJSON, e.evID), rowsJSON(t, e.db, payJSON, e.evID)
	wantPays := rowsJSON(t, e.db, cleared, e.evID)
	require.NotEqual(t, pays, wantPays)

	e.clk.Advance(2 * keepFor)
	assert.Zero(t, clear(), "open")
	to(lifecycle.Archived)
	e.clk.Advance(keepFor - time.Second)
	assert.Zero(t, clear(), "one second short")
	to(lifecycle.Closed)
	e.clk.Advance(keepFor)
	assert.Zero(t, clear(), "restored")
	to(lifecycle.Archived)
	e.clk.Advance(keepFor - time.Second)
	assert.Zero(t, clear(), "counted from the second archiving")
	assert.Equal(t, pays, rowsJSON(t, e.db, payJSON, e.evID))

	e.clk.Advance(time.Second)
	assert.EqualValues(t, 1, clear())
	assert.Equal(t, wantPays, rowsJSON(t, e.db, payJSON, e.evID), "only the digits go")
	var reason string
	require.NoError(t, e.db.Raw(`SELECT COALESCE(reject_reason, '') FROM payments WHERE id = ?`, rejected).Scan(&reason).Error)
	assert.Equal(t, "金額不符", reason, "a rejected payment keeps its reason")
	assert.Equal(t, regs, rowsJSON(t, e.db, regsJSON, e.evID))
	assert.Zero(t, clear(), "a second run finds nothing")
	assert.Equal(t, otherPays, rowsJSON(t, e.db, payJSON, otherID), "another event is left alone")
}

// One group buy that cannot be cleared is reported and tried again by the
// next run; the others are cleared all the same (A-13b).
func TestClearArchivedPersonalData_OneFailureDoesNotStopTheOthers(t *testing.T) {
	first := newShop(t)
	second := newShopIn(t, first.db, "second")
	if second.gb.ID < first.gb.ID { // they are cleared by ID; the first one fails
		first, second = second, first
	}
	for _, sh := range []*shop{first, second} {
		sh.filled(t)
		sh.to(t, groupbuy.GroupBuyStatusArchived)
	}
	db := first.db
	// The database outlives the test; the trigger goes with its function.
	t.Cleanup(func() { assert.NoError(t, db.Exec(`DROP FUNCTION IF EXISTS refuse CASCADE`).Error) })
	require.NoError(t, db.Exec(`CREATE FUNCTION refuse() RETURNS trigger LANGUAGE plpgsql AS $$ BEGIN RAISE EXCEPTION 'refused'; END $$`).Error)
	require.NoError(t, db.Exec(`CREATE TRIGGER refuse BEFORE UPDATE ON payments FOR EACH ROW
		WHEN (OLD.order_id IN ('`+firstOrder(t, first)+`')) EXECUTE FUNCTION refuse()`).Error)

	n, err := first.svc.ClearArchivedPersonalData(context.Background(), first.clk.Now().Add(keepFor))
	require.ErrorContains(t, err, first.gb.ID)
	assert.EqualValues(t, 1, n)
	assert.Equal(t, filledData, first.personalData(t), "nothing of it is half cleared")
	assert.Zero(t, second.personalData(t))

	require.NoError(t, db.Exec(`DROP TRIGGER refuse ON payments`).Error)
	n, err = first.svc.ClearArchivedPersonalData(context.Background(), first.clk.Now().Add(keepFor))
	require.NoError(t, err)
	assert.EqualValues(t, 1, n)
	assert.Zero(t, first.personalData(t))
}

// firstOrder is the order of the shop that has payments.
func firstOrder(t *testing.T, sh *shop) string {
	t.Helper()
	var id string
	require.NoError(t, sh.db.Raw(`SELECT DISTINCT p.order_id FROM payments p JOIN orders o ON o.id = p.order_id WHERE o.group_buy_id = ?`, sh.gb.ID).Scan(&id).Error)
	return id
}
