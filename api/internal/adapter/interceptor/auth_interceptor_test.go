package interceptor_test

import (
	"context"
	"crypto/sha256"
	"errors"
	"net/http"
	"net/http/httptest"
	"strconv"
	"testing"
	"time"

	"connectrpc.com/connect"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"google.golang.org/protobuf/types/known/emptypb"
	"google.golang.org/protobuf/types/known/timestamppb"
	"gorm.io/gorm"

	v1 "github.com/hatsubosi/buygo/api/gen/buygo/v1"
	"github.com/hatsubosi/buygo/api/gen/buygo/v1/buygov1connect"
	"github.com/hatsubosi/buygo/api/internal/adapter/handler"
	"github.com/hatsubosi/buygo/api/internal/adapter/interceptor"
	"github.com/hatsubosi/buygo/api/internal/adapter/repository/postgres"
	"github.com/hatsubosi/buygo/api/internal/domain/auth"
	"github.com/hatsubosi/buygo/api/internal/domain/user"
	"github.com/hatsubosi/buygo/api/internal/service"
	"github.com/hatsubosi/buygo/api/internal/testutil/clock"
	"github.com/hatsubosi/buygo/api/internal/testutil/fixtures"
	"github.com/hatsubosi/buygo/api/internal/testutil/pgtest"
)

const siteOrigin = "http://buygo.test"

var t0 = time.Date(2026, 3, 1, 9, 0, 0, 0, time.UTC)

const day = 24 * time.Hour

// testEnv is a real HTTP server running the existing Connect handlers behind
// the auth interceptor, on the test database, with a fixed clock.
type testEnv struct {
	db        *gorm.DB
	clk       *clock.Fake
	svc       *service.SessionService
	users     user.Repository
	templates int
	sessions  user.SessionRepository
	tokens    user.AccessTokenRepository
	gb        buygov1connect.GroupBuyServiceClient
	userc     buygov1connect.UserServiceClient
}

func newEnv(t *testing.T) *testEnv {
	t.Helper()
	db := pgtest.New(t)
	clk := clock.New(t0)
	e := &testEnv{
		db:       db,
		clk:      clk,
		users:    postgres.NewUserRepository(db),
		sessions: postgres.NewSessionRepository(db),
		tokens:   postgres.NewAccessTokenRepository(db),
	}
	e.svc = service.NewSessionService(e.users, e.sessions, e.tokens, clk.Now)

	ai := interceptor.NewAuthInterceptor(e.svc, interceptor.Config{SiteOrigin: siteOrigin, SecureCookie: true})
	opts := connect.WithInterceptors(ai.NewUnaryInterceptor())
	mux := http.NewServeMux()
	mux.Handle(buygov1connect.NewGroupBuyServiceHandler(
		handler.NewGroupBuyHandler(service.NewGroupBuyService(postgres.NewGroupBuyRepository(db), clk.Now), ""), opts))
	mux.Handle(buygov1connect.NewUserServiceHandler(
		handler.NewUserHandler(service.NewUserService(e.users, postgres.NewIdentityRepository(db), e.tokens,
			postgres.NewManagementRepository(db), postgres.NewUserAdminRepository(db), e.svc, clk.Now),
			handler.WithAnnouncements(service.NewAnnouncementService(postgres.NewAnnouncementRepository(db), clk.Now))), opts))
	srv := httptest.NewServer(mux)
	t.Cleanup(srv.Close)

	e.gb = buygov1connect.NewGroupBuyServiceClient(srv.Client(), srv.URL)
	e.userc = buygov1connect.NewUserServiceClient(srv.Client(), srv.URL)
	return e
}

// creds is what a request carries: a session cookie, an Authorization header
// and an Origin header, each optional.
type creds struct {
	cookie        string
	authorization string
	origin        string
}

func session(plaintext string) creds { return creds{cookie: plaintext} }
func token(plaintext string) creds   { return creds{authorization: "Bearer " + plaintext} }

func (c creds) apply(h http.Header) {
	if c.cookie != "" {
		h.Set("Cookie", interceptor.SessionCookieName+"="+c.cookie)
	}
	if c.authorization != "" {
		h.Set("Authorization", c.authorization)
	}
	if c.origin != "" {
		h.Set("Origin", c.origin)
	}
}

// result is the outcome of one call: the error (nil on success) and the
// headers the response carried, from the response or from the error.
type result struct {
	err    error
	header http.Header
}

func newResult(header http.Header, err error) result {
	var ce *connect.Error
	if errors.As(err, &ce) {
		header = ce.Meta()
	}
	return result{err: err, header: header}
}

func (e *testEnv) listGroupBuys(c creds) result {
	req := connect.NewRequest(&v1.ListGroupBuysRequest{})
	c.apply(req.Header())
	resp, err := e.gb.ListGroupBuys(context.Background(), req)
	if err != nil {
		return newResult(nil, err)
	}
	return newResult(resp.Header(), nil)
}

func (e *testEnv) createGroupBuy(c creds) (*v1.GroupBuy, result) {
	req := connect.NewRequest(&v1.CreateGroupBuyRequest{Settings: &v1.GroupBuySettings{Title: "Spring order", SourceCurrency: "JPY", ExchangeRate: "0.23"}})
	c.apply(req.Header())
	resp, err := e.gb.CreateGroupBuy(context.Background(), req)
	if err != nil {
		return nil, newResult(nil, err)
	}
	return resp.Msg.GroupBuy, newResult(resp.Header(), nil)
}

// batchAdd sends two products to BatchAddProducts; the second has two named specs.
func (e *testEnv) batchAdd(c creds, groupBuyID string, dryRun bool) (*v1.BatchAddProductsResponse, result) {
	req := connect.NewRequest(&v1.BatchAddProductsRequest{GroupBuyId: groupBuyID, DryRun: dryRun, Products: []*v1.ProductInput{
		{Name: "Butter sand", PriceOriginal: "1500"},
		{Name: "Cheesecake", PriceOriginal: "1944", Specs: []*v1.SpecInput{{Name: "Plain"}, {Name: "Strawberry", PriceOriginal: "2160"}}},
	}})
	c.apply(req.Header())
	resp, err := e.gb.BatchAddProducts(context.Background(), req)
	if err != nil {
		return nil, newResult(nil, err)
	}
	return resp.Msg, newResult(resp.Header(), nil)
}

// adminOnly calls an "Admin only" RPC (CreateSpecTemplate).
func (e *testEnv) adminOnly(c creds) result {
	e.templates++
	req := connect.NewRequest(&v1.CreateSpecTemplateRequest{Template: &v1.SpecTemplate{
		Name: "template-" + strconv.Itoa(e.templates), SpecNames: []string{"S"},
	}})
	c.apply(req.Header())
	resp, err := e.gb.CreateSpecTemplate(context.Background(), req)
	if err != nil {
		return newResult(nil, err)
	}
	return newResult(resp.Header(), nil)
}

// getMe calls GetMe, a public RPC.
func (e *testEnv) getMe(c creds) (*v1.Me, result) {
	req := connect.NewRequest(&v1.GetMeRequest{})
	c.apply(req.Header())
	resp, err := e.userc.GetMe(context.Background(), req)
	if err != nil {
		return nil, newResult(nil, err)
	}
	return resp.Msg.Me, newResult(resp.Header(), nil)
}

// creatorOf reads the stored creator of a group buy: the identity the
// request acted as.
func (e *testEnv) creatorOf(t *testing.T, gb *v1.GroupBuy) string {
	t.Helper()
	var id string
	require.NoError(t, e.db.Raw(`SELECT creator_id FROM group_buys WHERE id = ?`, gb.GetId()).Scan(&id).Error)
	return id
}

func (e *testEnv) newSession(t *testing.T, u *user.User) string {
	t.Helper()
	p, err := e.svc.CreateSession(context.Background(), u.ID)
	require.NoError(t, err)
	return p
}

func (e *testEnv) newToken(t *testing.T, u *user.User, expiresAt time.Time) string {
	t.Helper()
	p, err := e.svc.CreateAccessToken(context.Background(), u.ID, "script", expiresAt)
	require.NoError(t, err)
	return p
}

func (e *testEnv) setRole(t *testing.T, u *user.User, role user.Role) {
	t.Helper()
	u.Role = role
	require.NoError(t, e.users.SetRole(context.Background(), u.ID, role))
}

func (e *testEnv) sessionRow(t *testing.T, plaintext string) *user.Session {
	t.Helper()
	s, err := e.sessions.GetByTokenHash(context.Background(), auth.HashSecret(plaintext))
	require.NoError(t, err)
	return s
}

func assertCode(t *testing.T, want connect.Code, r result, msgAndArgs ...any) {
	t.Helper()
	require.Error(t, r.err, msgAndArgs...)
	assert.Equal(t, want, connect.CodeOf(r.err), msgAndArgs...)
}

func assertOK(t *testing.T, r result, msgAndArgs ...any) {
	t.Helper()
	require.NoError(t, r.err, msgAndArgs...)
}

func errorReason(t *testing.T, err error) string {
	t.Helper()
	var ce *connect.Error
	require.True(t, errors.As(err, &ce))
	for _, d := range ce.Details() {
		v, derr := d.Value()
		require.NoError(t, derr)
		if detail, ok := v.(*v1.ErrorDetail); ok {
			return detail.Reason
		}
	}
	return ""
}

// sessionCookie returns the buygo_session cookie a response set, or nil.
func sessionCookie(t *testing.T, h http.Header) *http.Cookie {
	t.Helper()
	var found *http.Cookie
	for _, line := range h.Values("Set-Cookie") {
		c, err := http.ParseSetCookie(line)
		require.NoError(t, err)
		if c.Name == interceptor.SessionCookieName {
			require.Nil(t, found, "buygo_session set twice")
			found = c
		}
	}
	return found
}

func TestRule_AU05_SessionTokenStoredHashedOnly(t *testing.T) {
	t.Run("only the hash is stored", func(t *testing.T) {
		e := newEnv(t)
		u := fixtures.User(t, e.db, "buyer-1", user.RoleUser)
		p := e.newSession(t, u)

		sum := sha256.Sum256([]byte(p))
		s := e.sessionRow(t, p)
		assert.Equal(t, sum[:], s.TokenHash)
		assert.Equal(t, u.ID, s.UserID)
		assert.Equal(t, t0, s.CreatedAt.UTC())
		assert.Equal(t, t0, s.LastSeenAt.UTC())
		assert.Equal(t, t0.Add(30*day), s.ExpiresAt.UTC())

		var withPlaintext int64
		require.NoError(t, e.db.Raw(
			`SELECT count(*) FROM sessions WHERE token_hash = ? OR encode(token_hash, 'escape') LIKE ?`,
			[]byte(p), "%"+p+"%").Scan(&withPlaintext).Error)
		assert.Zero(t, withPlaintext, "the plaintext must not be stored")

		p2 := e.newSession(t, u)
		assert.NotEqual(t, p, p2, "every session gets a fresh secret")
	})

	t.Run("sliding expiry re-sends the cookie with the new lifetime", func(t *testing.T) {
		e := newEnv(t)
		u := fixtures.User(t, e.db, "organizer-1", user.RoleOrganizer)
		p := e.newSession(t, u)

		// Within the hour: nothing is updated and no cookie is sent.
		e.clk.Advance(59 * time.Minute)
		r := e.listGroupBuys(session(p))
		assertOK(t, r)
		assert.Nil(t, sessionCookie(t, r.header))
		s := e.sessionRow(t, p)
		assert.Equal(t, t0, s.LastSeenAt.UTC())
		assert.Equal(t, t0.Add(30*day), s.ExpiresAt.UTC())

		// Past the hour: last_seen_at and expires_at move, and the same
		// response carries the cookie again with Max-Age = new expiry - now.
		e.clk.Advance(2 * time.Minute)
		now := e.clk.Now()
		_, r = e.createGroupBuy(session(p))
		assertOK(t, r)
		c := sessionCookie(t, r.header)
		require.NotNil(t, c, "the renewed cookie must be sent")
		assert.Equal(t, p, c.Value)
		assert.Equal(t, int((30 * day).Seconds()), c.MaxAge)
		assert.True(t, c.HttpOnly)
		assert.True(t, c.Secure)
		assert.Equal(t, http.SameSiteLaxMode, c.SameSite)
		assert.Equal(t, "/", c.Path)
		s = e.sessionRow(t, p)
		assert.Equal(t, now, s.LastSeenAt.UTC())
		assert.Equal(t, now.Add(30*day), s.ExpiresAt.UTC())
	})

	t.Run("the renewed cookie is sent even when the call fails", func(t *testing.T) {
		e := newEnv(t)
		u := fixtures.User(t, e.db, "buyer-1", user.RoleUser)
		p := e.newSession(t, u)
		e.clk.Advance(2 * time.Hour)
		_, r := e.createGroupBuy(session(p))
		assertCode(t, connect.CodePermissionDenied, r)
		c := sessionCookie(t, r.header)
		require.NotNil(t, c)
		assert.Equal(t, int((30 * day).Seconds()), c.MaxAge)
	})

	t.Run("the session never outlives 90 days from creation", func(t *testing.T) {
		e := newEnv(t)
		u := fixtures.User(t, e.db, "organizer-1", user.RoleOrganizer)
		p := e.newSession(t, u)

		for _, d := range []int{29, 58} {
			e.clk.Set(t0.Add(time.Duration(d) * day))
			r := e.listGroupBuys(session(p))
			assertOK(t, r)
			c := sessionCookie(t, r.header)
			require.NotNil(t, c, "day %d", d)
			assert.Equal(t, int((30 * day).Seconds()), c.MaxAge, "day %d", d)
		}

		// Day 87: 30 more days would pass day 90, so the expiry stops there.
		e.clk.Set(t0.Add(87 * day))
		r := e.listGroupBuys(session(p))
		assertOK(t, r)
		c := sessionCookie(t, r.header)
		require.NotNil(t, c)
		assert.Equal(t, int((3 * day).Seconds()), c.MaxAge)
		assert.Equal(t, t0.Add(90*day), e.sessionRow(t, p).ExpiresAt.UTC())

		// Day 89: last_seen_at moves, but the expiry cannot, so no cookie.
		e.clk.Set(t0.Add(89 * day))
		r = e.listGroupBuys(session(p))
		assertOK(t, r)
		assert.Nil(t, sessionCookie(t, r.header))
		s := e.sessionRow(t, p)
		assert.Equal(t, t0.Add(89*day), s.LastSeenAt.UTC())
		assert.Equal(t, t0.Add(90*day), s.ExpiresAt.UTC())

		// Day 90 exactly: expired. The session is deleted and the request is
		// anonymous.
		e.clk.Set(t0.Add(90 * day))
		_, r = e.createGroupBuy(session(p))
		assertCode(t, connect.CodeUnauthenticated, r)
		_, err := e.sessions.GetByTokenHash(context.Background(), auth.HashSecret(p))
		assert.Error(t, err, "the expired session must be deleted")
	})

	t.Run("an expired session makes a public call anonymous", func(t *testing.T) {
		e := newEnv(t)
		u := fixtures.User(t, e.db, "buyer-1", user.RoleUser)
		p := e.newSession(t, u)
		e.clk.Set(t0.Add(30 * day))
		r := e.listGroupBuys(session(p))
		assertOK(t, r)
		assert.Nil(t, sessionCookie(t, r.header))
	})

	t.Run("PurgeExpired deletes only expired sessions", func(t *testing.T) {
		e := newEnv(t)
		u := fixtures.User(t, e.db, "buyer-1", user.RoleUser)
		expired := e.newSession(t, u) // expires t0+30d
		e.clk.Set(t0.Add(20 * day))
		alive := e.newSession(t, u) // expires t0+50d

		e.clk.Set(t0.Add(40 * day))
		n, err := e.svc.PurgeExpired(context.Background(), e.clk.Now())
		require.NoError(t, err)
		assert.Equal(t, int64(1), n)

		_, err = e.sessions.GetByTokenHash(context.Background(), auth.HashSecret(expired))
		assert.Error(t, err)
		assert.Equal(t, u.ID, e.sessionRow(t, alive).UserID)
	})
}

func TestRule_AU06_LogoutInvalidatesSession(t *testing.T) {
	e := newEnv(t)
	u := fixtures.User(t, e.db, "organizer-1", user.RoleOrganizer)
	p := e.newSession(t, u)
	other := e.newSession(t, u)

	_, r := e.createGroupBuy(session(p))
	assertOK(t, r)

	require.NoError(t, e.svc.DeleteSession(context.Background(), p))
	_, r = e.createGroupBuy(session(p))
	assertCode(t, connect.CodeUnauthenticated, r)
	require.NoError(t, e.svc.DeleteSession(context.Background(), p), "logging out twice is not an error")

	_, r = e.createGroupBuy(session(other))
	assertOK(t, r, "only that one session ends")

	require.NoError(t, e.svc.DeleteUserSessions(context.Background(), u.ID))
	_, r = e.createGroupBuy(session(other))
	assertCode(t, connect.CodeUnauthenticated, r)
}

func TestRule_AU07_RoleChangeTakesEffectImmediately(t *testing.T) {
	e := newEnv(t)
	u := fixtures.User(t, e.db, "buyer-1", user.RoleUser)
	p := e.newSession(t, u)

	_, r := e.createGroupBuy(session(p))
	assertCode(t, connect.CodePermissionDenied, r)
	assertCode(t, connect.CodePermissionDenied, e.adminOnly(session(p)))

	e.setRole(t, u, user.RoleOrganizer)
	gb, r := e.createGroupBuy(session(p))
	assertOK(t, r, "the new role applies to the next request")
	assert.Equal(t, u.ID, e.creatorOf(t, gb))

	e.setRole(t, u, user.RoleSysAdmin)
	assertOK(t, e.adminOnly(session(p)))

	e.setRole(t, u, user.RoleUser)
	assertCode(t, connect.CodePermissionDenied, e.adminOnly(session(p)))
	_, r = e.createGroupBuy(session(p))
	assertCode(t, connect.CodePermissionDenied, r)
}

func TestRule_AU08_SuspendedUserIsRejectedEverywhere(t *testing.T) {
	e := newEnv(t)
	u := fixtures.User(t, e.db, "organizer-1", user.RoleOrganizer)
	p := e.newSession(t, u)
	tok := e.newToken(t, u, t0.Add(30*day))

	require.NoError(t, e.users.Suspend(context.Background(), u.ID, e.clk.Now()))

	for name, c := range map[string]creds{"session": session(p), "token": token(tok)} {
		r := e.listGroupBuys(c)
		assertCode(t, connect.CodePermissionDenied, r, "%s on a public RPC", name)
		assert.Equal(t, "SUSPENDED", errorReason(t, r.err), name)

		_, r = e.createGroupBuy(c)
		assertCode(t, connect.CodePermissionDenied, r, "%s on an authenticated RPC", name)
		assert.Equal(t, "SUSPENDED", errorReason(t, r.err), name)
	}
	assertOK(t, e.listGroupBuys(creds{}), "anonymous callers are unaffected")

	require.NoError(t, e.users.Unsuspend(context.Background(), u.ID))
	_, r := e.createGroupBuy(token(tok))
	assertOK(t, r, "lifting the suspension applies at once")
}

func TestRule_AU14_CrossOriginWriteRejected(t *testing.T) {
	e := newEnv(t)
	u := fixtures.User(t, e.db, "organizer-1", user.RoleOrganizer)
	p := e.newSession(t, u)
	tok := e.newToken(t, u, t0.Add(30*day))

	for _, origin := range []string{"https://evil.example", siteOrigin + ":8443", "null", siteOrigin + "/"} {
		c := creds{cookie: p, origin: origin}
		_, r := e.createGroupBuy(c)
		assertCode(t, connect.CodePermissionDenied, r, "origin %q", origin)
		assertCode(t, connect.CodePermissionDenied, e.listGroupBuys(c), "origin %q on a public RPC", origin)
	}

	_, r := e.createGroupBuy(creds{cookie: p, origin: siteOrigin})
	assertOK(t, r, "same origin")
	_, r = e.createGroupBuy(session(p))
	assertOK(t, r, "no Origin header")

	_, r = e.createGroupBuy(creds{authorization: "Bearer " + tok, origin: "https://evil.example"})
	assertOK(t, r, "token requests skip the Origin check")
}

func TestRule_TK02_TokenActsAsOwnerWithCurrentRole(t *testing.T) {
	e := newEnv(t)
	u := fixtures.User(t, e.db, "organizer-1", user.RoleOrganizer)
	tok := e.newToken(t, u, t0.Add(30*day))

	sum := sha256.Sum256([]byte(tok))
	require.Regexp(t, `^bgo_[A-Za-z0-9_-]{43}$`, tok)
	stored, err := e.tokens.GetByTokenHash(context.Background(), sum[:])
	require.NoError(t, err, "only the SHA-256 of the token is stored")
	assert.Equal(t, "script", stored.Name)
	assert.Equal(t, t0.Add(30*day), stored.ExpiresAt.UTC())
	assert.Nil(t, stored.LastUsedAt)

	gb, r := e.createGroupBuy(token(tok))
	assertOK(t, r)
	assert.Equal(t, u.ID, e.creatorOf(t, gb))
	lastUsed := func() *time.Time {
		got, err := e.tokens.GetByTokenHash(context.Background(), sum[:])
		require.NoError(t, err)
		return got.LastUsedAt
	}
	require.NotNil(t, lastUsed())
	assert.Equal(t, t0, lastUsed().UTC())

	// last_used_at moves only when it is more than a minute old.
	e.clk.Advance(time.Minute)
	assertOK(t, e.listGroupBuys(token(tok)))
	assert.Equal(t, t0, lastUsed().UTC())
	e.clk.Advance(time.Second)
	assertOK(t, e.listGroupBuys(token(tok)))
	assert.Equal(t, e.clk.Now(), lastUsed().UTC())

	e.setRole(t, u, user.RoleUser)
	_, r = e.createGroupBuy(token(tok))
	assertCode(t, connect.CodePermissionDenied, r, "the token follows the owner's current role")
}

func TestRule_TK02_TokenBatchAddsProductsToItsOwnersGroupBuy(t *testing.T) {
	e := newEnv(t)
	owner := fixtures.User(t, e.db, "organizer-1", user.RoleOrganizer)
	other := fixtures.User(t, e.db, "organizer-2", user.RoleOrganizer)
	tok := e.newToken(t, owner, t0.Add(30*day))
	gb, r := e.createGroupBuy(token(tok))
	assertOK(t, r)
	stored := func() int64 {
		var n int64
		require.NoError(t, e.db.Raw(`SELECT count(*) FROM products WHERE group_buy_id = ?`, gb.GetId()).Scan(&n).Error)
		return n
	}

	dry, r := e.batchAdd(token(tok), gb.GetId(), true)
	assertOK(t, r)
	assert.False(t, dry.GetWritten())
	assert.Empty(t, dry.GetErrors())
	require.Len(t, dry.GetProducts(), 2)
	assert.EqualValues(t, 345, dry.GetProducts()[0].GetPriceFinal(), "1500 at the group buy's 0.23")
	assert.Zero(t, stored(), "a dry run writes nothing")

	sent, r := e.batchAdd(token(tok), gb.GetId(), false)
	assertOK(t, r)
	assert.True(t, sent.GetWritten())
	assert.Empty(t, sent.GetErrors())
	require.Len(t, sent.GetProducts(), 2)
	assert.Len(t, sent.GetProducts()[1].GetSpecs(), 2)
	assert.EqualValues(t, 2, stored())

	_, r = e.batchAdd(token(e.newToken(t, other, t0.Add(30*day))), gb.GetId(), true)
	assertCode(t, connect.CodeNotFound, r, "another organizer's token does not see the draft (AZ-01)")
	_, r = e.batchAdd(creds{}, gb.GetId(), true)
	assertCode(t, connect.CodeUnauthenticated, r, "no token and no session")
	assert.EqualValues(t, 2, stored())
}

func TestRule_TK03_ExpiredOrRevokedTokenRejected(t *testing.T) {
	e := newEnv(t)
	u := fixtures.User(t, e.db, "organizer-1", user.RoleOrganizer)
	expiring := e.newToken(t, u, t0.Add(day))
	revoked := e.newToken(t, u, t0.Add(30*day))
	good := e.newToken(t, u, t0.Add(60*day))

	_, r := e.createGroupBuy(token(expiring))
	assertOK(t, r)
	_, r = e.createGroupBuy(token(revoked))
	assertOK(t, r)

	list, _, err := e.tokens.ListByUser(context.Background(), u.ID, 50, 0)
	require.NoError(t, err)
	for _, tk := range list {
		if tk.ExpiresAt.Equal(t0.Add(30 * day)) {
			require.NoError(t, e.tokens.Revoke(context.Background(), u.ID, tk.ID, e.clk.Now()))
		}
	}
	e.clk.Set(t0.Add(day)) // expires_at == now counts as expired

	unknown, _, err := auth.NewSecret()
	require.NoError(t, err)
	rejected := map[string]string{
		"expired":        "Bearer " + expiring,
		"revoked":        "Bearer " + revoked,
		"unknown":        "Bearer bgo_" + unknown,
		"no bgo_ prefix": "Bearer " + unknown,
		"not Bearer":     "Basic " + good,
		"bare token":     good,
		"two spaces":     "Bearer  " + good,
		"trailing text":  "Bearer " + good + " x",
		"bad base64":     "Bearer bgo_" + unknown[:42] + "!",
		"short secret":   "Bearer bgo_" + unknown[:20],
	}
	for name, header := range rejected {
		c := creds{authorization: header}
		_, r := e.createGroupBuy(c)
		assertCode(t, connect.CodeUnauthenticated, r, name)
		assertCode(t, connect.CodeUnauthenticated, e.listGroupBuys(c), "%s on a public RPC", name)
	}
	_, r = e.createGroupBuy(token(good))
	assertOK(t, r, "a valid token still works")
}

func TestRule_TK05_TokenCannotMintTokensOrAdminister(t *testing.T) {
	e := newEnv(t)
	admin := fixtures.User(t, e.db, "admin-1", user.RoleSysAdmin)
	p := e.newSession(t, admin)
	tok := e.newToken(t, admin, t0.Add(30*day))

	assertOK(t, e.adminOnly(session(p)))
	assertCode(t, connect.CodePermissionDenied, e.adminOnly(token(tok)), "admin-only RPCs refuse tokens")

	_, r := e.createGroupBuy(token(tok))
	assertOK(t, r, "other RPCs accept the token")

	// The user-management RPCs are admin-only too: a session works, a token does not.
	other := fixtures.User(t, e.db, "user-1", user.RoleUser)
	for name, c := range map[string]creds{"session": session(p), "token": token(tok)} {
		check := func(err error, what string) {
			if name == "token" {
				assert.Equal(t, connect.CodePermissionDenied, connect.CodeOf(err), "%s: %s", name, what)
			} else {
				assert.NoError(t, err, "%s: %s", name, what)
			}
		}
		list := connect.NewRequest(&v1.ListUsersRequest{})
		c.apply(list.Header())
		_, err := e.userc.ListUsers(context.Background(), list)
		check(err, "ListUsers")
		role := connect.NewRequest(&v1.UpdateUserRoleRequest{UserId: other.ID, Role: v1.UserRole_USER_ROLE_ORGANIZER})
		c.apply(role.Header())
		_, err = e.userc.UpdateUserRole(context.Background(), role)
		check(err, "UpdateUserRole")
		susp := connect.NewRequest(&v1.SetUserSuspendedRequest{UserId: other.ID})
		c.apply(susp.Header())
		_, err = e.userc.SetUserSuspended(context.Background(), susp)
		check(err, "SetUserSuspended")
	}
	stored, err := e.users.GetByID(context.Background(), other.ID)
	require.NoError(t, err)
	assert.Equal(t, user.RoleOrganizer, stored.Role, "only the session call changed anything")

	mint := connect.NewRequest(&v1.CreateAccessTokenRequest{Name: "more", ExpiresAt: timestamppb.New(t0.Add(day))})
	token(tok).apply(mint.Header())
	_, err = e.userc.CreateAccessToken(context.Background(), mint)
	assert.Equal(t, connect.CodePermissionDenied, connect.CodeOf(err), "a token cannot mint tokens")

	unlink := connect.NewRequest(&v1.UnlinkIdentityRequest{Provider: v1.LoginProvider_LOGIN_PROVIDER_DEV})
	token(tok).apply(unlink.Header())
	_, err = e.userc.UnlinkIdentity(context.Background(), unlink)
	assert.Equal(t, connect.CodePermissionDenied, connect.CodeOf(err), "a token cannot unlink a login method")

	mint = connect.NewRequest(&v1.CreateAccessTokenRequest{Name: "more", ExpiresAt: timestamppb.New(t0.Add(day))})
	session(p).apply(mint.Header())
	_, err = e.userc.CreateAccessToken(context.Background(), mint)
	assert.NoError(t, err, "the same call works with a session")
}

// TestRule_TK05_TokenCannotWriteAnnouncements: the three announcement writes
// are admin-only RPCs, so a token is refused before the handler runs, while
// the public list still answers a token request.
func TestRule_TK05_TokenCannotWriteAnnouncements(t *testing.T) {
	e := newEnv(t)
	admin := fixtures.User(t, e.db, "admin-1", user.RoleSysAdmin)
	p := e.newSession(t, admin)
	tok := e.newToken(t, admin, t0.Add(30*day))
	start := timestamppb.New(t0)

	calls := map[string]func(c creds) error{
		"CreateAnnouncement": func(c creds) error {
			r := connect.NewRequest(&v1.CreateAnnouncementRequest{Title: "x", StartsAt: start})
			c.apply(r.Header())
			_, err := e.userc.CreateAnnouncement(context.Background(), r)
			return err
		},
		"UpdateAnnouncement": func(c creds) error {
			r := connect.NewRequest(&v1.UpdateAnnouncementRequest{Id: fixtures.ID("none"), Title: "x", StartsAt: start})
			c.apply(r.Header())
			_, err := e.userc.UpdateAnnouncement(context.Background(), r)
			return err
		},
		"DeleteAnnouncement": func(c creds) error {
			r := connect.NewRequest(&v1.DeleteAnnouncementRequest{Id: fixtures.ID("none")})
			c.apply(r.Header())
			_, err := e.userc.DeleteAnnouncement(context.Background(), r)
			return err
		},
	}
	for name, call := range calls {
		assert.Equal(t, connect.CodePermissionDenied, connect.CodeOf(call(token(tok))), name+" with a token")
		assert.Equal(t, connect.CodeUnauthenticated, connect.CodeOf(call(creds{})), name+" as a guest")
	}
	assert.NoError(t, calls["CreateAnnouncement"](session(p)), "a session works")
	assert.Equal(t, connect.CodeNotFound, connect.CodeOf(calls["UpdateAnnouncement"](session(p))), "it reaches the handler")

	list := connect.NewRequest(&v1.ListAnnouncementsRequest{IncludeInactive: true})
	token(tok).apply(list.Header())
	resp, err := e.userc.ListAnnouncements(context.Background(), list)
	require.NoError(t, err, "the public list accepts a token")
	assert.Len(t, resp.Msg.Announcements, 1, "and a token's include_inactive shows only active ones")
}

func TestAuthInterceptor_InvalidTokenDoesNotFallBackToCookie(t *testing.T) {
	e := newEnv(t)
	u := fixtures.User(t, e.db, "organizer-1", user.RoleOrganizer)
	p := e.newSession(t, u)

	for _, header := range []string{"Bearer bgo_nope", "Bearer " + p, "garbage"} {
		c := creds{cookie: p, authorization: header}
		_, r := e.createGroupBuy(c)
		assertCode(t, connect.CodeUnauthenticated, r, header)
		assertCode(t, connect.CodeUnauthenticated, e.listGroupBuys(c), header)
	}
}

func TestAuthInterceptor_AnonymousAccess(t *testing.T) {
	e := newEnv(t)
	assertOK(t, e.listGroupBuys(creds{}))
	assertOK(t, e.listGroupBuys(creds{cookie: "not-a-session"}))
	_, r := e.createGroupBuy(creds{})
	assertCode(t, connect.CodeUnauthenticated, r)
	assertCode(t, connect.CodeUnauthenticated, e.adminOnly(creds{}))

	me, r := e.getMe(creds{})
	assertOK(t, r, "GetMe is public")
	assert.Nil(t, me, "a guest gets an empty response")
}

func TestAuthInterceptor_GetMeReturnsTheCaller(t *testing.T) {
	e := newEnv(t)
	u := fixtures.User(t, e.db, "buyer-1", user.RoleUser)
	me, r := e.getMe(session(e.newSession(t, u)))
	assertOK(t, r)
	require.NotNil(t, me)
	assert.Equal(t, u.ID, me.Id)
}

// captureServer serves procedure with a handler that records the context it
// got, behind the auth interceptor.
func captureServer(t *testing.T, e *testEnv, procedure string) (*httptest.Server, chan context.Context) {
	t.Helper()
	ctxs := make(chan context.Context, 1)
	ai := interceptor.NewAuthInterceptor(e.svc, interceptor.Config{SiteOrigin: siteOrigin})
	h := connect.NewUnaryHandler(procedure,
		func(ctx context.Context, _ *connect.Request[emptypb.Empty]) (*connect.Response[emptypb.Empty], error) {
			ctxs <- ctx
			return connect.NewResponse(&emptypb.Empty{}), nil
		},
		connect.WithInterceptors(ai.NewUnaryInterceptor()))
	mux := http.NewServeMux()
	mux.Handle(procedure, h)
	srv := httptest.NewServer(mux)
	t.Cleanup(srv.Close)
	return srv, ctxs
}

func callCapture(t *testing.T, srv *httptest.Server, procedure string, c creds) error {
	t.Helper()
	client := connect.NewClient[emptypb.Empty, emptypb.Empty](srv.Client(), srv.URL+procedure)
	req := connect.NewRequest(&emptypb.Empty{})
	c.apply(req.Header())
	_, err := client.CallUnary(context.Background(), req)
	return err
}

func TestAuthInterceptor_PublicProcedureResolvesIdentity(t *testing.T) {
	e := newEnv(t)
	u := fixtures.User(t, e.db, "buyer-1", user.RoleUser)
	p := e.newSession(t, u)
	tok := e.newToken(t, u, t0.Add(30*day))
	procedure := buygov1connect.GroupBuyServiceListGroupBuysProcedure
	srv, ctxs := captureServer(t, e, procedure)

	require.NoError(t, callCapture(t, srv, procedure, session(p)))
	id, ok := auth.FromContext(<-ctxs)
	require.True(t, ok)
	assert.Equal(t, auth.Identity{UserID: u.ID, Role: user.RoleUser, ViaToken: false}, id)

	require.NoError(t, callCapture(t, srv, procedure, token(tok)))
	id, ok = auth.FromContext(<-ctxs)
	require.True(t, ok)
	assert.Equal(t, auth.Identity{UserID: u.ID, Role: user.RoleUser, ViaToken: true}, id)

	require.NoError(t, callCapture(t, srv, procedure, creds{}))
	_, ok = auth.FromContext(<-ctxs)
	assert.False(t, ok, "anonymous calls carry no identity")
}

func TestAuthInterceptor_ProcedureSubstringMatchDoesNotBypassAuth(t *testing.T) {
	e := newEnv(t)
	procedure := buygov1connect.GroupBuyServiceListGroupBuysProcedure + "Extra"
	srv, ctxs := captureServer(t, e, procedure)

	err := callCapture(t, srv, procedure, creds{})
	assert.Equal(t, connect.CodeUnauthenticated, connect.CodeOf(err))
	assert.Empty(t, ctxs, "the handler must not run")
}

func TestSessionCookie(t *testing.T) {
	for _, secure := range []bool{true, false} {
		c := interceptor.SessionCookie("v", 120, secure)
		assert.Equal(t, interceptor.SessionCookieName, c.Name)
		assert.Equal(t, "v", c.Value)
		assert.Equal(t, 120, c.MaxAge)
		assert.Equal(t, "/", c.Path)
		assert.True(t, c.HttpOnly)
		assert.Equal(t, http.SameSiteLaxMode, c.SameSite)
		assert.Equal(t, secure, c.Secure, "secure=%s", strconv.FormatBool(secure))
	}
}

// TestRule_TK05_TokenMayReviewProposals: reviewing is an ordinary management
// write, so a token is as good as a session and reaches the handler.
func TestRule_TK05_TokenMayReviewProposals(t *testing.T) {
	e := newEnv(t)
	organizer := fixtures.User(t, e.db, "organizer-1", user.RoleOrganizer)
	tok := e.newToken(t, organizer, t0.Add(30*day))
	id := fixtures.ID("none")
	calls := map[string]func(c creds) error{
		"AcceptProposal": func(c creds) error {
			r := connect.NewRequest(&v1.AcceptProposalRequest{ProposalId: id, ExpectedVersion: 1, Name: "n", PriceOriginal: "1", Quantity: 1})
			c.apply(r.Header())
			_, err := e.gb.AcceptProposal(context.Background(), r)
			return err
		},
		"RejectProposal": func(c creds) error {
			r := connect.NewRequest(&v1.RejectProposalRequest{ProposalId: id, ExpectedVersion: 1})
			c.apply(r.Header())
			_, err := e.gb.RejectProposal(context.Background(), r)
			return err
		},
		"ConvertProposedProduct": func(c creds) error {
			r := connect.NewRequest(&v1.ConvertProposedProductRequest{ProductId: id})
			c.apply(r.Header())
			_, err := e.gb.ConvertProposedProduct(context.Background(), r)
			return err
		},
	}
	for name, call := range calls {
		assert.Equal(t, connect.CodeNotFound, connect.CodeOf(call(token(tok))), name+" with a token")
		assert.Equal(t, connect.CodeUnauthenticated, connect.CodeOf(call(creds{})), name+" as a guest")
	}
}
