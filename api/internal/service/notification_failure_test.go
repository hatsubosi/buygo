package service_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/hatsubosi/buygo/api/internal/domain/notify"
	"github.com/hatsubosi/buygo/api/internal/service"
)

// addresses is where the fake mailer was asked to send, in order.
func (e *mailEnv) addresses() []string {
	out := make([]string, len(e.mailer.calls))
	for i, m := range e.mailer.calls {
		out[i] = m.To
	}
	return out
}

// queued queues a confirmed-payment letter to address.
func queued(t *testing.T, sh *shop, e *mailEnv, address string) (buyerID, orderID, paymentID string) {
	t.Helper()
	buyerID, orderID, paymentID = confirmedPayment(t, sh, e)
	e.confirm(t, buyerID, address)
	return buyerID, orderID, paymentID
}

func rowFor(t *testing.T, sh *shop, userID string) outboxRow {
	t.Helper()
	for _, r := range outbox(t, sh.db) {
		if r.UserID == userID {
			return r
		}
	}
	t.Fatalf("no row for %s", userID)
	return outboxRow{}
}

// The server took the text and said nothing: it may have the letter, so the
// try counts, and the letters behind it are not held up.
func TestRule_NT07_UnansweredGivesUpAtTheFifthTry(t *testing.T) {
	sh, e := mailShop(t, 0)
	for range 6 {
		queued(t, sh, e, "silent@example.com")
	}
	queued(t, sh, e, "good@example.com")
	e.mailer.on = func(ctx context.Context, m notify.Message) error {
		if m.To == "silent@example.com" {
			return failing(notify.FailureUnanswered)(ctx, m)
		}
		return nil
	}
	assert.Equal(t, 1, e.send(t), "the good letter goes in the first round")
	assert.Len(t, e.mailer.calls, 7)
	for range 12 {
		sh.clk.Advance(3 * time.Hour)
		e.send(t)
	}
	tries := map[string]int{}
	for _, m := range e.mailer.calls {
		tries[m.MessageID]++
	}
	for id, n := range tries {
		assert.LessOrEqual(t, n, 5, id)
	}
	gaveUp := 0
	for _, r := range outbox(t, sh.db) {
		if r.Outcome == "gave_up" {
			gaveUp++
			assert.Equal(t, 5, r.Attempts)
		}
	}
	assert.Equal(t, 6, gaveUp)
}

// A refused address is tried five times, and three refusals in a row end the
// round: the provider may be refusing the whole account.
func TestRule_NT07_ThreeRefusedAddressesStopTheRound(t *testing.T) {
	sh, e := mailShop(t, 0)
	for range 4 {
		confirmedPayment(t, sh, e)
	}
	e.mailer.on = failing(notify.FailureRecipient)
	assert.Equal(t, 0, e.send(t))
	assert.Len(t, e.mailer.calls, 3)
	rows := outbox(t, sh.db)
	require.Len(t, rows, 4)
	counted := 0
	for _, r := range rows {
		assert.Empty(t, r.Outcome)
		counted += r.Attempts
	}
	assert.Equal(t, 3, counted)
}

func TestRule_NT07_ThreeDeferralsStopTheRound(t *testing.T) {
	sh, e := mailShop(t, 0)
	for range 4 {
		confirmedPayment(t, sh, e)
	}
	e.mailer.on = failing(notify.FailureTemporary)
	assert.Equal(t, 0, e.send(t))
	assert.Len(t, e.mailer.calls, 3)
	for _, r := range outbox(t, sh.db) {
		assert.Zero(t, r.Attempts, "a 4xx is not counted")
	}
}

// Only refusals in a row stop a round: a letter the server takes in between
// shows it is working.
func TestRule_NT07_ALetterInBetweenResetsTheRun(t *testing.T) {
	for _, failure := range []notify.Failure{notify.FailureRecipient, notify.FailureTemporary} {
		sh, e := mailShop(t, 0)
		for range 5 {
			confirmedPayment(t, sh, e)
		}
		e.mailer.on = func(ctx context.Context, m notify.Message) error {
			if len(e.addresses()) == 3 {
				return nil
			}
			return failing(failure)(ctx, m)
		}
		assert.Equal(t, 1, e.send(t))
		assert.Len(t, e.mailer.calls, 5)
	}
}

// A letter that cannot be written counts, waits, and lets the next one go; a
// kind nobody wrote the words for is such a letter, never "nothing to say".
func TestRule_NT05_UnknownKindCannotBeWritten(t *testing.T) {
	defer service.WithoutWords(notify.KindArrived)()
	sh, e := mailShop(t, 0)
	buyer, order, _ := confirmedPayment(t, sh, e)
	e.exec(t, `INSERT INTO notifications (id, kind, user_id, context_id, subject_id, created_at, not_before)
		VALUES (?, 'arrived', ?, ?, ?, ?, ?)`, uuid.NewString(), buyer, order, order, sh.clk.Now(), sh.clk.Now())
	e.exec(t, `UPDATE users SET notify_activity = false WHERE id = ?`, buyer)
	other, _, _ := confirmedPayment(t, sh, e)
	assert.Equal(t, 1, e.send(t), "the next letter goes")
	for i := 2; i <= 6; i++ {
		for _, r := range outbox(t, sh.db) {
			if r.UserID != buyer || r.Kind != "arrived" {
				continue
			}
			want := ""
			if i > 5 {
				want = "gave_up"
			}
			assert.Equal(t, []any{want, i - 1}, []any{r.Outcome, r.Attempts})
		}
		sh.clk.Advance(3 * time.Hour)
		e.send(t)
	}
	assert.Equal(t, "sent", rowFor(t, sh, other).Outcome)
	for _, r := range outbox(t, sh.db) {
		if r.UserID == buyer {
			// The payment's row is judged by itself: the buyer wants no mail.
			assert.Equal(t, map[string]string{"arrived": "gave_up", "payment_confirmed": "skipped"}[r.Kind], r.Outcome, r.Kind)
		}
	}
}

// One letter has one class: its limit, its switch and its unsubscribe link.
func TestRule_NT05_OneClassPerLetter(t *testing.T) {
	sh, e := mailShop(t, 0)
	buyer, order, _ := confirmedPayment(t, sh, e)
	e.exec(t, `INSERT INTO notifications (id, kind, user_id, context_id, subject_id, created_at, not_before)
		VALUES (?, 'deadline_soon', ?, ?, ?, ?, ?)`, uuid.NewString(), buyer, order, sh.gb.ID, sh.clk.Now(), sh.clk.Now())
	rows, err := e.repo.Claim(context.Background(), notify.MailKinds, sh.clk.Now(), sh.clk.Now().Add(-5*time.Minute))
	require.NoError(t, err)
	require.Len(t, rows, 1)
	assert.Equal(t, notify.KindPaymentConfirmed, rows[0].Kind)
}

func TestRule_NT05_KindsHaveAClass(t *testing.T) {
	for _, k := range notify.MailKinds {
		_, err := k.Class()
		assert.NoError(t, err, k)
	}
	c, err := notify.Kind("deadline_soon").Class()
	require.NoError(t, err)
	assert.Equal(t, notify.ClassDeadline, c)
	for _, k := range []notify.Kind{"discord_opened", "something_new", ""} {
		_, err := k.Class()
		assert.Error(t, err, k)
		assert.False(t, errors.Is(err, context.Canceled))
	}
}
