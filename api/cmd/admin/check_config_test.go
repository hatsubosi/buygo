package main

import (
	"bytes"
	"context"
	"errors"
	"io"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// goodEnv is a complete production environment with fake values.
func goodEnv() map[string]string {
	return map[string]string{
		"APP_ENV":                     "production",
		"BUYGO_SITE_ORIGIN":           "https://buygo.example",
		"BUYGO_CONTACT_URL":           "https://forms.example/contact",
		"BUYGO_COOKIE_KEY":            strings.Repeat("A", 43),
		"BUYGO_DISCORD_CLIENT_ID":     "d-id",
		"BUYGO_DISCORD_CLIENT_SECRET": "d-secret",
		"BUYGO_GOOGLE_CLIENT_ID":      "g-id",
		"BUYGO_GOOGLE_CLIENT_SECRET":  "g-secret",
		"BUYGO_S3_ENDPOINT":           "https://acct.r2.cloudflarestorage.com",
		"BUYGO_S3_BUCKET":             "images",
		"BUYGO_S3_ACCESS_KEY_ID":      "key-id",
		"BUYGO_S3_SECRET_ACCESS_KEY":  "key-secret",
		"BUYGO_IMAGE_PUBLIC_BASE_URL": "https://img.buygo.example",
		"DB_USER":                     "buygo",
		"DB_NAME":                     "buygo",
		"DB_PASSWORD":                 "db-secret",
		"BUYGO_TRUSTED_PROXY":         "true",
	}
}

func envOf(m map[string]string, set map[string]string) func(string) string {
	return func(k string) string {
		if v, ok := set[k]; ok {
			return v
		}
		return m[k]
	}
}

func TestCheckConfig_Good(t *testing.T) {
	var out bytes.Buffer
	require.NoError(t, checkConfig(envOf(goodEnv(), nil), &out))
	assert.Equal(t, `settings ok
  environment: production
  site origin: https://buygo.example
  login providers: discord, google
  image storage: on, in R2 or another service
  database pool: 20 connections
  trusted proxy: on
  mail: off
  discord channels: off
`, out.String())
}

func TestCheckConfig_AllProblemsOneLineEach(t *testing.T) {
	var out bytes.Buffer
	err := checkConfig(envOf(goodEnv(), map[string]string{
		"BUYGO_SITE_ORIGIN":           "buygo.example",
		"BUYGO_DISCORD_CLIENT_SECRET": "",
		"RATE_LIMIT_RPS":              "fast",
	}), &out)
	var wrong *settingsError
	require.True(t, errors.As(err, &wrong), "the error says problems were found: %v", err)
	assert.Equal(t, 3, wrong.count)
	lines := strings.Split(strings.TrimRight(out.String(), "\n"), "\n")
	require.Len(t, lines, 3, out.String())
	assert.Contains(t, lines[0], "BUYGO_SITE_ORIGIN")
	assert.Contains(t, lines[1], "BUYGO_DISCORD_CLIENT_SECRET")
	assert.Contains(t, lines[2], "RATE_LIMIT_RPS")
	assert.NotContains(t, out.String(), "settings ok")
	assert.Equal(t, "3 settings are wrong; the server would not start with them", err.Error())
}

// The command never prints a secret, not even a part of one.
func TestCheckConfig_NeverPrintsSecrets(t *testing.T) {
	secrets := map[string]string{
		"BUYGO_COOKIE_KEY": "FAKE-COOKIE-KEY-VALUE", "DB_PASSWORD": "FAKE-DB-PASSWORD-VALUE",
		"BUYGO_DISCORD_CLIENT_SECRET": "FAKE-DISCORD-SECRET-VALUE", "BUYGO_LINE_CLIENT_SECRET": "FAKE-LINE-SECRET-VALUE",
		"BUYGO_GOOGLE_CLIENT_SECRET": "FAKE-GOOGLE-SECRET-VALUE",
		"BUYGO_S3_ACCESS_KEY_ID":     "FAKE-S3-KEY-ID-VALUE", "BUYGO_S3_SECRET_ACCESS_KEY": "FAKE-S3-SECRET-VALUE",
	}
	for label, set := range map[string]map[string]string{
		// secrets valid except the cookie key, which cannot be both fake and valid
		"faulty": merge(secrets, map[string]string{"BUYGO_S3_ENDPOINT": "nope", "DB_MAX_OPEN_CONNS": "x"}),
		"good":   merge(secrets, map[string]string{"BUYGO_COOKIE_KEY": strings.Repeat("A", 43)}),
	} {
		var out bytes.Buffer
		_ = checkConfig(envOf(goodEnv(), set), &out)
		for name, value := range secrets {
			for _, part := range []string{value, value[:10]} {
				assert.NotContains(t, out.String(), part, "%s: %s leaked", label, name)
			}
		}
		if label == "faulty" {
			assert.Contains(t, out.String(), "BUYGO_COOKIE_KEY", "it still names the setting")
		}
	}
}

func merge(a, b map[string]string) map[string]string {
	out := map[string]string{}
	for k, v := range a {
		out[k] = v
	}
	for k, v := range b {
		out[k] = v
	}
	return out
}

// Through the real entry point: the process environment, no database, no
// .env file, exit status as an error or not.
func TestCheckConfig_RunsWithoutDatabase(t *testing.T) {
	for k := range goodEnv() {
		t.Setenv(k, "")
	}
	for k, v := range goodEnv() {
		t.Setenv(k, v)
	}
	// A database that does not exist: the command must not try it.
	t.Setenv("DB_HOST", "db.invalid")
	var out bytes.Buffer
	done := make(chan error, 1)
	go func() { done <- runAll(context.Background(), []string{"check-config"}, empty, &out, io.Discard) }()
	select {
	case err := <-done:
		require.NoError(t, err)
	case <-time.After(5 * time.Second):
		t.Fatal("check-config waited for something: it must not connect")
	}
	assert.True(t, strings.HasPrefix(out.String(), "settings ok\n"), out.String())

	t.Setenv("BUYGO_COOKIE_KEY", "short")
	out.Reset()
	err := runAll(context.Background(), []string{"check-config"}, empty, &out, io.Discard)
	var wrong *settingsError
	require.True(t, errors.As(err, &wrong))
	assert.Contains(t, out.String(), "BUYGO_COOKIE_KEY")
}

func TestCheckConfig_Arguments(t *testing.T) {
	assert.Error(t, checkArgs([]string{"check-config", "extra"}))
	assert.NoError(t, checkArgs([]string{"check-config"}))
}
