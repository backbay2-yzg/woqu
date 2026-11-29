package middleware

import (
	"encoding/json"
	"net/http"
	"strings"

	"woqu/backend/internal/config"
	"woqu/backend/internal/services"
)

const AuthCookieName = "woqu_token"

// ExtractBearerToken extracts a Bearer token from the Authorization header case-insensitively.
func ExtractBearerToken(r *http.Request) string {
	authHeader := strings.TrimSpace(r.Header.Get("Authorization"))
	if len(authHeader) >= 7 && strings.EqualFold(authHeader[:7], "Bearer ") {
		return strings.TrimSpace(authHeader[7:])
	}
	return ""
}

// AuthMiddleware protects API routes unless local_no_auth mode is active.
func AuthMiddleware(authSvc *services.AuthService) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if authSvc.IsLocalNoAuth() {
				next.ServeHTTP(w, r)
				return
			}

			authenticated := false
			if c, err := r.Cookie(AuthCookieName); err == nil && c.Value != "" {
				authenticated = authSvc.ValidateToken(c.Value)
			}
			if !authenticated {
				if bearer := ExtractBearerToken(r); bearer != "" {
					authenticated = authSvc.ValidateToken(bearer)
				}
			}

			if !authenticated {
				w.Header().Set("Content-Type", "application/json; charset=utf-8")
				w.WriteHeader(http.StatusUnauthorized)
				_ = json.NewEncoder(w).Encode(map[string]string{
					"error": "unauthorized",
				})
				return
			}

			next.ServeHTTP(w, r)
		})
	}
}

// CORSMiddleware allows configured WOQU_ALLOWED_ORIGINS and localhost origins in DevMode.
func CORSMiddleware(cfg *config.Config) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			origin := r.Header.Get("Origin")
			if origin != "" && cfg != nil && cfg.IsAllowedOrigin(origin) {
				w.Header().Add("Vary", "Origin")
				w.Header().Set("Access-Control-Allow-Origin", origin)
				w.Header().Set("Access-Control-Allow-Credentials", "true")
				w.Header().Set("Access-Control-Allow-Methods", "GET, POST, PUT, PATCH, DELETE, OPTIONS")
				w.Header().Set("Access-Control-Allow-Headers", "Content-Type, Authorization")
				if r.Method == http.MethodOptions {
					w.WriteHeader(http.StatusNoContent)
					return
				}
			} else if cfg != nil && cfg.DevMode && r.Method == http.MethodOptions {
				w.WriteHeader(http.StatusNoContent)
				return
			}
			next.ServeHTTP(w, r)
		})
	}
}
