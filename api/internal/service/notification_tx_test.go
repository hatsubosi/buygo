package service_test

import (
	"context"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"

	"github.com/hatsubosi/buygo/api/internal/adapter/repository/postgres"
	"github.com/hatsubosi/buygo/api/internal/domain/notify"
	"github.com/hatsubosi/buygo/api/internal/service"
)

// failAtCommit makes every transaction that updates a payment fail when it
// commits.
func failAtCommit(t *testing.T, db *gorm.DB) {
	t.Helper()
	for _, sql := range []string{
		`CREATE FUNCTION refuse_commit() RETURNS trigger LANGUAGE plpgsql AS $$ BEGIN RAISE EXCEPTION 'no'; END $$`,
		`CREATE CONSTRAINT TRIGGER refuse_commit AFTER UPDATE ON payments DEFERRABLE INITIALLY DEFERRED
			FOR EACH ROW EXECUTE FUNCTION refuse_commit()`,
	} {
		require.NoError(t, db.Exec(sql).Error)
	}
	t.Cleanup(func() {
		_ = db.Exec(`DROP TRIGGER refuse_commit ON payments`).Error
		_ = db.Exec(`DROP FUNCTION refuse_commit()`).Error
	})
}

// The notification is part of the payment's transaction: what does not commit
// tells nobody.
func TestRule_NT01_RolledBackWritesTellNobody(t *testing.T) {
	t.Run("order", func(t *testing.T) {
		sh := newShop(t).mailing()
		_, _, pay := sh.reported(t, 25)
		failAtCommit(t, sh.db)
		_, err := sh.svc.ConfirmPayment(sh.orgCtx, pay, 25)
		require.Error(t, err)
		assert.Empty(t, outbox(t, sh.db))
	})
	t.Run("registration", func(t *testing.T) {
		e := newRegEnv(t, nil).mailing()
		_, ctx := e.member(t)
		reg := e.register(t, ctx, seat(e.items[0], 1))
		v, err := e.events.AddMyRegistrationPayment(ctx, reg.Registration.ID, e.cash(300))
		require.NoError(t, err)
		forgetReports(t, e.db)
		failAtCommit(t, e.db)
		_, err = e.events.ConfirmRegistrationPayment(e.orgCtx, v.Registration.Payments[0].ID, 300)
		require.Error(t, err)
		assert.Empty(t, outbox(t, e.db))
	})
}

// A line is told only while its payment still has that status.
func TestRule_NT05_NoLineForAPendingPayment(t *testing.T) {
	sh, e := mailShop(t, 0)
	_, _, pay := sh.reported(t, 25)
	buyer, _, _ := confirmedPayment(t, sh, e)
	e.confirm(t, buyer, "b@example.com")
	_, err := sh.svc.RejectPayment(sh.orgCtx, pay, "")
	require.NoError(t, err)
	var owner string
	require.NoError(t, sh.db.Raw(`SELECT user_id FROM notifications WHERE subject_id = ?`, pay).Scan(&owner).Error)
	e.confirm(t, owner, "pending@example.com")
	e.exec(t, `UPDATE payments SET status = 'pending' WHERE id = ?`, pay)
	sh.clk.Advance(notify.Delay)
	assert.Equal(t, 1, e.send(t))
	assert.Equal(t, []string{"b@example.com"}, e.addresses())
}

// The switch of the letter's class decides, not whether any switch is on.
func TestRule_NT05_TheClassSwitchDecides(t *testing.T) {
	sh, e := mailShop(t, 0)
	buyer, _, _ := confirmedPayment(t, sh, e)
	e.exec(t, `UPDATE users SET notify_activity = false, notify_deadline = true WHERE id = ?`, buyer)
	assert.Equal(t, 0, e.send(t))
	assert.Empty(t, e.mailer.calls)
	assert.Equal(t, "skipped", outbox(t, sh.db)[0].Outcome)
}

// A letter takes the rows nobody holds: one recorded while another is on its
// way does not drag the leased one along.
func TestRule_NT06_LeasedRowsStayWithTheirHolder(t *testing.T) {
	sh, e := mailShop(t, 0)
	buyer, order, pay := confirmedPayment(t, sh, e)
	ctx := context.Background()
	claim := func() []notify.Row {
		rows, err := e.repo.Claim(ctx, notify.MailKinds, sh.clk.Now(), sh.clk.Now().Add(-5*time.Minute))
		require.NoError(t, err)
		return rows
	}
	first := claim()
	require.Len(t, first, 1)
	e.exec(t, `INSERT INTO notifications (id, kind, user_id, context_id, subject_id, created_at, not_before)
		VALUES (?, 'payment_rejected', ?, ?, ?, ?, ?)`, uuid.NewString(), buyer, order, pay, sh.clk.Now(), sh.clk.Now())
	next := claim()
	require.Len(t, next, 1)
	assert.Equal(t, notify.KindPaymentRejected, next[0].Kind)
}

// A row somebody holds is not given up on under their hands, however old.
func TestRule_NT07_ALeasedRowIsNotGivenUp(t *testing.T) {
	sh, e := mailShop(t, 0)
	confirmedPayment(t, sh, e)
	ctx := context.Background()
	old := sh.clk.Now().Add(-4 * 24 * time.Hour)
	e.exec(t, `UPDATE notifications SET created_at = ?, claimed_at = ?`, old, sh.clk.Now().Add(-5*time.Minute+time.Second))
	expire := func() int64 {
		n, err := e.repo.Expire(ctx, notify.MailKinds, sh.clk.Now().Add(-3*24*time.Hour), sh.clk.Now().Add(-5*time.Minute), sh.clk.Now())
		require.NoError(t, err)
		return n
	}
	assert.Zero(t, expire())
	sh.clk.Advance(2 * time.Second)
	assert.EqualValues(t, 1, expire(), "once the lease lapses")
}

// A link that has run out is not brought back by asking again.
func TestRule_NT10_AnExpiredLinkIsReplaced(t *testing.T) {
	e := newAddrEnv(t)
	require.NoError(t, e.addr.RequestConfirmation(e.ctx, "new@example.com"))
	first := e.change(t)
	e.clk.Advance(48 * time.Hour)
	require.NoError(t, e.addr.RequestConfirmation(e.ctx, "new@example.com"))
	assert.NotEqual(t, first.Token, e.change(t).Token)
}

// A tenth of the limit, rounded up, is kept for confirmations.
func TestRule_NT13_TheReserveRoundsUp(t *testing.T) {
	sh, e := mailShop(t, 51) // reserve 6: other mail up to 45
	confirmedPayment(t, sh, e)
	e.sends(t, "activity", 45)
	assert.Equal(t, 0, e.send(t))
}

// Someone with the deadline reminders on can delete themselves too.
func TestRule_NT14_DeletingWithEverySwitchOn(t *testing.T) {
	e := newAddrEnv(t)
	yes := true
	require.NoError(t, e.addr.SetSwitches(e.ctx, &yes, &yes))
	require.NoError(t, service.NewAccountService(postgres.NewAccountRepository(e.db), e.clk.Now).DeleteMe(e.ctx, e.u.DisplayName))
	var on int
	require.NoError(t, e.db.Raw(`SELECT count(*) FROM users WHERE id = ? AND (notify_activity OR notify_deadline)`, e.u.ID).Scan(&on).Error)
	assert.Zero(t, on)
}
