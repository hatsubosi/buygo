package handler_test

import (
	"context"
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
	"github.com/hatsubosi/buygo/api/internal/adapter/repository/postgres"
	"github.com/hatsubosi/buygo/api/internal/domain/user"
	"github.com/hatsubosi/buygo/api/internal/service"
	"github.com/hatsubosi/buygo/api/internal/testutil/clock"
	"github.com/hatsubosi/buygo/api/internal/testutil/pgtest"
)

const httpSiteOrigin = "http://buygo.test"

var httpT0 = time.Date(2026, 3, 1, 9, 0, 0, 0, time.UTC)

type authHTTPEnv struct {
	db     *gorm.DB
	srv    *httptest.Server
	client *http.Client
	svc    *service.SessionService
	users  user.Repository
}

func newAuthHTTPEnv(t *testing.T, devLogin bool) *authHTTPEnv {
	t.Helper()
	db := pgtest.New(t)
	clk := clock.New(httpT0)
	users := postgres.NewUserRepository(db)
	svc := service.NewSessionService(users, postgres.NewSessionRepository(db), postgres.NewAccessTokenRepository(db), clk.Now)
	dev := service.NewDevLoginService(users, postgres.NewIdentityRepository(db), clk.Now)

	mux := http.NewServeMux()
	handler.NewAuthHTTPHandler(svc, dev, handler.AuthHTTPConfig{
		SiteOrigin: httpSiteOrigin, SecureCookie: false, DevLogin: devLogin,
	}).Register(mux)
	srv := httptest.NewServer(mux)
	t.Cleanup(srv.Close)

	client := &http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	return &authHTTPEnv{db: db, srv: srv, client: client, svc: svc, users: users}
}

func (e *authHTTPEnv) do(t *testing.T, method, path string, hdr map[string]string) *http.Response {
	t.Helper()
	req, err := http.NewRequest(method, e.srv.URL+path, nil)
	require.NoError(t, err)
	for k, v := range hdr {
		req.Header.Set(k, v)
	}
	resp, err := e.client.Do(req)
	require.NoError(t, err)
	t.Cleanup(func() { _ = resp.Body.Close() })
	return resp
}

func (e *authHTTPEnv) devLogin(t *testing.T, query url.Values, hdr map[string]string) *http.Response {
	return e.do(t, http.MethodGet, "/auth/dev/login?"+query.Encode(), hdr)
}

func sessionCookie(resp *http.Response) *http.Cookie {
	for _, c := range resp.Cookies() {
		if c.Name == interceptor.SessionCookieName {
			return c
		}
	}
	return nil
}

func (e *authHTTPEnv) userByCookie(t *testing.T, c *http.Cookie) *user.User {
	t.Helper()
	a, err := e.svc.AuthenticateSession(context.Background(), c.Value)
	require.NoError(t, err)
	if a == nil {
		return nil
	}
	return a.User
}

func TestDevLogin_SetsSessionCookieAndRedirects(t *testing.T) {
	e := newAuthHTTPEnv(t, true)
	resp := e.devLogin(t, url.Values{"name": {"alice"}, "redirect": {"/g/x"}}, nil)

	assert.Equal(t, http.StatusFound, resp.StatusCode)
	assert.Equal(t, httpSiteOrigin+"/g/x", resp.Header.Get("Location"))
	c := sessionCookie(resp)
	require.NotNil(t, c)
	assert.True(t, c.HttpOnly)
	assert.Equal(t, http.SameSiteLaxMode, c.SameSite)
	assert.Equal(t, "/", c.Path)
	assert.Equal(t, 2592000, c.MaxAge)
	assert.False(t, c.Secure)

	u := e.userByCookie(t, c)
	require.NotNil(t, u, "the cookie must name a live session")
	assert.Equal(t, "alice", u.DisplayName)
	assert.Equal(t, user.RoleUser, u.Role, "role omitted means user")
	assert.True(t, u.CreatedAt.Equal(httpT0))
}

func TestDevLogin_SecureCookieOutsideDevelopment(t *testing.T) {
	db := pgtest.New(t)
	users := postgres.NewUserRepository(db)
	svc := service.NewSessionService(users, postgres.NewSessionRepository(db), postgres.NewAccessTokenRepository(db), time.Now)
	dev := service.NewDevLoginService(users, postgres.NewIdentityRepository(db), time.Now)
	mux := http.NewServeMux()
	handler.NewAuthHTTPHandler(svc, dev, handler.AuthHTTPConfig{SiteOrigin: httpSiteOrigin, SecureCookie: true, DevLogin: true}).Register(mux)
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/auth/dev/login?name=a", nil))
	c := sessionCookie(rec.Result())
	require.NotNil(t, c)
	assert.True(t, c.Secure)
}

func TestDevLogin_Parameters(t *testing.T) {
	e := newAuthHTTPEnv(t, true)
	cases := []struct {
		name  string
		query url.Values
		want  int
	}{
		{"role boss", url.Values{"name": {"a"}, "role": {"boss"}}, http.StatusBadRequest},
		{"role organizer", url.Values{"name": {"a"}, "role": {"organizer"}}, http.StatusFound},
		{"role sysadmin", url.Values{"name": {"b"}, "role": {"sysadmin"}}, http.StatusFound},
		{"name missing", url.Values{}, http.StatusBadRequest},
		{"name empty", url.Values{"name": {""}}, http.StatusBadRequest},
		{"name spaces", url.Values{"name": {"   "}}, http.StatusBadRequest},
		{"name 51 runes", url.Values{"name": {strings.Repeat("x", 51)}}, http.StatusBadRequest},
		{"name 50 runes", url.Values{"name": {strings.Repeat("x", 50)}}, http.StatusFound},
		{"name 50 chinese runes", url.Values{"name": {strings.Repeat("字", 50)}}, http.StatusFound},
		{"name 51 chinese runes", url.Values{"name": {strings.Repeat("字", 51)}}, http.StatusBadRequest},
		{"name invalid utf8", url.Values{"name": {"\xff\xfe"}}, http.StatusBadRequest},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			resp := e.devLogin(t, c.query, nil)
			assert.Equal(t, c.want, resp.StatusCode)
			if c.want == http.StatusBadRequest {
				assert.Nil(t, sessionCookie(resp), "a rejected request sets no cookie")
			}
		})
	}
}

func TestDevLogin_NameIsTrimmed(t *testing.T) {
	e := newAuthHTTPEnv(t, true)
	c := sessionCookie(e.devLogin(t, url.Values{"name": {"  bob  "}}, nil))
	require.NotNil(t, c)
	assert.Equal(t, "bob", e.userByCookie(t, c).DisplayName)
}

func TestDevLogin_RedirectRule(t *testing.T) {
	e := newAuthHTTPEnv(t, true)
	cases := []struct{ name, redirect, want string }{
		{"path", "/g/x", "/g/x"},
		{"path with query", "/g/x?a=1", "/g/x?a=1"},
		{"omitted", "", "/"},
		{"double slash", "//evil", "/"},
		{"double slash inside", "/a//b", "/"},
		{"backslash", `/\evil`, "/"},
		{"newline", "/a\nb", "/"},
		{"carriage return", "/a\rb", "/"},
		{"tab", "/a\tb", "/"},
		{"no leading slash", "evil.example/x", "/"},
		{"absolute url", "http://evil.example/", "/"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			q := url.Values{"name": {"r"}}
			if c.redirect != "" {
				q.Set("redirect", c.redirect)
			}
			resp := e.devLogin(t, q, nil)
			require.Equal(t, http.StatusFound, resp.StatusCode)
			assert.Equal(t, httpSiteOrigin+c.want, resp.Header.Get("Location"))
		})
	}
}

func TestDevLogin_SameNameSameUserRoleFollowsLatest(t *testing.T) {
	e := newAuthHTTPEnv(t, true)
	c1 := sessionCookie(e.devLogin(t, url.Values{"name": {"carol"}, "role": {"organizer"}}, nil))
	c2 := sessionCookie(e.devLogin(t, url.Values{"name": {"carol"}, "role": {"sysadmin"}}, nil))
	c3 := sessionCookie(e.devLogin(t, url.Values{"name": {"carol"}}, nil))
	require.NotNil(t, c1)
	require.NotNil(t, c2)
	require.NotNil(t, c3)
	u1, u2, u3 := e.userByCookie(t, c1), e.userByCookie(t, c2), e.userByCookie(t, c3)
	require.NotNil(t, u1)
	assert.Equal(t, u1.ID, u2.ID)
	assert.Equal(t, u1.ID, u3.ID)
	assert.Equal(t, user.RoleUser, u3.Role, "the latest login's role wins")
	got, err := e.users.GetByID(context.Background(), u1.ID)
	require.NoError(t, err)
	assert.Equal(t, user.RoleUser, got.Role)
}

func TestDevLogin_ReplacesTheRequestsSession(t *testing.T) {
	e := newAuthHTTPEnv(t, true)
	c1 := sessionCookie(e.devLogin(t, url.Values{"name": {"first"}}, nil))
	require.NotNil(t, c1)
	c2 := sessionCookie(e.devLogin(t, url.Values{"name": {"second"}}, map[string]string{"Cookie": c1.Name + "=" + c1.Value}))
	require.NotNil(t, c2)
	assert.Nil(t, e.userByCookie(t, c1), "the old session is gone")
	assert.Equal(t, "second", e.userByCookie(t, c2).DisplayName)
}

func TestDevLogin_SuspendedUserGetsNoSession(t *testing.T) {
	e := newAuthHTTPEnv(t, true)
	c := sessionCookie(e.devLogin(t, url.Values{"name": {"dave"}}, nil))
	u := e.userByCookie(t, c)
	require.NoError(t, e.users.Suspend(context.Background(), u.ID, httpT0))

	resp := e.devLogin(t, url.Values{"name": {"dave"}, "role": {"sysadmin"}}, nil)
	assert.Equal(t, http.StatusFound, resp.StatusCode)
	assert.Equal(t, httpSiteOrigin+"/login?error=suspended", resp.Header.Get("Location"))
	assert.Nil(t, sessionCookie(resp))
	got, err := e.users.GetByID(context.Background(), u.ID)
	require.NoError(t, err)
	assert.Equal(t, user.RoleUser, got.Role, "a suspended user's role is left alone")
}

func TestLogout_DeletesSessionAndClearsCookie(t *testing.T) {
	e := newAuthHTTPEnv(t, true)
	c := sessionCookie(e.devLogin(t, url.Values{"name": {"erin"}}, nil))
	require.NotNil(t, e.userByCookie(t, c))

	resp := e.do(t, http.MethodPost, "/auth/logout", map[string]string{
		"Cookie": c.Name + "=" + c.Value, "Origin": httpSiteOrigin,
	})
	assert.Equal(t, http.StatusNoContent, resp.StatusCode)
	cleared := sessionCookie(resp)
	require.NotNil(t, cleared)
	assert.Less(t, cleared.MaxAge, 0)
	assert.Equal(t, "/", cleared.Path)
	assert.True(t, cleared.HttpOnly)
	assert.Equal(t, http.SameSiteLaxMode, cleared.SameSite)
	assert.Nil(t, e.userByCookie(t, c))
}

func TestLogout_WrongOriginIs403AndKeepsSession(t *testing.T) {
	e := newAuthHTTPEnv(t, true)
	c := sessionCookie(e.devLogin(t, url.Values{"name": {"frank"}}, nil))
	for _, origin := range []string{"http://evil.test", "null", httpSiteOrigin + "/"} {
		resp := e.do(t, http.MethodPost, "/auth/logout", map[string]string{
			"Cookie": c.Name + "=" + c.Value, "Origin": origin,
		})
		assert.Equal(t, http.StatusForbidden, resp.StatusCode, origin)
		body, _ := io.ReadAll(resp.Body)
		assert.Empty(t, body)
		assert.Nil(t, sessionCookie(resp))
		assert.NotNil(t, e.userByCookie(t, c), "session must survive a refused logout")
	}
}

func TestLogout_NoCookieIs204(t *testing.T) {
	e := newAuthHTTPEnv(t, true)
	resp := e.do(t, http.MethodPost, "/auth/logout", nil)
	assert.Equal(t, http.StatusNoContent, resp.StatusCode)
	resp = e.do(t, http.MethodPost, "/auth/logout", map[string]string{"Cookie": interceptor.SessionCookieName + "=unknown"})
	assert.Equal(t, http.StatusNoContent, resp.StatusCode)
}

func TestLogout_GetIsNotAllowed(t *testing.T) {
	e := newAuthHTTPEnv(t, true)
	resp := e.do(t, http.MethodGet, "/auth/logout", nil)
	assert.Equal(t, http.StatusMethodNotAllowed, resp.StatusCode)
}

func TestProviders(t *testing.T) {
	for _, dev := range []bool{true, false} {
		e := newAuthHTTPEnv(t, dev)
		resp := e.do(t, http.MethodGet, "/auth/providers", nil)
		assert.Equal(t, http.StatusOK, resp.StatusCode)
		assert.Equal(t, "application/json", resp.Header.Get("Content-Type"))
		body, err := io.ReadAll(resp.Body)
		require.NoError(t, err)
		want := `{"providers":[],"dev_login":false}`
		if dev {
			want = `{"providers":[],"dev_login":true}`
		}
		assert.JSONEq(t, want, string(body))
		assert.Contains(t, string(body), `"providers":[]`)
	}
}
