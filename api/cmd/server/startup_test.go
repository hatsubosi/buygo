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

func TestDefaultTimeZoneFromEnv(t *testing.T) {
	for value, want := range map[string]string{
		"": "Asia/Taipei", "Asia/Taipei": "Asia/Taipei", "America/New_York": "America/New_York", "UTC": "UTC",
	} {
		if got, err := defaultTimeZoneFromEnv(value); err != nil || got != want {
			t.Errorf("defaultTimeZoneFromEnv(%q) = %q, %v; want %q", value, got, err, want)
		}
	}
	for _, value := range []string{"Local", "Mars/Base", " Asia/Tokyo", "taipei time"} {
		if got, err := defaultTimeZoneFromEnv(value); err == nil {
			t.Errorf("defaultTimeZoneFromEnv(%q) = %q, want an error", value, got)
		}
	}
}

func TestContactURLFromEnv(t *testing.T) {
	const form = "https://forms.example/d/abc?usp=x#top"
	for _, appEnv := range []string{"development", "production", ""} {
		if got, err := contactURLFromEnv(appEnv, form); err != nil || got != form {
			t.Errorf("contactURLFromEnv(%q, form) = %q, %v", appEnv, got, err)
		}
		for _, value := range []string{"http://forms.example/a", "javascript:alert(1)", "mailto:a@b.example", "forms.example/a", "https://", "https://user@forms.example/"} {
			if got, err := contactURLFromEnv(appEnv, value); err == nil {
				t.Errorf("contactURLFromEnv(%q, %q) = %q, want an error", appEnv, value, got)
			}
		}
	}
	if got, err := contactURLFromEnv("development", ""); err != nil || got != "" {
		t.Errorf("unset in development = %q, %v; want empty", got, err)
	}
	for _, appEnv := range []string{"production", ""} {
		if _, err := contactURLFromEnv(appEnv, ""); err == nil {
			t.Errorf("unset with APP_ENV=%q must be an error", appEnv)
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

func TestImageStorageFromEnv(t *testing.T) {
	full := map[string]string{
		"BUYGO_S3_ENDPOINT":           "https://acct.r2.cloudflarestorage.com",
		"BUYGO_S3_BUCKET":             "images",
		"BUYGO_S3_ACCESS_KEY_ID":      "id",
		"BUYGO_S3_SECRET_ACCESS_KEY":  "secret",
		"BUYGO_IMAGE_PUBLIC_BASE_URL": "https://img.example.com/",
	}
	env := func(m map[string]string, drop string, set map[string]string) func(string) string {
		return func(k string) string {
			if k == drop {
				return ""
			}
			if v, ok := set[k]; ok {
				return v
			}
			return m[k]
		}
	}

	cfg, base, on, err := imageStorageFromEnv("production", env(full, "", nil))
	if err != nil || !on {
		t.Fatalf("all set: on=%v err=%v", on, err)
	}
	if cfg.Endpoint != full["BUYGO_S3_ENDPOINT"] || cfg.Bucket != "images" || cfg.AccessKeyID != "id" || cfg.SecretAccessKey != "secret" || cfg.Region != "" {
		t.Fatalf("cfg = %+v", cfg)
	}
	if base != "https://img.example.com" {
		t.Fatalf("base = %q, want the trailing slash trimmed", base)
	}
	cfg, _, _, _ = imageStorageFromEnv("production", env(full, "", map[string]string{"BUYGO_S3_REGION": "us-east-1"}))
	if cfg.Region != "us-east-1" {
		t.Fatalf("region = %q", cfg.Region)
	}

	for _, name := range imageSettings {
		if _, _, _, err := imageStorageFromEnv("production", env(full, name, nil)); err == nil || !strings.Contains(err.Error(), name) {
			t.Errorf("production without %s: err = %v, want it named", name, err)
		}
		if _, _, _, err := imageStorageFromEnv("", env(full, name, nil)); err == nil {
			t.Errorf("unset APP_ENV counts as production: without %s no error", name)
		}
		_, base, on, err := imageStorageFromEnv("development", env(full, name, nil))
		if err != nil || on || base != "" {
			t.Errorf("development without %s: on=%v base=%q err=%v, want uploads off", name, on, base, err)
		}
	}

	if _, _, _, err := imageStorageFromEnv("production", env(full, "", map[string]string{"BUYGO_IMAGE_PUBLIC_BASE_URL": "http://img.example.com"})); err == nil {
		t.Error("production with an http image base: no error")
	}
	if _, _, on, err := imageStorageFromEnv("development", env(full, "", map[string]string{"BUYGO_IMAGE_PUBLIC_BASE_URL": "http://storage.localhost:8333/b"})); err != nil || !on {
		t.Errorf("development with an http image base: on=%v err=%v", on, err)
	}

	for _, bad := range []map[string]string{
		{"BUYGO_S3_ENDPOINT": "acct.r2.cloudflarestorage.com"},
		{"BUYGO_S3_ENDPOINT": "ftp://x"},
		{"BUYGO_IMAGE_PUBLIC_BASE_URL": "/images"},
		{"BUYGO_IMAGE_PUBLIC_BASE_URL": "https://img.example.com/?a=1"},
	} {
		if _, _, _, err := imageStorageFromEnv("development", env(full, "", bad)); err == nil {
			t.Errorf("%v: no error", bad)
		}
	}
}
