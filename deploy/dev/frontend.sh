
#!/usr/bin/env bash
# (Re)start the local admin-ui Vite dev server.
#
# The frontend hot-reloads on source changes, so this is only needed when the
# server is not running, after a vite.config / dependency change, or when the
# proxy target moves. Backend services are managed by deploy/dev/backend.sh.
#
# Usage:
#   bash deploy/dev/frontend.sh
#   bash deploy/dev/frontend.sh admin-ui
#
# Requirements:
#   Linux, Bash, curl, ps, pgrep, setsid (recommended)
#
# Node.js is automatically installed into:
#   ~/.local/share/dragz
#
# Environment:
#   NODE_BIN        Explicit Node.js executable
#   NODE_VERSION    Node.js version to install
#   NODE_DL_BASE    Node.js download base URL
#   VITE_API_TARGET Optional backend origin the dev proxy forwards /api to
#                   (defaults to the proxy target baked into vite.config.ts)

set -Eeuo pipefail

SCRIPT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
source "$SCRIPT_DIR/../scripts/common.sh"
source "$SCRIPT_DIR/../scripts/process.sh"

RUNLOGS="$ROOT_DIR/.runlogs"

# ---------------------------------------------------------------------------
# Project paths and process matching
# ---------------------------------------------------------------------------

UI_VITE="$WEB_DIR/node_modules/vite/bin/vite.js"
UI_CONFIG="$WEB_DIR/vite.config.ts"

RE_UI_EXE='(^|[[:space:]/])node([[:space:]/]|$)'
RE_UI_ANCHOR="($(path_regex "$UI_VITE")|$(path_regex "$UI_CONFIG"))"

# ---------------------------------------------------------------------------
# Start admin-ui
# ---------------------------------------------------------------------------

start_admin_ui() {
    local pid_file="$RUNLOGS/admin-ui.pid"

    local -a detach=()

    ensure_node

    [ -f "$UI_VITE" ] \
        || die "frontend dependencies missing: $UI_VITE"

    mkdir -p "$RUNLOGS"

    command -v setsid >/dev/null 2>&1 && detach=(setsid)

    rm -f "$pid_file"

    log "starting admin-ui (log: $RUNLOGS/admin-ui.host.log)"

    (
        cd "$WEB_DIR"

        nohup "${detach[@]}" "$NODE_BIN" "$UI_VITE" \
            --config "$UI_CONFIG" \
            --port 5279 \
            --strictPort \
            >> "$RUNLOGS/admin-ui.host.log" 2>&1 </dev/null &

        printf '%s\n' "$!" > "$pid_file"
    )
}

# ---------------------------------------------------------------------------
# Main
# ---------------------------------------------------------------------------

restart_admin_ui() {
    stop_all admin-ui \
        "$RE_UI_EXE" \
        "$RE_UI_ANCHOR" \
        "$RUNLOGS/admin-ui.pid" \
        5279

    ensure_port_free 5279

    start_admin_ui

    wait_http \
        "http://127.0.0.1:5279/" \
        90 \
        "admin-ui" \
        || die "admin-ui failed; check $RUNLOGS/admin-ui.host.log"

    ok "admin-ui restarted"
}

main() {
    while [ "$#" -gt 0 ]; do
        case "$1" in
            -h|--help)
                cat <<'EOF'
Usage:
  bash deploy/dev/frontend.sh [admin-ui]

Restarts the admin-ui Vite dev server. With no argument it targets admin-ui.

Environment:
  VITE_API_TARGET  backend origin the dev proxy forwards /api to (optional)
EOF
                exit 0
                ;;
            admin-ui)
                ;;
            *)
                die "unknown option: $1"
                ;;
        esac

        shift
    done

    restart_admin_ui
}

if [[ "${BASH_SOURCE[0]}" == "$0" ]]; then
    main "$@"
fi
