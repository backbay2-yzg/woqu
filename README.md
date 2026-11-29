<div align="center">

# ✨ 我趣文档 Woqu

**对标 Notion 与 Wolai 的私有化自托管知识库 · 多维数据库 · AI 写作与 Agent 中枢**

[English](./README_en.md) | **简体中文**

[![CI](https://github.com/backbay2-yzg/woqu/actions/workflows/ci.yml/badge.svg)](https://github.com/backbay2-yzg/woqu/actions/workflows/ci.yml)
[![License: MIT](https://img.shields.io/badge/License-MIT-green.svg?style=flat-square)](./LICENSE)
[![Go](https://img.shields.io/badge/Go-1.24+-00ADD8?style=flat-square&logo=go)](https://go.dev/)
[![React](https://img.shields.io/badge/React-18.3-61DAFB?style=flat-square&logo=react)](https://react.dev/)
[![SQLite](https://img.shields.io/badge/SQLite-FTS5_%2B_Vector-003B57?style=flat-square&logo=sqlite)](https://sqlite.org/)
[![Docker](https://img.shields.io/badge/Docker-Ready-2496ED?style=flat-square&logo=docker)](./Dockerfile)
[![Docs](https://img.shields.io/badge/Docs-GitHub_Pages-2563EB?style=flat-square&logo=githubpages)](https://backbay2-yzg.github.io/woqu/)

[🌐 在线交互式使用文档 (GitHub Pages)](https://backbay2-yzg.github.io/woqu/) · [📖 上手与效率指南](./docs/user-guide.md) · [✏️ 块级编辑器手册](./docs/editor-guide.md) · [🗃️ 多维表与公式参考](./docs/database-formula.md) · [🤖 AI 与 Agent 指南](./docs/ai-guide.md) · [🚀 部署与 API 文档](./docs/deployment.md)

</div>

---

> [!NOTE]
> **为什么做 Woqu？**
> 市面上的云端笔记在多端同步方面固然方便，但当你需要**完全掌握个人知识资产、离线/内网私有部署、自由切换 DeepSeek / 通义 / Claude / Gemini / 本地 Ollama 大模型、同时又不愿牺牲 Notion 多维表与 Wolai 精致中文排版**时，一个单目录持久化、零外部数据库依赖的自托管系统是最理想的答案。

---

## ✨ 核心亮点全景

| 模块 | 核心能力 |
| --- | --- |
| **✏️ 块级富文本编辑器** | 基于 TipTap (ProseMirror) 深度定制：24 个 `/` 斜杠命令、`[[` 双向链接自动补全、块级 UUID 锚点与悬浮拖拽手柄、**上下文表格悬浮工具栏**；内置 **8 色柔色提示块 (Callout)**、折叠块、2/3 栏分栏、**Mermaid 实时图表**、**KaTeX 数学公式**、网页书签、附件上传及**文档内嵌多维数据库** |
| **🗃️ 完整多维数据库** | **Notion 统一行模型**（每行记录即完整富文本页面，支持侧滑抽屉与全页切换）；支持 **表格 / 看板（含悬浮拖拽预览） / 日历 / 画廊** 4 大视图；覆盖 **18 种字段类型**、**双向 Relation 自动联动**、**14 种 Rollup 汇总**、**52 个函数的 AST 公式引擎**与 **AI 自动填充列** |
| **🤖 多模型 AI 与安全 Agent** | 支持 **OpenAI 兼容**（DeepSeek / 通义千问 / 硅基流动 / Ollama）、**Anthropic Claude**、**Google Gemini** 三协议原生接入；API Key 使用 **AES-256-GCM** 加密落库；提供**划词流式 Diff 预览**、一键页面摘要与待办提取、**FTS5 + 向量 RRF 全库 RAG 问答**，以及 **只读自动执行 + 写操作卡片确认 + `pre_ai` 版本快照与并发冲突检测** 的安全 Agent |
| **🕸️ 知识库效率与可靠性** | **中英双语界面 (`zh-CN` / `en`)** 与 **浅色 / 深色 / 跟随系统 (`system`)** 主题、**乐观并发冲突保护（HTTP 409 恢复横幅）**、**一键清理孤儿附件 (`POST /api/v1/assets/cleanup`)**；提供 `Cmd/Ctrl + K` 中文分词全文检索、页面树展开状态持久化、双向链接与力导向图谱、版本历史回滚、带内容预览的模板中心、SSRF 防护网页剪藏、公开只读分享、Markdown/HTML/PDF 导出、Notion Export Zip 导入与 `VACUUM INTO` 热备份还原 |
| **📦 极致轻量单目录部署** | 后端纯 Go 模块化编译（`CGO_ENABLED=0` + `modernc.org/sqlite` **WAL 读写分离连接池** + `go:embed` 按需懒加载前端，主包仅 ~55 kB gzip），单二进制或单容器即可运行；所有数据集中保存于 `./data/`，备份迁移只需打包一个文件夹 |

---

## 🏗️ 系统架构

```mermaid
flowchart TB
    User["浏览器 / 移动端 (React 18 + Tailwind v4 + TipTap + Zustand · 中英双语 & 懒加载)"]
    User -->|HTTP / SSE / HttpOnly Cookie JWT| Router["Go Chi 模块化路由层 (auth / pages / databases / ai / io)"]

    subgraph Services["后端核心业务引擎 (internal/services)"]
        Auth["认证、限流与工作区设置 (bcrypt + JWT)"]
        Page["页面树 · 乐观并发保护 · 版本快照 · 双向链接 · 模板 · 分享"]
        DBEngine["多维数据库引擎 (Schema + 双向 Relation 事务同步)"]
        Search["混合检索引擎 (CJK FTS5 BM25 + Float32 向量 RRF)"]
        AI["多模型适配与确认式 Agent (OpenAI / Claude / Gemini)"]
        ClipIO["网页剪藏 (SSRF 防护) · Markdown / Notion Zip · 孤儿附件清理"]
    end

    Router --> Services
    Services --> SQLite[("data/woqu.db\nSQLite WAL 读写分离池 (ReadDB / WriteDB) + FTS5 + 向量 BLOB")]
    Services --> Uploads[("data/uploads/\n本地图片与附件")]
    AI -->|HTTPS SSE / Embeddings| LLM["云端大模型或本地 Ollama"]
```

---

## 🚀 三种快速启动方式

### 方式一：Docker Compose 一键部署（推荐生产/NAS/VPS）

```bash
git clone https://github.com/backbay2-yzg/woqu.git
cd woqu
docker compose up -d --build
```

启动后访问 `http://localhost:8080`，数据持久保存在 `./data/` 目录。

### 方式二：Windows / Linux 编译单二进制直接运行

需要 Go 1.24+、Node.js 20+ 与 pnpm：

```bash
# 1. 构建前端静态资源
cd frontend
pnpm install
pnpm build

# 2. 复制静态产物到 Go embed 目录并编译单二进制
cd ..
rm -rf backend/internal/static/dist/*
cp -r frontend/dist/* backend/internal/static/dist/
cd backend
CGO_ENABLED=0 go build -ldflags="-s -w" -o ../woqu ./cmd/woqu

# 3. 启动服务（Windows 下为 woqu.exe）
cd ..
./woqu
```

### 方式三：本地前后端热重载开发（Windows / Linux / macOS）

```bash
# Linux / macOS
make dev
# 或直接运行 ./scripts/dev.sh
```

```powershell
# Windows PowerShell
./scripts/dev.ps1
```

后端监听 `:8080`，Vite 前端开发服务监听 `http://localhost:5173` 并自动代理 `/api` 与 `/uploads`。运行 `./woqu --version` 可查看单二进制构建版本与提交信息。

---

## 📚 完整使用文档索引

> [!TIP]
> 如果你更喜欢**与 Woqu 应用同款的交互式阅读体验**（支持浅/深主题切换、全站搜索、按分类筛选 52 个公式与 24 个斜杠命令），可以直接访问在线文档 [**https://backbay2-yzg.github.io/woqu/**](https://backbay2-yzg.github.io/woqu/)（对应本地 [`docs/index.html`](./docs/index.html)），或在运行中的 Woqu 界面左下角点击 **「使用文档」**。

| 文档 | 适用场景与核心内容 |
| --- | --- |
| [**🌐 在线交互式使用文档 (GitHub Pages)**](https://backbay2-yzg.github.io/woqu/) | 同款三栏浅深双主题阅读器（源码 [`docs/index.html`](./docs/index.html)），内置实时搜索、公式/斜杠命令速查过滤器与大纲导航 |
| [**📖 上手与效率功能指南 (`docs/user-guide.md`)**](./docs/user-guide.md) | 初始化向导、三栏界面、页面树拖拽、全局混合搜索、图谱、版本回滚、模板、剪藏、公开分享、Notion 导入与备份还原 |
| [**✏️ 块级编辑器完全手册 (`docs/editor-guide.md`)**](./docs/editor-guide.md) | 24 个 `/` 斜杠命令全览、`[[` 双向链接、拖拽手柄与块锚点、Callout/Mermaid/KaTeX/分栏/内嵌数据库、划词 Diff 与快捷键 |
| [**🗃️ 多维数据库与公式引擎参考 (`docs/database-formula.md`)**](./docs/database-formula.md) | 表格/看板/日历/画廊四视图、18 种字段类型、双向 Relation、14 种 Rollup 汇总、52 个公式函数完整语法与实战范例 |
| [**🤖 多模型 AI、RAG 与 Agent 指南 (`docs/ai-guide.md`)**](./docs/ai-guide.md) | 7 家模型预设与本地 Ollama 配置、按任务路由、自定义 Prompt 模板、混合 RAG 原理与确认卡片 Agent 安全机制 |
| [**🚀 部署运维、反代与 API 参考 (`docs/deployment.md`)**](./docs/deployment.md) | Docker / 单二进制部署、环境变量表、Nginx/Caddy SSE 反向代理配置、核心 API 清单与常见问题排查 |

---

## 🛠️ 技术栈

- **后端**：Go 1.24 · `go-chi/chi/v5` · `modernc.org/sqlite`（纯 Go SQLite，免 CGO）· `golang-jwt/jwt/v5` · `golang.org/x/crypto` · `golang.org/x/net`
- **前端**：React 18.3 · TypeScript 5 · Vite 6 · Tailwind CSS v4 · Zustand · React Router v6 · Lucide React
- **编辑器与渲染**：TipTap v2 (`ProseMirror`) · `@dnd-kit` · `lowlight` · `katex` · `mermaid`

---

## 🤝 参与贡献与安全反馈

- **贡献指南**：欢迎提交 Issue 与 Pull Request，请先阅读 [CONTRIBUTING.md](./CONTRIBUTING.md) 与 [CODE_OF_CONDUCT.md](./CODE_OF_CONDUCT.md)。
- **变更记录**：查看 [CHANGELOG.md](./CHANGELOG.md) 了解各版本更新详情。
- **安全漏洞**：如发现安全问题，请勿公开提交 Issue，请按照 [SECURITY.md](./SECURITY.md) 私下报告。

## 📄 开源许可

本项目基于 [MIT License](./LICENSE) 开源。
