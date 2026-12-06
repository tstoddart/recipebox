package api

import (
	"crypto/subtle"
	"math"
	"net"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"
)

// bearerAuthMiddleware enforces optional bearer-token authentication when API_TOKEN is set.
// When API_TOKEN is empty (the default), all requests pass through untouched.
func (s *Server) bearerAuthMiddleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		expected := s.cfg.APIToken
		if expected == "" {
			next.ServeHTTP(w, r)
			return
		}

		// Health checks and non-API static assets remain accessible so the PWA shell can load.
		if !strings.HasPrefix(r.URL.Path, "/api/") || r.URL.Path == "/api/health" || r.Method == http.MethodOptions {
			next.ServeHTTP(w, r)
			return
		}

		var provided string
		if auth := r.Header.Get("Authorization"); strings.HasPrefix(auth, "Bearer ") {
			provided = strings.TrimSpace(strings.TrimPrefix(auth, "Bearer "))
		} else if r.URL.Path == "/api/events" {
			// Native browser EventSource cannot send custom Authorization headers.
			provided = strings.TrimSpace(r.URL.Query().Get("token"))
		}

		if subtle.ConstantTimeCompare([]byte(provided), []byte(expected)) != 1 {
			w.Header().Set("WWW-Authenticate", `Bearer realm="The Recipe Box"`)
			writeError(w, http.StatusUnauthorized, "unauthorized: valid bearer token required")
			return
		}

		next.ServeHTTP(w, r)
	})
}

type tokenBucket struct {
	tokens   float64
	lastTime time.Time
}

// ipRateLimiter is a lightweight, zero-dependency per-IP token bucket limiter.
type ipRateLimiter struct {
	mu          sync.Mutex
	buckets     map[string]*tokenBucket
	ratePerSec  float64
	burst       float64
	lastCleanup time.Time
}

func newIPRateLimiter(rpm int) *ipRateLimiter {
	if rpm <= 0 {
		return nil
	}
	burst := float64(rpm) / 4.0
	if burst < 5 {
		burst = 5
	}
	return &ipRateLimiter{
		buckets:     make(map[string]*tokenBucket),
		ratePerSec:  float64(rpm) / 60.0,
		burst:       burst,
		lastCleanup: time.Now(),
	}
}

func (rl *ipRateLimiter) allow(ip string, now time.Time) (bool, time.Duration) {
	rl.mu.Lock()
	defer rl.mu.Unlock()

	// Periodically prune stale IP entries so memory stays bounded.
	if now.Sub(rl.lastCleanup) > 5*time.Minute {
		cutoff := now.Add(-15 * time.Minute)
		for k, b := range rl.buckets {
			if b.lastTime.Before(cutoff) {
				delete(rl.buckets, k)
			}
		}
		rl.lastCleanup = now
	}

	b, ok := rl.buckets[ip]
	if !ok {
		rl.buckets[ip] = &tokenBucket{
			tokens:   rl.burst - 1,
			lastTime: now,
		}
		return true, 0
	}

	elapsed := now.Sub(b.lastTime).Seconds()
	if elapsed > 0 {
		b.tokens = math.Min(rl.burst, b.tokens+elapsed*rl.ratePerSec)
		b.lastTime = now
	}

	if b.tokens >= 1.0 {
		b.tokens -= 1.0
		return true, 0
	}

	waitSecs := (1.0 - b.tokens) / rl.ratePerSec
	return false, time.Duration(math.Ceil(waitSecs)) * time.Second
}

func clientIP(r *http.Request) string {
	host, _, err := net.SplitHostPort(strings.TrimSpace(r.RemoteAddr))
	if err == nil && host != "" {
		return host
	}
	if r.RemoteAddr != "" {
		return r.RemoteAddr
	}
	return "unknown"
}

func (s *Server) chatRateLimitMiddleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if s.chatLimiter == nil {
			next.ServeHTTP(w, r)
			return
		}
		allowed, retryAfter := s.chatLimiter.allow(clientIP(r), time.Now())
		if !allowed {
			secs := int(retryAfter.Seconds())
			if secs < 1 {
				secs = 1
			}
			w.Header().Set("Retry-After", strconv.Itoa(secs))
			writeError(w, http.StatusTooManyRequests, "rate limit exceeded on chat endpoint; please wait a moment")
			return
		}
		next.ServeHTTP(w, r)
	})
}
