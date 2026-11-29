package services

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"

	"github.com/google/uuid"
)

func buildAnthropicMessagesURL(baseURL string) string {
	clean := strings.TrimRight(strings.TrimSpace(baseURL), "/")
	lower := strings.ToLower(clean)
	if strings.HasSuffix(lower, "/messages") {
		return clean
	}
	if strings.HasSuffix(lower, "/v1") {
		return clean + "/messages"
	}
	return clean + "/v1/messages"
}

func anthropicModelEndpointCandidates(cleanBase string) []string {
	lower := strings.ToLower(cleanBase)
	if strings.HasSuffix(lower, "/messages") {
		cleanBase = strings.TrimRight(cleanBase[:len(cleanBase)-len("/messages")], "/")
		lower = strings.ToLower(cleanBase)
	}
	var primary string
	switch {
	case strings.HasSuffix(lower, "/models"):
		primary = cleanBase
	case strings.HasSuffix(lower, "/v1"):
		primary = cleanBase + "/models"
	default:
		primary = cleanBase + "/v1/models"
	}
	return []string{primary, cleanBase + "/models"}
}

func parseAnthropicJSON(
	raw []byte,
	onDelta func(string) error,
	onThinking func(string) error,
	secret string,
) (*LLMResponse, error) {
	var parsed struct {
		Type  string `json:"type"`
		Error *struct {
			Type    string `json:"type"`
			Message string `json:"message"`
		} `json:"error"`
		Content []struct {
			Type     string         `json:"type"`
			Text     string         `json:"text"`
			Thinking string         `json:"thinking"`
			ID       string         `json:"id"`
			Name     string         `json:"name"`
			Input    map[string]any `json:"input"`
		} `json:"content"`
	}
	if err := json.Unmarshal(raw, &parsed); err != nil {
		return nil, err
	}
	if parsed.Error != nil && strings.TrimSpace(parsed.Error.Message) != "" {
		return nil, fmt.Errorf("Anthropic API error: %s", redactSecrets(parsed.Error.Message, secret))
	}
	res := &LLMResponse{}
	var textBuf strings.Builder
	for _, b := range parsed.Content {
		switch b.Type {
		case "thinking":
			if b.Thinking != "" && onThinking != nil {
				if err := onThinking(b.Thinking); err != nil {
					return nil, err
				}
			}
		case "text":
			if b.Text != "" {
				textBuf.WriteString(b.Text)
				if onDelta != nil {
					if err := onDelta(b.Text); err != nil {
						return nil, err
					}
				}
			}
		case "tool_use":
			tcID := b.ID
			if tcID == "" {
				tcID = uuid.NewString()
			}
			res.ToolCalls = append(res.ToolCalls, LLMToolCall{
				ID:        tcID,
				Name:      b.Name,
				Arguments: nonNilArgs(b.Input),
			})
		}
	}
	res.Content = textBuf.String()
	return res, nil
}

func (s *AIService) callAnthropic(
	ctx context.Context,
	rp *rawProvider,
	model string,
	messages []LLMMessage,
	tools []LLMToolDef,
	onDelta func(string) error,
) (*LLMResponse, error) {
	endpoint := buildAnthropicMessagesURL(rp.BaseURL)

	type anthropicTurn struct {
		role   string
		blocks []map[string]any
	}
	var sysText string
	var turns []anthropicTurn
	appendBlocks := func(role string, blocks []map[string]any) {
		if len(blocks) == 0 {
			return
		}
		if len(turns) > 0 && turns[len(turns)-1].role == role {
			turns[len(turns)-1].blocks = append(turns[len(turns)-1].blocks, blocks...)
			return
		}
		turns = append(turns, anthropicTurn{role: role, blocks: blocks})
	}

	for _, m := range messages {
		if m.Role == "system" {
			if m.Content != "" {
				if sysText != "" {
					sysText += "\n"
				}
				sysText += m.Content
			}
			continue
		}
		if m.Role == "tool" {
			toolUseID := m.ToolCallID
			if toolUseID == "" {
				toolUseID = "tool_call"
			}
			appendBlocks("user", []map[string]any{{
				"type":        "tool_result",
				"tool_use_id": toolUseID,
				"content":     m.Content,
			}})
			continue
		}
		if m.Role == "assistant" && len(m.ToolCalls) > 0 {
			var blocks []map[string]any
			if m.Content != "" {
				blocks = append(blocks, map[string]any{"type": "text", "text": m.Content})
			}
			for _, tc := range m.ToolCalls {
				tcID := tc.ID
				if tcID == "" {
					tcID = uuid.NewString()
				}
				blocks = append(blocks, map[string]any{
					"type":  "tool_use",
					"id":    tcID,
					"name":  tc.Name,
					"input": nonNilArgs(tc.Arguments),
				})
			}
			appendBlocks("assistant", blocks)
			continue
		}
		role := "user"
		if m.Role == "assistant" {
			role = "assistant"
		}
		if m.Content != "" {
			appendBlocks(role, []map[string]any{{"type": "text", "text": m.Content}})
		}
	}
	for len(turns) > 0 && turns[0].role == "assistant" {
		turns = turns[1:]
	}
	if len(turns) == 0 {
		return nil, errors.New("Anthropic 请求缺少有效的用户消息")
	}
	apiMsgs := make([]map[string]any, 0, len(turns))
	for _, t := range turns {
		apiMsgs = append(apiMsgs, map[string]any{
			"role":    t.role,
			"content": t.blocks,
		})
	}

	payload := map[string]any{
		"model":      model,
		"max_tokens": 4096,
		"messages":   apiMsgs,
		"stream":     onDelta != nil,
	}
	if sysText != "" {
		payload["system"] = sysText
	}
	if len(tools) > 0 {
		var toolDefs []map[string]any
		for _, t := range tools {
			toolDefs = append(toolDefs, map[string]any{
				"name":         t.Name,
				"description":  t.Description,
				"input_schema": t.Parameters,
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
		req.Header.Set("x-api-key", rp.APIKey)
	}
	req.Header.Set("anthropic-version", "2023-06-01")

	resp, err := s.httpClient.Do(req)
	if err != nil {
		return nil, sanitizeAPIError(err, rp.APIKey)
	}
	defer resp.Body.Close()

	if resp.StatusCode >= 300 {
		return nil, fmt.Errorf("Anthropic API error (%d): %s", resp.StatusCode, readErrorBody(resp.Body, rp.APIKey))
	}

	onThinking := getThinkingCallback(ctx)
	if onDelta == nil || isJSONContentType(resp.Header.Get("Content-Type")) {
		raw, err := io.ReadAll(io.LimitReader(resp.Body, 16*1024*1024))
		if err != nil {
			return nil, sanitizeAPIError(err, rp.APIKey)
		}
		return parseAnthropicJSON(raw, onDelta, onThinking, rp.APIKey)
	}

	var textBuf strings.Builder
	activeTools := make(map[int]*LLMToolCall)
	var toolOrder []int

	sawData, fallbackJSON, err := scanSSEData(resp.Body, func(data string) error {
		var evt struct {
			Type  string `json:"type"`
			Index int    `json:"index"`
			Error *struct {
				Type    string `json:"type"`
				Message string `json:"message"`
			} `json:"error"`
			ContentBlock struct {
				Type string `json:"type"`
				ID   string `json:"id"`
				Name string `json:"name"`
			} `json:"content_block"`
			Delta struct {
				Type        string `json:"type"`
				Text        string `json:"text"`
				Thinking    string `json:"thinking"`
				PartialJSON string `json:"partial_json"`
			} `json:"delta"`
		}
		if err := json.Unmarshal([]byte(data), &evt); err != nil {
			return nil
		}
		if evt.Type == "error" || (evt.Error != nil && strings.TrimSpace(evt.Error.Message) != "") {
			errMsg := "streaming error"
			if evt.Error != nil && strings.TrimSpace(evt.Error.Message) != "" {
				errMsg = evt.Error.Message
			}
			return fmt.Errorf("Anthropic API error: %s", redactSecrets(errMsg, rp.APIKey))
		}
		switch evt.Type {
		case "content_block_start":
			if evt.ContentBlock.Type == "tool_use" {
				tcID := evt.ContentBlock.ID
				if tcID == "" {
					tcID = uuid.NewString()
				}
				activeTools[evt.Index] = &LLMToolCall{
					ID:   tcID,
					Name: evt.ContentBlock.Name,
				}
				toolOrder = append(toolOrder, evt.Index)
			}
		case "content_block_delta":
			if evt.Delta.Type == "text_delta" && evt.Delta.Text != "" {
				textBuf.WriteString(evt.Delta.Text)
				if err := onDelta(evt.Delta.Text); err != nil {
					return err
				}
			} else if evt.Delta.Type == "thinking_delta" && evt.Delta.Thinking != "" {
				if onThinking != nil {
					if err := onThinking(evt.Delta.Thinking); err != nil {
						return err
					}
				}
			} else if evt.Delta.Type == "input_json_delta" {
				if tc, ok := activeTools[evt.Index]; ok {
					tc.RawArgs += evt.Delta.PartialJSON
				}
			}
		}
		return nil
	})
	if err != nil {
		return nil, sanitizeAPIError(err, rp.APIKey)
	}
	if !sawData && len(fallbackJSON) > 0 {
		return parseAnthropicJSON(fallbackJSON, onDelta, onThinking, rp.APIKey)
	}
	res := &LLMResponse{Content: textBuf.String()}
	for _, idx := range toolOrder {
		tc := activeTools[idx]
		args, parseErr := decodeToolArgs(tc.RawArgs)
		tc.Arguments = args
		tc.ParseError = parseErr
		res.ToolCalls = append(res.ToolCalls, *tc)
	}
	return res, nil
}
