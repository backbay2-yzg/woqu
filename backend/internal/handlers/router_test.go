package handlers

import (
	"bytes"
	"encoding/json"
	"io"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"woqu/backend/internal/config"
	"woqu/backend/internal/db"
	"woqu/backend/internal/models"
	"woqu/backend/internal/services"
)

func newTestServer(t *testing.T) (*Server, http.Handler) {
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

	authSvc := services.NewAuthService(store, cfg)
	verSvc := services.NewVersionService(store)
	linkSvc := services.NewLinkService(store)
	pageSvc := services.NewPageService(store, verSvc, linkSvc)
	dbSvc := services.NewDatabaseService(store, pageSvc)
	searchSvc := services.NewSearchService(store)
	aiSvc := services.NewAIService(store, cfg, pageSvc, dbSvc)
	agentSvc := services.NewAIAgentService(store, aiSvc, searchSvc, pageSvc, dbSvc, verSvc)
	tplSvc := services.NewTemplateService(store, pageSvc)
	shareSvc := services.NewShareService(store, pageSvc, dbSvc)
	clipSvc := services.NewClipperService(cfg, pageSvc, aiSvc)
	assetSvc := services.NewAssetService(store, cfg)
	ioSvc := services.NewIOService(pageSvc, dbSvc, assetSvc)

	srv := &Server{
		Cfg: cfg, Store: store, Auth: authSvc, Pages: pageSvc, Versions: verSvc,
		Links: linkSvc, DBs: dbSvc, Search: searchSvc, AI: aiSvc, Agent: agentSvc,
		Template: tplSvc, Share: shareSvc, Clipper: clipSvc, IO: ioSvc, Assets: assetSvc,
	}
	return srv, NewRouter(srv)
}

func setupAuthCookie(t *testing.T, router http.Handler, password string) *http.Cookie {
	t.Helper()
	setupBody, _ := json.Marshal(map[string]any{
		"password":       password,
		"workspace_name": "测试空间",
	})
	req := httptest.NewRequest(http.MethodPost, "/api/v1/auth/setup", bytes.NewReader(setupBody))
	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("setup failed: %d %s", rec.Code, rec.Body.String())
	}
	cookies := rec.Result().Cookies()
	if len(cookies) == 0 {
		t.Fatal("expected auth cookie after setup")
	}
	return cookies[0]
}

func TestHTTPAPIAuthPagesDatabaseAndShare(t *testing.T) {
	srv, router := newTestServer(t)

	// 1. Unauthenticated request to protected endpoint returns 401
	req := httptest.NewRequest(http.MethodGet, "/api/v1/pages/tree", nil)
	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, req)
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("expected 401 before auth, got %d", rec.Code)
	}

	// 2. Setup workspace and get auth cookie
	authCookie := setupAuthCookie(t, router, "woqu1234")

	// 3. Authenticated pages tree (seeded welcome page + sample db)
	req = httptest.NewRequest(http.MethodGet, "/api/v1/pages/tree", nil)
	req.AddCookie(authCookie)
	rec = httptest.NewRecorder()
	router.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("pages/tree failed: %d", rec.Code)
	}
	var tree []map[string]any
	_ = json.Unmarshal(rec.Body.Bytes(), &tree)
	if len(tree) < 2 {
		t.Fatalf("expected seeded welcome pages, got %d", len(tree))
	}

	// 4. Search seeded Chinese keyword
	req = httptest.NewRequest(http.MethodGet, "/api/v1/search?q=%E7%9C%8B%E6%9D%BF", nil) // "看板"
	req.AddCookie(authCookie)
	rec = httptest.NewRecorder()
	router.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("search failed: %d", rec.Code)
	}
	var hits []map[string]any
	_ = json.Unmarshal(rec.Body.Bytes(), &hits)
	if len(hits) == 0 {
		t.Fatal("expected search hit for '看板'")
	}

	// 5. Fetch models & create/update AI provider
	mockAI := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1/Model" {
			http.NotFound(w, r)
			return
		}
		if r.Header.Get("Authorization") != "Bearer sk-router-key-9999" {
			http.Error(w, "bad auth", http.StatusUnauthorized)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{
			"data": []map[string]any{
				{"id": "workbuddy/auto"},
				{"id": "qwen-max"},
			},
		})
	}))
	defer mockAI.Close()

	fetchBody, _ := json.Marshal(map[string]any{
		"provider_type": "openai_compatible",
		"base_url":      mockAI.URL + "/v1",
		"api_key":       "sk-router-key-9999",
	})
	req = httptest.NewRequest(http.MethodPost, "/api/v1/ai/providers/models", bytes.NewReader(fetchBody))
	req.AddCookie(authCookie)
	rec = httptest.NewRecorder()
	router.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("POST /api/v1/ai/providers/models failed: %d %s", rec.Code, rec.Body.String())
	}
	var fetched services.FetchModelsResult
	if err := json.Unmarshal(rec.Body.Bytes(), &fetched); err != nil {
		t.Fatalf("decode FetchModelsResult failed: %v", err)
	}
	if len(fetched.Models) != 2 {
		t.Fatalf("expected 2 fetched models, got %+v", fetched)
	}

	createProvBody, _ := json.Marshal(map[string]any{
		"name":          "本地服务",
		"provider_type": "openai_compatible",
		"base_url":      mockAI.URL + "/v1",
		"api_key":       "sk-router-key-9999",
		"models":        fetched.Models,
	})
	req = httptest.NewRequest(http.MethodPost, "/api/v1/ai/providers", bytes.NewReader(createProvBody))
	req.AddCookie(authCookie)
	rec = httptest.NewRecorder()
	router.ServeHTTP(rec, req)
	if rec.Code != http.StatusCreated {
		t.Fatalf("POST /api/v1/ai/providers failed: %d %s", rec.Code, rec.Body.String())
	}
	var createdProv models.AIProvider
	if err := json.Unmarshal(rec.Body.Bytes(), &createdProv); err != nil {
		t.Fatalf("decode AIProvider failed: %v", err)
	}
	if !createdProv.HasAPIKey || len(createdProv.Models) != 2 {
		t.Fatalf("unexpected created provider: %+v", createdProv)
	}

	// PATCH without api_key preserves saved encrypted key
	patchBody, _ := json.Marshal(map[string]any{
		"name":   "本地服务-已更新",
		"models": []string{"workbuddy/auto"},
	})
	req = httptest.NewRequest(http.MethodPatch, "/api/v1/ai/providers/"+createdProv.ID, bytes.NewReader(patchBody))
	req.AddCookie(authCookie)
	rec = httptest.NewRecorder()
	router.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("PATCH /api/v1/ai/providers/{id} failed: %d %s", rec.Code, rec.Body.String())
	}
	var updatedProv models.AIProvider
	if err := json.Unmarshal(rec.Body.Bytes(), &updatedProv); err != nil {
		t.Fatalf("decode updated AIProvider failed: %v", err)
	}
	if !updatedProv.HasAPIKey || updatedProv.APIKeyMasked != createdProv.APIKeyMasked {
		t.Fatalf("expected preserved API key after patch, got %+v", updatedProv)
	}
	if updatedProv.Name != "本地服务-已更新" || len(updatedProv.Models) != 1 || updatedProv.Models[0] != "workbuddy/auto" {
		t.Fatalf("unexpected updated provider fields: %+v", updatedProv)
	}

	// 6. Protected settings key rejection via PATCH /api/v1/settings
	for _, key := range []string{"local_no_auth", "ai_routing_json", "auth_token_version"} {
		badSettingsBody, _ := json.Marshal(map[string]any{
			"settings": map[string]string{key: "true"},
		})
		req = httptest.NewRequest(http.MethodPatch, "/api/v1/settings", bytes.NewReader(badSettingsBody))
		req.AddCookie(authCookie)
		rec = httptest.NewRecorder()
		router.ServeHTTP(rec, req)
		if rec.Code != http.StatusBadRequest {
			t.Fatalf("expected 400 when setting protected %s key, got %d %s", key, rec.Code, rec.Body.String())
		}
	}

	// 7. Public share verify rejects empty password with 401
	pageResp, _ := srv.Pages.CreatePage(services.CreatePageInput{Title: "公开分享页"})
	sh, err := srv.Share.CreateOrUpdateShare(pageResp.ID, "secret77", false, nil, true)
	if err != nil {
		t.Fatal(err)
	}
	emptyVerifyBody, _ := json.Marshal(map[string]string{"password": ""})
	req = httptest.NewRequest(http.MethodPost, "/api/v1/public/share/"+sh.Token+"/verify", bytes.NewReader(emptyVerifyBody))
	rec = httptest.NewRecorder()
	router.ServeHTTP(rec, req)
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("expected 401 on empty share verify password, got %d %s", rec.Code, rec.Body.String())
	}
	rightVerifyBody, _ := json.Marshal(map[string]string{"password": "secret77"})
	req = httptest.NewRequest(http.MethodPost, "/api/v1/public/share/"+sh.Token+"/verify", bytes.NewReader(rightVerifyBody))
	rec = httptest.NewRecorder()
	router.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200 on right share verify password, got %d %s", rec.Code, rec.Body.String())
	}

	// 8. Page PATCH cycle detection returns 400, missing page returns 404
	pA, _ := srv.Pages.CreatePage(services.CreatePageInput{Title: "A"})
	pB, _ := srv.Pages.CreatePage(services.CreatePageInput{Title: "B", ParentID: &pA.ID})
	cycleBody, _ := json.Marshal(map[string]any{"parent_id": pB.ID})
	req = httptest.NewRequest(http.MethodPatch, "/api/v1/pages/"+pA.ID, bytes.NewReader(cycleBody))
	req.AddCookie(authCookie)
	rec = httptest.NewRecorder()
	router.ServeHTTP(rec, req)
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 on page parent cycle via PATCH, got %d %s", rec.Code, rec.Body.String())
	}
	req = httptest.NewRequest(http.MethodPatch, "/api/v1/pages/nonexistent-id", bytes.NewReader([]byte(`{"title":"x"}`)))
	req.AddCookie(authCookie)
	rec = httptest.NewRecorder()
	router.ServeHTTP(rec, req)
	if rec.Code != http.StatusNotFound {
		t.Fatalf("expected 404 on missing page PATCH, got %d", rec.Code)
	}

	// 9. Upload serving security headers (nosniff + sandbox CSP + attachment for svg & xhtml)
	svgAsset, err := srv.Assets.SaveUpload("icon.svg", "image/svg+xml", nil, strings.NewReader("<svg/>"))
	if err != nil {
		t.Fatal(err)
	}
	req = httptest.NewRequest(http.MethodGet, svgAsset.URL, nil)
	req.AddCookie(authCookie)
	rec = httptest.NewRecorder()
	router.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK ||
		rec.Header().Get("X-Content-Type-Options") != "nosniff" ||
		rec.Header().Get("Content-Security-Policy") != "default-src 'none'; sandbox" ||
		rec.Header().Get("Content-Disposition") != "attachment" {
		t.Fatalf("missing security headers on svg upload: code=%d headers=%v", rec.Code, rec.Header())
	}
	xhtmlPath := filepath.Join(srv.Cfg.UploadsDir, "evil.xhtml")
	_ = os.WriteFile(xhtmlPath, []byte(`<html xmlns="http://www.w3.org/1999/xhtml"><script>alert(1)</script></html>`), 0o644)
	req = httptest.NewRequest(http.MethodGet, "/uploads/evil.xhtml", nil)
	req.AddCookie(authCookie)
	rec = httptest.NewRecorder()
	router.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK || rec.Header().Get("Content-Disposition") != "attachment" || rec.Header().Get("Content-Security-Policy") != "default-src 'none'; sandbox" {
		t.Fatalf("expected attachment + sandbox on .xhtml upload: code=%d headers=%v", rec.Code, rec.Header())
	}

	// 10. Bearer fallback when stale/invalid cookie is present + Dev CORS origin restriction
	tok, err := srv.Auth.Login("woqu1234")
	if err != nil {
		t.Fatal(err)
	}
	req = httptest.NewRequest(http.MethodGet, "/api/v1/pages/tree", nil)
	req.AddCookie(&http.Cookie{Name: "woqu_token", Value: "invalid.jwt.token"})
	req.Header.Set("Authorization", "Bearer "+tok)
	rec = httptest.NewRecorder()
	router.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("expected Bearer fallback to succeed despite stale cookie, got %d", rec.Code)
	}

	srv.Cfg.DevMode = true
	devRouter := NewRouter(srv)
	req = httptest.NewRequest(http.MethodOptions, "/api/v1/pages/tree", nil)
	req.Header.Set("Origin", "https://evil.example")
	rec = httptest.NewRecorder()
	devRouter.ServeHTTP(rec, req)
	if rec.Header().Get("Access-Control-Allow-Origin") != "" {
		t.Fatalf("expected evil origin rejected in Dev CORS, got %q", rec.Header().Get("Access-Control-Allow-Origin"))
	}
	req = httptest.NewRequest(http.MethodOptions, "/api/v1/pages/tree", nil)
	req.Header.Set("Origin", "http://localhost:5173")
	rec = httptest.NewRecorder()
	devRouter.ServeHTTP(rec, req)
	if rec.Header().Get("Access-Control-Allow-Origin") != "http://localhost:5173" {
		t.Fatalf("expected localhost origin allowed in Dev CORS, got %q", rec.Header().Get("Access-Control-Allow-Origin"))
	}
}

func TestHealthEndpointBackupPOSTAndStreamingRestore(t *testing.T) {
	srv, router := newTestServer(t)
	authCookie := setupAuthCookie(t, router, "woqu1234")

	// Health returns 200 with version metadata
	req := httptest.NewRequest(http.MethodGet, "/api/v1/health", nil)
	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200 on health, got %d %s", rec.Code, rec.Body.String())
	}
	var health map[string]string
	_ = json.Unmarshal(rec.Body.Bytes(), &health)
	if health["status"] != "ok" || health["version"] == "" || health["commit"] == "" || health["build_time"] == "" {
		t.Fatalf("unexpected health payload: %+v", health)
	}

	// Create a marker page, download backup via POST (GET must fail with 405)
	marker, err := srv.Pages.CreatePage(services.CreatePageInput{Title: "备份测试页"})
	if err != nil {
		t.Fatal(err)
	}

	req = httptest.NewRequest(http.MethodGet, "/api/v1/backup/download", nil)
	req.AddCookie(authCookie)
	rec = httptest.NewRecorder()
	router.ServeHTTP(rec, req)
	if rec.Code != http.StatusMethodNotAllowed {
		t.Fatalf("expected 405 on GET /backup/download, got %d", rec.Code)
	}

	req = httptest.NewRequest(http.MethodPost, "/api/v1/backup/download", nil)
	req.AddCookie(authCookie)
	rec = httptest.NewRecorder()
	router.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK || rec.Header().Get("Content-Type") != "application/zip" {
		t.Fatalf("POST /backup/download failed: code=%d ct=%q", rec.Code, rec.Header().Get("Content-Type"))
	}
	backupBytes := append([]byte(nil), rec.Body.Bytes()...)

	// Delete marker page, then restore via streaming multipart POST /api/v1/backup/restore
	if err := srv.Pages.PermanentDelete(marker.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := srv.Pages.GetPage(marker.ID); err == nil {
		t.Fatal("expected marker page deleted before restore")
	}

	var mpBuf bytes.Buffer
	mw := multipart.NewWriter(&mpBuf)
	part, err := mw.CreateFormFile("file", "woqu-backup.zip")
	if err != nil {
		t.Fatal(err)
	}
	_, _ = io.Copy(part, bytes.NewReader(backupBytes))
	_ = mw.Close()

	req = httptest.NewRequest(http.MethodPost, "/api/v1/backup/restore", &mpBuf)
	req.Header.Set("Content-Type", mw.FormDataContentType())
	req.AddCookie(authCookie)
	rec = httptest.NewRecorder()
	router.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("POST /backup/restore failed: %d %s", rec.Code, rec.Body.String())
	}

	restored, err := srv.Pages.GetPage(marker.ID)
	if err != nil || restored.Title != "备份测试页" {
		t.Fatalf("expected marker page restored, got %+v err=%v", restored, err)
	}

	// Closed DB causes health endpoint to return 503
	_ = srv.Store.Close()
	req = httptest.NewRequest(http.MethodGet, "/api/v1/health", nil)
	rec = httptest.NewRecorder()
	router.ServeHTTP(rec, req)
	if rec.Code != http.StatusServiceUnavailable {
		t.Fatalf("expected 503 when DB closed, got %d", rec.Code)
	}
}

func TestUploadsAccessControlAndShareCookie(t *testing.T) {
	srv, router := newTestServer(t)
	authCookie := setupAuthCookie(t, router, "woqu1234")

	sharedPage, _ := srv.Pages.CreatePage(services.CreatePageInput{Title: "分享含图页"})
	privatePage, _ := srv.Pages.CreatePage(services.CreatePageInput{Title: "私密页面"})

	sharedAsset, err := srv.Assets.SaveUpload("shared.png", "image/png", &sharedPage.ID, bytes.NewReader([]byte("\x89PNG\r\n\x1a\n")))
	if err != nil {
		t.Fatal(err)
	}
	privateAsset, err := srv.Assets.SaveUpload("secret.png", "image/png", &privatePage.ID, bytes.NewReader([]byte("\x89PNG\r\n\x1a\n")))
	if err != nil {
		t.Fatal(err)
	}

	// Unauthenticated request to /uploads/* returns 401
	req := httptest.NewRequest(http.MethodGet, sharedAsset.URL, nil)
	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, req)
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("expected 401 for unauthenticated upload fetch, got %d", rec.Code)
	}

	// Owner can access both uploads
	req = httptest.NewRequest(http.MethodGet, privateAsset.URL, nil)
	req.AddCookie(authCookie)
	rec = httptest.NewRecorder()
	router.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200 for owner upload fetch, got %d", rec.Code)
	}

	// Create password-protected share for sharedPage
	sh, err := srv.Share.CreateOrUpdateShare(sharedPage.ID, "sharepass88", false, nil, true)
	if err != nil {
		t.Fatal(err)
	}

	// Verify share password -> receives signed woqu_share_* cookie
	verifyBody, _ := json.Marshal(map[string]string{"password": "sharepass88"})
	req = httptest.NewRequest(http.MethodPost, "/api/v1/public/share/"+sh.Token+"/verify", bytes.NewReader(verifyBody))
	rec = httptest.NewRecorder()
	router.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("share verify failed: %d %s", rec.Code, rec.Body.String())
	}
	var shareCookie *http.Cookie
	for _, c := range rec.Result().Cookies() {
		if strings.HasPrefix(c.Name, shareCookiePrefix) {
			shareCookie = c
			break
		}
	}
	if shareCookie == nil {
		t.Fatal("expected signed woqu_share_* cookie on unlocked public share")
	}

	// Share cookie grants access to sharedPage's asset
	req = httptest.NewRequest(http.MethodGet, sharedAsset.URL, nil)
	req.AddCookie(shareCookie)
	rec = httptest.NewRecorder()
	router.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200 for shared asset with valid share cookie, got %d %s", rec.Code, rec.Body.String())
	}

	// Share cookie MUST NOT grant access to privatePage's asset
	req = httptest.NewRequest(http.MethodGet, privateAsset.URL, nil)
	req.AddCookie(shareCookie)
	rec = httptest.NewRecorder()
	router.ServeHTTP(rec, req)
	if rec.Code != http.StatusForbidden {
		t.Fatalf("expected 403 for unrelated private asset with share cookie, got %d", rec.Code)
	}

	// After revoking share, old share cookie must immediately lose access
	if err := srv.Share.RevokeShare(sharedPage.ID); err != nil {
		t.Fatal(err)
	}
	req = httptest.NewRequest(http.MethodGet, sharedAsset.URL, nil)
	req.AddCookie(shareCookie)
	rec = httptest.NewRecorder()
	router.ServeHTTP(rec, req)
	if rec.Code != http.StatusForbidden {
		t.Fatalf("expected 403 after share revoked, got %d", rec.Code)
	}
}

func TestRateLimitSessionRevocationReindexAndViewOwnershipHTTP(t *testing.T) {
	srv, router := newTestServer(t)
	authCookie := setupAuthCookie(t, router, "password123")

	// 1. Reindex without embedding configured must return 200 (not 400)
	srv.Search.SetEmbedFunc(srv.AI.ComputeEmbeddings)
	req := httptest.NewRequest(http.MethodPost, "/api/v1/search/reindex", nil)
	req.AddCookie(authCookie)
	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200 on reindex without embedding configured, got %d %s", rec.Code, rec.Body.String())
	}
	var reindexResp map[string]any
	_ = json.Unmarshal(rec.Body.Bytes(), &reindexResp)
	if reindexResp["fts_reindexed"] != true || reindexResp["embeddings_reindexed"] != false {
		t.Fatalf("unexpected reindex response: %+v", reindexResp)
	}

	// 2. Database view ownership check and last-view deletion protection
	db1, _ := srv.DBs.CreateDatabase(services.CreateDatabaseInput{Title: "DB1"})
	db2, _ := srv.DBs.CreateDatabase(services.CreateDatabaseInput{Title: "DB2"})
	views1, _ := srv.DBs.ListViews(db1.ID)
	if len(views1) < 2 {
		t.Fatalf("expected default views, got %d", len(views1))
	}
	// Updating db1's view via db2's URL must return 404
	req = httptest.NewRequest(http.MethodPatch, "/api/v1/databases/"+db2.ID+"/views/"+views1[0].ID, strings.NewReader(`{"name":"hack"}`))
	req.AddCookie(authCookie)
	rec = httptest.NewRecorder()
	router.ServeHTTP(rec, req)
	if rec.Code != http.StatusNotFound {
		t.Fatalf("expected 404 for cross-db view update, got %d %s", rec.Code, rec.Body.String())
	}
	// Deleting down to the last view works, then deleting the last view returns 400
	for i := 0; i < len(views1)-1; i++ {
		req = httptest.NewRequest(http.MethodDelete, "/api/v1/databases/"+db1.ID+"/views/"+views1[i].ID, nil)
		req.AddCookie(authCookie)
		rec = httptest.NewRecorder()
		router.ServeHTTP(rec, req)
		if rec.Code != http.StatusOK {
			t.Fatalf("expected 200 deleting extra view %d, got %d", i, rec.Code)
		}
	}
	req = httptest.NewRequest(http.MethodDelete, "/api/v1/databases/"+db1.ID+"/views/"+views1[len(views1)-1].ID, nil)
	req.AddCookie(authCookie)
	rec = httptest.NewRecorder()
	router.ServeHTTP(rec, req)
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 when deleting last database view, got %d %s", rec.Code, rec.Body.String())
	}

	// 3. Password change revokes old token and issues fresh cookie; logout revokes fresh token
	oldTok, err := srv.Auth.Login("password123")
	if err != nil {
		t.Fatal(err)
	}
	cpBody, _ := json.Marshal(map[string]string{
		"current_password": "password123",
		"new_password":     "newpassword456",
	})
	req = httptest.NewRequest(http.MethodPost, "/api/v1/auth/password", bytes.NewReader(cpBody))
	req.AddCookie(authCookie)
	rec = httptest.NewRecorder()
	router.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("change password failed: %d %s", rec.Code, rec.Body.String())
	}
	var freshCookie *http.Cookie
	for _, c := range rec.Result().Cookies() {
		if c.Name == "woqu_token" {
			freshCookie = c
		}
	}
	// Old token must fail with 401
	req = httptest.NewRequest(http.MethodGet, "/api/v1/pages/tree", nil)
	req.Header.Set("Authorization", "Bearer "+oldTok)
	rec = httptest.NewRecorder()
	router.ServeHTTP(rec, req)
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("expected 401 for pre-password-change token, got %d", rec.Code)
	}
	// Fresh cookie works, then logout revokes it
	if freshCookie == nil {
		t.Fatal("expected refreshed auth cookie after password change")
	}
	req = httptest.NewRequest(http.MethodPost, "/api/v1/auth/logout", nil)
	req.AddCookie(freshCookie)
	rec = httptest.NewRecorder()
	router.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("logout failed: %d", rec.Code)
	}
	req = httptest.NewRequest(http.MethodGet, "/api/v1/pages/tree", nil)
	req.AddCookie(freshCookie)
	rec = httptest.NewRecorder()
	router.ServeHTTP(rec, req)
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("expected 401 after logout revoked token, got %d", rec.Code)
	}

	// 4. Rate limiter returns 429 + Retry-After after 10 login attempts from same IP
	for i := 0; i < 10; i++ {
		req = httptest.NewRequest(http.MethodPost, "/api/v1/auth/login", strings.NewReader(`{"password":"wrongpassword"}`))
		req.RemoteAddr = "198.51.100.77:50000"
		rec = httptest.NewRecorder()
		router.ServeHTTP(rec, req)
		if rec.Code != http.StatusUnauthorized {
			t.Fatalf("expected 401 on login attempt %d, got %d", i+1, rec.Code)
		}
	}
	req = httptest.NewRequest(http.MethodPost, "/api/v1/auth/login", strings.NewReader(`{"password":"wrongpassword"}`))
	req.RemoteAddr = "198.51.100.77:50001"
	rec = httptest.NewRecorder()
	router.ServeHTTP(rec, req)
	if rec.Code != http.StatusTooManyRequests || rec.Header().Get("Retry-After") == "" {
		t.Fatalf("expected 429 with Retry-After on 11th login attempt, got %d retry=%q", rec.Code, rec.Header().Get("Retry-After"))
	}
}

func TestPageOptimisticConcurrencyAndOrphanAssetCleanup(t *testing.T) {
	srv, router := newTestServer(t)
	authCookie := setupAuthCookie(t, router, "woqu1234")

	// 1. Optimistic Concurrency Control on PATCH /api/v1/pages/{id}
	page, err := srv.Pages.CreatePage(services.CreatePageInput{
		Title:       "并发编辑测试页",
		ContentJSON: services.MarkdownToTipTap("初始内容"),
	})
	if err != nil {
		t.Fatal(err)
	}
	v1UpdatedAt := page.UpdatedAt

	// Matching expected_updated_at succeeds with 200
	okBody, _ := json.Marshal(map[string]any{
		"title":               "窗口A更新后的标题",
		"expected_updated_at": v1UpdatedAt,
	})
	req := httptest.NewRequest(http.MethodPatch, "/api/v1/pages/"+page.ID, bytes.NewReader(okBody))
	req.AddCookie(authCookie)
	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200 with matching expected_updated_at, got %d %s", rec.Code, rec.Body.String())
	}
	var afterA models.Page
	if err := json.Unmarshal(rec.Body.Bytes(), &afterA); err != nil {
		t.Fatal(err)
	}
	if afterA.UpdatedAt == v1UpdatedAt {
		t.Fatalf("expected updated_at to advance, still %q", afterA.UpdatedAt)
	}

	// Stale expected_updated_at returns 409 Conflict with code=conflict & current_updated_at
	staleBody, _ := json.Marshal(map[string]any{
		"title":               "窗口B陈旧写入",
		"expected_updated_at": v1UpdatedAt,
	})
	req = httptest.NewRequest(http.MethodPatch, "/api/v1/pages/"+page.ID, bytes.NewReader(staleBody))
	req.AddCookie(authCookie)
	rec = httptest.NewRecorder()
	router.ServeHTTP(rec, req)
	if rec.Code != http.StatusConflict {
		t.Fatalf("expected 409 Conflict on stale expected_updated_at, got %d %s", rec.Code, rec.Body.String())
	}
	var conflictResp map[string]any
	if err := json.Unmarshal(rec.Body.Bytes(), &conflictResp); err != nil {
		t.Fatal(err)
	}
	if conflictResp["code"] != "conflict" || conflictResp["current_updated_at"] != afterA.UpdatedAt {
		t.Fatalf("unexpected 409 payload: %+v", conflictResp)
	}
	// Verify page title was not overwritten
	cur, err := srv.Pages.GetPage(page.ID)
	if err != nil || cur.Title != "窗口A更新后的标题" {
		t.Fatalf("stale update should not have mutated page: %+v err=%v", cur, err)
	}

	// Omitted expected_updated_at remains 100% backwards-compatible
	compatBody, _ := json.Marshal(map[string]any{
		"title": "无版本号兼容更新",
	})
	req = httptest.NewRequest(http.MethodPatch, "/api/v1/pages/"+page.ID, bytes.NewReader(compatBody))
	req.AddCookie(authCookie)
	rec = httptest.NewRecorder()
	router.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200 when expected_updated_at is omitted, got %d %s", rec.Code, rec.Body.String())
	}

	// 2. Orphan Asset GC via POST /api/v1/assets/cleanup
	inContent, err := srv.Assets.SaveUpload("in-content.png", "image/png", &page.ID, strings.NewReader("content-img-bytes"))
	if err != nil {
		t.Fatal(err)
	}
	inCover, err := srv.Assets.SaveUpload("in-cover.png", "image/png", &page.ID, strings.NewReader("cover-img-bytes"))
	if err != nil {
		t.Fatal(err)
	}
	inProps, err := srv.Assets.SaveUpload("in-props.png", "image/png", &page.ID, strings.NewReader("props-img-bytes"))
	if err != nil {
		t.Fatal(err)
	}
	inVersion, err := srv.Assets.SaveUpload("in-version.png", "image/png", &page.ID, strings.NewReader("version-img-bytes"))
	if err != nil {
		t.Fatal(err)
	}
	orphanOld, err := srv.Assets.SaveUpload("orphan-old.png", "image/png", nil, strings.NewReader("orphan-old-payload-12345"))
	if err != nil {
		t.Fatal(err)
	}
	orphanRecent, err := srv.Assets.SaveUpload("orphan-recent.png", "image/png", nil, strings.NewReader("orphan-recent-payload"))
	if err != nil {
		t.Fatal(err)
	}

	// Reference inVersion first, snapshot a manual version, then replace content with inContent + cover + props
	verDoc := services.MarkdownToTipTap("![old](" + inVersion.URL + ")")
	if _, err := srv.Pages.UpdatePage(page.ID, services.UpdatePageInput{ContentJSON: &verDoc}); err != nil {
		t.Fatal(err)
	}
	if _, err := srv.Versions.SaveSnapshot(page.ID, "manual", "preserve version asset"); err != nil {
		t.Fatal(err)
	}
	liveDoc := services.MarkdownToTipTap("![live](" + inContent.URL + ")")
	if _, err := srv.Pages.UpdatePage(page.ID, services.UpdatePageInput{
		ContentJSON: &liveDoc,
		CoverURL:    &inCover.URL,
		Properties:  map[string]any{"prop_file": inProps.URL},
	}); err != nil {
		t.Fatal(err)
	}

	// Backdate orphanOld so it exceeds the default 1h minAge
	if _, err := srv.Store.DB().Exec(`UPDATE assets SET created_at = '2020-01-01T00:00:00.000000000Z' WHERE id = ?`, orphanOld.ID); err != nil {
		t.Fatal(err)
	}

	// Default cleanup (minAge = 1h): deletes ONLY orphanOld
	req = httptest.NewRequest(http.MethodPost, "/api/v1/assets/cleanup", nil)
	req.AddCookie(authCookie)
	rec = httptest.NewRecorder()
	router.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("POST /api/v1/assets/cleanup failed: %d %s", rec.Code, rec.Body.String())
	}
	var gcRes1 services.AssetCleanupResult
	if err := json.Unmarshal(rec.Body.Bytes(), &gcRes1); err != nil {
		t.Fatal(err)
	}
	if gcRes1.DeletedCount != 1 || gcRes1.FreedBytes != orphanOld.SizeBytes {
		t.Fatalf("expected 1 old orphan deleted (%d bytes), got %+v", orphanOld.SizeBytes, gcRes1)
	}
	if oldDisk, err := srv.Assets.ResolvePath(orphanOld.StoragePath); err == nil {
		if _, statErr := os.Stat(oldDisk); !os.IsNotExist(statErr) {
			t.Fatalf("expected orphanOld file deleted from disk, statErr=%v", statErr)
		}
	}

	// Immediate force cleanup (?force=1 -> minAge = 0): deletes orphanRecent while preserving all 4 referenced assets
	req = httptest.NewRequest(http.MethodPost, "/api/v1/assets/cleanup?force=1", nil)
	req.AddCookie(authCookie)
	rec = httptest.NewRecorder()
	router.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("POST /api/v1/assets/cleanup?force=1 failed: %d %s", rec.Code, rec.Body.String())
	}
	var gcRes2 services.AssetCleanupResult
	if err := json.Unmarshal(rec.Body.Bytes(), &gcRes2); err != nil {
		t.Fatal(err)
	}
	if gcRes2.DeletedCount != 1 || gcRes2.FreedBytes != orphanRecent.SizeBytes {
		t.Fatalf("expected 1 recent orphan deleted (%d bytes), got %+v", orphanRecent.SizeBytes, gcRes2)
	}

	// Verify all 4 referenced assets still exist in DB and on disk
	for _, kept := range []*models.Asset{inContent, inCover, inProps, inVersion} {
		var cnt int
		if err := srv.Store.DB().QueryRow(`SELECT count(*) FROM assets WHERE id = ?`, kept.ID).Scan(&cnt); err != nil || cnt != 1 {
			t.Fatalf("expected referenced asset %s (%s) preserved in DB, cnt=%d err=%v", kept.Filename, kept.ID, cnt, err)
		}
		p, err := srv.Assets.ResolvePath(kept.StoragePath)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := os.Stat(p); err != nil {
			t.Fatalf("expected referenced asset %s preserved on disk: %v", kept.Filename, err)
		}
	}
}
