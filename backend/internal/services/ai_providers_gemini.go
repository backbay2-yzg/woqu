package services

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"

	"github.com/google/uuid"
)

func buildGeminiModelsBaseURL(baseURL string) string {
	clean := strings.TrimRight(strings.TrimSpace(baseURL), "/")
	lower := strings.ToLower(clean)
	switch {
	case strings.HasSuffix(lower, "/models"):
		return clean
	case strings.HasSuffix(lower, "/v1beta") || strings.HasSuffix(lower, "/v1"):
		return clean + "/models"
	default:
		return clean + "/v1beta/models"
	}
}

func cleanGeminiModelID(model string) string {
	return strings.TrimPrefix(strings.TrimSpace(model), "models/")
}

func geminiModelEndpointCandidates(cleanBase string) []string {
	return []string{buildGeminiModelsBaseURL(cleanBase)}
}

func (s *AIService) callGemini(
	ctx context.Context,
	rp *rawProvider,
	model string,
	messages []LLMMessage,
	tools []LLMToolDef,
	onDelta func(string) error,
) (*LLMResponse, error) {
	modelsBase := buildGeminiModelsBaseURL(rp.BaseURL)
	cleanModel := url.PathEscape(cleanGeminiModelID(model))
	action := "generateContent"
	if onDelta != nil {
		action = "streamGenerateContent?alt=sse"
	}
	endpoint := fmt.Sprintf("%s/%s:%s", modelsBase, cleanModel, action)

	callIDToName := make(map[string]string)
	for _, m := range messages {
		for _, tc := range m.ToolCalls {
			if tc.ID != "" && tc.Name != "" {
				callIDToName[tc.ID] = tc.Name
			}
		}
	}

	type geminiTurn struct {
		role  string
		parts []map[string]any
	}
	var sysParts []map[string]string
	var turns []geminiTurn
	appendParts := func(role string, parts []map[string]any) {
		if len(parts) == 0 {
			return
		}
		if len(turns) > 0 && turns[len(turns)-1].role == role {
			turns[len(turns)-1].parts = append(turns[len(turns)-1].parts, parts...)
			return
		}
		turns = append(turns, geminiTurn{role: role, parts: parts})
	}

	for _, m := range messages {
		if m.Role == "system" {
			if m.Content != "" {
				sysParts = append(sysParts, map[string]string{"text": m.Content})
			}
			continue
		}
		if m.Role == "tool" {
			fnName := callIDToName[m.ToolCallID]
			if fnName == "" {
				fnName = m.ToolCallID
			}
			appendParts("user", []map[string]any{{
				"functionResponse": map[string]any{
					"name":     fnName,
					"response": map[string]any{"result": m.Content},
				},
			}})
			continue
		}
		if m.Role == "assistant" && len(m.ToolCalls) > 0 {
			var parts []map[string]any
			if m.Content != "" {
				parts = append(parts, map[string]any{"text": m.Content})
			}
			for _, tc := range m.ToolCalls {
				parts = append(parts, map[string]any{
					"functionCall": map[string]any{
						"name": tc.Name,
						"args": nonNilArgs(tc.Arguments),
					},
				})
			}
			appendParts("model", parts)
			continue
		}
		role := "user"
		if m.Role == "assistant" {
			role = "model"
		}
		if m.Content != "" {
			appendParts(role, []map[string]any{{"text": m.Content}})
		}
	}

	contents := make([]map[string]any, 0, len(turns))
	for _, t := range turns {
		contents = append(contents, map[string]any{
			"role":  t.role,
			"parts": t.parts,
		})
	}

	payload := map[string]any{
		"contents": contents,
	}
	if len(sysParts) > 0 {
		payload["systemInstruction"] = map[string]any{"parts": sysParts}
	}
	if len(tools) > 0 {
		var funcDecls []map[string]any
		for _, t := range tools {
			funcDecls = append(funcDecls, map[string]any{
				"name":        t.Name,
				"description": t.Description,
				"parameters":  t.Parameters,
			})
		}
		payload["tools"] = []map[string]any{{"functionDeclarations": funcDecls}}
	}

	bodyBytes, _ := json.Marshal(payload)
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, bytes.NewReader(bodyBytes))
	if err != nil {
		return nil, sanitizeAPIError(err, rp.APIKey)
	}
	req.Header.Set("Content-Type", "application/json")
	if rp.APIKey != "" {
		req.Header.Set("x-goog-api-key", rp.APIKey)
	}

	resp, err := s.httpClient.Do(req)
	if err != nil {
		return nil, sanitizeAPIError(err, rp.APIKey)
	}
	defer resp.Body.Close()

	if resp.StatusCode >= 300 {
		return nil, fmt.Errorf("Gemini API error (%d): %s", resp.StatusCode, readErrorBody(resp.Body, rp.APIKey))
	}

	onThinking := getThinkingCallback(ctx)
	parseGeminiParts := func(raw []byte, emit bool, strictJSON bool) (string, []LLMToolCall, error) {
		var parsed struct {
			Error *struct {
				Message string `json:"message"`
			} `json:"error"`
			PromptFeedback *struct {
				BlockReason string `json:"blockReason"`
			} `json:"promptFeedback"`
			Candidates []struct {
				FinishReason string `json:"finishReason"`
				Content      struct {
					Parts []struct {
						Text         string `json:"text"`
						Thought      bool   `json:"thought"`
						FunctionCall *struct {
							Name string         `json:"name"`
							Args map[string]any `json:"args"`
						} `json:"functionCall"`
					} `json:"parts"`
				} `json:"content"`
			} `json:"candidates"`
		}
		if err := json.Unmarshal(raw, &parsed); err != nil {
			if strictJSON {
				return "", nil, err
			}
			return "", nil, nil
		}
		if parsed.Error != nil && strings.TrimSpace(parsed.Error.Message) != "" {
			return "", nil, fmt.Errorf("Gemini API error: %s", redactSecrets(parsed.Error.Message, rp.APIKey))
		}
		if len(parsed.Candidates) == 0 {
			if parsed.PromptFeedback != nil && parsed.PromptFeedback.BlockReason != "" {
				return "", nil, fmt.Errorf("Gemini 请求被安全策略拦截 (%s)", parsed.PromptFeedback.BlockReason)
			}
			return "", nil, nil
		}
		var txt strings.Builder
		var calls []LLMToolCall
		for _, pt := range parsed.Candidates[0].Content.Parts {
			if pt.Thought {
				if pt.Text != "" && emit && onThinking != nil {
					if err := onThinking(pt.Text); err != nil {
						return "", nil, err
					}
				}
				continue
			}
			if pt.Text != "" {
				txt.WriteString(pt.Text)
				if emit && onDelta != nil {
					if err := onDelta(pt.Text); err != nil {
						return "", nil, err
					}
				}
			}
			if pt.FunctionCall != nil {
				calls = append(calls, LLMToolCall{
					ID:        uuid.NewString(),
					Name:      pt.FunctionCall.Name,
					Arguments: nonNilArgs(pt.FunctionCall.Args),
				})
			}
		}
		return txt.String(), calls, nil
	}

	if onDelta == nil || isJSONContentType(resp.Header.Get("Content-Type")) {
		raw, err := io.ReadAll(io.LimitReader(resp.Body, 16*1024*1024))
		if err != nil {
			return nil, sanitizeAPIError(err, rp.APIKey)
		}
		txt, calls, err := parseGeminiParts(raw, onDelta != nil, true)
		if err != nil {
			return nil, err
		}
		return &LLMResponse{Content: txt, ToolCalls: calls}, nil
	}

	var full strings.Builder
	var allCalls []LLMToolCall
	sawData, fallbackJSON, err := scanSSEData(resp.Body, func(data string) error {
		txt, calls, err := parseGeminiParts([]byte(data), true, false)
		if err != nil {
			return err
		}
		full.WriteString(txt)
		allCalls = append(allCalls, calls...)
		return nil
	})
	if err != nil {
		return nil, sanitizeAPIError(err, rp.APIKey)
	}
	if !sawData && len(fallbackJSON) > 0 {
		txt, calls, err := parseGeminiParts(fallbackJSON, true, true)
		if err != nil {
			return nil, err
		}
		return &LLMResponse{Content: txt, ToolCalls: calls}, nil
	}
	return &LLMResponse{Content: full.String(), ToolCalls: allCalls}, nil
}

func (s *AIService) computeGeminiEmbeddings(ctx context.Context, rp *rawProvider, model string, texts []string) ([][]float32, string, error) {
	modelsBase := buildGeminiModelsBaseURL(rp.BaseURL)
	cleanModel := url.PathEscape(cleanGeminiModelID(model))
	vecs := make([][]float32, 0, len(texts))
	for _, t := range texts {
		rawEndpoint := fmt.Sprintf("%s/%s:embedContent", modelsBase, cleanModel)
		body, _ := json.Marshal(map[string]any{
			"content": map[string]any{
				"parts": []map[string]string{{"text": t}},
			},
		})
		req, err := http.NewRequestWithContext(ctx, http.MethodPost, rawEndpoint, bytes.NewReader(body))
		if err != nil {
			return nil, "", sanitizeAPIError(err, rp.APIKey)
		}
		req.Header.Set("Content-Type", "application/json")
		if rp.APIKey != "" {
			req.Header.Set("x-goog-api-key", rp.APIKey)
		}
		resp, err := s.httpClient.Do(req)
		if err != nil {
			return nil, "", sanitizeAPIError(err, rp.APIKey)
		}
		if resp.StatusCode >= 300 {
			errMsg := readErrorBody(resp.Body, rp.APIKey)
			_ = resp.Body.Close()
			return nil, "", fmt.Errorf("gemini embedding error (%d): %s", resp.StatusCode, errMsg)
		}
		respBytes, readErr := io.ReadAll(io.LimitReader(resp.Body, 16*1024*1024))
		_ = resp.Body.Close()
		if readErr != nil {
			return nil, "", sanitizeAPIError(readErr, rp.APIKey)
		}
		var parsed struct {
			Error *struct {
				Message string `json:"message"`
			} `json:"error"`
			Embedding struct {
				Values []float32 `json:"values"`
			} `json:"embedding"`
		}
		if err := json.Unmarshal(respBytes, &parsed); err != nil {
			return nil, "", err
		}
		if parsed.Error != nil && strings.TrimSpace(parsed.Error.Message) != "" {
			return nil, "", fmt.Errorf("gemini embedding error: %s", redactSecrets(parsed.Error.Message, rp.APIKey))
		}
		if err := validateEmbeddingVector(parsed.Embedding.Values); err != nil {
			return nil, "", err
		}
		vecs = append(vecs, parsed.Embedding.Values)
	}
	return vecs, model, nil
}
