package services

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"math"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/google/uuid"

	"woqu/backend/internal/config"
	"woqu/backend/internal/crypto"
	"woqu/backend/internal/db"
	"woqu/backend/internal/models"
)

const settingAIRouting = "ai_routing_json"

type AIService struct {
	store      *db.Store
	cfg        *config.Config
	pageSvc    *PageService
	dbSvc      *DatabaseService
	httpClient *http.Client
}

func NewAIService(store *db.Store, cfg *config.Config, pageSvc *PageService, dbSvc *DatabaseService) *AIService {
	svc := &AIService{
		store:      store,
		cfg:        cfg,
		pageSvc:    pageSvc,
		dbSvc:      dbSvc,
		httpClient: newHardenedAIHTTPClient(),
	}
	svc.seedBuiltinPromptTemplates()
	return svc
}

type rawProvider struct {
	ID           string
	Name         string
	ProviderType string
	BaseURL      string
	APIKey       string
	EncKey       string
	DecryptErr   error
	Models       []string
	IsEnabled    bool
}

type LLMMessage struct {
	Role       string        `json:"role"` // system, user, assistant, tool
	Content    string        `json:"content"`
	ToolCalls  []LLMToolCall `json:"tool_calls,omitempty"`
	ToolCallID string        `json:"tool_call_id,omitempty"`
}

type LLMToolDef struct {
	Name        string         `json:"name"`
	Description string         `json:"description"`
	Parameters  map[string]any `json:"parameters"`
}

type LLMToolCall struct {
	ID         string         `json:"id"`
	Name       string         `json:"name"`
	Arguments  map[string]any `json:"arguments"`
	RawArgs    string         `json:"-"`
	ParseError string         `json:"-"`
}

type LLMResponse struct {
	Content   string
	ToolCalls []LLMToolCall
}

type UpsertProviderInput struct {
	Name         string   `json:"name"`
	ProviderType string   `json:"provider_type"` // openai_compatible, anthropic, gemini
	BaseURL      string   `json:"base_url"`
	APIKey       *string  `json:"api_key"`
	Models       []string `json:"models"`
	IsEnabled    *bool    `json:"is_enabled"`
}

type FetchModelsInput struct {
	ProviderID   string `json:"provider_id"`
	ProviderType string `json:"provider_type"`
	BaseURL      string `json:"base_url"`
	APIKey       string `json:"api_key"`
}

type RemoteModelInfo struct {
	ID          string `json:"id"`
	DisplayName string `json:"display_name,omitempty"`
	OwnedBy     string `json:"owned_by,omitempty"`
}

type FetchModelsResult struct {
	Models   []string          `json:"models"`
	Items    []RemoteModelInfo `json:"items"`
	Endpoint string            `json:"endpoint"`
}

func normalizeModelList(models []string) []string {
	seen := make(map[string]struct{}, len(models))
	out := make([]string, 0, len(models))
	for _, m := range models {
		trimmed := strings.TrimSpace(m)
		if trimmed == "" {
			continue
		}
		if _, exists := seen[trimmed]; exists {
			continue
		}
		seen[trimmed] = struct{}{}
		out = append(out, trimmed)
	}
	return out
}

func (s *AIService) ListProviders() ([]models.AIProvider, error) {
	rows, err := s.store.DB().Query(`
		SELECT id, name, provider_type, base_url, api_key_encrypted, models_json, is_enabled, created_at, updated_at
		FROM ai_providers ORDER BY created_at ASC`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var list []models.AIProvider
	for rows.Next() {
		var p models.AIProvider
		var encKey, modelsStr string
		var enabled int
		if err := rows.Scan(&p.ID, &p.Name, &p.ProviderType, &p.BaseURL, &encKey, &modelsStr, &enabled, &p.CreatedAt, &p.UpdatedAt); err != nil {
			return nil, err
		}
		p.IsEnabled = enabled == 1
		_ = json.Unmarshal([]byte(modelsStr), &p.Models)
		if p.Models == nil {
			p.Models = []string{}
		}
		if encKey != "" {
			if plain, err := crypto.Decrypt(encKey, s.cfg.MasterKey); err == nil && plain != "" {
				p.HasAPIKey = true
				p.APIKeyMasked = crypto.MaskSecret(plain)
			} else if err != nil {
				slog.Warn("failed to decrypt AI provider api key; master key may have changed", "provider_id", p.ID, "provider_name", p.Name, "err", err)
			}
		}
		list = append(list, p)
	}
	if list == nil {
		list = []models.AIProvider{}
	}
	return list, nil
}

func normalizeProviderType(raw string) (string, error) {
	pType := strings.TrimSpace(raw)
	if pType == "" {
		return "openai_compatible", nil
	}
	switch pType {
	case "openai_compatible", "anthropic", "gemini":
		return pType, nil
	default:
		return "", fmt.Errorf("不支持的协议类型: %s", pType)
	}
}

func defaultProviderBaseURL(pType string) string {
	switch pType {
	case "anthropic":
		return "https://api.anthropic.com"
	case "gemini":
		return "https://generativelanguage.googleapis.com"
	default:
		return "https://api.openai.com/v1"
	}
}

func isMaskedMatch(candidate, actual string) bool {
	if candidate == "" || actual == "" {
		return false
	}
	return candidate == crypto.MaskSecret(actual) && candidate != actual
}

func (s *AIService) CreateProvider(in UpsertProviderInput) (*models.AIProvider, error) {
	if strings.TrimSpace(in.Name) == "" {
		return nil, errors.New("请填写供应商显示名称")
	}
	pType, err := normalizeProviderType(in.ProviderType)
	if err != nil {
		return nil, err
	}
	baseURL := strings.TrimRight(strings.TrimSpace(in.BaseURL), "/")
	if baseURL == "" {
		baseURL = defaultProviderBaseURL(pType)
	}
	baseURL, err = validateProviderBaseURL(baseURL)
	if err != nil {
		return nil, err
	}

	var encKey string
	if in.APIKey != nil && strings.TrimSpace(*in.APIKey) != "" {
		encKey, err = crypto.Encrypt(strings.TrimSpace(*in.APIKey), s.cfg.MasterKey)
		if err != nil {
			return nil, err
		}
	}
	modelsList := normalizeModelList(in.Models)
	modelsBytes, _ := json.Marshal(modelsList)
	enabled := 1
	if in.IsEnabled != nil && !*in.IsEnabled {
		enabled = 0
	}

	id := uuid.NewString()
	now := time.Now().UTC().Format(utcNanoLayout)
	_, err = s.store.DB().Exec(`
		INSERT INTO ai_providers (id, name, provider_type, base_url, api_key_encrypted, models_json, is_enabled, created_at, updated_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		id, strings.TrimSpace(in.Name), pType, baseURL, encKey, string(modelsBytes), enabled, now, now)
	if err != nil {
		return nil, err
	}

	// Auto-wire default routing if unset and provider is enabled
	if enabled == 1 && len(modelsList) > 0 {
		routing := s.GetRouting()
		if routing.Chat == nil {
			target := &models.AIModelTarget{ProviderID: id, Model: modelsList[0]}
			routing.Chat = target
			routing.Writing = target
			routing.Summary = target
			routing.Autofill = target
			_ = s.SaveRouting(routing)
		}
	}

	return s.getMaskedProvider(id)
}

func (s *AIService) UpdateProvider(id string, in UpsertProviderInput) (*models.AIProvider, error) {
	raw, err := s.getProviderRecord(id)
	if err != nil {
		return nil, err
	}
	name := raw.Name
	if strings.TrimSpace(in.Name) != "" {
		name = strings.TrimSpace(in.Name)
	}
	pType := raw.ProviderType
	if strings.TrimSpace(in.ProviderType) != "" {
		pType, err = normalizeProviderType(in.ProviderType)
		if err != nil {
			return nil, err
		}
	}
	baseURL := raw.BaseURL
	if strings.TrimSpace(in.BaseURL) != "" {
		baseURL, err = validateProviderBaseURL(in.BaseURL)
		if err != nil {
			return nil, err
		}
	}
	modelsList := normalizeModelList(raw.Models)
	if in.Models != nil {
		modelsList = normalizeModelList(in.Models)
	}
	enabled := raw.IsEnabled
	if in.IsEnabled != nil {
		enabled = *in.IsEnabled
	}
	enabledInt := 0
	if enabled {
		enabledInt = 1
	}

	encKey := raw.EncKey
	if in.APIKey != nil {
		trimmed := strings.TrimSpace(*in.APIKey)
		if trimmed == "" {
			if raw.DecryptErr != nil {
				return nil, errors.New("原 API Key 无法解密（可能因更换服务器或 WOQU_MASTER_KEY 变更），请重新输入新的 API Key")
			}
			encKey = ""
		} else if raw.DecryptErr == nil && isMaskedMatch(trimmed, raw.APIKey) {
			encKey = raw.EncKey
		} else {
			encKey, err = crypto.Encrypt(trimmed, s.cfg.MasterKey)
			if err != nil {
				return nil, err
			}
		}
	} else if raw.DecryptErr != nil {
		return nil, errors.New("原 API Key 无法解密（可能因更换服务器或 WOQU_MASTER_KEY 变更），请重新输入新的 API Key")
	}

	modelsBytes, _ := json.Marshal(modelsList)
	now := time.Now().UTC().Format(utcNanoLayout)
	_, err = s.store.DB().Exec(`
		UPDATE ai_providers SET name = ?, provider_type = ?, base_url = ?, api_key_encrypted = ?, models_json = ?, is_enabled = ?, updated_at = ?
		WHERE id = ?`,
		name, pType, baseURL, encKey, string(modelsBytes), enabledInt, now, id)
	if err != nil {
		return nil, err
	}

	if in.Models != nil {
		s.syncRoutingForProviderModels(id, modelsList)
	}
	return s.getMaskedProvider(id)
}

func (s *AIService) DeleteProvider(id string) error {
	if _, err := s.store.DB().Exec(`DELETE FROM ai_providers WHERE id = ?`, id); err != nil {
		return err
	}
	s.removeProviderFromRouting(id)
	return nil
}

func (s *AIService) syncRoutingForProviderModels(providerID string, modelsList []string) {
	routing := s.GetRouting()
	modelSet := make(map[string]struct{}, len(modelsList))
	for _, m := range modelsList {
		modelSet[m] = struct{}{}
	}
	changed := false
	updateSlot := func(slot **models.AIModelTarget) {
		t := *slot
		if t == nil || t.ProviderID != providerID {
			return
		}
		if len(modelsList) == 0 {
			*slot = nil
			changed = true
			return
		}
		if _, ok := modelSet[t.Model]; !ok {
			*slot = &models.AIModelTarget{ProviderID: providerID, Model: modelsList[0]}
			changed = true
		}
	}
	updateSlot(&routing.Chat)
	updateSlot(&routing.Writing)
	updateSlot(&routing.Summary)
	updateSlot(&routing.Autofill)
	updateSlot(&routing.Embedding)
	if changed {
		_ = s.SaveRouting(routing)
	}
}

func (s *AIService) removeProviderFromRouting(providerID string) {
	routing := s.GetRouting()
	changed := false
	clearSlot := func(slot **models.AIModelTarget) {
		if *slot != nil && (*slot).ProviderID == providerID {
			*slot = nil
			changed = true
		}
	}
	clearSlot(&routing.Chat)
	clearSlot(&routing.Writing)
	clearSlot(&routing.Summary)
	clearSlot(&routing.Autofill)
	clearSlot(&routing.Embedding)
	if changed {
		_ = s.SaveRouting(routing)
	}
}

func (s *AIService) getMaskedProvider(id string) (*models.AIProvider, error) {
	list, err := s.ListProviders()
	if err != nil {
		return nil, err
	}
	for i := range list {
		if list[i].ID == id {
			return &list[i], nil
		}
	}
	return nil, errors.New("provider not found")
}

func (s *AIService) getProviderRecord(id string) (*rawProvider, error) {
	var rp rawProvider
	var encKey, modelsStr string
	var enabled int
	err := s.store.DB().QueryRow(`
		SELECT id, name, provider_type, base_url, api_key_encrypted, models_json, is_enabled
		FROM ai_providers WHERE id = ?`, id).
		Scan(&rp.ID, &rp.Name, &rp.ProviderType, &rp.BaseURL, &encKey, &modelsStr, &enabled)
	if err != nil {
		return nil, err
	}
	rp.IsEnabled = enabled == 1
	rp.EncKey = encKey
	_ = json.Unmarshal([]byte(modelsStr), &rp.Models)
	if encKey != "" {
		plain, decErr := crypto.Decrypt(encKey, s.cfg.MasterKey)
		if decErr != nil {
			rp.DecryptErr = decErr
		} else {
			rp.APIKey = plain
		}
	}
	return &rp, nil
}

func (s *AIService) getRawProvider(id string) (*rawProvider, error) {
	rp, err := s.getProviderRecord(id)
	if err != nil {
		return nil, err
	}
	if rp.DecryptErr != nil {
		return nil, fmt.Errorf("无法解密该模型提供商的 API Key（可能因更换服务器或 WOQU_MASTER_KEY 变更），请在设置中重新填写 API Key: %w", rp.DecryptErr)
	}
	return rp, nil
}

func (s *AIService) GetRouting() models.AIRouting {
	var raw string
	_ = s.store.DB().QueryRow(`SELECT value FROM app_settings WHERE key = ?`, settingAIRouting).Scan(&raw)
	var r models.AIRouting
	if raw != "" {
		_ = json.Unmarshal([]byte(raw), &r)
	}
	return r
}

func normalizeRoutingTarget(t *models.AIModelTarget) *models.AIModelTarget {
	if t == nil {
		return nil
	}
	pid := strings.TrimSpace(t.ProviderID)
	if pid == "" {
		return nil
	}
	return &models.AIModelTarget{
		ProviderID: pid,
		Model:      strings.TrimSpace(t.Model),
	}
}

func (s *AIService) SaveRouting(r models.AIRouting) error {
	r.Chat = normalizeRoutingTarget(r.Chat)
	r.Writing = normalizeRoutingTarget(r.Writing)
	r.Summary = normalizeRoutingTarget(r.Summary)
	r.Autofill = normalizeRoutingTarget(r.Autofill)
	r.Embedding = normalizeRoutingTarget(r.Embedding)

	b, _ := json.Marshal(r)
	now := time.Now().UTC().Format(utcNanoLayout)
	_, err := s.store.DB().Exec(`
		INSERT INTO app_settings (key, value, updated_at) VALUES (?, ?, ?)
		ON CONFLICT(key) DO UPDATE SET value = excluded.value, updated_at = excluded.updated_at`,
		settingAIRouting, string(b), now)
	return err
}

func (s *AIService) resolveRoutingTarget(t *models.AIModelTarget) (*rawProvider, string, bool) {
	if t == nil || strings.TrimSpace(t.ProviderID) == "" {
		return nil, "", false
	}
	rp, err := s.getRawProvider(t.ProviderID)
	if err != nil || !rp.IsEnabled {
		return nil, "", false
	}
	m := strings.TrimSpace(t.Model)
	if len(rp.Models) > 0 {
		found := false
		for _, cand := range rp.Models {
			if cand == m {
				found = true
				break
			}
		}
		if !found {
			m = rp.Models[0]
		}
	}
	if m == "" {
		return nil, "", false
	}
	return rp, m, true
}

func (s *AIService) resolveTarget(task, overrideProviderID, overrideModel string) (*rawProvider, string, error) {
	if strings.TrimSpace(overrideProviderID) != "" {
		rp, err := s.getRawProvider(strings.TrimSpace(overrideProviderID))
		if err != nil {
			return nil, "", err
		}
		m := strings.TrimSpace(overrideModel)
		if m == "" && len(rp.Models) > 0 {
			m = rp.Models[0]
		}
		if m == "" {
			return nil, "", errors.New("no model specified for provider")
		}
		return rp, m, nil
	}

	routing := s.GetRouting()
	var target *models.AIModelTarget
	switch task {
	case "writing":
		target = routing.Writing
	case "summary":
		target = routing.Summary
	case "autofill":
		target = routing.Autofill
	case "embedding":
		target = routing.Embedding
	default:
		target = routing.Chat
	}

	if rp, m, ok := s.resolveRoutingTarget(target); ok {
		return rp, m, nil
	}
	if task == "embedding" {
		return nil, "", fmt.Errorf("未配置 Embedding 向量模型: %w", ErrEmbeddingNotConfigured)
	}
	if task != "chat" {
		if rp, m, ok := s.resolveRoutingTarget(routing.Chat); ok {
			return rp, m, nil
		}
	}

	// Fallback: first enabled provider with at least 1 model
	list, err := s.ListProviders()
	if err == nil {
		for _, p := range list {
			if p.IsEnabled && len(p.Models) > 0 {
				rp, err := s.getRawProvider(p.ID)
				if err == nil && rp.IsEnabled && len(rp.Models) > 0 {
					return rp, rp.Models[0], nil
				}
			}
		}
	}
	return nil, "", errors.New("尚未配置可用的 AI 模型，请先前往「设置 → AI 模型中心」添加模型")
}

// TestProvider verifies connectivity against a configured provider using a short chat completion request.
func (s *AIService) TestProvider(ctx context.Context, id, model string) (string, int64, error) {
	rp, m, err := s.resolveTarget("chat", id, model)
	if err != nil {
		return "", 0, err
	}
	testCtx, cancel := withDefaultTimeout(ctx, 45*time.Second)
	defer cancel()
	start := time.Now()
	resp, err := s.callChat(testCtx, rp, m, []LLMMessage{
		{Role: "user", Content: "Reply with only OK."},
	}, nil, nil)
	if err != nil {
		return "", 0, err
	}
	return resp.Content, time.Since(start).Milliseconds(), nil
}

// FetchModels queries a provider's model listing endpoint (/models, /Model, /api/tags, or native Anthropic/Gemini).
func (s *AIService) FetchModels(ctx context.Context, in FetchModelsInput) (*FetchModelsResult, error) {
	providerType := strings.TrimSpace(in.ProviderType)
	baseURL := strings.TrimSpace(in.BaseURL)
	apiKey := strings.TrimSpace(in.APIKey)

	if pid := strings.TrimSpace(in.ProviderID); pid != "" {
		rp, err := s.getProviderRecord(pid)
		if err != nil {
			return nil, fmt.Errorf("未找到指定的模型提供商: %w", err)
		}
		if providerType == "" {
			providerType = rp.ProviderType
		}
		if baseURL == "" {
			baseURL = rp.BaseURL
		}
		if apiKey == "" || (rp.DecryptErr == nil && isMaskedMatch(apiKey, rp.APIKey)) {
			if rp.DecryptErr != nil {
				return nil, errors.New("原 API Key 无法解密（可能因更换服务器或 WOQU_MASTER_KEY 变更），请重新输入 API Key 后重试")
			}
			apiKey = rp.APIKey
		}
	}

	var err error
	providerType, err = normalizeProviderType(providerType)
	if err != nil {
		return nil, err
	}
	baseURL = strings.TrimRight(baseURL, "/")
	if baseURL == "" {
		baseURL = defaultProviderBaseURL(providerType)
	}
	baseURL, err = validateProviderBaseURL(baseURL)
	if err != nil {
		return nil, err
	}

	fetchCtx, cancel := withDefaultTimeout(ctx, 15*time.Second)
	defer cancel()

	candidates := buildModelEndpointCandidates(providerType, baseURL, apiKey)
	var lastAttemptErr error

	for i, cand := range candidates {
		req, err := http.NewRequestWithContext(fetchCtx, http.MethodGet, cand.requestURL, nil)
		if err != nil {
			return nil, fmt.Errorf("构造模型请求失败 (%s): %w", cand.displayURL, sanitizeAPIError(err, apiKey))
		}
		req.Header.Set("Accept", "application/json")
		switch providerType {
		case "anthropic":
			req.Header.Set("anthropic-version", "2023-06-01")
			if apiKey != "" {
				req.Header.Set("x-api-key", apiKey)
			}
		case "gemini":
			if apiKey != "" {
				req.Header.Set("x-goog-api-key", apiKey)
			}
		default:
			if apiKey != "" {
				req.Header.Set("Authorization", "Bearer "+apiKey)
			}
		}

		resp, err := s.httpClient.Do(req)
		if err != nil {
			safeErr := sanitizeAPIError(err, apiKey)
			var urlErr *url.Error
			if errors.As(safeErr, &urlErr) && urlErr.Err != nil {
				return nil, fmt.Errorf("连接模型接口失败 (%s): %w", cand.displayURL, urlErr.Err)
			}
			return nil, fmt.Errorf("连接模型接口失败 (%s): %w", cand.displayURL, safeErr)
		}

		bodyBytes, readErr := io.ReadAll(io.LimitReader(resp.Body, 4*1024*1024))
		_ = resp.Body.Close()
		if readErr != nil {
			return nil, fmt.Errorf("读取模型列表响应失败 (%s): %w", cand.displayURL, sanitizeAPIError(readErr, apiKey))
		}

		if resp.StatusCode == http.StatusNotFound || resp.StatusCode == http.StatusMethodNotAllowed {
			lastAttemptErr = fmt.Errorf("接口 %s 返回 %d", cand.displayURL, resp.StatusCode)
			continue
		}
		if resp.StatusCode >= 300 {
			snippet := truncateRunes(redactSecrets(strings.TrimSpace(string(bodyBytes)), apiKey), 300)
			return nil, fmt.Errorf("获取模型列表失败 (%d): %s", resp.StatusCode, snippet)
		}

		items, parseErr := parseRemoteModelsResponse(bodyBytes, providerType)
		if parseErr != nil {
			lastAttemptErr = fmt.Errorf("解析模型列表失败 (%s): %w", cand.displayURL, parseErr)
			if i < len(candidates)-1 {
				continue
			}
			return nil, lastAttemptErr
		}

		ids := make([]string, 0, len(items))
		for _, item := range items {
			ids = append(ids, item.ID)
		}
		return &FetchModelsResult{
			Models:   ids,
			Items:    items,
			Endpoint: cand.displayURL,
		}, nil
	}

	if lastAttemptErr != nil {
		return nil, lastAttemptErr
	}
	return nil, errors.New("未能从模型接口获取到模型列表")
}

// StreamText streams a single-turn AI writing/rewrite completion for editor inline tools or prompts.
func (s *AIService) StreamText(ctx context.Context, task, providerID, model, systemPrompt, userPrompt string, onDelta func(string) error) (string, error) {
	rp, m, err := s.resolveTarget(task, providerID, model)
	if err != nil {
		return "", err
	}
	msgs := []LLMMessage{}
	if strings.TrimSpace(systemPrompt) != "" {
		msgs = append(msgs, LLMMessage{Role: "system", Content: systemPrompt})
	}
	msgs = append(msgs, LLMMessage{Role: "user", Content: userPrompt})
	resp, err := s.callChat(ctx, rp, m, msgs, nil, onDelta)
	if err != nil {
		return "", err
	}
	return resp.Content, nil
}

// SummarizePage generates a concise summary + key points + action items for a page.
func (s *AIService) SummarizePage(ctx context.Context, pageID string, save bool, onDelta func(string) error) (string, error) {
	p, err := s.pageSvc.GetPage(pageID)
	if err != nil {
		return "", err
	}
	body := strings.TrimSpace(p.PlainText)
	if body == "" {
		body = "（该页面暂无正文内容）"
	}
	if len([]rune(body)) > 12000 {
		body = string([]rune(body)[:12000]) + "\n...(已截断)"
	}

	sys := "你是一个高效精准的知识库助手。请使用中文总结用户提供的文档，输出清晰简洁的 Markdown 结构：\n1. **核心摘要**（2-3 句话概括主旨）\n2. **关键要点**（3-5 条列表）\n3. **提取的待办事项 / 行动项**（如文中无明确待办，可注明暂无）"
	user := fmt.Sprintf("文档标题：%s\n\n正文内容：\n%s", p.Title, body)

	full, err := s.StreamText(ctx, "summary", "", "", sys, user, onDelta)
	if err != nil {
		return "", err
	}
	if save {
		trimmed := strings.TrimSpace(full)
		_, _ = s.pageSvc.UpdatePage(pageID, UpdatePageInput{Summary: &trimmed})
	}
	return full, nil
}

// AutofillDatabase runs AI generation for an ai_autofill column across rows.
func (s *AIService) AutofillDatabase(ctx context.Context, dbID, propID string, rowIDs []string) (int, error) {
	dbMeta, err := s.dbSvc.GetDatabase(dbID)
	if err != nil {
		return 0, err
	}
	var targetProp *models.PropertySchema
	propNames := make(map[string]string)
	for i := range dbMeta.Schema {
		propNames[dbMeta.Schema[i].ID] = dbMeta.Schema[i].Name
		if dbMeta.Schema[i].ID == propID {
			targetProp = &dbMeta.Schema[i]
		}
	}
	if targetProp == nil || targetProp.Type != "ai_autofill" {
		return 0, errors.New("target property is not an ai_autofill column")
	}

	rows, err := s.dbSvc.ListRows(dbID)
	if err != nil {
		return 0, err
	}
	rowFilter := make(map[string]bool)
	for _, rid := range rowIDs {
		trimmed := strings.TrimSpace(rid)
		if trimmed != "" {
			rowFilter[trimmed] = true
		}
	}

	rp, m, err := s.resolveTarget("autofill", "", "")
	if err != nil {
		return 0, err
	}

	updated := 0
	var rowErrs []error
	for _, row := range rows {
		if len(rowFilter) > 0 && !rowFilter[row.ID] {
			continue
		}
		if len(rowFilter) == 0 {
			if existingVal, ok := row.Properties[propID].(string); ok && strings.TrimSpace(existingVal) != "" {
				continue
			}
		}
		if ctxErr := ctx.Err(); ctxErr != nil {
			if len(rowErrs) > 0 {
				return updated, fmt.Errorf("已填充 %d 行，执行中断 (%v): %w", updated, ctxErr, rowErrs[0])
			}
			return updated, ctxErr
		}

		var ctxBuf strings.Builder
		ctxBuf.WriteString("记录标题: " + row.Title + "\n")
		for _, srcID := range targetProp.AISourcePropIDs {
			name := propNames[srcID]
			if name == "" {
				continue
			}
			if val, ok := row.Properties[srcID]; ok && val != nil {
				ctxBuf.WriteString(fmt.Sprintf("%s: %v\n", name, val))
			}
		}
		if strings.TrimSpace(row.PlainText) != "" {
			ctxBuf.WriteString("正文内容:\n" + truncateRunes(row.PlainText, 2500))
		}

		prompt := targetProp.AIPrompt
		if strings.TrimSpace(prompt) == "" {
			prompt = "请用 1-2 句简洁的中文总结该条目的核心内容。"
		}

		resp, err := s.callChat(ctx, rp, m, []LLMMessage{
			{Role: "system", Content: "你是多维数据库字段自动填充助手。只输出最终应填入单元格的精炼内容，不要添加多余前缀或解释。"},
			{Role: "user", Content: fmt.Sprintf("任务要求：%s\n\n数据上下文：\n%s", prompt, ctxBuf.String())},
		}, nil, nil)
		if err != nil {
			if ctx.Err() != nil {
				return updated, err
			}
			rowErrs = append(rowErrs, fmt.Errorf("记录「%s」生成失败: %w", row.Title, err))
			continue
		}

		val := strings.TrimSpace(resp.Content)
		if val == "" {
			rowErrs = append(rowErrs, fmt.Errorf("记录「%s」返回空内容", row.Title))
			continue
		}
		if _, err := s.dbSvc.UpdateRow(dbID, row.ID, nil, map[string]any{propID: val}); err != nil {
			rowErrs = append(rowErrs, fmt.Errorf("记录「%s」保存失败: %w", row.Title, err))
			continue
		}
		updated++
	}

	if len(rowErrs) > 0 {
		if updated == 0 {
			if len(rowErrs) == 1 {
				return 0, rowErrs[0]
			}
			return 0, fmt.Errorf("批量填充全部失败 (%d 行): %w", len(rowErrs), rowErrs[0])
		}
		return updated, fmt.Errorf("已填充 %d 行，另有 %d 行失败: %w", updated, len(rowErrs), rowErrs[0])
	}
	return updated, nil
}

func validateEmbeddingVector(vec []float32) error {
	if len(vec) == 0 {
		return errors.New("embedding vector is empty")
	}
	for _, v := range vec {
		f := float64(v)
		if math.IsNaN(f) || math.IsInf(f, 0) {
			return errors.New("embedding vector contains invalid NaN/Inf values")
		}
	}
	return nil
}

// ComputeEmbeddings satisfies search.EmbedFunc using the configured embedding model.
func (s *AIService) ComputeEmbeddings(ctx context.Context, texts []string) ([][]float32, string, error) {
	rp, m, err := s.resolveTarget("embedding", "", "")
	if err != nil {
		return nil, "", err
	}
	if len(texts) == 0 {
		return [][]float32{}, m, nil
	}
	embedCtx, cancel := withDefaultTimeout(ctx, 60*time.Second)
	defer cancel()

	switch rp.ProviderType {
	case "anthropic":
		return nil, "", errors.New("Anthropic 协议不支持向量 Embedding 接口，请选择 OpenAI 兼容或 Gemini 模型")
	case "gemini":
		return s.computeGeminiEmbeddings(embedCtx, rp, m, texts)
	default:
		return s.computeOpenAIEmbeddings(embedCtx, rp, m, texts)
	}
}

type thinkingCallbackKey struct{}

// WithThinkingCallback attaches an optional streaming reasoning/thinking callback to ctx.
func WithThinkingCallback(ctx context.Context, fn func(string) error) context.Context {
	if fn == nil {
		return ctx
	}
	return context.WithValue(ctx, thinkingCallbackKey{}, fn)
}

func getThinkingCallback(ctx context.Context) func(string) error {
	if ctx == nil {
		return nil
	}
	fn, _ := ctx.Value(thinkingCallbackKey{}).(func(string) error)
	return fn
}

func nonNilArgs(args map[string]any) map[string]any {
	if args == nil {
		return map[string]any{}
	}
	return args
}

func decodeToolArgs(raw string) (map[string]any, string) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return map[string]any{}, ""
	}
	var args map[string]any
	if err := json.Unmarshal([]byte(trimmed), &args); err != nil {
		return map[string]any{}, err.Error()
	}
	if args == nil {
		return map[string]any{}, "tool arguments must be a JSON object"
	}
	return args, ""
}

func (s *AIService) callChat(
	ctx context.Context,
	rp *rawProvider,
	model string,
	messages []LLMMessage,
	tools []LLMToolDef,
	onDelta func(string) error,
) (*LLMResponse, error) {
	timeout := 120 * time.Second
	if onDelta != nil {
		timeout = 300 * time.Second
	}
	callCtx, cancel := withDefaultTimeout(ctx, timeout)
	defer cancel()

	switch rp.ProviderType {
	case "anthropic":
		return s.callAnthropic(callCtx, rp, model, messages, tools, onDelta)
	case "gemini":
		return s.callGemini(callCtx, rp, model, messages, tools, onDelta)
	default:
		return s.callOpenAICompat(callCtx, rp, model, messages, tools, onDelta)
	}
}

// Prompt Templates CRUD
func (s *AIService) seedBuiltinPromptTemplates() {
	var count int
	if err := s.store.DB().QueryRow(`SELECT count(*) FROM ai_prompt_templates WHERE is_builtin = 1`).Scan(&count); err == nil && count > 0 {
		return
	}
	builtins := []struct {
		id, name, cat, icon, sys, usr string
		pos                           int
	}{
		{"pt_polish", "润色文字", "writing", "✨", "你是专业中文编辑，请润色用户选中的文字，使表达更流畅精准、逻辑清晰，保留原意。直接返回修改后的文本，不要加额外解释。", "请润色以下文本：\n\n{{selection}}", 1},
		{"pt_expand", "扩写内容", "writing", "📝", "你是内容创作助手，请根据用户选中的要点进行自然丰富的扩写与举例说明，保持原有语境。直接返回扩写结果。", "请扩写以下内容：\n\n{{selection}}", 2},
		{"pt_shorten", "精简压缩", "writing", "✂️", "你是资深文字编辑，请删去冗余词句，保留核心信息，输出更紧凑精炼的表达。直接返回精简后的文本。", "请精简以下内容：\n\n{{selection}}", 3},
		{"pt_fix", "纠错与语法修正", "writing", "🔍", "请检查并修正错别字、标点错误和语病，尽可能维持原文句式风格。直接返回修正后的文本。", "请检查并修正：\n\n{{selection}}", 4},
		{"pt_tone_pro", "转为专业正式语气", "writing", "💼", "请将文本改写为严谨、专业、适合工作汇报或商务沟通的语气。直接返回改写后的文本。", "请改写为专业语气：\n\n{{selection}}", 5},
		{"pt_tone_casual", "转为轻松自然语气", "writing", "☕", "请将文本改写为亲切、自然、通俗易懂的表达方式。直接返回改写后的文本。", "请改写为轻松语气：\n\n{{selection}}", 6},
		{"pt_to_en", "翻译为英文", "translate", "🌐", "你是专业双语译者，请将中文内容地道准确地翻译为英文。直接返回译文。", "Translate to English:\n\n{{selection}}", 7},
		{"pt_to_zh", "翻译为中文", "translate", "🇨🇳", "你是专业双语译者，请将文本地道流畅地翻译为简体中文。直接返回译文。", "请翻译为简体中文：\n\n{{selection}}", 8},
	}

	now := time.Now().UTC().Format(time.RFC3339)
	for _, b := range builtins {
		_, _ = s.store.DB().Exec(`
			INSERT OR IGNORE INTO ai_prompt_templates (id, name, category, icon, system_prompt, user_prompt_template, is_builtin, position, created_at)
			VALUES (?, ?, ?, ?, ?, ?, 1, ?, ?)`,
			b.id, b.name, b.cat, b.icon, b.sys, b.usr, b.pos, now)
	}
}

func (s *AIService) ListPromptTemplates() ([]models.AIPromptTemplate, error) {
	rows, err := s.store.DB().Query(`
		SELECT id, name, category, icon, system_prompt, user_prompt_template, is_builtin, position, created_at
		FROM ai_prompt_templates ORDER BY position ASC, created_at ASC`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var list []models.AIPromptTemplate
	for rows.Next() {
		var t models.AIPromptTemplate
		var isB int
		if err := rows.Scan(&t.ID, &t.Name, &t.Category, &t.Icon, &t.SystemPrompt, &t.UserPromptTemplate, &isB, &t.Position, &t.CreatedAt); err != nil {
			return nil, err
		}
		t.IsBuiltin = isB == 1
		list = append(list, t)
	}
	if list == nil {
		list = []models.AIPromptTemplate{}
	}
	return list, nil
}

func (s *AIService) CreatePromptTemplate(name, category, icon, systemPrompt, userPromptTemplate string) (*models.AIPromptTemplate, error) {
	if strings.TrimSpace(name) == "" || strings.TrimSpace(userPromptTemplate) == "" {
		return nil, errors.New("模板名称与用户 Prompt 不能为空")
	}
	if category == "" {
		category = "custom"
	}
	if icon == "" {
		icon = "⚡"
	}
	var maxPos sql.NullInt64
	_ = s.store.DB().QueryRow(`SELECT MAX(position) FROM ai_prompt_templates`).Scan(&maxPos)
	pos := 10
	if maxPos.Valid {
		pos = int(maxPos.Int64) + 1
	}
	id := uuid.NewString()
	now := time.Now().UTC().Format(time.RFC3339)
	_, err := s.store.DB().Exec(`
		INSERT INTO ai_prompt_templates (id, name, category, icon, system_prompt, user_prompt_template, is_builtin, position, created_at)
		VALUES (?, ?, ?, ?, ?, ?, 0, ?, ?)`,
		id, strings.TrimSpace(name), category, icon, systemPrompt, userPromptTemplate, pos, now)
	if err != nil {
		return nil, err
	}
	return &models.AIPromptTemplate{
		ID:                 id,
		Name:               strings.TrimSpace(name),
		Category:           category,
		Icon:               icon,
		SystemPrompt:       systemPrompt,
		UserPromptTemplate: userPromptTemplate,
		IsBuiltin:          false,
		Position:           pos,
		CreatedAt:          now,
	}, nil
}

func (s *AIService) DeletePromptTemplate(id string) error {
	res, err := s.store.DB().Exec(`DELETE FROM ai_prompt_templates WHERE id = ? AND is_builtin = 0`, id)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return errors.New("内置模板不可删除或模板不存在")
	}
	return nil
}
