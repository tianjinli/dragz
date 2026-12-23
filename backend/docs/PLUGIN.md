# Plugin Development Guide

**English** | [中文](PLUGIN_CN.md)

Backend business features are integrated as **compile-time plugins**. A plugin only declares what it contributes; assembly, ordering, switching and migrations are all done by the kernel and the platform layer. This document explains how to write a plugin, and what you must self-check once it is written.

Related docs: [CONVENTIONS.md](CONVENTIONS.md) (layering and authorization conventions), [../../README.md](../../README.md) (quick start).

## 1. When to Make It a Plugin

Make it a plugin, instead of stuffing it into `internal/`:

- Features that go **on and off as a whole** (a demo plugin, a business module).
- Features that own **their own tables** and **their own menu pages**.
- Features that need the "ship dark, effective only after an admin enables it" delivery shape.

Do not make it a plugin: infrastructure shared across plugins (that is `platform/`), the framework contract itself (that is `kernel/`), and utilities that every plugin needs to import directly (put them in `internal/pkg/`).

## 2. Directory Structure

```
plugins/<id>/
  manifest.json          delivery metadata (id/version/engineRange/components)
  plugin.go              Meta() + Routes(), optional Migrations()
  migrations/
    001_init.sql         migration file, append-only
  <other implementation files>.go
```

`<id>` must match `^[a-z][a-z0-9]{2,15}$` (`plugin.ValidID`). It is at the same time the directory name, the table name prefix, the configuration namespace and the value of `sys_menu.plugin_id`.

## 3. Contract

Host engine version and allowed dependencies live in `pluginapi` (currently `EngineVersion = 1.0.0`). After assemble, plugin Go code should only depend on:

- `internal/plugin` — `Meta` / `Route` / `Migrator` / `Runner`
- `internal/app` — `*app.Context`
- `platform/httpx` — the core response envelope and request helpers (`OK` / `Fail` / `FailHTTP` / `Decode` / `Localized` / `CurrentUserID` / `PathID` / `QueryInt`); do not copy your own
- `platform/eventbus` — cross-plugin async collaboration
- `pluginapi` — optional; engine version / delivery types

Do not import `internal/httpapi` (`plugins/system` is the sole exception until P6).

The minimal runtime contract has only two methods:

```go
type Plugin interface {
    Meta() Meta
    Routes() []Route
}
```

Implement the optional `Migrator` capability (`Migrations() []Migration`) only when you need to create tables — capability interfaces are collected by type assertion, so a plugin picks only the parts it needs.

For long-running background work (pollers, due-date dispatchers) implement the optional `Runner` capability:

```go
// Start is called once after the plugin runtime snapshot is ready (ctx.Plugins
// is usable by then). It must not block; the returned stop function is
// registered with app.Context.Defer (nil means nothing to stop).
func (Plugin) Start(ctx *app.Context) func() { ... }
```

`Start` is called on every boot regardless of whether the plugin is enabled, so a long-lived loop must gate its work on `ctx.Plugins.Enabled("<id>")` (see `plugins/notice`).

```go
type Plugin struct{}

func (Plugin) Meta() plugin.Meta {
    return plugin.Meta{
        ID: "demo", Name: "Demo Plugin", Version: "0.1.0",
        DependsOn: []string{"system"},   // dependent plugins must be initialized first
        Order:     10,                   // tiebreaker for ordering within the same layer, no semantics
        DropTables: []string{"sys_demo_item"}, // tables to DROP on uninstall
        Menus:     []plugin.Menu{{Code: "demo_page", Name: "Demo Plugin", /* see section 6 */}},
        Builtin:   false,                // true = cannot be disabled
    }
}
```

`DropTables` is used only when a plugin is **uninstalled** (see section 7). Migrations are append-only, so which tables were created cannot be inferred from them; a plugin that creates tables must declare them itself. Uninstall without declaring them and the tables stay in the database as orphans. Names must be plain identifiers (`^[a-z][a-z0-9_]{0,62}$`); schema-qualified, quoted or uppercase names are all rejected and not a single DDL statement is executed.

Among the `Route` fields, apart from `Method/Path/Handler` which map one-to-one to go-zero, everything else is handed to kernel middleware:

| Field | Purpose |
|------|------|
| `Public` | No authentication (login, health check, captcha). Localization and rate limiting still apply |
| `Permission` | A single permission code; empty means "signed in is enough" |
| `AnyOf` | Allow if any one of the permission codes matches |
| `Audit` | `nil` = record write operations per the default rules; `false` = skip the audit log |
| `AuditPermission` | Overrides the permission code recorded in the audit row |
| `MenuCode` | The page code the permission button mounts to; when empty it is derived from the permission code |
| `MenuName` | Overrides the auto-generated Chinese button name |

## 4. Registration

There is only one place: `plugins/all/all.go`.

```go
func All() []plugin.Plugin {
    return []plugin.Plugin{
        system.Plugin{},
        demo.Plugin{},
        // scaffold:insert
    }
}
```

One import + one slice element is all it takes. **Prefer the generator** (it patches `// scaffold:insert`):

```bash
cd backend
go run ./cmd/new-plugin -id demo -name "Demo" -with-frontend -with-migration
```

**There is no hot reload**: enabling/disabling changes behaviour, not the binary. Disabled plugin routes must return **404** (Gate outside Authenticate).

See also [`SYSTEM_MIGRATION.md`](SYSTEM_MIGRATION.md).

## 4.1 Independent delivery (package + compile-time assemble)

Business plugins can ship as a **single front+back zip**. Installation still assembles into the host tree and rebuilds; runtime enable/disable is unchanged. Builtin plugins such as `system` stay in the main repo and are never packaged.

Package layout:

```
plugin-<id>-v<semver>/
  manifest.json
  backend/
  frontend/
    page-map.json             # page-map entries recorded at pack time (including fixed routes like /system/message/index)
    pages/...                 # the plugin's whole page directory
    locales/en.json|zh.json   # pages.<id> fragment only
```

`manifest.json` fields: `id`, `name`, `version`, `dependsOn`, `engineRange` (e.g. `>=1.0.0 <2.0.0`), `components`; optional dependency fields: `dependsOnRepos`, `goRequires`, `npmDependencies` (see "Dependency handling" below). The host `pluginapi.EngineVersion` must satisfy `engineRange`.

```bash
go run ./cmd/pack-plugin -id demo -o dist/plugin-demo-v0.1.0.zip
go run ./cmd/assemble-plugin -zip dist/plugin-demo-v0.1.0.zip   # add -force to overwrite

bash scripts/check-imports.sh
go build ./...
go run ./cmd/gen-api
```

### Plugin frontend: self-contained page directory + shell slots

A plugin's admin UI lives entirely under its page directory `src/pages/<dir>/` (pages, `api.ts`, stores, components, tests). The core shell contains no plugin-specific implementation:

- **Page entries**: at pack time `src/router/page-map.tsx` is scanned and every entry whose import points into the plugin's page directory is written to `frontend/page-map.json`; assemble restores each entry into `page-map.tsx` and `page-map.test.tsx`. A plugin may own several entries, e.g. the menu page `/system/notice/index` plus the fixed route `/system/message/index`.
- **Shell slots**: when the page directory contains `plugin-ui.tsx` (default export implementing `PluginUI`), assemble registers it in `src/plugins/registry.tsx` at the `// scaffold:imports` and `// scaffold:insert` markers (idempotent).

`PluginUI` slots and their consumers:

| Field | Consumed by | Purpose |
|-------|-------------|---------|
| `headerWidgets` | `HeaderWidgets` | Header component for a `WidgetKey` (e.g. the `notification` bell) |
| `widgetActions` | `HeaderWidgets` | Action when the same key is placed in the user dropdown |
| `listBanners` | `ListPagePanel` | Banner above list search panels (e.g. the urgent marquee) |
| `onSessionStart` / `onSessionStop` | `AdminLayout` / `stores/auth` | Start/stop plugin-owned polling or realtime on sign-in/sign-out |
| `onLocaleChange` | `stores/locale` | Refresh plugin caches after a language switch |

The core shell renders only registry contributions. In a clean host without the plugin, `widgetAvailable(key)` returns `false` for plugin-owned widgets (e.g. `notification`) so preferences and the user menu hide the entry; when the plugin is disabled server-side its endpoints answer 404 and the plugin components must degrade gracefully.

### Source hosted in an external GitHub repository

A plugin can also live in **a separate GitHub repository** instead of the host tree. The repository root uses the package layout directly (`manifest.json`, `backend/`, `frontend/`), with no zip artifact required.

```bash
# Export an in-host plugin as a repository layout (manifest.json at the root); push it to GitHub
go run ./cmd/pack-plugin -id demo -dir dist/repo-demo

# Fetch from GitHub and assemble at build time
go run ./cmd/assemble-plugin -repo https://github.com/acme/dragz-plugin-demo
go run ./cmd/assemble-plugin -repo acme/dragz-plugin-demo -ref v0.1.0
# Several plugins in one repository: point at a subdirectory
go run ./cmd/assemble-plugin -repo acme/dragz-plugins -subdir plugins/demo
# Private repositories: -token or the GITHUB_TOKEN / GH_TOKEN environment variable
# Also fetch dependency plugins from dependsOnRepos and install missing Go/npm deps
go run ./cmd/assemble-plugin -repo acme/dragz-plugin-demo -with-deps -sync-deps
```

- `-repo` accepts `https://github.com/<owner>/<repo>`, `owner/repo`, and `git@github.com:<owner>/<repo>.git`, plus `/tree/<ref>` and `/releases/tag/<tag>` URLs (the ref may then be omitted). `-ref` accepts a branch, tag, or commit; empty means the repository default branch.
- The tool downloads the GitHub archive zip (public: `/archive/<ref>.zip`; with a token: the API zipball) and then reuses the exact same validation and assembly path as `-zip` (`plugins/<id>`, `plugins/all`, page-map, locales). A rebuild is still required; the runtime model is unchanged.
- `-repo` and `-zip` are mutually exclusive. `-subdir` must stay inside the archive (no absolute paths or `..`).
- An external repository is **not** a Go module dependency: contract packages such as `internal/plugin` live under `internal/`, which Go forbids external modules from importing. Sources are therefore fetched into `plugins/<id>` before compilation, which also keeps them under `scripts/check-imports.sh`.

### Dependency handling

A plugin package **must not** contain `go.mod` / `go.sum` / `go.work` or `package.json` / lockfiles (both `pack-plugin` and `assemble-plugin` reject them): they would create a nested Go module or a separate npm project and break the host build. Third-party dependencies are declared in `manifest.json` and checked by `assemble-plugin`:

```json
{
  "dependsOn": ["system", "notice"],
  "dependsOnRepos": {
    "notice": "https://github.com/acme/dragz-plugin-notice",
    "extra": "acme/dragz-plugins#plugins/extra"
  },
  "goRequires": ["github.com/foo/bar@v1.2.3"],
  "npmDependencies": {"some-lib": "^2.1.0"}
}
```

- **Plugin-to-plugin** (`dependsOn`): `assemble-plugin` checks whether `plugins/<id>` exists. Missing with no `dependsOnRepos` entry fails immediately; with an entry but no `-with-deps` it fails with the repository URL; with `-with-deps` it fetches and assembles dependencies recursively (supports `#subdir` for monorepos and detects cycles). Runtime enable/disable/uninstall dependency checks remain in `plugincenter` (see §7).
- **Go modules** (`goRequires`, `module@version`, semver required, one entry per module): compared with the host `backend/go.mod`; a host version equal or higher satisfies it. Missing entries fail with the exact `go get` command; `-sync-deps` runs `go get module@version`.
- **npm packages** (`npmDependencies`, package name → version range): compared with `dependencies` / `devDependencies` in `frontend/admin/package.json`; an existing entry satisfies it (host version wins). Missing entries fail with the exact `npm install` command; `-sync-deps` merges them into `dependencies` and runs `npm install` (this modifies `package.json` and the lockfile).
- Dependency checks and `-sync-deps` run before `plugins/<id>` is written, so a missing or failed dependency never leaves a half-installed plugin.

| Action | Meaning |
|--------|---------|
| pack / assemble | Artifact delivery and build-time install; requires rebuild |
| Plugin center enable/disable | Runtime switch; binary unchanged |
| Uninstall | Drops DB objects; sources remain compiled in |

## 4.2 Cross-plugin communication (eventbus)

Plugins **must not** import each other (`scripts/check-imports.sh`). Collaborate via:

- **Sync**: platform interfaces / shared deps on `app.Context`
- **Async**: in-process `platform/eventbus` on `app.Context.Bus`

`plugins/demo` publishes `demo.pinged` from its ping handler.

## 5. Migrations

- Location: `plugins/<id>/migrations/NNN_name.sql`, read in with `go:embed`. `NNN` is exactly three digits, so lexicographic order equals numeric order.
- **One file = one transaction**, committed together with its `sys_plugin_migration` record. A failure rolls back only this one file, and the next enable continues from it.
- **Append-only**: the SHA-256 of every applied file is recorded and compared on each run, and a modification makes enable fail (`ErrChecksumMismatch`). To fix something, fix forward with a new file.
- A file may contain multiple statements (executed without bound parameters, pgx uses the simple protocol), but **placeholders like `$1` must not appear**.
- All schema changes are serialized by a session-level `pg_advisory_lock`; `admin-api` is the only migration executor, and `jobs-runner` must start only after it has finished starting up.

## 6. Menus and Permissions

### Menus: declare them in `Meta.Menus`, do not write SQL

```go
Menus: []plugin.Menu{
    {
        Code:       "demo_page",     // sys_menu.code, unique table-wide
        Name:       "示例插件",          // Chinese label, written on first insert
        RoutePath:  "/demo",
        Component:  "/demo/index",
        Icon:       "lucide:puzzle",
        Sort:       900,
        ParentCode: "",                 // empty = top level, or point at a core menu
    },
},
```

Four rules:

1. **Never write `sys_menu.id`.** The sequence allocates it, so a plugin needs no reserved range and cannot collide with another plugin. `plugin_id` is filled in from `Meta.ID`.
2. **`Code` is the unique key**, in the same namespace as core menus. A collision **fails startup or enable** (`ErrMenuCodeTaken`) instead of being swallowed by `ON CONFLICT DO NOTHING`, which used to leave a plugin "enabled" with no menu at all.
3. **Structure is re-applied, presentation is written once.** Parent, type, route and icon follow the declaration; `Name` / `Sort` are only written on the first insert, so an administrator's edits survive. The English label of a menu or button lives in the frontend locale pack under `menu.<code>` / `perm.<code>` — no database column.
4. **The declaration is the whole truth.** Drop a `Code` from `Menus` and the row is soft deleted on the next enable (the sidebar entry disappears) while its `sys_role_menu` grants are kept; add it back and the same row is revived with the same id and grants. Menus created by hand in the admin UI always have an empty `plugin_id`, so they never fall into a plugin's retirement scope.

`ParentCode` may point at a core menu or at another plugin's menu, so plugins can hang off the core tree. Pointing at a code that does not exist raises `ErrMenuParentMissing` — a typo never turns into a top-level menu.

Why not in a migration: a migration runs once and is then frozen by its checksum, so a wrong id is wrong forever (the only fix is another migration, while the old row still holds the slot). A declaration is replayed on every enable, so fixing the code fixes the row.

### Migrating from the old style

If an existing plugin still inserts its menu from a migration, the route depends on the plugin's state in the **target** database:

- **Never enabled there** (no row in `sys_plugin_migration`): edit `001` directly — delete the menu INSERT and move the menu into `Meta.Menus`. With no checksum on record, editing the file is safe.
- **Already enabled**: not a single byte of `001` may change. Just add the **same code** to `Meta.Menus` and enable once — the sync takes the existing row over, keeping its id and grants. The INSERT in the migration can stay; it only ever runs on first install.

Either way, ship the declaration first and confirm the sidebar looks right before touching the migration. Doing it the other way round leaves the menu missing for one release.

### Permissions: generated from `Route`, never seeded

Permission codes are generated by the startup sync from `Route.Permission` / `AnyOf` and mounted onto the page named by `MenuCode`:

```go
{
    Method: http.MethodGet, Path: "/api/demo/ping",
    Permission: "demo:ping",
    MenuCode:   "demo_page",      // must be written explicitly when derivation fails
    MenuName:   "连通性检查",
    Handler:    pingHandler,
}
```

Derivation rule: drop the last segment of the permission code as the action, turn hyphens in what remains into underscores, and take the first actually existing non-button menu from longest to shortest. The only candidate for `demo:ping` is `demo`, while the page code is `demo_page`, so it must be declared explicitly.

**A core plugin whose permission codes cannot be resolved to a page makes startup fail** (that is a programming error); **a regular plugin's are skipped and logged**, waiting for its menu to be created and filled in at enable time.

## 7. Enable and Disable

| Action | What happens |
|------|----------|
| Compiled in | Inserted into `sys_plugin` with `enabled = is_builtin`, i.e. **disabled by default** |
| Enable | Run pending migrations → sync declared menus → sync permission buttons → flip `enabled = true` → reload the route gate and Casbin |
| Disable | Only flips the switch. No DDL, no data deletion, no button retirement |

The effect of disabling is that **three layers disappear at once**: routes return 404 (byte-for-byte identical to a path that does not exist), menus are trimmed at the SQL layer, and permission codes disappear from `/api/auth/codes` and Casbin. Re-enabling is immediate and lossless.

`system` is builtin and is force-enabled in three places: catalog sync, the in-memory snapshot, and `UPDATE ... WHERE is_builtin = FALSE`. So `/api/health` and `/api/ready` never return 404.

**Multiple replicas**: each replica has its own in-memory snapshot. After startup, `admin-api` runs a 5-second watcher (`plugincenter.Watch`) that re-reads `sys_plugin` periodically, so a switch flipped on replica A takes effect on replica B at most one period later. Redis subscription is not used because go-zero's redis client has no subscriber, and polling a table with only a dozen rows is a better trade than one more connection plus reconnect/lost-message handling; the cost is that during that one period B still allows requests according to the old state.

## 7.1 Uninstall

Uninstall is a **destructive** operation, strictly separate from disable: disabling just turns the light off, uninstalling tears the light out.

| Precondition | Description |
|----------|------|
| Not builtin | `system` / `plugincenter` cannot be uninstalled |
| Disabled | If not disabled, returns 409 `errors.plugin.enabled_cannot_uninstall` directly |
| No enabled dependents | Otherwise 409 `errors.plugin.dependency_in_use` |

Once satisfied, the following actions complete in **a single transaction**, and a failure at any step rolls the whole thing back:

1. `DROP TABLE IF EXISTS` the tables declared in `Meta.DropTables` (no CASCADE; an error if another plugin's foreign key references them)
2. Delete the plugin's migration records from `sys_plugin_migration`
3. Delete the `sys_role_menu` → `sys_menu` rows with `plugin_id = <id>` (pages and buttons together)
4. Delete the catalog row from `sys_plugin`

The plugin is still compiled into the binary, so the catalog sync at the next startup inserts it back as **disabled**; enabling it again re-runs the migrations from `001`, which equals a fresh install. That is the full semantics of "uninstall"; no extra "uninstalled" status flag is needed.

A missing `DropTables` declaration does not error, it only leaves orphan tables — which is why the self-check list has an item for it.

## 8. Response Conventions

Plugins **must not** import `internal/httpapi` (that is the core application's internal implementation; the only exemption is `plugins/system`, which will be removed after P6). Write your own response body and keep the envelope consistent:

```go
func pingHandler(*app.Context) http.HandlerFunc {
    return func(w http.ResponseWriter, _ *http.Request) {
        w.Header().Set("Content-Type", "application/json; charset=utf-8")
        w.WriteHeader(http.StatusOK)
        _, _ = w.Write([]byte(`{"code":0,"message":"ok","data":{"pong":true}}`))
    }
}
```

When you need the database, cache or translator, take them from `*app.Context`; do not create your own connections.

## 9. Self-Check List

Before committing a new plugin:

- [ ] Prefer `go run ./cmd/new-plugin ...`, or hand-edit `plugins/all/all.go`; `go build ./...` passes
- [ ] `plugins/<id>/manifest.json` exists and `engineRange` covers the current `pluginapi.EngineVersion`
- [ ] Every `Meta.Menus[].Component` is registered in `frontend/admin/src/router/page-map.tsx` (`go test ./plugins/all -run TestPluginMenuComponentsMapped`)
- [ ] `bash scripts/check-imports.sh` passes (plugins do not import each other)
- [ ] Migration file names are `NNN_name.sql`, with no `$1`
- [ ] Menus are declared in `Meta.Menus` with a table-wide unique `Code`; no `sys_menu.id` in a migration
- [ ] If tables were created, their names are in `Meta.DropTables`
- [ ] No permission codes seeded by hand
- [ ] After `go run ./cmd/gen-api`, `api/openapi/openapi.json` has the corresponding paths
- [ ] The route baseline `internal/kernel/testdata/routes.golden` is updated (including the count on the first line)
- [ ] On a fresh database, enable once, disable once, enable again; menus and permission codes are as expected
- [ ] Uninstall once more, confirm tables, menus and migration records are gone, and that re-enabling gets back to the initial state
- [ ] For independent delivery: `go run ./cmd/pack-plugin -id <id>` produces a zip (or `-dir` exports a repository layout) that `assemble-plugin -zip` / `-repo` can install into a clean worktree

Uninstall performs a real `DROP TABLE`; the unit tests only cover identifier validation. To exercise real DDL, start a one-off database:

```bash
docker run -d --rm --name dragz-verify-pg \
  -e POSTGRES_USER=verify -e POSTGRES_PASSWORD=verify -e POSTGRES_DB=verify \
  -p 25433:5432 postgres:16-alpine
DRAGZ_VERIFY_DSN='postgres://verify:verify@127.0.0.1:25433/verify?sslmode=disable' \
  go test ./internal/store -run TestUninstallPlugin -v
docker stop dragz-verify-pg
```

When `DRAGZ_VERIFY_DSN` is not set these cases are skipped automatically, so `go test ./...` remains fully offline.

## 10. Common Errors

| Symptom | Cause |
|------|------|
| Startup reports `permission "x:y" has no owning menu` | A core route's permission code cannot be derived to a page; add `Route.MenuCode` |
| Enable fails with `ErrChecksumMismatch` | A migration file that was already applied has been modified. Add a new file, or restore the original by hand |
| Enable succeeds but the button does not appear | The page named by `Route.MenuCode` is not declared in `Meta.Menus`, or its `Code` is misspelled |
| `menu code already taken` at startup or enable | Two plugins declare the same `Code`, or it collides with a core menu |
| `declared menu parent does not exist` | `ParentCode` is a typo, or the parent belongs to a plugin that is not enabled |
| After disabling, the API returns 401 instead of 404 | The route gate was placed inside authentication. `Gate` must be outside `Authenticate` |
| The menu exists but the sidebar does not show it | The menu has `status != 1`, or its parent menu is disabled |
| Plugin buttons were "deleted" by a restart | Manually created buttons have `managed = 0` and are not retired; only synced ones are. Check whether the code was taken over by the sync |
| The table is still there after uninstall | It is not declared in `Meta.DropTables`, or the name is invalid (uppercase / schema-qualified / quoted names are rejected and the whole thing rolls back) |
| Uninstall returns 409 `enabled_cannot_uninstall` | Disable first, then uninstall; the two steps are kept separate so that "stopping the service" and "throwing data away" do not become one click |
