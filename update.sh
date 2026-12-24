#!/usr/bin/env bash
# Echis updater: 1) Docker (pull the new image and recreate)  2) local build (rebuild the binary)
# Counterpart of install.sh: install does the first deployment, update moves to a new version.
# No manual DB migration: artex runs schema.sql again on every start, idempotently (ADD COLUMN/CREATE
# INDEX IF NOT EXISTS included), so a restart migrates. Data (pgdata volume, ./data, ./skills) is untouched.
set -euo pipefail
cd "$(cd "$(dirname "$0")" && pwd)"

info(){ printf '\033[36m[*]\033[0m %s\n' "$*"; }
ok(){   printf '\033[32m[+]\033[0m %s\n' "$*"; }
warn(){ printf '\033[33m[!]\033[0m %s\n' "$*"; }
die(){  printf '\033[31m[x]\033[0m %s\n' "$*" >&2; exit 1; }
ask(){  local p="$1" d="${2:-}" a; read -rp "$p${d:+ [$d]}: " a; echo "${a:-$d}"; }

# ── Optional: update the repository (compose/scripts/local sources depend on it) ───────
sync_repo(){
  [ -d .git ] && command -v git >/dev/null 2>&1 || { warn "not a git working copy, skipping git pull"; return; }
  [ "$(ask 'Pull the latest code (git pull --ff-only)? (y/n)' y)" = y ] || return
  if ! git pull --ff-only; then
    warn "git pull could not fast-forward (local changes or diverged branch): fix it and try again; using the current code this time"
  fi
}

# ── 1) Docker ───────────────────────────────────
update_docker(){
  command -v docker >/dev/null 2>&1 && docker compose version >/dev/null 2>&1 \
    || die "docker / docker compose not found, deploy with ./install.sh first"
  [ -f .env ] || die ".env not found, run ./install.sh for the first deployment"

  # Optional: a given version tag (empty = ECHIS_TAG from .env, latest by default)
  local tag; tag="$(ask 'Image tag (Enter keeps .env / latest)' '')"
  if [ -n "$tag" ]; then
    if grep -q '^ECHIS_TAG=' .env; then
      sed -i.bak "s|^ECHIS_TAG=.*|ECHIS_TAG=${tag}|" .env && rm -f .env.bak
    else
      printf '\nECHIS_TAG=%s\n' "$tag" >> .env
    fi
    ok "ECHIS_TAG set to ${tag}"
  fi

  # Only touch echis: postgres is pinned to 16-alpine and need not follow (pulling it wastes bandwidth
  # and a major version could be incompatible). echis declares depends_on postgres, so naming the service
  # in up starts pg when it is down and leaves it alone, without recreating, when it is running.
  info "Pulling the new image (echis only)…"
  docker compose pull echis || docker compose build echis   # no published image: build it from this folder
  info "Recreating and starting (artex migrates the schema on restart)…"
  docker compose up -d echis
  ok "Update finished → http://localhost:8787"
  info "Logs: docker compose logs -f echis"
  info "Remove old images (optional): docker image prune -f"
}

# ── 2) Local build ──────────────────────────────
update_local(){
  command -v go >/dev/null 2>&1 || die "Go (>=1.26) not found: https://go.dev/dl/"
  [ -f config.json ] || warn "config.json not found: for a first deployment use ./install.sh"
  ok "Go: $(go version)"

  if command -v npm >/dev/null 2>&1; then
    info "Rebuilding the static frontend…"
    ( cd web && npm ci && npm run build:static )
    rm -rf server/webui/dist && mkdir -p server/webui && cp -r web/out server/webui/dist
    info "Rebuilding the single binary with the frontend embedded…"
    CGO_ENABLED=0 go build -tags embedui -trimpath -o artex ./cmd/artex
  else
    warn "npm not found: building the backend WITHOUT the frontend (run it apart with npm run dev)"
    CGO_ENABLED=0 go build -o artex ./cmd/artex
  fi
  ok "Build finished → ./artex"
  warn "Restart the running artex process to apply it (the schema migrates on restart)"
}

echo "=============================="
echo "  Echis updater"
echo "  1) Docker (pull the new image and recreate)"
echo "  2) Local (rebuild with go)"
echo "=============================="
case "$(ask 'Choice' 1)" in
  1) sync_repo; update_docker ;;
  2) sync_repo; update_local ;;
  *) die "invalid choice" ;;
esac
