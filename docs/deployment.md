# 🚀 部署运维、反向代理与 API 参考

---

## 目录

- [1. Docker Compose 部署（推荐）](#1-docker-compose-部署推荐)
- [2. 单二进制编译与跨平台构建](#2-单二进制编译与跨平台构建)
- [3. 本地开发模式](#3-本地开发模式)
- [4. 环境变量完整参考](#4-环境变量完整参考)
- [5. 生产环境反向代理配置 (Nginx / Caddy)](#5-生产环境反向代理配置-nginx--caddy)
- [6. 数据目录结构与备份策略](#6-数据目录结构与备份策略)
- [7. 核心 REST & SSE API 清单](#7-核心-rest--sse-api-清单)
- [8. 常见问题排查 (FAQ)](#8-常见问题排查-faq)

---

## 1. Docker Compose 部署（推荐）

项目根目录已提供多阶段构建、生产加固的 [`Dockerfile`](../Dockerfile) 与 [`docker-compose.yml`](../docker-compose.yml)：
- **Stage 1 (`node:22-alpine`)**：使用 `pnpm install --frozen-lockfile` 构建 React 前端产物；
- **Stage 2 (`golang:1.24-alpine`)**：启用 `CGO_ENABLED=0`，支持多架构交叉编译（`linux/amd64`、`linux/arm64`）、可选 `GOPROXY` 构建参数与版本 `-ldflags` 注入，将前端 `dist` 通过 `go:embed` 内嵌编译为静态二进制；
- **Stage 3 (`alpine:3.21`)**：以非 root 用户 `woqu` (UID/GID 1000) 运行，仅保留单二进制、CA 证书与时区数据，自带动态端口 `/api/v1/health` 健康检查与 OCI 镜像标签。

### 启动命令
```bash
git clone https://github.com/backbay2-yzg/woqu.git
cd woqu
cp .env.example .env   # 可选：自定义端口、绑定地址、时区与安全参数
docker compose up -d --build
```

> [!TIP]
> 国内网络环境构建源码镜像时，可通过 `--build-arg GOPROXY=https://goproxy.cn,direct` 加速 Go 模块下载；也可以在 `docker-compose.yml` 中直接切换使用官方预构建多架构镜像 `ghcr.io/backbay2-yzg/woqu:latest`。

查看运行状态与日志：
```bash
docker compose ps
docker compose logs -f woqu
```

---

## 2. 单二进制编译与跨平台构建

由于 SQLite 驱动采用纯 Go 的 `modernc.org/sqlite`，整个构建链路 **完全不依赖 CGO 或 GCC**，可直接跨平台编译出单文件可执行程序。

```bash
# Linux / macOS 可直接使用 Makefile 一键构建（自动校验文档同步并注入版本号）：
make build
./woqu --version
./woqu
```

手动分步构建：
```bash
# 1. 构建前端
cd frontend
pnpm install --frozen-lockfile
pnpm build

# 2. 拷贝前端构建产物到 Go 嵌入目录（Windows PowerShell 请使用 Copy-Item）
cd ..
rm -rf backend/internal/static/dist/*
cp -R frontend/dist/. backend/internal/static/dist/
touch backend/internal/static/dist/.gitkeep

# 3. 编译目标平台单二进制（可选通过 -ldflags 注入版本元数据）
cd backend
# 当前平台：
CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o ../woqu ./cmd/woqu

# 示例：在 Windows/macOS 上交叉编译 Linux amd64 服务器二进制：
GOOS=linux GOARCH=amd64 CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o ../woqu-linux-amd64 ./cmd/woqu
```

### CLI 参数
- `--version` / `-v`：输出当前二进制的版本号、Git Commit 与构建时间并退出（退出码 `0`）。

将编译好的单个文件上传到服务器，运行 `./woqu-linux-amd64` 即可直接监听 `:8080` 提供完整服务。

---

## 3. 本地开发模式

- **Linux / macOS**：一键并行启动 Go 后端与 Vite 前端：
  ```bash
  make dev
  # 或直接执行：
  ./scripts/dev.sh
  ```
- **Windows (PowerShell)**：
  ```powershell
  ./scripts/dev.ps1
  ```

上述脚本会自动设置 `WOQU_DEV=1` 与 `WOQU_DATA_DIR=./data`，启动：
- Go 后端 (`http://localhost:8080`)
- Vite 前端热更新开发服务器 (`http://localhost:5173`，通过 `vite.config.ts` 自动将 `/api` 和 `/uploads` 代理至 `8080`)

如需手动分终端启动：
```bash
# 终端 1：后端
cd backend && WOQU_DEV=1 WOQU_DATA_DIR=../data go run ./cmd/woqu

# 终端 2：前端
cd frontend && pnpm dev
```

---

## 4. 环境变量完整参考

也可直接复制根目录 [`.env.example`](../.env.example) 为 `.env` 进行配置：

| 变量名 | 默认值 | 说明 |
| --- | --- | --- |
| `WOQU_PORT` | `8080` | HTTP 服务监听端口 |
| `WOQU_DATA_DIR` | `./data` | 持久化根目录（自动创建，存放 `woqu.db`、`uploads/` 与 `.secrets.json`） |
| `WOQU_INITIAL_PASSWORD` | 空 | 若设置，首次启动且尚未初始化时自动用该密码初始化工作区（默认名「我趣知识库」）；**密码长度须 ≥ 8 个字符且 ≤ 72 字节** |
| `WOQU_MASTER_KEY` | 自动生成 | AI API Key 的 AES-256-GCM 加密主密钥（支持 64 位 Hex 字符串或任意口令经 SHA-256 派生；未设置时自动生成随机 32 字节密钥持久化至 `data/.secrets.json`） |
| `WOQU_JWT_SECRET` | 自动生成 | JWT HS256 签名密钥（未设置时同样自动生成并持久化至 `data/.secrets.json`） |
| `WOQU_TRUSTED_PROXIES` | 空 | 逗号分隔的可信反向代理 IP/CIDR 列表（如 `127.0.0.1,10.0.0.0/8,172.16.0.0/12`）；为空时不信任外部传入的 `X-Forwarded-For` / `X-Forwarded-Proto`，防止伪造源 IP 绕过限流 |
| `WOQU_ALLOWED_ORIGINS` | 空 | 逗号分隔的生产环境允许跨域 Origin 列表（如 `https://notes.example.com`） |
| `WOQU_DEV` | `false` | 设为 `1` 或 `true` 开启本地开发模式 CORS（仅放行 `localhost` / `127.0.0.1` / `::1`） |
| `WOQU_ALLOW_PRIVATE_CLIP` | `false` | 设为 `1` 或 `true` 允许网页剪藏请求私有/回环内网 IP（默认安全拦截） |
| `WOQU_BIND_ADDR` *(Compose)* | `0.0.0.0` | `docker-compose.yml` 宿主机端口绑定地址；同机配合 Nginx/Caddy 反代建议设为 `127.0.0.1` |

---

## 5. 生产环境反向代理配置 (Nginx / Caddy)

> [!WARNING]
> **重要：SSE 流式输出必须关闭代理缓冲**
> Woqu 的 AI 划词润色、摘要生成与 Agent 对话均采用 Server-Sent Events (SSE)。如果 Nginx 开启了响应缓冲，你会看到文字很久才整段出现而不是逐字流式吐出。

### Nginx 示例配置
```nginx
server {
    listen 443 ssl http2;
    server_name notes.example.com;

    # 允许上传较大图片、Notion Zip 或整库备份包
    client_max_body_size 512M;

    location / {
        proxy_pass http://127.0.0.1:8080;
        proxy_http_version 1.1;
        proxy_set_header Host $host;
        proxy_set_header X-Real-IP $remote_addr;
        proxy_set_header X-Forwarded-For $proxy_add_x_forwarded_for;
        proxy_set_header X-Forwarded-Proto $scheme;

        # 关键：禁用缓冲以保证 AI SSE 流式实时推送
        proxy_buffering off;
        proxy_cache off;
        proxy_read_timeout 300s;
    }
}
```

### Caddy 示例配置
Caddy 原生支持自动 HTTPS 与流式传输：
```caddyfile
notes.example.com {
    reverse_proxy 127.0.0.1:8080 {
        flush_interval -1
    }
}
```

---

## 6. 数据目录结构与备份策略

运行后所有数据均位于 `WOQU_DATA_DIR`（默认 `./data`）：

```text
data/
├── woqu.db           # SQLite 主库（WAL 模式，存放页面、数据库、版本、FTS5、向量 BLOB、AI 配置）
├── woqu.db-wal       # SQLite 预写日志（运行时存在）
├── woqu.db-shm       # SQLite 共享内存索引（运行时存在）
├── .secrets.json     # 自动生成的 JWT 与 AES-256 主密钥（权限 0600，请妥善保管）
└── uploads/
    └── YYYY/MM/      # 按年月分目录存储的上传图片与附件
```

> [!CAUTION]
> **不要直接用 `cp data/woqu.db` 冷拷贝正在运行的 WAL 数据库文件**，否则可能漏掉尚未 checkpoint 到主文件的 `woqu.db-wal` 数据。请始终使用内置的 **「导入导出与备份 → 下载整库热备份 (.zip)」**（底层调用 SQLite `VACUUM INTO`）或定时请求 `POST /api/v1/backup/download` 获取一致性全量备份。

> [!IMPORTANT]
> **跨主机迁移必读（密钥保存）**：整库热备份 `.zip` 仅打包 `woqu.db` 与 `uploads/`，**不包含 `data/.secrets.json`**（出于最小权限安全设计，避免备份包同时携带密文与主密钥）。若将备份还原到一台全新的服务器，请务必同时迁移原 `data/.secrets.json` 或在目标主机配置相同的 `WOQU_MASTER_KEY` 环境变量；否则已保存的 AI 提供商 API Key 需要在设置页重新填写。

### SQLite WAL 读写分离连接池与附件运维
- **WAL 读写分离池 (`ReadDB()` / `DB()`)**：后端在 SQLite WAL 模式下维护单一写连接池（避免 SQLite 并发写锁竞争）与独立的只读连接池（`MaxOpenConns=4`，启用 `query_only(ON)` 与 `busy_timeout(5000)`）。页面树拉取、页面读取、FTS5 全文检索与向量检索均通过 `ReadDB()` 并发执行，不会阻塞写入操作；在热备份还原 (`RestoreBackupZip`) 和重启阶段自动完成双连接池的原子关闭、热切换与回滚（纯内存 `:memory:` 测试实例自动安全回退到主连接）。
- **孤儿附件清理 (`POST /api/v1/assets/cleanup`)**：当页面删除或替换图片/附件后，旧文件可能残留在 `data/uploads/`。管理员可在界面 **「系统与 AI 设置 → 外观与工作区」** 一键清理，或通过定时任务调用 `POST /api/v1/assets/cleanup` 扫描并回收不再被任何活跃页面（`content_json` / `cover_url` / `properties_json`）或历史版本快照（`page_versions`）引用的附件文件。

### 请求与上传大小限制
后端针对不同上传接口实施了严格的大小上限（Nginx 反向代理建议配合设置 `client_max_body_size 512M`）：
- **图片与文件附件上传 (`POST /api/v1/assets/upload`)**：单文件上限 **64 MB**
- **Markdown 批量导入 (`POST /api/v1/import/markdown`)**：单文件上限 **16 MB**，单次请求总上限 **64 MB**
- **Notion Export Zip 导入 (`POST /api/v1/import/notion-zip`)**：压缩包上限 **256 MB**
- **整库备份还原 (`POST /api/v1/backup/restore`)**：备份包上限 **512 MB**

---

## 7. 核心 REST & SSE API 清单

### 公开接口（免鉴权）
- **健康与版本探针**：`GET /api/v1/health`（返回服务状态、版本号、Commit、构建时间与 SQLite 连通性探测结果；数据库不可用时返回 `503`）
- **初始化与登录认证**：`GET /api/v1/auth/status`、`POST /api/v1/auth/setup`（限流）、`POST /api/v1/auth/login`（限流）、`POST /api/v1/auth/logout`
- **公开只读分享**：`GET /api/v1/public/share/{token}`、`POST /api/v1/public/share/{token}/verify`（限流）

### 受保护接口（需登录鉴权）
以下接口均位于 `/api/v1/*`，支持 `HttpOnly Cookie (woqu_token)` 或 `Authorization: Bearer <token>` 鉴权（本机免登录模式除外）：

- **账号与工作区设置**：`POST /api/v1/auth/password`、`GET|PATCH /api/v1/settings`
- **页面与树**：`GET /api/v1/pages/tree`、`GET /api/v1/pages/all`、`GET /api/v1/pages/trash`、`POST /api/v1/pages`、`GET|PATCH|DELETE /api/v1/pages/{id}`、`POST /api/v1/pages/{id}/move`、`POST /api/v1/pages/{id}/duplicate`、`POST /api/v1/pages/{id}/restore`、`DELETE /api/v1/pages/{id}/permanent`
- **版本、双链与图谱**：`GET|POST /api/v1/pages/{id}/versions`、`POST /api/v1/pages/{id}/versions/{versionId}/restore`、`GET /api/v1/pages/{id}/backlinks`、`GET /api/v1/graph`
- **多维数据库**：`GET|POST /api/v1/databases`、`GET /api/v1/databases/by-page/{pageId}`、`GET|PATCH /api/v1/databases/{id}`、`PUT /api/v1/databases/{id}/schema`、`POST /api/v1/databases/{id}/views`、`PATCH|DELETE /api/v1/databases/{id}/views/{viewId}`、`POST /api/v1/databases/{id}/rows`、`PATCH|DELETE /api/v1/databases/{id}/rows/{rowId}`、`POST /api/v1/databases/{id}/autofill`
- **检索与 AI**：`GET /api/v1/search?q=...`、`POST /api/v1/search/reindex`、`GET|POST /api/v1/ai/providers`、`POST /api/v1/ai/providers/models`（远程拉取可用模型列表）、`PATCH|DELETE /api/v1/ai/providers/{id}`、`POST /api/v1/ai/providers/{id}/test`、`GET|PUT /api/v1/ai/routing`、`GET|POST /api/v1/ai/prompts`、`DELETE /api/v1/ai/prompts/{id}`、`POST /api/v1/ai/stream` (SSE)、`POST /api/v1/ai/summarize` (SSE)
- **AI Agent**：`GET|POST /api/v1/ai/conversations`、`DELETE /api/v1/ai/conversations/{id}`、`GET|POST /api/v1/ai/conversations/{id}/messages` (SSE)、`POST /api/v1/ai/conversations/{id}/messages/{msgId}/actions/{actionId}/confirm`、`POST /api/v1/ai/conversations/{id}/messages/{msgId}/actions/{actionId}/reject`
- **模板、分享管理、剪藏、附件与 IO**：`GET /api/v1/templates`、`POST /api/v1/templates/from-page`、`POST /api/v1/templates/{id}/instantiate`、`DELETE /api/v1/templates/{id}`、`GET|PUT|DELETE /api/v1/pages/{id}/share`、`POST /api/v1/clip`、`GET /api/v1/pages/{id}/export/markdown|html`、`POST /api/v1/import/markdown|notion-zip`、`POST /api/v1/backup/download`、`POST /api/v1/backup/restore`、`POST /api/v1/assets/upload`、`POST /api/v1/assets/cleanup`（可选 `?force=1`）

### 重点接口契约补充

| 接口 | 参数 / 请求字段 | 返回行为说明 |
| --- | --- | --- |
| `PATCH /api/v1/pages/{id}` | 请求体可选传入 `expected_updated_at`（ISO8601 时间戳，省略时保持向后兼容直接写入） | 事务内校验当前 `pages.updated_at`；若已被其他标签页或 AI Agent 修改，则拒绝覆盖并返回 HTTP **`409 Conflict`**，响应体为 `{"error": "...", "code": "conflict", "current_updated_at": "..."}` |
| `POST /api/v1/assets/cleanup` | 可选查询参数 `?force=1`（默认清理超过 `1h` 的孤儿附件以避开刚上传尚未保存的文件；传 `?force=1` 立即清理全部孤儿附件） | 原子扫描 `pages` 与 `page_versions` 引用并清理无引用文件及空目录，返回 `{"deleted_count": N, "freed_bytes": M}` |

---

## 8. 常见问题排查 (FAQ)

<details>
<summary><b>Q1：重启容器或二进制后，原来保存的 AI API Key 提示解密失败？</b></summary>

确保你没有在未设置 `WOQU_MASTER_KEY` 的情况下丢失或删除了 `data/.secrets.json`。在 Docker 中务必将 `./data` 挂载到 `/app/data`。

</details>

<details>
<summary><b>Q2：忘记了工作区登录密码怎么办？</b></summary>

如果拥有服务器或本地磁盘权限，可以用 SQLite 客户端打开 `data/woqu.db`，删除 `app_settings` 表中 `key = 'password_hash'` 的记录（或将 `key = 'local_no_auth'` 设为 `'true'`）后重启服务，即可重新设置密码或免登录进入。

</details>

<details>
<summary><b>Q3：AI 返回的文字一卡一顿整段出现，不是打字机流式效果？</b></summary>

请检查前置 Nginx / Cloudflare / 反向代理是否开启了响应缓冲（参考上文第 5 节加上 `proxy_buffering off;`）。

</details>

<details>
<summary><b>Q4：在 Docker 中配置本地 Ollama 时连接超时？</b></summary>

容器内部的 `localhost` 指向容器自身而不是宿主机。请将 Ollama Base URL 设为 `http://host.docker.internal:11434/v1`，并确认宿主机 Ollama 设置了 `OLLAMA_HOST=0.0.0.0`。

</details>
