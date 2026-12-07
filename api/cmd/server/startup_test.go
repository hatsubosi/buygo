package main

import (
	"context"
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
