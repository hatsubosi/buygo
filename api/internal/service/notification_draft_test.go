package service_test

import (
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/hatsubosi/buygo/api/internal/domain/notify"
	"github.com/hatsubosi/buygo/api/internal/domain/user"
	"github.com/hatsubosi/buygo/api/internal/testutil/fixtures"
)

// A member cannot open a draft event, so nothing asking them for money goes
// out about one.
func TestRule_NT18_DraftEventAsksNothing(t *testing.T) {
	ev := newRegEnv(t, nil).mailing()
	e := newMailEnv(t, ev.db, ev.clk, 0)
	require.NoError(t, ev.db.Exec(`UPDATE events SET status = 'draft' WHERE id = ?`, ev.evID).Error)
	u := fixtures.User(t, ev.db, "drafted", user.RoleUser)
	e.confirm(t, u.ID, "drafted@example.com")
	in := ev.adjust(u.ID, seat(ev.items[0], 1))
	in.Contact = &lineContact
	v, err := ev.events.AdjustRegistration(ev.orgCtx, in)
	require.NoError(t, err)
	e.exec(t, `INSERT INTO notifications (id, kind, user_id, context_id, subject_id, created_at, not_before)
		VALUES (?, 'amount_due_reminder', ?, ?, ?, ?, ?)`, uuid.NewString(), u.ID, v.Registration.ID, v.Registration.ID, ev.clk.Now(), ev.clk.Now())
	ev.clk.Advance(notify.Delay)
	assert.Equal(t, 0, e.send(t))
	rows := outbox(t, ev.db)
	require.Len(t, rows, 2)
	for _, r := range rows {
		assert.Equal(t, "skipped", r.Outcome, r.Kind)
	}
}

// The people who run a draft can open it, so what concerns running it is sent.
func TestRule_NT18_DraftEventStillTellsItsManagers(t *testing.T) {
	ev := newRegEnv(t, nil).mailing()
	e := newMailEnv(t, ev.db, ev.clk, 0)
	u := fixtures.User(t, ev.db, "creator", user.RoleUser)
	e.confirm(t, u.ID, "creator@example.com")
	require.NoError(t, ev.db.Exec(`UPDATE events SET creator_id = ? WHERE id = ?`, u.ID, ev.evID).Error)
	_, ctx := ev.member(t)
	member := ev.register(t, ctx, seat(ev.items[0], 1)).Registration
	require.NoError(t, ev.db.Exec(`UPDATE events SET status = 'draft' WHERE id = ?`, ev.evID).Error)
	require.NoError(t, ev.db.Exec(`INSERT INTO payments (id, registration_id, method, amount, paid_at, status, recorded_by, created_at)
		VALUES (gen_random_uuid(), ?, 'cash', 1, now(), 'pending', ?, now())`, member.ID, member.UserID).Error)
	for _, kind := range []notify.Kind{notify.KindManagerAdded, notify.KindMadeCreator, notify.KindPaymentReported} {
		e.mailer.calls = nil
		e.exec(t, `INSERT INTO notifications (id, kind, user_id, context_id, subject_id, created_at, not_before)
			VALUES (?, ?, ?, ?, ?, ?, ?)`, uuid.NewString(), string(kind), u.ID, ev.evID, ev.evID, ev.clk.Now(), ev.clk.Now())
		assert.Equal(t, 1, e.send(t), kind)
		ev.clk.Advance(notify.Delay)
	}
}

// A draft group buy's managers are told the same way.
func TestRule_NT18_DraftGroupBuyStillTellsItsManagers(t *testing.T) {
	sh, e := mailShop(t, 0)
	e.confirm(t, sh.org.ID, "org@example.com")
	ctx, o := sh.ordered(t)
	sh.addPayment(t, ctx, o.ID, cash(1))
	forgetReports(t, sh.db)
	require.NoError(t, sh.db.Exec(`UPDATE group_buys SET status = 'draft'`).Error)
	for _, kind := range []notify.Kind{notify.KindManagerAdded, notify.KindMadeCreator, notify.KindPaymentReported} {
		e.exec(t, `INSERT INTO notifications (id, kind, user_id, context_id, subject_id, created_at, not_before)
			VALUES (?, ?, ?, ?, ?, ?, ?)`, uuid.NewString(), string(kind), sh.org.ID, sh.gb.ID, sh.gb.ID, sh.clk.Now(), sh.clk.Now())
		assert.Equal(t, 1, e.send(t), kind)
		sh.clk.Advance(notify.Delay)
	}
}

// Nothing to pay is nothing to write about.
func TestRule_NT18_RegistrationPaidInFull(t *testing.T) {
	ev := newRegEnv(t, nil).mailing()
	e := newMailEnv(t, ev.db, ev.clk, 0)
	u, ctx := ev.member(t)
	e.confirm(t, u.ID, "member@example.com")
	v := ev.register(t, ctx, seat(ev.items[0], 1))
	id := v.Registration.ID
	ev.pay(t, ctx, id, ev.cash(v.Registration.Summary().Payable))
	forgetReports(t, ev.db)
	e.exec(t, `INSERT INTO notifications (id, kind, user_id, context_id, subject_id, created_at, not_before)
		VALUES (?, 'amount_due', ?, ?, ?, ?, ?)`, uuid.NewString(), u.ID, id, id, ev.clk.Now(), ev.clk.Now())
	assert.Equal(t, 0, e.send(t))
	assert.Equal(t, "skipped", outbox(t, ev.db)[0].Outcome)
}
