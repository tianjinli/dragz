#!/usr/bin/env bash
# End-to-end k3s deploy: build/push, upload, bootstrap, deploy.
# Run with Bash on Linux or inside WSL2.
set -Eeuo pipefail
SCRIPT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
# shellcheck disable=SC1091
source "$SCRIPT_DIR/../scripts/common.sh"

SERVER="${SERVER:-111.230.232.233}"
SSH_USER="${SSH_USER:-ubuntu}"
SSH_KEY="${SSH_KEY:-${DRAGZ_KEY_PATH:-}}"
TAG=""
SKIP_BUILD=0
SKIP_BOOTSTRAP=0
while [ "$#" -gt 0 ]; do
  case "$1" in
    --server) SERVER="${2:?--server requires a value}"; shift 2 ;;
    --server=*) SERVER="${1#*=}"; shift ;;
    --user) SSH_USER="${2:?--user requires a value}"; shift 2 ;;
    --user=*) SSH_USER="${1#*=}"; shift ;;
    --key) SSH_KEY="${2:?--key requires a path}"; shift 2 ;;
    --key=*) SSH_KEY="${1#*=}"; shift ;;
    --tag) TAG="${2:?--tag requires a value}"; shift 2 ;;
    --tag=*) TAG="${1#*=}"; shift ;;
    --skip-build) SKIP_BUILD=1; shift ;;
    --skip-bootstrap) SKIP_BOOTSTRAP=1; shift ;;
    -h|--help)
      printf 'Usage: bash deploy/k3s/deploy.sh [options]\n'
      printf '  --server HOST  --user USER  --key PATH  --tag TAG\n'
      printf '  --skip-build  --skip-bootstrap\n'
      printf 'Environment: SERVER SSH_USER SSH_KEY DRAGZ_KEY_PATH\n'
      exit 0
      ;;
    *) die "unknown option: $1" ;;
  esac
done

[ -n "$SSH_KEY" ] || die "Pass --key PATH or set DRAGZ_KEY_PATH"
[[ "$SSH_USER" =~ ^[A-Za-z_][A-Za-z0-9_-]*$ ]] || die "Invalid SSH user"
[[ "$SERVER" =~ ^[A-Za-z0-9._:-]+$ ]] || die "Invalid server host"
[ -f "$SSH_KEY" ] || die "Key not found: $SSH_KEY"
command -v ssh >/dev/null 2>&1 || die "ssh not found in PATH"
command -v scp >/dev/null 2>&1 || die "scp not found in PATH"
chmod 600 "$SSH_KEY"
OPTS=(-i "$SSH_KEY" -o StrictHostKeyChecking=accept-new -o IdentitiesOnly=yes -o ConnectTimeout=20 -o LogLevel=ERROR)
REMOTE="$SSH_USER@$SERVER"

if [ "$SKIP_BUILD" = "0" ]; then
  if [ -n "$TAG" ]; then
    bash "$SCRIPT_DIR/build-and-push.sh" --tag "$TAG"
  else
    bash "$SCRIPT_DIR/build-and-push.sh"
  fi
fi

log "Preparing /opt/dragz on $SERVER"
ssh "${OPTS[@]}" "$REMOTE" "sudo mkdir -p /opt/dragz && sudo chown -R $SSH_USER:$SSH_USER /opt/dragz"
log "Uploading deploy files"
scp "${OPTS[@]}" -r "$DEPLOY_DIR" "$REMOTE:/opt/dragz/"
ssh "${OPTS[@]}" "$REMOTE" "mkdir -p /opt/dragz/backend/migrations"
scp "${OPTS[@]}" "$BACKEND_DIR"/migrations/*.sql "$REMOTE:/opt/dragz/backend/migrations/"

if [ "$SKIP_BOOTSTRAP" = "0" ]; then
  log "Bootstrapping server (docker/k3s/cert-manager)"
  ssh "${OPTS[@]}" "$REMOTE" "sudo bash /opt/dragz/deploy/k3s/scripts/bootstrap-server.sh"
fi
log "Deploying application"
ssh "${OPTS[@]}" "$REMOTE" "sudo bash /opt/dragz/deploy/k3s/scripts/deploy-app.sh"
ok "Done"
