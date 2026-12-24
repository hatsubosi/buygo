package service_test

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"

	"github.com/hatsubosi/buygo/api/internal/adapter/repository/postgres"
	"github.com/hatsubosi/buygo/api/internal/domain/notify"
	"github.com/hatsubosi/buygo/api/internal/domain/user"
	"github.com/hatsubosi/buygo/api/internal/service"
	"github.com/hatsubosi/buygo/api/internal/testutil/clock"
	"github.com/hatsubosi/buygo/api/internal/testutil/fixtures"
	"github.com/hatsubosi/buygo/api/internal/testutil/pgtest"
)

// fakeMailer keeps what it was given; on is what the next sends answer.
type fakeMailer struct {
	mu    sync.Mutex
	calls []notify.Message
	on    func(ctx context.Context, m notify.Message) error
}

func (f *fakeMailer) Send(ctx context.Context, m notify.Message) error {
	f.mu.Lock()
	f.calls = append(f.calls, m)
	on := f.on
	f.mu.Unlock()
	if on != nil {
		return on(ctx, m)
	}
	return nil
}

func failing(f notify.Failure) func(context.Context, notify.Message) error {
	return func(context.Context, notify.Message) error {
		return &notify.SendError{Failure: f, Err: errors.New("scripted")}
	}
}

type mailEnv struct {
	db     *gorm.DB
	clk    *clock.Fake
	repo   *postgres.NotificationRepository
	mailer *fakeMailer
	svc    *service.MailService
}

const siteOrigin = "https://buygo.example"

func newMailEnv(t *testing.T, db *gorm.DB, clk *clock.Fake, limit int) *mailEnv {
	t.Helper()
	e := &mailEnv{db: db, clk: clk, repo: postgres.NewNotificationRepository(db), mailer: &fakeMailer{}}
	svc, err := service.NewMailService(e.repo, e.mailer, clk.Now, siteOrigin, limit)
	require.NoError(t, err)
	e.svc = svc
	return e
}

func (e *mailEnv) exec(t *testing.T, sql string, args ...any) {
	t.Helper()
	require.NoError(t, e.db.Exec(sql, args...).Error)
}

// confirm gives the user an address the site may mail.
func (e *mailEnv) confirm(t *testing.T, userID, address string) {
	t.Helper()
	e.exec(t, `UPDATE users SET email = ?, email_confirmed_at = ? WHERE id = ?`, address, e.clk.Now(), userID)
}

func (e *mailEnv) send(t *testing.T) int {
	t.Helper()
	n, err := e.svc.SendDue(context.Background())
	require.NoError(t, err)
	return n
}

// confirmedPayment is a new buyer with a confirmed address whose payment the
// organizer just confirmed, ten minutes ago.
func confirmedPayment(t *testing.T, sh *shop, e *mailEnv) (buyerID, orderID, paymentID string) {
	t.Helper()
	buyerID, orderID, paymentID = sh.reported(t, 25)
	e.confirm(t, buyerID, "b"+buyerID+"@example.com")
	_, err := sh.svc.ConfirmPayment(sh.orgCtx, paymentID, 25)
	require.NoError(t, err)
	sh.clk.Advance(notify.Delay)
	return buyerID, orderID, paymentID
}

func mailShop(t *testing.T, limit int) (*shop, *mailEnv) {
	t.Helper()
	sh := newShop(t).mailing()
	return sh, newMailEnv(t, sh.db, sh.clk, limit)
}

func TestRule_NT05_PaymentLetter(t *testing.T) {
	sh, e := mailShop(t, 0)
	sh.db.Exec(`UPDATE group_buys SET title = E'零食\r\nBcc: x@example.com \u202e團\u2069' WHERE id = ?`, sh.gb.ID)
	ctx, o := sh.ordered(t)
	e.confirm(t, o.UserID, "member@example.com")
	first := sh.addPayment(t, ctx, o.ID, cash(10)).Order.Payments[0].ID
	all := sh.addPayment(t, ctx, o.ID, cash(15)).Order.Payments
	second := all[0].ID
	if second == first {
		second = all[1].ID
	}
	forgetReports(t, sh.db)
	_, err := sh.svc.ConfirmPayment(sh.orgCtx, first, 10)
	require.NoError(t, err)
	_, err = sh.svc.ConfirmPayment(sh.orgCtx, second, 15)
	require.NoError(t, err)

	sh.clk.Advance(notify.Delay - time.Second)
	assert.Equal(t, 0, e.send(t), "not before its time")
	sh.clk.Advance(time.Second)
	var smallest string
	require.NoError(t, sh.db.Raw(`SELECT id FROM notifications ORDER BY id LIMIT 1`).Scan(&smallest).Error)
	require.Equal(t, 1, e.send(t), "one letter for one order")

	require.Len(t, e.mailer.calls, 1)
	m := e.mailer.calls[0]
	var token string
	require.NoError(t, sh.db.Raw(`SELECT unsubscribe_token FROM users WHERE id = ?`, o.UserID).Scan(&token).Error)
	off := siteOrigin + "/notifications/off/" + token + "/activity"
	assert.Equal(t, "member@example.com", m.To)
	assert.Equal(t, "「零食 Bcc: x@example.com 團」付款已確認", m.Subject)
	assert.Contains(t, m.Body, "你回報的 NT$10 付款已確認。\n")
	assert.Contains(t, m.Body, "你回報的 NT$15 付款已確認。\n")
	assert.Contains(t, m.Body, siteOrigin+"/g/"+sh.gb.ID+"/order\n")
	assert.Contains(t, m.Body, off)
	assert.Contains(t, m.Body, "不想再收到訂單、報名與經營的通知信，請打開：\n")
	assert.Equal(t, off, m.ListUnsubscribe)
	assert.Equal(t, "<"+smallest+"@buygo.example>", m.MessageID)
	for _, secret := range []string{"member@example.com", sh.org.DisplayName, sh.org.Email, o.ContactHandle} {
		if secret != "" {
			assert.NotContains(t, strings.ReplaceAll(m.Body+m.Subject, "x@example.com", ""), secret)
		}
	}
	for _, r := range outbox(t, sh.db) {
		assert.Equal(t, []any{"sent", 1}, []any{r.Outcome, r.Attempts})
	}
	var classes []string
	require.NoError(t, sh.db.Raw(`SELECT class FROM mail_sends WHERE address_hash = ?`, notify.AddressHash("MEMBER@example.com")).Scan(&classes).Error)
	assert.Equal(t, []string{"activity"}, classes)
	assert.Equal(t, 0, e.send(t))

	// The link in the next letter is the same.
	_, err = sh.svc.RejectPayment(sh.orgCtx, first, "")
	require.NoError(t, err)
	sh.clk.Advance(notify.Delay)
	require.Equal(t, 1, e.send(t))
	assert.Equal(t, "「零食 Bcc: x@example.com 團」付款被退回", e.mailer.calls[1].Subject)
	assert.Equal(t, off, e.mailer.calls[1].ListUnsubscribe)
}

func TestRule_NT05_EventLetterAndPlainHTTP(t *testing.T) {
	ev := newRegEnv(t, nil).mailing()
	e := newMailEnv(t, ev.db, ev.clk, 0)
	svc, err := service.NewMailService(e.repo, e.mailer, ev.clk.Now, "http://localhost:4200", 0)
	require.NoError(t, err)
	u, ctx := ev.member(t)
	e.confirm(t, u.ID, "member@example.com")
	reg := ev.register(t, ctx, seat(ev.items[0], 1))
	v, err := ev.events.AddMyRegistrationPayment(ctx, reg.Registration.ID, ev.cash(300))
	require.NoError(t, err)
	_, err = ev.events.RejectRegistrationPayment(ev.orgCtx, v.Registration.Payments[0].ID, "")
	require.NoError(t, err)
	ev.clk.Advance(notify.Delay)
	n, err := svc.SendDue(context.Background())
	require.NoError(t, err)
	require.Equal(t, 1, n)
	m := e.mailer.calls[0]
	assert.Equal(t, "「春季講座」付款被退回", m.Subject)
	assert.Contains(t, m.Body, "http://localhost:4200/e/"+ev.evID+"\n")
	assert.Empty(t, m.ListUnsubscribe, "the header is only for https")
	assert.Contains(t, m.Body, "http://localhost:4200/notifications/off/")
}

// What is read at the moment of sending decides, not what held when the row
// was written.
func TestRule_NT05_CheckedWhenSent(t *testing.T) {
	sh, e := mailShop(t, 0)
	for name, change := range map[string]string{
		"suspended":        `UPDATE users SET suspended_at = now() WHERE id = @user`,
		"unconfirmed":      `UPDATE users SET email_confirmed_at = NULL WHERE id = @user`,
		"no address":       `UPDATE users SET email = NULL WHERE id = @user`,
		"switched off":     `UPDATE users SET notify_activity = false WHERE id = @user`,
		"record changed":   `UPDATE payments SET status = 'pending' WHERE id = @payment`,
		"record gone":      `DELETE FROM payments WHERE id = @payment`,
		"someone else's":   `UPDATE orders SET user_id = (SELECT creator_id FROM group_buys WHERE id = group_buy_id) WHERE id = @order`,
		"recipient absent": `UPDATE notifications SET user_id = gen_random_uuid() WHERE user_id = @user`,
	} {
		buyer, order, pay := confirmedPayment(t, sh, e)
		require.NoError(t, sh.db.Exec(change, map[string]any{"user": buyer, "order": order, "payment": pay}).Error, name)
		assert.Equal(t, 0, e.send(t), name)
		assert.Empty(t, e.mailer.calls, name)
		rows := outbox(t, sh.db)
		require.Len(t, rows, 1, name)
		assert.Equal(t, "skipped", rows[0].Outcome, name)
		e.exec(t, `DELETE FROM notifications`)
	}
}

// A claim is a lease: whoever stops reporting loses the rows, and a result
// written late changes nothing.
func TestRule_NT06_ClaimLeaseAndLateResults(t *testing.T) {
	sh, e := mailShop(t, 0)
	confirmedPayment(t, sh, e)
	ctx := context.Background()
	claim := func() []notify.Row {
		rows, err := e.repo.Claim(ctx, notify.MailKinds, sh.clk.Now(), sh.clk.Now().Add(-5*time.Minute))
		require.NoError(t, err)
		return rows
	}
	first := claim()
	require.Len(t, first, 1)
	// A leased letter is left alone and does not stand in front of the next.
	_, other, _ := confirmedPayment(t, sh, e)
	sh.clk.Advance(-notify.Delay + 5*time.Minute)
	e.exec(t, `UPDATE notifications SET not_before = ? WHERE context_id = ?`, sh.clk.Now(), other)
	next := claim()
	require.Len(t, next, 1)
	require.Equal(t, other, next[0].ContextID)
	require.NoError(t, e.repo.Finish(ctx, []string{next[0].ID}, next[0].ClaimedAt, notify.OutcomeSent, sh.clk.Now()))
	assert.Empty(t, claim())
	sh.clk.Advance(time.Second)
	second := claim()
	require.Len(t, second, 1)
	assert.Equal(t, 2, second[0].Attempts)

	ids := []string{first[0].ID}
	require.NoError(t, e.repo.Finish(ctx, ids, first[0].ClaimedAt, notify.OutcomeSent, sh.clk.Now()))
	require.NoError(t, e.repo.Release(ctx, ids, first[0].ClaimedAt))
	require.NoError(t, e.repo.Defer(ctx, ids, first[0].ClaimedAt, sh.clk.Now().Add(time.Hour)))
	mine := func() outboxRow {
		rows := outbox(t, sh.db)
		i := slices.IndexFunc(rows, func(r outboxRow) bool { return r.ContextID == first[0].ContextID })
		require.GreaterOrEqual(t, i, 0)
		return rows[i]
	}
	assert.Equal(t, []any{"", 2, 0}, []any{mine().Outcome, mine().Attempts, mine().Deferrals})

	// The server took the letter and the result was lost: it is sent again,
	// as the same letter.
	sh.clk.Advance(6 * time.Minute)
	e.mailer.on = func(context.Context, notify.Message) error {
		sh.clk.Advance(time.Second)
		return sh.db.Exec(`UPDATE notifications SET claimed_at = ?`, sh.clk.Now()).Error
	}
	assert.Equal(t, 1, e.send(t))
	e.mailer.on = nil
	sh.clk.Advance(5*time.Minute + time.Second)
	assert.Equal(t, 1, e.send(t))
	require.Len(t, e.mailer.calls, 2)
	assert.Equal(t, e.mailer.calls[0].MessageID, e.mailer.calls[1].MessageID)
	assert.Equal(t, "sent", mine().Outcome)
}

// A shutdown while a letter is on its way still records what happened.
func TestRule_NT06_ResultWrittenWhileShuttingDown(t *testing.T) {
	sh, e := mailShop(t, 0)
	confirmedPayment(t, sh, e)
	confirmedPayment(t, sh, e)
	ctx, cancel := context.WithCancel(context.Background())
	e.mailer.on = func(context.Context, notify.Message) error { cancel(); return nil }
	n, err := e.svc.SendDue(ctx)
	require.NoError(t, err)
	assert.Equal(t, 1, n, "no further letter")
	var sent int
	require.NoError(t, sh.db.Raw(`SELECT count(*) FROM notifications WHERE outcome = 'sent'`).Scan(&sent).Error)
	assert.Equal(t, 1, sent)
}

// Several instances at once: nothing twice, nothing lost.
func TestRule_NT06_ConcurrentClaimersSendEachLetterOnce(t *testing.T) {
	pgtest.FailOnDeadlock(t, pgtest.New(t))
	sh, e := mailShop(t, 0)
	const letters = 12
	for i := range letters {
		u := fixtures.User(t, sh.db, fmt.Sprintf("claimer-%d", i), user.RoleUser)
		e.confirm(t, u.ID, fmt.Sprintf("c%d@example.com", i))
		e.exec(t, `INSERT INTO email_changes (user_id, email, token, created_at, expires_at) VALUES (?, ?, ?, ?, ?)`,
			u.ID, fmt.Sprintf("n%d@example.com", i), uuid.NewString(), sh.clk.Now(), sh.clk.Now().Add(time.Hour))
		for range 1 {
			e.exec(t, `INSERT INTO notifications (id, kind, user_id, context_id, subject_id, created_at, not_before)
				VALUES (?, 'confirm_email', ?, ?, ?, ?, ?)`, uuid.NewString(), u.ID, u.ID, u.ID, sh.clk.Now(), sh.clk.Now())
		}
	}
	var wg sync.WaitGroup
	start := make(chan struct{})
	for range 6 {
		wg.Go(func() {
			<-start
			for range 3 {
				_, err := e.svc.SendDue(context.Background())
				assert.NoError(t, err)
			}
		})
	}
	close(start)
	wg.Wait()
	got := map[string]int{}
	for _, m := range e.mailer.calls {
		got[m.To]++
	}
	assert.Len(t, got, letters)
	for to, n := range got {
		assert.Equal(t, 1, n, to)
	}
	var sent int
	require.NoError(t, sh.db.Raw(`SELECT count(*) FROM notifications WHERE outcome = 'sent' AND attempts = 1`).Scan(&sent).Error)
	assert.Equal(t, letters, sent)
}

func TestRule_NT07_ConnectionFailureStopsTheRound(t *testing.T) {
	sh, e := mailShop(t, 0)
	confirmedPayment(t, sh, e)
	confirmedPayment(t, sh, e)
	e.mailer.on = failing(notify.FailureConnection)
	assert.Equal(t, 0, e.send(t))
	assert.Len(t, e.mailer.calls, 1, "the next letter would fare no better")
	rows := outbox(t, sh.db)
	require.Len(t, rows, 2)
	for _, r := range rows {
		assert.Equal(t, []any{"", 0}, []any{r.Outcome, r.Attempts}, "no attempt counted")
	}
}

func TestRule_NT07_TemporaryRefusalBacksOff(t *testing.T) {
	sh, e := mailShop(t, 0)
	confirmedPayment(t, sh, e)
	e.mailer.on = failing(notify.FailureTemporary)
	for i, wait := range []time.Duration{5 * time.Minute, 15 * time.Minute, time.Hour, 3 * time.Hour, 3 * time.Hour} {
		e.send(t)
		require.Len(t, e.mailer.calls, i+1)
		r := outbox(t, sh.db)[0]
		require.Equal(t, []any{"", 0, i + 1}, []any{r.Outcome, r.Attempts, r.Deferrals})
		require.True(t, r.NotBefore.Equal(sh.clk.Now().Add(wait)), "try %d waits %v, got %v", i+1, wait, r.NotBefore.Sub(sh.clk.Now()))
		sh.clk.Advance(max(wait, 6*time.Minute))
	}
	// The next letter is not held up by one that has to wait.
	confirmedPayment(t, sh, e)
	confirmedPayment(t, sh, e)
	before := len(e.mailer.calls)
	e.send(t)
	assert.GreaterOrEqual(t, len(e.mailer.calls)-before, 2)
}

// A refused address or a refused letter counts, backs off and ends at the
// fifth try.
func TestRule_NT07_RefusalsGiveUpAtTheFifthTry(t *testing.T) {
	for _, failure := range []notify.Failure{notify.FailureRecipient, notify.FailureMessage, notify.FailureUnanswered} {
		sh, e := mailShop(t, 0)
		confirmedPayment(t, sh, e)
		e.mailer.on = failing(failure)
		for i, wait := range []time.Duration{5 * time.Minute, 15 * time.Minute, time.Hour, 3 * time.Hour, 0} {
			e.send(t)
			require.Len(t, e.mailer.calls, i+1)
			r := outbox(t, sh.db)[0]
			want := ""
			if i == 4 {
				want = "gave_up"
			}
			require.Equal(t, []any{want, i + 1}, []any{r.Outcome, r.Attempts}, "failure %d", failure)
			if want == "" {
				require.True(t, r.NotBefore.Equal(sh.clk.Now().Add(wait)), "try %d waits %v, got %v", i+1, wait, r.NotBefore.Sub(sh.clk.Now()))
			}
			sh.clk.Advance(max(wait, 6*time.Minute))
		}
	}
}

func TestRule_NT07_ThreeDaysGivesUp(t *testing.T) {
	sh, e := mailShop(t, 0)
	confirmedPayment(t, sh, e)
	sh.clk.Advance(3*24*time.Hour - notify.Delay)
	e.mailer.on = failing(notify.FailureConnection)
	e.send(t)
	assert.Len(t, e.mailer.calls, 1, "at three days it is still tried")
	sh.clk.Advance(5*time.Minute + time.Second)
	e.send(t)
	assert.Len(t, e.mailer.calls, 1)
	assert.Equal(t, "gave_up", outbox(t, sh.db)[0].Outcome)
}

func (e *mailEnv) sends(t *testing.T, class string, n int) {
	t.Helper()
	for range n {
		_, err := e.repo.RecordSend(context.Background(), notify.Class(class), notify.AddressHash(uuid.NewString()), nil, e.clk.Now())
		require.NoError(t, err)
	}
}

// confirmationRow queues a confirmation letter for a new user.
func (e *mailEnv) confirmationRow(t *testing.T, name, address string) *user.User {
	t.Helper()
	u := fixtures.User(t, e.db, name, user.RoleUser)
	e.exec(t, `INSERT INTO email_changes (user_id, email, token, created_at, expires_at) VALUES (?, ?, ?, ?, ?)`,
		u.ID, address, "tok-"+name, e.clk.Now(), e.clk.Now().Add(48*time.Hour))
	e.exec(t, `INSERT INTO notifications (id, kind, user_id, context_id, subject_id, created_at, not_before)
		VALUES (?, 'confirm_email', ?, ?, ?, ?, ?)`, uuid.NewString(), u.ID, u.ID, u.ID, e.clk.Now(), e.clk.Now())
	return u
}

// The limit counts letters of 24 hours; part of it is kept for confirmation
// mail, which may take at most half.
func TestRule_NT13_DailyLimit(t *testing.T) {
	sh, e := mailShop(t, 20) // reserve 5: ordinary mail up to 15, confirmations up to 10
	confirmedPayment(t, sh, e)
	e.sends(t, "activity", 15)
	assert.Equal(t, 0, e.send(t))
	assert.Equal(t, 0, outbox(t, sh.db)[0].Attempts, "a letter without quota is not claimed")

	// The confirmation still goes, and first.
	e.confirmationRow(t, "reserve", "new@example.com")
	assert.Equal(t, 1, e.send(t))
	assert.Equal(t, "new@example.com", e.mailer.calls[0].To)

	sh.clk.Advance(24*time.Hour + time.Second)
	e.exec(t, `UPDATE notifications SET created_at = ? WHERE done_at IS NULL`, sh.clk.Now())
	assert.Equal(t, 1, e.send(t), "a day later there is room again")

	e.sends(t, "confirm", 10)
	e.confirmationRow(t, "half", "half@example.com")
	assert.Equal(t, 0, e.send(t), "confirmations stop at half the limit")
	confirmedPayment(t, sh, e)
	assert.Equal(t, 1, e.send(t), "ordinary mail has room below 15")
	e.sends(t, "activity", 20)
	assert.Equal(t, 0, e.send(t))
}

// The send is counted before the server is spoken to.
func TestRule_NT13_CountedBeforeConnecting(t *testing.T) {
	sh, e := mailShop(t, 0)
	confirmedPayment(t, sh, e)
	e.mailer.on = func(context.Context, notify.Message) error {
		var n int
		require.NoError(t, sh.db.Raw(`SELECT count(*) FROM mail_sends`).Scan(&n).Error)
		assert.Equal(t, 1, n)
		return &notify.SendError{Failure: notify.FailureConnection, Err: errors.New("scripted")}
	}
	e.send(t)
	require.Len(t, e.mailer.calls, 1)
	assert.Zero(t, e.counted(t), "and given back when nothing was handed over")
}

// A confirmation is asked for by someone waiting at the screen: it goes before
// older mail.
func TestRule_NT13_ConfirmationGoesFirst(t *testing.T) {
	sh, e := mailShop(t, 0)
	confirmedPayment(t, sh, e)
	e.confirmationRow(t, "waiting", "waiting@example.com")
	assert.Equal(t, 2, e.send(t))
	assert.Equal(t, "waiting@example.com", e.mailer.calls[0].To)
}

func TestRule_NT05_AmountsAsTheSiteWritesThem(t *testing.T) {
	sh, e := mailShop(t, 0)
	_, _, pay := confirmedPayment(t, sh, e)
	_, _, other := confirmedPayment(t, sh, e)
	e.exec(t, `UPDATE payments SET amount = 1200 WHERE id = ?`, pay)
	e.exec(t, `UPDATE payments SET amount = 12345678, status = 'rejected' WHERE id = ?`, other)
	e.exec(t, `UPDATE notifications SET kind = 'payment_rejected' WHERE subject_id = ?`, other)
	require.Equal(t, 2, e.send(t))
	bodies := e.mailer.calls[0].Body + e.mailer.calls[1].Body
	assert.Contains(t, bodies, "你回報的 NT$1,200 付款已確認。\n")
	assert.Contains(t, bodies, "你回報的 NT$12,345,678 付款被退回，詳情請到網站查看。\n")
}

// A letter counts against the limit for 24 hours, not less and not more.
func TestRule_NT13_TheDayIsTwentyFourHours(t *testing.T) {
	sh, e := mailShop(t, 6) // reserve 5: one ordinary letter a day
	confirmedPayment(t, sh, e)
	e.sends(t, "activity", 1)
	sh.clk.Advance(24*time.Hour - time.Minute)
	assert.Equal(t, 0, e.send(t), "23 h 59 min old still counts")
	sh.clk.Advance(2 * time.Minute)
	assert.Equal(t, 1, e.send(t), "24 h 1 min old does not")
}
