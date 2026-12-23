package service_test

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"

	"github.com/hatsubosi/buygo/api/internal/domain/notify"
	"github.com/hatsubosi/buygo/api/internal/service"
)

// A payment confirmed, rejected and confirmed again after a failed try has
// two rows that say the same thing; the letter says it once and ends both.
func TestRule_NT05_OneLinePerThing(t *testing.T) {
	sh, e := mailShop(t, 0)
	_, _, pay := confirmedPayment(t, sh, e)
	e.mailer.on = failing(notify.FailureTemporary)
	require.Equal(t, 0, e.send(t))
	_, err := sh.svc.RejectPayment(sh.orgCtx, pay, "")
	require.NoError(t, err)
	_, err = sh.svc.ConfirmPayment(sh.orgCtx, pay, 25)
	require.NoError(t, err)
	require.Len(t, outbox(t, sh.db), 3, "the leased row is not reused")

	e.mailer.on = nil
	sh.clk.Advance(3 * time.Hour)
	require.Equal(t, 1, e.send(t))
	body := e.mailer.calls[len(e.mailer.calls)-1].Body
	assert.Equal(t, 1, strings.Count(body, "付款已確認。"), body)
	for _, r := range outbox(t, sh.db) {
		want := "sent"
		if r.Kind == "payment_rejected" {
			want = "skipped"
		}
		assert.Equal(t, want, r.Outcome, r.Kind)
	}
}

// unknownKinds lets a row carry a kind this build does not know, as one a
// newer build left behind after a rollback.
func unknownKinds(t *testing.T, db *gorm.DB) {
	t.Helper()
	var def string
	require.NoError(t, db.Raw(`SELECT pg_get_constraintdef(oid) FROM pg_constraint WHERE conname = 'notifications_kind_check'`).Scan(&def).Error)
	require.NoError(t, db.Exec(`ALTER TABLE notifications DROP CONSTRAINT notifications_kind_check`).Error)
	t.Cleanup(func() {
		require.NoError(t, db.Exec(`TRUNCATE notifications`).Error)
		require.NoError(t, db.Exec(`ALTER TABLE notifications ADD CONSTRAINT notifications_kind_check `+def).Error)
	})
}

// A row of an unknown kind is never claimed, so never sent, counted or in the
// way; it is given up after 3 days and cleared 30 days later like any other.
func TestRule_NT05_UnknownKindAgesOut(t *testing.T) {
	sh, e := mailShop(t, 0)
	unknownKinds(t, sh.db)
	buyer, order, _ := confirmedPayment(t, sh, e)
	e.exec(t, `INSERT INTO notifications (id, kind, user_id, context_id, subject_id, created_at, not_before)
		VALUES (?, 'from_the_future', ?, ?, ?, ?, ?)`, uuid.NewString(), buyer, order, order, sh.clk.Now(), sh.clk.Now())
	unknown := func() (found []outboxRow) {
		for _, r := range outbox(t, sh.db) {
			if r.Kind == "from_the_future" {
				found = append(found, r)
			}
		}
		return found
	}
	require.Equal(t, 1, e.send(t), "the payment goes")
	sh.clk.Advance(3*24*time.Hour - time.Hour)
	assert.Equal(t, 0, e.send(t))
	require.Len(t, unknown(), 1)
	assert.Equal(t, []any{"", 0}, []any{unknown()[0].Outcome, unknown()[0].Attempts})

	sh.clk.Advance(2 * time.Hour)
	e.send(t)
	require.Len(t, unknown(), 1)
	assert.Equal(t, []any{"gave_up", 0}, []any{unknown()[0].Outcome, unknown()[0].Attempts})

	sh.clk.Advance(31 * 24 * time.Hour)
	_, err := e.repo.Purge(context.Background(), sh.clk.Now())
	require.NoError(t, err)
	assert.Empty(t, unknown())
}

// Nor does such a row, first in line, stall the round.
func TestRule_NT05_UnknownKindFirstInLine(t *testing.T) {
	sh, e := mailShop(t, 0)
	unknownKinds(t, sh.db)
	buyer, order, _ := confirmedPayment(t, sh, e)
	before := sh.clk.Now().Add(-time.Hour)
	e.exec(t, `INSERT INTO notifications (id, kind, user_id, context_id, subject_id, created_at, not_before)
		VALUES (?, 'from_the_future', ?, ?, ?, ?, ?)`, uuid.NewString(), buyer, order, order, before, before)
	require.Equal(t, 1, e.send(t), "the payment goes")
}

// A claimed kind this program has no words for fails like any letter that
// cannot be written: the round goes on to the next one, and the row waits
// longer each time and is given up at the fifth.
func TestRule_NT07_NoWordsBacksOffAndGivesUp(t *testing.T) {
	sh, e := mailShop(t, 0)
	e.confirm(t, sh.org.ID, "org@example.com")
	t.Cleanup(service.DropComposer(notify.KindManagerAdded))
	e.exec(t, `INSERT INTO notifications (id, kind, user_id, context_id, subject_id, created_at, not_before)
		VALUES (gen_random_uuid(), 'manager_added', ?, ?, ?, ?, ?)`, sh.org.ID, sh.gb.ID, sh.gb.ID, sh.clk.Now(), sh.clk.Now())
	confirmedPayment(t, sh, e) // due later than the broken row
	broken := func() (r struct {
		Attempts  int
		Outcome   string
		NotBefore time.Time
	}) {
		require.NoError(t, sh.db.Raw(`SELECT attempts, coalesce(outcome, '') AS outcome, not_before
			FROM notifications WHERE kind = 'manager_added'`).Scan(&r).Error)
		return r
	}
	require.Equal(t, 1, e.send(t), "the next letter of the round is sent")
	for i, wait := range []time.Duration{5 * time.Minute, 15 * time.Minute, time.Hour, 3 * time.Hour} {
		r := broken()
		require.Equal(t, []any{"", i + 1}, []any{r.Outcome, r.Attempts})
		assert.Equal(t, sh.clk.Now().Add(wait).Unix(), r.NotBefore.Unix(), i)
		sh.clk.Advance(wait + time.Second)
		require.Zero(t, e.send(t))
	}
	r := broken()
	assert.Equal(t, []any{"gave_up", 5}, []any{r.Outcome, r.Attempts})
}
