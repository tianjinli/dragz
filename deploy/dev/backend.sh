
#!/usr/bin/env bash
# Rebuild and restart one or more local Linux backend processes:
#   admin-api
#   jobs-runner
#
# Services owned by a systemd unit (active or enabled) are rebuilt, then
# restarted through `systemctl`, so this script and `systemctl restart`
# converge on the same process instead of forking a second copy beside the
# systemd-managed one. The binary is always rebuilt before restart: a plain
# `systemctl restart` would otherwise keep running the old ELF.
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

# build_backend <svc>
#   Build a fresh Linux ELF into <svc>.new. Building to a separate file keeps
#   the currently running binary intact if compilation fails.
build_backend() {
    local svc="$1" out="$RUNLOGS/$svc.new"

    mkdir -p "$RUNLOGS"
    ensure_go

    log "building $svc"
    (
        cd "$BACKEND_DIR"
        "$GO_BIN" build -buildvcs=false -o "$out" "./cmd/$svc"
    ) || die "$svc build failed"

    is_linux_elf "$out" \
        || die "$out is not a Linux ELF; refusing to install"
}

# install_backend <svc>
#   Atomically replace $RUNLOGS/<svc> with the freshly built binary. Callers
#   must stop any running instance first (systemd or stop_all), otherwise
#   replacing a running ELF fails with "Text file busy".
install_backend() {
    local svc="$1" src="$RUNLOGS/$svc.new" dst="$RUNLOGS/$svc"

    [ -f "$src" ] || die "$src not found; build it first"

    mv -f "$src" "$dst" \
        || die "cannot install $dst"
    chmod +x "$dst"

    ok "$svc binary installed ($dst)"
}

start_backend() {
    local svc="$1"
    local pid_file="$RUNLOGS/$svc.pid"
    local -a detach=()

    mkdir -p "$RUNLOGS"

    build_backend "$svc"
    install_backend "$svc"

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

# systemd_unit_for <svc>
#   Prints the unit name when <svc> has a systemd unit available, regardless of
#   whether it is currently active. A stopped-but-enabled unit still counts:
#   starting it via nohup here would create a second writer beside systemd.
systemd_unit_for() {
    local svc="$1" unit

    command -v systemctl >/dev/null 2>&1 || return 1

    unit="$(basename "$ROOT_DIR")-$svc.service"

    # Prefer a unit that is actually loaded; fall back to the unit file being
    # present (e.g. stopped but enabled/disabled).
    systemctl cat "$unit" >/dev/null 2>&1 || return 1

    printf '%s\n' "$unit"
}

# restart_via_systemd <svc> <unit>
#   Delegate the restart to systemd and wait for the service to be usable.
#   Uses sudo only when the current user is not root.
restart_via_systemd() {
    local svc="$1" unit="$2"
    local -a ctl=()

    if [ "$(id -u)" -eq 0 ]; then
        ctl=(systemctl)
    else
        command -v sudo >/dev/null 2>&1 \
            || die "$svc is managed by systemd ($unit) but sudo is unavailable; run: sudo systemctl restart $unit"
        ctl=(sudo systemctl)
    fi

    log "$svc is managed by systemd ($unit); rebuilding before restart"

    check_infra "$svc" "$(svc_config "$svc")"

    build_backend "$svc"

    # A running ELF cannot be replaced: stop first, install, then start.
    log "stopping $unit before replacing $RUNLOGS/$svc"
    "${ctl[@]}" stop "$unit" \
        || die "systemctl stop $unit failed; inspect: journalctl -u $unit -n 50 --no-pager"

    install_backend "$svc"

    "${ctl[@]}" start "$unit" \
        || die "systemctl start $unit failed; inspect: journalctl -u $unit -n 50 --no-pager"

    case "$svc" in
        admin-api)
            wait_http \
                "http://127.0.0.1:5280/api/health" \
                90 \
                "admin-api" \
                || die "admin-api did not become healthy after systemd restart; inspect: journalctl -u $unit -n 50 --no-pager"
            ;;
        jobs-runner)
            sleep 2
            systemctl is-active --quiet "$unit" 2>/dev/null \
                || die "jobs-runner is not active after systemd restart; inspect: journalctl -u $unit -n 50 --no-pager"
            ;;
    esac

    ok "$svc restarted via systemd ($unit)"
}

svc_config() {
    case "$1" in
        admin-api)   printf '%s\n' "$API_CONFIG" ;;
        jobs-runner) printf '%s\n' "$RUNNER_CONFIG" ;;
    esac
}

restart_service() {
    local svc="$1"
    local unit

    if unit="$(systemd_unit_for "$svc")"; then
        restart_via_systemd "$svc" "$unit"
        return
    fi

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
  Every service is rebuilt from the current working tree before restart.
  Services with a systemd unit are stopped, reinstalled, then started via
  systemctl (sudo when needed), so this script and `systemctl restart` share
  one process instance running the latest binary.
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
