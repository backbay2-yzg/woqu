<div align="center">

# ✨ Woqu (我趣文档)

**Self-Hosted Notion & Wolai-Class Knowledge Base · Multidimensional Database · Multi-Model AI & Safe Agent Hub**

**English** | [简体中文](./README.md)

[![CI](https://github.com/backbay2-yzg/woqu/actions/workflows/ci.yml/badge.svg)](https://github.com/backbay2-yzg/woqu/actions/workflows/ci.yml)
[![License: MIT](https://img.shields.io/badge/License-MIT-green.svg?style=flat-square)](./LICENSE)
[![Go](https://img.shields.io/badge/Go-1.24+-00ADD8?style=flat-square&logo=go)](https://go.dev/)
[![React](https://img.shields.io/badge/React-18.3-61DAFB?style=flat-square&logo=react)](https://react.dev/)
[![SQLite](https://img.shields.io/badge/SQLite-FTS5_%2B_Vector-003B57?style=flat-square&logo=sqlite)](https://sqlite.org/)
[![Docker](https://img.shields.io/badge/Docker-Ready-2496ED?style=flat-square&logo=docker)](./Dockerfile)
[![Docs](https://img.shields.io/badge/Docs-GitHub_Pages-2563EB?style=flat-square&logo=githubpages)](https://backbay2-yzg.github.io/woqu/)

[🌐 Interactive Docs (GitHub Pages)](https://backbay2-yzg.github.io/woqu/) · [📖 User Guide](./docs/user-guide.md) · [✏️ Editor Guide](./docs/editor-guide.md) · [🗃️ Database & Formulas](./docs/database-formula.md) · [🤖 AI & Agent Guide](./docs/ai-guide.md) · [🚀 Deployment & API](./docs/deployment.md)

</div>

---

> [!NOTE]
> **Why Woqu?**
> Cloud note-taking apps are convenient, but when you want **full ownership of your knowledge base, offline/intranet deployment, free switching across DeepSeek / OpenAI / Qwen / Claude / Gemini / local Ollama models, and Notion-grade multidimensional databases with crisp typography**, a single-directory, zero-external-database self-hosted binary is the cleanest answer.

---

## ✨ Key Highlights

| Module | Capabilities |
| --- | --- |
| **✏️ Block-Based Rich Text Editor** | Deeply customized TipTap v2 (ProseMirror): 24 `/` slash commands, `[[` bidirectional page links, unique block anchor UUIDs & floating drag handles, **contextual Table toolbar**, **8-color Callouts**, Toggles, 2/3-column layouts, **live Mermaid diagrams**, **KaTeX math**, web bookmarks, file/image uploads, and **inline multidimensional databases** |
| **🗃️ Multidimensional Database** | **Notion unified row model** (every row is a full rich-text page with peek drawer & full-page mode); **Table / Kanban (with `<DragOverlay>` preview) / Calendar / Gallery** views; **18 property types**, **transactional two-way Relations**, **14 Rollup aggregations**, **52-function AST formula engine** (no `eval()`), 12 UI filter operators, and **AI Autofill columns** |
| **🤖 Multi-Model AI & Safe Agent** | Native **OpenAI-compatible** (DeepSeek, OpenAI, DashScope/Qwen, SiliconFlow, local Ollama), **Anthropic Claude**, and **Google Gemini** adapters; remote model discovery (`ModelMultiSelect`); **AES-256-GCM** encrypted API keys; streaming **reasoning (`thinking`)** display, selection Diff preview, one-click page summaries, **FTS5 + Vector RRF hybrid RAG**, and a **read-auto / write-confirmation-card Agent with `pre_ai` snapshots & conflict detection** |
| **🕸️ Knowledge Base Productivity & Reliability** | **Bilingual UI (`zh-CN` / `en`)** with instant switcher, **light / dark / system** theme mode, **optimistic concurrency protection (HTTP 409 Conflict recovery banner)**, **one-click orphan asset garbage collection (`POST /api/v1/assets/cleanup`)**, `Cmd/Ctrl + K` hybrid search, persistent sidebar tree expansion, backlinks & Knowledge Graph, version rollback, templates with content preview, SSRF-protected Web Clipper, password/expiry public shares, Markdown/HTML/PDF export, Notion Export Zip import, and `VACUUM INTO` hot backup & restore |
| **📦 Single-Directory Lightweight Deploy** | Pure Go modular single binary (`CGO_ENABLED=0` + `modernc.org/sqlite` **WAL read/write connection pool separation** + `go:embed` code-split frontend, ~55 kB gzip main entry) or minimal non-root Alpine container; all data lives inside `./data/` for effortless backup and migration |

---

## 🏗️ Architecture

```mermaid
flowchart TB
    User["Browser / Mobile (React 18 + Tailwind v4 + TipTap + Zustand · Bilingual i18n & Lazy Bundles)"]
    User -->|HTTP / SSE / HttpOnly Cookie JWT| Router["Go Chi Modular HTTP Layer (auth / pages / databases / ai / io)"]

    subgraph Services["Backend Core Engines (backend/internal/services)"]
        Auth["Auth, Rate Limit & Workspace Settings (bcrypt + JWT)"]
        Page["Page Tree · Optimistic Concurrency · Snapshots · Backlinks · Templates · Shares"]
        DBEngine["Multidimensional Database Engine (Schema + Two-Way Relation Tx)"]
        Search["Hybrid Search Engine (CJK FTS5 BM25 + Float32 Vector RRF)"]
        AI["Modular Multi-Model Adapters (OpenAI / Claude / Gemini) & Safe Agent"]
        ClipIO["SSRF-Safe Web Clipper · Markdown / Notion Zip IO · Orphan Asset GC"]
    end

    Router --> Services
    Services --> SQLite[("data/woqu.db\nSQLite WAL Read/Write Pools (ReadDB / WriteDB) + FTS5 + Embedding BLOB")]
    Services --> Uploads[("data/uploads/\nLocal Images & Attachments")]
    AI -->|HTTPS SSE / Embeddings| LLM["Cloud LLMs or Local Ollama"]
```

---

## 🚀 Quick Start

### Option 1: Docker Compose (Recommended for Production / NAS / VPS)

```bash
git clone https://github.com/backbay2-yzg/woqu.git
cd woqu
cp .env.example .env   # Optional: customize port, bind address, timezone, secrets
docker compose up -d --build
```

Open `http://localhost:8080`. All persistent data is stored in `./data/`.
Prebuilt multi-arch (`linux/amd64`, `linux/arm64`) images are also published to `ghcr.io/backbay2-yzg/woqu:latest` on release tags.

### Option 2: Build Single Binary (Linux / macOS / Windows)

Requires Go 1.24+, Node.js 20+ (22 recommended), and pnpm:

```bash
# Using Makefile (Linux / macOS)
make build
./woqu --version
./woqu
```

Or step-by-step:

```bash
# 1. Build frontend
cd frontend
pnpm install --frozen-lockfile
pnpm build

# 2. Embed frontend build into Go static directory and compile
cd ..
rm -rf backend/internal/static/dist/*
cp -R frontend/dist/. backend/internal/static/dist/
touch backend/internal/static/dist/.gitkeep
cd backend
CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o ../woqu ./cmd/woqu

# 3. Run (woqu.exe on Windows)
cd ..
./woqu
```

### Option 3: Local Hot-Reload Development

```bash
# Linux / macOS
make dev
# or: ./scripts/dev.sh
```

```powershell
# Windows PowerShell
./scripts/dev.ps1
```

Go backend runs on `:8080`, and Vite dev server runs on `http://localhost:5173` (proxying `/api` and `/uploads`).

---

## 📚 Documentation

- [**🌐 Interactive Web Manual (GitHub Pages)**](https://backbay2-yzg.github.io/woqu/) (`docs/index.html`, also available in-app via `/guide.html`)
- [**📖 User & Productivity Guide (`docs/user-guide.md`)**](./docs/user-guide.md)
- [**✏️ Block Editor Manual (`docs/editor-guide.md`)**](./docs/editor-guide.md)
- [**🗃️ Database & Formula Engine Reference (`docs/database-formula.md`)**](./docs/database-formula.md)
- [**🤖 Multi-Model AI, RAG & Safe Agent Guide (`docs/ai-guide.md`)**](./docs/ai-guide.md)
- [**🚀 Deployment, Reverse Proxy & API Reference (`docs/deployment.md`)**](./docs/deployment.md)

*(Detailed topic guides in `docs/` are currently authored in Chinese; English translations are welcome via PR!)*

---

## 🛠️ Tech Stack

- **Backend**: Go 1.24 · `go-chi/chi/v5` · `modernc.org/sqlite` (pure Go, no CGO) · `golang-jwt/jwt/v5` · `golang.org/x/crypto` · `golang.org/x/net`
- **Frontend**: React 18.3 · TypeScript 5 · Vite 6 · Tailwind CSS v4 · Zustand · React Router v6 · Lucide React
- **Editor & Rendering**: TipTap v2 (`ProseMirror`) · `@dnd-kit` · `lowlight` · `katex` · `mermaid`

---

## 🤝 Contributing & Security

- **Contributing**: Pull requests and issues are welcome! Please read [CONTRIBUTING.md](./CONTRIBUTING.md) and our [Code of Conduct](./CODE_OF_CONDUCT.md).
- **Changelog**: See [CHANGELOG.md](./CHANGELOG.md) for release notes.
- **Security**: Please report vulnerabilities privately following [SECURITY.md](./SECURITY.md).

## 📄 License

Woqu is licensed under the [MIT License](./LICENSE).
