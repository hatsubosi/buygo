package service_test

import (
	"context"
	"fmt"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/hatsubosi/buygo/api/internal/adapter/repository/postgres"
	"github.com/hatsubosi/buygo/api/internal/domain/user"
	"github.com/hatsubosi/buygo/api/internal/service"
	"github.com/hatsubosi/buygo/api/internal/testutil/fixtures"
)

// fiveLetters gets the five confirmation letters one person may have sent.
func (e *addrEnv) fiveLetters(t *testing.T) {
	t.Helper()
	for i := range 5 {
		e.clk.Advance(2 * time.Minute)
		require.NoError(t, e.addr.RequestConfirmation(e.ctx, fmt.Sprintf("victim%d@example.com", i)))
		require.Equal(t, 1, e.send(t))
	}
	e.clk.Advance(2 * time.Minute)
}

func (e *addrEnv) refused(t *testing.T, ctx context.Context, why string) {
	t.Helper()
	assert.ErrorIs(t, e.addr.RequestConfirmation(ctx, "victim9@example.com"), service.ErrResourceExhausted, why)
}

// The letters count against every login of the person who asked, so signing
// in again with any of them finds them counted.
func TestRule_NT10_EveryIdentityCounts(t *testing.T) {
	e := newAddrEnv(t)
	e.identity(t, e.u.ID, "line", "l-subject")
	e.identity(t, e.u.ID, "discord", "d-subject")
	e.fiveLetters(t)
	require.NoError(t, service.NewAccountService(postgres.NewAccountRepository(e.db), e.clk.Now).DeleteMe(e.ctx, e.u.DisplayName))
	for _, provider := range []string{"line", "discord"} {
		again := fixtures.User(t, e.db, "again-"+provider, user.RoleUser)
		e.identity(t, again.ID, provider, provider[:1]+"-subject")
		e.refused(t, fixtures.AuthContext(again), provider)
		e.exec(t, `DELETE FROM user_identities WHERE user_id = ?`, again.ID)
	}
}

// Linking another login, or unlinking the one used, does not start over.
func TestRule_NT10_ChangingLoginsDoesNotReset(t *testing.T) {
	e := newAddrEnv(t)
	e.identity(t, e.u.ID, "line", "l-subject")
	e.fiveLetters(t)
	e.identity(t, e.u.ID, "discord", "a-subject")
	e.refused(t, e.ctx, "a login that sorts first was linked")
	e.exec(t, `DELETE FROM user_identities WHERE user_id = ? AND provider = 'line'`, e.u.ID)
	e.refused(t, e.ctx, "the login the letters were asked with was unlinked")
}
