# Stage 1: Build Frontend
FROM --platform=$BUILDPLATFORM node:22-alpine AS frontend-builder
WORKDIR /app/frontend
RUN corepack enable
COPY frontend/package.json frontend/pnpm-workspace.yaml frontend/pnpm-lock.yaml ./
RUN pnpm install --frozen-lockfile
COPY frontend/ ./
RUN pnpm build

# Stage 2: Build Go Single Binary (Pure Go SQLite, CGO_ENABLED=0)
FROM --platform=$BUILDPLATFORM golang:1.24-alpine AS backend-builder
WORKDIR /app/backend

ARG TARGETOS=linux
ARG TARGETARCH=amd64
ARG GOPROXY=https://proxy.golang.org,direct
ARG VERSION=dev
ARG COMMIT=none
ARG BUILD_TIME=unknown

ENV GOPROXY=${GOPROXY}

COPY backend/go.mod backend/go.sum ./
RUN go mod download
COPY backend/ ./
RUN rm -rf ./internal/static/dist && mkdir -p ./internal/static/dist
COPY --from=frontend-builder /app/frontend/dist ./internal/static/dist

RUN CGO_ENABLED=0 GOOS=${TARGETOS} GOARCH=${TARGETARCH} go build \
    -trimpath \
    -ldflags="-s -w -X woqu/backend/internal/version.Version=${VERSION} -X woqu/backend/internal/version.Commit=${COMMIT} -X woqu/backend/internal/version.BuildTime=${BUILD_TIME}" \
    -o /woqu ./cmd/woqu

# Stage 3: Minimal Non-Root Runtime Image
FROM alpine:3.21

ARG VERSION=dev
ARG COMMIT=none
ARG BUILD_TIME=unknown

LABEL org.opencontainers.image.title="Woqu (我趣文档)" \
      org.opencontainers.image.description="Self-hosted Notion/Wolai-class knowledge base, multidimensional database, and multi-model AI & Agent hub" \
      org.opencontainers.image.source="https://github.com/backbay2-yzg/woqu" \
      org.opencontainers.image.licenses="MIT" \
      org.opencontainers.image.version="${VERSION}" \
      org.opencontainers.image.revision="${COMMIT}" \
      org.opencontainers.image.created="${BUILD_TIME}"

RUN apk add --no-cache ca-certificates tzdata wget \
    && addgroup -g 1000 -S woqu \
    && adduser -u 1000 -S -G woqu -h /app woqu

WORKDIR /app
COPY --from=backend-builder --chown=woqu:woqu /woqu /app/woqu
RUN mkdir -p /app/data/uploads && chown -R woqu:woqu /app/data

USER woqu

VOLUME ["/app/data"]
EXPOSE 8080

ENV WOQU_PORT=8080 \
    WOQU_DATA_DIR=/app/data

HEALTHCHECK --interval=30s --timeout=5s --start-period=5s --retries=3 \
  CMD sh -c 'wget -qO- "http://127.0.0.1:${WOQU_PORT:-8080}/api/v1/health" || exit 1'

ENTRYPOINT ["/app/woqu"]
