package service_test

import (
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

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

// A row of a kind nothing writes, as a newer build leaves behind, does not
// take the rest of its letter with it.
func TestRule_NT05_UnknownKindAlone(t *testing.T) {
	defer service.WithoutWords(notify.KindArrived)()
	sh, e := mailShop(t, 0)
	buyer, order, _ := confirmedPayment(t, sh, e)
	e.exec(t, `INSERT INTO notifications (id, kind, user_id, context_id, subject_id, created_at, not_before)
		VALUES (?, 'arrived', ?, ?, ?, ?, ?)`, uuid.NewString(), buyer, order, order, sh.clk.Now(), sh.clk.Now())
	unknown := func() outboxRow {
		for _, r := range outbox(t, sh.db) {
			if r.Kind == "arrived" {
				return r
			}
		}
		t.Fatal("the row is gone")
		return outboxRow{}
	}
	require.Equal(t, 1, e.send(t), "the payment goes in the same round")
	assert.Contains(t, e.mailer.calls[0].Body, "付款已確認。")
	for i := 1; i < 5; i++ {
		r := unknown()
		require.Equal(t, []any{"", i}, []any{r.Outcome, r.Attempts})
		sh.clk.Advance(3 * time.Hour)
		assert.Equal(t, 0, e.send(t))
	}
	assert.Equal(t, "gave_up", unknown().Outcome)
}
