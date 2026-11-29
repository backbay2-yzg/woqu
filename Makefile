SHELL := /bin/sh

BINARY ?= woqu
VERSION ?= $(shell git describe --tags --always --dirty 2>/dev/null || echo dev)
COMMIT ?= $(shell git rev-parse --short HEAD 2>/dev/null || echo none)
BUILD_TIME ?= $(shell date -u +"%Y-%m-%dT%H:%M:%SZ" 2>/dev/null || echo unknown)
VERSION_PKG := woqu/backend/internal/version
LDFLAGS := -s -w -X $(VERSION_PKG).Version=$(VERSION) -X $(VERSION_PKG).Commit=$(COMMIT) -X $(VERSION_PKG).BuildTime=$(BUILD_TIME)

.PHONY: help dev build build-frontend build-backend test lint sync-docs check-docs-sync docker-build clean

help:
	@echo "Woqu Makefile targets:"
	@echo "  make dev              Start Go backend (:8080) and Vite frontend (:5173) in dev mode"
	@echo "  make build            Sync docs, build frontend, embed assets, and build Go binary"
	@echo "  make build-frontend   Build React frontend and copy dist into backend/internal/static/dist"
	@echo "  make build-backend    Build pure-Go single binary with version ldflags"
	@echo "  make test             Run backend tests (-race) and frontend typecheck + unit tests"
	@echo "  make lint             Run go vet, frontend typecheck, and docs sync check"
	@echo "  make sync-docs        Copy docs/index.html -> frontend/public/guide.html"
	@echo "  make check-docs-sync  Verify docs/index.html and frontend/public/guide.html are identical"
	@echo "  make docker-build     Build local Docker image with version metadata"
	@echo "  make clean            Remove compiled binaries and generated frontend/static build artifacts"

dev:
	@./scripts/dev.sh

sync-docs:
	@node scripts/sync-docs.mjs

check-docs-sync:
	@node scripts/sync-docs.mjs --check

build-frontend: check-docs-sync
	cd frontend && pnpm install --frozen-lockfile && pnpm build
	rm -rf backend/internal/static/dist/*
	cp -R frontend/dist/. backend/internal/static/dist/
	touch backend/internal/static/dist/.gitkeep

build-backend:
	cd backend && CGO_ENABLED=0 go build -ldflags="$(LDFLAGS)" -o ../$(BINARY) ./cmd/woqu

build: build-frontend build-backend

test:
	cd backend && go test -race -cover -count=1 ./...
	cd frontend && pnpm typecheck && pnpm test

lint: check-docs-sync
	cd backend && go vet ./...
	cd frontend && pnpm typecheck

docker-build:
	docker build \
		--build-arg VERSION="$(VERSION)" \
		--build-arg COMMIT="$(COMMIT)" \
		--build-arg BUILD_TIME="$(BUILD_TIME)" \
		-t woqu:$(VERSION) .

clean:
	rm -f $(BINARY) woqu woqu.exe
	rm -rf frontend/dist
	find backend/internal/static/dist -mindepth 1 ! -name '.gitkeep' -delete 2>/dev/null || true
