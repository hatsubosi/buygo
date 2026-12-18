package handler

import (
	"testing"
	"time"

	"connectrpc.com/connect"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"

	v1 "github.com/hatsubosi/buygo/api/gen/buygo/v1"
	"github.com/hatsubosi/buygo/api/internal/adapter/repository/postgres"
	"github.com/hatsubosi/buygo/api/internal/domain/domainerr"
	"github.com/hatsubosi/buygo/api/internal/domain/user"
	"github.com/hatsubosi/buygo/api/internal/service"
	"github.com/hatsubosi/buygo/api/internal/testutil/clock"
	"github.com/hatsubosi/buygo/api/internal/testutil/fixtures"
	"github.com/hatsubosi/buygo/api/internal/testutil/pgtest"
)

// A-17: RevokeManagerInvite is one of the writes that never passed its error
// through the repository's own mapping. A real deadlock, forced between the
// RPC and a second transaction, still reaches the caller as Aborted with
// CONFLICT, the answer the web retries. The RPC locks the group buy row
// (FOR SHARE) and then waits for the invite row the test holds; the test then
// asks for the group buy row (FOR UPDATE), which closes the cycle. The test's
// session waits longer than the RPC's before checking for a deadlock, so the
// database always picks the RPC as the one to abort.
func TestRevokeManagerInvite_DeadlockIsAnAbortedConflict(t *testing.T) {
	db := pgtest.New(t)
	clk := clock.New(handlerT0)
	gbh := NewGroupBuyHandler(service.NewGroupBuyService(postgres.NewGroupBuyRepository(db), clk.Now), testImages)
	owner := fixtures.User(t, db, "creator-1", user.RoleOrganizer)
	ownerCtx := fixtures.AuthContext(owner)
	gb := createGBProto(t, gbh, ownerCtx, settingsProto())
	inv, err := gbh.CreateManagerInvite(ownerCtx, connect.NewRequest(&v1.CreateManagerInviteRequest{GroupBuyId: gb.Id}))
	require.NoError(t, err)

	t0 := db.Begin()
	t.Cleanup(func() { t0.Rollback() })
	require.NoError(t, t0.Exec(`SET LOCAL deadlock_timeout = '20s'`).Error)
	require.NoError(t, t0.Exec(`SELECT id FROM manager_invites WHERE id = ? FOR UPDATE`, inv.Msg.Invite.Id).Error)

	revoked := make(chan error, 1)
	go func() {
		_, err := gbh.RevokeManagerInvite(ownerCtx, connect.NewRequest(&v1.RevokeManagerInviteRequest{InviteId: inv.Msg.Invite.Id}))
		revoked <- err
	}()
	waitForLockWaits(t, db, 1) // the RPC holds the group buy row, waits for the invite
	closed := make(chan error, 1)
	go func() { closed <- t0.Exec(`SELECT id FROM group_buys WHERE id = ? FOR UPDATE`, gb.Id).Error }()

	select {
	case err = <-revoked:
	case <-time.After(15 * time.Second):
		t.Fatal("the deadlock was not detected")
	}
	require.Error(t, err)
	assert.Equal(t, connect.CodeAborted, connect.CodeOf(err))
	var ce *connect.Error
	require.ErrorAs(t, err, &ce)
	require.Len(t, ce.Details(), 1)
	val, verr := ce.Details()[0].Value()
	require.NoError(t, verr)
	assert.Equal(t, domainerr.ReasonConflict, val.(*v1.ErrorDetail).Reason)
	assert.Contains(t, err.Error(), domainerr.ConflictMessage)

	require.NoError(t, <-closed, "the other transaction goes on once the RPC is gone")
	require.NoError(t, t0.Rollback().Error)
	_, err = gbh.RevokeManagerInvite(ownerCtx, connect.NewRequest(&v1.RevokeManagerInviteRequest{InviteId: inv.Msg.Invite.Id}))
	require.NoError(t, err, "the same call succeeds once nothing blocks it")
}

// waitForLockWaits waits until n sessions of the test database wait on a lock.
func waitForLockWaits(t *testing.T, db *gorm.DB, n int) {
	t.Helper()
	require.Eventually(t, func() bool {
		var c int
		require.NoError(t, db.Raw(`SELECT count(*) FROM pg_stat_activity WHERE datname = current_database() AND wait_event_type = 'Lock'`).Scan(&c).Error)
		return c >= n
	}, 5*time.Second, 5*time.Millisecond, "fewer than %d calls waited", n)
}
