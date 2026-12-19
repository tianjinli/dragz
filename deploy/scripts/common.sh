#!/usr/bin/env bash
# Shared helpers for Linux deployment scripts — source-only, never executed directly.
# On Windows, run these scripts inside WSL2.

set -Eeuo pipefail

trap 'status=$?; printf "  xx%s error at %s:%s (exit %s)\n" "${C_RED:-}" "${BASH_SOURCE[0]:-$0}" "$LINENO" "$status" >&2; exit "$status"' ERR

LIB_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
DEPLOY_DIR="$(cd "$LIB_DIR/.." && pwd)"
ROOT_DIR="$(cd "$DEPLOY_DIR/.." && pwd)"
BACKEND_DIR="$ROOT_DIR/backend"
WEB_DIR="$ROOT_DIR/frontend/admin"

# ---------------------------------------------------------------------------
# output
# ---------------------------------------------------------------------------
if [ -t 1 ] && [ "${NO_COLOR:-}" = "" ]; then
  C_DIM=$'\033[2m'; C_RED=$'\033[31m'; C_GRN=$'\033[32m'
  C_YEL=$'\033[33m'; C_CYN=$'\033[36m'; C_RST=$'\033[0m'
else
  C_DIM=""; C_RED=""; C_GRN=""; C_YEL=""; C_CYN=""; C_RST=""
fi

log()  { printf '%s==>%s %s\n' "$C_CYN" "$C_RST" "$*"; }
ok()   { printf '%s  ok%s %s\n' "$C_GRN" "$C_RST" "$*"; }
warn() { printf '%s  !!%s %s\n' "$C_YEL" "$C_RST" "$*" >&2; }
die()  { printf '%s  xx%s %s\n' "$C_RED" "$C_RST" "$*" >&2; exit 1; }
note() { printf '%s     %s%s\n' "$C_DIM" "$*" "$C_RST"; }

# ---------------------------------------------------------------------------
# prerequisites
# ---------------------------------------------------------------------------
[ "$(uname -s)" = "Linux" ] \
  || die "Linux only; on Windows run this script inside WSL2"

COMPOSE_BIN=(docker compose)
detect_compose() {
  command -v docker >/dev/null 2>&1 || die "docker not found in PATH"
  docker compose version >/dev/null 2>&1 \
    || die "docker compose not found — install Docker Engine/Desktop with the Compose plugin"
}

require_docker() {
  command -v docker >/dev/null 2>&1 || die "docker not found in PATH"
  docker info >/dev/null 2>&1 \
    || die "docker daemon is not running — start Docker Engine/Desktop and retry"
  detect_compose
}

require_pnpm() {
  command -v pnpm >/dev/null 2>&1 \
    || die "pnpm not found — run 'corepack enable pnpm' or install pnpm"
}

# ---------------------------------------------------------------------------
# compose wrapper
# ---------------------------------------------------------------------------
# run_compose <file> [<file>...] -- <compose args...>
#   run_compose docker-compose.yml docker-compose.local.yml -- up -d
# File names are resolved against deploy/compose/ so the scripts work from any
# cwd; absolute paths (e.g. DRAGZ_EXTRA_COMPOSE) pass through unchanged.
run_compose() {
  detect_compose
  local -a files=()
  while [ "$#" -gt 0 ] && [ "$1" != "--" ]; do
    case "$1" in
      /*) files+=(-f "$1") ;;
      *)            files+=(-f "$COMPOSE_DIR/$1") ;;
    esac
    shift
  done
  [ "$#" -gt 0 ] || die "run_compose: missing '--' separator"
  shift
  "${COMPOSE_BIN[@]}" --project-directory "$DEPLOY_DIR" "${files[@]}" "$@"
}

# The local stack is split across two files: the base stack (postgres, redis,
# api, worker) and the web frontend that depends on it.
COMPOSE_DIR="$DEPLOY_DIR/compose"
LOCAL_FILES=(docker-compose.yml docker-compose.local.yml)
INFRA_FILES=(docker-compose.infra.yml)

# Optional extra compose overlay, e.g. to dodge host port collisions:
#   DRAGZ_EXTRA_COMPOSE=/abs/path/ports.override.yml bash deploy/scripts/up.sh
if [ -n "${DRAGZ_EXTRA_COMPOSE:-}" ]; then
  read -r -a _extra_files <<< "$DRAGZ_EXTRA_COMPOSE"
  LOCAL_FILES+=("${_extra_files[@]}")
fi

# ---------------------------------------------------------------------------
# health polling
# ---------------------------------------------------------------------------
# Always bypass proxies for local health checks.
http_ok() {
  curl -fsS --noproxy '*' --max-time 3 "$1" >/dev/null 2>&1
}

# wait_http <url> <seconds> <label>
wait_http() {
  local url="$1" limit="${2:-120}" label="${3:-$1}" waited=0
  printf '    waiting for %s ' "$label"
  while [ "$waited" -lt "$limit" ]; do
    if http_ok "$url"; then
      printf ' %sready%s\n' "$C_GRN" "$C_RST"
      return 0
    fi
    printf '.'
    sleep 2
    waited=$((waited + 2))
  done
  printf ' %stimeout%s\n' "$C_RED" "$C_RST"
  return 1
}

# ---------------------------------------------------------------------------
# frontend build
# ---------------------------------------------------------------------------
# The web image copies a prebuilt frontend/admin/dist, so the SPA has to be
# compiled before the image is assembled.
build_web() {
  require_pnpm
  [ -d "$WEB_DIR/node_modules" ] || {
    log "installing frontend dependencies"
    ( cd "$WEB_DIR" && pnpm install )
  }
  # Clear the output dir ourselves: it is a pure build artifact, and letting
  # the bundler empty it can trip filesystem guards on managed machines.
  rm -rf "$WEB_DIR/dist"
  log "building frontend (tsc + vite)"
  ( cd "$WEB_DIR" && pnpm build )
  [ -f "$WEB_DIR/dist/index.html" ] || die "frontend build produced no dist/index.html"
  ok "frontend dist ready"
}

# ---------------------------------------------------------------------------
# misc
# ---------------------------------------------------------------------------
# Print the host port actually published for a running service, falling back
# to the compose default when the container is not up yet. Keeps the summary
# and health probes correct when ports are remapped via an override file.
svc_host_port() {
  local service="$1" container_port="$2" fallback="$3" published
  published="$(run_compose "${LOCAL_FILES[@]}" -- port "$service" "$container_port" 2>/dev/null \
    | head -1 | sed 's/.*://' | tr -d '[:space:]')"
  if [ -n "$published" ]; then
    printf '%s' "$published"
  else
    printf '%s' "$fallback"
  fi
}

confirm_yes() {
  local prompt="$1" answer
  printf '%s%s%s\n' "$C_YEL" "$prompt" "$C_RST"
  printf 'type "yes" to continue: '
  read -r answer
  [ "$answer" = "yes" ] || die "aborted"
}
