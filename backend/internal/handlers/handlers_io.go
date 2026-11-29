package handlers

import (
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"

	"woqu/backend/internal/crypto"
	"woqu/backend/internal/db"
	"woqu/backend/internal/services"
)

// Public Shares
func (s *Server) handleGetPageShare(w http.ResponseWriter, r *http.Request) {
	id := chi.URLParam(r, "id")
	sh, err := s.Share.GetShareForPage(id)
	if err != nil {
		writeInternalError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"share": sh})
}

func (s *Server) handlePutPageShare(w http.ResponseWriter, r *http.Request) {
	id := chi.URLParam(r, "id")
	var body struct {
		Password      string  `json:"password"`
		ClearPassword bool    `json:"clear_password"`
		ExpiresAt     *string `json:"expires_at"`
		IsActive      bool    `json:"is_active"`
	}
	if !decodeJSONLimit(w, r, &body, maxDefaultJSONBytes, "参数错误") {
		return
	}
	sh, err := s.Share.CreateOrUpdateShare(id, body.Password, body.ClearPassword, body.ExpiresAt, body.IsActive)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"share": sh})
}

func (s *Server) handleDeletePageShare(w http.ResponseWriter, r *http.Request) {
	id := chi.URLParam(r, "id")
	if err := s.Share.RevokeShare(id); err != nil {
		writeInternalError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

func (s *Server) handlePublicShareGet(w http.ResponseWriter, r *http.Request) {
	token := chi.URLParam(r, "token")
	payload, err := s.Share.AccessPublicShare(token, "")
	if err != nil {
		writeError(w, http.StatusNotFound, err.Error())
		return
	}
	if !payload.NeedsPassword && payload.Page != nil {
		setShareAccessCookie(w, r, s.Cfg, token, payload.Page.ID)
	}
	writeJSON(w, http.StatusOK, payload)
}

func (s *Server) handlePublicShareVerify(w http.ResponseWriter, r *http.Request) {
	token := chi.URLParam(r, "token")
	var body struct {
		Password string `json:"password"`
	}
	if !decodeJSONLimit(w, r, &body, maxAuthJSONBytes, "参数错误") {
		return
	}
	if strings.TrimSpace(body.Password) == "" {
		writeError(w, http.StatusUnauthorized, "请输入访问密码")
		return
	}
	payload, err := s.Share.AccessPublicShare(token, body.Password)
	if err != nil {
		writeError(w, http.StatusUnauthorized, err.Error())
		return
	}
	if payload.NeedsPassword {
		writeError(w, http.StatusUnauthorized, "请输入访问密码")
		return
	}
	if payload.Page != nil {
		setShareAccessCookie(w, r, s.Cfg, token, payload.Page.ID)
	}
	writeJSON(w, http.StatusOK, payload)
}

// Clipper
func (s *Server) handleClipURL(w http.ResponseWriter, r *http.Request) {
	var body struct {
		URL           string  `json:"url"`
		ParentID      *string `json:"parent_id"`
		WithAISummary bool    `json:"with_ai_summary"`
	}
	if !decodeJSONLimit(w, r, &body, maxDefaultJSONBytes, "参数错误") {
		return
	}
	res, err := s.Clipper.ClipURL(r.Context(), body.URL, body.ParentID, body.WithAISummary)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusCreated, res)
}

// Export / Import / Backup
func (s *Server) handleExportMarkdown(w http.ResponseWriter, r *http.Request) {
	id := chi.URLParam(r, "id")
	filename, md, err := s.IO.ExportPageMarkdown(id)
	if err != nil {
		writeError(w, http.StatusNotFound, err.Error())
		return
	}
	w.Header().Set("Content-Type", "text/markdown; charset=utf-8")
	w.Header().Set("Content-Disposition", fmt.Sprintf("attachment; filename*=UTF-8''%s", url.PathEscape(filename)))
	w.WriteHeader(http.StatusOK)
	_, _ = io.WriteString(w, md)
}

func (s *Server) handleExportHTML(w http.ResponseWriter, r *http.Request) {
	id := chi.URLParam(r, "id")
	filename, htmlStr, err := s.IO.ExportPageHTML(id)
	if err != nil {
		writeError(w, http.StatusNotFound, err.Error())
		return
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Content-Disposition", fmt.Sprintf("attachment; filename*=UTF-8''%s", url.PathEscape(filename)))
	w.WriteHeader(http.StatusOK)
	_, _ = io.WriteString(w, htmlStr)
}

func (s *Server) handleImportMarkdown(w http.ResponseWriter, r *http.Request) {
	r.Body = http.MaxBytesReader(w, r.Body, 65<<20)
	if err := r.ParseMultipartForm(32 << 20); err != nil {
		var maxErr *http.MaxBytesError
		if errors.As(err, &maxErr) {
			writeError(w, http.StatusRequestEntityTooLarge, "上传总大小超出限制")
			return
		}
		writeError(w, http.StatusBadRequest, "解析上传文件失败")
		return
	}
	if r.MultipartForm != nil {
		defer r.MultipartForm.RemoveAll()
	}
	var parentID *string
	if p := strings.TrimSpace(r.FormValue("parent_id")); p != "" {
		parentID = &p
	}
	const maxMDBytes = 16 << 20
	var files []services.ImportedFile
	for _, fh := range r.MultipartForm.File["files"] {
		f, err := fh.Open()
		if err != nil {
			continue
		}
		b, err := io.ReadAll(io.LimitReader(f, maxMDBytes+1))
		_ = f.Close()
		if err != nil {
			writeError(w, http.StatusBadRequest, "读取 Markdown 文件失败")
			return
		}
		if len(b) > maxMDBytes {
			writeError(w, http.StatusRequestEntityTooLarge, "单个 Markdown 文件不能超过 16MB")
			return
		}
		files = append(files, services.ImportedFile{Filename: fh.Filename, Content: string(b)})
	}
	if len(files) == 0 {
		writeError(w, http.StatusBadRequest, "请上传至少一个 Markdown 文件")
		return
	}
	res, err := s.IO.ImportMarkdownFiles(files, parentID)
	if err != nil {
		writeInternalError(w, r, err)
		return
	}
	writeJSON(w, http.StatusCreated, res)
}

func (s *Server) handleImportNotionZip(w http.ResponseWriter, r *http.Request) {
	const maxZipBytes = 256 << 20
	tmpPath, size, status, errMsg := streamMultipartFileToDisk(
		w, r, "file", maxZipBytes, "woqu-notion-*.zip",
		"请选择 Notion 导出的 Zip 文件", "Zip 文件不能超过 256MB",
	)
	if r.MultipartForm != nil {
		defer r.MultipartForm.RemoveAll()
	}
	if errMsg != "" {
		writeError(w, status, errMsg)
		return
	}
	defer os.Remove(tmpPath)

	var parentID *string
	if p := strings.TrimSpace(r.FormValue("parent_id")); p != "" {
		parentID = &p
	}

	f, err := os.Open(tmpPath)
	if err != nil {
		writeInternalError(w, r, err)
		return
	}
	defer f.Close()

	res, err := s.IO.ImportNotionZipReader(f, size, parentID)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusCreated, res)
}

type lazyZipWriter struct {
	w       http.ResponseWriter
	name    string
	started bool
}

func (lw *lazyZipWriter) Write(p []byte) (int, error) {
	if !lw.started {
		lw.started = true
		lw.w.Header().Set("Content-Type", "application/zip")
		lw.w.Header().Set("Content-Disposition", fmt.Sprintf("attachment; filename=%q", lw.name))
		lw.w.WriteHeader(http.StatusOK)
	}
	return lw.w.Write(p)
}

func (s *Server) handleBackupDownload(w http.ResponseWriter, r *http.Request) {
	name := fmt.Sprintf("woqu-backup-%s.zip", time.Now().Format("20060102-150405"))
	lw := &lazyZipWriter{w: w, name: name}
	if err := db.CreateBackupZip(s.Store, s.Cfg.DataDir, lw); err != nil {
		if !lw.started {
			writeInternalError(w, r, err)
		}
		return
	}
}

func (s *Server) handleBackupRestore(w http.ResponseWriter, r *http.Request) {
	const maxBackupBytes = 512 << 20
	tmpPath, _, status, errMsg := streamMultipartFileToDisk(
		w, r, "file", maxBackupBytes, "woqu-restore-upload-*.zip",
		"请选择备份 .zip 文件", "备份文件不能超过 512MB",
	)
	if r.MultipartForm != nil {
		defer r.MultipartForm.RemoveAll()
	}
	if errMsg != "" {
		writeError(w, status, errMsg)
		return
	}
	defer os.Remove(tmpPath)

	if err := db.RestoreBackupZipFile(s.Store, s.Cfg.DataDir, tmpPath); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

// Assets
func (s *Server) handleUploadAsset(w http.ResponseWriter, r *http.Request) {
	const maxUploadBytes = 64 << 20
	r.Body = http.MaxBytesReader(w, r.Body, maxUploadBytes+(1<<20))
	if err := r.ParseMultipartForm(32 << 20); err != nil {
		var maxErr *http.MaxBytesError
		if errors.As(err, &maxErr) {
			writeError(w, http.StatusRequestEntityTooLarge, "上传文件不能超过 64MB")
			return
		}
		writeError(w, http.StatusBadRequest, "文件解析失败")
		return
	}
	if r.MultipartForm != nil {
		defer r.MultipartForm.RemoveAll()
	}
	file, header, err := r.FormFile("file")
	if err != nil {
		writeError(w, http.StatusBadRequest, "未找到上传文件")
		return
	}
	defer file.Close()
	var pageID *string
	if pid := strings.TrimSpace(r.FormValue("page_id")); pid != "" {
		pageID = &pid
	}
	asset, err := s.Assets.SaveUpload(header.Filename, header.Header.Get("Content-Type"), pageID, file)
	if err != nil {
		writeInternalError(w, r, err)
		return
	}
	writeJSON(w, http.StatusCreated, asset)
}

func (s *Server) handleCleanupOrphanAssets(w http.ResponseWriter, r *http.Request) {
	minAge := time.Hour
	force := strings.TrimSpace(r.URL.Query().Get("force"))
	if force == "1" || strings.EqualFold(force, "true") {
		minAge = 0
	}
	res, err := s.Assets.CleanupOrphanAssets(r.Context(), minAge)
	if err != nil {
		writeInternalError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, res)
}

func (s *Server) isShareAuthorizedForAsset(r *http.Request, cleanRel string) (authorized bool, hadShareCookie bool) {
	for _, c := range r.Cookies() {
		if !strings.HasPrefix(c.Name, shareCookiePrefix) || c.Value == "" {
			continue
		}
		hadShareCookie = true
		shareTok, pageID, err := crypto.VerifyShareJWT(s.Cfg.JWTSecret, c.Value)
		if err != nil {
			continue
		}
		if s.Share.AuthorizeShareAsset(shareTok, pageID, cleanRel) {
			return true, true
		}
	}
	return false, hadShareCookie
}

func isActiveScriptableContent(ext, sniffedMime string) bool {
	switch strings.ToLower(ext) {
	case ".svg", ".svgz", ".html", ".htm", ".xhtml", ".xml", ".xsl", ".xslt", ".shtml", ".mhtml", ".js", ".mjs":
		return true
	}
	baseMime := strings.ToLower(strings.TrimSpace(strings.Split(sniffedMime, ";")[0]))
	switch baseMime {
	case "text/html", "image/svg+xml", "application/javascript", "text/javascript", "text/xml", "application/xml", "application/xhtml+xml":
		return true
	}
	return false
}

func (s *Server) handleServeUpload(w http.ResponseWriter, r *http.Request) {
	rel := chi.URLParam(r, "*")
	cleanRel, err := s.Assets.NormalizeRelPath(rel)
	if err != nil {
		http.NotFound(w, r)
		return
	}

	if !s.isRequestAuthenticated(r) {
		ok, hadShareCookie := s.isShareAuthorizedForAsset(r, cleanRel)
		if !ok {
			if hadShareCookie {
				writeError(w, http.StatusForbidden, "无权访问该资源")
			} else {
				writeError(w, http.StatusUnauthorized, "unauthorized")
			}
			return
		}
	}

	fullPath, err := s.Assets.ResolvePath(cleanRel)
	if err != nil {
		http.NotFound(w, r)
		return
	}
	info, err := os.Stat(fullPath)
	if err != nil || info.IsDir() {
		http.NotFound(w, r)
		return
	}

	var sniffed string
	if f, openErr := os.Open(fullPath); openErr == nil {
		buf := make([]byte, 512)
		if n, _ := f.Read(buf); n > 0 {
			sniffed = http.DetectContentType(buf[:n])
		}
		_ = f.Close()
	}

	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Content-Security-Policy", "default-src 'none'; sandbox")
	if isActiveScriptableContent(filepath.Ext(fullPath), sniffed) {
		w.Header().Set("Content-Disposition", "attachment")
	}
	http.ServeFile(w, r, fullPath)
}
