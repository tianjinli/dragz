#!/usr/bin/env bash
# Shared Linux process / port / toolchain helpers for the dev scripts.
# Source-only, never executed directly. Source AFTER scripts/common.sh so the
# colour codes and log/ok/die helpers are already defined.
#
# Provides:
#   stop_all / ensure_port_free / wait_http   process + port lifecycle
#   ensure_go / ensure_node                   toolchain bootstrap into $DRAGZ_HOME

# Where portable Go / Node.js installations live.
DRAGZ_HOME="${DRAGZ_HOME:-$HOME/.local/share/dragz}"

# ---------------------------------------------------------------------------
# Basic utilities
# ---------------------------------------------------------------------------

regex_escape() {
    printf '%s' "$1" | sed 's/[][\\.^$*+?(){}|]/\\&/g'
}

path_regex() {
    regex_escape "$1"
}

cmdline_of() {
    ps -p "$1" -o args= 2>/dev/null || true
}

pid_alive() {
    local state
    state="$(ps -p "$1" -o stat= 2>/dev/null || true)"

    [ -n "$state" ] && [[ "$state" != *Z* ]]
}

cmdline_matches() {
    printf '%s\n' "$1" | grep -Eq -- "$2"
}

# kill_pid <signal> <pid>
#   0 = signal delivered
#   1 = process is already gone
#   2 = EPERM: the process belongs to another user and cannot be signalled
kill_pid() {
    local sig="$1" pid="$2" err

    err="$(kill -"$sig" "$pid" 2>&1)" && return 0

    case "$err" in
        *"not permitted"*|*"not allowed"*|*"Operation not permitted"*)
            return 2
            ;;
    esac

    return 1
}

# ---------------------------------------------------------------------------
# Linux process and port detection
# ---------------------------------------------------------------------------

pids_by_cmdline() {
    pgrep -f "$1" 2>/dev/null || true
}

pids_on_port() {
    local port="$1"

    if command -v lsof >/dev/null 2>&1; then
        lsof -nP -tiTCP:"$port" -sTCP:LISTEN 2>/dev/null \
            | sort -u || true
    elif command -v ss >/dev/null 2>&1; then
        ss -ltnp "sport = :$port" 2>/dev/null \
            | grep -oE 'pid=[0-9]+' \
            | cut -d= -f2 \
            | sort -u || true
    else
        die "Neither lsof nor ss is installed. Install iproute2 or lsof."
    fi
}

collect_pids() {
    local exe_re="$1"
    local anchor_re="$2"
    local pid_file="$3"
    local pid cmdline
    shift 3

    {
        pids_by_cmdline "$anchor_re"

        if [ -f "$pid_file" ]; then
            IFS= read -r pid < "$pid_file" || true

            case "$pid" in
                ''|*[!0-9]*) ;;
                *) printf '%s\n' "$pid" ;;
            esac
        fi

        for port in "$@"; do
            pids_on_port "$port"
        done
    } | sort -u | while IFS= read -r pid; do
        [ -n "$pid" ] || continue

        cmdline="$(cmdline_of "$pid")"

        if [ -n "$cmdline" ] \
            && cmdline_matches "$cmdline" "$exe_re" \
            && cmdline_matches "$cmdline" "$anchor_re"; then
            printf '%s\n' "$pid"
        fi
    done
}

# Get process group IDs belonging to validated processes.
collect_pgids() {
    local pids="$1"
    local pid pgid

    while IFS= read -r pid; do
        [ -n "$pid" ] || continue

        pgid="$(ps -p "$pid" -o pgid= 2>/dev/null | tr -d ' ')"

        case "$pgid" in
            ''|*[!0-9]*) ;;
            *)
                # Never signal the current shell's own process group.
                if [ "$pgid" != "$(ps -o pgid= -p $$ | tr -d ' ')" ]; then
                    printf '%s\n' "$pgid"
                fi
                ;;
        esac
    done <<< "$pids" | sort -u
}

pgid_alive() {
    local pgid="$1"

    kill -0 -- "-$pgid" 2>/dev/null
}

wait_pids_gone() {
    local pids="$1"
    local limit="${2:-10}"
    local waited=0
    local pid alive

    while [ "$waited" -lt "$limit" ]; do
        alive=0

        for pid in $pids; do
            if pid_alive "$pid"; then
                alive=1
                break
            fi
        done

        [ "$alive" -eq 0 ] && return 0

        sleep 1
        waited=$((waited + 1))
    done

    return 1
}

wait_pgids_gone() {
    local pgids="$1"
    local limit="${2:-10}"
    local waited=0
    local pgid alive

    while [ "$waited" -lt "$limit" ]; do
        alive=0

        for pgid in $pgids; do
            if pgid_alive "$pgid"; then
                alive=1
                break
            fi
        done

        [ "$alive" -eq 0 ] && return 0

        sleep 1
        waited=$((waited + 1))
    done

    return 1
}

# ---------------------------------------------------------------------------
# Stop service and its process group
# ---------------------------------------------------------------------------

stop_all() {
    local label="$1"
    local exe_re="$2"
    local anchor_re="$3"
    local pid_file="$4"
    local pids pgids pid count=0

    shift 4

    pids="$(collect_pids "$exe_re" "$anchor_re" "$pid_file" "$@")"

    if [ -z "$pids" ]; then
        rm -f "$pid_file"
        log "no running $label process"
        return 0
    fi

    pgids="$(collect_pgids "$pids")"

    # Refuse to "wait" for processes this user cannot signal. kill(2) returns
    # EPERM when the target belongs to another user; swallowing that error only
    # burns 15s and then reports the misleading "did not exit" message.
    local pid rc denied=""
    while IFS= read -r pid; do
        [ -n "$pid" ] || continue

        rc=0
        kill_pid 0 "$pid" || rc=$?

        if [ "$rc" -eq 2 ]; then
            denied+=" $pid"
        fi
    done <<< "$pids"

    if [ -n "$denied" ]; then
        local owners
        owners="$(for pid in $denied; do
            ps -p "$pid" -o user= 2>/dev/null || true
        done | sort -u | tr '\n' ' ')"

        die "$label is owned by ${owners% } but this shell runs as $(id -un); cannot signal PID(s):$denied
     stop it as its owner (sudo kill $denied) or rerun this script with sudo"
    fi

    log "stopping $label"

    # First stop complete isolated process groups.
    if [ -n "$pgids" ]; then
        while IFS= read -r pgid; do
            [ -n "$pgid" ] || continue
            kill -TERM -- "-$pgid" 2>/dev/null || true
        done <<< "$pgids"
    fi

    # Also signal individually validated processes.
    while IFS= read -r pid; do
        [ -n "$pid" ] || continue
        kill -TERM "$pid" 2>/dev/null || true
    done <<< "$pids"

    if ! wait_pids_gone "$pids" 5 \
        || { [ -n "$pgids" ] && ! wait_pgids_gone "$pgids" 5; }; then

        log "$label did not exit in time; sending SIGKILL"

        if [ -n "$pgids" ]; then
            while IFS= read -r pgid; do
                [ -n "$pgid" ] || continue
                kill -KILL -- "-$pgid" 2>/dev/null || true
            done <<< "$pgids"
        fi

        while IFS= read -r pid; do
            [ -n "$pid" ] || continue
            kill -KILL "$pid" 2>/dev/null || true
        done <<< "$pids"
    fi

    wait_pids_gone "$pids" 10 \
        || die "$label processes did not exit"

    if [ -n "$pgids" ]; then
        wait_pgids_gone "$pgids" 10 \
            || die "$label process groups did not exit: $pgids"
    fi

    while IFS= read -r pid; do
        [ -z "$pid" ] || count=$((count + 1))
    done <<< "$pids"

    rm -f "$pid_file"

    ok "$label stopped ($count process(es))"
}

ensure_port_free() {
    local port="$1"
    local pids

    pids="$(pids_on_port "$port" | sort -u)"

    [ -z "$pids" ] \
        || die "port $port is still occupied by PID(s): $(echo "$pids" | tr '\n' ' ')"
}

# ---------------------------------------------------------------------------
# HTTP health check
# ---------------------------------------------------------------------------

wait_http() {
    local url="$1"
    local limit="${2:-60}"
    local label="${3:-service}"
    local waited=0
    local code

    printf '    waiting for %s ' "$label"

    while [ "$waited" -lt "$limit" ]; do
        code="$(curl -s --noproxy '*' --max-time 3 \
            -o /dev/null -w '%{http_code}' "$url" 2>/dev/null || true)"

        case "$code" in
            2??)
                printf ' %sready%s (HTTP %s)\n' "$C_GRN" "$C_RST" "$code"
                return 0
                ;;
        esac

        printf '.'
        sleep 2
        waited=$((waited + 2))
    done

    printf ' %stimeout%s\n' "$C_RED" "$C_RST"
    return 1
}

# ---------------------------------------------------------------------------
# Architecture detection
# ---------------------------------------------------------------------------

linux_arch() {
    case "$(uname -m)" in
        x86_64|amd64)
            printf 'amd64'
            ;;
        aarch64|arm64)
            printf 'arm64'
            ;;
        *)
            die "unsupported Linux architecture: $(uname -m)"
            ;;
    esac
}

node_arch() {
    case "$(uname -m)" in
        x86_64|amd64)
            printf 'x64'
            ;;
        aarch64|arm64)
            printf 'arm64'
            ;;
        *)
            die "unsupported Node.js architecture: $(uname -m)"
            ;;
    esac
}

# ---------------------------------------------------------------------------
# Download and installation
# ---------------------------------------------------------------------------

fetch_extract() {
    local url="$1"
    local dest="$2"
    local tmp="${dest}.part"

    mkdir -p "$(dirname "$dest")"

    rm -f "$tmp"

    log "downloading $(basename "$url")"

    if ! curl -fSL --retry 3 --progress-bar "$url" -o "$tmp"; then
        rm -f "$tmp"
        die "download failed: $url"
    fi

    mkdir -p "$dest"

    case "$url" in
        *.tar.xz)
            if ! tar -C "$dest" --strip-components 1 -xJf "$tmp"; then
                rm -f "$tmp"
                die "extract failed: $tmp"
            fi
            ;;
        *.tar.gz)
            if ! tar -C "$dest" --strip-components 1 -xzf "$tmp"; then
                rm -f "$tmp"
                die "extract failed: $tmp"
            fi
            ;;
        *)
            rm -f "$tmp"
            die "unsupported archive: $url"
            ;;
    esac

    rm -f "$tmp"
}

is_linux_elf() {
    local path="$1"
    local magic

    [ -x "$path" ] || return 1

    magic="$(od -An -tx1 -N4 "$path" 2>/dev/null | tr -d '[:space:]')"
    [ "$magic" = "7f454c46" ]
}

ensure_go() {
    if [ -n "${GO_BIN:-}" ]; then
        case "$GO_BIN" in
            *.exe|*.EXE)
                die "GO_BIN must be a Linux Go binary; Windows go.exe is not supported"
                ;;
        esac

        is_linux_elf "$GO_BIN" \
            || die "GO_BIN is not an executable Linux ELF binary: $GO_BIN"
        return 0
    fi

    if command -v go >/dev/null 2>&1; then
        GO_BIN="$(command -v go)"
        is_linux_elf "$GO_BIN" \
            || die "go in PATH is not a Linux ELF binary: $GO_BIN"
        return 0
    fi

    if [ ! -x "$DRAGZ_HOME/go/bin/go" ]; then
        local ver base

        base="${GO_DL_BASE:-https://go.dev/dl}"
        ver="${GO_VERSION:-}"

        if [ -z "$ver" ]; then
            ver="$(curl -fsSL --max-time 15 \
                "https://go.dev/VERSION?m=text" 2>/dev/null \
                | head -1 || true)"
            ver="${ver#go}"
        fi

        [ -n "$ver" ] || die "cannot resolve Go version; set GO_VERSION"

        log "installing Go $ver"

        fetch_extract \
            "$base/go${ver}.linux-$(linux_arch).tar.gz" \
            "$DRAGZ_HOME/go"
    fi

    export PATH="$DRAGZ_HOME/go/bin:$PATH"
    GO_BIN="$DRAGZ_HOME/go/bin/go"

    [ -x "$GO_BIN" ] || die "Go installation failed"
    is_linux_elf "$GO_BIN" \
        || die "installed Go is not a Linux ELF binary: $GO_BIN"

    ok "using Go $("$GO_BIN" version)"
}

ensure_node() {
    if [ -n "${NODE_BIN:-}" ]; then
        case "$NODE_BIN" in
            *.exe|*.EXE)
                die "NODE_BIN must be a Linux Node.js binary; Windows node.exe is not supported"
                ;;
        esac

        is_linux_elf "$NODE_BIN" \
            || die "NODE_BIN is not an executable Linux ELF binary: $NODE_BIN"
        return 0
    fi

    if command -v node >/dev/null 2>&1; then
        NODE_BIN="$(command -v node)"
        is_linux_elf "$NODE_BIN" \
            || die "node in PATH is not a Linux ELF binary: $NODE_BIN"
        return 0
    fi

    # Check previously installed portable Node.js.
    if [ ! -x "$DRAGZ_HOME/node/bin/node" ]; then
        local ver base root

        base="${NODE_DL_BASE:-https://nodejs.org/dist}"
        ver="${NODE_VERSION:-}"

        if [ -z "$ver" ]; then
            ver="$(curl -fsSL --max-time 15 "$base/index.json" 2>/dev/null \
                | grep -m1 '"lts":"[A-Za-z]' \
                | sed -n 's/.*"version":"\(v[0-9][0-9.]*\)".*/\1/p' || true)"
        else
            ver="v${ver#v}"
        fi

        [ -n "$ver" ] || die "cannot resolve Node.js LTS version — set NODE_VERSION"

        log "installing Node.js $ver to $DRAGZ_HOME/node"

        root="$DRAGZ_HOME/node"
        mkdir -p "$DRAGZ_HOME"

        fetch_extract \
            "$base/$ver/node-$ver-linux-$(node_arch).tar.xz" \
            "$root"
    fi

    export PATH="$DRAGZ_HOME/node/bin:$PATH"
    NODE_BIN="$DRAGZ_HOME/node/bin/node"

    [ -x "$NODE_BIN" ] || die "Node.js still not found after installation"
    is_linux_elf "$NODE_BIN" \
        || die "installed Node.js is not a Linux ELF binary: $NODE_BIN"

    ok "using Node.js $("$NODE_BIN" --version)"
}
