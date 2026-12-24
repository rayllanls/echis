#!/usr/bin/env bash
# Development mode: backend (:8787) + traffic proxy (:8788) together with the frontend's next dev (:5173).
# The frontend proxies /api to the backend; Ctrl-C stops everything.
#
# For the single binary (embedded frontend), see the README; it does not use this script.
set -euo pipefail
cd "$(dirname "$0")"

# On exit, stop every child of this process group (backend + frontend).
cleanup() { kill 0 2>/dev/null || true; }
trap cleanup EXIT INT TERM

# Backend (plain go run, frontend not embedded); the number of worker agents is in the system settings.
ECHIS_DEV_ORIGIN=http://localhost:5173 go run ./cmd/echis -addr :8787 -proxy 127.0.0.1:8788 &

# Frontend with hot reload (Next dev server, /api proxied to :8787).
( cd web && npm run dev ) &

echo "[dev] backend :8787 / proxy :8788 / frontend http://localhost:5173  (Ctrl-C to stop)"
wait
