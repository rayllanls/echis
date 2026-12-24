#!/usr/bin/env bash
# Echis installer: 1) everything in Docker  2) build and run locally
set -euo pipefail
cd "$(cd "$(dirname "$0")" && pwd)"

info(){ printf '\033[36m[*]\033[0m %s\n' "$*"; }
ok(){   printf '\033[32m[+]\033[0m %s\n' "$*"; }
warn(){ printf '\033[33m[!]\033[0m %s\n' "$*"; }
die(){  printf '\033[31m[x]\033[0m %s\n' "$*" >&2; exit 1; }
ask(){  local p="$1" d="${2:-}" a; read -rp "$p${d:+ [$d]}: " a; echo "${a:-$d}"; }
rand(){ head -c 18 /dev/urandom | base64 | tr -dc 'A-Za-z0-9' | head -c 24; }

# ── Detect / install docker ─────────────────────
ensure_docker(){
  if command -v docker >/dev/null 2>&1 && docker compose version >/dev/null 2>&1; then
    ok "docker and docker compose found"; return
  fi
  warn "docker / docker compose not found"
  case "$(uname -s)" in
    Linux)
      if [ "$(ask 'Install Docker now? (y/n)' y)" = y ]; then
        curl -fsSL https://get.docker.com | sh
        sudo usermod -aG docker "$USER" || true
        ok "Docker installed (log in again for the group change to work without sudo)"
      else
        die "Install docker and try again"
      fi ;;
    Darwin) die "On macOS, install Docker Desktop: https://www.docker.com/products/docker-desktop/" ;;
    *)      die "Install docker and try again" ;;
  esac
}

# Ubuntu 24.04 and later forbid ordinary programs from making the isolated area of the commands: this
# profile allows it for Echis only.
RESTRICTED=0
ISOLATE=0
ask_isolation(){
  echo "Isolation of the commands of the agents: recommended for production, large scale, client work,"
  echo "shared servers or targets you do not trust. For a disposable lab, it can stay off."
  case "$(ask 'Turn it on? (y/n)' n)" in y|Y|yes) ISOLATE=1 ;; esac
}
[ "$(cat /proc/sys/kernel/apparmor_restrict_unprivileged_userns 2>/dev/null)" = 1 ] && RESTRICTED=1
apparmor_profile(){
  [ "$ISOLATE$RESTRICTED" = 11 ] || return 0
  info "This system needs an AppArmor profile for the isolation of the commands (asks for sudo)"
  sudo install -m 644 echis.apparmor /etc/apparmor.d/echis
  sudo apparmor_parser -r /etc/apparmor.d/echis
}

# set_env NAME VALUE writes to .env between single quotes, so that Compose does not interpret the value.
set_env(){
  case "$2" in *"'"*) die "$1 cannot have a single quote (')" ;; esac
  NAME="$1" VALUE="$2" awk '
    index($0, ENVIRON["NAME"] "=") == 1 { print ENVIRON["NAME"] "=\047" ENVIRON["VALUE"] "\047"; next } { print }' .env > .env.new
  cat .env.new > .env && rm -f .env.new
}
# json TEXT escapes it for a string of config.json.
json(){ printf '%s' "$1" | sed 's/[\\"]/\\&/g'; }

# ── 1) Everything in Docker ─────────────────────
install_docker(){
  ensure_docker
  if [ ! -f .env ]; then
    cp .env.example .env 2>/dev/null || true
    local pw key
    pw="$(ask 'Postgres password (Enter for a random one)' "$(rand)")"
    key="$(ask 'ANTHROPIC_API_KEY (optional, can be set later in the UI)' '')"
    set_env POSTGRES_PASSWORD "$pw"
    set_env ANTHROPIC_API_KEY "$key"
    ok ".env created (POSTGRES_PASSWORD is set)"
  else
    info "Using the existing .env"
  fi
  ask_isolation
  apparmor_profile
  sed -i.bak '/^#\{0,1\}COMPOSE_FILE=/d; /^ECHIS_APPARMOR=/d' .env && rm -f .env.bak
  if [ "$ISOLATE" = 1 ]; then
    printf '\nCOMPOSE_FILE=docker-compose.yml:docker-compose.sandbox.yml\n' >> .env
    [ "$RESTRICTED" = 0 ] || printf 'ECHIS_APPARMOR=echis\n' >> .env
  fi
  info "Starting (the first time downloads or builds the image, which takes a few minutes)…"
  docker compose up -d
  ok "Started → http://localhost:8787"
  info "Logs: docker compose logs -f echis"
}

# ── 2) Build and run locally ────────────────────
install_local(){
  echo "Database:"
  echo "  1) Connect to an existing PostgreSQL"
  echo "  2) Start a PostgreSQL in Docker (needs docker)"
  case "$(ask 'Choice' 1)" in
    2)
      ensure_docker
      local pw; pw="$(ask 'Postgres password (Enter for a random one)' "$(rand)")"
      docker run -d --name echis-pg -p 127.0.0.1:5432:5432 \
        -e POSTGRES_USER=echis -e POSTGRES_PASSWORD="$pw" -e POSTGRES_DB=echis \
        -v echis-pg:/var/lib/postgresql/data postgres:16-alpine
      DB_HOST=127.0.0.1 DB_PORT=5432 DB_USER=echis DB_PASS="$pw" DB_NAME=echis DB_SSL=disable ;;
    *)
      DB_HOST="$(ask 'Database host' 127.0.0.1)"
      DB_PORT="$(ask 'Port' 5432)"
      DB_USER="$(ask 'User' echis)"
      DB_PASS="$(ask 'Password' '')"
      DB_NAME="$(ask 'Database name' echis)"
      DB_SSL="$(ask 'sslmode (disable/require)' disable)" ;;
  esac

  # Write config.json
  cat > config.json <<JSON
{
  "database": {
    "host": "${DB_HOST}",
    "port": ${DB_PORT},
    "user": "${DB_USER}",
    "password": "$(json "$DB_PASS")",
    "dbname": "${DB_NAME}",
    "sslmode": "${DB_SSL}"
  }
}
JSON
  ok "config.json created"

  # Check Go
  command -v go >/dev/null 2>&1 || die "Go not found, install Go (>=1.26) first: https://go.dev/dl/"
  ok "Go: $(go version)"

  # The embedded frontend needs node to build the static files
  if command -v npm >/dev/null 2>&1; then
    info "Building the static frontend…"
    ( cd web && npm ci && npm run build:static )
    rm -rf server/webui/dist && mkdir -p server/webui && cp -r web/out server/webui/dist
    info "Building the single binary with the frontend embedded…"
    CGO_ENABLED=0 go build -tags embedui -trimpath -o echis ./cmd/echis
  else
    warn "npm not found: building the backend WITHOUT the frontend (run it apart with npm run dev)"
    CGO_ENABLED=0 go build -o echis ./cmd/echis
  fi
  ok "Build finished → ./echis"

  ask_isolation
  [ "$ISOLATE" = 0 ] || for p in bwrap:bubblewrap pasta:passt; do
    command -v "${p%%:*}" >/dev/null 2>&1 || warn "${p#*:} not found: without it, commands of the agents are refused (see the README)"
  done
  apparmor_profile
  local start=(./start.sh)
  [ "$ISOLATE$RESTRICTED" != 11 ] || start=(aa-exec -p echis -- ./start.sh)
  [ "$ISOLATE" = 0 ] || start=(env ECHIS_SANDBOX=on "${start[@]}")
  info "Starting… (Ctrl-C to stop; next time run: ${start[*]})"
  "${start[@]}"
}

echo "=============================="
echo "  Echis installer"
echo "  1) Everything in Docker"
echo "  2) Run locally (built with go)"
echo "=============================="
case "$(ask 'Choice' 1)" in
  1) install_docker ;;
  2) install_local ;;
  *) die "invalid choice" ;;
esac
