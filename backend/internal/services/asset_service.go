package services

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"mime"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/google/uuid"

	"woqu/backend/internal/config"
	"woqu/backend/internal/db"
	"woqu/backend/internal/models"
)

// AssetCleanupResult summarizes an orphan asset garbage collection run.
type AssetCleanupResult struct {
	DeletedCount int   `json:"deleted_count"`
	FreedBytes   int64 `json:"freed_bytes"`
}

const maxAssetUploadBytes = 128 << 20

type AssetService struct {
	store *db.Store
	cfg   *config.Config
}

func NewAssetService(store *db.Store, cfg *config.Config) *AssetService {
	return &AssetService{store: store, cfg: cfg}
}

func sanitizeUploadFilename(filename string) string {
	base := filepath.Base(strings.ReplaceAll(strings.TrimSpace(filename), "\\", "/"))
	if base == "" || base == "." || base == "/" || base == ".." {
		return "upload"
	}
	return base
}

func sanitizeUploadExt(ext string) string {
	ext = strings.ToLower(strings.TrimSpace(ext))
	if ext == "" || !strings.HasPrefix(ext, ".") || len(ext) > 16 {
		return ""
	}
	for _, r := range ext[1:] {
		if !((r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') || r == '_' || r == '-') {
			return ""
		}
	}
	return ext
}

// detectSafeMimeType sniffs MIME type from actual uploaded bytes instead of trusting client headers.
func detectSafeMimeType(head []byte, ext string) string {
	if len(head) == 0 {
		if ext != "" {
			if byExt := mime.TypeByExtension(ext); byExt != "" {
				return byExt
			}
		}
		return "application/octet-stream"
	}

	detected := http.DetectContentType(head)
	baseDetected := strings.ToLower(strings.TrimSpace(strings.Split(detected, ";")[0]))
	trimmedHead := bytes.ToLower(bytes.TrimSpace(head))

	// Identify SVG explicitly even when sniffed as text/xml or text/plain
	if (ext == ".svg" || ext == ".svgz") && (bytes.Contains(trimmedHead, []byte("<svg")) || bytes.HasPrefix(trimmedHead, []byte("<?xml"))) {
		return "image/svg+xml"
	}

	// Never let an extension downgrade or disguise active HTML/XML payloads
	if baseDetected == "text/html" || baseDetected == "text/xml" || baseDetected == "application/xml" {
		return detected
	}

	// Trust concrete sniffed media/document types directly
	if strings.HasPrefix(baseDetected, "image/") ||
		strings.HasPrefix(baseDetected, "audio/") ||
		strings.HasPrefix(baseDetected, "video/") ||
		baseDetected == "application/pdf" {
		return baseDetected
	}

	// For generic text/plain or application/octet-stream, refine with known extensions
	if ext != "" {
		switch ext {
		case ".md", ".markdown":
			if baseDetected == "text/plain" {
				return "text/markdown; charset=utf-8"
			}
		case ".csv":
			if baseDetected == "text/plain" {
				return "text/csv; charset=utf-8"
			}
		case ".json":
			if baseDetected == "text/plain" {
				return "application/json"
			}
		case ".js", ".mjs":
			return "application/javascript"
		case ".html", ".htm", ".xhtml", ".shtml", ".mhtml":
			return "text/html; charset=utf-8"
		case ".xml", ".xsl", ".xslt":
			return "application/xml"
		default:
			if baseDetected == "application/octet-stream" {
				if byExt := mime.TypeByExtension(ext); byExt != "" {
					return byExt
				}
			}
		}
	}

	return detected
}

// SaveUpload persists an uploaded file to data/uploads/YYYY/MM/<uuid><ext> and records it in assets.
func (s *AssetService) SaveUpload(filename, _ string, pageID *string, r io.Reader) (*models.Asset, error) {
	nowTime := time.Now().UTC()
	subDir := filepath.Join(nowTime.Format("2006"), nowTime.Format("01"))
	targetDir := filepath.Join(s.cfg.UploadsDir, subDir)
	if err := os.MkdirAll(targetDir, 0o755); err != nil {
		return nil, err
	}

	head := make([]byte, 512)
	headLen, headErr := io.ReadFull(r, head)
	if headErr != nil && !errors.Is(headErr, io.EOF) && !errors.Is(headErr, io.ErrUnexpectedEOF) {
		return nil, headErr
	}
	head = head[:headLen]

	safeName := sanitizeUploadFilename(filename)
	ext := sanitizeUploadExt(filepath.Ext(safeName))
	sniffedMime := detectSafeMimeType(head, ext)
	if ext == "" {
		baseMime := strings.TrimSpace(strings.Split(sniffedMime, ";")[0])
		if baseMime != "" && baseMime != "application/octet-stream" {
			if exts, err := mime.ExtensionsByType(baseMime); err == nil && len(exts) > 0 {
				ext = sanitizeUploadExt(exts[0])
			}
		}
	}

	id := uuid.NewString()
	storedName := id + ext
	storageRel := filepath.ToSlash(filepath.Join(subDir, storedName))
	fullPath := filepath.Join(targetDir, storedName)

	out, err := os.Create(fullPath)
	if err != nil {
		return nil, err
	}
	if headLen > 0 {
		if _, err := out.Write(head); err != nil {
			_ = out.Close()
			_ = os.Remove(fullPath)
			return nil, err
		}
	}
	nRest, copyErr := io.Copy(out, io.LimitReader(r, maxAssetUploadBytes-int64(headLen)+1))
	closeErr := out.Close()
	if copyErr != nil {
		_ = os.Remove(fullPath)
		return nil, copyErr
	}
	if closeErr != nil {
		_ = os.Remove(fullPath)
		return nil, closeErr
	}
	n := int64(headLen) + nRest
	if n > maxAssetUploadBytes {
		_ = os.Remove(fullPath)
		return nil, fmt.Errorf("file size exceeds maximum allowed %d bytes", maxAssetUploadBytes)
	}

	now := nowTime.Format("2006-01-02T15:04:05.000000000Z")
	_, err = s.store.DB().Exec(`
		INSERT INTO assets (id, filename, storage_path, mime_type, size_bytes, page_id, created_at)
		VALUES (?, ?, ?, ?, ?, ?, ?)`,
		id, safeName, storageRel, sniffedMime, n, pageID, now)
	if err != nil {
		_ = os.Remove(fullPath)
		return nil, err
	}

	return &models.Asset{
		ID:          id,
		Filename:    safeName,
		StoragePath: storageRel,
		URL:         fmt.Sprintf("/uploads/%s", storageRel),
		MimeType:    sniffedMime,
		SizeBytes:   n,
		PageID:      pageID,
		CreatedAt:   now,
	}, nil
}

func hasWindowsDrivePrefix(p string) bool {
	if len(p) < 2 || p[1] != ':' {
		return false
	}
	c := p[0]
	return (c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z')
}

// NormalizeRelPath returns a clean slash-separated relative upload path inside UploadsDir.
func (s *AssetService) NormalizeRelPath(relPath string) (string, error) {
	if strings.ContainsRune(relPath, '\x00') {
		return "", fmt.Errorf("invalid asset path")
	}
	normalized := strings.TrimPrefix(strings.ReplaceAll(relPath, "\\", "/"), "/")
	if normalized == "" || strings.HasPrefix(normalized, "/") || hasWindowsDrivePrefix(normalized) {
		return "", fmt.Errorf("invalid asset path")
	}
	cleaned := filepath.Clean(filepath.FromSlash(normalized))
	if cleaned == "" || cleaned == "." || !filepath.IsLocal(cleaned) || hasWindowsDrivePrefix(cleaned) {
		return "", fmt.Errorf("invalid asset path")
	}
	slashCleaned := filepath.ToSlash(cleaned)
	if slashCleaned == "." || slashCleaned == ".." || strings.HasPrefix(slashCleaned, "../") || strings.HasPrefix(slashCleaned, "/") {
		return "", fmt.Errorf("invalid asset path")
	}
	return slashCleaned, nil
}

// ResolvePath safely resolves a requested /uploads/<relPath> to an on-disk path inside cfg.UploadsDir.
func (s *AssetService) ResolvePath(relPath string) (string, error) {
	cleanRel, err := s.NormalizeRelPath(relPath)
	if err != nil {
		return "", err
	}
	full := filepath.Join(s.cfg.UploadsDir, filepath.FromSlash(cleanRel))
	absBase, err := filepath.Abs(s.cfg.UploadsDir)
	if err != nil {
		return "", err
	}
	absTarget, err := filepath.Abs(full)
	if err != nil {
		return "", err
	}
	rel, err := filepath.Rel(absBase, absTarget)
	if err != nil || rel == "." || strings.HasPrefix(rel, "..") || filepath.IsAbs(rel) {
		return "", fmt.Errorf("path escapes uploads dir")
	}
	return absTarget, nil
}

// CleanupOrphanAssets deletes uploaded assets older than minAge whose /uploads/<relPath> URL
// is not referenced in pages (content_json, cover_url, properties_json) or page_versions (content_json).
func (s *AssetService) CleanupOrphanAssets(ctx context.Context, minAge time.Duration) (*AssetCleanupResult, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	conn := s.store.DB()
	rows, err := conn.QueryContext(ctx, `SELECT id, storage_path, size_bytes, created_at FROM assets`)
	if err != nil {
		return nil, err
	}

	type assetRecord struct {
		id          string
		storagePath string
		sizeBytes   int64
		createdAt   string
	}
	var candidates []assetRecord
	for rows.Next() {
		var rec assetRecord
		if err := rows.Scan(&rec.id, &rec.storagePath, &rec.sizeBytes, &rec.createdAt); err != nil {
			_ = rows.Close()
			return nil, err
		}
		candidates = append(candidates, rec)
	}
	if err := rows.Err(); err != nil {
		_ = rows.Close()
		return nil, err
	}
	_ = rows.Close()

	now := time.Now().UTC()
	res := &AssetCleanupResult{}

	for _, rec := range candidates {
		if err := ctx.Err(); err != nil {
			return res, err
		}
		if minAge > 0 {
			created, parseErr := time.Parse(time.RFC3339Nano, strings.TrimSpace(rec.createdAt))
			if parseErr != nil {
				created, parseErr = time.Parse(time.RFC3339, strings.TrimSpace(rec.createdAt))
				if parseErr != nil {
					continue
				}
			}
			if now.Sub(created) < minAge {
				continue
			}
		}

		cleanRel, normErr := s.NormalizeRelPath(rec.storagePath)
		if normErr != nil {
			continue
		}
		assetURL := "/uploads/" + cleanRel

		delRes, delErr := conn.ExecContext(ctx, `
			DELETE FROM assets
			WHERE id = ?
			  AND NOT EXISTS (
			      SELECT 1 FROM pages
			      WHERE instr(content_json, ?) > 0
			         OR instr(cover_url, ?) > 0
			         OR instr(properties_json, ?) > 0
			  )
			  AND NOT EXISTS (
			      SELECT 1 FROM page_versions
			      WHERE instr(content_json, ?) > 0
			  )`,
			rec.id, assetURL, assetURL, assetURL, assetURL)
		if delErr != nil {
			return res, delErr
		}
		affected, _ := delRes.RowsAffected()
		if affected == 0 {
			continue
		}

		res.DeletedCount++
		fullPath, pathErr := s.ResolvePath(cleanRel)
		if pathErr != nil {
			continue
		}
		if info, statErr := os.Lstat(fullPath); statErr == nil && info.Mode().IsRegular() {
			fileSize := info.Size()
			if rmErr := os.Remove(fullPath); rmErr == nil {
				res.FreedBytes += fileSize
			}
		}
	}
	return res, nil
}
