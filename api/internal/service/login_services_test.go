package service_test

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"

	"github.com/hatsubosi/buygo/api/internal/adapter/repository/postgres"
	"github.com/hatsubosi/buygo/api/internal/domain/auth"
	"github.com/hatsubosi/buygo/api/internal/domain/user"
	"github.com/hatsubosi/buygo/api/internal/service"
	"github.com/hatsubosi/buygo/api/internal/testutil/clock"
	"github.com/hatsubosi/buygo/api/internal/testutil/fixtures"
	"github.com/hatsubosi/buygo/api/internal/testutil/pgtest"
)

var loginT0 = time.Date(2026, 3, 1, 9, 0, 0, 0, time.UTC)

type loginRepos struct {
	db         *gorm.DB
	clk        *clock.Fake
	users      user.Repository
	identities user.IdentityRepository
	sessions   user.SessionRepository
	tokens     user.AccessTokenRepository
}

func newLoginRepos(t *testing.T) loginRepos {
	db := pgtest.New(t)
	return loginRepos{
		db: db, clk: clock.New(loginT0),
		users: postgres.NewUserRepository(db), identities: postgres.NewIdentityRepository(db),
		sessions: postgres.NewSessionRepository(db), tokens: postgres.NewAccessTokenRepository(db),
	}
}

func (r loginRepos) sessionSvc() *service.SessionService {
	return service.NewSessionService(r.users, r.sessions, r.tokens, r.clk.Now)
}

func TestCleanDisplayName(t *testing.T) {
	fifty := strings.Repeat("團", 50)
	cases := []struct{ display, account, want string }{
		{"Ann", "ann", "Ann"},
		{"  Ann ", "", "Ann"},
		{"", "ann", "ann"},
		{" \t", " ann ", "ann"},
		{"", "", "使用者"},
		{" ", " ", "使用者"},
		{fifty + "購", "", fifty},
		{strings.Repeat("a", 50), "", strings.Repeat("a", 50)},
		{"\xff", "", "使用者"},
	}
	for _, c := range cases {
		assert.Equal(t, c.want, service.CleanDisplayName(c.display, c.account), "%q / %q", c.display, c.account)
	}
}

func TestIdentityLoginService(t *testing.T) {
	ctx := context.Background()

	t.Run("first login creates the user, later logins reuse it unchanged", func(t *testing.T) {
		r := newLoginRepos(t)
		svc := service.NewIdentityLoginService(r.users, r.identities, r.clk.Now)
		u, err := svc.Login(ctx, user.ProviderLine, service.ExternalProfile{Subject: "U1", DisplayName: " 小明 ", AvatarURL: "https://a/p", Email: "m@example.test"})
		require.NoError(t, err)
		assert.Equal(t, "小明", u.DisplayName)
		assert.Equal(t, "https://a/p", u.AvatarURL)
		assert.Equal(t, "m@example.test", u.Email)
		assert.Equal(t, user.RoleUser, u.Role)
		assert.True(t, u.CreatedAt.Equal(loginT0))

		again, err := svc.Login(ctx, user.ProviderLine, service.ExternalProfile{Subject: "U1", DisplayName: "New", AvatarURL: "https://b", Email: "x@example.test"})
		require.NoError(t, err)
		assert.Equal(t, u.ID, again.ID)
		assert.Equal(t, "小明", again.DisplayName)
		assert.Equal(t, "https://a/p", again.AvatarURL)

		other, err := svc.Login(ctx, user.ProviderGoogle, service.ExternalProfile{Subject: "U1", Email: "m@example.test"})
		require.NoError(t, err)
		assert.NotEqual(t, u.ID, other.ID, "same subject at another provider is another user")
		assert.Equal(t, "使用者", other.DisplayName)
	})

	t.Run("a long avatar URL is dropped", func(t *testing.T) {
		r := newLoginRepos(t)
		svc := service.NewIdentityLoginService(r.users, r.identities, r.clk.Now)
		u, err := svc.Login(ctx, user.ProviderGoogle, service.ExternalProfile{Subject: "g", AvatarURL: strings.Repeat("a", 2001)})
		require.NoError(t, err)
		assert.Empty(t, u.AvatarURL)
		u, err = svc.Login(ctx, user.ProviderGoogle, service.ExternalProfile{Subject: "g2", AvatarURL: strings.Repeat("a", 2000)})
		require.NoError(t, err)
		assert.Len(t, u.AvatarURL, 2000, "exactly 2,000 is kept")
	})

	t.Run("link", func(t *testing.T) {
		r := newLoginRepos(t)
		svc := service.NewIdentityLoginService(r.users, r.identities, r.clk.Now)
		ann, err := svc.Login(ctx, user.ProviderDiscord, service.ExternalProfile{Subject: "d-ann", DisplayName: "Ann"})
		require.NoError(t, err)
		bob, err := svc.Login(ctx, user.ProviderGoogle, service.ExternalProfile{Subject: "g-bob", DisplayName: "Bob"})
		require.NoError(t, err)

		require.NoError(t, svc.Link(ctx, ann.ID, user.ProviderGoogle, "g-ann"))
		require.NoError(t, svc.Link(ctx, ann.ID, user.ProviderGoogle, "g-ann"), "linking it again is a no-op")
		assert.ErrorIs(t, svc.Link(ctx, ann.ID, user.ProviderGoogle, "g-ann-2"), service.ErrProviderAlreadyLinked)
		assert.ErrorIs(t, svc.Link(ctx, ann.ID, user.ProviderGoogle, "g-bob"), service.ErrIdentityTaken)
		assert.ErrorIs(t, svc.Link(ctx, bob.ID, user.ProviderDiscord, "d-ann"), service.ErrIdentityTaken)

		list, err := r.identities.ListByUser(ctx, ann.ID)
		require.NoError(t, err)
		assert.Len(t, list, 2)
	})
}

func TestDevLoginService(t *testing.T) {
	ctx := context.Background()
	r := newLoginRepos(t)
	svc := service.NewDevLoginService(r.users, r.identities, r.clk.Now)

	u, err := svc.Login(ctx, "alice", user.RoleOrganizer)
	require.NoError(t, err)
	assert.Equal(t, "alice", u.DisplayName)
	assert.Equal(t, user.RoleOrganizer, u.Role)

	again, err := svc.Login(ctx, "alice", user.RoleUser)
	require.NoError(t, err)
	assert.Equal(t, u.ID, again.ID)
	assert.Equal(t, user.RoleUser, again.Role, "each dev login sets the role")

	require.NoError(t, r.users.Suspend(ctx, u.ID, r.clk.Now()))
	sus, err := svc.Login(ctx, "alice", user.RoleSysAdmin)
	require.NoError(t, err)
	assert.NotNil(t, sus.SuspendedAt)
	assert.Equal(t, user.RoleUser, sus.Role, "a suspended user's role is left alone")
}

func TestSessionService(t *testing.T) {
	ctx := context.Background()

	t.Run("sessions", func(t *testing.T) {
		r := newLoginRepos(t)
		svc := r.sessionSvc()
		u := fixtures.User(t, r.db, "buyer-1", user.RoleUser)
		p, err := svc.CreateSession(ctx, u.ID)
		require.NoError(t, err)

		a, err := svc.AuthenticateSession(ctx, p)
		require.NoError(t, err)
		require.NotNil(t, a)
		assert.Equal(t, u.ID, a.User.ID)
		assert.False(t, a.ViaToken)
		assert.Zero(t, a.RenewMaxAge)

		a, err = svc.AuthenticateSession(ctx, "unknown")
		require.NoError(t, err)
		assert.Nil(t, a)

		r.clk.Advance(2 * time.Hour)
		a, err = svc.AuthenticateSession(ctx, p)
		require.NoError(t, err)
		assert.Equal(t, int((30 * 24 * time.Hour).Seconds()), a.RenewMaxAge)

		require.NoError(t, svc.DeleteUserSessions(ctx, u.ID))
		a, err = svc.AuthenticateSession(ctx, p)
		require.NoError(t, err)
		assert.Nil(t, a)

		p2, err := svc.CreateSession(ctx, u.ID)
		require.NoError(t, err)
		r.clk.Advance(30 * 24 * time.Hour)
		n, err := svc.PurgeExpired(ctx, r.clk.Now())
		require.NoError(t, err)
		assert.Equal(t, int64(1), n)
		a, err = svc.AuthenticateSession(ctx, p2)
		require.NoError(t, err)
		assert.Nil(t, a)

		_, err = svc.CreateSession(ctx, fixtures.ID("nobody"))
		assert.Error(t, err, "a session needs an existing user")
	})

	t.Run("tokens", func(t *testing.T) {
		r := newLoginRepos(t)
		svc := r.sessionSvc()
		u := fixtures.User(t, r.db, "buyer-1", user.RoleUser)
		tok, err := svc.CreateAccessToken(ctx, u.ID, "ci", loginT0.Add(time.Hour))
		require.NoError(t, err)
		assert.True(t, strings.HasPrefix(tok, service.TokenPrefix))

		stored, err := r.tokens.GetByTokenHash(ctx, auth.HashSecret(tok))
		require.NoError(t, err)
		assert.Equal(t, "ci", stored.Name)

		a, err := svc.AuthenticateToken(ctx, "Bearer "+tok)
		require.NoError(t, err)
		assert.Equal(t, u.ID, a.User.ID)
		assert.True(t, a.ViaToken)

		for _, h := range []string{"", tok, "Bearer ", "Bearer bgo_", "Bearer bgo_" + strings.Repeat("A", 43)} {
			_, err := svc.AuthenticateToken(ctx, h)
			assert.ErrorIs(t, err, service.ErrInvalidToken, h)
		}

		r.clk.Advance(time.Hour)
		_, err = svc.AuthenticateToken(ctx, "Bearer "+tok)
		assert.ErrorIs(t, err, service.ErrInvalidToken, "expired")

		_, err = svc.CreateAccessToken(ctx, fixtures.ID("nobody"), "x", loginT0.Add(time.Hour))
		assert.Error(t, err, "a token needs an existing user")
	})
}
