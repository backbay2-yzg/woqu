package handlers

import (
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"os"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"
	chimw "github.com/go-chi/chi/v5/middleware"

	"woqu/backend/internal/config"
	"woqu/backend/internal/crypto"
	"woqu/backend/internal/db"
	"woqu/backend/internal/middleware"
	"woqu/backend/internal/services"
	"woqu/backend/internal/static"
)

const (
	maxAuthJSONBytes    int64 = 1 << 20  // 1 MB for auth / share verify
	maxDefaultJSONBytes int64 = 16 << 20 // 16 MB for pages / AI requests
	shareCookiePrefix         = "woqu_share_"
)

type Server struct {
	Cfg      *config.Config
	Store    *db.Store
	Auth     *services.AuthService
	Pages    *services.PageService
	Versions *services.VersionService
	Links    *services.LinkService
	DBs      *services.DatabaseService
	Search   *services.SearchService
	AI       *services.AIService
	Agent    *services.AIAgentService
	Template *services.TemplateService
	Share    *services.ShareService
	Clipper  *services.ClipperService
	IO       *services.IOService
	Assets   *services.AssetService
}

func NewRouter(s *Server) http.Handler {
	r := chi.NewRouter()
	r.Use(chimw.RequestID)
	r.Use(chimw.Recoverer)
	r.Use(middleware.SecurityHeaders)
	r.Use(middleware.RequestLogger(s.Cfg))
	r.Use(middleware.CORSMiddleware(s.Cfg))

	authLimiter := middleware.NewRateLimiter(10, time.Minute, s.Cfg)
	shareVerifyLimiter := middleware.NewRateLimiter(15, time.Minute, s.Cfg)

	// Uploaded files (authorized via owner session OR active share cookie referencing asset)
	r.Get("/uploads/*", s.handleServeUpload)

	// Public APIs
	r.Route("/api/v1", func(api chi.Router) {
		api.Get("/health", s.handleHealth)

		api.Get("/auth/status", s.handleAuthStatus)
		api.With(authLimiter.Middleware).Post("/auth/setup", s.handleAuthSetup)
		api.With(authLimiter.Middleware).Post("/auth/login", s.handleAuthLogin)
		api.Post("/auth/logout", s.handleAuthLogout)

		api.Get("/public/share/{token}", s.handlePublicShareGet)
		api.With(shareVerifyLimiter.Middleware).Post("/public/share/{token}/verify", s.handlePublicShareVerify)

		// Protected APIs
		api.Group(func(priv chi.Router) {
			priv.Use(middleware.AuthMiddleware(s.Auth))

			// Auth & Settings
			priv.Post("/auth/password", s.handleChangePassword)
			priv.Get("/settings", s.handleGetSettings)
			priv.Patch("/settings", s.handleUpdateSettings)

			// Pages
			priv.Get("/pages/tree", s.handlePagesTree)
			priv.Get("/pages/all", s.handlePagesAll)
			priv.Get("/pages/trash", s.handlePagesTrash)
			priv.Post("/pages", s.handleCreatePage)
			priv.Get("/pages/{id}", s.handleGetPage)
			priv.Patch("/pages/{id}", s.handleUpdatePage)
			priv.Post("/pages/{id}/move", s.handleMovePage)
			priv.Post("/pages/{id}/duplicate", s.handleDuplicatePage)
			priv.Delete("/pages/{id}", s.handleDeletePage)
			priv.Post("/pages/{id}/restore", s.handleRestorePage)
			priv.Delete("/pages/{id}/permanent", s.handlePermanentDeletePage)

			// Versions & Links & Graph
			priv.Get("/pages/{id}/versions", s.handleListVersions)
			priv.Post("/pages/{id}/versions", s.handleCreateVersion)
			priv.Post("/pages/{id}/versions/{versionId}/restore", s.handleRestoreVersion)
			priv.Get("/pages/{id}/backlinks", s.handleGetBacklinks)
			priv.Get("/graph", s.handleGetGraph)

			// Export single page
			priv.Get("/pages/{id}/export/markdown", s.handleExportMarkdown)
			priv.Get("/pages/{id}/export/html", s.handleExportHTML)

			// Page share management
			priv.Get("/pages/{id}/share", s.handleGetPageShare)
			priv.Put("/pages/{id}/share", s.handlePutPageShare)
			priv.Delete("/pages/{id}/share", s.handleDeletePageShare)

			// Databases
			priv.Get("/databases", s.handleListDatabases)
			priv.Post("/databases", s.handleCreateDatabase)
			priv.Get("/databases/by-page/{pageId}", s.handleGetDatabaseByPage)
			priv.Get("/databases/{id}", s.handleGetDatabaseFull)
			priv.Patch("/databases/{id}", s.handleUpdateDatabase)
			priv.Put("/databases/{id}/schema", s.handleUpdateDatabaseSchema)
			priv.Post("/databases/{id}/views", s.handleCreateDatabaseView)
			priv.Patch("/databases/{id}/views/{viewId}", s.handleUpdateDatabaseView)
			priv.Delete("/databases/{id}/views/{viewId}", s.handleDeleteDatabaseView)
			priv.Post("/databases/{id}/rows", s.handleCreateDatabaseRow)
			priv.Patch("/databases/{id}/rows/{rowId}", s.handleUpdateDatabaseRow)
			priv.Delete("/databases/{id}/rows/{rowId}", s.handleDeleteDatabaseRow)
			priv.Post("/databases/{id}/autofill", s.handleDatabaseAutofill)

			// Search
			priv.Get("/search", s.handleSearch)
			priv.Post("/search/reindex", s.handleReindex)

			// AI Center & Streams & Agent
			priv.Get("/ai/providers", s.handleListProviders)
			priv.Post("/ai/providers", s.handleCreateProvider)
			priv.Post("/ai/providers/models", s.handleFetchProviderModels)
			priv.Patch("/ai/providers/{id}", s.handleUpdateProvider)
			priv.Delete("/ai/providers/{id}", s.handleDeleteProvider)
			priv.Post("/ai/providers/{id}/test", s.handleTestProvider)
			priv.Get("/ai/routing", s.handleGetRouting)
			priv.Put("/ai/routing", s.handleSaveRouting)
			priv.Get("/ai/prompts", s.handleListPromptTemplates)
			priv.Post("/ai/prompts", s.handleCreatePromptTemplate)
			priv.Delete("/ai/prompts/{id}", s.handleDeletePromptTemplate)
			priv.Post("/ai/stream", s.handleAIStream)
			priv.Post("/ai/summarize", s.handleAISummarize)

			priv.Get("/ai/conversations", s.handleListConversations)
			priv.Post("/ai/conversations", s.handleCreateConversation)
			priv.Delete("/ai/conversations/{id}", s.handleDeleteConversation)
			priv.Get("/ai/conversations/{id}/messages", s.handleListMessages)
			priv.Post("/ai/conversations/{id}/messages", s.handleSendMessageStream)
			priv.Post("/ai/conversations/{id}/messages/{msgId}/actions/{actionId}/confirm", s.handleConfirmAction)
			priv.Post("/ai/conversations/{id}/messages/{msgId}/actions/{actionId}/reject", s.handleRejectAction)

			// Templates
			priv.Get("/templates", s.handleListTemplates)
			priv.Post("/templates/from-page", s.handleCreateTemplateFromPage)
			priv.Post("/templates/{id}/instantiate", s.handleInstantiateTemplate)
			priv.Delete("/templates/{id}", s.handleDeleteTemplate)

			// Web Clipper
			priv.Post("/clip", s.handleClipURL)

			// Import & Backup
			priv.Post("/import/markdown", s.handleImportMarkdown)
			priv.Post("/import/notion-zip", s.handleImportNotionZip)
			priv.Post("/backup/download", s.handleBackupDownload)
			priv.Post("/backup/restore", s.handleBackupRestore)

			// Assets
			priv.Post("/assets/upload", s.handleUploadAsset)
			priv.Post("/assets/cleanup", s.handleCleanupOrphanAssets)
		})
	})

	// Frontend SPA
	r.Handle("/*", static.SPAHandler())
	return r
}

// Helpers
func writeJSON(w http.ResponseWriter, status int, data any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(data)
}

func writeError(w http.ResponseWriter, status int, msg string) {
	writeJSON(w, status, map[string]string{"error": msg})
}

func writeInternalError(w http.ResponseWriter, r *http.Request, err error) {
	slog.Error("internal server error",
		"method", r.Method,
		"path", r.URL.Path,
		"request_id", chimw.GetReqID(r.Context()),
		"error", err,
	)
	writeError(w, http.StatusInternalServerError, "服务器内部错误")
}

func writeServiceError(w http.ResponseWriter, r *http.Request, err error, badReqPrefixes ...string) {
	if errors.Is(err, sql.ErrNoRows) {
		writeError(w, http.StatusNotFound, "资源不存在")
		return
	}
	if errors.Is(err, services.ErrLastDatabaseView) {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	msg := err.Error()
	for _, prefix := range badReqPrefixes {
		if strings.Contains(msg, prefix) {
			writeError(w, http.StatusBadRequest, msg)
			return
		}
	}
	writeInternalError(w, r, err)
}

func decodeJSON(w http.ResponseWriter, r *http.Request, dst any) bool {
	return decodeJSONLimit(w, r, dst, maxDefaultJSONBytes, "请求格式错误")
}

func decodeJSONLimit(w http.ResponseWriter, r *http.Request, dst any, maxBytes int64, invalidMsg string) bool {
	defer r.Body.Close()
	r.Body = http.MaxBytesReader(w, r.Body, maxBytes)
	if err := json.NewDecoder(r.Body).Decode(dst); err != nil {
		var maxErr *http.MaxBytesError
		if errors.As(err, &maxErr) {
			writeError(w, http.StatusRequestEntityTooLarge, "请求体大小超出限制")
			return false
		}
		writeError(w, http.StatusBadRequest, invalidMsg)
		return false
	}
	return true
}

func decodeOptionalJSON(w http.ResponseWriter, r *http.Request, dst any) {
	defer r.Body.Close()
	r.Body = http.MaxBytesReader(w, r.Body, maxDefaultJSONBytes)
	_ = json.NewDecoder(r.Body).Decode(dst)
}

func (s *Server) isRequestAuthenticated(r *http.Request) bool {
	if s.Auth.IsLocalNoAuth() {
		return true
	}
	if c, err := r.Cookie(middleware.AuthCookieName); err == nil && c.Value != "" {
		if s.Auth.ValidateToken(c.Value) {
			return true
		}
	}
	if bearer := middleware.ExtractBearerToken(r); bearer != "" {
		return s.Auth.ValidateToken(bearer)
	}
	return false
}

func setAuthCookie(w http.ResponseWriter, r *http.Request, cfg *config.Config, token string) {
	http.SetCookie(w, &http.Cookie{
		Name:     middleware.AuthCookieName,
		Value:    token,
		Path:     "/",
		HttpOnly: true,
		SameSite: http.SameSiteLaxMode,
		Secure:   middleware.IsHTTPS(r, cfg),
		MaxAge:   30 * 24 * 3600,
	})
}

func clearAuthCookie(w http.ResponseWriter, r *http.Request, cfg *config.Config) {
	http.SetCookie(w, &http.Cookie{
		Name:     middleware.AuthCookieName,
		Value:    "",
		Path:     "/",
		HttpOnly: true,
		SameSite: http.SameSiteLaxMode,
		Secure:   middleware.IsHTTPS(r, cfg),
		MaxAge:   -1,
	})
}

func shareCookieName(shareToken string) string {
	sum := sha256.Sum256([]byte(shareToken))
	return shareCookiePrefix + hex.EncodeToString(sum[:4])
}

func setShareAccessCookie(w http.ResponseWriter, r *http.Request, cfg *config.Config, shareToken, pageID string) {
	tok, err := crypto.GenerateShareJWT(cfg.JWTSecret, shareToken, pageID, 12*time.Hour)
	if err != nil {
		return
	}
	http.SetCookie(w, &http.Cookie{
		Name:     shareCookieName(shareToken),
		Value:    tok,
		Path:     "/",
		HttpOnly: true,
		SameSite: http.SameSiteLaxMode,
		Secure:   middleware.IsHTTPS(r, cfg),
		MaxAge:   12 * 3600,
	})
}

func setupSSE(w http.ResponseWriter) (func(event string, data any) error, error) {
	flusher, ok := w.(http.Flusher)
	if !ok {
		return nil, fmt.Errorf("streaming unsupported")
	}
	w.Header().Set("Content-Type", "text/event-stream; charset=utf-8")
	w.Header().Set("Cache-Control", "no-cache")
	w.Header().Set("Connection", "keep-alive")
	w.Header().Set("X-Accel-Buffering", "no")

	return func(event string, data any) error {
		b, err := json.Marshal(data)
		if err != nil {
			return err
		}
		if _, err := fmt.Fprintf(w, "event: %s\ndata: %s\n\n", event, string(b)); err != nil {
			return err
		}
		flusher.Flush()
		return nil
	}, nil
}

// streamMultipartFileToDisk streams a multipart file field directly to a temporary disk file
// using a bounded 32MB multipart RAM buffer, preventing multi-hundred-MB OOM spikes.
func streamMultipartFileToDisk(w http.ResponseWriter, r *http.Request, fieldName string, maxBytes int64, tmpPattern, missingMsg, tooLargeMsg string) (string, int64, int, string) {
	r.Body = http.MaxBytesReader(w, r.Body, maxBytes+(2<<20))
	if err := r.ParseMultipartForm(32 << 20); err != nil {
		var maxErr *http.MaxBytesError
		if errors.As(err, &maxErr) {
			return "", 0, http.StatusRequestEntityTooLarge, tooLargeMsg
		}
		return "", 0, http.StatusBadRequest, "解析上传文件失败"
	}
	file, _, err := r.FormFile(fieldName)
	if err != nil {
		return "", 0, http.StatusBadRequest, missingMsg
	}
	defer file.Close()

	tmpFile, err := os.CreateTemp("", tmpPattern)
	if err != nil {
		return "", 0, http.StatusInternalServerError, "创建临时文件失败"
	}
	tmpPath := tmpFile.Name()
	written, copyErr := io.Copy(tmpFile, io.LimitReader(file, maxBytes+1))
	closeErr := tmpFile.Close()
	if copyErr != nil || closeErr != nil {
		_ = os.Remove(tmpPath)
		return "", 0, http.StatusBadRequest, "保存上传文件失败"
	}
	if written > maxBytes {
		_ = os.Remove(tmpPath)
		return "", 0, http.StatusRequestEntityTooLarge, tooLargeMsg
	}
	return tmpPath, written, http.StatusOK, ""
}
