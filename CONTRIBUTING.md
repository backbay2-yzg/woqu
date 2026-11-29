# Contributing to Woqu

Thank you for considering contributing to **Woqu (我趣文档)**! We welcome bug reports, documentation improvements, UI polish, and backend/frontend pull requests.

## Prerequisites

- **Go** 1.24+
- **Node.js** 22+ (20+ supported) and **pnpm** (`corepack enable`)
- **Git** (LF line endings enforced via `.gitattributes`)
- Optional: **Docker** & **Docker Compose** for container build verification

## Local Development Setup

### Clone & Configure

```bash
git clone https://github.com/backbay2-yzg/woqu.git
cd woqu
cp .env.example .env   # Optional: customize local env vars
```

### Start Dev Servers (Hot Reload)

- **Linux / macOS**:
  ```bash
  make dev
  # or directly:
  ./scripts/dev.sh
  ```
- **Windows (PowerShell)**:
  ```powershell
  ./scripts/dev.ps1
  ```

The Go backend listens on `http://localhost:8080` and the Vite dev server listens on `http://localhost:5173` (proxying `/api` and `/uploads` to `:8080`).

### Common Make Targets

```bash
make test             # Run Go tests (-race) and frontend typecheck + vitest
make lint             # Run go vet and frontend typecheck/lint checks
make build            # Build frontend, embed into Go static dir, compile single binary
make sync-docs        # Copy docs/index.html -> frontend/public/guide.html
make check-docs-sync  # Verify docs/index.html and frontend/public/guide.html match
make docker-build     # Build local Docker image
```

## Code Conventions

### Backend (Go)
- Follow standard `gofmt` formatting and idiomatic Go conventions.
- Run `go vet ./...` and `go test -race -cover ./...` inside `backend/` before opening a PR.
- Use `log/slog` for structured logging; never log secrets, API keys, or raw passwords.
- Validate and sanitize external inputs (file paths, URLs, JSON payloads, zip entries) and enforce request body limits.
- Add or update unit tests in `*_test.go` for every bug fix or new endpoint/service behavior.

### Frontend (TypeScript / React)
- Strictly typed TypeScript (`pnpm typecheck` / `npx tsc --noEmit` must pass with 0 errors).
- 2-space indentation, single quotes where consistent with existing files, and LF line endings (`.editorconfig`).
- Avoid unsafe HTML injection; sanitize untrusted content and ensure SSE streams clean up `AbortController` handles on unmount.
- Add unit tests (Vitest) for non-trivial logic in `frontend/src/lib/` and database/formula helpers.

### Documentation Sync Rule
- `docs/index.html` is the **single source of truth** for the interactive user guide (GitHub Pages).
- `frontend/public/guide.html` is the in-app copy bundled into the frontend build.
- Whenever you edit `docs/index.html`, **always run `make sync-docs`** (or `node scripts/sync-docs.mjs`) so `frontend/public/guide.html` stays byte-for-byte identical. CI enforces this check automatically.
- Keep `README.md`, `README_en.md`, and `docs/*.md` updated whenever environment variables, API routes, or user-facing features change.

## Commit Style

We follow [Conventional Commits](https://www.conventionalcommits.org/):

- `feat: ...` — New feature
- `fix: ...` — Bug fix
- `docs: ...` — Documentation-only changes
- `refactor: ...` — Code refactoring without behavior change
- `test: ...` — Adding or updating tests
- `chore: ...` / `ci: ...` — Build, tooling, dependency, or CI changes

## Pull Request Checklist

Before submitting a PR, please verify:

- [ ] `cd backend && go vet ./... && go test -race ./...` passes
- [ ] `cd frontend && pnpm typecheck && pnpm test && pnpm build` passes
- [ ] `node scripts/sync-docs.mjs --check` passes (if docs were touched)
- [ ] New environment variables, API endpoints, or UI features are documented
- [ ] No local secrets (`data/`, `.env`), build binaries (`woqu`, `woqu.exe`), or temporary reports are staged
- [ ] Commits are clean, focused, and follow Conventional Commits

## Reporting Security Issues

Please do **not** open public issues for security vulnerabilities. See [SECURITY.md](./SECURITY.md).
