package main

import (
	"context"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

// A-13: BUYGO_SITE_ORIGIN unset → http://localhost:<port> in development,
// refuse to start otherwise; a set value must be a bare origin.
func TestSiteOriginFromEnv(t *testing.T) {
	ok := []struct{ appEnv, port, value, want string }{
		{"development", "8080", "", "http://localhost:8080"},
		{"development", "9000", "", "http://localhost:9000"},
		{"development", "8080", "http://localhost:4200", "http://localhost:4200"},
		{"production", "8080", "https://buygo.example", "https://buygo.example"},
		{"", "8080", "https://buygo.example:8443", "https://buygo.example:8443"},
	}
	for _, c := range ok {
		got, err := siteOriginFromEnv(c.appEnv, c.port, c.value)
		if err != nil || got != c.want {
			t.Errorf("siteOriginFromEnv(%q, %q, %q) = %q, %v; want %q", c.appEnv, c.port, c.value, got, err, c.want)
		}
	}

	bad := []struct{ appEnv, value string }{
		{"", ""},
		{"production", ""},
		{"production", "https://buygo.example/"},
		{"production", "https://buygo.example/app"},
		{"production", "buygo.example"},
		{"production", "ftp://buygo.example"},
		{"production", "https://buygo.example?x=1"},
		{"production", "https://user@buygo.example"},
		{"development", "localhost:4200"},
	}
	for _, c := range bad {
		if got, err := siteOriginFromEnv(c.appEnv, "8080", c.value); err == nil {
			t.Errorf("siteOriginFromEnv(%q, %q) = %q, want an error", c.appEnv, c.value, got)
		}
	}
}

// The session purge runs once at startup, then on every tick, and stops with
// its context.
func TestRunPeriodic(t *testing.T) {
	var calls atomic.Int32
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() {
		defer close(done)
		runPeriodic(ctx, 10*time.Millisecond, func(context.Context) {
			if calls.Add(1) == 3 {
				cancel()
			}
		})
	}()
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("runPeriodic did not stop after its context was cancelled")
	}
	if got := calls.Load(); got != 3 {
		t.Fatalf("calls = %d, want 3", got)
	}
}

func TestRunPeriodic_RunsAtStartBeforeAnyTick(t *testing.T) {
	ran := make(chan struct{}, 1)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go runPeriodic(ctx, time.Hour, func(context.Context) { ran <- struct{}{} })
	select {
	case <-ran:
	case <-time.After(5 * time.Second):
		t.Fatal("the first run must not wait for the interval")
	}
}

func TestDevLoginFromEnv(t *testing.T) {
	for _, c := range []struct {
		appEnv, value string
		want          bool
		wantErr       bool
	}{
		{"development", "true", true, false},
		{"development", "", false, false},
		{"development", "false", false, false},
		{"production", "", false, false},
		{"", "", false, false},
		{"production", "true", false, true},
		{"", "true", false, true},
		{"staging", "true", false, true},
	} {
		got, err := devLoginFromEnv(c.appEnv, c.value)
		if got != c.want || (err != nil) != c.wantErr {
			t.Errorf("devLoginFromEnv(%q, %q) = %v, %v; want %v, error %v", c.appEnv, c.value, got, err, c.want, c.wantErr)
		}
	}
}

// A-13: BUYGO_COOKIE_KEY must be at least 32 bytes of base64 outside
// development; in development a missing key gets a random one per start.
func TestCookieKeyFromEnv(t *testing.T) {
	good := strings.Repeat("A", 43)
	for _, env := range []string{"", "production", "development"} {
		key, err := cookieKeyFromEnv(env, good)
		if err != nil || len(key) != 32 {
			t.Errorf("cookieKeyFromEnv(%q, good) = %d bytes, %v", env, len(key), err)
		}
	}
	for _, env := range []string{"", "production"} {
		for _, bad := range []string{"", strings.Repeat("A", 40), "not base64!"} {
			if _, err := cookieKeyFromEnv(env, bad); err == nil {
				t.Errorf("cookieKeyFromEnv(%q, %q): want an error (refuse to start)", env, bad)
			}
		}
	}
	k1, err1 := cookieKeyFromEnv("development", "")
	k2, err2 := cookieKeyFromEnv("development", "")
	if err1 != nil || err2 != nil || len(k1) != 32 || string(k1) == string(k2) {
		t.Errorf("development without a key: want a fresh random 32-byte key, got %d bytes (%v, %v)", len(k1), err1, err2)
	}
	if _, err := cookieKeyFromEnv("development", "short"); err == nil {
		t.Error("a key that is set but invalid is refused in development too")
	}
}

// A-13: a provider is enabled by its client ID; an ID without its secret
// refuses to start.
func TestProvidersFromEnv(t *testing.T) {
	env := func(m map[string]string) func(string) string { return func(k string) string { return m[k] } }

	got, order, err := providersFromEnv(env(map[string]string{
		"BUYGO_GOOGLE_CLIENT_ID": "g-id", "BUYGO_GOOGLE_CLIENT_SECRET": "g-secret",
		"BUYGO_DISCORD_CLIENT_ID": "d-id", "BUYGO_DISCORD_CLIENT_SECRET": "d-secret",
	}))
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 2 || got["discord"] == nil || got["google"] == nil || got["line"] != nil {
		t.Errorf("enabled providers = %v", got)
	}
	if strings.Join(order, ",") != "discord,google" {
		t.Errorf("order = %v, want discord,google", order)
	}

	got, order, err = providersFromEnv(env(nil))
	if err != nil || len(got) != 0 || len(order) != 0 {
		t.Errorf("no settings: %v %v %v", got, order, err)
	}

	for _, p := range []string{"DISCORD", "LINE", "GOOGLE"} {
		if _, _, err := providersFromEnv(env(map[string]string{"BUYGO_" + p + "_CLIENT_ID": "id"})); err == nil {
			t.Errorf("%s: an ID without a secret must refuse to start", p)
		}
	}
}
