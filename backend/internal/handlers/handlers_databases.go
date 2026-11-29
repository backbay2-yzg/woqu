package handlers

import (
	"net/http"

	"github.com/go-chi/chi/v5"

	"woqu/backend/internal/models"
	"woqu/backend/internal/services"
)

// Databases
func (s *Server) handleListDatabases(w http.ResponseWriter, r *http.Request) {
	list, err := s.DBs.ListDatabases()
	if err != nil {
		writeInternalError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, list)
}

func (s *Server) handleCreateDatabase(w http.ResponseWriter, r *http.Request) {
	var in services.CreateDatabaseInput
	if !decodeJSON(w, r, &in) {
		return
	}
	d, err := s.DBs.CreateDatabase(in)
	if err != nil {
		writeInternalError(w, r, err)
		return
	}
	full, err := s.DBs.GetDatabaseFull(d.ID)
	if err != nil {
		writeJSON(w, http.StatusCreated, d)
		return
	}
	writeJSON(w, http.StatusCreated, full)
}

func (s *Server) handleGetDatabaseByPage(w http.ResponseWriter, r *http.Request) {
	pageID := chi.URLParam(r, "pageId")
	d, err := s.DBs.GetDatabaseByPageID(pageID)
	if err != nil {
		writeError(w, http.StatusNotFound, "未找到关联的数据库")
		return
	}
	full, err := s.DBs.GetDatabaseFull(d.ID)
	if err != nil {
		writeInternalError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, full)
}

func (s *Server) handleGetDatabaseFull(w http.ResponseWriter, r *http.Request) {
	id := chi.URLParam(r, "id")
	full, err := s.DBs.GetDatabaseFull(id)
	if err != nil {
		writeError(w, http.StatusNotFound, "数据库不存在")
		return
	}
	writeJSON(w, http.StatusOK, full)
}

func (s *Server) handleUpdateDatabase(w http.ResponseWriter, r *http.Request) {
	id := chi.URLParam(r, "id")
	var body struct {
		Title       *string `json:"title"`
		Icon        *string `json:"icon"`
		Description *string `json:"description"`
	}
	if !decodeJSON(w, r, &body) {
		return
	}
	d, err := s.DBs.UpdateDatabaseMeta(id, body.Title, body.Icon, body.Description)
	if err != nil {
		writeServiceError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, d)
}

func (s *Server) handleUpdateDatabaseSchema(w http.ResponseWriter, r *http.Request) {
	id := chi.URLParam(r, "id")
	var body struct {
		Schema []models.PropertySchema `json:"schema"`
	}
	if !decodeJSONLimit(w, r, &body, maxDefaultJSONBytes, "Schema 格式错误") {
		return
	}
	d, err := s.DBs.UpdateSchema(id, body.Schema)
	if err != nil {
		writeServiceError(w, r, err, "schema", "duplicate", "关联的目标数据库")
		return
	}
	writeJSON(w, http.StatusOK, d)
}

func (s *Server) handleCreateDatabaseView(w http.ResponseWriter, r *http.Request) {
	dbID := chi.URLParam(r, "id")
	var body struct {
		Name   string         `json:"name"`
		Type   string         `json:"type"`
		Config map[string]any `json:"config"`
	}
	if !decodeJSONLimit(w, r, &body, maxDefaultJSONBytes, "视图参数错误") {
		return
	}
	v, err := s.DBs.CreateView(dbID, body.Name, body.Type, body.Config)
	if err != nil {
		writeServiceError(w, r, err)
		return
	}
	writeJSON(w, http.StatusCreated, v)
}

func (s *Server) handleUpdateDatabaseView(w http.ResponseWriter, r *http.Request) {
	dbID := chi.URLParam(r, "id")
	viewID := chi.URLParam(r, "viewId")
	var body services.UpdateViewRequest
	if !decodeJSONLimit(w, r, &body, maxDefaultJSONBytes, "视图参数错误") {
		return
	}
	v, err := s.DBs.UpdateViewForDB(dbID, viewID, body)
	if err != nil {
		writeServiceError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, v)
}

func (s *Server) handleDeleteDatabaseView(w http.ResponseWriter, r *http.Request) {
	dbID := chi.URLParam(r, "id")
	viewID := chi.URLParam(r, "viewId")
	if err := s.DBs.DeleteViewForDB(dbID, viewID); err != nil {
		writeServiceError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

func (s *Server) handleCreateDatabaseRow(w http.ResponseWriter, r *http.Request) {
	dbID := chi.URLParam(r, "id")
	var body struct {
		Title      string         `json:"title"`
		Properties map[string]any `json:"properties"`
	}
	if !decodeJSON(w, r, &body) {
		return
	}
	row, err := s.DBs.CreateRow(dbID, body.Title, body.Properties)
	if err != nil {
		writeServiceError(w, r, err)
		return
	}
	writeJSON(w, http.StatusCreated, row)
}

func (s *Server) handleUpdateDatabaseRow(w http.ResponseWriter, r *http.Request) {
	dbID := chi.URLParam(r, "id")
	rowID := chi.URLParam(r, "rowId")
	var body struct {
		Title      *string        `json:"title"`
		Properties map[string]any `json:"properties"`
	}
	if !decodeJSON(w, r, &body) {
		return
	}
	if body.Properties == nil {
		body.Properties = map[string]any{}
	}
	row, err := s.DBs.UpdateRow(dbID, rowID, body.Title, body.Properties)
	if err != nil {
		writeServiceError(w, r, err, "row does not belong")
		return
	}
	writeJSON(w, http.StatusOK, row)
}

func (s *Server) handleDeleteDatabaseRow(w http.ResponseWriter, r *http.Request) {
	dbID := chi.URLParam(r, "id")
	rowID := chi.URLParam(r, "rowId")
	if err := s.DBs.DeleteRow(dbID, rowID); err != nil {
		writeServiceError(w, r, err, "row does not belong")
		return
	}
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

func (s *Server) handleDatabaseAutofill(w http.ResponseWriter, r *http.Request) {
	dbID := chi.URLParam(r, "id")
	var body struct {
		PropertyID string   `json:"property_id"`
		RowIDs     []string `json:"row_ids"`
	}
	if !decodeJSON(w, r, &body) {
		return
	}
	count, err := s.AI.AutofillDatabase(r.Context(), dbID, body.PropertyID, body.RowIDs)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]int{"updated": count})
}
