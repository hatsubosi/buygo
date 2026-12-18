package main

import (
	"net/http"
	"net/http/httptest"
	"net/url"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/hatsubosi/buygo/api/cmd/internal/settings"
	"github.com/hatsubosi/buygo/api/internal/testutil/pgtest"
)

func TestMain(m *testing.M) { pgtest.Main(m) }

// AU-11: the dev login exists only with APP_ENV=development and
// BUYGO_DEV_LOGIN=true; with the flag in any other environment the server
// refuses to start.
func TestRule_AU11_DevLoginOnlyInDevelopment(t *testing.T) {
	devLoginStatus := func(t *testing.T, appEnv, flag string) (int, error) {
		t.Helper()
		enabled, err := settings.DevLoginFromEnv(appEnv, flag)
		if err != nil {
			return 0, err
		}
		mux := http.NewServeMux()
		registerAuthRoutes(mux, pgtest.New(t), authConfig{SiteOrigin: "http://buygo.test", AppEnv: appEnv, DevLogin: enabled, CookieKey: testCookieKey})
		rec := httptest.NewRecorder()
		mux.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/auth/dev/login?name=x", nil))
		return rec.Code, nil
	}

	t.Run("development with the flag has the route", func(t *testing.T) {
		code, err := devLoginStatus(t, "development", "true")
		require.NoError(t, err)
		assert.Equal(t, http.StatusFound, code)
	})
	t.Run("production with the flag refuses to start", func(t *testing.T) {
		_, err := devLoginStatus(t, "production", "true")
		assert.Error(t, err)
	})
	t.Run("APP_ENV unset with the flag refuses to start", func(t *testing.T) {
		_, err := devLoginStatus(t, "", "true")
		assert.Error(t, err)
	})
	t.Run("development without the flag has no route", func(t *testing.T) {
		code, err := devLoginStatus(t, "development", "")
		require.NoError(t, err)
		assert.Equal(t, http.StatusNotFound, code)
	})
}

var testCookieKey = []byte("0123456789abcdef0123456789abcdef")

// A provider without a client ID answers 404 on all its
// endpoints and is left out of /auth/providers; the others work.
func TestAuthRoutes_ProviderWithoutClientIDIsDisabled(t *testing.T) {
	cfg, errs := settings.Load(func(k string) string {
		return map[string]string{"APP_ENV": "development", "BUYGO_LINE_CLIENT_ID": "l-id", "BUYGO_LINE_CLIENT_SECRET": "l-secret"}[k]
	})
	require.Empty(t, errs)
	providers, order := cfg.Providers, cfg.ProviderOrder
	mux := http.NewServeMux()
	registerAuthRoutes(mux, pgtest.New(t), authConfig{
		SiteOrigin: "http://buygo.test", AppEnv: "production", CookieKey: testCookieKey,
		Providers: providers, ProviderOrder: order,
	})
	serve := func(method, path string) *httptest.ResponseRecorder {
		rec := httptest.NewRecorder()
		mux.ServeHTTP(rec, httptest.NewRequest(method, path, nil))
		return rec
	}

	for _, p := range []string{"discord", "google"} {
		assert.Equal(t, http.StatusNotFound, serve(http.MethodGet, "/auth/"+p+"/start").Code, p)
		assert.Equal(t, http.StatusNotFound, serve(http.MethodGet, "/auth/"+p+"/callback?code=c&state=s").Code, p)
		assert.Equal(t, http.StatusNotFound, serve(http.MethodPost, "/auth/"+p+"/link").Code, p)
	}
	rec := serve(http.MethodGet, "/auth/line/start")
	assert.Equal(t, http.StatusFound, rec.Code)
	assert.Contains(t, rec.Header().Get("Location"), "https://access.line.me/oauth2/v2.1/authorize?")
	assert.Contains(t, rec.Header().Get("Location"), "redirect_uri="+url.QueryEscape("http://buygo.test/auth/line/callback"))

	assert.JSONEq(t, `{"providers":["line"],"dev_login":false}`, serve(http.MethodGet, "/auth/providers").Body.String())
}
