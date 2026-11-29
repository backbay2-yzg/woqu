package services

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"sort"
	"strings"
	"syscall"
	"time"
)

var blockedCloudMetadataAddrs = []netip.Addr{
	netip.MustParseAddr("169.254.169.254"), // AWS / GCP / Azure / Alibaba Cloud IMDS
	netip.MustParseAddr("169.254.170.2"),   // AWS ECS task metadata
	netip.MustParseAddr("fd00:ec2::254"),   // AWS IMDS IPv6
}

func isBlockedCloudMetadataHost(host string) bool {
	trimmed := strings.TrimSuffix(strings.ToLower(strings.TrimSpace(host)), ".")
	if trimmed == "" {
		return true
	}
	if trimmed == "metadata.google.internal" ||
		trimmed == "metadata.goog" ||
		strings.HasSuffix(trimmed, ".metadata.google.internal") {
		return true
	}
	if addr, err := netip.ParseAddr(trimmed); err == nil {
		return isBlockedCloudMetadataAddr(addr)
	}
	return false
}

func isBlockedCloudMetadataAddr(addr netip.Addr) bool {
	if !addr.IsValid() {
		return true
	}
	addr = addr.Unmap()
	for _, blocked := range blockedCloudMetadataAddrs {
		if addr == blocked {
			return true
		}
	}
	return false
}

func newHardenedAIHTTPClient() *http.Client {
	dialer := &net.Dialer{
		Timeout:   15 * time.Second,
		KeepAlive: 30 * time.Second,
		Control: func(network, address string, c syscall.RawConn) error {
			host, _, err := net.SplitHostPort(address)
			if err != nil {
				return err
			}
			addr, err := netip.ParseAddr(host)
			if err != nil {
				return err
			}
			if isBlockedCloudMetadataAddr(addr) {
				return errors.New("安全拦截：禁止访问云主机元数据地址")
			}
			return nil
		},
	}
	transport := &http.Transport{
		DialContext:           dialer.DialContext,
		TLSHandshakeTimeout:   15 * time.Second,
		ResponseHeaderTimeout: 60 * time.Second,
		IdleConnTimeout:       90 * time.Second,
	}
	return &http.Client{
		Transport: transport,
		CheckRedirect: func(req *http.Request, via []*http.Request) error {
			if len(via) >= 5 {
				return errors.New("too many redirects")
			}
			if (req.URL.Scheme != "http" && req.URL.Scheme != "https") || req.URL.Host == "" {
				return errors.New("invalid redirect scheme")
			}
			if isBlockedCloudMetadataHost(req.URL.Hostname()) {
				return errors.New("安全拦截：禁止重定向至云主机元数据地址")
			}
			if len(via) > 0 {
				prev := via[len(via)-1].URL
				if !strings.EqualFold(prev.Scheme, req.URL.Scheme) || !strings.EqualFold(prev.Host, req.URL.Host) {
					req.Header.Del("Authorization")
					req.Header.Del("x-api-key")
					req.Header.Del("x-goog-api-key")
				}
			}
			return nil
		},
	}
}

// validateProviderBaseURL validates that a provider base URL uses http or https with a valid host.
// Localhost, 127.0.0.1, and private LAN addresses remain allowed for Ollama and local providers,
// while cloud metadata service endpoints are blocked.
func validateProviderBaseURL(raw string) (string, error) {
	trimmed := strings.TrimRight(strings.TrimSpace(raw), "/")
	parsed, err := url.Parse(trimmed)
	if err != nil || (parsed.Scheme != "http" && parsed.Scheme != "https") || parsed.Host == "" || parsed.Hostname() == "" {
		return "", errors.New("无效的 Base URL，需以 http:// 或 https:// 开头")
	}
	if isBlockedCloudMetadataHost(parsed.Hostname()) {
		return "", errors.New("安全拦截：不允许将云主机元数据地址配置为 AI 接口")
	}
	return trimmed, nil
}

func withDefaultTimeout(ctx context.Context, d time.Duration) (context.Context, context.CancelFunc) {
	if d <= 0 {
		return ctx, func() {}
	}
	return context.WithTimeout(ctx, d)
}

func redactSecrets(text string, secrets ...string) string {
	out := text
	for _, sec := range secrets {
		if sec == "" {
			continue
		}
		out = strings.ReplaceAll(out, sec, "[REDACTED]")
		if escaped := url.QueryEscape(sec); escaped != "" && escaped != sec {
			out = strings.ReplaceAll(out, escaped, "[REDACTED]")
		}
	}
	return out
}

func sanitizeURLForError(rawURL string, secrets ...string) string {
	if u, err := url.Parse(rawURL); err == nil {
		q := u.Query()
		if q.Has("key") {
			q.Set("key", "[REDACTED]")
			u.RawQuery = q.Encode()
		}
		return redactSecrets(u.String(), secrets...)
	}
	return redactSecrets(rawURL, secrets...)
}

func sanitizeAPIError(err error, secrets ...string) error {
	if err == nil {
		return nil
	}
	var urlErr *url.Error
	if errors.As(err, &urlErr) && urlErr != nil {
		safeURL := sanitizeURLForError(urlErr.URL, secrets...)
		inner := urlErr.Err
		if inner != nil {
			redactedInner := redactSecrets(inner.Error(), secrets...)
			if redactedInner != inner.Error() {
				inner = errors.New(redactedInner)
			}
		}
		return &url.Error{
			Op:  urlErr.Op,
			URL: safeURL,
			Err: inner,
		}
	}
	msg := err.Error()
	redacted := redactSecrets(msg, secrets...)
	if redacted != msg {
		return errors.New(redacted)
	}
	return err
}

func readErrorBody(r io.Reader, secrets ...string) string {
	b, _ := io.ReadAll(io.LimitReader(r, 1*1024*1024))
	return truncateRunes(redactSecrets(strings.TrimSpace(string(b)), secrets...), 500)
}

func isJSONContentType(contentType string) bool {
	return strings.Contains(strings.ToLower(contentType), "application/json")
}

// scanSSEData reads SSE `data:` payloads from body, invoking onData for each event.
// If no `data:` line is seen and the buffered body looks like a JSON object, fallbackJSON is returned.
func scanSSEData(body io.Reader, onData func(data string) error) (sawData bool, fallbackJSON []byte, err error) {
	scanner := bufio.NewScanner(body)
	scanner.Buffer(make([]byte, 0, 64*1024), 2*1024*1024)
	var nonDataBuf strings.Builder

	for scanner.Scan() {
		rawLine := scanner.Text()
		line := strings.TrimSpace(rawLine)
		if !strings.HasPrefix(line, "data:") {
			if !sawData && nonDataBuf.Len() < 1024*1024 {
				nonDataBuf.WriteString(rawLine)
				nonDataBuf.WriteByte('\n')
			}
			continue
		}
		sawData = true
		data := strings.TrimSpace(strings.TrimPrefix(line, "data:"))
		if data == "" {
			continue
		}
		if data == "[DONE]" {
			break
		}
		if err := onData(data); err != nil {
			return sawData, nil, err
		}
	}
	if err := scanner.Err(); err != nil {
		return sawData, nil, err
	}
	if !sawData {
		trimmedRaw := strings.TrimSpace(nonDataBuf.String())
		if strings.HasPrefix(trimmedRaw, "{") {
			return false, []byte(trimmedRaw), nil
		}
	}
	return sawData, nil, nil
}

type modelEndpointCandidate struct {
	requestURL string
	displayURL string
}

func hasAPIVersionPath(u string) bool {
	lower := strings.ToLower(u)
	return strings.HasSuffix(lower, "/v1") ||
		strings.HasSuffix(lower, "/v2") ||
		strings.HasSuffix(lower, "/v3") ||
		strings.HasSuffix(lower, "/v4") ||
		strings.Contains(lower, "/v1/") ||
		strings.Contains(lower, "/v2/") ||
		strings.Contains(lower, "/v3/") ||
		strings.Contains(lower, "/v4/") ||
		strings.Contains(lower, "/compatible-mode/")
}

func buildModelEndpointCandidates(providerType, baseURL, apiKey string) []modelEndpointCandidate {
	_ = apiKey
	cleanBase := strings.TrimRight(strings.TrimSpace(baseURL), "/")
	var urls []string
	switch providerType {
	case "gemini":
		urls = geminiModelEndpointCandidates(cleanBase)
	case "anthropic":
		urls = anthropicModelEndpointCandidates(cleanBase)
	default:
		urls = openAIModelEndpointCandidates(cleanBase)
	}

	candidates := make([]modelEndpointCandidate, 0, len(urls))
	seen := make(map[string]struct{}, len(urls))
	for _, u := range urls {
		if _, exists := seen[u]; exists {
			continue
		}
		seen[u] = struct{}{}
		candidates = append(candidates, modelEndpointCandidate{
			displayURL: u,
			requestURL: u,
		})
	}
	return candidates
}

func parseRemoteModelsResponse(raw []byte, providerType string) ([]RemoteModelInfo, error) {
	trimmed := bytes.TrimSpace(raw)
	if len(trimmed) == 0 {
		return nil, errors.New("接口返回空响应")
	}

	var entries []json.RawMessage
	switch trimmed[0] {
	case '[':
		if err := json.Unmarshal(trimmed, &entries); err != nil {
			return nil, err
		}
	case '{':
		var obj map[string]json.RawMessage
		if err := json.Unmarshal(trimmed, &obj); err != nil {
			return nil, err
		}
		if rawData, ok := obj["data"]; ok && len(bytes.TrimSpace(rawData)) > 0 && string(bytes.TrimSpace(rawData)) != "null" {
			if err := json.Unmarshal(rawData, &entries); err != nil {
				return nil, err
			}
		} else if rawModels, ok := obj["models"]; ok && len(bytes.TrimSpace(rawModels)) > 0 && string(bytes.TrimSpace(rawModels)) != "null" {
			if err := json.Unmarshal(rawModels, &entries); err != nil {
				return nil, err
			}
		} else {
			return nil, errors.New("响应 JSON 中未包含 data 或 models 模型列表")
		}
	default:
		return nil, errors.New("响应内容不是有效的 JSON")
	}

	byID := make(map[string]RemoteModelInfo, len(entries))
	for _, entry := range entries {
		var strID string
		if err := json.Unmarshal(entry, &strID); err == nil {
			id := cleanRemoteModelID(strID, providerType)
			if id != "" {
				if _, exists := byID[id]; !exists {
					byID[id] = RemoteModelInfo{ID: id}
				}
			}
			continue
		}

		var item struct {
			ID          string `json:"id"`
			Name        string `json:"name"`
			Model       string `json:"model"`
			DisplayName string `json:"display_name"`
			CamelName   string `json:"displayName"`
			OwnedBy     string `json:"owned_by"`
		}
		if err := json.Unmarshal(entry, &item); err != nil {
			continue
		}
		rawID := item.ID
		if strings.TrimSpace(rawID) == "" {
			rawID = item.Model
		}
		if strings.TrimSpace(rawID) == "" {
			rawID = item.Name
		}
		id := cleanRemoteModelID(rawID, providerType)
		if id == "" {
			continue
		}
		disp := strings.TrimSpace(item.DisplayName)
		if disp == "" {
			disp = strings.TrimSpace(item.CamelName)
		}
		if disp == id {
			disp = ""
		}
		ownedBy := strings.TrimSpace(item.OwnedBy)
		if existing, exists := byID[id]; !exists {
			byID[id] = RemoteModelInfo{
				ID:          id,
				DisplayName: disp,
				OwnedBy:     ownedBy,
			}
		} else {
			if existing.DisplayName == "" && disp != "" {
				existing.DisplayName = disp
			}
			if existing.OwnedBy == "" && ownedBy != "" {
				existing.OwnedBy = ownedBy
			}
			byID[id] = existing
		}
	}

	out := make([]RemoteModelInfo, 0, len(byID))
	for _, item := range byID {
		out = append(out, item)
	}
	sort.Slice(out, func(i, j int) bool {
		li := strings.ToLower(out[i].ID)
		lj := strings.ToLower(out[j].ID)
		if li != lj {
			return li < lj
		}
		return out[i].ID < out[j].ID
	})
	return out, nil
}

func cleanRemoteModelID(raw, providerType string) string {
	id := strings.TrimSpace(raw)
	if providerType == "gemini" {
		id = strings.TrimPrefix(id, "models/")
	}
	return strings.TrimSpace(id)
}
