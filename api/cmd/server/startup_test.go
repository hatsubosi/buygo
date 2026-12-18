package main

import (
	"context"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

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

// The server path: with any wrong setting loadSettings returns an error, which
// makes main exit before it opens the database. Whatever Load finds is what
// `admin check-config` prints, so the two agree.
func TestLoadSettings_RefusesEachFault(t *testing.T) {
	good := map[string]string{
		"APP_ENV": "production", "BUYGO_SITE_ORIGIN": "https://buygo.example", "BUYGO_CONTACT_URL": "https://forms.example/c",
		"BUYGO_COOKIE_KEY": strings.Repeat("A", 43), "DB_PASSWORD": "pw",
		"BUYGO_S3_ENDPOINT": "https://s3.example", "BUYGO_S3_BUCKET": "b", "BUYGO_S3_ACCESS_KEY_ID": "k",
		"BUYGO_S3_SECRET_ACCESS_KEY": "s", "BUYGO_IMAGE_PUBLIC_BASE_URL": "https://img.example",
	}
	load := func(set map[string]string) error {
		_, err := loadSettings(func(k string) string {
			if v, ok := set[k]; ok {
				return v
			}
			return good[k]
		})
		return err
	}
	if err := load(nil); err != nil {
		t.Fatalf("a good set was refused: %v", err)
	}
	for name, set := range map[string]map[string]string{
		"origin":            {"BUYGO_SITE_ORIGIN": "buygo.example"},
		"time zone":         {"BUYGO_DEFAULT_TIME_ZONE": "Mars/Base"},
		"contact":           {"BUYGO_CONTACT_URL": "http://forms.example"},
		"dev login":         {"BUYGO_DEV_LOGIN": "true"},
		"cookie key":        {"BUYGO_COOKIE_KEY": ""},
		"provider id only":  {"BUYGO_LINE_CLIENT_ID": "id"},
		"provider key only": {"BUYGO_LINE_CLIENT_SECRET": "s"},
		"image storage":     {"BUYGO_S3_BUCKET": ""},
		"database password": {"DB_PASSWORD": ""},
		"db log level":      {"BUYGO_DB_LOG_LEVEL": "loud"},
		"pool":              {"DB_MAX_OPEN_CONNS": "abc"},
		"rate limit":        {"RATE_LIMIT_RPS": "fast"},
		"rate burst":        {"RATE_LIMIT_BURST": "0"},
		"port":              {"PORT": "eighty"},
	} {
		if err := load(set); err == nil {
			t.Errorf("%s: the server would start with %v", name, set)
		}
	}
}
