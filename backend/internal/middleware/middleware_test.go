package middleware

import (
	"net/http"
	"net/http/httptest"
	"net/netip"
	"testing"
	"time"

	"woqu/backend/internal/config"
)

func TestRateLimiterEnforcesLimitAndRetryAfter(t *testing.T) {
	cfg := &config.Config{
		TrustedProxies: []netip.Prefix{netip.MustParsePrefix("10.0.0.0/8")},
	}
	rl := NewRateLimiter(3, time.Minute, cfg)
	now := time.Date(2026, 11, 29, 12, 0, 0, 0, time.UTC)
	rl.nowFunc = func() time.Time { return now }

	h := rl.Middleware(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
	}))

	// Direct untrusted peer: spoofed X-Forwarded-For must be ignored
	for i := 0; i < 3; i++ {
		req := httptest.NewRequest(http.MethodPost, "/api/v1/auth/login", nil)
		req.RemoteAddr = "203.0.113.10:12345"
		req.Header.Set("X-Forwarded-For", "198.51.100."+string(rune('1'+i)))
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		if rec.Code != http.StatusOK {
			t.Fatalf("expected 200 on attempt %d, got %d", i+1, rec.Code)
		}
	}
	// 4th attempt from same untrusted RemoteAddr must hit 429 despite spoofed XFF
	req := httptest.NewRequest(http.MethodPost, "/api/v1/auth/login", nil)
	req.RemoteAddr = "203.0.113.10:54321"
	req.Header.Set("X-Forwarded-For", "198.51.100.99")
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusTooManyRequests {
		t.Fatalf("expected 429 on 4th attempt, got %d", rec.Code)
	}
	if rec.Header().Get("Retry-After") == "" {
		t.Fatal("expected Retry-After header on 429 response")
	}

	// Trusted proxy honors X-Forwarded-For per client IP
	reqProxy := httptest.NewRequest(http.MethodPost, "/api/v1/auth/login", nil)
	reqProxy.RemoteAddr = "10.0.0.5:443"
	reqProxy.Header.Set("X-Forwarded-For", "198.51.100.55")
	recProxy := httptest.NewRecorder()
	h.ServeHTTP(recProxy, reqProxy)
	if recProxy.Code != http.StatusOK {
		t.Fatalf("expected different client IP behind trusted proxy to pass, got %d", recProxy.Code)
	}

	// Advance clock past window -> stale entries cleaned & requests allowed again
	now = now.Add(61 * time.Second)
	reqAfter := httptest.NewRequest(http.MethodPost, "/api/v1/auth/login", nil)
	reqAfter.RemoteAddr = "203.0.113.10:12345"
	recAfter := httptest.NewRecorder()
	h.ServeHTTP(recAfter, reqAfter)
	if recAfter.Code != http.StatusOK {
		t.Fatalf("expected 200 after window expires, got %d", recAfter.Code)
	}
}

func TestIsHTTPSRespectsTrustedProxiesOnly(t *testing.T) {
	cfg := &config.Config{
		TrustedProxies: []netip.Prefix{netip.MustParsePrefix("127.0.0.1/32")},
	}
	spoofed := httptest.NewRequest(http.MethodGet, "/", nil)
	spoofed.RemoteAddr = "203.0.113.7:9000"
	spoofed.Header.Set("X-Forwarded-Proto", "https")
	if IsHTTPS(spoofed, cfg) {
		t.Fatal("expected spoofed X-Forwarded-Proto from untrusted IP to be ignored")
	}

	trusted := httptest.NewRequest(http.MethodGet, "/", nil)
	trusted.RemoteAddr = "127.0.0.1:9000"
	trusted.Header.Set("X-Forwarded-Proto", "https")
	if !IsHTTPS(trusted, cfg) {
		t.Fatal("expected X-Forwarded-Proto=https from trusted proxy to be honored")
	}
}

func TestSecurityHeadersAndCORS(t *testing.T) {
	cfg := &config.Config{
		DevMode:        false,
		AllowedOrigins: []string{"https://docs.example.com"},
	}
	h := SecurityHeaders(CORSMiddleware(cfg)(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
	})))

	req := httptest.NewRequest(http.MethodOptions, "/api/v1/pages/tree", nil)
	req.Header.Set("Origin", "https://docs.example.com")
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusNoContent {
		t.Fatalf("expected 204 for allowed origin preflight, got %d", rec.Code)
	}
	if rec.Header().Get("Access-Control-Allow-Origin") != "https://docs.example.com" {
		t.Fatalf("expected allowed origin header, got %q", rec.Header().Get("Access-Control-Allow-Origin"))
	}
	if rec.Header().Get("X-Content-Type-Options") != "nosniff" || rec.Header().Get("X-Frame-Options") != "DENY" || rec.Header().Get("Referrer-Policy") != "strict-origin-when-cross-origin" {
		t.Fatalf("missing security headers: %v", rec.Header())
	}
}
