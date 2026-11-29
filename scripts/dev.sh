#!/usr/bin/env bash
set -euo pipefail

ROOT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"

echo "Starting Woqu backend (Go :8080) and frontend (Vite :5173)..."

export WOQU_DEV=1
export WOQU_DATA_DIR="${WOQU_DATA_DIR:-${ROOT_DIR}/data}"

cleanup() {
  echo ""
  echo "Stopping Woqu dev servers..."
  if [[ -n "${BACKEND_PID:-}" ]] && kill -0 "${BACKEND_PID}" 2>/dev/null; then
    kill "${BACKEND_PID}" 2>/dev/null || true
  fi
  if [[ -n "${FRONTEND_PID:-}" ]] && kill -0 "${FRONTEND_PID}" 2>/dev/null; then
    kill "${FRONTEND_PID}" 2>/dev/null || true
  fi
  wait 2>/dev/null || true
}

trap cleanup INT TERM EXIT

(
  cd "${ROOT_DIR}/backend"
  exec go run ./cmd/woqu
) &
BACKEND_PID=$!

(
  cd "${ROOT_DIR}/frontend"
  exec pnpm dev
) &
FRONTEND_PID=$!

echo "Backend PID: ${BACKEND_PID} | Frontend PID: ${FRONTEND_PID}"
echo "Open http://localhost:5173 in your browser. Press Ctrl+C to stop both."

wait "${BACKEND_PID}" "${FRONTEND_PID}"
