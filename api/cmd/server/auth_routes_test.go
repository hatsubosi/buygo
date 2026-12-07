package main

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/hatsubosi/buygo/api/internal/testutil/pgtest"
)

func TestMain(m *testing.M) { pgtest.Main(m) }

// AU-11: the dev login exists only with APP_ENV=development and
// BUYGO_DEV_LOGIN=true; with the flag in any other environment the server
// refuses to start.
func TestRule_AU11_DevLoginOnlyInDevelopment(t *testing.T) {
	devLoginStatus := func(t *testing.T, appEnv, flag string) (int, error) {
		t.Helper()
		enabled, err := devLoginFromEnv(appEnv, flag)
		if err != nil {
			return 0, err
		}
		mux := http.NewServeMux()
		registerAuthRoutes(mux, pgtest.New(t), "http://buygo.test", appEnv, enabled)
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
