#!/usr/bin/env bash
# Deploy the Dragz application stack onto k3s.
# Run ON the server as root from the repo root:
#   sudo bash deploy/k3s/scripts/deploy-app.sh
#
# Idempotent: safe to re-run after pushing new images.
set -Eeuo pipefail
SCRIPT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
# shellcheck disable=SC1091
source "$SCRIPT_DIR/../../scripts/common.sh"

REPO_DIR="${REPO_DIR:-$ROOT_DIR}"
ENV_FILE="${ENV_FILE:-$REPO_DIR/deploy/.env.prod}"
K8S_DIR="$REPO_DIR/deploy/k3s"
NS=dragz-prod

if [ ! -f "$ENV_FILE" ]; then
  echo "Missing $ENV_FILE" >&2
  exit 1
fi

cd "$REPO_DIR"
DEPLOY_DIR="$REPO_DIR/deploy"
ROOT_DIR="$REPO_DIR"
set -a
# shellcheck disable=SC1090
. "$ENV_FILE"
set +a

APP_TAG="${APP_TAG:-v1.0.1}"
NODE_IP="${DB_BIND_IP:-$(hostname -I | awk '{print $1}')}"
PG_HOST="dragz-postgres.${NS}.svc.cluster.local"
REDIS_HOST="dragz-redis.${NS}.svc.cluster.local"
# RLS identities (see deploy/postgres-init.sql). The app must not
# connect as the superuser: superusers are exempt from row-level security.
APP_DB_USER="${APP_DB_USER:-dragz_app}"
APP_DB_PASSWORD="${APP_DB_PASSWORD:-dragz_app}"
MIGRATE_DB_USER="${MIGRATE_DB_USER:-dragz_migrate}"
MIGRATE_DB_PASSWORD="${MIGRATE_DB_PASSWORD:-dragz_migrate}"
PLATFORM_DB_USER="${PLATFORM_DB_USER:-dragz_platform}"
PLATFORM_DB_PASSWORD="${PLATFORM_DB_PASSWORD:-dragz_platform}"
DSN="postgres://${APP_DB_USER}:${APP_DB_PASSWORD}@${PG_HOST}:5432/${PG_DATABASE}?sslmode=disable"
MIGRATE_DSN="postgres://${MIGRATE_DB_USER}:${MIGRATE_DB_PASSWORD}@${PG_HOST}:5432/${PG_DATABASE}?sslmode=disable"
PLATFORM_DSN="postgres://${PLATFORM_DB_USER}:${PLATFORM_DB_PASSWORD}@${PG_HOST}:5432/${PG_DATABASE}?sslmode=disable"

echo "==> Starting host infrastructure (Postgres + Redis), node IP ${NODE_IP}"
run_compose docker-compose.prod-infra.yml -- --env-file "$ENV_FILE" up -d

echo "==> Ensuring RLS roles exist (postgres-init.sql is idempotent)"
# Volumes created before postgres-init.sql was mounted never ran it; re-running
# the script is a no-op once the roles exist.
if docker ps --format '{{.Names}}' | grep -q '^dragz-postgres$'; then
  docker exec -i dragz-postgres psql -U "${PG_USER}" -d "${PG_DATABASE}" \
    -v ON_ERROR_STOP=1 < deploy/postgres-init.sql \
    || echo "WARN: role bootstrap failed — check that the roles exist before relying on RLS"
fi

echo "==> Namespace + middleware"
kubectl apply -f "$K8S_DIR/namespace.yaml"

echo "==> ConfigMap"
kubectl -n "$NS" create configmap dragz-config \
  --from-file="$K8S_DIR/config/" \
  --dry-run=client -o yaml | kubectl apply -f -

echo "==> Application secret"
kubectl -n "$NS" create secret generic dragz-app-secrets \
  --from-literal=ADMIN_DB_DSN="$DSN" \
  --from-literal=ADMIN_MIGRATE_DSN="$MIGRATE_DSN" \
  --from-literal=ADMIN_PLATFORM_DSN="$PLATFORM_DSN" \
  --from-literal=JOBS_DB_DSN="$DSN" \
  --from-literal=JOBS_MIGRATE_DSN="$MIGRATE_DSN" \
  --from-literal=JOBS_PLATFORM_DSN="$PLATFORM_DSN" \
  --from-literal=REDIS_ADDR="${REDIS_HOST}:6379" \
  --from-literal=REDIS_PASSWORD="${REDIS_PASSWORD}" \
  --from-literal=ADMIN_AUTH_SECRET="${ADMIN_AUTH_SECRET}" \
  --from-literal=CONFIG_MASTER_KEY="${CONFIG_MASTER_KEY}" \
  --from-literal=BOOTSTRAP_ADMIN_USERNAME="${BOOTSTRAP_ADMIN_USERNAME}" \
  --from-literal=BOOTSTRAP_ADMIN_PASSWORD="${BOOTSTRAP_ADMIN_PASSWORD}" \
  --dry-run=client -o yaml | kubectl apply -f -

echo "==> Registry pull secret"
kubectl -n "$NS" create secret docker-registry hub-registry \
  --docker-server="${REGISTRY_SERVER}" \
  --docker-username="${REGISTRY_USERNAME}" \
  --docker-password="${REGISTRY_PASSWORD}" \
  --dry-run=client -o yaml | kubectl apply -f -

if [ -n "${ALIDNS_ACCESS_KEY_ID:-}" ] && [ -n "${ALIDNS_ACCESS_KEY_SECRET:-}" ]; then
  echo "==> AliDNS secret (cert-manager DNS-01)"
  kubectl -n cert-manager create secret generic alidns-secret \
    --from-literal=access-key-id="${ALIDNS_ACCESS_KEY_ID}" \
    --from-literal=access-key-secret="${ALIDNS_ACCESS_KEY_SECRET}" \
    --dry-run=client -o yaml | kubectl apply -f -
else
  echo "==> AliDNS keys not set, skipping alidns-secret (DNS-01 needs it)"
fi

echo "==> External DB endpoints"
sed "s/__NODE_IP__/${NODE_IP}/g" "$K8S_DIR/external-db.yaml.tpl" | kubectl apply -f -

echo "==> TLS issuer + certificate"
kubectl apply -f "$K8S_DIR/tls.yaml"

echo "==> Deployments (tag ${APP_TAG})"
kubectl apply -f "$K8S_DIR/admin-api.yaml" \
              -f "$K8S_DIR/jobs-runner.yaml" \
              -f "$K8S_DIR/admin-web.yaml" \
              -f "$K8S_DIR/ingress.yaml"

for d in admin-api jobs-runner admin-web; do
  kubectl -n "$NS" set image "deployment/$d" "$d=${REGISTRY_SERVER}/dragz/${d}:${APP_TAG}"
done

echo "==> Waiting for rollouts"
for d in admin-api admin-web jobs-runner; do
  kubectl -n "$NS" rollout status "deploy/$d" --timeout=240s
done

echo "==> Status"
kubectl -n "$NS" get pods,svc,ingress,certificate
echo
echo "Health checks:"
echo "  curl -s https://diy.cszqq.top/api/health"
echo "  curl -s https://diy.cszqq.top/healthz"
