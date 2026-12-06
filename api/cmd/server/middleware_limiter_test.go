package main

import (
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/hatsubosi/buygo/api/internal/testutil/clock"
)

var t0 = time.Date(2026, 1, 1, 12, 0, 0, 0, time.UTC)

func okHandler() http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(http.StatusNoContent) })
}

func TestIPLimiter_EvictsSourcesIdleMoreThan10Minutes(t *testing.T) {
	clk := clock.New(t0)
	l := newIPLimiter(1, 1, clk.Now)
	l.getLimiter("1.1.1.1")
	if l.size() != 1 {
		t.Fatalf("size = %d, want 1", l.size())
	}

	clk.Advance(idleTimeout + time.Nanosecond)
	l.getLimiter("2.2.2.2") // access triggers the sweep
	if l.size() != 1 {
		t.Fatalf("size after >10min idle = %d, want 1 (1.1.1.1 evicted)", l.size())
	}
	if _, ok := l.limiters["1.1.1.1"]; ok {
		t.Fatal("1.1.1.1 still in table after >10 minutes idle")
	}
}

func TestIPLimiter_KeepsSourceIdleExactly10Minutes(t *testing.T) {
	clk := clock.New(t0)
	l := newIPLimiter(1, 1, clk.Now)
	l.getLimiter("1.1.1.1")

	clk.Advance(idleTimeout)
	l.getLimiter("2.2.2.2")
	if _, ok := l.limiters["1.1.1.1"]; !ok {
		t.Fatal("1.1.1.1 evicted at exactly 10 minutes idle; must be kept")
	}
	if l.size() != 2 {
		t.Fatalf("size = %d, want 2", l.size())
	}

	// Seeing it again resets its idle time.
	l.getLimiter("1.1.1.1")
	clk.Advance(sweepInterval)
	l.getLimiter("2.2.2.2")
	if _, ok := l.limiters["1.1.1.1"]; !ok {
		t.Fatal("recently seen 1.1.1.1 was evicted")
	}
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
	h := newRateLimiter(0.001, 1, true, clk.Now)(okHandler())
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
	h := newRateLimiter(0.001, 1, false, clk.Now)(okHandler())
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
