package services

import (
	"archive/zip"
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"math"
	"net/http"
	"net/url"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"woqu/backend/internal/config"
	"woqu/backend/internal/db"
	"woqu/backend/internal/models"
)

func setupTestEnv(t *testing.T) (*db.Store, *config.Config) {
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
	return store, cfg
}

func TestAuthLifecycle(t *testing.T) {
	store, cfg := setupTestEnv(t)
	auth := NewAuthService(store, cfg)

	if auth.IsInitialized() {
		t.Fatal("expected uninitialized workspace")
	}

	// Password policy: >= 8 runes and <= 72 bytes
	if _, err := auth.Setup("short77", "我的空间", "📘", false); err == nil {
		t.Fatal("expected Setup to reject 7-char password")
	}
	if _, err := auth.Setup("密码四字", "我的空间", "📘", false); err == nil {
		t.Fatal("expected Setup to reject 4-rune CJK password despite 12 bytes")
	}
	if _, err := auth.Setup(strings.Repeat("a", 73), "我的空间", "📘", false); err == nil {
		t.Fatal("expected Setup to reject >72-byte password")
	}

	tok, err := auth.Setup("pass1234", "我的空间", "📘", false)
	if err != nil {
		t.Fatalf("Setup failed: %v", err)
	}
	if !auth.ValidateToken(tok) || !auth.VerifySessionToken(tok) {
		t.Fatal("expected valid JWT after setup")
	}
	if _, err := auth.Login("wrong"); err == nil {
		t.Fatal("expected login error for wrong password")
	}
	tok2, err := auth.Login("pass1234")
	if err != nil {
		t.Fatalf("Login failed: %v", err)
	}
	if !auth.ValidateToken(tok2) {
		t.Fatal("expected valid JWT after login")
	}
	if err := auth.ChangePassword("pass1234", "newpass567"); err != nil {
		t.Fatalf("ChangePassword failed: %v", err)
	}
	// Old tokens must be revoked immediately after password change
	if auth.ValidateToken(tok) || auth.ValidateToken(tok2) {
		t.Fatal("expected old JWTs to be revoked after ChangePassword")
	}
	tok3, err := auth.Login("newpass567")
	if err != nil {
		t.Fatalf("Login with new password failed: %v", err)
	}
	if !auth.ValidateToken(tok3) {
		t.Fatal("expected fresh JWT after password change to be valid")
	}
	// Logout must revoke issued tokens
	if err := auth.Logout(); err != nil {
		t.Fatalf("Logout failed: %v", err)
	}
	if auth.ValidateToken(tok3) {
		t.Fatal("expected JWT to be revoked after Logout")
	}
}

func TestPageLinksVersionsAndTree(t *testing.T) {
	store, _ := setupTestEnv(t)
	verSvc := NewVersionService(store)
	linkSvc := NewLinkService(store)
	pageSvc := NewPageService(store, verSvc, linkSvc)

	target, err := pageSvc.CreatePage(CreatePageInput{
		Title: "架构规范",
		Icon:  "🏗️",
		ContentJSON: json.RawMessage(`{
			"type":"doc",
			"content":[{"type":"paragraph","content":[{"type":"text","text":"关于多维表格的规范说明"}]}]
		}`),
	})
	if err != nil {
		t.Fatal(err)
	}

	source, err := pageSvc.CreatePage(CreatePageInput{
		ParentID: &target.ID,
		Title:    "周会纪要",
		Icon:     "📝",
		ContentJSON: json.RawMessage(`{
			"type":"doc",
			"content":[{
				"type":"paragraph",
				"attrs":{"blockId":"b1"},
				"content":[
					{"type":"text","text":"请参考"},
					{"type":"pageMention","attrs":{"id":"` + target.ID + `","label":"架构规范"}}
				]
			}]
		}`),
	})
	if err != nil {
		t.Fatal(err)
	}

	// Manual snapshot before edit
	if _, err := verSvc.SaveSnapshot(source.ID, "manual", "v1"); err != nil {
		t.Fatal(err)
	}

	// Update source
	newTitle := "周会纪要-更新"
	newContent := json.RawMessage(`{"type":"doc","content":[{"type":"paragraph","content":[{"type":"text","text":"已修改内容"}]}]}`)
	if _, err := pageSvc.UpdatePage(source.ID, UpdatePageInput{Title: &newTitle, ContentJSON: &newContent}); err != nil {
		t.Fatal(err)
	}

	// Backlinks before update was cleared after update; restore v1!
	versions, err := verSvc.ListVersions(source.ID)
	if err != nil || len(versions) == 0 {
		t.Fatalf("expected versions, got %d err=%v", len(versions), err)
	}
	restored, err := pageSvc.RestoreVersion(source.ID, versions[len(versions)-1].ID)
	if err != nil {
		t.Fatalf("RestoreVersion failed: %v", err)
	}
	if restored.Title != "周会纪要" {
		t.Fatalf("expected restored title '周会纪要', got %q", restored.Title)
	}

	backlinks, err := linkSvc.GetBacklinks(target.ID)
	if err != nil || len(backlinks) != 1 || backlinks[0].SourcePageID != source.ID {
		t.Fatalf("expected backlink from source after restore, got %+v err=%v", backlinks, err)
	}

	graph, err := linkSvc.GetGraph()
	if err != nil || len(graph.Nodes) != 2 || len(graph.Edges) != 1 {
		t.Fatalf("unexpected graph: %+v err=%v", graph, err)
	}
}

func TestDatabaseTwoWayRelationSync(t *testing.T) {
	store, _ := setupTestEnv(t)
	verSvc := NewVersionService(store)
	linkSvc := NewLinkService(store)
	pageSvc := NewPageService(store, verSvc, linkSvc)
	dbSvc := NewDatabaseService(store, pageSvc)

	projectsDB, err := dbSvc.CreateDatabase(CreateDatabaseInput{Title: "项目库", Icon: "📁"})
	if err != nil {
		t.Fatal(err)
	}
	tasksDB, err := dbSvc.CreateDatabase(CreateDatabaseInput{Title: "任务库", Icon: "✅"})
	if err != nil {
		t.Fatal(err)
	}

	// Add two-way relation on tasksDB -> projectsDB
	updatedTasksSchema := append(tasksDB.Schema, models.PropertySchema{
		ID:                 "prop_project",
		Name:               "所属项目",
		Type:               "relation",
		RelationDatabaseID: projectsDB.ID,
		IsTwoWay:           true,
	})
	tasksDB, err = dbSvc.UpdateSchema(tasksDB.ID, updatedTasksSchema)
	if err != nil {
		t.Fatalf("UpdateSchema failed: %v", err)
	}

	// Find synced property ID created on projectsDB
	projectsDB, err = dbSvc.GetDatabase(projectsDB.ID)
	if err != nil {
		t.Fatal(err)
	}
	var syncedPropID string
	for _, p := range projectsDB.Schema {
		if p.Type == "relation" && p.RelationDatabaseID == tasksDB.ID {
			syncedPropID = p.ID
			break
		}
	}
	if syncedPropID == "" {
		t.Fatal("expected automatic synced two-way relation property on projectsDB")
	}

	projRow, err := dbSvc.CreateRow(projectsDB.ID, "Woqu 核心开发", nil)
	if err != nil {
		t.Fatal(err)
	}
	taskRow, err := dbSvc.CreateRow(tasksDB.ID, "实现双向关联", map[string]any{
		"prop_project": []string{projRow.ID},
	})
	if err != nil {
		t.Fatal(err)
	}

	// Check reverse link automatically synced into projRow
	projReloaded, err := pageSvc.GetPage(projRow.ID)
	if err != nil {
		t.Fatal(err)
	}
	linkedTasks := toStringSlice(projReloaded.Properties[syncedPropID])
	if len(linkedTasks) != 1 || linkedTasks[0] != taskRow.ID {
		t.Fatalf("expected projRow synced relation to contain %s, got %+v", taskRow.ID, linkedTasks)
	}

	// Remove link from taskRow -> check reverse link cleared
	if _, err := dbSvc.UpdateRow(tasksDB.ID, taskRow.ID, nil, map[string]any{
		"prop_project": []string{},
	}); err != nil {
		t.Fatal(err)
	}
	projReloaded, _ = pageSvc.GetPage(projRow.ID)
	linkedTasks = toStringSlice(projReloaded.Properties[syncedPropID])
	if len(linkedTasks) != 0 {
		t.Fatalf("expected projRow synced relation cleared, got %+v", linkedTasks)
	}
}

func TestSecurityHardeningClipperShareAssetsAndAuthSettings(t *testing.T) {
	store, cfg := setupTestEnv(t)
	auth := NewAuthService(store, cfg)
	verSvc := NewVersionService(store)
	linkSvc := NewLinkService(store)
	pageSvc := NewPageService(store, verSvc, linkSvc)
	dbSvc := NewDatabaseService(store, pageSvc)
	shareSvc := NewShareService(store, pageSvc, dbSvc)
	clipSvc := NewClipperService(cfg, pageSvc, nil)
	assetSvc := NewAssetService(store, cfg)

	// 1. Auth SetSetting must reject protected keys
	for _, key := range []string{"password_hash", "local_no_auth", "auth_token_version", "ai_routing", "ai_routing_json", ""} {
		if err := auth.SetSetting(key, "true"); err == nil {
			t.Fatalf("expected SetSetting to reject protected key %q", key)
		}
	}

	// 2. Clipper SSRF IPv4/IPv6/zone/CGNAT/trailing-dot/redirect checks
	cfg.AllowPrivateClip = false
	ctx := context.Background()
	blockedHosts := []string{
		"127.0.0.1", "0.1.2.3", "10.0.0.1", "100.64.0.1", "169.254.169.254",
		"192.168.1.1", "198.18.0.1", "224.0.0.1", "::1", "::ffff:127.0.0.1",
		"::1%eth0", "64:ff9b::127.0.0.1", "2001:db8::1", "localhost.", "sub.localhost", "internal.local",
	}
	for _, host := range blockedHosts {
		if err := clipSvc.validateHostSSRF(ctx, host); err == nil {
			t.Fatalf("expected SSRF block for host %q", host)
		}
	}
	if err := clipSvc.validateHostSSRF(ctx, "1.1.1.1"); err != nil {
		t.Fatalf("expected public IP 1.1.1.1 to be allowed: %v", err)
	}
	safeClient := clipSvc.buildSafeHTTPClient()
	redirReq, _ := http.NewRequest(http.MethodGet, "http://100.64.0.5/secret", nil)
	if err := safeClient.CheckRedirect(redirReq, []*http.Request{redirReq}); err == nil {
		t.Fatal("expected redirect to CGNAT IP to be blocked")
	}
	badSchemeReq, _ := http.NewRequest(http.MethodGet, "file:///etc/passwd", nil)
	if err := safeClient.CheckRedirect(badSchemeReq, []*http.Request{badSchemeReq}); err == nil {
		t.Fatal("expected non-http redirect scheme to be blocked")
	}
	_ = url.URL{}

	// 3. Share expiry fail-closed & date normalization & trashed page guard
	p, err := pageSvc.CreatePage(CreatePageInput{Title: "共享文档"})
	if err != nil {
		t.Fatal(err)
	}
	pastDate := "2020-01-01"
	sh, err := shareSvc.CreateOrUpdateShare(p.ID, "pass99", false, &pastDate, true)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := shareSvc.AccessPublicShare(sh.Token, "pass99"); err == nil {
		t.Fatal("expected expired share (YYYY-MM-DD) to be rejected")
	}
	// Corrupted expiry in DB must fail closed
	_, _ = store.DB().Exec(`UPDATE public_shares SET expires_at = 'not-a-date' WHERE id = ?`, sh.ID)
	if _, err := shareSvc.AccessPublicShare(sh.Token, "pass99"); err == nil {
		t.Fatal("expected malformed expires_at to fail closed")
	}
	invalidExp := "invalid-date"
	if _, err := shareSvc.CreateOrUpdateShare(p.ID, "", false, &invalidExp, true); err == nil {
		t.Fatal("expected invalid expiry string to be rejected")
	}

	// 4. AssetService traversal and filename sanitization
	for _, badRel := range []string{
		"../.secrets.json",
		`..\..\woqu.db`,
		"//etc/passwd",
		`C:\Windows\win.ini`,
		"/C:/Windows/win.ini",
		"c:relative.txt",
		`\\server\share\secret.txt`,
		"2026/01/bad\x00.png",
		".",
	} {
		if _, err := assetSvc.ResolvePath(badRel); err == nil {
			t.Fatalf("expected ResolvePath to reject %q", badRel)
		}
	}
	asset, err := assetSvc.SaveUpload(`dir\evil.png`, "", nil, bytes.NewReader([]byte("\x89PNG\r\n\x1a\n")))
	if err != nil {
		t.Fatalf("SaveUpload failed: %v", err)
	}
	if asset.Filename != "evil.png" || !strings.HasSuffix(asset.StoragePath, ".png") {
		t.Fatalf("unexpected sanitized asset: %+v", asset)
	}
	// Spoofed Content-Type: image/png with HTML bytes must be sniffed as text/html
	spoofed, err := assetSvc.SaveUpload("fake.png", "image/png", nil, strings.NewReader("<!DOCTYPE html><html><script>alert(1)</script></html>"))
	if err != nil {
		t.Fatalf("SaveUpload spoofed failed: %v", err)
	}
	if !strings.HasPrefix(strings.ToLower(spoofed.MimeType), "text/html") {
		t.Fatalf("expected sniffed text/html for spoofed upload, got %q", spoofed.MimeType)
	}
}

func TestPageMoveCascadeDeleteRestoreAndDatabaseOrphanCleanup(t *testing.T) {
	store, _ := setupTestEnv(t)
	verSvc := NewVersionService(store)
	linkSvc := NewLinkService(store)
	pageSvc := NewPageService(store, verSvc, linkSvc)
	dbSvc := NewDatabaseService(store, pageSvc)

	// 1. Move cycle detection on both MovePage and UpdatePage
	root, _ := pageSvc.CreatePage(CreatePageInput{Title: "Root"})
	child, _ := pageSvc.CreatePage(CreatePageInput{Title: "Child", ParentID: &root.ID})
	grandchild, _ := pageSvc.CreatePage(CreatePageInput{Title: "Grandchild", ParentID: &child.ID})
	preDeleted, _ := pageSvc.CreatePage(CreatePageInput{Title: "PreDeleted", ParentID: &root.ID})

	if err := pageSvc.MovePage(root.ID, &grandchild.ID, 100); err == nil {
		t.Fatal("expected MovePage cycle error")
	}
	if _, err := pageSvc.UpdatePage(root.ID, UpdatePageInput{ParentID: &grandchild.ID, HasParentID: true}); err == nil {
		t.Fatal("expected UpdatePage cycle error")
	}

	// 2. SoftDelete preDeleted earlier, then SoftDelete root -> RestorePage root
	if err := pageSvc.SoftDelete(preDeleted.ID); err != nil {
		t.Fatal(err)
	}
	time.Sleep(15 * time.Millisecond)
	if err := pageSvc.SoftDelete(root.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := pageSvc.RestorePage(root.ID); err != nil {
		t.Fatal(err)
	}
	// child and grandchild must be restored, while preDeleted remains trashed
	if cReload, _ := pageSvc.GetPage(child.ID); cReload.IsTrashed {
		t.Fatal("expected cascaded child to be restored with root")
	}
	if gReload, _ := pageSvc.GetPage(grandchild.ID); gReload.IsTrashed {
		t.Fatal("expected cascaded grandchild to be restored with root")
	}
	if pReload, _ := pageSvc.GetPage(preDeleted.ID); !pReload.IsTrashed {
		t.Fatal("expected previously trashed child to stay trashed after parent restore")
	}

	// 3. Database two-way backfill on 1-way->2-way upgrade, orphan cleanup on delete, and DB soft-delete cascade
	dbA, _ := dbSvc.CreateDatabase(CreateDatabaseInput{Title: "库A"})
	dbB, _ := dbSvc.CreateDatabase(CreateDatabaseInput{Title: "库B"})
	// Add 1-way relation first
	schemaA := append(dbA.Schema, models.PropertySchema{
		ID:                 "prop_b",
		Name:               "关联B",
		Type:               "relation",
		RelationDatabaseID: dbB.ID,
		IsTwoWay:           false,
	})
	dbA, err := dbSvc.UpdateSchema(dbA.ID, schemaA)
	if err != nil {
		t.Fatal(err)
	}
	rowB, _ := dbSvc.CreateRow(dbB.ID, "B1", nil)
	rowA, _ := dbSvc.CreateRow(dbA.ID, "A1", map[string]any{
		"prop_b": []string{rowB.ID, "nonexistent-row-id"},
	})
	if ids := toStringSlice(rowA.Properties["prop_b"]); len(ids) != 1 || ids[0] != rowB.ID {
		t.Fatalf("expected invalid relation target filtered out, got %+v", ids)
	}

	// Upgrade 1-way relation to 2-way -> verify rowB is backfilled!
	for i := range dbA.Schema {
		if dbA.Schema[i].ID == "prop_b" {
			dbA.Schema[i].IsTwoWay = true
		}
	}
	dbA, err = dbSvc.UpdateSchema(dbA.ID, dbA.Schema)
	if err != nil {
		t.Fatal(err)
	}
	var syncedPropID string
	for _, p := range dbA.Schema {
		if p.ID == "prop_b" {
			syncedPropID = p.SyncedPropertyID
		}
	}
	rowBReloaded, _ := pageSvc.GetPage(rowB.ID)
	if got := toStringSlice(rowBReloaded.Properties[syncedPropID]); len(got) != 1 || got[0] != rowA.ID {
		t.Fatalf("expected backfilled two-way relation on rowB, got %+v", got)
	}

	// Delete rowA -> verify rowB's synced link is cleaned up
	if err := dbSvc.DeleteRow(dbA.ID, rowA.ID); err != nil {
		t.Fatal(err)
	}
	rowBReloaded, _ = pageSvc.GetPage(rowB.ID)
	if got := toStringSlice(rowBReloaded.Properties[syncedPropID]); len(got) != 0 {
		t.Fatalf("expected rowB link cleaned after DeleteRow(rowA), got %+v", got)
	}

	// Soft-deleting dbB's host page cascades to rowB and cleans incoming links, restoring restores rowB
	if err := pageSvc.SoftDelete(*dbB.PageID); err != nil {
		t.Fatal(err)
	}
	if rowBTrashed, _ := pageSvc.GetPage(rowB.ID); !rowBTrashed.IsTrashed {
		t.Fatal("expected rowB trashed when dbB page soft-deleted")
	}
	if _, err := pageSvc.RestorePage(*dbB.PageID); err != nil {
		t.Fatal(err)
	}
	if rowBRestored, _ := pageSvc.GetPage(rowB.ID); rowBRestored.IsTrashed {
		t.Fatal("expected rowB restored when dbB page restored")
	}

	// Self-relation cleanup when removing primary column
	selfSchema := append(dbB.Schema, models.PropertySchema{
		ID:                 "prop_self",
		Name:               "父任务",
		Type:               "relation",
		RelationDatabaseID: dbB.ID,
		IsTwoWay:           true,
	})
	dbB, err = dbSvc.UpdateSchema(dbB.ID, selfSchema)
	if err != nil {
		t.Fatal(err)
	}
	if len(dbB.Schema) != len(selfSchema)+1 {
		t.Fatalf("expected reverse self-relation added, got %d cols", len(dbB.Schema))
	}
	// Remove prop_self only -> reverse self-relation must also be removed
	var withoutSelf []models.PropertySchema
	for _, p := range dbB.Schema {
		if p.ID != "prop_self" {
			withoutSelf = append(withoutSelf, p)
		}
	}
	dbB, err = dbSvc.UpdateSchema(dbB.ID, withoutSelf)
	if err != nil {
		t.Fatal(err)
	}
	for _, p := range dbB.Schema {
		if p.Type == "relation" && p.RelationDatabaseID == dbB.ID {
			t.Fatalf("expected self-relation reverse column removed too, still found %+v", p)
		}
	}

	// PermanentDelete dbA removes all its rows cleanly
	if err := pageSvc.PermanentDelete(*dbA.PageID); err != nil {
		t.Fatal(err)
	}
	var leftRows int
	_ = store.DB().QueryRow(`SELECT count(*) FROM pages WHERE database_id = ?`, dbA.ID).Scan(&leftRows)
	if leftRows != 0 {
		t.Fatalf("expected 0 orphan rows after PermanentDelete(dbA), got %d", leftRows)
	}
}

func TestSearchIOXSSAndNotionNesting(t *testing.T) {
	store, cfg := setupTestEnv(t)
	verSvc := NewVersionService(store)
	linkSvc := NewLinkService(store)
	pageSvc := NewPageService(store, verSvc, linkSvc)
	dbSvc := NewDatabaseService(store, pageSvc)
	searchSvc := NewSearchService(store)
	assetSvc := NewAssetService(store, cfg)
	ioSvc := NewIOService(pageSvc, dbSvc, assetSvc)

	// 1. LIKE wildcard escaping (% and _)
	_, _ = pageSvc.CreatePage(CreatePageInput{Title: "100% 完成度"})
	_, _ = pageSvc.CreatePage(CreatePageInput{Title: "普通页面"})
	hits, err := searchSvc.SearchPages(context.Background(), "100%", 10)
	if err != nil || len(hits) != 1 || hits[0].Title != "100% 完成度" {
		t.Fatalf("expected exact wildcard-escaped hit for '100%%', got %+v err=%v", hits, err)
	}

	// 2. CosineSimilarity NaN/Inf safety
	if got := CosineSimilarity([]float32{float32(math.NaN()), 1}, []float32{1, 1}); got != 0 {
		t.Fatalf("expected 0 for NaN vector, got %v", got)
	}

	// 3. SearchChunks current_page ranks >topK chunks without truncating
	var longMD strings.Builder
	for i := 1; i <= 10; i++ {
		fmt.Fprintf(&longMD, "## 章节 %d\n\n这里是一些常规说明文本，用来填充第 %d 节的长度。", i, i)
		longMD.WriteString(strings.Repeat("补充说明文本。", 60))
		if i == 9 {
			longMD.WriteString(" 关键暗号：AURORA_TOKEN_999 ")
		}
		longMD.WriteString("\n\n")
	}
	longPage, err := pageSvc.CreatePage(CreatePageInput{
		Title:       "长文档",
		ContentJSON: MarkdownToTipTap(longMD.String()),
	})
	if err != nil {
		t.Fatal(err)
	}
	cits, err := searchSvc.SearchChunks(context.Background(), "AURORA_TOKEN_999", "current_page", longPage.ID, 3)
	if err != nil || len(cits) == 0 {
		t.Fatalf("expected citations on long page, got %+v err=%v", cits, err)
	}
	if !strings.Contains(cits[0].Snippet, "AURORA_TOKEN_999") {
		t.Fatalf("expected top ranked chunk to contain AURORA_TOKEN_999, got %q", cits[0].Snippet)
	}

	// 4. Markdown inline parser [[page]] + [link](url) and javascript: sanitization
	parsed := MarkdownToTipTap("参考 [[架构]] 和 [正常](https://example.com) 与 [恶意](javascript:alert(1))\n\n![x](javascript:alert(2))")
	if strings.Contains(string(parsed), "javascript:") {
		t.Fatalf("expected javascript: URLs stripped during markdown parse: %s", string(parsed))
	}
	if !strings.Contains(string(parsed), "[[架构]]") {
		t.Fatalf("expected [[架构]] preserved when followed by link: %s", string(parsed))
	}

	// Export HTML XSS sanitization
	xssDoc := json.RawMessage(`{"type":"doc","content":[{"type":"paragraph","content":[{"type":"text","text":"click","marks":[{"type":"link","attrs":{"href":"JaVaScRiPt:alert(1)"}}]}]}]}`)
	xssPage, _ := pageSvc.CreatePage(CreatePageInput{Title: "XSS测试", ContentJSON: xssDoc})
	_, htmlOut, err := ioSvc.ExportPageHTML(xssPage.ID)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(strings.ToLower(htmlOut), "javascript:") {
		t.Fatalf("expected exported HTML to strip javascript: href, got %s", htmlOut)
	}

	// 5. Notion Zip: ignore __MACOSX and nest Parent/Child under Parent.md without duplicate folder
	var zbuf bytes.Buffer
	zw := zip.NewWriter(&zbuf)
	fMac, _ := zw.Create("__MACOSX/._Ignored.md")
	_, _ = fMac.Write([]byte("binary macos appledouble"))
	fParent, _ := zw.Create("父页面 11111111111111111111111111111111.md")
	_, _ = fParent.Write([]byte("\ufeff# 父页面\n\n父内容"))
	fChild, _ := zw.Create("父页面 11111111111111111111111111111111/子页面 22222222222222222222222222222222.md")
	_, _ = fChild.Write([]byte("# 子页面\n\n子内容"))
	_ = zw.Close()

	sum, err := ioSvc.ImportNotionZip(bytes.NewReader(zbuf.Bytes()), int64(zbuf.Len()), nil)
	if err != nil {
		t.Fatalf("ImportNotionZip failed: %v", err)
	}
	if sum.PagesCreated != 2 {
		t.Fatalf("expected exactly 2 pages (no duplicate folder & no __MACOSX), got %d", sum.PagesCreated)
	}
	childPage, _ := pageSvc.GetPage(sum.PageIDs[1])
	if childPage.ParentID == nil || *childPage.ParentID != sum.PageIDs[0] {
		t.Fatalf("expected child page nested directly under parent page %s, got %+v", sum.PageIDs[0], childPage.ParentID)
	}
}
