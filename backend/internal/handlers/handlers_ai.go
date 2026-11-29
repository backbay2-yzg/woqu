package handlers

import (
	"net/http"
	"strings"

	"github.com/go-chi/chi/v5"

	"woqu/backend/internal/models"
	"woqu/backend/internal/services"
)

// AI Center Handlers
func (s *Server) handleListProviders(w http.ResponseWriter, r *http.Request) {
	list, err := s.AI.ListProviders()
	if err != nil {
		writeInternalError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, list)
}

func (s *Server) handleCreateProvider(w http.ResponseWriter, r *http.Request) {
	var in services.UpsertProviderInput
	if !decodeJSON(w, r, &in) {
		return
	}
	p, err := s.AI.CreateProvider(in)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusCreated, p)
}

func (s *Server) handleUpdateProvider(w http.ResponseWriter, r *http.Request) {
	id := chi.URLParam(r, "id")
	var in services.UpsertProviderInput
	if !decodeJSON(w, r, &in) {
		return
	}
	p, err := s.AI.UpdateProvider(id, in)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, p)
}

func (s *Server) handleDeleteProvider(w http.ResponseWriter, r *http.Request) {
	id := chi.URLParam(r, "id")
	if err := s.AI.DeleteProvider(id); err != nil {
		writeInternalError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

func (s *Server) handleTestProvider(w http.ResponseWriter, r *http.Request) {
	id := chi.URLParam(r, "id")
	var body struct {
		Model string `json:"model"`
	}
	decodeOptionalJSON(w, r, &body)
	reply, ms, err := s.AI.TestProvider(r.Context(), id, body.Model)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "reply": reply, "latency_ms": ms})
}

func (s *Server) handleFetchProviderModels(w http.ResponseWriter, r *http.Request) {
	var in services.FetchModelsInput
	if !decodeJSON(w, r, &in) {
		return
	}
	res, err := s.AI.FetchModels(r.Context(), in)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, res)
}

func (s *Server) handleGetRouting(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, s.AI.GetRouting())
}

func (s *Server) handleSaveRouting(w http.ResponseWriter, r *http.Request) {
	var routing models.AIRouting
	if !decodeJSONLimit(w, r, &routing, maxDefaultJSONBytes, "路由格式错误") {
		return
	}
	if err := s.AI.SaveRouting(routing); err != nil {
		writeInternalError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, routing)
}

func (s *Server) handleListPromptTemplates(w http.ResponseWriter, r *http.Request) {
	list, err := s.AI.ListPromptTemplates()
	if err != nil {
		writeInternalError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, list)
}

func (s *Server) handleCreatePromptTemplate(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Name               string `json:"name"`
		Category           string `json:"category"`
		Icon               string `json:"icon"`
		SystemPrompt       string `json:"system_prompt"`
		UserPromptTemplate string `json:"user_prompt_template"`
	}
	if !decodeJSONLimit(w, r, &body, maxDefaultJSONBytes, "参数错误") {
		return
	}
	pt, err := s.AI.CreatePromptTemplate(body.Name, body.Category, body.Icon, body.SystemPrompt, body.UserPromptTemplate)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusCreated, pt)
}

func (s *Server) handleDeletePromptTemplate(w http.ResponseWriter, r *http.Request) {
	id := chi.URLParam(r, "id")
	if err := s.AI.DeletePromptTemplate(id); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

func (s *Server) handleAIStream(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Task         string `json:"task"` // writing, summary, chat
		ProviderID   string `json:"provider_id"`
		Model        string `json:"model"`
		SystemPrompt string `json:"system_prompt"`
		UserPrompt   string `json:"user_prompt"`
		Selection    string `json:"selection"`
		Context      string `json:"context"`
	}
	if !decodeJSON(w, r, &body) {
		return
	}
	task := body.Task
	if task == "" {
		task = "writing"
	}
	sys := body.SystemPrompt
	if sys == "" {
		sys = "你是专业中文文档写作与编辑助手。直接输出符合要求的内容，避免寒暄和冗余前缀。"
	}
	usr := body.UserPrompt
	if strings.Contains(usr, "{{selection}}") {
		usr = strings.ReplaceAll(usr, "{{selection}}", body.Selection)
	} else if body.Selection != "" && !strings.Contains(usr, body.Selection) {
		usr = usr + "\n\n选中内容：\n" + body.Selection
	}
	if body.Context != "" {
		usr = "参考上下文：\n" + body.Context + "\n\n任务：\n" + usr
	}

	emit, err := setupSSE(w)
	if err != nil {
		writeInternalError(w, r, err)
		return
	}
	ctx := services.WithThinkingCallback(r.Context(), func(t string) error {
		return emit("thinking", map[string]string{"text": t})
	})
	full, err := s.AI.StreamText(ctx, task, body.ProviderID, body.Model, sys, usr, func(delta string) error {
		return emit("delta", map[string]string{"text": delta})
	})
	if err != nil {
		_ = emit("error", map[string]string{"error": err.Error()})
		return
	}
	_ = emit("done", map[string]string{"text": full})
}

func (s *Server) handleAISummarize(w http.ResponseWriter, r *http.Request) {
	var body struct {
		PageID string `json:"page_id"`
		Save   bool   `json:"save"`
	}
	if !decodeJSONLimit(w, r, &body, maxDefaultJSONBytes, "缺少 page_id") {
		return
	}
	if body.PageID == "" {
		writeError(w, http.StatusBadRequest, "缺少 page_id")
		return
	}
	emit, err := setupSSE(w)
	if err != nil {
		writeInternalError(w, r, err)
		return
	}
	ctx := services.WithThinkingCallback(r.Context(), func(t string) error {
		return emit("thinking", map[string]string{"text": t})
	})
	full, err := s.AI.SummarizePage(ctx, body.PageID, body.Save, func(delta string) error {
		return emit("delta", map[string]string{"text": delta})
	})
	if err != nil {
		_ = emit("error", map[string]string{"error": err.Error()})
		return
	}
	_ = emit("done", map[string]string{"summary": full})
}

// AI Agent Conversations
func (s *Server) handleListConversations(w http.ResponseWriter, r *http.Request) {
	list, err := s.Agent.ListConversations()
	if err != nil {
		writeInternalError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, list)
}

func (s *Server) handleCreateConversation(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Title         string  `json:"title"`
		ScopeType     string  `json:"scope_type"`
		ScopeTargetID *string `json:"scope_target_id"`
	}
	decodeOptionalJSON(w, r, &body)
	c, err := s.Agent.CreateConversation(body.Title, body.ScopeType, body.ScopeTargetID)
	if err != nil {
		writeInternalError(w, r, err)
		return
	}
	writeJSON(w, http.StatusCreated, c)
}

func (s *Server) handleDeleteConversation(w http.ResponseWriter, r *http.Request) {
	id := chi.URLParam(r, "id")
	if err := s.Agent.DeleteConversation(id); err != nil {
		writeInternalError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

func (s *Server) handleListMessages(w http.ResponseWriter, r *http.Request) {
	id := chi.URLParam(r, "id")
	list, err := s.Agent.ListMessages(id)
	if err != nil {
		writeInternalError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, list)
}

func (s *Server) handleSendMessageStream(w http.ResponseWriter, r *http.Request) {
	convID := chi.URLParam(r, "id")
	var body struct {
		Content       string `json:"content"`
		ScopeType     string `json:"scope_type"`
		ScopeTargetID string `json:"scope_target_id"`
		ProviderID    string `json:"provider_id"`
		Model         string `json:"model"`
	}
	if !decodeJSON(w, r, &body) {
		return
	}
	emit, err := setupSSE(w)
	if err != nil {
		writeInternalError(w, r, err)
		return
	}
	ctx := services.WithThinkingCallback(r.Context(), func(t string) error {
		return emit("thinking", map[string]string{"text": t})
	})
	_, err = s.Agent.SendMessageStream(ctx, convID, body.Content, body.ScopeType, body.ScopeTargetID, body.ProviderID, body.Model, emit)
	if err != nil {
		_ = emit("error", map[string]string{"error": err.Error()})
	}
}

func (s *Server) handleConfirmAction(w http.ResponseWriter, r *http.Request) {
	convID := chi.URLParam(r, "id")
	msgID := chi.URLParam(r, "msgId")
	actionID := chi.URLParam(r, "actionId")
	msg, act, err := s.Agent.ConfirmAction(convID, msgID, actionID)
	if err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]any{
			"error":   err.Error(),
			"message": msg,
			"action":  act,
		})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"message": msg,
		"action":  act,
	})
}

func (s *Server) handleRejectAction(w http.ResponseWriter, r *http.Request) {
	convID := chi.URLParam(r, "id")
	msgID := chi.URLParam(r, "msgId")
	actionID := chi.URLParam(r, "actionId")
	msg, err := s.Agent.RejectAction(convID, msgID, actionID)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"message": msg})
}
