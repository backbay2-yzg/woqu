# Changelog

All notable changes to **Woqu (我趣文档)** will be documented in this file.

The format is based on [Keep a Changelog](https://keepachangelog.com/en/1.1.0/),
and this project adheres to [Semantic Versioning](https://semver.org/spec/v2.0.0.html).

## [1.0.0] - 2026-11-29

### Added
- **Bilingual UI (`zh-CN` / `en`) & System Theme Mode**: Instant Chinese/English interface switching (`中 / EN`) across authentication, sidebar, settings, and public share pages with browser-language auto-detection; added `light` / `dark` / `system` theme mode syncing dynamically with OS `prefers-color-scheme` across UI chrome, Mermaid diagrams, and Knowledge Graph.
- **Optimistic Concurrency Control & Agent Safety**: Added optional `expected_updated_at` validation to `PATCH /api/v1/pages/{id}` returning HTTP `409 Conflict` (`code: "conflict"`, `current_updated_at`) when concurrent edits occur; paired with a non-destructive editor conflict recovery banner (**Reload Latest** / **Force Save**) and AI Agent `_base_updated_at` conflict detection alongside mandatory `pre_ai` snapshots.
- **Orphan Asset Garbage Collection**: Added authenticated `POST /api/v1/assets/cleanup` (default 1-hour safety window, `?force=1` for immediate cleanup) scanning active pages (`content_json`, `cover_url`, `properties_json`) and `page_versions` to safely prune unreferenced files, exposed via a one-click **Clean Orphan Assets** control in **Settings → General**.
- **Block-Based Rich Text Editor**: TipTap v2 (ProseMirror) editor with 24 `/` slash commands, `[[` bidirectional page links, floating block drag handles & unique block anchor IDs, contextual sticky Table toolbar (insert/delete rows & columns, delete table), 8-color Callouts, Toggles, 2/3-column layouts, syntax-highlighted code blocks, live Mermaid diagrams, KaTeX math blocks, bookmarks, image/file attachments, and inline databases.
- **Multidimensional Database & AST Formula Engine**: Notion-style unified row model with Table, Kanban (with elevated `<DragOverlay>` card preview), Calendar, and Gallery views; 18 property types; transactional two-way Relations; 14 Rollup aggregations; custom 52-function AST formula engine (no `eval()`); AI Autofill columns; and 12 UI filter operators + multi-column sorting.
- **Multi-Model AI Center, RAG & Safe Agent**:
  - Native support for OpenAI-compatible (DeepSeek, OpenAI, DashScope/Qwen, SiliconFlow, local Ollama), Anthropic Claude, and Google Gemini protocols.
  - Remote model discovery (`POST /api/v1/ai/providers/models`) with multi-select model picker (`ModelMultiSelect`).
  - Streaming AI reasoning (`thinking` SSE events), selection Diff preview, one-click page summaries & action items, and customizable prompt templates.
  - Hybrid CJK FTS5 BM25 + Float32 Vector RRF RAG Q&A with clickable citations.
  - Safe confirmation-gated AI Agent with 4 auto-executed read tools, 5 confirmation-card write tools, concurrent-edit conflict warnings, and automatic `pre_ai` version snapshots.
- **Knowledge Base Productivity Tools**: `Cmd/Ctrl + K` global search & command palette, persistent Sidebar folder expansion (`localStorage`) with active-page ancestor auto-expand, interactive force-directed Knowledge Graph, desktop & mobile TOC outline and backlinks overlays, version history & rollback (up to 80 snapshots/page), 5 built-in + custom templates with structured content preview, SSRF-protected Web Clipper, password/expiry public read-only sharing, Markdown/HTML/PDF export, Markdown & Notion Export Zip import, and SQLite `VACUUM INTO` hot backup & restore.
- **Single-Binary & Container Deployment**: Pure Go (`CGO_ENABLED=0` + `modernc.org/sqlite`) with `go:embed` frontend assets, `--version` CLI flag, enhanced `/api/v1/health` endpoint with version and DB readiness status, multi-arch `Dockerfile`, hardened `docker-compose.yml`, cross-platform `Makefile` and `scripts/dev.sh`.
- **Open-Source Release & CI/CD**: MIT `LICENSE`, `SECURITY.md`, `CONTRIBUTING.md`, `CODE_OF_CONDUCT.md`, bilingual `README.md` / `README_en.md`, interactive documentation (`docs/index.html` synced to `frontend/public/guide.html`), GitHub Actions CI & Release workflows, Dependabot, and issue/PR templates.

### Changed & Performance
- **SQLite WAL Read/Write Connection Pool Separation**: Introduced a dedicated `query_only` read pool (`Store.ReadDB()`, `MaxOpenConns=4`) for FTS5/vector search and page tree queries while preserving serialized WAL writes, with automatic `:memory:` fallback and full `Close()` / `Reopen()` / hot-restore lifecycle coordination.
- **Modular Backend & Frontend Architecture**:
  - Decoupled Go backend monoliths (`ai_service.go` split into core, hardened HTTP client, OpenAI, Anthropic, and Gemini modules; `router.go` split into `auth`, `pages`, `databases`, `ai`, and `io` handler files).
  - Decoupled React monoliths (`SettingsModal` split into `GeneralTab`, `AiProvidersTab`, `AiRoutingPromptsTab`, and `SecurityTab`; `CustomNodes` split into dedicated per-node files) and lazy-loaded `DatabaseContainer` & `AiSidebar`, achieving a **~90% main entry bundle reduction** (to **~198 kB** raw / **~55 kB** gzip).
- **Markdown & HTML Export Round-Trip**: Extended `MarkdownToTipTap` with `*italic*`, `~~strikethrough~~`, inline `$math$` (`mathInline`), and single/multi-line `<details><summary>` (`toggle`) parsing; added `mathBlock` and multi-column (`columns`/`column`) rendering & CSS to standalone HTML export.

### Security & Hardening
- Upgraded `golang.org/x/net` to address known HTML parsing vulnerabilities.
- Enforced minimum 8-character (and max 72-byte) password policy with server-side JWT token version revocation on logout and password changes.
- Added IP-based rate limiting on login, initial setup, and public share password verification endpoints.
- Added `WOQU_TRUSTED_PROXIES` and `WOQU_ALLOWED_ORIGINS` environment controls, global HTTP security headers, and strict per-endpoint upload size limits (64MB assets, 16MB/64MB Markdown import, 256MB Notion Zip, 512MB backup).
- Changed backup download to `POST /api/v1/backup/download` for CSRF hardening and improved streaming/temp-file handling for large archive imports and restores.
- Hardened `Dockerfile` with non-root runtime user (`woqu`), strict `--frozen-lockfile`, configurable `GOPROXY` build arg, multi-arch support, and OCI labels.

### Fixed
- Fixed live editor refresh after external updates (version rollback, AI summary insertion, Agent page updates) via `editorRevision`.
- Fixed React Router URL synchronization across Command Palette, Templates, Trash, Import/Export, and Web Clipper modals.
- Wired `/ai_summary` slash command to trigger the page summary card.
- Fixed active page cleanup on sidebar deletion, active AI conversation reload after deletion, workspace appearance save toast clearing, database rename sync in Property Editor modal, and UTF-8 BOM handling in Markdown import.
- Added desktop sidebar collapse control and improved Markdown rendering and error boundary resilience across the frontend.
