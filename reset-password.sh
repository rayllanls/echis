#!/usr/bin/env bash
# =============================================================================
# Echis administrator password reset
#
# The login user is always ECHIS; the password is stored as a bcrypt hash in the
# auth.password_hash key of the settings table. This script connects to the database,
# creates the bcrypt hash there with pgcrypto and writes it back to that key,
# fully compatible with the backend's login check (golang.org/x/crypto/bcrypt).
#
# Two kinds of deployment:
#   local  (default): psql on the host connects to the database. Connection data, in order:
#                    command line > --dsn/$ECHIS_PG_DSN > database.* in config.json
#   docker           : runs psql inside the postgres container through `docker compose exec`
#                    (or `docker exec`), since compose does not expose 5432 to the host.
#
# Examples:
#   ./reset-password.sh                          # local, reads config.json/environment and asks for the password
#   ./reset-password.sh -p 'NewPass!'            # local, with the new password given
#   ./reset-password.sh --dsn postgres://u:p@h:5432/echis
#   ./reset-password.sh -H 127.0.0.1 -P 5433 -U echis -W pass -d echis
#   ./reset-password.sh -m docker                # docker (reads POSTGRES_* from .env)
#   ./reset-password.sh -m docker -c <pg container> --exec docker
#
# Safety: the new password goes through an environment variable + psql \getenv (never in argv)
# and :'var' escapes it (no SQL injection); the database password goes in PGPASSWORD, not argv.
# =============================================================================
set -euo pipefail

PASS_KEY="auth.password_hash"
BCRYPT_COST=10

MODE=""            # local | docker (empty = detect)
DSN=""
HOST="" PORT="" USER="" DBPASS="" DBNAME="" SSLMODE=""
CONFIG=""
CONTAINER=""       # postgres service/container name in docker mode (default: postgres)
EXEC_KIND=""       # compose | docker (which exec to use in docker mode; empty = detect)
NEWPASS=""
ASSUME_YES=0

die() { echo "Error: $*" >&2; exit 1; }
info() { echo "· $*" >&2; }

usage() { sed -n '2,26p' "$0" | sed 's/^# \{0,1\}//'; exit 0; }

# ---- Arguments ------------------------------------------------------------
while [[ $# -gt 0 ]]; do
  case "$1" in
    -m|--mode)        MODE="${2:-}"; shift 2 ;;
    --dsn)            DSN="${2:-}"; shift 2 ;;
    -H|--host)        HOST="${2:-}"; shift 2 ;;
    -P|--port)        PORT="${2:-}"; shift 2 ;;
    -U|--user)        USER="${2:-}"; shift 2 ;;
    -W|--db-password) DBPASS="${2:-}"; shift 2 ;;
    -d|--dbname)      DBNAME="${2:-}"; shift 2 ;;
    --sslmode)        SSLMODE="${2:-}"; shift 2 ;;
    --config)         CONFIG="${2:-}"; shift 2 ;;
    -c|--container)   CONTAINER="${2:-}"; shift 2 ;;
    --exec)           EXEC_KIND="${2:-}"; shift 2 ;;
    -p|--new-password) NEWPASS="${2:-}"; shift 2 ;;
    -y|--yes)         ASSUME_YES=1; shift ;;
    -h|--help)        usage ;;
    *) die "unknown argument: $1 (-h shows the usage)" ;;
  esac
done

# ---- Read database.* from config.json (local mode, when no connection was given) -----
# python3 is preferred (robust); without it, fall back to grep (config.json has plain fields).
read_config_json() {
  local path="$1"
  [[ -f "$path" ]] || return 1
  if command -v python3 >/dev/null 2>&1; then
    python3 - "$path" <<'PY'
import json, sys
try:
    d = json.load(open(sys.argv[1])).get("database", {})
except Exception:
    sys.exit(1)
# accepts a full dsn or separate fields
if d.get("dsn"):
    print("DSN\t" + d["dsn"]); sys.exit(0)
for k in ("host","port","user","password","dbname","sslmode"):
    if d.get(k) is not None:
        print(k.upper() + "\t" + str(d[k]))
PY
  else
    # minimal fallback: grep key by key (string or number values)
    local k
    for k in host port user password dbname sslmode; do
      local v
      v=$(grep -oE "\"$k\"[[:space:]]*:[[:space:]]*(\"[^\"]*\"|[0-9]+)" "$path" 2>/dev/null \
            | head -1 | sed -E "s/.*:[[:space:]]*//; s/^\"//; s/\"$//") || true
      [[ -n "$v" ]] && echo -e "${k^^}\t$v"
    done
  fi
}

apply_config_fields() {
  local line key val
  while IFS=$'\t' read -r key val; do
    [[ -z "$key" ]] && continue
    case "$key" in
      DSN)      [[ -z "$DSN" ]] && DSN="$val" ;;
      HOST)     [[ -z "$HOST" ]] && HOST="$val" ;;
      PORT)     [[ -z "$PORT" ]] && PORT="$val" ;;
      USER)     [[ -z "$USER" ]] && USER="$val" ;;
      PASSWORD) [[ -z "$DBPASS" ]] && DBPASS="$val" ;;
      DBNAME)   [[ -z "$DBNAME" ]] && DBNAME="$val" ;;
      SSLMODE)  [[ -z "$SSLMODE" ]] && SSLMODE="$val" ;;
    esac
  done
}

ECHIS_PG_DSN="${ECHIS_PG_DSN:-${ARTEX_PG_DSN:-}}" # the second is its name up to 0.1.1

# ---- Detect the mode ------------------------------------------------------
if [[ -z "$MODE" ]]; then
  if [[ -n "$DSN$HOST$USER$DBNAME" || -n "${ECHIS_PG_DSN:-}" || -f "${CONFIG:-config.json}" ]]; then
    MODE="local"
  elif command -v docker >/dev/null 2>&1 && [[ -f docker-compose.yml ]]; then
    MODE="docker"
  else
    MODE="local"
  fi
fi
info "Deployment mode: $MODE"

# ---- Ask for the new password ---------------------------------------------
if [[ -z "$NEWPASS" ]]; then
  read -r -s -p "New password (the user is always ECHIS): " NEWPASS; echo >&2
  [[ -n "$NEWPASS" ]] || die "the password cannot be empty"
  read -r -s -p "Type it again to confirm: " NEWPASS2; echo >&2
  [[ "$NEWPASS" == "$NEWPASS2" ]] || die "the passwords do not match"
fi
[[ ${#NEWPASS} -ge 8 ]] || die "use a password with at least 8 characters"

# Hand the password to psql through the environment (read with \getenv, never in argv/ps)
export ECHIS_RESET_NEWPASS="$NEWPASS"

# Create the bcrypt hash in the database and upsert it; :'newpw' escapes the password.
# CREATE EXTENSION is idempotent and fails here if the role may not create extensions (see the hint below).
SQL=$(cat <<SQL
\\set ON_ERROR_STOP on
\\getenv newpw ECHIS_RESET_NEWPASS
CREATE EXTENSION IF NOT EXISTS pgcrypto;
INSERT INTO settings(key, value)
VALUES ('$PASS_KEY', crypt(:'newpw', gen_salt('bf', $BCRYPT_COST)))
ON CONFLICT (key) DO UPDATE SET value = EXCLUDED.value, updated_at = now();
SQL
)

# ---- Run ------------------------------------------------------------------
if [[ "$MODE" == "local" ]]; then
  # Connection data, in order: command line > --dsn/$ECHIS_PG_DSN > config.json
  if [[ -z "$DSN" && -z "$HOST$USER$DBNAME" ]]; then
    [[ -n "${ECHIS_PG_DSN:-}" ]] && DSN="$ECHIS_PG_DSN"
  fi
  if [[ -z "$DSN" && -z "$HOST$USER$DBNAME" ]]; then
    cfg="${CONFIG:-config.json}"
    if [[ -f "$cfg" ]]; then
      info "Reading the database settings from $cfg"
      apply_config_fields < <(read_config_json "$cfg")
    fi
  fi

  command -v psql >/dev/null 2>&1 || die "psql not found (install postgresql-client or use -m docker)"

  declare -a PSQL_ARGS=()
  if [[ -n "$DSN" ]]; then
    PSQL_ARGS=("$DSN")
    target="$DSN"
  else
    [[ -n "$USER"   ]] || die "missing database user (-U) or a valid config.json/DSN"
    [[ -n "$DBNAME" ]] || die "missing database name (-d) or a valid config.json/DSN"
    HOST="${HOST:-127.0.0.1}"; PORT="${PORT:-5432}"; SSLMODE="${SSLMODE:-disable}"
    PSQL_ARGS=(-h "$HOST" -p "$PORT" -U "$USER" -d "$DBNAME")
    [[ -n "$SSLMODE" ]] && export PGSSLMODE="$SSLMODE"
    [[ -n "$DBPASS" ]] && export PGPASSWORD="$DBPASS"
    target="$USER@$HOST:$PORT/$DBNAME"
  fi

  info "Target database: $target"
  if [[ "$ASSUME_YES" -ne 1 ]]; then
    read -r -p "Reset the Echis password in this database? [y/N] " ans
    [[ "$ans" == "y" || "$ans" == "Y" ]] || die "cancelled"
  fi

  if ! printf '%s\n' "$SQL" | psql "${PSQL_ARGS[@]}" -v ON_ERROR_STOP=1 -q >/dev/null; then
    die "Could not write. If pgcrypto is missing or not allowed, use a role that may create extensions or run CREATE EXTENSION pgcrypto first."
  fi

else
  # ---- docker ----
  command -v docker >/dev/null 2>&1 || die "docker not found"
  CONTAINER="${CONTAINER:-postgres}"

  # Choose the exec: docker compose exec (service name) first, then docker exec (container name)
  if [[ -z "$EXEC_KIND" ]]; then
    if docker compose version >/dev/null 2>&1 && [[ -f docker-compose.yml ]]; then
      EXEC_KIND="compose"
    else
      EXEC_KIND="docker"
    fi
  fi

  # psql credentials in the container: command line, then POSTGRES_* from .env, then the compose default (echis)
  # .env is read, not run: a password with $ or & is not a command.
  env_value() {
    [[ -f .env ]] || return 0
    local v; v="$(sed -n "s/^$1=//p" .env | tail -1 | tr -d '\r')"
    case "$v" in \'*\'|\"*\") v="${v:1:${#v}-2}" ;; esac
    printf '%s' "$v"
  }
  POSTGRES_USER="${POSTGRES_USER:-$(env_value POSTGRES_USER)}"
  POSTGRES_DB="${POSTGRES_DB:-$(env_value POSTGRES_DB)}"
  POSTGRES_PASSWORD="${POSTGRES_PASSWORD:-$(env_value POSTGRES_PASSWORD)}"
  DUSER="${USER:-${POSTGRES_USER:-echis}}"
  DNAME="${DBNAME:-${POSTGRES_DB:-echis}}"
  [[ -n "$DBPASS" ]] && export PGPASSWORD="$DBPASS"
  [[ -z "${PGPASSWORD:-}" && -n "${POSTGRES_PASSWORD:-}" ]] && export PGPASSWORD="$POSTGRES_PASSWORD"

  info "Target: psql -U $DUSER -d $DNAME in container $CONTAINER (exec=$EXEC_KIND)"
  if [[ "$ASSUME_YES" -ne 1 ]]; then
    read -r -p "Reset the Echis password in this container's database? [y/N] " ans
    [[ "$ans" == "y" || "$ans" == "Y" ]] || die "cancelled"
  fi

  # -e with a name and no value inherits from the environment, so the password is not in docker's argv.
  declare -a EXEC_CMD
  if [[ "$EXEC_KIND" == "compose" ]]; then
    EXEC_CMD=(docker compose exec -T -e ECHIS_RESET_NEWPASS -e PGPASSWORD "$CONTAINER"
              psql -U "$DUSER" -d "$DNAME" -v ON_ERROR_STOP=1 -q)
  else
    EXEC_CMD=(docker exec -i -e ECHIS_RESET_NEWPASS -e PGPASSWORD "$CONTAINER"
              psql -U "$DUSER" -d "$DNAME" -v ON_ERROR_STOP=1 -q)
  fi

  if ! printf '%s\n' "$SQL" | "${EXEC_CMD[@]}" >/dev/null; then
    die "Could not write. Check the container name (-c), the database account (POSTGRES_* in .env) and that the role may use pgcrypto."
  fi
fi

unset ECHIS_RESET_NEWPASS
echo "✓ Echis administrator password reset. Log in as ECHIS with the new password (no restart needed)."
