package service_test

import (
	"context"
	"fmt"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/hatsubosi/buygo/api/internal/adapter/repository/postgres"
	"github.com/hatsubosi/buygo/api/internal/domain/auth"
	"github.com/hatsubosi/buygo/api/internal/domain/groupbuy"
	"github.com/hatsubosi/buygo/api/internal/service"
	"github.com/hatsubosi/buygo/api/internal/testutil/fixtures"
	"github.com/hatsubosi/buygo/api/internal/testutil/pgtest"
)

// atOnce runs a daily purge as four API instances starting together would,
// and returns how much they purged in all.
func atOnce(t *testing.T, purge func() (int64, error)) int64 {
	t.Helper()
	var total atomic.Int64
	var wg sync.WaitGroup
	start := make(chan struct{})
	for range 4 {
		wg.Go(func() {
			<-start
			n, err := purge()
			assert.NoError(t, err)
			total.Add(n)
		})
	}
	close(start)
	wg.Wait()
	return total.Load()
}

// Every API instance runs the daily purges, without a lock between them:
// nothing fails, and each row is purged once.
func TestPurges_SeveralInstancesAtOnce(t *testing.T) {
	pgtest.FailOnDeadlock(t, pgtest.New(t))
	ctx := context.Background()
	sh := newShop(t)
	// Several, so that the instances meet at some of them.
	shops := []*shop{sh}
	for i := range 7 {
		shops = append(shops, newShopIn(t, sh.db, fmt.Sprintf("shop-%d", i)))
	}
	for _, s := range shops {
		s.filled(t)
		s.to(t, groupbuy.GroupBuyStatusEnded)
		s.to(t, groupbuy.GroupBuyStatusArchived)
		require.Positive(t, s.personalData(t))
	}
	sh.clk.Advance(keepFor)
	now := sh.clk.Now()
	assert.EqualValues(t, len(shops), atOnce(t, func() (int64, error) { return sh.svc.ClearArchivedPersonalData(ctx, now) }))
	for _, s := range shops {
		assert.Zero(t, s.personalData(t))
	}

	const rows = 200
	for i := range rows {
		name := fmt.Sprintf("expired-%d", i)
		require.NoError(t, sh.db.Exec(`INSERT INTO manager_invites (id, token_hash, group_buy_id, created_by, expires_at, created_at) VALUES (?, ?, ?, ?, ?, ?)`,
			fixtures.ID("invite-"+name), auth.HashSecret(name), sh.gb.ID, sh.gb.CreatorID, now.Add(-31*24*time.Hour), now.Add(-60*24*time.Hour)).Error)
		require.NoError(t, sh.db.Exec(`INSERT INTO sessions (id, token_hash, user_id, expires_at, created_at, last_seen_at) VALUES (?, ?, ?, ?, ?, ?)`,
			fixtures.ID("session-"+name), auth.HashSecret("s"+name), sh.gb.CreatorID, now.Add(-time.Hour), now.Add(-60*24*time.Hour), now.Add(-time.Hour)).Error)
	}
	assert.EqualValues(t, rows, atOnce(t, func() (int64, error) { return sh.svc.PurgeExpiredInvites(ctx, now) }))
	sessions := service.NewSessionService(postgres.NewUserRepository(sh.db), postgres.NewSessionRepository(sh.db), postgres.NewAccessTokenRepository(sh.db), sh.clk.Now)
	assert.EqualValues(t, rows, atOnce(t, func() (int64, error) { return sessions.PurgeExpired(ctx, now) }))
}
