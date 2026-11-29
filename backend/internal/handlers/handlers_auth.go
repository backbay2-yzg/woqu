package handlers

import (
	"context"
	"log/slog"
	"net/http"
	"time"

	"woqu/backend/internal/version"
)

// Health
func (s *Server) handleHealth(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := context.WithTimeout(r.Context(), 2*time.Second)
	defer cancel()
	if err := s.Store.Ping(ctx); err != nil {
		slog.Error("health check database ping failed", "error", err)
		writeJSON(w, http.StatusServiceUnavailable, map[string]string{
			"status": "unhealthy",
			"error":  "database unavailable",
		})
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{
		"status":     "ok",
		"version":    version.Version,
		"commit":     version.Commit,
		"build_time": version.BuildTime,
	})
}

// Auth & Settings Handlers
func (s *Server) handleAuthStatus(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, s.Auth.Status(s.isRequestAuthenticated(r)))
}

func (s *Server) handleAuthSetup(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Password      string `json:"password"`
		WorkspaceName string `json:"workspace_name"`
		WorkspaceIcon string `json:"workspace_icon"`
		LocalNoAuth   bool   `json:"local_no_auth"`
	}
	if !decodeJSONLimit(w, r, &body, maxAuthJSONBytes, "请求格式错误") {
		return
	}
	tok, err := s.Auth.Setup(body.Password, body.WorkspaceName, body.WorkspaceIcon, body.LocalNoAuth)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	s.Pages.SeedWelcomeWorkspace(s.DBs)
	setAuthCookie(w, r, s.Cfg, tok)
	writeJSON(w, http.StatusOK, s.Auth.Status(true))
}

func (s *Server) handleAuthLogin(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Password string `json:"password"`
	}
	if !decodeJSONLimit(w, r, &body, maxAuthJSONBytes, "请求格式错误") {
		return
	}
	tok, err := s.Auth.Login(body.Password)
	if err != nil {
		writeError(w, http.StatusUnauthorized, err.Error())
		return
	}
	setAuthCookie(w, r, s.Cfg, tok)
	writeJSON(w, http.StatusOK, s.Auth.Status(true))
}

func (s *Server) handleAuthLogout(w http.ResponseWriter, r *http.Request) {
	if s.isRequestAuthenticated(r) {
		if err := s.Auth.Logout(); err != nil {
			slog.Warn("failed to increment token version on logout", "error", err)
		}
	}
	clearAuthCookie(w, r, s.Cfg)
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

func (s *Server) handleChangePassword(w http.ResponseWriter, r *http.Request) {
	var body struct {
		CurrentPassword string `json:"current_password"`
		NewPassword     string `json:"new_password"`
	}
	if !decodeJSONLimit(w, r, &body, maxAuthJSONBytes, "请求格式错误") {
		return
	}
	if err := s.Auth.ChangePassword(body.CurrentPassword, body.NewPassword); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	if freshTok, err := s.Auth.IssueSessionToken(); err == nil {
		setAuthCookie(w, r, s.Cfg, freshTok)
	}
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

func (s *Server) handleGetSettings(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, map[string]any{
		"status":   s.Auth.Status(true),
		"settings": s.Auth.GetAppSettings(),
	})
}

func (s *Server) handleUpdateSettings(w http.ResponseWriter, r *http.Request) {
	var body struct {
		WorkspaceName      *string           `json:"workspace_name"`
		WorkspaceIcon      *string           `json:"workspace_icon"`
		LocalNoAuth        *bool             `json:"local_no_auth"`
		PasswordForDisable string            `json:"password_for_disable"`
		Settings           map[string]string `json:"settings"`
	}
	if !decodeJSON(w, r, &body) {
		return
	}
	if err := s.Auth.UpdateWorkspaceSettings(body.WorkspaceName, body.WorkspaceIcon, body.LocalNoAuth, body.PasswordForDisable); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	for k, v := range body.Settings {
		if err := s.Auth.SetSetting(k, v); err != nil {
			writeError(w, http.StatusBadRequest, err.Error())
			return
		}
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"status":   s.Auth.Status(true),
		"settings": s.Auth.GetAppSettings(),
	})
}
