package service_test

import (
	"context"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/hatsubosi/buygo/api/internal/domain/groupbuy"
	"github.com/hatsubosi/buygo/api/internal/domain/user"
	"github.com/hatsubosi/buygo/api/internal/service"
	"github.com/hatsubosi/buygo/api/internal/testutil/fixtures"
)

// withProxy sends the proxy settings (PX-01).
func withProxy(open bool, limit int) func(*service.GroupBuySettingsInput) {
	return func(in *service.GroupBuySettingsInput) {
		in.Proxy = &service.ProxySettingsInput{ProposalsOpen: open, PendingLimit: limit}
	}
}

// proxySettings is what the group buy holds, read by ctx.
func proxySettings(t *testing.T, e *gbEnv, ctx context.Context, id string) (bool, int) {
	t.Helper()
	v, err := e.svc.GetGroupBuy(ctx, id)
	require.NoError(t, err)
	return v.GroupBuy.ProposalsOpen, v.GroupBuy.ProposalPendingLimit
}

func TestRule_PX01_SettingsDefaultsAndBounds(t *testing.T) {
	e := newGBEnv(t)
	// Created without them: off, 20.
	id := e.create(t, nil)
	open, limit := proxySettings(t, e, e.orgCtx, id)
	assert.False(t, open)
	assert.Equal(t, 20, limit)

	// Sent: kept as sent; a limit of 0 is 20.
	for _, c := range []struct{ sent, want int }{{1, 1}, {50, 50}, {0, 20}} {
		made := e.create(t, withProxy(true, c.sent))
		open, limit = proxySettings(t, e, e.orgCtx, made)
		assert.True(t, open)
		assert.Equal(t, c.want, limit, "created with %d", c.sent)

		_, _, err := e.update(id, withProxy(true, c.sent))
		require.NoError(t, err)
		_, limit = proxySettings(t, e, e.orgCtx, id)
		assert.Equal(t, c.want, limit, "updated to %d", c.sent)
	}

	// Outside 1 to 50: InvalidArgument, nothing written.
	_, _, err := e.update(id, withProxy(true, 7))
	require.NoError(t, err)
	for _, bad := range []int{-1, 51} {
		_, err := e.svc.CreateGroupBuy(e.orgCtx, withSettings(withProxy(true, bad)))
		require.ErrorIs(t, err, service.ErrInvalidArgument, "create with %d", bad)
		_, _, err = e.update(id, withProxy(false, bad))
		require.ErrorIs(t, err, service.ErrInvalidArgument, "update to %d", bad)
	}
	open, limit = proxySettings(t, e, e.orgCtx, id)
	assert.True(t, open)
	assert.Equal(t, 7, limit)

	// Everyone who can read the group buy reads them.
	e.setStatus(t, id, groupbuy.GroupBuyStatusActive)
	member := fixtures.User(t, e.db, "member", user.RoleUser)
	for name, ctx := range map[string]context.Context{"guest": context.Background(), "member": fixtures.AuthContext(member)} {
		open, limit = proxySettings(t, e, ctx, id)
		assert.True(t, open, name)
		assert.Equal(t, 7, limit, name)
	}
}

func TestRule_PX01_UpdateWithoutProxyKeepsIt(t *testing.T) {
	e := newGBEnv(t)
	id := e.create(t, withProxy(true, 3))
	v, _, err := e.update(id, func(in *service.GroupBuySettingsInput) { in.Title = "new title" })
	require.NoError(t, err)
	assert.True(t, v.GroupBuy.ProposalsOpen)
	assert.Equal(t, 3, v.GroupBuy.ProposalPendingLimit)
	open, limit := proxySettings(t, e, e.orgCtx, id)
	assert.True(t, open)
	assert.Equal(t, 3, limit)

	// Sent, it replaces both, off included.
	_, _, err = e.update(id, withProxy(false, 4))
	require.NoError(t, err)
	open, limit = proxySettings(t, e, e.orgCtx, id)
	assert.False(t, open)
	assert.Equal(t, 4, limit)
}
