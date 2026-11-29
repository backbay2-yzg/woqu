package services

import (
	"archive/zip"
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"math"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"

	"woqu/backend/internal/models"
)

func TestMultiProviderStreamingAndEmbeddings(t *testing.T) {
	store, cfg := setupTestEnv(t)
	verSvc := NewVersionService(store)
	linkSvc := NewLinkService(store)
	pageSvc := NewPageService(store, verSvc, linkSvc)
	dbSvc := NewDatabaseService(store, pageSvc)
	searchSvc := NewSearchService(store)
	aiSvc := NewAIService(store, cfg, pageSvc, dbSvc)
	searchSvc.SetEmbedFunc(aiSvc.ComputeEmbeddings)

	// 1. Mock OpenAI-compatible server (chat SSE + embeddings)
	openaiSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case strings.HasSuffix(r.URL.Path, "/chat/completions"):
			w.Header().Set("Content-Type", "text/event-stream")
			_, _ = fmt.Fprint(w, "data: {\"choices\":[{\"delta\":{\"content\":\"你好\"}}]}\n\n")
			_, _ = fmt.Fprint(w, "data: {\"choices\":[{\"delta\":{\"content\":\"世界\"}}]}\n\n")
			_, _ = fmt.Fprint(w, "data: [DONE]\n\n")
		case strings.HasSuffix(r.URL.Path, "/embeddings"):
			var req struct {
				Input []string `json:"input"`
			}
			_ = json.NewDecoder(r.Body).Decode(&req)
			type embItem struct {
				Index     int       `json:"index"`
				Embedding []float32 `json:"embedding"`
			}
			var items []embItem
			for i, txt := range req.Input {
				vec := []float32{0.1, 0.9, 0.0}
				if strings.Contains(txt, "Go") || strings.Contains(txt, "后端") {
					vec = []float32{0.95, 0.05, 0.0}
				}
				items = append(items, embItem{Index: i, Embedding: vec})
			}
			_ = json.NewEncoder(w).Encode(map[string]any{"data": items})
		}
	}))
	defer openaiSrv.Close()

	// 2. Mock Anthropic server
	anthropicSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		_, _ = fmt.Fprint(w, "data: {\"type\":\"content_block_delta\",\"index\":0,\"delta\":{\"type\":\"text_delta\",\"text\":\"Claude答复\"}}\n\n")
	}))
	defer anthropicSrv.Close()

	// 3. Mock Gemini server
	geminiSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		_, _ = fmt.Fprint(w, "data: {\"candidates\":[{\"content\":{\"parts\":[{\"text\":\"Gemini答复\"}]}}]}\n\n")
	}))
	defer geminiSrv.Close()

	key := "sk-test-secret-123456"
	pOpenAI, err := aiSvc.CreateProvider(UpsertProviderInput{
		Name:         "MockOpenAI",
		ProviderType: "openai_compatible",
		BaseURL:      openaiSrv.URL + "/v1",
		APIKey:       &key,
		Models:       []string{"gpt-4o-mini", "text-embedding-3-small"},
	})
	if err != nil {
		t.Fatal(err)
	}
	if pOpenAI.APIKeyMasked != "sk-****3456" {
		t.Fatalf("expected masked key, got %q", pOpenAI.APIKeyMasked)
	}

	pAnthropic, err := aiSvc.CreateProvider(UpsertProviderInput{
		Name:         "MockClaude",
		ProviderType: "anthropic",
		BaseURL:      anthropicSrv.URL,
		APIKey:       &key,
		Models:       []string{"claude-3-7-sonnet"},
	})
	if err != nil {
		t.Fatal(err)
	}
	pGemini, err := aiSvc.CreateProvider(UpsertProviderInput{
		Name:         "MockGemini",
		ProviderType: "gemini",
		BaseURL:      geminiSrv.URL,
		APIKey:       &key,
		Models:       []string{"gemini-2.5-flash"},
	})
	if err != nil {
		t.Fatal(err)
	}

	// Test streaming across all 3 providers
	var out1 string
	full, err := aiSvc.StreamText(context.Background(), "writing", pOpenAI.ID, "gpt-4o-mini", "", "hi", func(d string) error {
		out1 += d
		return nil
	})
	if err != nil || full != "你好世界" || out1 != "你好世界" {
		t.Fatalf("openai stream failed: full=%q out=%q err=%v", full, out1, err)
	}

	fullA, err := aiSvc.StreamText(context.Background(), "writing", pAnthropic.ID, "claude-3-7-sonnet", "", "hi", func(string) error { return nil })
	if err != nil || fullA != "Claude答复" {
		t.Fatalf("anthropic stream failed: %q err=%v", fullA, err)
	}

	fullG, err := aiSvc.StreamText(context.Background(), "writing", pGemini.ID, "gemini-2.5-flash", "", "hi", func(string) error { return nil })
	if err != nil || fullG != "Gemini答复" {
		t.Fatalf("gemini stream failed: %q err=%v", fullG, err)
	}

	// Wire embedding routing and verify vector hybrid search
	_ = aiSvc.SaveRouting(models.AIRouting{
		Chat:      &models.AIModelTarget{ProviderID: pOpenAI.ID, Model: "gpt-4o-mini"},
		Embedding: &models.AIModelTarget{ProviderID: pOpenAI.ID, Model: "text-embedding-3-small"},
	})

	p1, _ := pageSvc.CreatePage(CreatePageInput{
		Title:       "服务端指南",
		ContentJSON: MarkdownToTipTap("使用 Go 语言开发后端服务，结合 SQLite WAL 模式。"),
	})
	p2, _ := pageSvc.CreatePage(CreatePageInput{
		Title:       "美食记录",
		ContentJSON: MarkdownToTipTap("今天去吃了火锅和奶茶。"),
	})

	count, err := searchSvc.ReindexAllEmbeddings(context.Background())
	if err != nil || count < 2 {
		t.Fatalf("ReindexAllEmbeddings failed: count=%d err=%v", count, err)
	}

	hits, err := searchSvc.SearchPages(context.Background(), "后端", 5)
	if err != nil || len(hits) == 0 || hits[0].PageID != p1.ID {
		t.Fatalf("expected p1 (%s) ranked first, got %+v err=%v", p1.ID, hits, err)
	}
	_ = p2
}

func TestAIAgentReadAutoAndWriteConfirmation(t *testing.T) {
	store, cfg := setupTestEnv(t)
	verSvc := NewVersionService(store)
	linkSvc := NewLinkService(store)
	pageSvc := NewPageService(store, verSvc, linkSvc)
	dbSvc := NewDatabaseService(store, pageSvc)
	searchSvc := NewSearchService(store)
	aiSvc := NewAIService(store, cfg, pageSvc, dbSvc)
	agentSvc := NewAIAgentService(store, aiSvc, searchSvc, pageSvc, dbSvc, verSvc)

	existingPage, _ := pageSvc.CreatePage(CreatePageInput{
		Title:       "产品路线图",
		ContentJSON: MarkdownToTipTap("第一季度目标：完成核心编辑器开发。"),
	})

	var turn int32
	mockLLM := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		n := atomic.AddInt32(&turn, 1)
		w.Header().Set("Content-Type", "text/event-stream")
		if n == 1 {
			// Round 1: invoke read tool get_page_content
			argsJSON, _ := json.Marshal(map[string]any{"page_id": existingPage.ID})
			chunk := map[string]any{
				"choices": []map[string]any{{
					"delta": map[string]any{
						"tool_calls": []map[string]any{{
							"index": 0,
							"id":    "call_read_1",
							"function": map[string]any{
								"name":      "get_page_content",
								"arguments": string(argsJSON),
							},
						}},
					},
				}},
			}
			b, _ := json.Marshal(chunk)
			_, _ = fmt.Fprintf(w, "data: %s\n\ndata: [DONE]\n\n", string(b))
			return
		}
		// Round 2: propose write tool update_page_content (must NOT auto execute!)
		argsJSON, _ := json.Marshal(map[string]any{
			"page_id":          existingPage.ID,
			"markdown_content": "## 更新路线图\n\n- 完成 AI Agent 确认卡片机制",
		})
		chunk := map[string]any{
			"choices": []map[string]any{{
				"delta": map[string]any{
					"content": "我已读取原文档并为你准备好了更新方案：",
					"tool_calls": []map[string]any{{
						"index": 0,
						"id":    "call_write_1",
						"function": map[string]any{
							"name":      "update_page_content",
							"arguments": string(argsJSON),
						},
					}},
				},
			}},
		}
		b, _ := json.Marshal(chunk)
		_, _ = fmt.Fprintf(w, "data: %s\n\ndata: [DONE]\n\n", string(b))
	}))
	defer mockLLM.Close()

	key := "sk-agent"
	_, _ = aiSvc.CreateProvider(UpsertProviderInput{
		Name:         "AgentMock",
		ProviderType: "openai_compatible",
		BaseURL:      mockLLM.URL + "/v1",
		APIKey:       &key,
		Models:       []string{"gpt-4o"},
	})

	conv, err := agentSvc.CreateConversation("Agent测试", "all", nil)
	if err != nil {
		t.Fatal(err)
	}

	var events []string
	msg, err := agentSvc.SendMessageStream(context.Background(), conv.ID, "帮我优化产品路线图页面", "all", "", "", "", func(evt string, data any) error {
		events = append(events, evt)
		return nil
	})
	if err != nil {
		t.Fatalf("SendMessageStream failed: %v", err)
	}
	if len(msg.PendingActions) != 1 || msg.ActionStatus != "pending" {
		t.Fatalf("expected 1 pending action, got %+v", msg)
	}

	// Before confirmation, page content must remain untouched!
	beforeConfirm, _ := pageSvc.GetPage(existingPage.ID)
	if strings.Contains(beforeConfirm.PlainText, "确认卡片机制") {
		t.Fatal("write action executed before user confirmation!")
	}

	// Confirm the action
	updatedMsg, act, err := agentSvc.ConfirmAction(conv.ID, msg.ID, msg.PendingActions[0].ID)
	if err != nil {
		t.Fatalf("ConfirmAction failed: %v", err)
	}
	if act.Status != "executed" || updatedMsg.ActionStatus != "executed" {
		t.Fatalf("expected executed action status, got act=%+v msg=%+v", act, updatedMsg)
	}

	// Verify pre_ai version snapshot was created automatically!
	versions, _ := verSvc.ListVersions(existingPage.ID)
	foundPreAI := false
	for _, v := range versions {
		if v.Source == "pre_ai" {
			foundPreAI = true
		}
	}
	if !foundPreAI {
		t.Fatalf("expected pre_ai snapshot before agent write, got versions=%+v", versions)
	}

	afterConfirm, _ := pageSvc.GetPage(existingPage.ID)
	if !strings.Contains(afterConfirm.PlainText, "确认卡片机制") {
		t.Fatalf("expected page updated after confirmation, got %q", afterConfirm.PlainText)
	}
}

func TestTemplatesShareClipperAndNotionZipImport(t *testing.T) {
	store, cfg := setupTestEnv(t)
	cfg.AllowPrivateClip = true // Allow httptest localhost URL in unit test
	verSvc := NewVersionService(store)
	linkSvc := NewLinkService(store)
	pageSvc := NewPageService(store, verSvc, linkSvc)
	dbSvc := NewDatabaseService(store, pageSvc)
	aiSvc := NewAIService(store, cfg, pageSvc, dbSvc)
	tplSvc := NewTemplateService(store, pageSvc)
	shareSvc := NewShareService(store, pageSvc, dbSvc)
	clipSvc := NewClipperService(cfg, pageSvc, aiSvc)
	assetSvc := NewAssetService(store, cfg)
	ioSvc := NewIOService(pageSvc, dbSvc, assetSvc)

	// 1. Templates
	tpls, err := tplSvc.ListTemplates()
	if err != nil || len(tpls) < 5 {
		t.Fatalf("expected >=5 builtin templates, got %d err=%v", len(tpls), err)
	}
	fromTpl, err := tplSvc.InstantiateTemplate(tpls[0].ID, nil)
	if err != nil {
		t.Fatal(err)
	}

	// 2. Public Share with password protection
	sh, err := shareSvc.CreateOrUpdateShare(fromTpl.ID, "secret88", false, nil, true)
	if err != nil || !sh.HasPassword {
		t.Fatalf("CreateOrUpdateShare failed: %+v err=%v", sh, err)
	}
	locked, err := shareSvc.AccessPublicShare(sh.Token, "")
	if err != nil || !locked.NeedsPassword || locked.Page != nil {
		t.Fatalf("expected password challenge, got %+v err=%v", locked, err)
	}
	unlocked, err := shareSvc.AccessPublicShare(sh.Token, "secret88")
	if err != nil || unlocked.NeedsPassword || unlocked.Page == nil {
		t.Fatalf("expected unlocked share page, got %+v err=%v", unlocked, err)
	}

	// 3. Web Clipper + SSRF check
	cfg.AllowPrivateClip = false
	if _, err := clipSvc.ClipURL(context.Background(), "http://127.0.0.1:8080/secret", nil, false); err == nil {
		t.Fatal("expected SSRF block for 127.0.0.1 when AllowPrivateClip=false")
	}

	cfg.AllowPrivateClip = true
	articleSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		_, _ = fmt.Fprint(w, `<html><head><title>测试剪藏文章</title></head><body><article><h1>技术实践</h1><p>这是一段测试正文内容。</p></article></body></html>`)
	}))
	defer articleSrv.Close()
	clipRes, err := clipSvc.ClipURL(context.Background(), articleSrv.URL, nil, false)
	if err != nil || clipRes.Page.Title != "测试剪藏文章" {
		t.Fatalf("ClipURL failed: %+v err=%v", clipRes, err)
	}

	// 4. Notion Export Zip import (Markdown + CSV database)
	var zipBuf bytes.Buffer
	zw := zip.NewWriter(&zipBuf)
	f1, _ := zw.Create("工作区/项目说明 0123456789abcdef0123456789abcdef.md")
	_, _ = f1.Write([]byte("# 项目说明\n\n参考 [任务清单](任务清单%20abcdef0123456789abcdef0123456789.md)\n"))
	f2, _ := zw.Create("工作区/任务清单 abcdef0123456789abcdef0123456789.md")
	_, _ = f2.Write([]byte("# 任务清单\n\n- [ ] 第一项\n"))
	f3, _ := zw.Create("项目表格 fedcba9876543210fedcba9876543210.csv")
	_, _ = f3.Write([]byte("名称,状态\n任务A,进行中\n"))
	_ = zw.Close()

	impSum, err := ioSvc.ImportNotionZip(bytes.NewReader(zipBuf.Bytes()), int64(zipBuf.Len()), nil)
	if err != nil || impSum.PagesCreated < 2 || impSum.DatabasesCreated != 1 {
		t.Fatalf("ImportNotionZip failed: %+v err=%v", impSum, err)
	}
}

func TestUTF8BOMMarkdownImport(t *testing.T) {
	store, cfg := setupTestEnv(t)
	verSvc := NewVersionService(store)
	linkSvc := NewLinkService(store)
	pageSvc := NewPageService(store, verSvc, linkSvc)
	dbSvc := NewDatabaseService(store, pageSvc)
	assetSvc := NewAssetService(store, cfg)
	ioSvc := NewIOService(pageSvc, dbSvc, assetSvc)

	raw := "\ufeff# BOM标题\n\n正文内容"
	docRaw := MarkdownToTipTap(raw)
	var doc TipTapNode
	if err := json.Unmarshal(docRaw, &doc); err != nil {
		t.Fatalf("unmarshal TipTap JSON failed: %v", err)
	}
	if len(doc.Content) < 2 || doc.Content[0].Type != "heading" {
		t.Fatalf("expected first node to be heading, got %+v", doc.Content)
	}
	if lvl, _ := doc.Content[0].Attrs["level"].(float64); lvl != 1 {
		t.Fatalf("expected heading level 1, got %v", doc.Content[0].Attrs["level"])
	}
	if txt := ExtractPlainText(docRaw); !strings.HasPrefix(txt, "BOM标题") || strings.Contains(txt, "# BOM") {
		t.Fatalf("expected BOM heading without literal #, got %q", txt)
	}

	sum, err := ioSvc.ImportMarkdownFiles([]ImportedFile{
		{Filename: "bom-sample.md", Content: "\ufeff# BOM导入页\n\n测试正文"},
	}, nil)
	if err != nil || sum.PagesCreated != 1 || len(sum.PageIDs) != 1 {
		t.Fatalf("ImportMarkdownFiles with BOM failed: %+v err=%v", sum, err)
	}
	imported, err := pageSvc.GetPage(sum.PageIDs[0])
	if err != nil {
		t.Fatalf("GetPage failed: %v", err)
	}
	if imported.Title != "BOM导入页" {
		t.Fatalf("expected title %q, got %q", "BOM导入页", imported.Title)
	}
	if strings.Contains(imported.PlainText, "# BOM导入页") {
		t.Fatalf("unexpected literal # heading in plain text: %q", imported.PlainText)
	}
}

func TestFetchModelsMultiProtocolAndFallbacks(t *testing.T) {
	store, cfg := setupTestEnv(t)
	verSvc := NewVersionService(store)
	linkSvc := NewLinkService(store)
	pageSvc := NewPageService(store, verSvc, linkSvc)
	dbSvc := NewDatabaseService(store, pageSvc)
	aiSvc := NewAIService(store, cfg, pageSvc, dbSvc)

	// 1. OpenAI standard /v1/models with Bearer auth
	openaiSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1/models" {
			http.NotFound(w, r)
			return
		}
		if r.Header.Get("Authorization") != "Bearer sk-openai-test" {
			http.Error(w, "unauthorized", http.StatusUnauthorized)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{
			"data": []map[string]any{
				{"id": "gpt-4o", "owned_by": "openai"},
				{"id": "gpt-4o-mini", "owned_by": "openai"},
				{"id": "gpt-4o", "owned_by": "openai"},
			},
		})
	}))
	defer openaiSrv.Close()

	res1, err := aiSvc.FetchModels(context.Background(), FetchModelsInput{
		ProviderType: "openai_compatible",
		BaseURL:      openaiSrv.URL + "/v1",
		APIKey:       "sk-openai-test",
	})
	if err != nil {
		t.Fatalf("openai FetchModels failed: %v", err)
	}
	if len(res1.Models) != 2 || res1.Models[0] != "gpt-4o" || res1.Models[1] != "gpt-4o-mini" {
		t.Fatalf("unexpected openai models: %+v", res1)
	}

	// 2. Non-standard /v1/Model fallback when /v1/models returns 404
	customModelSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1/Model" {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{
			"data": []map[string]any{
				{"id": "workbuddy/auto"},
				{"id": "deepseek-v3"},
			},
		})
	}))
	defer customModelSrv.Close()

	res2, err := aiSvc.FetchModels(context.Background(), FetchModelsInput{
		ProviderType: "openai_compatible",
		BaseURL:      customModelSrv.URL + "/v1",
	})
	if err != nil {
		t.Fatalf("/v1/Model fallback failed: %v", err)
	}
	if !strings.HasSuffix(res2.Endpoint, "/v1/Model") || len(res2.Models) != 2 {
		t.Fatalf("expected /v1/Model endpoint and 2 models, got %+v", res2)
	}

	// 3. Ollama /api/tags fallback when /v1/models and /models return 404
	ollamaSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/tags" {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{
			"models": []map[string]any{
				{"name": "qwen2.5:7b", "model": "qwen2.5:7b"},
				{"name": "nomic-embed-text", "model": "nomic-embed-text"},
			},
		})
	}))
	defer ollamaSrv.Close()

	res3, err := aiSvc.FetchModels(context.Background(), FetchModelsInput{
		ProviderType: "openai_compatible",
		BaseURL:      ollamaSrv.URL + "/v1",
	})
	if err != nil {
		t.Fatalf("ollama /api/tags fallback failed: %v", err)
	}
	if !strings.HasSuffix(res3.Endpoint, "/api/tags") || len(res3.Models) != 2 {
		t.Fatalf("expected /api/tags endpoint and 2 models, got %+v", res3)
	}

	// 4. Anthropic /v1/models with x-api-key and anthropic-version headers + display_name
	anthropicSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1/models" {
			http.NotFound(w, r)
			return
		}
		if r.Header.Get("x-api-key") != "sk-ant-test" || r.Header.Get("anthropic-version") != "2023-06-01" {
			http.Error(w, "missing anthropic headers", http.StatusUnauthorized)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{
			"data": []map[string]any{
				{"id": "claude-3-7-sonnet-latest", "display_name": "Claude 3.7 Sonnet"},
			},
		})
	}))
	defer anthropicSrv.Close()

	res4, err := aiSvc.FetchModels(context.Background(), FetchModelsInput{
		ProviderType: "anthropic",
		BaseURL:      anthropicSrv.URL,
		APIKey:       "sk-ant-test",
	})
	if err != nil {
		t.Fatalf("anthropic FetchModels failed: %v", err)
	}
	if len(res4.Items) != 1 || res4.Items[0].DisplayName != "Claude 3.7 Sonnet" {
		t.Fatalf("unexpected anthropic items: %+v", res4.Items)
	}

	// 5. Gemini /v1beta/models strips models/ prefix and passes API key via x-goog-api-key header (not URL query)
	geminiSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1beta/models" || r.Header.Get("x-goog-api-key") != "AIzaSecretTestKey" || r.URL.Query().Get("key") != "" {
			http.Error(w, "forbidden", http.StatusForbidden)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{
			"models": []map[string]any{
				{"name": "models/gemini-2.5-flash", "displayName": "Gemini 2.5 Flash"},
				{"name": "models/text-embedding-004", "displayName": "Text Embedding 004"},
			},
		})
	}))
	defer geminiSrv.Close()

	res5, err := aiSvc.FetchModels(context.Background(), FetchModelsInput{
		ProviderType: "gemini",
		BaseURL:      geminiSrv.URL,
		APIKey:       "AIzaSecretTestKey",
	})
	if err != nil {
		t.Fatalf("gemini FetchModels failed: %v", err)
	}
	if strings.Contains(res5.Endpoint, "AIzaSecretTestKey") {
		t.Fatalf("API key leaked in Endpoint: %q", res5.Endpoint)
	}
	if len(res5.Models) != 2 || res5.Models[0] != "gemini-2.5-flash" || res5.Models[1] != "text-embedding-004" {
		t.Fatalf("expected stripped gemini model IDs, got %+v", res5.Models)
	}

	// 6. CreateProvider & UpdateProvider normalize models, preserve API key when omitted, and reuse stored key on FetchModels
	savedKey := "sk-openai-test"
	created, err := aiSvc.CreateProvider(UpsertProviderInput{
		Name:         "  MyOpenAI  ",
		ProviderType: "openai_compatible",
		BaseURL:      openaiSrv.URL + "/v1",
		APIKey:       &savedKey,
		Models:       []string{" gpt-4o ", "", "gpt-4o", "gpt-4o-mini "},
	})
	if err != nil {
		t.Fatalf("CreateProvider failed: %v", err)
	}
	if len(created.Models) != 2 || created.Models[0] != "gpt-4o" || created.Models[1] != "gpt-4o-mini" {
		t.Fatalf("expected normalized models, got %+v", created.Models)
	}

	// Reuse stored encrypted key via ProviderID when APIKey is empty
	resSaved, err := aiSvc.FetchModels(context.Background(), FetchModelsInput{
		ProviderID:   created.ID,
		ProviderType: "openai_compatible",
		BaseURL:      openaiSrv.URL + "/v1",
	})
	if err != nil || len(resSaved.Models) != 2 {
		t.Fatalf("FetchModels via saved ProviderID failed: %+v err=%v", resSaved, err)
	}

	// UpdateProvider with nil APIKey preserves encrypted key and normalizes models
	updated, err := aiSvc.UpdateProvider(created.ID, UpsertProviderInput{
		Name:   "MyOpenAI-Updated",
		Models: []string{" gpt-4o-mini ", "gpt-4o-mini", "gpt-4o"},
	})
	if err != nil {
		t.Fatalf("UpdateProvider failed: %v", err)
	}
	if !updated.HasAPIKey || updated.APIKeyMasked != created.APIKeyMasked {
		t.Fatalf("expected API key preserved on UpdateProvider when nil, got %+v", updated)
	}
	if len(updated.Models) != 2 || updated.Models[0] != "gpt-4o-mini" || updated.Models[1] != "gpt-4o" {
		t.Fatalf("expected normalized updated models, got %+v", updated.Models)
	}
}

func TestOpenAIReasoningAndNonStreamingFallback(t *testing.T) {
	store, cfg := setupTestEnv(t)
	verSvc := NewVersionService(store)
	linkSvc := NewLinkService(store)
	pageSvc := NewPageService(store, verSvc, linkSvc)
	dbSvc := NewDatabaseService(store, pageSvc)
	aiSvc := NewAIService(store, cfg, pageSvc, dbSvc)

	var mode string
	mockSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch mode {
		case "reasoning":
			w.Header().Set("Content-Type", "text/event-stream")
			_, _ = fmt.Fprint(w, "data: {\"choices\":[{\"delta\":{\"reasoning_content\":\"思考1\"}}]}\n\n")
			_, _ = fmt.Fprint(w, "data: {\"choices\":[{\"delta\":{\"reasoning\":\"思考2\"}}]}\n\n")
			_, _ = fmt.Fprint(w, "data: {\"choices\":[{\"delta\":{\"content\":\"最终回答\"}}]}\n\n")
			_, _ = fmt.Fprint(w, "data: [DONE]\n\n")
		case "json_fallback":
			w.Header().Set("Content-Type", "application/json")
			_ = json.NewEncoder(w).Encode(map[string]any{
				"choices": []map[string]any{{
					"message": map[string]any{"content": "非流式JSON结果"},
				}},
			})
		case "sse_error":
			w.Header().Set("Content-Type", "text/event-stream")
			_, _ = fmt.Fprint(w, "data: {\"error\":{\"message\":\"rate limit exceeded\"}}\n\n")
		}
	}))
	defer mockSrv.Close()

	key := "sk-test"
	prov, err := aiSvc.CreateProvider(UpsertProviderInput{
		Name:         "ReasoningMock",
		ProviderType: "openai_compatible",
		BaseURL:      mockSrv.URL + "/v1",
		APIKey:       &key,
		Models:       []string{"glm-test"},
	})
	if err != nil {
		t.Fatal(err)
	}

	// 1. reasoning_content / reasoning routes only to WithThinkingCallback and never pollutes final content
	mode = "reasoning"
	var thinkingOut, deltaOut string
	ctx := WithThinkingCallback(context.Background(), func(s string) error {
		thinkingOut += s
		return nil
	})
	full, err := aiSvc.StreamText(ctx, "writing", prov.ID, "glm-test", "", "hello", func(d string) error {
		deltaOut += d
		return nil
	})
	if err != nil {
		t.Fatalf("reasoning stream failed: %v", err)
	}
	if thinkingOut != "思考1思考2" {
		t.Fatalf("expected thinkingOut=%q, got %q", "思考1思考2", thinkingOut)
	}
	if full != "最终回答" || deltaOut != "最终回答" {
		t.Fatalf("reasoning leaked into content: full=%q delta=%q", full, deltaOut)
	}

	// 2. application/json fallback when stream=true
	mode = "json_fallback"
	var fallbackDelta string
	full2, err := aiSvc.StreamText(context.Background(), "writing", prov.ID, "glm-test", "", "hello", func(d string) error {
		fallbackDelta += d
		return nil
	})
	if err != nil || full2 != "非流式JSON结果" || fallbackDelta != "非流式JSON结果" {
		t.Fatalf("json fallback failed: full=%q delta=%q err=%v", full2, fallbackDelta, err)
	}

	// 3. SSE embedded error
	mode = "sse_error"
	_, err = aiSvc.StreamText(context.Background(), "writing", prov.ID, "glm-test", "", "hello", func(string) error { return nil })
	if err == nil || !strings.Contains(err.Error(), "rate limit exceeded") {
		t.Fatalf("expected SSE error propagated, got %v", err)
	}
}

func TestAgentCurrentPageContextInAllScope(t *testing.T) {
	store, cfg := setupTestEnv(t)
	verSvc := NewVersionService(store)
	linkSvc := NewLinkService(store)
	pageSvc := NewPageService(store, verSvc, linkSvc)
	dbSvc := NewDatabaseService(store, pageSvc)
	searchSvc := NewSearchService(store)
	aiSvc := NewAIService(store, cfg, pageSvc, dbSvc)
	agentSvc := NewAIAgentService(store, aiSvc, searchSvc, pageSvc, dbSvc, verSvc)

	curPage, err := pageSvc.CreatePage(CreatePageInput{
		Title:       "当前聚焦文档",
		ContentJSON: MarkdownToTipTap("这是当前页面独特内容：AlphaBetaGamma。"),
	})
	if err != nil {
		t.Fatal(err)
	}

	var seenSystemPrompt string
	mockLLM := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var body struct {
			Messages []struct {
				Role    string `json:"role"`
				Content string `json:"content"`
			} `json:"messages"`
		}
		_ = json.NewDecoder(r.Body).Decode(&body)
		for _, m := range body.Messages {
			if m.Role == "system" {
				seenSystemPrompt = m.Content
			}
		}
		w.Header().Set("Content-Type", "text/event-stream")
		_, _ = fmt.Fprint(w, "data: {\"choices\":[{\"delta\":{\"content\":\"总结完成 [1]\"}}]}\n\n")
		_, _ = fmt.Fprint(w, "data: [DONE]\n\n")
	}))
	defer mockLLM.Close()

	key := "sk-agent-ctx"
	_, _ = aiSvc.CreateProvider(UpsertProviderInput{
		Name:         "AgentCtxMock",
		ProviderType: "openai_compatible",
		BaseURL:      mockLLM.URL + "/v1",
		APIKey:       &key,
		Models:       []string{"gpt-4o"},
	})

	conv, err := agentSvc.CreateConversation("新对话", "all", &curPage.ID)
	if err != nil {
		t.Fatal(err)
	}

	var toolLabels []string
	var emittedCits []models.Citation
	msg, err := agentSvc.SendMessageStream(context.Background(), conv.ID, "请总结一下", "all", curPage.ID, "", "", func(evt string, data any) error {
		if evt == "tool_status" {
			if m, ok := data.(map[string]string); ok {
				toolLabels = append(toolLabels, m["label"])
			}
		}
		if evt == "citations" {
			if cits, ok := data.([]models.Citation); ok {
				emittedCits = cits
			}
		}
		return nil
	})
	if err != nil {
		t.Fatalf("SendMessageStream failed: %v", err)
	}
	if !strings.Contains(seenSystemPrompt, curPage.ID) || !strings.Contains(seenSystemPrompt, "AlphaBetaGamma") {
		t.Fatalf("expected current page ID and excerpt in system prompt even when scope=all, got: %q", seenSystemPrompt)
	}
	if len(toolLabels) < 2 {
		t.Fatalf("expected immediate tool_status events (RAG + LLM), got %+v", toolLabels)
	}
	if len(emittedCits) == 0 || emittedCits[0].PageID != curPage.ID {
		t.Fatalf("expected fallback citation for current page, got %+v", emittedCits)
	}
	if msg.Content != "总结完成 [1]" {
		t.Fatalf("unexpected msg content: %q", msg.Content)
	}
}

func TestAPIKeyRedactionProviderValidationAndRoutingCleanup(t *testing.T) {
	store, cfg := setupTestEnv(t)
	verSvc := NewVersionService(store)
	linkSvc := NewLinkService(store)
	pageSvc := NewPageService(store, verSvc, linkSvc)
	dbSvc := NewDatabaseService(store, pageSvc)
	aiSvc := NewAIService(store, cfg, pageSvc, dbSvc)

	// Validation rejects bad schemes and bad provider types while allowing localhost/127.0.0.1
	if _, err := aiSvc.CreateProvider(UpsertProviderInput{
		Name:         "BadScheme",
		ProviderType: "openai_compatible",
		BaseURL:      "ftp://127.0.0.1:11434",
		Models:       []string{"qwen2.5"},
	}); err == nil {
		t.Fatal("expected error for non-http/https scheme")
	}
	if _, err := aiSvc.CreateProvider(UpsertProviderInput{
		Name:         "BadType",
		ProviderType: "unknown_proto",
		BaseURL:      "http://127.0.0.1:11434/v1",
		Models:       []string{"qwen2.5"},
	}); err == nil {
		t.Fatal("expected error for unsupported provider_type")
	}

	// Closed local server to trigger *url.Error without external network
	closedSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {}))
	closedURL := closedSrv.URL
	closedSrv.Close()

	secretGemKey := "AIzaSuperSecretPlaintext987654"
	gemProv, err := aiSvc.CreateProvider(UpsertProviderInput{
		Name:         "GeminiErrLeakTest",
		ProviderType: "gemini",
		BaseURL:      closedURL + "/v1beta",
		APIKey:       &secretGemKey,
		Models:       []string{"gemini-2.5-flash", "text-embedding-004"},
	})
	if err != nil {
		t.Fatal(err)
	}

	// Verify connection error in StreamText does NOT leak plaintext API key
	_, err = aiSvc.StreamText(context.Background(), "chat", gemProv.ID, "gemini-2.5-flash", "", "hi", nil)
	if err == nil {
		t.Fatal("expected connection error against closed server")
	}
	if strings.Contains(err.Error(), secretGemKey) {
		t.Fatalf("plaintext Gemini API key leaked in StreamText error: %v", err)
	}

	// Verify connection error in ComputeEmbeddings does NOT leak plaintext API key
	_ = aiSvc.SaveRouting(models.AIRouting{
		Embedding: &models.AIModelTarget{ProviderID: gemProv.ID, Model: "text-embedding-004"},
	})
	_, _, err = aiSvc.ComputeEmbeddings(context.Background(), []string{"hello"})
	if err == nil {
		t.Fatal("expected connection error in ComputeEmbeddings")
	}
	if strings.Contains(err.Error(), secretGemKey) {
		t.Fatalf("plaintext Gemini API key leaked in ComputeEmbeddings error: %v", err)
	}

	// Verify HTTP error body echoing key is also redacted
	echoErrSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Error(w, "invalid key: "+secretGemKey, http.StatusUnauthorized)
	}))
	defer echoErrSrv.Close()

	_, err = aiSvc.FetchModels(context.Background(), FetchModelsInput{
		ProviderType: "gemini",
		BaseURL:      echoErrSrv.URL,
		APIKey:       secretGemKey,
	})
	if err == nil {
		t.Fatal("expected 401 error from FetchModels")
	}
	if strings.Contains(err.Error(), secretGemKey) {
		t.Fatalf("plaintext API key leaked in FetchModels error body: %v", err)
	}

	// Passing masked placeholder on UpdateProvider must NOT overwrite encrypted secret
	masked := gemProv.APIKeyMasked
	updated, err := aiSvc.UpdateProvider(gemProv.ID, UpsertProviderInput{
		BaseURL: echoErrSrv.URL,
		APIKey:  &masked,
		Models:  []string{"gemini-2.5-pro"},
	})
	if err != nil {
		t.Fatal(err)
	}
	if !updated.HasAPIKey || updated.APIKeyMasked != gemProv.APIKeyMasked {
		t.Fatalf("expected encrypted key preserved when masked placeholder passed, got %+v", updated)
	}
	rawProv, err := aiSvc.getRawProvider(gemProv.ID)
	if err != nil || rawProv.APIKey != secretGemKey {
		t.Fatalf("expected decrypted key %q preserved, got %q err=%v", secretGemKey, rawProv.APIKey, err)
	}
	// Routing model was synced when removed from models list
	rt := aiSvc.GetRouting()
	if rt.Embedding == nil || rt.Embedding.Model != "gemini-2.5-pro" {
		t.Fatalf("expected embedding routing updated to surviving model, got %+v", rt.Embedding)
	}

	// DeleteProvider cleans up routing references
	if err := aiSvc.DeleteProvider(gemProv.ID); err != nil {
		t.Fatal(err)
	}
	rtAfter := aiSvc.GetRouting()
	if rtAfter.Chat != nil || rtAfter.Embedding != nil {
		t.Fatalf("expected routing cleaned up after DeleteProvider, got %+v", rtAfter)
	}
}

func TestMultiProtocolNormalizationAnthropicMultiToolAndEmbeddingsEdgeCases(t *testing.T) {
	store, cfg := setupTestEnv(t)
	verSvc := NewVersionService(store)
	linkSvc := NewLinkService(store)
	pageSvc := NewPageService(store, verSvc, linkSvc)
	dbSvc := NewDatabaseService(store, pageSvc)
	aiSvc := NewAIService(store, cfg, pageSvc, dbSvc)

	// 1. Anthropic: merges consecutive tool messages into one user turn, handles SSE error event & JSON fallback
	var anthropicMode string
	var seenAnthropicRoles []string
	anthropicSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1/messages" {
			http.NotFound(w, r)
			return
		}
		var reqBody struct {
			Messages []struct {
				Role    string          `json:"role"`
				Content json.RawMessage `json:"content"`
			} `json:"messages"`
		}
		_ = json.NewDecoder(r.Body).Decode(&reqBody)
		seenAnthropicRoles = nil
		for _, m := range reqBody.Messages {
			seenAnthropicRoles = append(seenAnthropicRoles, m.Role)
		}

		switch anthropicMode {
		case "sse_error":
			w.Header().Set("Content-Type", "text/event-stream")
			_, _ = fmt.Fprint(w, "event: error\ndata: {\"type\":\"error\",\"error\":{\"type\":\"overloaded_error\",\"message\":\"Anthropic overloaded\"}}\n\n")
		case "json_fallback":
			w.Header().Set("Content-Type", "application/json")
			_ = json.NewEncoder(w).Encode(map[string]any{
				"content": []map[string]any{
					{"type": "thinking", "thinking": "内部推演"},
					{"type": "text", "text": "JSON回退回复"},
				},
			})
		default:
			w.Header().Set("Content-Type", "text/event-stream")
			_, _ = fmt.Fprint(w, "data: {\"type\":\"content_block_delta\",\"index\":0,\"delta\":{\"type\":\"text_delta\",\"text\":\"合并成功\"}}\n\n")
		}
	}))
	defer anthropicSrv.Close()

	key := "sk-ant-12345678"
	antProv, err := aiSvc.CreateProvider(UpsertProviderInput{
		Name:         "AnthropicTest",
		ProviderType: "anthropic",
		BaseURL:      anthropicSrv.URL + "/v1",
		APIKey:       &key,
		Models:       []string{"claude-3-7-sonnet"},
	})
	if err != nil {
		t.Fatal(err)
	}

	rawAnt, err := aiSvc.getRawProvider(antProv.ID)
	if err != nil {
		t.Fatal(err)
	}
	// Send consecutive tool messages: must be merged into single user role for Anthropic
	resp, err := aiSvc.callChat(context.Background(), rawAnt, "claude-3-7-sonnet", []LLMMessage{
		{Role: "user", Content: "查两个页面"},
		{Role: "assistant", ToolCalls: []LLMToolCall{
			{ID: "t1", Name: "list_pages", Arguments: nil},
			{ID: "t2", Name: "get_page_content", Arguments: map[string]any{"page_id": "p1"}},
		}},
		{Role: "tool", ToolCallID: "t1", Content: "res1"},
		{Role: "tool", ToolCallID: "t2", Content: "res2"},
	}, nil, func(string) error { return nil })
	if err != nil || resp.Content != "合并成功" {
		t.Fatalf("anthropic multi-tool call failed: resp=%+v err=%v", resp, err)
	}
	if len(seenAnthropicRoles) != 3 || seenAnthropicRoles[0] != "user" || seenAnthropicRoles[1] != "assistant" || seenAnthropicRoles[2] != "user" {
		t.Fatalf("expected strictly alternating [user assistant user], got %v", seenAnthropicRoles)
	}

	anthropicMode = "sse_error"
	_, err = aiSvc.StreamText(context.Background(), "chat", antProv.ID, "claude-3-7-sonnet", "", "hi", func(string) error { return nil })
	if err == nil || !strings.Contains(err.Error(), "Anthropic overloaded") {
		t.Fatalf("expected Anthropic SSE error propagated, got %v", err)
	}

	anthropicMode = "json_fallback"
	var gotThinking, gotDelta string
	ctxThink := WithThinkingCallback(context.Background(), func(s string) error { gotThinking += s; return nil })
	fullAnt, err := aiSvc.StreamText(ctxThink, "chat", antProv.ID, "claude-3-7-sonnet", "", "hi", func(s string) error { gotDelta += s; return nil })
	if err != nil || fullAnt != "JSON回退回复" || gotDelta != "JSON回退回复" || gotThinking != "内部推演" {
		t.Fatalf("anthropic json fallback failed: full=%q delta=%q thinking=%q err=%v", fullAnt, gotDelta, gotThinking, err)
	}

	// Anthropic rejected for embeddings
	_ = aiSvc.SaveRouting(models.AIRouting{Embedding: &models.AIModelTarget{ProviderID: antProv.ID, Model: "claude-3-7-sonnet"}})
	if _, _, err := aiSvc.ComputeEmbeddings(context.Background(), []string{"hello"}); err == nil {
		t.Fatal("expected error when using Anthropic for embeddings")
	}

	// 2. Gemini /v1beta URL normalization (no double /v1beta/v1beta) + tool_call_id -> name mapping + promptFeedback block
	var geminiPaths []string
	var geminiBlockMode bool
	var seenFnRespName string
	geminiSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		geminiPaths = append(geminiPaths, r.URL.Path)
		if geminiBlockMode {
			w.Header().Set("Content-Type", "application/json")
			_ = json.NewEncoder(w).Encode(map[string]any{
				"promptFeedback": map[string]any{"blockReason": "SAFETY"},
			})
			return
		}
		if strings.HasSuffix(r.URL.Path, ":embedContent") {
			w.Header().Set("Content-Type", "application/json")
			_ = json.NewEncoder(w).Encode(map[string]any{
				"embedding": map[string]any{"values": []float32{0.5, 0.5}},
			})
			return
		}
		var reqBody struct {
			Contents []struct {
				Role  string `json:"role"`
				Parts []struct {
					FunctionResponse *struct {
						Name string `json:"name"`
					} `json:"functionResponse"`
				} `json:"parts"`
			} `json:"contents"`
		}
		_ = json.NewDecoder(r.Body).Decode(&reqBody)
		for _, c := range reqBody.Contents {
			for _, pt := range c.Parts {
				if pt.FunctionResponse != nil {
					seenFnRespName = pt.FunctionResponse.Name
				}
			}
		}
		w.Header().Set("Content-Type", "text/event-stream")
		_, _ = fmt.Fprint(w, "data: {\"candidates\":[{\"content\":{\"parts\":[{\"text\":\"Gemini规范路径正常\"}]}}]}\n\ndata: [DONE]\n\n")
	}))
	defer geminiSrv.Close()

	gemProv, err := aiSvc.CreateProvider(UpsertProviderInput{
		Name:         "GeminiV1Beta",
		ProviderType: "gemini",
		BaseURL:      geminiSrv.URL + "/v1beta",
		APIKey:       &key,
		Models:       []string{"models/gemini-2.5-flash", "text-embedding-004"},
	})
	if err != nil {
		t.Fatal(err)
	}
	rawGem, _ := aiSvc.getRawProvider(gemProv.ID)
	gemResp, err := aiSvc.callChat(context.Background(), rawGem, "models/gemini-2.5-flash", []LLMMessage{
		{Role: "user", Content: "查"},
		{Role: "assistant", ToolCalls: []LLMToolCall{{ID: "call_openai_99", Name: "search_knowledge_base", Arguments: map[string]any{"query": "x"}}}},
		{Role: "tool", ToolCallID: "call_openai_99", Content: "ok"},
	}, nil, func(string) error { return nil })
	if err != nil || gemResp.Content != "Gemini规范路径正常" {
		t.Fatalf("gemini v1beta normalized chat failed: resp=%+v err=%v", gemResp, err)
	}
	if seenFnRespName != "search_knowledge_base" {
		t.Fatalf("expected Gemini functionResponse.name mapped from callID to tool name, got %q", seenFnRespName)
	}
	if len(geminiPaths) == 0 || geminiPaths[0] != "/v1beta/models/gemini-2.5-flash:streamGenerateContent" {
		t.Fatalf("unexpected Gemini path: %v", geminiPaths)
	}

	_ = aiSvc.SaveRouting(models.AIRouting{Embedding: &models.AIModelTarget{ProviderID: gemProv.ID, Model: "text-embedding-004"}})
	vecs, _, err := aiSvc.ComputeEmbeddings(context.Background(), []string{"test"})
	if err != nil || len(vecs) != 1 || len(vecs[0]) != 2 {
		t.Fatalf("gemini /v1beta embedding failed: vecs=%v err=%v", vecs, err)
	}

	geminiBlockMode = true
	if _, err := aiSvc.StreamText(context.Background(), "chat", gemProv.ID, "gemini-2.5-flash", "", "hi", func(string) error { return nil }); err == nil || !strings.Contains(err.Error(), "SAFETY") {
		t.Fatalf("expected SAFETY block reason error, got %v", err)
	}

	// 3. OpenAI /v3 endpoint normalization & text/plain JSON fallback & invalid NaN embedding guard
	var seenV3Paths []string
	var returnNaNEmbedding bool
	v3Srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		seenV3Paths = append(seenV3Paths, r.URL.Path)
		if strings.HasSuffix(r.URL.Path, "/embeddings") {
			w.Header().Set("Content-Type", "application/json")
			if returnNaNEmbedding {
				// Return JSON string or NaN-producing empty vector / mismatch
				_, _ = fmt.Fprint(w, `{"data":[{"index":0,"embedding":[]}]}`)
				return
			}
			// Both items have index: 0 (common local embedding server quirk)
			_, _ = fmt.Fprint(w, `{"data":[{"index":0,"embedding":[1,0]},{"index":0,"embedding":[0,1]}]}`)
			return
		}
		// Plain JSON without application/json Content-Type when stream=true
		w.Header().Set("Content-Type", "text/plain; charset=utf-8")
		_, _ = fmt.Fprint(w, `{"choices":[{"message":{"content":"v3纯JSON回退"}}]}`)
	}))
	defer v3Srv.Close()

	v3Prov, err := aiSvc.CreateProvider(UpsertProviderInput{
		Name:         "ArkV3",
		ProviderType: "openai_compatible",
		BaseURL:      v3Srv.URL + "/api/v3",
		Models:       []string{"ep-chat", "ep-embed"},
	})
	if err != nil {
		t.Fatal(err)
	}
	v3Text, err := aiSvc.StreamText(context.Background(), "chat", v3Prov.ID, "ep-chat", "", "hi", func(string) error { return nil })
	if err != nil || v3Text != "v3纯JSON回退" {
		t.Fatalf("v3 text/plain fallback failed: %q err=%v", v3Text, err)
	}
	_ = aiSvc.SaveRouting(models.AIRouting{Embedding: &models.AIModelTarget{ProviderID: v3Prov.ID, Model: "ep-embed"}})
	v3Vecs, _, err := aiSvc.ComputeEmbeddings(context.Background(), []string{"a", "b"})
	if err != nil || len(v3Vecs) != 2 || v3Vecs[0][0] != 1 || v3Vecs[1][1] != 1 {
		t.Fatalf("expected duplicate-index embeddings preserved safely, got %v err=%v", v3Vecs, err)
	}
	if len(seenV3Paths) < 2 || seenV3Paths[0] != "/api/v3/chat/completions" || seenV3Paths[1] != "/api/v3/embeddings" {
		t.Fatalf("expected /api/v3 paths without extra /v1, got %v", seenV3Paths)
	}

	returnNaNEmbedding = true
	if _, _, err := aiSvc.ComputeEmbeddings(context.Background(), []string{"a"}); err == nil {
		t.Fatal("expected error for empty embedding vector")
	}
	if err := validateEmbeddingVector([]float32{float32(math.NaN()), 1}); err == nil {
		t.Fatal("expected validateEmbeddingVector to reject NaN")
	}
}

func TestAutofillDatabasePartialErrorHandling(t *testing.T) {
	store, cfg := setupTestEnv(t)
	verSvc := NewVersionService(store)
	linkSvc := NewLinkService(store)
	pageSvc := NewPageService(store, verSvc, linkSvc)
	dbSvc := NewDatabaseService(store, pageSvc)
	aiSvc := NewAIService(store, cfg, pageSvc, dbSvc)

	dbMeta, err := dbSvc.CreateDatabase(CreateDatabaseInput{Title: "AI填充测试表"})
	if err != nil {
		t.Fatal(err)
	}
	schema := append(dbMeta.Schema, models.PropertySchema{
		ID:       "prop_ai",
		Name:     "AI摘要",
		Type:     "ai_autofill",
		AIPrompt: "总结",
	})
	if _, err := dbSvc.UpdateSchema(dbMeta.ID, schema); err != nil {
		t.Fatal(err)
	}
	r1, _ := dbSvc.CreateRow(dbMeta.ID, "正常行1", nil)
	r2, _ := dbSvc.CreateRow(dbMeta.ID, "失败行2", nil)
	r3, _ := dbSvc.CreateRow(dbMeta.ID, "正常行3", nil)

	mockSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var body struct {
			Messages []struct {
				Content string `json:"content"`
			} `json:"messages"`
		}
		_ = json.NewDecoder(r.Body).Decode(&body)
		last := body.Messages[len(body.Messages)-1].Content
		if strings.Contains(last, "失败行2") {
			http.Error(w, "rate limit", http.StatusTooManyRequests)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{
			"choices": []map[string]any{{"message": map[string]any{"content": "已生成"}}},
		})
	}))
	defer mockSrv.Close()

	_, _ = aiSvc.CreateProvider(UpsertProviderInput{
		Name:         "AutofillMock",
		ProviderType: "openai_compatible",
		BaseURL:      mockSrv.URL + "/v1",
		Models:       []string{"gpt-4o-mini"},
	})

	updated, err := aiSvc.AutofillDatabase(context.Background(), dbMeta.ID, "prop_ai", []string{r1.ID, r2.ID, r3.ID})
	if err == nil || updated != 2 {
		t.Fatalf("expected 2 updated rows with partial failure error, got updated=%d err=%v", updated, err)
	}

	got1, _ := pageSvc.GetPage(r1.ID)
	got3, _ := pageSvc.GetPage(r3.ID)
	if got1.Properties["prop_ai"] != "已生成" || got3.Properties["prop_ai"] != "已生成" {
		t.Fatalf("expected valid rows populated despite row2 failure: r1=%v r3=%v", got1.Properties["prop_ai"], got3.Properties["prop_ai"])
	}
}

func TestAgentSafetyToolValidationConcurrencyAndLoopGuard(t *testing.T) {
	store, cfg := setupTestEnv(t)
	verSvc := NewVersionService(store)
	linkSvc := NewLinkService(store)
	pageSvc := NewPageService(store, verSvc, linkSvc)
	dbSvc := NewDatabaseService(store, pageSvc)
	searchSvc := NewSearchService(store)
	aiSvc := NewAIService(store, cfg, pageSvc, dbSvc)
	agentSvc := NewAIAgentService(store, aiSvc, searchSvc, pageSvc, dbSvc, verSvc)

	targetPage, _ := pageSvc.CreatePage(CreatePageInput{
		Title:       "安全目标页",
		ContentJSON: MarkdownToTipTap("初始内容"),
	})
	otherDB, _ := dbSvc.CreateDatabase(CreateDatabaseInput{Title: "DB1"})
	otherRow, _ := dbSvc.CreateRow(otherDB.ID, "Row1", nil)
	wrongDB, _ := dbSvc.CreateDatabase(CreateDatabaseInput{Title: "DB2"})

	var scenario string
	var round atomic.Int32
	mockLLM := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		n := round.Add(1)
		w.Header().Set("Content-Type", "text/event-stream")
		switch scenario {
		case "unknown_and_bad_json":
			if n == 1 {
				// Emit an unknown tool AND malformed JSON args for update_page_content
				chunk := map[string]any{
					"choices": []map[string]any{{
						"delta": map[string]any{
							"tool_calls": []map[string]any{
								{
									"index": 0,
									"id":    "call_bad_1",
									"function": map[string]any{
										"name":      "delete_all_pages",
										"arguments": "{}",
									},
								},
								{
									"index": 1,
									"id":    "call_bad_2",
									"function": map[string]any{
										"name":      "update_page_content",
										"arguments": `{"page_id": "broken`,
									},
								},
							},
						},
					}},
				}
				b, _ := json.Marshal(chunk)
				_, _ = fmt.Fprintf(w, "data: %s\n\ndata: [DONE]\n\n", string(b))
				return
			}
			// Round 2: LLM recovers with valid create_page
			argsJSON, _ := json.Marshal(map[string]any{
				"title":            "并发确认测试页",
				"markdown_content": "安全正文",
			})
			chunk := map[string]any{
				"choices": []map[string]any{{
					"delta": map[string]any{
						"content": "已修正为合法写操作",
						"tool_calls": []map[string]any{{
							"index": 0,
							"id":    "call_good_write",
							"function": map[string]any{
								"name":      "create_page",
								"arguments": string(argsJSON),
							},
						}},
					},
				}},
			}
			b, _ := json.Marshal(chunk)
			_, _ = fmt.Fprintf(w, "data: %s\n\ndata: [DONE]\n\n", string(b))

		case "loop_guard":
			if n <= 5 {
				chunk := map[string]any{
					"choices": []map[string]any{{
						"delta": map[string]any{
							"tool_calls": []map[string]any{{
								"index": 0,
								"id":    fmt.Sprintf("call_loop_%d", n),
								"function": map[string]any{
									"name":      "list_pages",
									"arguments": "{}",
								},
							}},
						},
					}},
				}
				b, _ := json.Marshal(chunk)
				_, _ = fmt.Fprintf(w, "data: %s\n\ndata: [DONE]\n\n", string(b))
				return
			}
			// 6th call (tools=nil synthesis)
			_, _ = fmt.Fprint(w, "data: {\"choices\":[{\"delta\":{\"content\":\"最终汇总结果\"}}]}\n\ndata: [DONE]\n\n")
		}
	}))
	defer mockLLM.Close()

	// 1. SendMessageStream before provider exists must NOT insert dangling user message
	conv, err := agentSvc.CreateConversation("新对话", "all", nil)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := agentSvc.SendMessageStream(context.Background(), conv.ID, "测试无供应商", "all", "", "", "", func(string, any) error { return nil }); err == nil {
		t.Fatal("expected error when no AI provider is configured")
	}
	if msgs, _ := agentSvc.ListMessages(conv.ID); len(msgs) != 0 {
		t.Fatalf("expected 0 messages saved on early provider error, got %d", len(msgs))
	}

	_, _ = aiSvc.CreateProvider(UpsertProviderInput{
		Name:         "AgentSafetyMock",
		ProviderType: "openai_compatible",
		BaseURL:      mockLLM.URL + "/v1",
		Models:       []string{"gpt-4o"},
	})

	// 2. Unknown tool & malformed JSON must NOT produce confirmation cards
	scenario = "unknown_and_bad_json"
	round.Store(0)
	msg, err := agentSvc.SendMessageStream(context.Background(), conv.ID, "新建页面", "all", "", "", "", func(string, any) error { return nil })
	if err != nil {
		t.Fatalf("SendMessageStream failed: %v", err)
	}
	if len(msg.PendingActions) != 1 || msg.PendingActions[0].ToolName != "create_page" {
		t.Fatalf("expected only valid create_page pending action, got %+v", msg.PendingActions)
	}

	// 3. Concurrent ConfirmAction (double click): only ONE execution succeeds
	var wg sync.WaitGroup
	var okCount, errCount atomic.Int32
	for i := 0; i < 2; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			_, _, cErr := agentSvc.ConfirmAction(conv.ID, msg.ID, msg.PendingActions[0].ID)
			if cErr == nil {
				okCount.Add(1)
			} else {
				errCount.Add(1)
			}
		}()
	}
	wg.Wait()
	if okCount.Load() != 1 || errCount.Load() != 1 {
		t.Fatalf("expected exactly 1 confirm success and 1 rejection on concurrent confirm, got ok=%d err=%d", okCount.Load(), errCount.Load())
	}

	// 4. Loop guard: 5 read rounds trigger tool-free synthesis turn instead of failing empty
	scenario = "loop_guard"
	round.Store(0)
	loopMsg, err := agentSvc.SendMessageStream(context.Background(), conv.ID, "反复读取", "all", "", "", "", func(string, any) error { return nil })
	if err != nil || loopMsg.Content != "最终汇总结果" {
		t.Fatalf("expected loop guard synthesis response, got msg=%+v err=%v", loopMsg, err)
	}

	// 5. ListMessages maintains chronological order even for rapid inserts
	orderedMsgs, err := agentSvc.ListMessages(conv.ID)
	if err != nil || len(orderedMsgs) != 4 {
		t.Fatalf("expected 4 ordered messages, got %d err=%v", len(orderedMsgs), err)
	}
	if orderedMsgs[0].Role != "user" || orderedMsgs[1].Role != "assistant" || orderedMsgs[2].Role != "user" || orderedMsgs[3].Role != "assistant" {
		t.Fatalf("unexpected message role order: %+v", orderedMsgs)
	}

	// 6. update_database_row rejects wrong DB before creating pre_ai snapshot; append_blocks_to_page creates pre_ai snapshot
	badAction := &models.PendingAction{
		ToolName: "update_database_row",
		Args: map[string]any{
			"database_id": wrongDB.ID,
			"row_id":      otherRow.ID,
			"properties":  map[string]any{"prop_status": "已完成"},
		},
	}
	if _, _, err := agentSvc.executeWriteAction(badAction); err == nil {
		t.Fatal("expected error when row does not belong to database")
	}
	if vers, _ := verSvc.ListVersions(otherRow.ID); len(vers) != 0 {
		t.Fatalf("expected no pre_ai snapshot created on invalid database_id/row_id mismatch, got %+v", vers)
	}

	appendAction := &models.PendingAction{
		ToolName: "append_blocks_to_page",
		Args: map[string]any{
			"page_id":          targetPage.ID,
			"markdown_content": "追加的段落",
		},
	}
	if _, _, err := agentSvc.executeWriteAction(appendAction); err != nil {
		t.Fatalf("append_blocks_to_page failed: %v", err)
	}
	updatedPage, _ := pageSvc.GetPage(targetPage.ID)
	if !strings.Contains(updatedPage.PlainText, "初始内容") || !strings.Contains(updatedPage.PlainText, "追加的段落") {
		t.Fatalf("expected both initial and appended content, got %q", updatedPage.PlainText)
	}
	if vers, _ := verSvc.ListVersions(targetPage.ID); len(vers) == 0 || vers[0].Source != "pre_ai" {
		t.Fatalf("expected pre_ai snapshot before append_blocks_to_page, got %+v", vers)
	}
}
