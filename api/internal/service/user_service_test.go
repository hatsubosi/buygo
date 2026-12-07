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
	"github.com/hatsubosi/buygo/api/internal/domain/event"
	"github.com/hatsubosi/buygo/api/internal/domain/user"
	"github.com/hatsubosi/buygo/api/internal/service"
	"github.com/hatsubosi/buygo/api/internal/testutil/clock"
	"github.com/hatsubosi/buygo/api/internal/testutil/fixtures"
	"github.com/hatsubosi/buygo/api/internal/testutil/pgtest"
)

var userT0 = time.Date(2026, 3, 1, 9, 0, 0, 0, time.UTC)

type userEnv struct {
	db         *gorm.DB
	clk        *clock.Fake
	svc        *service.UserService
	users      user.Repository
	identities user.IdentityRepository
	tokens     user.AccessTokenRepository
}

func newUserEnv(t *testing.T) *userEnv {
	t.Helper()
	db := pgtest.New(t)
	clk := clock.New(userT0)
	e := &userEnv{
		db:         db,
		clk:        clk,
		users:      postgres.NewUserRepository(db),
		identities: postgres.NewIdentityRepository(db),
		tokens:     postgres.NewAccessTokenRepository(db),
	}
	sessions := service.NewSessionService(e.users, postgres.NewSessionRepository(db), e.tokens, clk.Now)
	e.svc = service.NewUserService(e.users, e.identities, e.tokens, postgres.NewManagementRepository(db), postgres.NewUserAdminRepository(db), sessions, clk.Now)
	return e
}

// link gives u an identity at provider.
func (e *userEnv) link(t *testing.T, u *user.User, provider user.Provider) {
	t.Helper()
	require.NoError(t, e.identities.Create(context.Background(), &user.Identity{
		ID:        fixtures.ID("identity-" + u.ID + string(provider)),
		UserID:    u.ID,
		Provider:  provider,
		Subject:   "subject-" + u.ID + string(provider),
		CreatedAt: userT0,
	}))
}

func viaToken(u *user.User) context.Context {
	return auth.NewContext(context.Background(), auth.Identity{UserID: u.ID, Role: u.Role, ViaToken: true})
}

func TestRule_AU04_CannotUnlinkLastIdentity(t *testing.T) {
	e := newUserEnv(t)
	u := fixtures.User(t, e.db, "user-1", user.RoleUser)
	e.link(t, u, user.ProviderDiscord)
	ctx := fixtures.AuthContext(u)

	_, err := e.svc.UnlinkIdentity(ctx, user.ProviderDiscord)
	require.ErrorIs(t, err, service.ErrLastIdentity)
	ids, err := e.identities.ListByUser(context.Background(), u.ID)
	require.NoError(t, err)
	assert.Len(t, ids, 1, "the last identity stays")

	e.link(t, u, user.ProviderGoogle)
	me, err := e.svc.UnlinkIdentity(ctx, user.ProviderDiscord)
	require.NoError(t, err)
	assert.Equal(t, []user.Provider{user.ProviderGoogle}, me.Providers)

	_, err = e.svc.UnlinkIdentity(ctx, user.ProviderGoogle)
	require.ErrorIs(t, err, service.ErrLastIdentity)

	_, err = e.svc.UnlinkIdentity(ctx, user.ProviderLine)
	require.ErrorIs(t, err, service.ErrNotFound, "an unlinked provider is NotFound")
}

func TestRule_TK01_TokenPlaintextReturnedOnce(t *testing.T) {
	e := newUserEnv(t)
	u := fixtures.User(t, e.db, "organizer-1", user.RoleOrganizer)
	ctx := fixtures.AuthContext(u)
	expires := userT0.Add(30 * 24 * time.Hour)

	tok, plaintext, err := e.svc.CreateAccessToken(ctx, "script", expires)
	require.NoError(t, err)
	assert.True(t, strings.HasPrefix(plaintext, service.TokenPrefix))
	assert.Equal(t, "script", tok.Name)
	assert.True(t, tok.ExpiresAt.Equal(expires))

	var row struct{ TokenHash []byte }
	require.NoError(t, e.db.Raw(`SELECT token_hash FROM access_tokens WHERE id = ?`, tok.ID).Scan(&row).Error)
	assert.Equal(t, auth.HashSecret(plaintext), row.TokenHash, "only the hash is stored")

	list, err := e.svc.ListAccessTokens(ctx)
	require.NoError(t, err)
	require.Len(t, list, 1)
	assert.Equal(t, tok.ID, list[0].ID)
	assert.Empty(t, list[0].TokenHash, "the list carries no token material")
}

func TestRule_TK04_OnlyManagersCanCreateTokens(t *testing.T) {
	e := newUserEnv(t)
	expires := userT0.Add(24 * time.Hour)
	create := func(u *user.User) error {
		_, _, err := e.svc.CreateAccessToken(fixtures.AuthContext(u), "t", expires)
		return err
	}

	plain := fixtures.User(t, e.db, "user-1", user.RoleUser)
	require.ErrorIs(t, create(plain), service.ErrPermissionDenied)

	require.NoError(t, create(fixtures.User(t, e.db, "organizer-1", user.RoleOrganizer)))
	require.NoError(t, create(fixtures.User(t, e.db, "admin-1", user.RoleSysAdmin)))

	// Creator of a group buy, no longer an organizer.
	gbSvc := service.NewGroupBuyService(postgres.NewGroupBuyRepository(e.db), time.Now)
	creator := fixtures.User(t, e.db, "creator-1", user.RoleOrganizer)
	_, err := gbSvc.CreateGroupBuy(fixtures.AuthContext(creator), service.GroupBuySettingsInput{Title: "GB", SourceCurrency: "JPY", ExchangeRate: "0.23"})
	require.NoError(t, err)
	creator.Role = user.RoleUser
	require.NoError(t, e.users.Update(context.Background(), creator))
	require.NoError(t, create(creator))

	// Manager of someone else's event.
	manager := fixtures.User(t, e.db, "manager-1", user.RoleUser)
	evSvc := service.NewEventService(postgres.NewEventRepository(e.db))
	host := fixtures.User(t, e.db, "host-1", user.RoleOrganizer)
	_, err = evSvc.CreateEvent(fixtures.AuthContext(host), "E", "d", "", "",
		userT0, userT0.Add(time.Hour), nil, nil, false, []string{manager.ID}, []*event.EventItem{}, nil)
	require.NoError(t, err)
	require.NoError(t, create(manager))

	_, _, err = e.svc.CreateAccessToken(context.Background(), "t", expires)
	require.ErrorIs(t, err, service.ErrUnauthorized)
}

func TestCreateAccessToken_Validation(t *testing.T) {
	e := newUserEnv(t)
	ctx := fixtures.AuthContext(fixtures.User(t, e.db, "organizer-1", user.RoleOrganizer))
	cases := map[string]struct {
		name    string
		expires time.Time
	}{
		"empty name":      {"", userT0.Add(time.Hour)},
		"blank name":      {"   ", userT0.Add(time.Hour)},
		"name too long":   {strings.Repeat("字", 51), userT0.Add(time.Hour)},
		"expired":         {"t", userT0.Add(-time.Second)},
		"expires now":     {"t", userT0},
		"beyond one year": {"t", userT0.AddDate(1, 0, 1)},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			_, _, err := e.svc.CreateAccessToken(ctx, c.name, c.expires)
			require.ErrorIs(t, err, service.ErrInvalidArgument)
		})
	}

	_, _, err := e.svc.CreateAccessToken(ctx, strings.Repeat("字", 50), userT0.AddDate(1, 0, 0))
	require.NoError(t, err, "50 characters and exactly one year are allowed")
}

func TestRule_TK05_TokenCannotMintTokensOrAdminister(t *testing.T) {
	e := newUserEnv(t)
	u := fixtures.User(t, e.db, "organizer-1", user.RoleOrganizer)
	e.link(t, u, user.ProviderDiscord)
	e.link(t, u, user.ProviderGoogle)

	_, _, err := e.svc.CreateAccessToken(viaToken(u), "t", userT0.Add(time.Hour))
	require.ErrorIs(t, err, service.ErrPermissionDenied)

	_, err = e.svc.UnlinkIdentity(viaToken(u), user.ProviderDiscord)
	require.ErrorIs(t, err, service.ErrPermissionDenied)
	ids, err := e.identities.ListByUser(context.Background(), u.ID)
	require.NoError(t, err)
	assert.Len(t, ids, 2, "nothing was unlinked")

	toks, err := e.tokens.ListByUser(context.Background(), u.ID)
	require.NoError(t, err)
	assert.Empty(t, toks, "nothing was minted")
}

func TestRule_HM03_ManagesAnythingFlag(t *testing.T) {
	e := newUserEnv(t)
	flag := func(u *user.User) bool {
		t.Helper()
		me, err := e.svc.GetMe(fixtures.AuthContext(u))
		require.NoError(t, err)
		require.NotNil(t, me)
		return me.ManagesAnything
	}

	assert.False(t, flag(fixtures.User(t, e.db, "user-1", user.RoleUser)))
	assert.True(t, flag(fixtures.User(t, e.db, "organizer-1", user.RoleOrganizer)))
	assert.True(t, flag(fixtures.User(t, e.db, "admin-1", user.RoleSysAdmin)))

	gbSvc := service.NewGroupBuyService(postgres.NewGroupBuyRepository(e.db), time.Now)
	evSvc := service.NewEventService(postgres.NewEventRepository(e.db))
	creator := fixtures.User(t, e.db, "creator-1", user.RoleOrganizer)
	host := fixtures.User(t, e.db, "host-1", user.RoleOrganizer)
	gbManager := fixtures.User(t, e.db, "gb-manager", user.RoleUser)
	evManager := fixtures.User(t, e.db, "ev-manager", user.RoleUser)
	evCreator := fixtures.User(t, e.db, "ev-creator", user.RoleOrganizer)

	gb, err := gbSvc.CreateGroupBuy(fixtures.AuthContext(creator), service.GroupBuySettingsInput{Title: "GB", SourceCurrency: "JPY", ExchangeRate: "0.23"})
	require.NoError(t, err)
	fixtures.GroupBuyManager(t, e.db, gb.GroupBuy.ID, gbManager.ID)
	_, err = evSvc.CreateEvent(fixtures.AuthContext(evCreator), "E1", "d", "", "",
		userT0, userT0.Add(time.Hour), nil, nil, false, nil, []*event.EventItem{}, nil)
	require.NoError(t, err)
	_, err = evSvc.CreateEvent(fixtures.AuthContext(host), "E2", "d", "", "",
		userT0, userT0.Add(time.Hour), nil, nil, false, []string{evManager.ID}, []*event.EventItem{}, nil)
	require.NoError(t, err)

	creator.Role, evCreator.Role = user.RoleUser, user.RoleUser
	require.NoError(t, e.users.Update(context.Background(), creator))
	require.NoError(t, e.users.Update(context.Background(), evCreator))
	assert.True(t, flag(creator), "creator of a group buy, now a plain user")
	assert.True(t, flag(evCreator), "creator of an event")
	assert.True(t, flag(gbManager), "manager of a group buy")
	assert.True(t, flag(evManager), "manager of an event")

	// Removed straight in SQL: removing managers is work item 2-5.
	require.NoError(t, e.db.Exec(`DELETE FROM group_buy_managers WHERE group_buy_id = ? AND user_id = ?`, gb.GroupBuy.ID, gbManager.ID).Error)
	assert.False(t, flag(gbManager), "a removed manager no longer counts")

	me, err := e.svc.GetMe(context.Background())
	require.NoError(t, err)
	assert.Nil(t, me, "a guest gets nothing")
}

func TestGetMe_ReturnsLinkedProviders(t *testing.T) {
	e := newUserEnv(t)
	u := fixtures.User(t, e.db, "user-1", user.RoleUser)
	e.link(t, u, user.ProviderLine)
	e.link(t, u, user.ProviderDiscord)

	me, err := e.svc.GetMe(fixtures.AuthContext(u))
	require.NoError(t, err)
	assert.Equal(t, u.ID, me.User.ID)
	assert.ElementsMatch(t, []user.Provider{user.ProviderLine, user.ProviderDiscord}, me.Providers)

	_, err = e.svc.GetMe(fixtures.AuthContext(&user.User{ID: fixtures.ID("deleted"), Role: user.RoleUser}))
	require.ErrorIs(t, err, service.ErrNotFound)
}

func TestUpdateMe_DisplayName(t *testing.T) {
	e := newUserEnv(t)
	u := fixtures.User(t, e.db, "user-1", user.RoleUser)
	ctx := fixtures.AuthContext(u)

	me, err := e.svc.UpdateMe(ctx, "  新名字  ", "", "")
	require.NoError(t, err)
	assert.Equal(t, "新名字", me.User.DisplayName, "trimmed")
	stored, err := e.users.GetByID(context.Background(), u.ID)
	require.NoError(t, err)
	assert.Equal(t, "新名字", stored.DisplayName)

	for name, bad := range map[string]string{
		"empty":    "",
		"blank":    "  \t ",
		"too long": strings.Repeat("字", 51),
	} {
		_, err := e.svc.UpdateMe(ctx, bad, "", "")
		require.ErrorIs(t, err, service.ErrInvalidArgument, name)
	}
	_, err = e.svc.UpdateMe(ctx, strings.Repeat("字", 50), "", "")
	require.NoError(t, err, "50 characters (not bytes) are allowed")

	_, err = e.svc.UpdateMe(context.Background(), "x", "", "")
	require.ErrorIs(t, err, service.ErrUnauthorized)
}

func TestUpdateMe_DefaultContact(t *testing.T) {
	e := newUserEnv(t)
	u := fixtures.User(t, e.db, "user-1", user.RoleUser)
	ctx := fixtures.AuthContext(u)
	stored := func() (platform, handle *string) {
		t.Helper()
		var row struct{ P, H *string }
		require.NoError(t, e.db.Raw(`SELECT default_contact_platform AS p, default_contact_handle AS h FROM users WHERE id = ?`, u.ID).Scan(&row).Error)
		return row.P, row.H
	}

	me, err := e.svc.UpdateMe(ctx, "Name", "line", " my-line ")
	require.NoError(t, err)
	assert.Equal(t, "line", me.User.DefaultContactPlatform)
	assert.Equal(t, "my-line", me.User.DefaultContactHandle)
	p, h := stored()
	require.NotNil(t, p)
	require.NotNil(t, h)
	assert.Equal(t, "line", *p)
	assert.Equal(t, "my-line", *h)

	// CONTACT_PLATFORM_UNSPECIFIED (or an unset contact) reaches the service as an empty platform.
	_, err = e.svc.UpdateMe(ctx, "Name", "", "ignored")
	require.NoError(t, err)
	p, h = stored()
	assert.Nil(t, p, "platform cleared to NULL")
	assert.Nil(t, h, "handle cleared to NULL")

	for name, c := range map[string][2]string{
		"unknown platform": {"fax", "x"},
		"empty handle":     {"line", "  "},
		"handle too long":  {"line", strings.Repeat("a", 101)},
	} {
		_, err := e.svc.UpdateMe(ctx, "Name", c[0], c[1])
		require.ErrorIs(t, err, service.ErrInvalidArgument, name)
	}
}

func TestRevokeAccessToken_OwnOnly(t *testing.T) {
	e := newUserEnv(t)
	a := fixtures.User(t, e.db, "organizer-a", user.RoleOrganizer)
	b := fixtures.User(t, e.db, "organizer-b", user.RoleOrganizer)
	expires := userT0.Add(time.Hour)
	tokA, _, err := e.svc.CreateAccessToken(fixtures.AuthContext(a), "a", expires)
	require.NoError(t, err)
	_, _, err = e.svc.CreateAccessToken(fixtures.AuthContext(b), "b", expires)
	require.NoError(t, err)

	listB, err := e.svc.ListAccessTokens(fixtures.AuthContext(b))
	require.NoError(t, err)
	require.Len(t, listB, 1)
	assert.Equal(t, "b", listB[0].Name, "only your own tokens are listed")

	err = e.svc.RevokeAccessToken(fixtures.AuthContext(b), tokA.ID)
	require.ErrorIs(t, err, service.ErrNotFound, "someone else's token is NotFound")
	err = e.svc.RevokeAccessToken(fixtures.AuthContext(b), fixtures.ID("no-such-token"))
	require.ErrorIs(t, err, service.ErrNotFound)

	e.clk.Advance(time.Minute)
	require.NoError(t, e.svc.RevokeAccessToken(fixtures.AuthContext(a), tokA.ID))
	listA, err := e.svc.ListAccessTokens(fixtures.AuthContext(a))
	require.NoError(t, err)
	require.Len(t, listA, 1)
	require.NotNil(t, listA[0].RevokedAt)
	assert.True(t, listA[0].RevokedAt.Equal(userT0.Add(time.Minute)), "revoked_at comes from the injected clock")

	_, err = e.svc.ListAccessTokens(context.Background())
	require.ErrorIs(t, err, service.ErrUnauthorized)
	require.ErrorIs(t, e.svc.RevokeAccessToken(context.Background(), tokA.ID), service.ErrUnauthorized)
}

func TestLookupUser(t *testing.T) {
	e := newUserEnv(t)
	target := fixtures.User(t, e.db, "target-1", user.RoleUser)
	plain := fixtures.User(t, e.db, "user-1", user.RoleUser)
	organizer := fixtures.User(t, e.db, "organizer-1", user.RoleOrganizer)

	_, err := e.svc.LookupUser(fixtures.AuthContext(plain), target.ID)
	require.ErrorIs(t, err, service.ErrPermissionDenied, "a plain user is refused")
	_, err = e.svc.LookupUser(context.Background(), target.ID)
	require.ErrorIs(t, err, service.ErrUnauthorized)

	got, err := e.svc.LookupUser(fixtures.AuthContext(organizer), target.ID)
	require.NoError(t, err)
	assert.Equal(t, target.ID, got.ID)
	assert.Equal(t, target.DisplayName, got.DisplayName)

	_, err = e.svc.LookupUser(fixtures.AuthContext(organizer), fixtures.ID("nobody"))
	require.ErrorIs(t, err, service.ErrNotFound)

	require.NoError(t, e.users.Suspend(context.Background(), target.ID, userT0))
	got, err = e.svc.LookupUser(fixtures.AuthContext(organizer), target.ID)
	require.NoError(t, err, "a suspended target is returned like anyone else")
	assert.Equal(t, target.ID, got.ID)
}
