package main

import (
	"context"
	"log/slog"
	"net"
	"net/http"
	"os"
	"strconv"
	"strings"
)

// securityHeaders adds standard security response headers to every response.
func securityHeaders(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		h := w.Header()
		h.Set("X-Content-Type-Options", "nosniff")
		h.Set("X-Frame-Options", "DENY")
		h.Set("X-XSS-Protection", "0") // Disabled in favour of CSP
		h.Set("Referrer-Policy", "same-origin")
		h.Set("Permissions-Policy", "camera=(), microphone=()")
		next.ServeHTTP(w, r)
	})
}

// limiter decides whether one more request from key is allowed now. The one
// in use counts in this process (internal/adapter/memory); one that API
// instances share can take its place in main.
type limiter interface {
	Allow(ctx context.Context, key string) (bool, error)
}

// clientIP returns the address to rate-limit by. With trustProxy it is the
// rightmost X-Forwarded-For entry (the address the single reverse proxy saw;
// entries to its left are client-forgeable); without it, or when that entry
// is missing or empty, it is the connection address.
func clientIP(r *http.Request, trustProxy bool) string {
	if trustProxy {
		// The proxy appends to the last header line; earlier lines and the
		// left entries come from the client and can be forged.
		if lines := r.Header.Values("X-Forwarded-For"); len(lines) > 0 && lines[len(lines)-1] != "" {
			parts := strings.Split(lines[len(lines)-1], ",")
			if last := strings.TrimSpace(parts[len(parts)-1]); last != "" {
				return last
			}
		}
	}
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		return r.RemoteAddr
	}
	return host
}

// rateLimit returns a middleware that limits requests by client IP. When the
// limiter cannot answer, requests pass: the site matters more than its limit.
func rateLimit(l limiter, trustProxy bool) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			ok, err := l.Allow(r.Context(), clientIP(r, trustProxy))
			if err != nil {
				slog.Error("Rate limiter did not answer", "error", err)
				ok = true
			}
			if !ok {
				http.Error(w, `{"error":"too many requests"}`, http.StatusTooManyRequests)
				return
			}
			next.ServeHTTP(w, r)
		})
	}
}

// rateLimitFromEnv reads RATE_LIMIT_RPS and RATE_LIMIT_BURST.
func rateLimitFromEnv() (rps float64, burst int) {
	rps, burst = 100, 200
	if f, err := strconv.ParseFloat(os.Getenv("RATE_LIMIT_RPS"), 64); err == nil && f > 0 {
		rps = f
	}
	if n, err := strconv.Atoi(os.Getenv("RATE_LIMIT_BURST")); err == nil && n > 0 {
		burst = n
	}
	return rps, burst
}
