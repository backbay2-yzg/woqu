package services

import (
	"database/sql"
	"errors"
	"log/slog"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"woqu/backend/internal/config"
	"woqu/backend/internal/crypto"
	"woqu/backend/internal/db"
	"woqu/backend/internal/models"
)

const (
	settingPasswordHash  = "password_hash"
	settingLocalNoAuth   = "local_no_auth"
	settingWorkspaceName = "workspace_name"
	settingWorkspaceIcon = "workspace_icon"
	settingTheme         = "theme"
	settingTokenVersion  = "auth_token_version"
)

type AuthService struct {
	store *db.Store
	cfg   *config.Config
}

func NewAuthService(store *db.Store, cfg *config.Config) *AuthService {
	svc := &AuthService{store: store, cfg: cfg}
	svc.ensureEnvPasswordBootstrap()
	return svc
}

func validatePassword(raw string) (string, error) {
	trimmed := strings.TrimSpace(raw)
	if utf8.RuneCountInString(trimmed) < 8 {
		return "", errors.New("密码长度至少为 8 位")
	}
	if len(trimmed) > crypto.MaxPasswordBytes {
		return "", crypto.ErrPasswordTooLong
	}
	return trimmed, nil
}

func (s *AuthService) ensureEnvPasswordBootstrap() {
	if strings.TrimSpace(s.cfg.InitialPassword) == "" {
		return
	}
	if s.IsInitialized() {
		return
	}
	if _, err := s.Setup(s.cfg.InitialPassword, "我趣知识库", "📘", false); err != nil {
		slog.Warn("initial password bootstrap failed", "error", err)
	}
}

func (s *AuthService) getSetting(key string) string {
	var val string
	err := s.store.DB().QueryRow(`SELECT value FROM app_settings WHERE key = ?`, key).Scan(&val)
	if err != nil {
		return ""
	}
	return val
}

func (s *AuthService) setSetting(key, value string) error {
	now := time.Now().UTC().Format(time.RFC3339)
	_, err := s.store.DB().Exec(`
		INSERT INTO app_settings (key, value, updated_at) VALUES (?, ?, ?)
		ON CONFLICT(key) DO UPDATE SET value = excluded.value, updated_at = excluded.updated_at`,
		key, value, now)
	return err
}

func setSettingTx(tx *sql.Tx, key, value, now string) error {
	_, err := tx.Exec(`
		INSERT INTO app_settings (key, value, updated_at) VALUES (?, ?, ?)
		ON CONFLICT(key) DO UPDATE SET value = excluded.value, updated_at = excluded.updated_at`,
		key, value, now)
	return err
}

func (s *AuthService) getTokenVersion() int64 {
	raw := strings.TrimSpace(s.getSetting(settingTokenVersion))
	if raw == "" {
		return 0
	}
	ver, err := strconv.ParseInt(raw, 10, 64)
	if err != nil || ver < 0 {
		return 0
	}
	return ver
}

func getTokenVersionTx(tx *sql.Tx) int64 {
	var raw string
	if err := tx.QueryRow(`SELECT value FROM app_settings WHERE key = ?`, settingTokenVersion).Scan(&raw); err != nil {
		return 0
	}
	ver, err := strconv.ParseInt(strings.TrimSpace(raw), 10, 64)
	if err != nil || ver < 0 {
		return 0
	}
	return ver
}

func (s *AuthService) IsInitialized() bool {
	return s.getSetting(settingPasswordHash) != "" || s.IsLocalNoAuth()
}

func (s *AuthService) IsLocalNoAuth() bool {
	return s.getSetting(settingLocalNoAuth) == "true"
}

func (s *AuthService) Status(authenticated bool) models.AuthStatus {
	name := s.getSetting(settingWorkspaceName)
	if name == "" {
		name = "我趣文档"
	}
	icon := s.getSetting(settingWorkspaceIcon)
	if icon == "" {
		icon = "✨"
	}
	localNoAuth := s.IsLocalNoAuth()
	return models.AuthStatus{
		Initialized:   s.IsInitialized(),
		Authenticated: authenticated || localNoAuth,
		LocalNoAuth:   localNoAuth,
		WorkspaceName: name,
		WorkspaceIcon: icon,
	}
}

// Setup completes first-time workspace setup atomically and returns a signed JWT token.
func (s *AuthService) Setup(password, workspaceName, workspaceIcon string, localNoAuth bool) (string, error) {
	var cleanPassword string
	if !localNoAuth || strings.TrimSpace(password) != "" {
		var err error
		cleanPassword, err = validatePassword(password)
		if err != nil {
			return "", err
		}
	}
	if strings.TrimSpace(workspaceName) == "" {
		workspaceName = "我趣文档"
	} else {
		workspaceName = strings.TrimSpace(workspaceName)
	}
	if strings.TrimSpace(workspaceIcon) == "" {
		workspaceIcon = "✨"
	} else {
		workspaceIcon = strings.TrimSpace(workspaceIcon)
	}

	var hash string
	if cleanPassword != "" {
		var err error
		hash, err = crypto.HashPassword(cleanPassword)
		if err != nil {
			return "", err
		}
	}

	tx, err := s.store.DB().Begin()
	if err != nil {
		return "", err
	}
	defer tx.Rollback()

	var existingHash, existingNoAuth string
	_ = tx.QueryRow(`SELECT value FROM app_settings WHERE key = ?`, settingPasswordHash).Scan(&existingHash)
	_ = tx.QueryRow(`SELECT value FROM app_settings WHERE key = ?`, settingLocalNoAuth).Scan(&existingNoAuth)
	if existingHash != "" || existingNoAuth == "true" {
		return "", errors.New("workspace is already initialized")
	}

	now := time.Now().UTC().Format(time.RFC3339)
	if hash != "" {
		if err := setSettingTx(tx, settingPasswordHash, hash, now); err != nil {
			return "", err
		}
	}
	noAuthVal := "false"
	if localNoAuth {
		noAuthVal = "true"
	}
	if err := setSettingTx(tx, settingLocalNoAuth, noAuthVal, now); err != nil {
		return "", err
	}
	if err := setSettingTx(tx, settingWorkspaceName, workspaceName, now); err != nil {
		return "", err
	}
	if err := setSettingTx(tx, settingWorkspaceIcon, workspaceIcon, now); err != nil {
		return "", err
	}
	const initialVer int64 = 1
	if err := setSettingTx(tx, settingTokenVersion, strconv.FormatInt(initialVer, 10), now); err != nil {
		return "", err
	}
	if err := tx.Commit(); err != nil {
		return "", err
	}

	return crypto.GenerateSessionJWT(s.cfg.JWTSecret, "owner", initialVer, 30*24*time.Hour)
}

func (s *AuthService) Login(password string) (string, error) {
	if !s.IsInitialized() {
		return "", errors.New("workspace not initialized")
	}
	if s.IsLocalNoAuth() {
		return s.IssueSessionToken()
	}
	hash := s.getSetting(settingPasswordHash)
	trimmed := strings.TrimSpace(password)
	matched := crypto.CheckPassword(trimmed, hash)
	if !matched && trimmed != password {
		matched = crypto.CheckPassword(password, hash)
	}
	if !matched {
		return "", errors.New("密码错误")
	}
	return s.IssueSessionToken()
}

// IssueSessionToken mints a fresh session JWT bound to the current auth_token_version.
func (s *AuthService) IssueSessionToken() (string, error) {
	return crypto.GenerateSessionJWT(s.cfg.JWTSecret, "owner", s.getTokenVersion(), 30*24*time.Hour)
}

// ValidateToken verifies a session JWT signature, expiration, subject, and current token version.
func (s *AuthService) ValidateToken(token string) bool {
	if s.IsLocalNoAuth() {
		return true
	}
	sub, ver, err := crypto.VerifySessionJWT(s.cfg.JWTSecret, token)
	if err != nil || sub != "owner" {
		return false
	}
	return ver == s.getTokenVersion()
}

// VerifySessionToken is an alias for ValidateToken retained for backwards compatibility.
func (s *AuthService) VerifySessionToken(token string) bool {
	return s.ValidateToken(token)
}

// Logout revokes all previously issued session tokens by incrementing auth_token_version.
func (s *AuthService) Logout() error {
	return s.RevokeAllSessions()
}

// RevokeAllSessions increments auth_token_version atomically, invalidating all previously minted JWTs.
func (s *AuthService) RevokeAllSessions() error {
	tx, err := s.store.DB().Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()

	nextVer := getTokenVersionTx(tx) + 1
	now := time.Now().UTC().Format(time.RFC3339)
	if err := setSettingTx(tx, settingTokenVersion, strconv.FormatInt(nextVer, 10), now); err != nil {
		return err
	}
	return tx.Commit()
}

func (s *AuthService) ChangePassword(currentPassword, newPassword string) error {
	cleanNew, err := validatePassword(newPassword)
	if err != nil {
		return err
	}
	hash := s.getSetting(settingPasswordHash)
	if hash != "" {
		trimmedCur := strings.TrimSpace(currentPassword)
		matched := crypto.CheckPassword(trimmedCur, hash)
		if !matched && trimmedCur != currentPassword {
			matched = crypto.CheckPassword(currentPassword, hash)
		}
		if !matched {
			return errors.New("当前密码不正确")
		}
	}
	newHash, err := crypto.HashPassword(cleanNew)
	if err != nil {
		return err
	}

	tx, err := s.store.DB().Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()

	now := time.Now().UTC().Format(time.RFC3339)
	if err := setSettingTx(tx, settingPasswordHash, newHash, now); err != nil {
		return err
	}
	nextVer := getTokenVersionTx(tx) + 1
	if err := setSettingTx(tx, settingTokenVersion, strconv.FormatInt(nextVer, 10), now); err != nil {
		return err
	}
	return tx.Commit()
}

func (s *AuthService) UpdateWorkspaceSettings(workspaceName, workspaceIcon *string, localNoAuth *bool, passwordForDisable string) error {
	if workspaceName != nil && strings.TrimSpace(*workspaceName) != "" {
		if err := s.setSetting(settingWorkspaceName, strings.TrimSpace(*workspaceName)); err != nil {
			return err
		}
	}
	if workspaceIcon != nil && strings.TrimSpace(*workspaceIcon) != "" {
		if err := s.setSetting(settingWorkspaceIcon, strings.TrimSpace(*workspaceIcon)); err != nil {
			return err
		}
	}
	if localNoAuth != nil {
		if !*localNoAuth && s.getSetting(settingPasswordHash) == "" {
			cleanPw, err := validatePassword(passwordForDisable)
			if err != nil {
				return errors.New("关闭免登录模式前需先设置至少 8 位且不超过 72 字节的登录密码")
			}
			hash, err := crypto.HashPassword(cleanPw)
			if err != nil {
				return err
			}
			if err := s.setSetting(settingPasswordHash, hash); err != nil {
				return err
			}
		}
		val := "false"
		if *localNoAuth {
			val = "true"
		}
		if err := s.setSetting(settingLocalNoAuth, val); err != nil {
			return err
		}
	}
	return nil
}

func (s *AuthService) GetAppSettings() map[string]string {
	rows, err := s.store.DB().Query(`SELECT key, value FROM app_settings`)
	if err != nil {
		return map[string]string{}
	}
	defer rows.Close()
	res := make(map[string]string)
	for rows.Next() {
		var k, v string
		if err := rows.Scan(&k, &v); err == nil {
			if k == settingPasswordHash || k == settingTokenVersion {
				continue
			}
			res[k] = v
		}
	}
	return res
}

func (s *AuthService) SetSetting(key, value string) error {
	cleanKey := strings.TrimSpace(key)
	switch cleanKey {
	case "", settingPasswordHash, settingLocalNoAuth, settingTokenVersion, "ai_routing", "ai_routing_json":
		return errors.New("protected setting key cannot be modified directly")
	}
	return s.setSetting(cleanKey, value)
}
