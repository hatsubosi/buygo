package main

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/hatsubosi/buygo/api/internal/adapter/memory"
	"github.com/hatsubosi/buygo/api/internal/testutil/clock"
)

var t0 = time.Date(2026, 1, 1, 12, 0, 0, 0, time.UTC)

func okHandler() http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(http.StatusNoContent) })
}

func TestClientIP(t *testing.T) {
	tests := []struct {
		name    string
		remote  string
		xff     []string
		trusted bool
		want    string
	}{
		{"untrusted uses conn addr", "10.0.0.1:1234", []string{"9.9.9.9"}, false, "10.0.0.1"},
		{"untrusted ignores spoofed header", "10.0.0.1:1234", []string{"1.2.3.4, 5.6.7.8"}, false, "10.0.0.1"},
		{"trusted uses rightmost", "10.0.0.1:1234", []string{"5.6.7.8"}, true, "5.6.7.8"},
		{"trusted ignores forged left entries", "10.0.0.1:1234", []string{"6.6.6.6, 7.7.7.7 ,  5.6.7.8 "}, true, "5.6.7.8"},
		{"trusted uses rightmost of the last header line", "10.0.0.1:1234", []string{"6.6.6.6", "1.2.3.4, 5.6.7.8"}, true, "5.6.7.8"},
		{"trusted missing header falls back", "10.0.0.1:1234", nil, true, "10.0.0.1"},
		{"trusted empty header falls back", "10.0.0.1:1234", []string{""}, true, "10.0.0.1"},
		{"trusted blank rightmost falls back", "10.0.0.1:1234", []string{"1.2.3.4, "}, true, "10.0.0.1"},
		{"ipv6 conn addr", "[::1]:8080", nil, false, "::1"},
		{"conn addr without port kept raw", "pipe", nil, false, "pipe"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			r := httptest.NewRequest(http.MethodGet, "/", nil)
			r.RemoteAddr = tt.remote
			for _, v := range tt.xff {
				r.Header.Add("X-Forwarded-For", v)
			}
			if got := clientIP(r, tt.trusted); got != tt.want {
				t.Fatalf("clientIP = %q, want %q", got, tt.want)
			}
		})
	}
}

func TestRateLimiter_KeysOnRightmostXFFWhenTrusted(t *testing.T) {
	clk := clock.New(t0)
	h := rateLimit(memory.NewRateLimiter(0.001, 1, clk.Now), true)(okHandler())
	do := func(xff string) int {
		r := httptest.NewRequest(http.MethodGet, "/", nil)
		r.RemoteAddr = "10.0.0.1:1"
		r.Header.Set("X-Forwarded-For", xff)
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		return w.Code
	}
	if c := do("a, 5.6.7.8"); c != http.StatusNoContent {
		t.Fatalf("first = %d", c)
	}
	// Different forged left value, same real client: still limited.
	if c := do("b, 5.6.7.8"); c != http.StatusTooManyRequests {
		t.Fatalf("forged left entry escaped limit: %d", c)
	}
	// Different rightmost: separate bucket.
	if c := do("a, 5.6.7.9"); c != http.StatusNoContent {
		t.Fatalf("other client = %d", c)
	}
}

func TestRateLimiter_IgnoresXFFWhenNotTrusted(t *testing.T) {
	clk := clock.New(t0)
	h := rateLimit(memory.NewRateLimiter(0.001, 1, clk.Now), false)(okHandler())
	do := func(xff string) int {
		r := httptest.NewRequest(http.MethodGet, "/", nil)
		r.RemoteAddr = "10.0.0.1:1"
		r.Header.Set("X-Forwarded-For", xff)
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		return w.Code
	}
	if c := do("1.1.1.1"); c != http.StatusNoContent {
		t.Fatalf("first = %d", c)
	}
	if c := do("2.2.2.2"); c != http.StatusTooManyRequests {
		t.Fatalf("spoofed header gave a fresh bucket: %d", c)
	}
}

type limiterFunc func(ctx context.Context, key string) (bool, error)

func (f limiterFunc) Allow(ctx context.Context, key string) (bool, error) { return f(ctx, key) }

// A limiter kept outside the process can stop answering; the site then goes
// on without one.
func TestRateLimiter_LetsRequestsThroughWhenItCannotAnswer(t *testing.T) {
	h := rateLimit(limiterFunc(func(context.Context, string) (bool, error) {
		return false, errors.New("connection refused")
	}), false)(okHandler())
	w := httptest.NewRecorder()
	h.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/", nil))
	if w.Code != http.StatusNoContent {
		t.Fatalf("status = %d, want %d", w.Code, http.StatusNoContent)
	}
}

// Two API instances: with a limiter each, a client gets the limit twice;
// with one they share, once.
func TestRateLimiter_AcrossInstances(t *testing.T) {
	clk := clock.New(t0)
	own := func() limiter { return memory.NewRateLimiter(0.001, 1, clk.Now) }
	shared := own()
	tests := []struct {
		name   string
		a, b   limiter
		passed int
	}{
		{"one each", own(), own(), 2},
		{"shared", shared, shared, 1},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			passed := 0
			for _, l := range []limiter{tt.a, tt.b, tt.a, tt.b} {
				w := httptest.NewRecorder()
				rateLimit(l, false)(okHandler()).ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/", nil))
				if w.Code == http.StatusNoContent {
					passed++
				}
			}
			if passed != tt.passed {
				t.Fatalf("passed = %d, want %d", passed, tt.passed)
			}
		})
	}
}
