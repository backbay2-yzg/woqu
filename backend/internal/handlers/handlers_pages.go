package handlers

import (
	"database/sql"
	"encoding/json"
	"errors"
	"net/http"
	"strconv"
	"strings"

	"github.com/go-chi/chi/v5"

	"woqu/backend/internal/services"
)

// Page Handlers
func (s *Server) handlePagesTree(w http.ResponseWriter, r *http.Request) {
	items, err := s.Pages.ListTree()
	if err != nil {
		writeInternalError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, items)
}

func (s *Server) handlePagesAll(w http.ResponseWriter, r *http.Request) {
	items, err := s.Pages.ListAllSummaries()
	if err != nil {
		writeInternalError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, items)
}

func (s *Server) handlePagesTrash(w http.ResponseWriter, r *http.Request) {
	items, err := s.Pages.ListTrash()
	if err != nil {
		writeInternalError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, items)
}

func (s *Server) handleCreatePage(w http.ResponseWriter, r *http.Request) {
	var in services.CreatePageInput
	if !decodeJSONLimit(w, r, &in, maxDefaultJSONBytes, "无效的页面参数") {
		return
	}
	p, err := s.Pages.CreatePage(in)
	if err != nil {
		writeServiceError(w, r, err, "父页面", "无法在", "content_json")
		return
	}
	writeJSON(w, http.StatusCreated, p)
}

func (s *Server) handleGetPage(w http.ResponseWriter, r *http.Request) {
	id := chi.URLParam(r, "id")
	p, err := s.Pages.GetPage(id)
	if err != nil {
		writeError(w, http.StatusNotFound, "页面不存在")
		return
	}
	writeJSON(w, http.StatusOK, p)
}

type optionalNullableString struct {
	Set   bool
	Value *string
}

func (o *optionalNullableString) UnmarshalJSON(data []byte) error {
	o.Set = true
	if strings.TrimSpace(string(data)) == "null" {
		o.Value = nil
		return nil
	}
	var s string
	if err := json.Unmarshal(data, &s); err != nil {
		return err
	}
	o.Value = &s
	return nil
}

func (s *Server) handleUpdatePage(w http.ResponseWriter, r *http.Request) {
	id := chi.URLParam(r, "id")
	var req struct {
		ParentID          optionalNullableString `json:"parent_id"`
		Title             *string                `json:"title"`
		Icon              *string                `json:"icon"`
		CoverURL          *string                `json:"cover_url"`
		ContentJSON       *json.RawMessage       `json:"content_json"`
		Summary           *string                `json:"summary"`
		Tags              *[]string              `json:"tags"`
		Properties        map[string]any         `json:"properties"`
		IsFavorite        *bool                  `json:"is_favorite"`
		IsFullWidth       *bool                  `json:"is_full_width"`
		VersionNote       string                 `json:"version_note"`
		ExpectedUpdatedAt *string                `json:"expected_updated_at,omitempty"`
	}
	if !decodeJSONLimit(w, r, &req, maxDefaultJSONBytes, "参数格式错误") {
		return
	}
	in := services.UpdatePageInput{
		ParentID:          req.ParentID.Value,
		HasParentID:       req.ParentID.Set,
		Title:             req.Title,
		Icon:              req.Icon,
		CoverURL:          req.CoverURL,
		ContentJSON:       req.ContentJSON,
		Summary:           req.Summary,
		Tags:              req.Tags,
		Properties:        req.Properties,
		IsFavorite:        req.IsFavorite,
		IsFullWidth:       req.IsFullWidth,
		VersionNote:       req.VersionNote,
		ExpectedUpdatedAt: req.ExpectedUpdatedAt,
	}
	p, err := s.Pages.UpdatePage(id, in)
	if err != nil {
		var conflictErr *services.PageConflictError
		if errors.As(err, &conflictErr) {
			writeJSON(w, http.StatusConflict, map[string]any{
				"error":              conflictErr.Error(),
				"code":               "conflict",
				"current_updated_at": conflictErr.CurrentUpdatedAt,
			})
			return
		}
		writeServiceError(w, r, err, "cannot move", "目标父页面", "不能移动", "回收站", "数据库条目", "content_json")
		return
	}
	writeJSON(w, http.StatusOK, p)
}

func (s *Server) handleMovePage(w http.ResponseWriter, r *http.Request) {
	id := chi.URLParam(r, "id")
	var body struct {
		ParentID *string `json:"parent_id"`
		Position float64 `json:"position"`
	}
	if !decodeJSON(w, r, &body) {
		return
	}
	if err := s.Pages.MovePage(id, body.ParentID, body.Position); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			writeError(w, http.StatusNotFound, "页面不存在")
			return
		}
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

func (s *Server) handleDuplicatePage(w http.ResponseWriter, r *http.Request) {
	id := chi.URLParam(r, "id")
	p, err := s.Pages.DuplicatePage(id)
	if err != nil {
		writeServiceError(w, r, err, "无法复制", "暂不支持")
		return
	}
	writeJSON(w, http.StatusCreated, p)
}

func (s *Server) handleDeletePage(w http.ResponseWriter, r *http.Request) {
	id := chi.URLParam(r, "id")
	if err := s.Pages.SoftDelete(id); err != nil {
		writeServiceError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

func (s *Server) handleRestorePage(w http.ResponseWriter, r *http.Request) {
	id := chi.URLParam(r, "id")
	p, err := s.Pages.RestorePage(id)
	if err != nil {
		writeServiceError(w, r, err, "关联的数据库", "请先恢复")
		return
	}
	writeJSON(w, http.StatusOK, p)
}

func (s *Server) handlePermanentDeletePage(w http.ResponseWriter, r *http.Request) {
	id := chi.URLParam(r, "id")
	if err := s.Pages.PermanentDelete(id); err != nil {
		writeServiceError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

// Versions & Backlinks & Graph
func (s *Server) handleListVersions(w http.ResponseWriter, r *http.Request) {
	id := chi.URLParam(r, "id")
	list, err := s.Versions.ListVersions(id)
	if err != nil {
		writeInternalError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, list)
}

func (s *Server) handleCreateVersion(w http.ResponseWriter, r *http.Request) {
	id := chi.URLParam(r, "id")
	var body struct {
		Note string `json:"note"`
	}
	decodeOptionalJSON(w, r, &body)
	v, err := s.Versions.SaveSnapshot(id, "manual", body.Note)
	if err != nil {
		writeServiceError(w, r, err)
		return
	}
	writeJSON(w, http.StatusCreated, v)
}

func (s *Server) handleRestoreVersion(w http.ResponseWriter, r *http.Request) {
	pageID := chi.URLParam(r, "id")
	verID := chi.URLParam(r, "versionId")
	p, err := s.Pages.RestoreVersion(pageID, verID)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, p)
}

func (s *Server) handleGetBacklinks(w http.ResponseWriter, r *http.Request) {
	id := chi.URLParam(r, "id")
	list, err := s.Links.GetBacklinks(id)
	if err != nil {
		writeInternalError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, list)
}

func (s *Server) handleGetGraph(w http.ResponseWriter, r *http.Request) {
	g, err := s.Links.GetGraph()
	if err != nil {
		writeInternalError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, g)
}

// Templates
func (s *Server) handleListTemplates(w http.ResponseWriter, r *http.Request) {
	list, err := s.Template.ListTemplates()
	if err != nil {
		writeInternalError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, list)
}

func (s *Server) handleCreateTemplateFromPage(w http.ResponseWriter, r *http.Request) {
	var body struct {
		PageID      string `json:"page_id"`
		Name        string `json:"name"`
		Category    string `json:"category"`
		Icon        string `json:"icon"`
		Description string `json:"description"`
	}
	if !decodeJSONLimit(w, r, &body, maxDefaultJSONBytes, "参数错误") {
		return
	}
	tpl, err := s.Template.SavePageAsTemplate(body.PageID, body.Name, body.Category, body.Icon, body.Description)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusCreated, tpl)
}

func (s *Server) handleInstantiateTemplate(w http.ResponseWriter, r *http.Request) {
	id := chi.URLParam(r, "id")
	var body struct {
		ParentID *string `json:"parent_id"`
	}
	decodeOptionalJSON(w, r, &body)
	p, err := s.Template.InstantiateTemplate(id, body.ParentID)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusCreated, p)
}

func (s *Server) handleDeleteTemplate(w http.ResponseWriter, r *http.Request) {
	id := chi.URLParam(r, "id")
	if err := s.Template.DeleteTemplate(id); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

// Search & Reindex
func (s *Server) handleSearch(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query().Get("q")
	limit, _ := strconv.Atoi(r.URL.Query().Get("limit"))
	results, err := s.Search.SearchPages(r.Context(), q, limit)
	if err != nil {
		writeInternalError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, results)
}

func (s *Server) handleReindex(w http.ResponseWriter, r *http.Request) {
	if err := s.Pages.ReindexAllFTS(); err != nil {
		writeInternalError(w, r, err)
		return
	}
	count, err := s.Search.ReindexAllEmbeddings(r.Context())
	if err != nil {
		if errors.Is(err, services.ErrEmbeddingNotConfigured) {
			writeJSON(w, http.StatusOK, map[string]any{
				"ok":                   true,
				"fts_reindexed":        true,
				"embeddings_reindexed": false,
				"vectors_indexed":      0,
				"message":              "FTS 索引已重建；未配置向量模型，已跳过向量索引",
			})
			return
		}
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"ok":                   true,
		"fts_reindexed":        true,
		"embeddings_reindexed": true,
		"vectors_indexed":      count,
	})
}
