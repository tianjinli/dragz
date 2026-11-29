# Deployment and operations scripts

**English** | [中文](README_CN.md)

Stack entry points live in `deploy/scripts/` (compose files in `deploy/compose/`, image definitions in `deploy/docker/`); local process restart helpers live in `deploy/dev/`. Every script is Linux-only Bash with LF line endings. Run natively on Linux or inside WSL2 on Windows; Git Bash, Windows native executables, and macOS are not supported. Install Docker Engine + Compose on Linux, or Docker Desktop with WSL2 integration on Windows.

## Local development

| Goal | One command |
|------|----------|
| Full stack up (frontend build + postgres/redis/api/worker/nginx) | `bash deploy/scripts/up.sh` |
| Only the backend and its dependencies (skips the frontend build) | `bash deploy/scripts/up.sh --api-only` |
| Only postgres + redis, run the backend with `go run` | `bash deploy/dev/infra.sh` |
| Status + health probes | `bash deploy/scripts/ps.sh` |
| Follow logs (optionally specify a service) | `bash deploy/scripts/logs.sh [admin-api]` |
| Stop (keeps data volumes) | `bash deploy/scripts/down.sh` |
| Stop, wipe the database and rebuild | `bash deploy/scripts/reset.sh` |
| Restart one backend dev process (admin-api / jobs-runner) | `bash deploy/dev/backend.sh <service>` |
| Restart backend dev services (both, default) | `bash deploy/dev/backend.sh` |
| (Re)start the admin-ui Vite dev server (Linux / Windows) | `bash deploy/dev/frontend.sh` · `deploy\dev\frontend.bat` |

Once up:

- Admin UI <http://127.0.0.1:5279>
- API health check <http://127.0.0.1:5280/api/health>
- Default account `admin` / `Dragz123` (seeded by `migrations/001_system_init.sql`; change the password on first login)

This seed applies to new databases. Existing databases keep their current password; rotate an unchanged default account with the guarded SQL in [`k3s/README.md`](k3s/README.md#upgrading-an-existing-qinghe-deployment), without overwriting a password the user already changed.

`up.sh` is idempotent: re-running it only rebuilds the image layers that changed.

`deploy/dev/backend.sh` works from any directory. It stops every matching duplicate, waits for process exit and port release, then starts exactly one replacement per requested service. The admin-ui Vite dev server hot-reloads on source changes, so it is not part of the backend restart: (re)start it with `deploy/dev/frontend.sh` on Linux/WSL or `deploy/dev/frontend.bat` (which calls `frontend.ps1`) on Windows — both use Vite `--strictPort` so it cannot silently switch ports.

### Ports already in use

If 5432 / 6379 / 5280 / 5279 are already taken by other services (on this machine they are permanently occupied by other Postgres/Redis containers), remap the ports with an override file instead of editing the compose files in the repo:

```bash
cp deploy/compose/ports.override.example.yml deploy/compose/ports.override.yml
DRAGZ_EXTRA_COMPOSE="$PWD/deploy/compose/ports.override.yml" bash deploy/scripts/up.sh
```

`ports.override.example.yml` uses `!override`, which **replaces** the base file's `ports` list; a normal merge appends, so the conflicting port mapping is still there and nothing starts.

`up.sh` / `ps.sh` read the real mapped ports back with `docker compose port`, so the health probes and the final URLs follow automatically.

> Note: containers still talk over the compose internal network (`postgres:5432`, `redis:6379`); the override only affects host ports.

## Production (k3s)

The production pipeline is unchanged; the entry points are in `deploy/k3s/`:

| Goal | Command |
|------|------|
| Build and push images | `bash deploy/k3s/build-and-push.sh --tag vX.Y.Z` |
| End-to-end deploy (build, upload, bootstrap, roll out) | `bash deploy/k3s/deploy.sh --key /path/to/key.pem` |
| Upload deployment files and roll out | `bash deploy/k3s/deploy-manual.sh [key.pem]` |
| Host postgres/redis | `docker compose --project-directory deploy --env-file deploy/.env.prod -f deploy/compose/docker-compose.prod-infra.yml up -d` |

Production secrets go in `deploy/.env.prod` (gitignored); field descriptions are in `deploy/.env.prod.example`. Detailed steps are in [`k3s/README.md`](k3s/README.md).

## Conventions

- Directory layout: `dev/` local process restart helpers, `scripts/` one-shot entry points (with shared `scripts/common.sh`), `compose/` compose files and the port override, `docker/` image definitions, `postgres-init.sql` database bootstrap SQL, `k3s/` production manifests, `.env.prod.example` (at this root) for the real `deploy/.env.prod`.
- Scripts share `scripts/common.sh`, which is only `source`d, never run on its own.
- Every compose call passes `--project-directory deploy`, so **it makes no difference which directory you run a script from**.
- `curl` always gets `--noproxy '*'`: on Windows the system proxy intercepts `127.0.0.1`, which makes health checks report false failures.
- Destructive operations (`down.sh --volumes`, `reset.sh`) require manually typing `yes` to confirm.

## Three deliberate design decisions

1. **compose pins `name: dragz`**
   Compose defaults to the directory name as the project name, and `deploy/` is a directory name many projects use. `docker compose down` deletes containers by project label, so a name collision takes other projects' containers with it (this happened once on this machine). With an explicit name they no longer interfere.
2. **No `--remove-orphans`**
   For the same reason, orphan cleanup runs within the project scope; across projects it deletes the wrong things. The cost is that after renaming a service the old container lingers and needs a manual `docker rm`.
3. **Postgres init SQL baked into the image** (`deploy/docker/Dockerfile.postgres`)
   It used to be a bind mount of `backend/migrations/*.sql`. When Docker Desktop's File Sharing does not include the repo path the mount fails outright (on this machine not even `C:\Users\snail` is shared), and one-shot startup breaks. Baked into the image it depends on no host path configuration, and first-time database creation behaves exactly as with the mount. The image bakes **every** `backend/migrations/*.sql` (the application has no core-migration runner, so a fresh database needs the full set), and the roles/grants script is copied as `999_roles.sql` so initdb runs it last — its ownership-reassignment and grants loops must cover the tables the migrations created; sorted before them, tables from `003+` would stay superuser-owned and ungranted. `deploy/compose/docker-compose.prod-infra.yml` uses the same image instead of bind-mounting single SQL files.

The frontend output `frontend/admin/dist` is cleared by the scripts before the build: it is a pure build artifact, and letting the bundler clear the directory itself triggers filesystem protection in some managed environments.
