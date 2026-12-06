package main

import (
	"net"
	"net/http"
	"os"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/rs/cors"
)

// newCORS creates a configured CORS handler for the given allowed origin.
func newCORS(allowedOrigin string) *cors.Cors {
	return cors.New(cors.Options{
		AllowedOrigins:       []string{allowedOrigin},
		AllowedMethods:       []string{"GET", "POST", "OPTIONS", "PUT", "DELETE"},
		AllowedHeaders:       []string{"Accept", "Content-Type", "Content-Length", "Accept-Encoding", "X-CSRF-Token", "Authorization", "Connect-Protocol-Version"},
		AllowCredentials:     true,
		OptionsSuccessStatus: http.StatusOK,
	})
}

// securityHeaders adds standard security response headers to every response.
func securityHeaders(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		h := w.Header()
		h.Set("X-Content-Type-Options", "nosniff")
		h.Set("X-Frame-Options", "DENY")
		h.Set("X-XSS-Protection", "0") // Disabled in favour of CSP
		h.Set("Referrer-Policy", "strict-origin-when-cross-origin")
		h.Set("Permissions-Policy", "camera=(), microphone=()")
		next.ServeHTTP(w, r)
	})
}

const (
	// idleTimeout is how long a client address may go unseen before the
	// limiter forgets it.
	idleTimeout = 10 * time.Minute
	// sweepInterval is the minimum time between two sweeps of the table.
	sweepInterval = time.Minute
)

// ipLimiter holds per-IP token buckets.
type ipLimiter struct {
	mu        sync.Mutex
	limiters  map[string]*tokenBucket
	rps       float64
	burst     int
	now       func() time.Time
	lastSweep time.Time
}

type tokenBucket struct {
	tokens   float64
	maxBurst float64
	rps      float64
	lastTime time.Time
	lastSeen time.Time
}

func (b *tokenBucket) allow(now time.Time) bool {
	elapsed := now.Sub(b.lastTime).Seconds()
	b.lastTime = now
	b.tokens += elapsed * b.rps
	if b.tokens > b.maxBurst {
		b.tokens = b.maxBurst
	}
	if b.tokens < 1 {
		return false
	}
	b.tokens--
	return true
}

func newIPLimiter(rps float64, burst int, now func() time.Time) *ipLimiter {
	return &ipLimiter{
		limiters:  make(map[string]*tokenBucket),
		rps:       rps,
		burst:     burst,
		now:       now,
		lastSweep: now(),
	}
}

// size returns how many client addresses the table holds.
func (l *ipLimiter) size() int {
	l.mu.Lock()
	defer l.mu.Unlock()
	return len(l.limiters)
}

// sweep removes addresses unseen for more than idleTimeout. The caller holds mu.
func (l *ipLimiter) sweep(now time.Time) {
	l.lastSweep = now
	for ip, b := range l.limiters {
		if now.Sub(b.lastSeen) > idleTimeout {
			delete(l.limiters, ip)
		}
	}
}

func (l *ipLimiter) getLimiter(ip string) *tokenBucket {
	l.mu.Lock()
	defer l.mu.Unlock()
	now := l.now()
	if now.Sub(l.lastSweep) >= sweepInterval {
		l.sweep(now)
	}
	if b, ok := l.limiters[ip]; ok {
		b.lastSeen = now
		return b
	}
	b := &tokenBucket{
		tokens:   float64(l.burst),
		maxBurst: float64(l.burst),
		rps:      l.rps,
		lastTime: now,
		lastSeen: now,
	}
	l.limiters[ip] = b
	return b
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

// rateLimiter returns a middleware that rate-limits by client IP.
func rateLimiter(rps float64, burst int, trustProxy bool) func(http.Handler) http.Handler {
	return newRateLimiter(rps, burst, trustProxy, time.Now)
}

func newRateLimiter(rps float64, burst int, trustProxy bool, now func() time.Time) func(http.Handler) http.Handler {
	limiter := newIPLimiter(rps, burst, now)
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			b := limiter.getLimiter(clientIP(r, trustProxy))
			limiter.mu.Lock()
			ok := b.allow(now())
			limiter.mu.Unlock()
			if !ok {
				http.Error(w, `{"error":"too many requests"}`, http.StatusTooManyRequests)
				return
			}
			next.ServeHTTP(w, r)
		})
	}
}

// newRateLimiterFromEnv reads RATE_LIMIT_RPS and RATE_LIMIT_BURST env vars.
func newRateLimiterFromEnv(trustProxy bool) func(http.Handler) http.Handler {
	rps := 100.0
	burst := 200
	if v := os.Getenv("RATE_LIMIT_RPS"); v != "" {
		if f, err := strconv.ParseFloat(v, 64); err == nil && f > 0 {
			rps = f
		}
	}
	if v := os.Getenv("RATE_LIMIT_BURST"); v != "" {
		if n, err := strconv.Atoi(v); err == nil && n > 0 {
			burst = n
		}
	}
	return rateLimiter(rps, burst, trustProxy)
}
