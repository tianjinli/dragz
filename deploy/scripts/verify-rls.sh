#!/usr/bin/env bash
# Real PostgreSQL acceptance for tenant isolation.
#
# Row-level security cannot be verified against a superuser: PostgreSQL exempts
# superusers and BYPASSRLS roles even when a table says FORCE ROW LEVEL SECURITY.
# This script therefore builds a disposable stack that mirrors production —
# a bootstrap superuser, a schema-owning migration role, a BYPASSRLS platform
# role, and a plain application role — and runs the two isolation tests against
# the application role.
#
#   bash deploy/scripts/verify-rls.sh
#
# Requires Docker. Everything runs in a throwaway container and is removed on
# exit, including on failure.
set -Eeuo pipefail
SCRIPT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
# shellcheck disable=SC1091
source "$SCRIPT_DIR/common.sh"
CONTAINER="dragz-rls-verify-$$"
PORT="${DRAGZ_VERIFY_PORT:-55432}"
POSTGRES_IMAGE="${DRAGZ_VERIFY_IMAGE:-postgres:16-alpine}"

cleanup() {
  docker rm -f "$CONTAINER" >/dev/null 2>&1 || true
}
trap cleanup EXIT

echo "==> starting disposable postgres ($POSTGRES_IMAGE)"
docker run -d --name "$CONTAINER" \
  -e POSTGRES_PASSWORD=verify \
  -e POSTGRES_USER=dragz_bootstrap \
  -e POSTGRES_DB=dragz_verify \
  -p "127.0.0.1:${PORT}:5432" \
  "$POSTGRES_IMAGE" >/dev/null

echo "==> waiting for readiness"
# pg_isready is not enough: the postgres entrypoint runs a temporary server on
# the unix socket while initdb is still working, so pg_isready answers "ready"
# before POSTGRES_DB exists and the next psql dies with "database does not
# exist". Probe with a real query against the target database instead.
ready=0
for _ in $(seq 1 60); do
  if docker exec "$CONTAINER" psql -U dragz_bootstrap -d dragz_verify -c 'SELECT 1' >/dev/null 2>&1; then
    ready=1
    break
  fi
  sleep 1
done
if [ "$ready" -ne 1 ]; then
  echo "xx postgres never accepted a query on dragz_verify" >&2
  docker logs "$CONTAINER" 2>&1 | tail -20 >&2
  exit 1
fi

psql_in() {
  docker exec -i "$CONTAINER" psql -v ON_ERROR_STOP=1 -U dragz_bootstrap -d dragz_verify "$@"
}

echo "==> creating the three runtime roles"
psql_in -q -c "
CREATE ROLE dragz_app LOGIN PASSWORD 'dragz_app';
CREATE ROLE dragz_migrate LOGIN PASSWORD 'dragz_migrate';
CREATE ROLE dragz_platform LOGIN PASSWORD 'dragz_platform';
ALTER ROLE dragz_app NOSUPERUSER NOBYPASSRLS NOCREATEDB NOCREATEROLE;
ALTER ROLE dragz_migrate NOSUPERUSER NOBYPASSRLS NOCREATEDB NOCREATEROLE;
ALTER ROLE dragz_platform NOSUPERUSER BYPASSRLS NOCREATEDB NOCREATEROLE;
GRANT USAGE ON SCHEMA public TO dragz_app, dragz_migrate, dragz_platform;
-- The migration role owns the schema it evolves.
GRANT CREATE ON SCHEMA public TO dragz_migrate;
"

echo "==> applying migrations as dragz_migrate"
# Lexical order, same as admin-api. This database is empty, so every file runs.
# The application records applied files in schema_migration and does not replay
# them; the scripts stay idempotent so this scratch loop can.
for file in "$ROOT_DIR"/backend/migrations/*.sql; do
  echo "    $(basename "$file")"
  docker exec -i "$CONTAINER" psql -v ON_ERROR_STOP=1 -q \
    -U dragz_migrate -d dragz_verify <"$file"
done

echo "==> granting runtime privileges"
psql_in -q -c "
GRANT SELECT, INSERT, UPDATE, DELETE ON ALL TABLES IN SCHEMA public TO dragz_app, dragz_platform;
GRANT USAGE, SELECT ON ALL SEQUENCES IN SCHEMA public TO dragz_app, dragz_platform;
-- The predicate test builds its own probe schema. CREATE on the database is
-- what a schema needs; it grants no access to any existing table.
GRANT CREATE ON DATABASE dragz_verify TO dragz_app;
"

APP_DSN="postgres://dragz_app:dragz_app@127.0.0.1:${PORT}/dragz_verify?sslmode=disable"
PLATFORM_DSN="postgres://dragz_platform:dragz_platform@127.0.0.1:${PORT}/dragz_verify?sslmode=disable"

echo "==> running isolation tests as dragz_app"
DRAGZ_VERIFY_DSN="$APP_DSN" \
DRAGZ_VERIFY_PLATFORM_DSN="$PLATFORM_DSN" \
  go -C "$BACKEND_DIR" test ./internal/store \
    -run 'TestTenantRLS' -v -count=1

echo "==> done: tenant isolation holds on a real PostgreSQL"
