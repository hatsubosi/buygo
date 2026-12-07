package handler_test

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"

	"github.com/hatsubosi/buygo/api/internal/adapter/handler"
	"github.com/hatsubosi/buygo/api/internal/adapter/interceptor"
	"github.com/hatsubosi/buygo/api/internal/adapter/oauth"
	"github.com/hatsubosi/buygo/api/internal/adapter/repository/postgres"
	"github.com/hatsubosi/buygo/api/internal/domain/user"
	"github.com/hatsubosi/buygo/api/internal/service"
	"github.com/hatsubosi/buygo/api/internal/testutil/clock"
	"github.com/hatsubosi/buygo/api/internal/testutil/fakeoauth"
	"github.com/hatsubosi/buygo/api/internal/testutil/pgtest"
)

// oauthEnv runs the auth endpoints with Discord and Google enabled (LINE
// disabled), each backed by a fake provider server.
type oauthEnv struct {
	db       *gorm.DB
	clk      *clock.Fake
	srv      *httptest.Server
	client   *http.Client
	sessions *service.SessionService
	users    user.Repository
	fakes    map[user.Provider]*fakeoauth.Server
}

func newOAuthEnv(t *testing.T) *oauthEnv {
	t.Helper()
	db := pgtest.New(t)
	clk := clock.New(httpT0)
	users := postgres.NewUserRepository(db)
	identities := postgres.NewIdentityRepository(db)
	sessions := service.NewSessionService(users, postgres.NewSessionRepository(db), postgres.NewAccessTokenRepository(db), clk.Now)
	logins := service.NewIdentityLoginService(users, identities, clk.Now)

	fakes := map[user.Provider]*fakeoauth.Server{
		user.ProviderDiscord: fakeoauth.New(t, fakeoauth.Discord),
		user.ProviderGoogle:  fakeoauth.New(t, fakeoauth.Google),
	}
	providers := map[user.Provider]oauth.Provider{}
	for p, f := range fakes {
		providers[p] = f.Provider()
	}

	mux := http.NewServeMux()
	handler.NewAuthHTTPHandler(sessions, service.NewDevLoginService(users, identities, clk.Now), handler.AuthHTTPConfig{
		SiteOrigin: httpSiteOrigin, Providers: []string{"discord", "google"},
	}).Register(mux)
	handler.NewOAuthHTTPHandler(sessions, logins, handler.OAuthHTTPConfig{
		SiteOrigin: httpSiteOrigin,
		CookieKey:  []byte(strings.Repeat("k", 32)),
		Providers:  providers,
		Now:        clk.Now,
	}).Register(mux)
	srv := httptest.NewServer(mux)
	t.Cleanup(srv.Close)
	client := &http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	return &oauthEnv{db: db, clk: clk, srv: srv, client: client, sessions: sessions, users: users, fakes: fakes}
}

func (e *oauthEnv) request(t *testing.T, method, path string, cookies []*http.Cookie, hdr map[string]string) *http.Response {
	t.Helper()
	req, err := http.NewRequest(method, e.srv.URL+path, nil)
	require.NoError(t, err)
	for _, c := range cookies {
		if c != nil {
			req.AddCookie(&http.Cookie{Name: c.Name, Value: c.Value})
		}
	}
	for k, v := range hdr {
		req.Header.Set(k, v)
	}
	resp, err := e.client.Do(req)
	require.NoError(t, err)
	t.Cleanup(func() { _ = resp.Body.Close() })
	return resp
}

func cookieNamed(resp *http.Response, name string) *http.Cookie {
	for _, c := range resp.Cookies() {
		if c.Name == name {
			return c
		}
	}
	return nil
}

// flow is a started login or link: the flow cookie and the provider URL.
type flow struct {
	cookie  *http.Cookie
	authURL *url.URL
}

func (f flow) state() string { return f.authURL.Query().Get("state") }

// start begins a login flow (GET /start).
func (e *oauthEnv) start(t *testing.T, p user.Provider, redirect string, session *http.Cookie) flow {
	t.Helper()
	path := "/auth/" + string(p) + "/start"
	if redirect != "" {
		path += "?redirect=" + url.QueryEscape(redirect)
	}
	resp := e.request(t, http.MethodGet, path, []*http.Cookie{session}, nil)
	require.Equal(t, http.StatusFound, resp.StatusCode)
	u, err := url.Parse(resp.Header.Get("Location"))
	require.NoError(t, err)
	c := cookieNamed(resp, oauth.FlowCookieName)
	require.NotNil(t, c)
	return flow{cookie: c, authURL: u}
}

// startLink begins a link flow (POST /link) for the session's user.
func (e *oauthEnv) startLink(t *testing.T, p user.Provider, redirect string, session *http.Cookie) flow {
	t.Helper()
	path := "/auth/" + string(p) + "/link"
	if redirect != "" {
		path += "?redirect=" + url.QueryEscape(redirect)
	}
	resp := e.request(t, http.MethodPost, path, []*http.Cookie{session}, map[string]string{"Origin": httpSiteOrigin})
	require.Equal(t, http.StatusOK, resp.StatusCode)
	var body struct {
		URL string `json:"url"`
	}
	require.NoError(t, json.NewDecoder(resp.Body).Decode(&body))
	u, err := url.Parse(body.URL)
	require.NoError(t, err)
	c := cookieNamed(resp, oauth.FlowCookieName)
	require.NotNil(t, c)
	return flow{cookie: c, authURL: u}
}

// callback returns from the provider with code (or the query given).
func (e *oauthEnv) callback(t *testing.T, p user.Provider, q url.Values, cookies ...*http.Cookie) *http.Response {
	t.Helper()
	return e.request(t, http.MethodGet, "/auth/"+string(p)+"/callback?"+q.Encode(), cookies, nil)
}

// login runs a whole login flow as account a and returns the callback response.
func (e *oauthEnv) login(t *testing.T, p user.Provider, code string, a fakeoauth.Account, session *http.Cookie) *http.Response {
	t.Helper()
	e.fakes[p].Grant(code, a)
	f := e.start(t, p, "", session)
	return e.callback(t, p, url.Values{"code": {code}, "state": {f.state()}}, f.cookie, session)
}

func (e *oauthEnv) userOf(t *testing.T, session *http.Cookie) *user.User {
	t.Helper()
	require.NotNil(t, session, "no session cookie")
	a, err := e.sessions.AuthenticateSession(context.Background(), session.Value)
	require.NoError(t, err)
	require.NotNil(t, a, "the session cookie names no live session")
	return a.User
}

func (e *oauthEnv) count(t *testing.T, table string) int64 {
	t.Helper()
	var n int64
	require.NoError(t, e.db.Table(table).Count(&n).Error)
	return n
}

func (e *oauthEnv) identities(t *testing.T, userID string) map[user.Provider]string {
	t.Helper()
	list, err := postgres.NewIdentityRepository(e.db).ListByUser(context.Background(), userID)
	require.NoError(t, err)
	out := map[user.Provider]string{}
	for _, i := range list {
		out[i.Provider] = i.Subject
	}
	return out
}

func assertLocation(t *testing.T, resp *http.Response, want string, msgAndArgs ...any) {
	t.Helper()
	assert.Equal(t, http.StatusFound, resp.StatusCode, msgAndArgs...)
	assert.Equal(t, want, resp.Header.Get("Location"), msgAndArgs...)
}

// assertFlowCleared checks the response deletes buygo_oauth.
func assertFlowCleared(t *testing.T, resp *http.Response, msgAndArgs ...any) {
	t.Helper()
	c := cookieNamed(resp, oauth.FlowCookieName)
	require.NotNil(t, c, msgAndArgs...)
	assert.Equal(t, "/auth", c.Path, msgAndArgs...)
	assert.Negative(t, c.MaxAge, msgAndArgs...)
}

var ann = fakeoauth.Account{Subject: "discord-ann", DisplayName: "Ann", AccountName: "ann", Avatar: "abc123", Email: "ann@example.test"}

func TestRule_AU01_LoginCreatesUserOnceThenReuses(t *testing.T) {
	e := newOAuthEnv(t)

	resp := e.login(t, user.ProviderDiscord, "c1", ann, nil)
	assertLocation(t, resp, httpSiteOrigin+"/")
	assertFlowCleared(t, resp)
	s1 := cookieNamed(resp, interceptor.SessionCookieName)
	u := e.userOf(t, s1)
	assert.Equal(t, "Ann", u.DisplayName)
	assert.Equal(t, user.RoleUser, u.Role)
	assert.Equal(t, "https://cdn.discordapp.com/avatars/discord-ann/abc123.png", u.AvatarURL)
	assert.Equal(t, "ann@example.test", u.Email)
	assert.True(t, u.CreatedAt.Equal(httpT0))
	assert.Equal(t, map[user.Provider]string{user.ProviderDiscord: "discord-ann"}, e.identities(t, u.ID))

	resp = e.login(t, user.ProviderDiscord, "c2", ann, nil)
	s2 := cookieNamed(resp, interceptor.SessionCookieName)
	assert.Equal(t, u.ID, e.userOf(t, s2).ID, "same provider and subject → same user")
	assert.NotEqual(t, s1.Value, s2.Value, "each login is a new session")
	assert.Equal(t, int64(1), e.count(t, "users"))
	assert.Equal(t, int64(1), e.count(t, "user_identities"))
}

func TestRule_AU02_SameEmailDifferentProviderIsDifferentUser(t *testing.T) {
	e := newOAuthEnv(t)
	d := e.userOf(t, cookieNamed(e.login(t, user.ProviderDiscord, "c1", ann, nil), interceptor.SessionCookieName))
	g := e.userOf(t, cookieNamed(e.login(t, user.ProviderGoogle, "c2",
		fakeoauth.Account{Subject: "google-ann", DisplayName: "Ann", Email: "ann@example.test"}, nil), interceptor.SessionCookieName))
	assert.NotEqual(t, d.ID, g.ID)
	assert.Equal(t, int64(2), e.count(t, "users"))
}

func TestRule_AU03_LinkIdentityToCurrentUser(t *testing.T) {
	bob := fakeoauth.Account{Subject: "google-bob", DisplayName: "Bob"}

	t.Run("links the new identity to the current user", func(t *testing.T) {
		e := newOAuthEnv(t)
		s := cookieNamed(e.login(t, user.ProviderDiscord, "c1", ann, nil), interceptor.SessionCookieName)
		annID := e.userOf(t, s).ID

		e.fakes[user.ProviderGoogle].Grant("g1", fakeoauth.Account{Subject: "google-ann", DisplayName: "Other name"})
		f := e.startLink(t, user.ProviderGoogle, "/me", s)
		resp := e.callback(t, user.ProviderGoogle, url.Values{"code": {"g1"}, "state": {f.state()}}, f.cookie, s)
		assertLocation(t, resp, httpSiteOrigin+"/me")
		assertFlowCleared(t, resp)
		assert.Nil(t, cookieNamed(resp, interceptor.SessionCookieName), "linking starts no session")
		assert.Equal(t, map[user.Provider]string{user.ProviderDiscord: "discord-ann", user.ProviderGoogle: "google-ann"}, e.identities(t, annID))
		assert.Equal(t, int64(1), e.count(t, "users"))
		assert.Equal(t, "Ann", e.userOf(t, s).DisplayName, "linking does not touch the profile")

		// Logging in with the linked identity reaches the same user.
		resp = e.login(t, user.ProviderGoogle, "g2", fakeoauth.Account{Subject: "google-ann"}, nil)
		assert.Equal(t, annID, e.userOf(t, cookieNamed(resp, interceptor.SessionCookieName)).ID)
	})

	t.Run("linking your own identity again changes nothing", func(t *testing.T) {
		e := newOAuthEnv(t)
		s := cookieNamed(e.login(t, user.ProviderDiscord, "c1", ann, nil), interceptor.SessionCookieName)
		e.fakes[user.ProviderDiscord].Grant("c2", ann)
		f := e.startLink(t, user.ProviderDiscord, "/me", s)
		resp := e.callback(t, user.ProviderDiscord, url.Values{"code": {"c2"}, "state": {f.state()}}, f.cookie, s)
		assertLocation(t, resp, httpSiteOrigin+"/me")
		assert.Equal(t, int64(1), e.count(t, "user_identities"))
	})

	t.Run("an identity owned by someone else is refused", func(t *testing.T) {
		e := newOAuthEnv(t)
		e.login(t, user.ProviderGoogle, "g0", bob, nil)
		s := cookieNamed(e.login(t, user.ProviderDiscord, "c1", ann, nil), interceptor.SessionCookieName)
		e.fakes[user.ProviderGoogle].Grant("g1", bob)
		f := e.startLink(t, user.ProviderGoogle, "/me", s)
		resp := e.callback(t, user.ProviderGoogle, url.Values{"code": {"g1"}, "state": {f.state()}}, f.cookie, s)
		assertLocation(t, resp, httpSiteOrigin+"/me?error=identity_taken")
		assertFlowCleared(t, resp)
		assert.Equal(t, map[user.Provider]string{user.ProviderDiscord: "discord-ann"}, e.identities(t, e.userOf(t, s).ID))
	})

	t.Run("a second account of the same provider is refused", func(t *testing.T) {
		e := newOAuthEnv(t)
		s := cookieNamed(e.login(t, user.ProviderDiscord, "c1", ann, nil), interceptor.SessionCookieName)
		e.fakes[user.ProviderDiscord].Grant("c2", fakeoauth.Account{Subject: "discord-ann-alt"})
		f := e.startLink(t, user.ProviderDiscord, "/me", s)
		resp := e.callback(t, user.ProviderDiscord, url.Values{"code": {"c2"}, "state": {f.state()}}, f.cookie, s)
		assertLocation(t, resp, httpSiteOrigin+"/me?error=provider_already_linked")
		assert.Equal(t, int64(1), e.count(t, "user_identities"))
	})

	t.Run("the session changed hands before the callback", func(t *testing.T) {
		e := newOAuthEnv(t)
		annSession := cookieNamed(e.login(t, user.ProviderDiscord, "c1", ann, nil), interceptor.SessionCookieName)
		bobSession := cookieNamed(e.login(t, user.ProviderGoogle, "g0", bob, nil), interceptor.SessionCookieName)
		e.fakes[user.ProviderGoogle].Grant("g1", fakeoauth.Account{Subject: "google-ann"})
		f := e.startLink(t, user.ProviderGoogle, "/me", annSession)

		resp := e.callback(t, user.ProviderGoogle, url.Values{"code": {"g1"}, "state": {f.state()}}, f.cookie, bobSession)
		assertLocation(t, resp, httpSiteOrigin+"/login?error=link_session_mismatch")
		assertFlowCleared(t, resp)

		resp = e.callback(t, user.ProviderGoogle, url.Values{"code": {"g1"}, "state": {f.state()}}, f.cookie)
		assertLocation(t, resp, httpSiteOrigin+"/login?error=link_session_mismatch", "no session at all")

		assert.Equal(t, int64(2), e.count(t, "user_identities"), "nothing was linked")
		assert.Equal(t, int64(2), e.count(t, "users"))
	})

	t.Run("login or link is decided when the flow starts", func(t *testing.T) {
		e := newOAuthEnv(t)
		s := cookieNamed(e.login(t, user.ProviderDiscord, "c1", ann, nil), interceptor.SessionCookieName)
		annID := e.userOf(t, s).ID

		// A login flow started while logged in is a login, not a link: the
		// old session ends and the Google account becomes its own user.
		resp := e.login(t, user.ProviderGoogle, "g1", bob, s)
		assertLocation(t, resp, httpSiteOrigin+"/")
		newSession := cookieNamed(resp, interceptor.SessionCookieName)
		assert.NotEqual(t, annID, e.userOf(t, newSession).ID)
		assert.Equal(t, map[user.Provider]string{user.ProviderDiscord: "discord-ann"}, e.identities(t, annID))
		a, err := e.sessions.AuthenticateSession(context.Background(), s.Value)
		require.NoError(t, err)
		assert.Nil(t, a, "the previous session was deleted")
	})
}

func TestRule_AU12_CallbackRejectsBadState(t *testing.T) {
	stateInvalid := httpSiteOrigin + "/login?error=state_invalid"

	cases := map[string]func(t *testing.T, e *oauthEnv, f flow) *http.Response{
		"state differs": func(t *testing.T, e *oauthEnv, f flow) *http.Response {
			return e.callback(t, user.ProviderDiscord, url.Values{"code": {"c1"}, "state": {f.state() + "x"}}, f.cookie)
		},
		"state missing": func(t *testing.T, e *oauthEnv, f flow) *http.Response {
			return e.callback(t, user.ProviderDiscord, url.Values{"code": {"c1"}}, f.cookie)
		},
		"no flow cookie": func(t *testing.T, e *oauthEnv, f flow) *http.Response {
			return e.callback(t, user.ProviderDiscord, url.Values{"code": {"c1"}, "state": {f.state()}})
		},
		"tampered cookie": func(t *testing.T, e *oauthEnv, f flow) *http.Response {
			bad := &http.Cookie{Name: f.cookie.Name, Value: "x" + f.cookie.Value}
			return e.callback(t, user.ProviderDiscord, url.Values{"code": {"c1"}, "state": {f.state()}}, bad)
		},
		"older than 10 minutes": func(t *testing.T, e *oauthEnv, f flow) *http.Response {
			e.clk.Advance(10*time.Minute + time.Second)
			return e.callback(t, user.ProviderDiscord, url.Values{"code": {"c1"}, "state": {f.state()}}, f.cookie)
		},
		"another provider's callback": func(t *testing.T, e *oauthEnv, f flow) *http.Response {
			return e.callback(t, user.ProviderGoogle, url.Values{"code": {"c1"}, "state": {f.state()}}, f.cookie)
		},
		"cancelled with a bad state": func(t *testing.T, e *oauthEnv, f flow) *http.Response {
			return e.callback(t, user.ProviderDiscord, url.Values{"error": {"access_denied"}, "state": {"nope"}}, f.cookie)
		},
	}
	for name, run := range cases {
		t.Run(name, func(t *testing.T) {
			e := newOAuthEnv(t)
			e.fakes[user.ProviderDiscord].Grant("c1", ann)
			f := e.start(t, user.ProviderDiscord, "/g/x", nil)
			resp := run(t, e, f)
			assertLocation(t, resp, stateInvalid)
			assertFlowCleared(t, resp)
			assert.Nil(t, cookieNamed(resp, interceptor.SessionCookieName))
			assert.Zero(t, e.count(t, "users"))
			assert.Empty(t, e.fakes[user.ProviderDiscord].TokenForms, "the code is never exchanged")
		})
	}

	t.Run("exactly 10 minutes is still valid", func(t *testing.T) {
		e := newOAuthEnv(t)
		e.fakes[user.ProviderDiscord].Grant("c1", ann)
		f := e.start(t, user.ProviderDiscord, "", nil)
		e.clk.Advance(10 * time.Minute)
		resp := e.callback(t, user.ProviderDiscord, url.Values{"code": {"c1"}, "state": {f.state()}}, f.cookie)
		assertLocation(t, resp, httpSiteOrigin+"/")
	})
}

func TestRule_AU13_LoginDoesNotOverwriteDisplayName(t *testing.T) {
	e := newOAuthEnv(t)
	u := e.userOf(t, cookieNamed(e.login(t, user.ProviderDiscord, "c1", ann, nil), interceptor.SessionCookieName))

	u.DisplayName = "Annie"
	require.NoError(t, e.users.Update(context.Background(), u))

	changed := fakeoauth.Account{Subject: ann.Subject, DisplayName: "Ann New", AccountName: "ann2", Avatar: "zzz", Email: "new@example.test"}
	got := e.userOf(t, cookieNamed(e.login(t, user.ProviderDiscord, "c2", changed, nil), interceptor.SessionCookieName))
	assert.Equal(t, u.ID, got.ID)
	assert.Equal(t, "Annie", got.DisplayName)
	assert.Equal(t, "https://cdn.discordapp.com/avatars/discord-ann/abc123.png", got.AvatarURL)
	assert.Equal(t, "ann@example.test", got.Email)

	// Untouched since the first login: still not overwritten.
	g := e.userOf(t, cookieNamed(e.login(t, user.ProviderGoogle, "g1", fakeoauth.Account{Subject: "g", DisplayName: "First"}, nil), interceptor.SessionCookieName))
	g2 := e.userOf(t, cookieNamed(e.login(t, user.ProviderGoogle, "g2", fakeoauth.Account{Subject: "g", DisplayName: "Second"}, nil), interceptor.SessionCookieName))
	assert.Equal(t, g.ID, g2.ID)
	assert.Equal(t, "First", g2.DisplayName)
}

func TestOAuth_DisplayNameCleanup(t *testing.T) {
	fifty := strings.Repeat("團", 50)
	cases := []struct {
		name    string
		account fakeoauth.Account
		want    string
	}{
		{"51 Chinese characters keep the first 50", fakeoauth.Account{DisplayName: fifty + "購", AccountName: "acct"}, fifty},
		{"spaces are trimmed", fakeoauth.Account{DisplayName: "  Ann  ", AccountName: "acct"}, "Ann"},
		{"empty display name uses the account name", fakeoauth.Account{DisplayName: "", AccountName: "acct"}, "acct"},
		{"blank display name uses the account name", fakeoauth.Account{DisplayName: "   ", AccountName: " acct "}, "acct"},
		{"both empty gives 使用者", fakeoauth.Account{}, "使用者"},
	}
	for i, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			e := newOAuthEnv(t)
			c.account.Subject = "s" + string(rune('a'+i))
			u := e.userOf(t, cookieNamed(e.login(t, user.ProviderDiscord, "c", c.account, nil), interceptor.SessionCookieName))
			assert.Equal(t, c.want, u.DisplayName)
		})
	}

	t.Run("an avatar URL over 2,000 characters is not stored", func(t *testing.T) {
		e := newOAuthEnv(t)
		long := "https://lh3.googleusercontent.com/" + strings.Repeat("a", 2000)
		u := e.userOf(t, cookieNamed(e.login(t, user.ProviderGoogle, "g", fakeoauth.Account{Subject: "g", DisplayName: "G", Avatar: long}, nil), interceptor.SessionCookieName))
		assert.Empty(t, u.AvatarURL)
		var n int64
		require.NoError(t, e.db.Table("users").Where("id = ? AND avatar_url IS NULL", u.ID).Count(&n).Error)
		assert.Equal(t, int64(1), n)
	})
}

// Every code in A-13's error table, with the exact Location.
func TestOAuth_ErrorCodes(t *testing.T) {
	t.Run("provider_denied on login", func(t *testing.T) {
		e := newOAuthEnv(t)
		f := e.start(t, user.ProviderDiscord, "/g/x", nil)
		resp := e.callback(t, user.ProviderDiscord, url.Values{"error": {"access_denied"}, "state": {f.state()}}, f.cookie)
		assertLocation(t, resp, httpSiteOrigin+"/login?error=provider_denied")
		assertFlowCleared(t, resp)
	})
	t.Run("provider_denied on link", func(t *testing.T) {
		e := newOAuthEnv(t)
		s := cookieNamed(e.login(t, user.ProviderDiscord, "c1", ann, nil), interceptor.SessionCookieName)
		f := e.startLink(t, user.ProviderGoogle, "/me", s)
		resp := e.callback(t, user.ProviderGoogle, url.Values{"error": {"access_denied"}, "state": {f.state()}}, f.cookie, s)
		assertLocation(t, resp, httpSiteOrigin+"/me?error=provider_denied")
	})
	t.Run("provider_error on login", func(t *testing.T) {
		e := newOAuthEnv(t)
		e.fakes[user.ProviderDiscord].Grant("c1", ann)
		e.fakes[user.ProviderDiscord].FailToken = true
		f := e.start(t, user.ProviderDiscord, "", nil)
		resp := e.callback(t, user.ProviderDiscord, url.Values{"code": {"c1"}, "state": {f.state()}}, f.cookie)
		assertLocation(t, resp, httpSiteOrigin+"/login?error=provider_error")
		assertFlowCleared(t, resp)
		assert.Zero(t, e.count(t, "users"))
	})
	t.Run("provider_error on link", func(t *testing.T) {
		e := newOAuthEnv(t)
		s := cookieNamed(e.login(t, user.ProviderDiscord, "c1", ann, nil), interceptor.SessionCookieName)
		f := e.startLink(t, user.ProviderGoogle, "/me", s)
		resp := e.callback(t, user.ProviderGoogle, url.Values{"code": {"unknown-code"}, "state": {f.state()}}, f.cookie, s)
		assertLocation(t, resp, httpSiteOrigin+"/me?error=provider_error")
	})
	t.Run("no code and no error is a provider error", func(t *testing.T) {
		e := newOAuthEnv(t)
		f := e.start(t, user.ProviderDiscord, "", nil)
		resp := e.callback(t, user.ProviderDiscord, url.Values{"state": {f.state()}}, f.cookie)
		assertLocation(t, resp, httpSiteOrigin+"/login?error=provider_error")
	})
	t.Run("suspended", func(t *testing.T) {
		e := newOAuthEnv(t)
		u := e.userOf(t, cookieNamed(e.login(t, user.ProviderDiscord, "c1", ann, nil), interceptor.SessionCookieName))
		require.NoError(t, e.users.Suspend(context.Background(), u.ID, e.clk.Now()))
		resp := e.login(t, user.ProviderDiscord, "c2", ann, nil)
		assertLocation(t, resp, httpSiteOrigin+"/login?error=suspended")
		assertFlowCleared(t, resp)
		assert.Nil(t, cookieNamed(resp, interceptor.SessionCookieName), "no session for a suspended user")
	})
	// state_invalid: TestRule_AU12_CallbackRejectsBadState.
	// link_session_mismatch, identity_taken, provider_already_linked:
	// TestRule_AU03_LinkIdentityToCurrentUser.
}

func TestOAuth_StartAndRedirectRule(t *testing.T) {
	e := newOAuthEnv(t)

	t.Run("start sets the flow cookie and sends PKCE where supported", func(t *testing.T) {
		f := e.start(t, user.ProviderGoogle, "/g/x", nil)
		assert.Equal(t, "/auth", f.cookie.Path)
		assert.Equal(t, 600, f.cookie.MaxAge)
		assert.True(t, f.cookie.HttpOnly)
		assert.Equal(t, http.SameSiteLaxMode, f.cookie.SameSite)
		assert.Equal(t, e.fakes[user.ProviderGoogle].Endpoints().Auth, f.authURL.Scheme+"://"+f.authURL.Host+f.authURL.Path)
		q := f.authURL.Query()
		assert.Equal(t, httpSiteOrigin+"/auth/google/callback", q.Get("redirect_uri"))
		assert.Len(t, q.Get("state"), 43, "32 random bytes, base64url")
		require.NotEmpty(t, q.Get("code_challenge"))

		e.fakes[user.ProviderGoogle].Grant("pk", fakeoauth.Account{Subject: "pk", DisplayName: "P"})
		resp := e.callback(t, user.ProviderGoogle, url.Values{"code": {"pk"}, "state": {f.state()}}, f.cookie)
		assertLocation(t, resp, httpSiteOrigin+"/g/x")
		form := e.fakes[user.ProviderGoogle].LastTokenForm()
		assert.Equal(t, q.Get("code_challenge"), oauth.Challenge(form.Get("code_verifier")), "the verifier matches the challenge")
		assert.Equal(t, httpSiteOrigin+"/auth/google/callback", form.Get("redirect_uri"))
	})

	t.Run("every refused redirect becomes /", func(t *testing.T) {
		for i, redirect := range []string{"//x", `/\x`, "/a\nb", "/a\r\nb", "x", "https://evil.example", "/a//b", ""} {
			code := "r" + string(rune('a'+i))
			e.fakes[user.ProviderDiscord].Grant(code, fakeoauth.Account{Subject: code, DisplayName: "R"})
			f := e.start(t, user.ProviderDiscord, redirect, nil)
			resp := e.callback(t, user.ProviderDiscord, url.Values{"code": {code}, "state": {f.state()}}, f.cookie)
			assertLocation(t, resp, httpSiteOrigin+"/", "redirect %q", redirect)
		}
	})
}

func TestOAuth_LinkEndpoint(t *testing.T) {
	e := newOAuthEnv(t)
	s := cookieNamed(e.login(t, user.ProviderGoogle, "g1", fakeoauth.Account{Subject: "g", DisplayName: "G"}, nil), interceptor.SessionCookieName)

	resp := e.request(t, http.MethodPost, "/auth/discord/link", []*http.Cookie{s}, map[string]string{"Origin": httpSiteOrigin})
	assert.Equal(t, http.StatusOK, resp.StatusCode)
	assert.Equal(t, "application/json", resp.Header.Get("Content-Type"))
	var body map[string]string
	require.NoError(t, json.NewDecoder(resp.Body).Decode(&body))
	require.Len(t, body, 1)
	assert.True(t, strings.HasPrefix(body["url"], e.fakes[user.ProviderDiscord].Endpoints().Auth+"?"), body["url"])
	require.NotNil(t, cookieNamed(resp, oauth.FlowCookieName))

	empty := func(resp *http.Response) string {
		b, err := io.ReadAll(resp.Body)
		require.NoError(t, err)
		return string(b)
	}
	resp = e.request(t, http.MethodPost, "/auth/discord/link", nil, nil)
	assert.Equal(t, http.StatusUnauthorized, resp.StatusCode, "not logged in")
	assert.Empty(t, empty(resp))

	resp = e.request(t, http.MethodPost, "/auth/discord/link", []*http.Cookie{s}, map[string]string{"Origin": "https://evil.example"})
	assert.Equal(t, http.StatusForbidden, resp.StatusCode, "foreign Origin")
	assert.Empty(t, empty(resp))
	assert.Nil(t, cookieNamed(resp, oauth.FlowCookieName))

	resp = e.request(t, http.MethodPost, "/auth/line/link", []*http.Cookie{s}, map[string]string{"Origin": httpSiteOrigin})
	assert.Equal(t, http.StatusNotFound, resp.StatusCode, "provider not enabled")

	resp = e.request(t, http.MethodGet, "/auth/discord/link", []*http.Cookie{s}, nil)
	assert.Equal(t, http.StatusMethodNotAllowed, resp.StatusCode)
}

func TestOAuth_DisabledProviderIs404(t *testing.T) {
	e := newOAuthEnv(t)
	for _, path := range []string{"/auth/line/start", "/auth/line/callback?code=x&state=y", "/auth/apple/start", "/auth/nope/start"} {
		resp := e.request(t, http.MethodGet, path, nil, nil)
		assert.Equal(t, http.StatusNotFound, resp.StatusCode, path)
	}
	resp := e.request(t, http.MethodGet, "/auth/discord/start", nil, nil)
	assert.Equal(t, http.StatusFound, resp.StatusCode, "the enabled ones keep working")

	resp = e.request(t, http.MethodGet, "/auth/providers", nil, nil)
	var body struct {
		Providers []string `json:"providers"`
		DevLogin  bool     `json:"dev_login"`
	}
	require.NoError(t, json.NewDecoder(resp.Body).Decode(&body))
	assert.Equal(t, []string{"discord", "google"}, body.Providers)
}
