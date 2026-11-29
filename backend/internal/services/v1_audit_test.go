package services

import (
	"archive/zip"
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"

	"woqu/backend/internal/config"
	"woqu/backend/internal/db"
	"woqu/backend/internal/models"
)

func setupAuditServices(t *testing.T) (*db.Store, *config.Config, *PageService, *DatabaseService, *SearchService, *AIService, *AIAgentService, *IOService) {
	t.Helper()
	dir := t.TempDir()
	t.Setenv("WOQU_DATA_DIR", dir)
	cfg, err := config.Load()
	if err != nil {
		t.Fatal(err)
	}
	store, err := db.Open(filepath.Join(dir, "woqu.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = store.Close() })

	verSvc := NewVersionService(store)
	linkSvc := NewLinkService(store)
	pageSvc := NewPageService(store, verSvc, linkSvc)
	dbSvc := NewDatabaseService(store, pageSvc)
	searchSvc := NewSearchService(store)
	aiSvc := NewAIService(store, cfg, pageSvc, dbSvc)
	agentSvc := NewAIAgentService(store, aiSvc, searchSvc, pageSvc, dbSvc, verSvc)
	assetSvc := NewAssetService(store, cfg)
	ioSvc := NewIOService(pageSvc, dbSvc, assetSvc)
	return store, cfg, pageSvc, dbSvc, searchSvc, aiSvc, agentSvc, ioSvc
}

func TestMakeExcerptMultibyteAndTurkishI(t *testing.T) {
	// Turkish dotted capital 'İ' (U+0130) is 2 bytes in UTF-8, while strings.ToLower("İ") is "i\u0307" (3 bytes).
	// Previously slicing plain[:byteIdx] using byteIdx from strings.ToLower(plain) panicked with slice bounds out of range.
	plain := strings.Repeat("İ", 40) + " TARGET_KEYWORD trailing text 中文内容"
	excerpt := makeExcerpt(plain, "target_keyword", 80)
	if !strings.Contains(excerpt, "TARGET_KEYWORD") {
		t.Fatalf("expected excerpt to contain matched keyword, got %q", excerpt)
	}

	// Kelvin sign 'K' (U+212A, 3 bytes) lowercases to ASCII 'k' (1 byte)
	plainShrink := strings.Repeat("K", 20) + " needle here"
	excerpt2 := makeExcerpt(plainShrink, "needle", 60)
	if !strings.Contains(excerpt2, "needle") {
		t.Fatalf("expected excerpt to contain needle after byte-shrinking lowercase, got %q", excerpt2)
	}

	// Direct match on İ itself
	excerpt3 := makeExcerpt("prefix İSTANBUL suffix", "istanbul", 50)
	if excerpt3 == "" {
		t.Fatal("expected non-empty excerpt")
	}
}

func TestSearchChunksSingleEmbeddingAndReindexNotConfigured(t *testing.T) {
	_, _, pageSvc, _, searchSvc, aiSvc, _, _ := setupAuditServices(t)

	_, err := pageSvc.CreatePage(CreatePageInput{
		Title:       "RAG 性能优化",
		ContentJSON: MarkdownToTipTap("## 检索链路\n\n消除重复向量计算与全表扫描。"),
	})
	if err != nil {
		t.Fatal(err)
	}

	// 1. ReindexAllEmbeddings without embedFn returns ErrEmbeddingNotConfigured
	if _, err := searchSvc.ReindexAllEmbeddings(context.Background()); !errors.Is(err, ErrEmbeddingNotConfigured) {
		t.Fatalf("expected ErrEmbeddingNotConfigured when embedFn nil, got %v", err)
	}

	// 2. ReindexAllEmbeddings wired to AIService without embedding routing returns ErrEmbeddingNotConfigured
	searchSvc.SetEmbedFunc(aiSvc.ComputeEmbeddings)
	if _, err := searchSvc.ReindexAllEmbeddings(context.Background()); !errors.Is(err, ErrEmbeddingNotConfigured) {
		t.Fatalf("expected ErrEmbeddingNotConfigured when embedding route unset, got %v", err)
	}

	// 3. SearchChunks must invoke embedFn AT MOST ONCE per query (no double-embedding via SearchPages)
	var embedCalls atomic.Int32
	searchSvc.SetEmbedFunc(func(ctx context.Context, texts []string) ([][]float32, string, error) {
		embedCalls.Add(1)
		vecs := make([][]float32, len(texts))
		for i := range texts {
			vecs[i] = []float32{0.8, 0.6}
		}
		return vecs, "mock-embed", nil
	})
	if _, err := searchSvc.ReindexAllEmbeddings(context.Background()); err != nil {
		t.Fatalf("ReindexAllEmbeddings with mock embedFn failed: %v", err)
	}
	embedCalls.Store(0)

	cits, err := searchSvc.SearchChunks(context.Background(), "向量计算", "all", "", 5)
	if err != nil {
		t.Fatalf("SearchChunks failed: %v", err)
	}
	if len(cits) == 0 {
		t.Fatal("expected at least 1 citation from SearchChunks")
	}
	if got := embedCalls.Load(); got != 1 {
		t.Fatalf("expected exactly 1 embedFn call in SearchChunks, got %d", got)
	}
}

func TestUpdateProviderRecoveryAfterMasterKeyChange(t *testing.T) {
	_, cfg, _, _, _, aiSvc, _, _ := setupAuditServices(t)

	origKey := "sk-original-secret-123456"
	prov, err := aiSvc.CreateProvider(UpsertProviderInput{
		Name:         "OpenAI Prod",
		ProviderType: "openai_compatible",
		BaseURL:      "https://api.openai.com/v1",
		APIKey:       &origKey,
		Models:       []string{"gpt-4o"},
	})
	if err != nil {
		t.Fatal(err)
	}
	if !prov.HasAPIKey {
		t.Fatal("expected HasAPIKey=true initially")
	}

	// Simulate restoring backup onto a new server with a different MasterKey
	cfg.MasterKey = bytes.Repeat([]byte{0xAB}, 32)

	// ListProviders must NOT fail; it returns the provider with HasAPIKey=false
	list, err := aiSvc.ListProviders()
	if err != nil {
		t.Fatalf("ListProviders should not fail on master key mismatch: %v", err)
	}
	if len(list) != 1 || list[0].HasAPIKey {
		t.Fatalf("expected 1 provider with HasAPIKey=false after master key change, got %+v", list)
	}

	// UpdateProvider with empty APIKey must return an actionable error
	emptyKey := ""
	if _, err := aiSvc.UpdateProvider(prov.ID, UpsertProviderInput{
		Name:   "OpenAI Prod",
		APIKey: &emptyKey,
	}); err == nil || !strings.Contains(err.Error(), "WOQU_MASTER_KEY") {
		t.Fatalf("expected actionable master-key error on empty APIKey, got %v", err)
	}

	// UpdateProvider with a newly supplied APIKey MUST succeed and recover the provider
	newKey := "sk-recovered-secret-999999"
	recovered, err := aiSvc.UpdateProvider(prov.ID, UpsertProviderInput{
		Name:   "OpenAI Recovered",
		APIKey: &newKey,
	})
	if err != nil {
		t.Fatalf("expected UpdateProvider with new key to recover provider, got %v", err)
	}
	if !recovered.HasAPIKey || recovered.Name != "OpenAI Recovered" {
		t.Fatalf("unexpected recovered provider: %+v", recovered)
	}
}

func TestGeminiHeaderAuthMetadataSSRFAndAnthropicGuard(t *testing.T) {
	_, _, _, _, _, aiSvc, _, _ := setupAuditServices(t)

	// 1. Gemini uses x-goog-api-key header (never ?key= query param) across models, chat, and embeddings
	var sawQueryKey atomic.Bool
	var sawHeaderCalls atomic.Int32
	geminiSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Query().Get("key") != "" {
			sawQueryKey.Store(true)
		}
		if r.Header.Get("x-goog-api-key") != "AIzaHeaderOnlyKey999" {
			http.Error(w, "missing x-goog-api-key", http.StatusUnauthorized)
			return
		}
		sawHeaderCalls.Add(1)
		w.Header().Set("Content-Type", "application/json")
		switch {
		case strings.HasSuffix(r.URL.Path, "/models"):
			_, _ = w.Write([]byte(`{"models":[{"name":"models/gemini-2.5-flash"}]}`))
		case strings.Contains(r.URL.Path, ":embedContent"):
			_, _ = w.Write([]byte(`{"embedding":{"values":[0.25,0.75]}}`))
		default:
			_, _ = w.Write([]byte(`{"candidates":[{"content":{"parts":[{"text":"ok"}]}}]}`))
		}
	}))
	defer geminiSrv.Close()

	gemKey := "AIzaHeaderOnlyKey999"
	prov, err := aiSvc.CreateProvider(UpsertProviderInput{
		Name:         "GeminiHeaderTest",
		ProviderType: "gemini",
		BaseURL:      geminiSrv.URL,
		APIKey:       &gemKey,
		Models:       []string{"gemini-2.5-flash", "text-embedding-004"},
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := aiSvc.FetchModels(context.Background(), FetchModelsInput{ProviderID: prov.ID}); err != nil {
		t.Fatalf("Gemini FetchModels failed: %v", err)
	}
	if _, err := aiSvc.StreamText(context.Background(), "chat", prov.ID, "gemini-2.5-flash", "", "hello", nil); err != nil {
		t.Fatalf("Gemini StreamText failed: %v", err)
	}
	_ = aiSvc.SaveRouting(models.AIRouting{Embedding: &models.AIModelTarget{ProviderID: prov.ID, Model: "text-embedding-004"}})
	if _, _, err := aiSvc.ComputeEmbeddings(context.Background(), []string{"hello"}); err != nil {
		t.Fatalf("Gemini ComputeEmbeddings failed: %v", err)
	}
	if sawQueryKey.Load() {
		t.Fatal("Gemini API key must NOT be sent in URL query string")
	}
	if sawHeaderCalls.Load() != 3 {
		t.Fatalf("expected 3 Gemini header-authenticated calls, got %d", sawHeaderCalls.Load())
	}

	// 2. Cloud metadata endpoints are blocked by validateProviderBaseURL
	for _, badURL := range []string{
		"http://169.254.169.254/latest/meta-data",
		"http://169.254.170.2/v2/credentials",
		"http://metadata.google.internal/computeMetadata/v1",
		"http://[fd00:ec2::254]/latest/meta-data",
	} {
		if _, err := aiSvc.CreateProvider(UpsertProviderInput{
			Name:         "BlockedMeta",
			ProviderType: "openai_compatible",
			BaseURL:      badURL,
		}); err == nil {
			t.Fatalf("expected cloud metadata URL %q to be blocked", badURL)
		}
	}

	// 3. Cross-host redirect strips Authorization header
	var targetAuthHeader string
	targetSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		targetAuthHeader = r.Header.Get("Authorization")
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"data":[{"id":"m1"}]}`))
	}))
	defer targetSrv.Close()

	redirectSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, targetSrv.URL+"/v1/models", http.StatusFound)
	}))
	defer redirectSrv.Close()

	if _, err := aiSvc.FetchModels(context.Background(), FetchModelsInput{
		ProviderType: "openai_compatible",
		BaseURL:      redirectSrv.URL + "/v1",
		APIKey:       "sk-must-not-leak-on-redirect",
	}); err != nil {
		t.Fatalf("FetchModels across redirect failed: %v", err)
	}
	if targetAuthHeader != "" {
		t.Fatalf("expected Authorization header stripped on cross-host redirect, got %q", targetAuthHeader)
	}

	// 4. Anthropic empty apiMsgs guard (assistant-only history)
	antKey := "sk-ant-test"
	antProv, err := aiSvc.CreateProvider(UpsertProviderInput{
		Name:         "AnthropicEmptyGuard",
		ProviderType: "anthropic",
		BaseURL:      geminiSrv.URL,
		APIKey:       &antKey,
		Models:       []string{"claude-3-7-sonnet"},
	})
	if err != nil {
		t.Fatal(err)
	}
	rawAnt, err := aiSvc.getRawProvider(antProv.ID)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := aiSvc.callAnthropic(context.Background(), rawAnt, "claude-3-7-sonnet", []LLMMessage{
		{Role: "assistant", Content: "orphan assistant turn"},
	}, nil, nil); err == nil {
		t.Fatal("expected error when Anthropic request has no user messages after stripping leading assistant turns")
	}
}

func TestDatabaseViewOwnershipLastViewGuardAndTimestamps(t *testing.T) {
	_, _, _, dbSvc, _, _, _, _ := setupAuditServices(t)

	db1, err := dbSvc.CreateDatabase(CreateDatabaseInput{Title: "库一"})
	if err != nil {
		t.Fatal(err)
	}
	db2, err := dbSvc.CreateDatabase(CreateDatabaseInput{Title: "库二"})
	if err != nil {
		t.Fatal(err)
	}

	// Fixed-width utcNanoLayout check: "2006-01-02T15:04:05.000000000Z" (length 30, ends with Z)
	if len(db1.CreatedAt) != len(utcNanoLayout) || !strings.HasSuffix(db1.CreatedAt, "Z") {
		t.Fatalf("expected fixed-width utcNanoLayout timestamp, got %q", db1.CreatedAt)
	}

	if len(db1.Views) != 4 {
		t.Fatalf("expected 4 default views, got %d", len(db1.Views))
	}

	// UpdateViewForDB rejects view belonging to a different database
	newName := "被篡改的视图"
	if _, err := dbSvc.UpdateViewForDB(db2.ID, db1.Views[0].ID, UpdateViewRequest{Name: &newName}); !errors.Is(err, sql.ErrNoRows) {
		t.Fatalf("expected sql.ErrNoRows on cross-DB UpdateViewForDB, got %v", err)
	}

	// UpdateViewForDB succeeds on matching database
	renamed := "主表格"
	updated, err := dbSvc.UpdateViewForDB(db1.ID, db1.Views[0].ID, UpdateViewRequest{Name: &renamed})
	if err != nil || updated.Name != renamed {
		t.Fatalf("UpdateViewForDB failed: view=%+v err=%v", updated, err)
	}

	// DeleteViewForDB rejects cross-DB deletion
	if err := dbSvc.DeleteViewForDB(db2.ID, db1.Views[0].ID); !errors.Is(err, sql.ErrNoRows) {
		t.Fatalf("expected sql.ErrNoRows on cross-DB DeleteViewForDB, got %v", err)
	}

	// Delete 3 of 4 views succeeds; deleting the 4th (last remaining) must fail with ErrLastDatabaseView
	for i := 0; i < 3; i++ {
		if err := dbSvc.DeleteViewForDB(db1.ID, db1.Views[i].ID); err != nil {
			t.Fatalf("expected DeleteViewForDB to succeed for view %d: %v", i, err)
		}
	}
	if err := dbSvc.DeleteViewForDB(db1.ID, db1.Views[3].ID); !errors.Is(err, ErrLastDatabaseView) {
		t.Fatalf("expected ErrLastDatabaseView on deleting final view, got %v", err)
	}
}

func TestImportNotionZipReaderAndMarkdownFrontmatterRoundTrip(t *testing.T) {
	_, _, pageSvc, _, _, _, _, ioSvc := setupAuditServices(t)

	// 1. Export page with tags + summary -> re-import -> verify YAML frontmatter round-trip
	orig, err := pageSvc.CreatePage(CreatePageInput{
		Title:       "架构设计指南",
		Summary:     "核心架构与数据流说明",
		Tags:        []string{"架构", "Go"},
		ContentJSON: MarkdownToTipTap("正文段落内容，不包含 YAML 头部。"),
	})
	if err != nil {
		t.Fatal(err)
	}
	filename, exportedMD, err := ioSvc.ExportPageMarkdown(orig.ID)
	if err != nil {
		t.Fatal(err)
	}
	impRes, err := ioSvc.ImportMarkdownFiles([]ImportedFile{{Filename: filename, Content: exportedMD}}, nil)
	if err != nil || impRes.PagesCreated != 1 {
		t.Fatalf("ImportMarkdownFiles failed: res=%+v err=%v", impRes, err)
	}
	imported, err := pageSvc.GetPage(impRes.PageIDs[0])
	if err != nil {
		t.Fatal(err)
	}
	if imported.Title != "架构设计指南" || imported.Summary != "核心架构与数据流说明" {
		t.Fatalf("frontmatter metadata lost on round-trip: title=%q summary=%q", imported.Title, imported.Summary)
	}
	if len(imported.Tags) != 2 || imported.Tags[0] != "架构" || imported.Tags[1] != "Go" {
		t.Fatalf("frontmatter tags lost on round-trip: %v", imported.Tags)
	}
	if strings.Contains(imported.PlainText, "summary:") || strings.Contains(imported.PlainText, "tags:") {
		t.Fatalf("frontmatter leaked into imported body: %q", imported.PlainText)
	}

	// Per-file error surfaced instead of silently dropped when parentID is invalid
	badParent := "nonexistent-parent-id"
	if _, err := ioSvc.ImportMarkdownFiles([]ImportedFile{{Filename: "a.md", Content: "hi"}}, &badParent); err == nil {
		t.Fatal("expected error when ImportMarkdownFiles fails to create page")
	}

	// 2. ImportNotionZipReader streaming from *os.File (with nested outer zip!)
	var innerBuf bytes.Buffer
	innerZW := zip.NewWriter(&innerBuf)
	w, _ := innerZW.Create("Guide 0123456789abcdef0123456789abcdef.md")
	_, _ = w.Write([]byte("# 嵌套导入测试\n\n来自磁盘流式 Zip 的内容"))
	_ = innerZW.Close()

	tmpZip, err := os.CreateTemp(t.TempDir(), "notion-outer-*.zip")
	if err != nil {
		t.Fatal(err)
	}
	outerZW := zip.NewWriter(tmpZip)
	ow, _ := outerZW.Create("Export-inner.zip")
	_, _ = ow.Write(innerBuf.Bytes())
	_ = outerZW.Close()

	info, err := tmpZip.Stat()
	if err != nil {
		t.Fatal(err)
	}
	sum, err := ioSvc.ImportNotionZipReader(tmpZip, info.Size(), nil)
	_ = tmpZip.Close()
	if err != nil || sum.PagesCreated != 1 {
		t.Fatalf("ImportNotionZipReader failed: sum=%+v err=%v", sum, err)
	}
	p, err := pageSvc.GetPage(sum.PageIDs[0])
	if err != nil || p.Title != "Guide" || !strings.Contains(p.PlainText, "来自磁盘流式 Zip 的内容") {
		t.Fatalf("unexpected imported page from ImportNotionZipReader: %+v err=%v", p, err)
	}
}

func TestAgentUpdatePageContentRejectsEmptyMarkdown(t *testing.T) {
	_, _, pageSvc, _, _, _, agentSvc, _ := setupAuditServices(t)

	p, err := pageSvc.CreatePage(CreatePageInput{
		Title:       "不可清空的文档",
		ContentJSON: MarkdownToTipTap("原始内容必须保留"),
	})
	if err != nil {
		t.Fatal(err)
	}

	// 1. validateAgentToolCall rejects empty or whitespace-only markdown_content
	for _, blank := range []string{"", "   \n\t  "} {
		tc := LLMToolCall{
			ID:   "call-1",
			Name: "update_page_content",
			Arguments: map[string]any{
				"page_id":          p.ID,
				"markdown_content": blank,
			},
		}
		if err := validateAgentToolCall(tc); err == nil {
			t.Fatalf("expected validateAgentToolCall to reject blank markdown_content %q", blank)
		}
	}

	// 2. executeWriteAction also rejects empty/whitespace-only markdown_content directly
	act := &models.PendingAction{
		ID:       "act-1",
		ToolName: "update_page_content",
		Args: map[string]any{
			"page_id":          p.ID,
			"markdown_content": "   ",
		},
		Status: "pending",
	}
	if _, _, err := agentSvc.executeWriteAction(act); err == nil {
		t.Fatal("expected executeWriteAction to reject whitespace-only markdown_content")
	}

	after, err := pageSvc.GetPage(p.ID)
	if err != nil || !strings.Contains(after.PlainText, "原始内容必须保留") {
		t.Fatalf("page content should remain intact after rejected empty update: %+v err=%v", after, err)
	}
	_ = fmt.Sprintf("verified %s", after.ID)
}

func TestAgentUpdatePageContentDetectsConcurrentEdit(t *testing.T) {
	_, _, pageSvc, _, _, _, agentSvc, _ := setupAuditServices(t)

	p, err := pageSvc.CreatePage(CreatePageInput{
		Title:       "协作文档",
		ContentJSON: MarkdownToTipTap("初始版本正文"),
	})
	if err != nil {
		t.Fatal(err)
	}

	// Stage update_page_content action (captures _base_updated_at)
	pa := agentSvc.buildPendingAction(LLMToolCall{
		ID:   "call-upd-1",
		Name: "update_page_content",
		Arguments: map[string]any{
			"page_id":          p.ID,
			"markdown_content": "AI 生成的新内容",
		},
	})
	if base, _ := pa.Args["_base_updated_at"].(string); base != p.UpdatedAt {
		t.Fatalf("expected _base_updated_at=%q, got %q", p.UpdatedAt, base)
	}

	// Simulate user editing the page concurrently before clicking Confirm
	userDoc := MarkdownToTipTap("用户手动补充的重要内容")
	if _, err := pageSvc.UpdatePage(p.ID, UpdatePageInput{ContentJSON: &userDoc}); err != nil {
		t.Fatal(err)
	}

	// Execute staged action: must save pre_ai snapshot of user's edit AND return a concurrent edit warning note
	_, note, err := agentSvc.executeWriteAction(&pa)
	if err != nil {
		t.Fatalf("executeWriteAction failed: %v", err)
	}
	if !strings.Contains(note, "pre_ai") || !strings.Contains(note, "注意") {
		t.Fatalf("expected concurrent edit warning note, got %q", note)
	}
	versions, err := agentSvc.versionSvc.ListVersions(p.ID)
	if err != nil {
		t.Fatal(err)
	}
	foundPreAI := false
	for _, v := range versions {
		if v.Source == "pre_ai" && strings.Contains(ExtractPlainText(v.ContentJSON), "用户手动补充的重要内容") {
			foundPreAI = true
			break
		}
	}
	if !foundPreAI {
		t.Fatalf("expected pre_ai snapshot preserving concurrent user edit, got versions=%+v", versions)
	}
}

func TestMarkdownToTipTapPolishAndExportHTMLMathColumns(t *testing.T) {
	_, _, pageSvc, _, _, _, _, ioSvc := setupAuditServices(t)

	// 1. MarkdownToTipTap: *italic* (no **bold** collision), ~~strike~~, inline $math$, and <details> toggle
	md := strings.Join([]string{
		"混合 **加粗** 与 *斜体* 以及 ~~删除线~~ 和公式 $E = mc^2$ 还有 2 * 3 * 4 以及 $10 and $20。",
		"",
		"<details>",
		"<summary>点击展开详情</summary>",
		"",
		"内部包含 *嵌套斜体* 和 $a^2 + b^2 = c^2$。",
		"</details>",
		"",
		"<details><summary>单行折叠</summary>单行正文</details>",
	}, "\n")

	raw := MarkdownToTipTap(md)
	doc, err := ParseTipTapDoc(raw)
	if err != nil {
		t.Fatalf("ParseTipTapDoc failed: %v", err)
	}
	if len(doc.Content) != 3 {
		t.Fatalf("expected 3 top-level blocks (paragraph + 2 toggles), got %d: %s", len(doc.Content), string(raw))
	}

	// Inspect first paragraph inline nodes
	para := doc.Content[0]
	var sawBold, sawItalic, sawStrike, sawMathInline, sawMultPlain, sawDollarPlain bool
	for _, n := range para.Content {
		if n.Type == "mathInline" && getStrAttr(n.Attrs, "latex") == "E = mc^2" {
			sawMathInline = true
		}
		if n.Type == "text" {
			for _, m := range n.Marks {
				switch m.Type {
				case "bold":
					if n.Text == "加粗" {
						sawBold = true
					}
				case "italic":
					if n.Text == "斜体" {
						sawItalic = true
					}
				case "strike":
					if n.Text == "删除线" {
						sawStrike = true
					}
				}
			}
			if len(n.Marks) == 0 {
				if strings.Contains(n.Text, "2 * 3 * 4") {
					sawMultPlain = true
				}
				if strings.Contains(n.Text, "$10 and $20") {
					sawDollarPlain = true
				}
			}
		}
	}
	if !sawBold || !sawItalic || !sawStrike || !sawMathInline || !sawMultPlain || !sawDollarPlain {
		t.Fatalf("inline markdown parse mismatch: bold=%v italic=%v strike=%v math=%v mult=%v dollar=%v json=%s",
			sawBold, sawItalic, sawStrike, sawMathInline, sawMultPlain, sawDollarPlain, string(raw))
	}

	// Inspect multiline & single-line toggle nodes
	t1 := doc.Content[1]
	if t1.Type != "toggle" || getStrAttr(t1.Attrs, "summary") != "点击展开详情" || len(t1.Content) == 0 {
		t.Fatalf("unexpected multiline toggle node: %+v", t1)
	}
	t2 := doc.Content[2]
	if t2.Type != "toggle" || getStrAttr(t2.Attrs, "summary") != "单行折叠" || !strings.Contains(nodePlainText(t2), "单行正文") {
		t.Fatalf("unexpected single-line toggle node: %+v", t2)
	}

	// Round-trip TipTapToMarkdown -> MarkdownToTipTap
	roundTripMD := TipTapToMarkdown("", raw)
	for _, expect := range []string{"**加粗**", "*斜体*", "~~删除线~~", "$E = mc^2$", "<details>", "<summary>点击展开详情</summary>"} {
		if !strings.Contains(roundTripMD, expect) {
			t.Fatalf("expected round-trip markdown to contain %q, got:\n%s", expect, roundTripMD)
		}
	}

	// 2. ExportPageHTML renders mathBlock and columns/column cleanly
	richDoc := TipTapNode{
		Type: "doc",
		Content: []TipTapNode{
			{
				Type:  "mathBlock",
				Attrs: map[string]any{"latex": `\int_0^1 x^2 \, dx = \frac{1}{3}`},
			},
			{
				Type: "columns",
				Content: []TipTapNode{
					{
						Type:    "column",
						Content: []TipTapNode{{Type: "paragraph", Content: []TipTapNode{{Type: "text", Text: "左列内容"}}}},
					},
					{
						Type:    "column",
						Content: []TipTapNode{{Type: "paragraph", Content: []TipTapNode{{Type: "text", Text: "右列内容"}}}},
					},
				},
			},
		},
	}
	richJSON, _ := json.Marshal(richDoc)
	page, err := pageSvc.CreatePage(CreatePageInput{
		Title:       "公式与分栏导出",
		ContentJSON: richJSON,
	})
	if err != nil {
		t.Fatal(err)
	}
	_, exportedHTML, err := ioSvc.ExportPageHTML(page.ID)
	if err != nil {
		t.Fatalf("ExportPageHTML failed: %v", err)
	}
	for _, expect := range []string{
		`class="math-block"`,
		`\int_0^1 x^2 \, dx = \frac{1}{3}`,
		`class="columns"`,
		`class="column"`,
		"左列内容",
		"右列内容",
	} {
		if !strings.Contains(exportedHTML, expect) {
			t.Fatalf("expected exported HTML to contain %q, got:\n%s", expect, exportedHTML)
		}
	}
}
