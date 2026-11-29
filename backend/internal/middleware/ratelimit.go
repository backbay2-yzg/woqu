package middleware

import (
	"encoding/json"
	"math"
	"net"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"

	"woqu/backend/internal/config"
)

// ClientIP returns the client IP address, honoring X-Forwarded-For / X-Real-IP ONLY when
// r.RemoteAddr matches cfg.TrustedProxies.
func ClientIP(r *http.Request, cfg *config.Config) string {
	peer := extractHost(r.RemoteAddr)
	if cfg != nil && cfg.IsTrustedProxy(r.RemoteAddr) {
		if xff := strings.TrimSpace(r.Header.Get("X-Forwarded-For")); xff != "" {
			parts := strings.Split(xff, ",")
			// Walk from right to left to find the first untrusted hop
			for i := len(parts) - 1; i >= 0; i-- {
				cand := strings.TrimSpace(parts[i])
				if cand == "" {
					continue
				}
				if !cfg.IsTrustedProxy(cand) {
					return cand
				}
			}
			if first := strings.TrimSpace(parts[0]); first != "" {
				return first
			}
		}
		if xri := strings.TrimSpace(r.Header.Get("X-Real-IP")); xri != "" {
			return xri
		}
	}
	return peer
}

// IsHTTPS reports whether the request arrived over TLS or via a trusted HTTPS reverse proxy.
func IsHTTPS(r *http.Request, cfg *config.Config) bool {
	if r.TLS != nil {
		return true
	}
	if cfg != nil && cfg.IsTrustedProxy(r.RemoteAddr) {
		xfp := strings.ToLower(strings.TrimSpace(r.Header.Get("X-Forwarded-Proto")))
		first := strings.TrimSpace(strings.Split(xfp, ",")[0])
		return first == "https"
	}
	return false
}

func extractHost(addr string) string {
	trimmed := strings.TrimSpace(addr)
	if h, _, err := net.SplitHostPort(trimmed); err == nil {
		return strings.Trim(h, "[]")
	}
	return strings.Trim(trimmed, "[]")
}

type ipWindow struct {
	timestamps []time.Time
	lastSeen   time.Time
}

// RateLimiter enforces an IP-based sliding-window request limit with periodic stale entry cleanup.
type RateLimiter struct {
	mu          sync.Mutex
	limit       int
	window      time.Duration
	cfg         *config.Config
	entries     map[string]*ipWindow
	lastCleanup time.Time
	nowFunc     func() time.Time
}

// NewRateLimiter creates a sliding-window IP rate limiter allowing at most limit requests per window.
func NewRateLimiter(limit int, window time.Duration, cfg *config.Config) *RateLimiter {
	if limit <= 0 {
		limit = 10
	}
	if window <= 0 {
		window = time.Minute
	}
	now := time.Now()
	return &RateLimiter{
		limit:       limit,
		window:      window,
		cfg:         cfg,
		entries:     make(map[string]*ipWindow),
		lastCleanup: now,
		nowFunc:     time.Now,
	}
}

// Allow records a hit for key and returns (allowed, retryAfterSeconds).
func (rl *RateLimiter) Allow(key string) (bool, int) {
	rl.mu.Lock()
	defer rl.mu.Unlock()

	now := rl.nowFunc()
	cutoff := now.Add(-rl.window)

	// Periodically evict stale IP entries to prevent unbounded memory growth
	if now.Sub(rl.lastCleanup) >= rl.window || len(rl.entries) > 4096 {
		for k, v := range rl.entries {
			if v.lastSeen.Before(cutoff) {
				delete(rl.entries, k)
			}
		}
		rl.lastCleanup = now
	}

	entry, ok := rl.entries[key]
	if !ok {
		entry = &ipWindow{}
		rl.entries[key] = entry
	}
	entry.lastSeen = now

	// Prune expired timestamps for this IP
	validIdx := 0
	for validIdx < len(entry.timestamps) && !entry.timestamps[validIdx].After(cutoff) {
		validIdx++
	}
	if validIdx > 0 {
		entry.timestamps = append([]time.Time(nil), entry.timestamps[validIdx:]...)
	}

	if len(entry.timestamps) >= rl.limit {
		oldest := entry.timestamps[0]
		retryDur := oldest.Add(rl.window).Sub(now)
		retrySec := int(math.Ceil(retryDur.Seconds()))
		if retrySec < 1 {
			retrySec = 1
		}
		return false, retrySec
	}

	entry.timestamps = append(entry.timestamps, now)
	return true, 0
}

// Middleware wraps an HTTP handler with 429 rate-limit enforcement and Retry-After headers.
func (rl *RateLimiter) Middleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		ip := ClientIP(r, rl.cfg)
		allowed, retryAfter := rl.Allow(ip)
		if !allowed {
			w.Header().Set("Retry-After", strconv.Itoa(retryAfter))
			w.Header().Set("Content-Type", "application/json; charset=utf-8")
			w.WriteHeader(http.StatusTooManyRequests)
			_ = json.NewEncoder(w).Encode(map[string]string{
				"error": "请求过于频繁，请稍后再试",
			})
			return
		}
		next.ServeHTTP(w, r)
	})
}
