#!/usr/bin/env bash
# Ship already-pushed images to k3s. Run with Bash on Linux or inside WSL2.
set -Eeuo pipefail
SCRIPT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
# shellcheck disable=SC1091
source "$SCRIPT_DIR/../scripts/common.sh"

SERVER="${SERVER:-ubuntu@111.230.232.233}"
SSH_KEY="${SSH_KEY:-${DRAGZ_KEY_PATH:-${TEMP:-/tmp}/dragz-deploy.pem}}"
[ -f "$SSH_KEY" ] || die "Missing key: $SSH_KEY"
chmod 600 "$SSH_KEY"
TAG="$(sed -n 's/^APP_TAG=//p' "$DEPLOY_DIR/.env.prod")"
[ -n "$TAG" ] || die "APP_TAG missing in deploy/.env.prod"
OPTS=(-i "$SSH_KEY" -o StrictHostKeyChecking=accept-new -o IdentitiesOnly=yes -o ConnectTimeout=20 -o LogLevel=ERROR)

log "Deploying tag $TAG to $SERVER"
ssh "${OPTS[@]}" "$SERVER" 'sudo mkdir -p /opt/dragz && sudo chown -R "$(id -un)":"$(id -gn)" /opt/dragz && mkdir -p /opt/dragz/backend/migrations'
scp "${OPTS[@]}" -r "$DEPLOY_DIR" "$SERVER:/opt/dragz/"
scp "${OPTS[@]}" "$BACKEND_DIR"/migrations/*.sql "$SERVER:/opt/dragz/backend/migrations/"
ssh "${OPTS[@]}" "$SERVER" 'sudo bash /opt/dragz/deploy/k3s/scripts/deploy-app.sh'

log "Current rollout state"
ssh "${OPTS[@]}" "$SERVER" 'export KUBECONFIG=/etc/rancher/k3s/k3s.yaml; sudo kubectl -n dragz-prod get deploy -o custom-columns=NAME:.metadata.name,IMAGE:.spec.template.spec.containers[0].image'
