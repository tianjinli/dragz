
#!/usr/bin/env bash
# Restart one or more local Linux backend processes:
#   admin-api
#   jobs-runner
#
# admin-ui is NOT handled here: the Vite dev server hot-reloads on every source
# change, so it rarely needs a restart. Start or restart it with
# deploy/dev/frontend.sh instead.
#
# Usage:
#   bash deploy/dev/backend.sh                 # both (default)
#   bash deploy/dev/backend.sh admin-api
#   bash deploy/dev/backend.sh jobs-runner
#   bash deploy/dev/backend.sh admin-api jobs-runner
#
# Requirements:
#   Linux, Bash, curl, ps, pgrep, setsid (recommended)
#
# Go is automatically installed into:
#   ~/.local/share/dragz
#
# Environment:
#   GO_BIN        Explicit Go executable
#   GO_VERSION    Go version to install
#   GO_DL_BASE    Go download base URL

set -Eeuo pipefail

SCRIPT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
source "$SCRIPT_DIR/../scripts/common.sh"
source "$SCRIPT_DIR/../scripts/process.sh"

RUNLOGS="$ROOT_DIR/.runlogs"

# ---------------------------------------------------------------------------
# Project paths and process matching
# ---------------------------------------------------------------------------

API_BIN="$RUNLOGS/admin-api"
API_CONFIG="$BACKEND_DIR/etc/admin-api.local.yaml"

RUNNER_BIN="$RUNLOGS/jobs-runner"
RUNNER_CONFIG="$BACKEND_DIR/etc/jobs-runner.local.yaml"

RE_API_EXE='(^|[[:space:]/])admin-api([[:space:]/]|$)'
RE_RUNNER_EXE='(^|[[:space:]/])jobs-runner([[:space:]/]|$)'

RE_API_ANCHOR="($(path_regex "$API_BIN")|$(path_regex "$API_CONFIG"))"
RE_RUNNER_ANCHOR="($(path_regex "$RUNNER_BIN")|$(path_regex "$RUNNER_CONFIG"))"

# ---------------------------------------------------------------------------
# Infrastructure preflight
# ---------------------------------------------------------------------------

tcp_open() {
    local host="$1" port="$2"

    timeout 2 bash -c "exec 3<>/dev/tcp/$host/$port" 2>/dev/null
}

config_pg_target() {
    sed -nE 's|^[[:space:]]*DataSource:[[:space:]]*postgres://[^@]*@([^/]+)/.*|\1|p' "$1" \
        | head -1
}

config_redis_target() {
    awk '/^[[:space:]]*Redis:/{found=1; next} found && /^[[:space:]]*Host:/{print $2; exit}' "$1"
}

check_infra() {
    local label="$1" config="$2"
    local pg_target redis_target host port

    pg_target="$(config_pg_target "$config")"
    redis_target="$(config_redis_target "$config")"

    [ -n "$pg_target" ] \
        || die "$label: cannot read DataSource from $config"

    host="${pg_target%%:*}"
    port="${pg_target##*:}"

    tcp_open "$host" "$port" \
        || die "$label: postgres at $host:$port is unreachable — start infrastructure first: bash deploy/dev/infra.sh"

    if [ -n "$redis_target" ]; then
        host="${redis_target%%:*}"
        port="${redis_target##*:}"

        tcp_open "$host" "$port" \
            || die "$label: redis at $host:$port is unreachable — start infrastructure first: bash deploy/dev/infra.sh"
    fi

    ok "$label infrastructure reachable"
}

# ---------------------------------------------------------------------------
# Start backend services
# ---------------------------------------------------------------------------

start_backend() {
    local svc="$1"
    local pid_file="$RUNLOGS/$svc.pid"
    local -a detach=()

    mkdir -p "$RUNLOGS"

    ensure_go

    log "building $svc"

    (
        cd "$BACKEND_DIR"
        "$GO_BIN" build -buildvcs=false -o "$RUNLOGS/$svc" "./cmd/$svc"
    ) || die "$svc build failed"

    [ -f "$RUNLOGS/$svc" ] \
        || die "$RUNLOGS/$svc not found; build it first"

    [ -x "$RUNLOGS/$svc" ] \
        || chmod +x "$RUNLOGS/$svc"

    command -v setsid >/dev/null 2>&1 && detach=(setsid)

    rm -f "$pid_file"

    log "starting $svc (log: $RUNLOGS/$svc.host.log)"

    (
        cd "$BACKEND_DIR"

        nohup "${detach[@]}" "$RUNLOGS/$svc" \
            -f "$BACKEND_DIR/etc/$svc.local.yaml" \
            >> "$RUNLOGS/$svc.host.log" 2>&1 </dev/null &

        printf '%s\n' "$!" > "$pid_file"
    )
}

# ---------------------------------------------------------------------------
# Main
# ---------------------------------------------------------------------------

restart_service() {
    local svc="$1"

    case "$svc" in
        admin-api)
            check_infra admin-api "$API_CONFIG"

            stop_all admin-api \
                "$RE_API_EXE" \
                "$RE_API_ANCHOR" \
                "$RUNLOGS/admin-api.pid" \
                5280

            ensure_port_free 5280

            start_backend admin-api

            wait_http \
                "http://127.0.0.1:5280/api/health" \
                90 \
                "admin-api" \
                || die "admin-api failed; check $RUNLOGS/admin-api.host.log"

            ok "admin-api restarted"
            ;;

        jobs-runner)
            check_infra jobs-runner "$RUNNER_CONFIG"

            stop_all jobs-runner \
                "$RE_RUNNER_EXE" \
                "$RE_RUNNER_ANCHOR" \
                "$RUNLOGS/jobs-runner.pid"

            start_backend jobs-runner

            sleep 2

            local pid
            pid="$(cat "$RUNLOGS/jobs-runner.pid")"

            pid_alive "$pid" \
                || die "jobs-runner exited; check $RUNLOGS/jobs-runner.host.log"

            ok "jobs-runner restarted"
            ;;
    esac
}

main() {
    local -a SERVICES=()
    local -a UNIQUE=()
    local svc

    while [ "$#" -gt 0 ]; do
        case "$1" in
            -h|--help)
                cat <<'EOF'
Usage:
  bash deploy/dev/backend.sh [<service>...]

With no service arguments both backend services are restarted.

Services:
  admin-api
  jobs-runner

Note:
  admin-ui (Vite dev server) hot-reloads and is managed by deploy/dev/frontend.sh.
EOF
                exit 0
                ;;
            admin-api|jobs-runner)
                SERVICES+=("$1")
                ;;
            admin-ui)
                die "admin-ui is managed by deploy/dev/frontend.sh (Vite hot-reloads; no restart needed)"
                ;;
            *)
                die "unknown option: $1"
                ;;
        esac

        shift
    done

    # No service named → default to restarting both backend services.
    if [ "${#SERVICES[@]}" -eq 0 ]; then
        SERVICES=(admin-api jobs-runner)
    fi

    # Preserve the requested order, dropping duplicates.
    for svc in "${SERVICES[@]}"; do
        case " ${UNIQUE[*]-} " in
            *" $svc "*) ;;
            *) UNIQUE+=("$svc") ;;
        esac
    done

    for svc in "${UNIQUE[@]}"; do
        restart_service "$svc"
    done

    if [ "${#UNIQUE[@]}" -eq 2 ]; then
        ok "all backend services restarted"
    elif [ "${#UNIQUE[@]}" -gt 1 ]; then
        ok "${#UNIQUE[@]} services restarted"
    fi
}

if [[ "${BASH_SOURCE[0]}" == "$0" ]]; then
    main "$@"
fi
