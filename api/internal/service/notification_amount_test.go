package service_test

import (
	"context"
	"fmt"
	"strconv"
	"strings"
	"sync"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"

	"github.com/hatsubosi/buygo/api/internal/domain/groupbuy"
	"github.com/hatsubosi/buygo/api/internal/domain/notify"
	"github.com/hatsubosi/buygo/api/internal/service"
)

// told is who the outbox has a row of kind for.
func told(t *testing.T, db *gorm.DB, kind notify.Kind) []string {
	t.Helper()
	var ids []string
	require.NoError(t, db.Raw(`SELECT user_id::text FROM notifications WHERE kind = ? ORDER BY user_id`, string(kind)).Scan(&ids).Error)
	return ids
}

// refuseNotices makes every transaction that wrote to the outbox roll back at
// its commit, so what was written with it must be gone too.
func refuseNotices(t *testing.T, db *gorm.DB) (restore func()) {
	t.Helper()
	for _, sql := range []string{
		`CREATE FUNCTION refuse_notice() RETURNS trigger LANGUAGE plpgsql AS $$ BEGIN RAISE EXCEPTION 'no notice'; END $$`,
		`CREATE CONSTRAINT TRIGGER refuse_notice AFTER INSERT ON notifications DEFERRABLE INITIALLY DEFERRED
			FOR EACH ROW EXECUTE FUNCTION refuse_notice()`,
	} {
		require.NoError(t, db.Exec(sql).Error)
	}
	return func() {
		require.NoError(t, db.Exec(`DROP TRIGGER refuse_notice ON notifications`).Error)
		require.NoError(t, db.Exec(`DROP FUNCTION refuse_notice()`).Error)
	}
}

// statementLog records every statement run on db from now on.
func statementLog(t *testing.T, db *gorm.DB) func() []string {
	t.Helper()
	var mu sync.Mutex
	var log []string
	record := func(tx *gorm.DB) {
		mu.Lock()
		defer mu.Unlock()
		log = append(log, tx.Statement.SQL.String())
	}
	require.NoError(t, db.Callback().Query().After("gorm:query").Register("test:log_query", record))
	require.NoError(t, db.Callback().Raw().After("gorm:raw").Register("test:log_raw", record))
	require.NoError(t, db.Callback().Row().After("gorm:row").Register("test:log_row", record))
	require.NoError(t, db.Callback().Create().After("gorm:create").Register("test:log_create", record))
	require.NoError(t, db.Callback().Update().After("gorm:update").Register("test:log_update", record))
	require.NoError(t, db.Callback().Delete().After("gorm:delete").Register("test:log_delete", record))
	return func() []string {
		mu.Lock()
		defer mu.Unlock()
		return append([]string(nil), log...)
	}
}

// requireOutboxLast asserts that nothing after the outbox write of the
// statements takes a lock or writes.
func requireOutboxLast(t *testing.T, statements []string) {
	t.Helper()
	at := -1
	for i, s := range statements {
		if strings.Contains(s, "INSERT INTO notifications") {
			at = i
		}
	}
	require.GreaterOrEqual(t, at, 0, "the write recorded nothing")
	for _, s := range statements[at+1:] {
		up := strings.ToUpper(strings.TrimSpace(s))
		assert.True(t, strings.HasPrefix(up, "SELECT"), "after the outbox: %s", s)
		assert.NotContains(t, up, " FOR ", "a lock after the outbox: %s", s)
	}
}

// onlyWithItsWrite refuses an outbox row written by a transaction that wrote
// nothing else before it: a notice recorded on its own connection could stand
// while the write it tells of is rolled back. A refused commit alone does not
// show that, as it fails the write either way.
func onlyWithItsWrite(t *testing.T, db *gorm.DB) (restore func()) {
	t.Helper()
	var tables []string
	require.NoError(t, db.Raw(`SELECT tablename FROM pg_tables WHERE schemaname = 'public' AND tablename <> 'notifications'`).Scan(&tables).Error)
	sqls := []string{
		`CREATE FUNCTION mark_write() RETURNS trigger LANGUAGE plpgsql AS
			$$ BEGIN PERFORM set_config('test.wrote', 'yes', true); RETURN NULL; END $$`,
		`CREATE FUNCTION refuse_alone() RETURNS trigger LANGUAGE plpgsql AS $$ BEGIN
			IF current_setting('test.wrote', true) IS DISTINCT FROM 'yes' THEN RAISE EXCEPTION 'a notice on its own'; END IF;
			RETURN NULL; END $$`,
		`CREATE TRIGGER refuse_alone BEFORE INSERT ON notifications FOR EACH STATEMENT EXECUTE FUNCTION refuse_alone()`,
	}
	for _, table := range tables {
		sqls = append(sqls, `CREATE TRIGGER mark_write AFTER INSERT OR UPDATE OR DELETE ON "`+table+`"
			FOR EACH ROW EXECUTE FUNCTION mark_write()`)
	}
	for _, sql := range sqls {
		require.NoError(t, db.Exec(sql).Error)
	}
	restore = func() {
		require.NoError(t, db.Exec(`DROP FUNCTION IF EXISTS mark_write() CASCADE`).Error)
		require.NoError(t, db.Exec(`DROP FUNCTION IF EXISTS refuse_alone() CASCADE`).Error)
	}
	t.Cleanup(restore)
	return restore
}

// atomicNotice checks one write point: its rows go with it in one
// transaction, last.
func atomicNotice(t *testing.T, db *gorm.DB, kind notify.Kind, to []string, state func() any, write func() error) {
	t.Helper()
	before := state()
	restore := refuseNotices(t, db)
	require.Error(t, write())
	restore()
	assert.Equal(t, before, state(), "the write stood although its notice was refused")
	assert.Empty(t, told(t, db, kind))

	restore = onlyWithItsWrite(t, db)
	log := statementLog(t, db)
	require.NoError(t, write())
	requireOutboxLast(t, log())
	restore()
	assert.ElementsMatch(t, to, told(t, db, kind))
}

// Every write that raises what an order owes records it for the member, in
// the same transaction.
func TestRule_NT17_AmountRose(t *testing.T) {
	for name, c := range map[string]func(t *testing.T, sh *shop, orderID, userID string) func() error{
		"confirm a cost share": func(t *testing.T, sh *shop, _, _ string) func() error {
			cost := sh.addCost(t, costInput("100", groupbuy.SplitByAmount))
			return func() error { _, err := sh.svc.ConfirmCostShare(sh.orgCtx, cost.ID); return err }
		},
		"reprice": func(t *testing.T, sh *shop, _, _ string) func() error {
			require.NoError(t, sh.db.Exec(`UPDATE product_specs SET price_final = 30 WHERE id = ?`, sh.s.ID).Error)
			return func() error { _, err := sh.svc.RepriceOrders(sh.orgCtx, sh.gb.ID, false); return err }
		},
		"add a charge": func(t *testing.T, sh *shop, orderID, _ string) func() error {
			return func() error { _, err := sh.svc.AddOrderAdjustment(sh.orgCtx, orderID, "包材", 20); return err }
		},
		"raise a charge": func(t *testing.T, sh *shop, orderID, _ string) func() error {
			v, err := sh.svc.AddOrderAdjustment(sh.orgCtx, orderID, "包材", 5)
			require.NoError(t, err)
			require.NoError(t, sh.db.Exec(`DELETE FROM notifications`).Error)
			return func() error {
				_, err := sh.svc.UpdateOrderAdjustment(sh.orgCtx, v.Order.Adjustments[0].ID, "包材", 25)
				return err
			}
		},
		"delete a discount": func(t *testing.T, sh *shop, orderID, _ string) func() error {
			v, err := sh.svc.AddOrderAdjustment(sh.orgCtx, orderID, "折扣", -5)
			require.NoError(t, err)
			return func() error { _, err := sh.svc.DeleteOrderAdjustment(sh.orgCtx, v.Order.Adjustments[0].ID); return err }
		},
		"a manager adds pieces": func(t *testing.T, sh *shop, _, userID string) func() error {
			return func() error {
				_, _, err := sh.svc.AdjustOrder(sh.orgCtx, service.AdjustOrderInput{GroupBuyID: sh.gb.ID, UserID: userID,
					Items: []service.DesiredQuantity{want(sh.s, 3)}})
				return err
			}
		},
		"a manager sets a paid pickup": func(t *testing.T, sh *shop, orderID, _ string) func() error {
			return func() error {
				_, err := sh.svc.SetOrderPickup(sh.orgCtx, service.SetOrderPickupInput{OrderID: orderID, Pickup: homePickup})
				return err
			}
		},
	} {
		t.Run(name, func(t *testing.T) {
			sh := newShop(t).mailing()
			_, o := sh.ordered(t)
			write := c(t, sh, o.ID, o.UserID)
			atomicNotice(t, sh.db, notify.KindAmountDue, []string{o.UserID},
				func() any { return sh.payable(t, o.ID) }, write)
			rows := outbox(t, sh.db)
			require.Len(t, rows, 1)
			assert.Equal(t, []string{o.ID, o.ID}, []string{rows[0].ContextID, rows[0].SubjectID})
			assert.Equal(t, sh.clk.Now().Add(notify.Delay).Unix(), rows[0].NotBefore.Unix())
		})
	}
}

// A manager making an order for somebody raises what they owe from nothing.
func TestRule_NT17_AmountRose_OrderMadeByAManager(t *testing.T) {
	sh := newShop(t).mailing()
	u, _ := sh.buyer(t)
	_, _, err := sh.svc.AdjustOrder(sh.orgCtx, service.AdjustOrderInput{GroupBuyID: sh.gb.ID, UserID: u.ID,
		Items: []service.DesiredQuantity{want(sh.s, 1)}, Contact: &lineContact})
	require.NoError(t, err)
	assert.Equal(t, []string{u.ID}, told(t, sh.db, notify.KindAmountDue))
}

func TestRule_NT17_NotRecorded(t *testing.T) {
	sh := newShop(t).mailing()
	mctx, o := sh.ordered(t)
	adjust := func(qty int) {
		_, _, err := sh.svc.AdjustOrder(sh.orgCtx, service.AdjustOrderInput{GroupBuyID: sh.gb.ID, UserID: o.UserID,
			Items: []service.DesiredQuantity{want(sh.s, qty)}})
		require.NoError(t, err)
	}
	none := func(what string) {
		assert.Empty(t, outbox(t, sh.db), what)
		require.NoError(t, sh.db.Exec(`DELETE FROM notifications`).Error)
	}

	// The member's own saves.
	sh.save(t, mctx, sh.change(want(sh.s, 3)))
	_, err := sh.svc.UpdateMyPickup(mctx, service.UpdateMyPickupInput{OrderID: o.ID, Pickup: homePickup})
	require.NoError(t, err)
	none("the member did it")

	// Lower, or the same.
	adjust(2)
	none("fewer pieces")
	adjust(2)
	none("nothing changed")
	_, err = sh.svc.SetOrderPickup(sh.orgCtx, service.SetOrderPickupInput{OrderID: o.ID, Pickup: &service.PickupInput{Type: groupbuy.PickupTypeSelf}})
	require.NoError(t, err)
	none("a cheaper pickup")
	v, err := sh.svc.AddOrderAdjustment(sh.orgCtx, o.ID, "折扣", -5)
	require.NoError(t, err)
	none("a discount")
	id := v.Order.Adjustments[0].ID
	_, err = sh.svc.UpdateOrderAdjustment(sh.orgCtx, id, "新的名稱", -5)
	require.NoError(t, err)
	none("a label")
	_, err = sh.svc.UpdateOrderAdjustment(sh.orgCtx, id, "折扣", -6)
	require.NoError(t, err)
	none("a bigger discount")
	v, err = sh.svc.AddOrderAdjustment(sh.orgCtx, o.ID, "包材", 30)
	require.NoError(t, err)
	require.NoError(t, sh.db.Exec(`DELETE FROM notifications`).Error)
	_, err = sh.svc.DeleteOrderAdjustment(sh.orgCtx, adjustmentOf(t, v.Order, 30))
	require.NoError(t, err)
	none("a charge taken off")

	// Below zero counts as zero: this raise changes nothing the member owes.
	_, err = sh.svc.AddOrderAdjustment(sh.orgCtx, o.ID, "折扣", -500)
	require.NoError(t, err)
	_, err = sh.svc.AddOrderAdjustment(sh.orgCtx, o.ID, "包材", 30)
	require.NoError(t, err)
	none("still owing nothing")

	// A price that fell.
	require.NoError(t, sh.db.Exec(`UPDATE product_specs SET price_final = 1 WHERE id = ?`, sh.s.ID).Error)
	_, err = sh.svc.RepriceOrders(sh.orgCtx, sh.gb.ID, false)
	require.NoError(t, err)
	none("a lower price")

	// The manager's own order.
	own := sh.save(t, sh.orgCtx, sh.order(want(sh.m, 1))).Order
	_, err = sh.svc.AddOrderAdjustment(sh.orgCtx, own.ID, "包材", 20)
	require.NoError(t, err)
	none("their own order")
}

func TestRule_NT17_NotRecordedWithMailOff(t *testing.T) {
	sh := newShop(t)
	_, o := sh.ordered(t)
	_, err := sh.svc.AddOrderAdjustment(sh.orgCtx, o.ID, "包材", 20)
	require.NoError(t, err)
	assert.Empty(t, outbox(t, sh.db))
}

// A share that rounds to nothing is no news.
func TestRule_NT17_ShareOfZero(t *testing.T) {
	sh := newShop(t).mailing()
	so := sh.splitOrders(t) // goods of 1000, 2000 and 3000
	cost := sh.addCost(t, costInput("2", groupbuy.SplitByAmount))
	sh.confirmShare(t, cost.ID)
	assert.ElementsMatch(t, []string{so.users[1].ID, so.users[2].ID}, told(t, sh.db, notify.KindAmountDue))
}

func TestRule_NT17_Registration(t *testing.T) {
	e := newRegEnv(t, nil).mailing()
	u, mctx := e.member(t)
	reg := e.register(t, mctx, seat(e.items[0], 1))
	e.register(t, mctx, seat(e.items[0], 1), seat(e.items[1], 1))
	assert.Empty(t, outbox(t, e.db), "the member did it")

	adjust := func(userID string, items ...service.RegistrationItemInput) error {
		_, err := e.events.AdjustRegistration(e.orgCtx, service.AdjustRegistrationInput{EventID: e.evID, UserID: userID, Items: items})
		return err
	}
	require.NoError(t, adjust(u.ID, seat(e.items[0], 1)))
	assert.Empty(t, outbox(t, e.db), "a seat fewer")

	owes := func() any {
		var n int
		require.NoError(t, e.db.Raw(`SELECT count(*) FROM registration_items WHERE registration_id = ?`, reg.Registration.ID).Scan(&n).Error)
		return n
	}
	atomicNotice(t, e.db, notify.KindAmountDue, []string{u.ID}, owes,
		func() error { return adjust(u.ID, seat(e.items[0], 1), seat(e.items[1], 1)) })
	rows := outbox(t, e.db)
	require.Len(t, rows, 1)
	assert.Equal(t, []string{reg.Registration.ID, reg.Registration.ID}, []string{rows[0].ContextID, rows[0].SubjectID})
	require.NoError(t, e.db.Exec(`DELETE FROM notifications`).Error)
	require.NoError(t, adjust(u.ID, seat(e.items[0], 1), seat(e.items[1], 1)))
	assert.Empty(t, outbox(t, e.db), "the same seats, the same amount")

	walkIn := e.walkIn(t, "現場", seat(e.items[0], 1))
	_, err := e.events.UpdateWalkInRegistration(e.orgCtx, walkIn.Registration.ID, walkInInput("現場", seat(e.items[0], 1), seat(e.items[1], 1)))
	require.NoError(t, err)
	assert.Empty(t, outbox(t, e.db), "a walk-in has nobody to tell")

	_, err = e.events.AdjustRegistration(e.orgCtx, service.AdjustRegistrationInput{EventID: e.evID, UserID: e.org.ID,
		Items: []service.RegistrationItemInput{seat(e.items[0], 1)}, Contact: &lineContact})
	require.NoError(t, err)
	require.NoError(t, e.db.Exec(`DELETE FROM notifications`).Error)
	_, err = e.events.AdjustRegistration(e.orgCtx, service.AdjustRegistrationInput{EventID: e.evID, UserID: e.org.ID,
		Items: []service.RegistrationItemInput{seat(e.items[0], 1), seat(e.items[1], 1)}})
	require.NoError(t, err)
	assert.Empty(t, outbox(t, e.db), "their own registration")
}

// sendsAmount is a mail shop whose member has the given order-time settings,
// with one amount_due row due now.
func sendsAmount(t *testing.T) (*shop, *mailEnv, context.Context, *groupbuy.Order) {
	t.Helper()
	sh, e := mailShop(t, 0)
	mctx, o := sh.ordered(t)
	e.confirm(t, o.UserID, "member@example.com")
	_, err := sh.svc.AddOrderAdjustment(sh.orgCtx, o.ID, "包材", 1200)
	require.NoError(t, err)
	sh.clk.Advance(notify.Delay)
	return sh, e, mctx, o
}

func TestRule_NT18_AmountLetter(t *testing.T) {
	sh, e, mctx, o := sendsAmount(t)
	sh.addPayment(t, mctx, o.ID, cash(10))
	due := sh.payable(t, o.ID) - 10
	require.Greater(t, due, int64(1000))
	require.Equal(t, 1, e.send(t))
	m := e.mailer.calls[0]
	assert.Equal(t, "「shop」有款項要補", m.Subject)
	assert.Contains(t, m.Body, "目前應補 "+twdOf(due)+"。付完請到網站回報。\n", "what was reported is not asked for again")
	assert.Contains(t, m.Body, siteOrigin+"/g/"+sh.gb.ID+"/order\n")
}

func TestRule_NT18_AmountCheckedWhenSent(t *testing.T) {
	for name, change := range map[string]string{
		"all reported":      `INSERT INTO payments (id, order_id, method, amount, paid_at, status, recorded_by, created_at) VALUES (gen_random_uuid(), @order, 'cash', 100000, now(), 'pending', @user, now())`,
		"not asked for yet": `UPDATE group_buys SET payment_timing = 'at_delivery'`,
		"draft":             `UPDATE group_buys SET status = 'draft'`,
		"archived":          `UPDATE group_buys SET status = 'archived', archived_at = now()`,
		"someone else's":    `UPDATE orders SET user_id = (SELECT creator_id FROM group_buys WHERE id = group_buy_id) WHERE id = @order`,
		"the order is gone": `DELETE FROM orders WHERE id = @order`,
		"the switch is off": `UPDATE users SET notify_activity = false WHERE id = @user`,
	} {
		t.Run(name, func(t *testing.T) {
			sh, e, _, o := sendsAmount(t)
			var args []any
			if strings.Contains(change, "@") {
				args = append(args, map[string]any{"order": o.ID, "user": o.UserID})
			}
			require.NoError(t, sh.db.Exec(change, args...).Error)
			assert.Equal(t, 0, e.send(t))
			rows := outbox(t, sh.db)
			require.Len(t, rows, 1)
			assert.Equal(t, "skipped", rows[0].Outcome)
		})
	}
}

func TestRule_NT18_RegistrationAmountLetter(t *testing.T) {
	ev := newRegEnv(t, nil).mailing()
	e := newMailEnv(t, ev.db, ev.clk, 0)
	u, mctx := ev.member(t)
	e.confirm(t, u.ID, "member@example.com")
	ev.register(t, mctx, seat(ev.items[0], 1))
	v, err := ev.events.AdjustRegistration(ev.orgCtx, service.AdjustRegistrationInput{EventID: ev.evID, UserID: u.ID,
		Items: []service.RegistrationItemInput{seat(ev.items[0], 1), seat(ev.items[1], 1)}})
	require.NoError(t, err)
	ev.clk.Advance(notify.Delay)
	require.Equal(t, 1, e.send(t))
	m := e.mailer.calls[0]
	assert.Equal(t, "「春季講座」有款項要補", m.Subject)
	assert.Contains(t, m.Body, fmt.Sprintf("目前應補 %s。", twdOf(v.Registration.Summary().Unreported())))
	assert.Contains(t, m.Body, siteOrigin+"/e/"+ev.evID+"\n")
}

// Several things in one letter are told apart, each once.
func TestRule_NT18_SeveralThingsInOneLetter(t *testing.T) {
	sh, e, mctx, o := sendsAmount(t)
	pay := sh.addPayment(t, mctx, o.ID, cash(10)).Order.Payments[0].ID
	_, err := sh.svc.ConfirmPayment(sh.orgCtx, pay, 10)
	require.NoError(t, err)
	sh.clk.Advance(notify.Delay)
	require.Equal(t, 1, e.send(t))
	m := e.mailer.calls[0]
	assert.Equal(t, "「shop」有 2 件事", m.Subject)
	assert.Contains(t, m.Body, "你回報的 NT$10 付款已確認。\n")
	assert.Equal(t, 1, strings.Count(m.Body, "目前應補"))
	assert.Equal(t, 1, strings.Count(m.Body, siteOrigin+"/g/"+sh.gb.ID+"/order\n"))
}

func twdOf(n int64) string {
	s := strconv.FormatInt(n, 10)
	for i := len(s) - 3; i > 0; i -= 3 {
		s = s[:i] + "," + s[i:]
	}
	return "NT$" + s
}

func adjustmentOf(t *testing.T, o *groupbuy.Order, amount int64) string {
	t.Helper()
	for _, a := range o.Adjustments {
		if a.Amount == amount {
			return a.ID
		}
	}
	t.Fatalf("no adjustment of %d", amount)
	return ""
}

// A reprice that lowers what an order owes asks its member for nothing.
func TestRule_NT17_RepricedLower(t *testing.T) {
	sh := newShop(t).mailing()
	_, o := sh.ordered(t)
	before := sh.payable(t, o.ID)
	require.NoError(t, sh.db.Exec(`UPDATE product_specs SET price_final = 1 WHERE id = ?`, sh.s.ID).Error)
	_, err := sh.svc.RepriceOrders(sh.orgCtx, sh.gb.ID, false)
	require.NoError(t, err)
	require.Less(t, sh.payable(t, o.ID), before)
	require.Positive(t, sh.payable(t, o.ID))
	assert.Empty(t, outbox(t, sh.db))
}
