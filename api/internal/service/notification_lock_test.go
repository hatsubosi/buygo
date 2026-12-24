package service_test

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/hatsubosi/buygo/api/internal/adapter/repository/postgres"
	"github.com/hatsubosi/buygo/api/internal/domain/notify"
	"github.com/hatsubosi/buygo/api/internal/service"
	"github.com/hatsubosi/buygo/api/internal/testutil/fixtures"
	"github.com/hatsubosi/buygo/api/internal/testutil/pgtest"
)

// Recording a thing again before it was sent starts its three days over, and
// does not push the letter back.
func TestRule_NT01_RecordedAgainCountsFromTheLatest(t *testing.T) {
	sh, e := mailShop(t, 0)
	buyer, _, pay := sh.reported(t, 25)
	e.confirm(t, buyer, "late@example.com")
	_, err := sh.svc.ConfirmPayment(sh.orgCtx, pay, 25)
	require.NoError(t, err)
	first := outbox(t, sh.db)[0]

	sh.clk.Advance(3*24*time.Hour - time.Minute)
	_, err = sh.svc.RejectPayment(sh.orgCtx, pay, "")
	require.NoError(t, err)
	_, err = sh.svc.ConfirmPayment(sh.orgCtx, pay, 25)
	require.NoError(t, err)
	sh.clk.Advance(2 * time.Minute)
	e.send(t)
	for _, r := range outbox(t, sh.db) {
		if r.Kind != "payment_confirmed" {
			continue
		}
		assert.Equal(t, "sent", r.Outcome, "not given up")
		assert.True(t, r.CreatedAt.Equal(sh.clk.Now().Add(-2*time.Minute)), "%v", r.CreatedAt)
		assert.True(t, r.NotBefore.Equal(first.NotBefore), "%v", r.NotBefore)
	}
}

// The result of a letter and a person deleting themselves lock the letter's
// rows in the same order. Here the order of the IDs is the reverse of the
// order of the kinds.
func TestRule_NT14_DeletingWhileAResultIsWritten(t *testing.T) {
	pgtest.FailOnDeadlock(t, pgtest.New(t))
	e := newAddrEnv(t)
	now := e.clk.Now()
	low, high := "00000000-0000-7000-8000-000000000001", "00000000-0000-7000-8000-000000000002"
	context_ := fixtures.ID("an-order")
	for id, kind := range map[string]string{low: "payment_rejected", high: "payment_confirmed"} {
		e.exec(t, `INSERT INTO notifications (id, kind, user_id, context_id, subject_id, created_at, not_before, claimed_at)
			VALUES (?, ?, ?, ?, ?, ?, ?, ?)`, id, kind, e.u.ID, context_, context_, now, now, now)
	}
	waiting := func(n int) {
		t.Helper()
		require.Eventually(t, func() bool {
			var got int
			return e.db.Raw(`SELECT count(*) FROM pg_stat_activity
				WHERE datname = current_database() AND wait_event_type = 'Lock'`).Scan(&got).Error == nil && got >= n
		}, 10*time.Second, 10*time.Millisecond)
	}
	holder := e.db.Begin()
	require.NoError(t, holder.Error)
	defer holder.Rollback()
	require.NoError(t, holder.Exec(`SELECT 1 FROM notifications WHERE id = ? FOR UPDATE`, high).Error)

	deleted, finished := make(chan error, 1), make(chan error, 1)
	go func() {
		deleted <- service.NewAccountService(postgres.NewAccountRepository(e.db), e.clk.Now).DeleteMe(e.ctx, e.u.DisplayName)
	}()
	waiting(1)
	go func() {
		finished <- e.repo.Finish(context.Background(), []string{low, high}, now, notify.OutcomeSent, now)
	}()
	waiting(2)
	require.NoError(t, holder.Commit().Error)
	assert.NoError(t, <-deleted)
	assert.NoError(t, <-finished)
}
