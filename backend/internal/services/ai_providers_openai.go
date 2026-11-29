package services

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"

	"github.com/google/uuid"
)

func buildOpenAIEndpoint(baseURL, suffix string) string {
	clean := strings.TrimRight(strings.TrimSpace(baseURL), "/")
	lower := strings.ToLower(clean)
	for _, s := range []string{"/chat/completions", "/embeddings"} {
		if strings.HasSuffix(lower, s) {
			clean = strings.TrimRight(clean[:len(clean)-len(s)], "/")
			lower = strings.ToLower(clean)
			break
		}
	}
	if hasAPIVersionPath(clean) {
		return clean + suffix
	}
	return clean + "/v1" + suffix
}

func openAIModelEndpointCandidates(cleanBase string) []string {
	lower := strings.ToLower(cleanBase)
	if strings.HasSuffix(lower, "/chat/completions") {
		cleanBase = strings.TrimRight(cleanBase[:len(cleanBase)-len("/chat/completions")], "/")
		lower = strings.ToLower(cleanBase)
	}
	switch {
	case strings.HasSuffix(lower, "/models") || strings.HasSuffix(lower, "/model"):
		return []string{cleanBase}
	case hasAPIVersionPath(cleanBase):
		urls := []string{
			cleanBase + "/models",
			cleanBase + "/Model",
			cleanBase + "/model",
		}
		if strings.HasSuffix(lower, "/v1") {
			root := cleanBase[:len(cleanBase)-len("/v1")]
			urls = append(urls, root+"/api/tags")
		}
		return urls
	default:
		return []string{
			cleanBase + "/v1/models",
			cleanBase + "/models",
			cleanBase + "/v1/Model",
			cleanBase + "/Model",
			cleanBase + "/api/tags",
		}
	}
}

func parseOpenAIChatJSON(
	raw []byte,
	onDelta func(string) error,
	onThinking func(string) error,
	secret string,
) (*LLMResponse, error) {
	var parsed struct {
		Error *struct {
			Message string `json:"message"`
		} `json:"error"`
		Choices []struct {
			Message struct {
				Content          string `json:"content"`
				ReasoningContent string `json:"reasoning_content"`
				Reasoning        string `json:"reasoning"`
				ToolCalls        []struct {
					ID       string `json:"id"`
					Function struct {
						Name      string `json:"name"`
						Arguments string `json:"arguments"`
					} `json:"function"`
				} `json:"tool_calls"`
			} `json:"message"`
		} `json:"choices"`
	}
	if err := json.Unmarshal(raw, &parsed); err != nil {
		return nil, err
	}
	if parsed.Error != nil && strings.TrimSpace(parsed.Error.Message) != "" {
		return nil, fmt.Errorf("OpenAI API error: %s", redactSecrets(parsed.Error.Message, secret))
	}
	if len(parsed.Choices) == 0 {
		return &LLMResponse{}, nil
	}
	msg := parsed.Choices[0].Message
	thinking := msg.ReasoningContent
	if thinking == "" {
		thinking = msg.Reasoning
	}
	if thinking != "" && onThinking != nil {
		if err := onThinking(thinking); err != nil {
			return nil, err
		}
	}
	res := &LLMResponse{Content: msg.Content}
	for _, tc := range msg.ToolCalls {
		tcID := tc.ID
		if tcID == "" {
			tcID = uuid.NewString()
		}
		args, parseErr := decodeToolArgs(tc.Function.Arguments)
		res.ToolCalls = append(res.ToolCalls, LLMToolCall{
			ID:         tcID,
			Name:       tc.Function.Name,
			Arguments:  args,
			RawArgs:    tc.Function.Arguments,
			ParseError: parseErr,
		})
	}
	if onDelta != nil && res.Content != "" {
		if err := onDelta(res.Content); err != nil {
			return nil, err
		}
	}
	return res, nil
}

func (s *AIService) callOpenAICompat(
	ctx context.Context,
	rp *rawProvider,
	model string,
	messages []LLMMessage,
	tools []LLMToolDef,
	onDelta func(string) error,
) (*LLMResponse, error) {
	endpoint := buildOpenAIEndpoint(rp.BaseURL, "/chat/completions")

	var apiMsgs []map[string]any
	for _, m := range messages {
		msgMap := map[string]any{
			"role":    m.Role,
			"content": m.Content,
		}
		if len(m.ToolCalls) > 0 {
			var tcs []map[string]any
			for _, tc := range m.ToolCalls {
				argsBytes, _ := json.Marshal(nonNilArgs(tc.Arguments))
				tcs = append(tcs, map[string]any{
					"id":   tc.ID,
					"type": "function",
					"function": map[string]any{
						"name":      tc.Name,
						"arguments": string(argsBytes),
					},
				})
			}
			msgMap["tool_calls"] = tcs
		}
		if m.ToolCallID != "" {
			msgMap["tool_call_id"] = m.ToolCallID
		}
		apiMsgs = append(apiMsgs, msgMap)
	}

	payload := map[string]any{
		"model":    model,
		"messages": apiMsgs,
		"stream":   onDelta != nil,
	}
	if len(tools) > 0 {
		var toolDefs []map[string]any
		for _, t := range tools {
			toolDefs = append(toolDefs, map[string]any{
				"type": "function",
				"function": map[string]any{
					"name":        t.Name,
					"description": t.Description,
					"parameters":  t.Parameters,
				},
			})
		}
		payload["tools"] = toolDefs
	}

	bodyBytes, _ := json.Marshal(payload)
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, bytes.NewReader(bodyBytes))
	if err != nil {
		return nil, sanitizeAPIError(err, rp.APIKey)
	}
	req.Header.Set("Content-Type", "application/json")
	if rp.APIKey != "" {
		req.Header.Set("Authorization", "Bearer "+rp.APIKey)
	}

	resp, err := s.httpClient.Do(req)
	if err != nil {
		return nil, sanitizeAPIError(err, rp.APIKey)
	}
	defer resp.Body.Close()

	if resp.StatusCode >= 300 {
		return nil, fmt.Errorf("OpenAI API error (%d): %s", resp.StatusCode, readErrorBody(resp.Body, rp.APIKey))
	}

	onThinking := getThinkingCallback(ctx)
	if onDelta == nil || isJSONContentType(resp.Header.Get("Content-Type")) {
		raw, err := io.ReadAll(io.LimitReader(resp.Body, 16*1024*1024))
		if err != nil {
			return nil, sanitizeAPIError(err, rp.APIKey)
		}
		return parseOpenAIChatJSON(raw, onDelta, onThinking, rp.APIKey)
	}

	// Streaming SSE parse (also aggregates streamed tool_calls and thinking deltas cleanly)
	var contentBuf strings.Builder
	toolMap := make(map[int]*LLMToolCall)
	activeSlot := make(map[int]int)
	var toolOrder []int

	sawData, fallbackJSON, err := scanSSEData(resp.Body, func(data string) error {
		var chunk struct {
			Error *struct {
				Message string `json:"message"`
			} `json:"error"`
			Choices []struct {
				Delta struct {
					Content          string `json:"content"`
					ReasoningContent string `json:"reasoning_content"`
					Reasoning        string `json:"reasoning"`
					ToolCalls        []struct {
						Index    int    `json:"index"`
						ID       string `json:"id"`
						Function struct {
							Name      string `json:"name"`
							Arguments string `json:"arguments"`
						} `json:"function"`
					} `json:"tool_calls"`
				} `json:"delta"`
			} `json:"choices"`
		}
		if err := json.Unmarshal([]byte(data), &chunk); err != nil {
			return nil
		}
		if chunk.Error != nil && strings.TrimSpace(chunk.Error.Message) != "" {
			return fmt.Errorf("OpenAI API error: %s", redactSecrets(chunk.Error.Message, rp.APIKey))
		}
		if len(chunk.Choices) == 0 {
			return nil
		}
		delta := chunk.Choices[0].Delta
		thinking := delta.ReasoningContent
		if thinking == "" {
			thinking = delta.Reasoning
		}
		if thinking != "" && onThinking != nil {
			if err := onThinking(thinking); err != nil {
				return err
			}
		}
		if delta.Content != "" {
			contentBuf.WriteString(delta.Content)
			if err := onDelta(delta.Content); err != nil {
				return err
			}
		}
		for _, tc := range delta.ToolCalls {
			slot, hasSlot := activeSlot[tc.Index]
			if !hasSlot {
				slot = tc.Index
				activeSlot[tc.Index] = slot
			}
			entry, exists := toolMap[slot]
			if exists && tc.ID != "" && entry.ID != "" && tc.ID != entry.ID {
				nextSlot := len(toolMap) + 1000
				for {
					if _, taken := toolMap[nextSlot]; !taken {
						break
					}
					nextSlot++
				}
				slot = nextSlot
				activeSlot[tc.Index] = slot
				exists = false
			}
			if !exists {
				entry = &LLMToolCall{ID: tc.ID, Name: tc.Function.Name}
				toolMap[slot] = entry
				toolOrder = append(toolOrder, slot)
			}
			if tc.ID != "" {
				entry.ID = tc.ID
			}
			if tc.Function.Name != "" {
				entry.Name = tc.Function.Name
			}
			entry.RawArgs += tc.Function.Arguments
		}
		return nil
	})
	if err != nil {
		return nil, sanitizeAPIError(err, rp.APIKey)
	}
	if !sawData && len(fallbackJSON) > 0 {
		return parseOpenAIChatJSON(fallbackJSON, onDelta, onThinking, rp.APIKey)
	}

	res := &LLMResponse{Content: contentBuf.String()}
	for _, idx := range toolOrder {
		tc := toolMap[idx]
		if tc.ID == "" {
			tc.ID = uuid.NewString()
		}
		args, parseErr := decodeToolArgs(tc.RawArgs)
		tc.Arguments = args
		tc.ParseError = parseErr
		res.ToolCalls = append(res.ToolCalls, *tc)
	}
	return res, nil
}

func (s *AIService) computeOpenAIEmbeddings(ctx context.Context, rp *rawProvider, model string, texts []string) ([][]float32, string, error) {
	endpoint := buildOpenAIEndpoint(rp.BaseURL, "/embeddings")
	const batchSize = 16
	allVecs := make([][]float32, 0, len(texts))
	for start := 0; start < len(texts); start += batchSize {
		end := start + batchSize
		if end > len(texts) {
			end = len(texts)
		}
		batch := texts[start:end]
		body, _ := json.Marshal(map[string]any{
			"model": model,
			"input": batch,
		})
		req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, bytes.NewReader(body))
		if err != nil {
			return nil, "", sanitizeAPIError(err, rp.APIKey)
		}
		req.Header.Set("Content-Type", "application/json")
		if rp.APIKey != "" {
			req.Header.Set("Authorization", "Bearer "+rp.APIKey)
		}
		resp, err := s.httpClient.Do(req)
		if err != nil {
			return nil, "", sanitizeAPIError(err, rp.APIKey)
		}
		if resp.StatusCode >= 300 {
			errMsg := readErrorBody(resp.Body, rp.APIKey)
			_ = resp.Body.Close()
			return nil, "", fmt.Errorf("embedding error (%d): %s", resp.StatusCode, errMsg)
		}
		respBytes, readErr := io.ReadAll(io.LimitReader(resp.Body, 32*1024*1024))
		_ = resp.Body.Close()
		if readErr != nil {
			return nil, "", sanitizeAPIError(readErr, rp.APIKey)
		}
		var parsed struct {
			Error *struct {
				Message string `json:"message"`
			} `json:"error"`
			Data []struct {
				Index     int       `json:"index"`
				Embedding []float32 `json:"embedding"`
			} `json:"data"`
		}
		if err := json.Unmarshal(respBytes, &parsed); err != nil {
			return nil, "", err
		}
		if parsed.Error != nil && strings.TrimSpace(parsed.Error.Message) != "" {
			return nil, "", fmt.Errorf("embedding error: %s", redactSecrets(parsed.Error.Message, rp.APIKey))
		}
		if len(parsed.Data) != len(batch) {
			return nil, "", fmt.Errorf("embedding count mismatch: expected %d, got %d", len(batch), len(parsed.Data))
		}
		vecs := make([][]float32, len(batch))
		assigned := make([]bool, len(batch))
		for i, d := range parsed.Data {
			idx := d.Index
			if idx < 0 || idx >= len(vecs) || assigned[idx] {
				idx = 0
				for idx < len(vecs) && assigned[idx] {
					idx++
				}
				if i < len(vecs) && !assigned[i] {
					idx = i
				}
			}
			if idx < 0 || idx >= len(vecs) {
				continue
			}
			if err := validateEmbeddingVector(d.Embedding); err != nil {
				return nil, "", err
			}
			vecs[idx] = d.Embedding
			assigned[idx] = true
		}
		for i := range vecs {
			if !assigned[i] || len(vecs[i]) == 0 {
				return nil, "", fmt.Errorf("embedding response missing vector at index %d", i)
			}
		}
		allVecs = append(allVecs, vecs...)
	}
	return allVecs, model, nil
}
