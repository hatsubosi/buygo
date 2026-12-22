package service_test

import (
	"context"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/hatsubosi/buygo/api/internal/domain/user"
	"github.com/hatsubosi/buygo/api/internal/service"
)

// A new account's address counts as confirmed only when it came from Discord
// or Google, which hand over verified addresses only.
func TestRule_NT02_NewAccounts(t *testing.T) {
	e := newUserEnv(t)
	login := service.NewIdentityLoginService(e.users, e.identities, e.clk.Now)
	for _, c := range []struct {
		provider  user.Provider
		email     string
		confirmed bool
	}{
		{user.ProviderDiscord, "a@example.com", true},
		{user.ProviderGoogle, "b@example.com", true},
		{user.ProviderLine, "c@example.com", false},
		{user.ProviderDiscord, "", false},
	} {
		u, err := login.Login(context.Background(), c.provider, service.ExternalProfile{
			Subject: string(c.provider) + c.email, DisplayName: "n", Email: c.email})
		require.NoError(t, err)
		got, err := e.users.GetByID(context.Background(), u.ID)
		require.NoError(t, err)
		if c.confirmed {
			if assert.NotNil(t, got.EmailConfirmedAt, "%s %q", c.provider, c.email) {
				assert.True(t, got.EmailConfirmedAt.Equal(userT0))
			}
		} else {
			assert.Nil(t, got.EmailConfirmedAt, "%s %q", c.provider, c.email)
		}
		assert.True(t, got.NotifyActivity, "the switches' defaults")
		assert.False(t, got.NotifyDeadline)
	}
}
