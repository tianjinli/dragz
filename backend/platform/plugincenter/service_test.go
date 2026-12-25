package plugincenter

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"dragz-admin/backend/internal/kernel"
	"dragz-admin/backend/internal/menuperm"
	"dragz-admin/backend/internal/plugin"
	"dragz-admin/backend/internal/pluginstate"
	"dragz-admin/backend/internal/store"
)

// fakeRepo mimics the SQL semantics of PluginRepository closely enough to test
// the service: a new row starts at enabled = is_builtin, an existing row keeps
// the administrator's choice, and builtins can never be toggled.
type fakeRepo struct {
	records      map[string]store.PluginRecord
	applied      map[string]map[string]string
	failVersions map[string]bool
	lockHeld     bool
	applyCalls   int
	// menuCodes is the sys_menu.code -> id index the button sync resolves
	// parents against; syncedButtons records what the sync wrote.
	menuCodes     map[string]uint64
	syncedButtons []menuperm.Button
	syncCalls     int
	// syncedMenus records the last declared-menu upsert.
	syncedMenus       []menuperm.MenuNode
	syncedMenuPlugins []string
	// uninstallCalls and droppedTables record the last Uninstall request.
	uninstallCalls int
	droppedTables  []string
	// syncedAuditCatalog records the last startup sync of sys_audit_catalog.
	syncedAuditCatalog []store.AuditCatalogEntry
	// syncedTenantSettings records every sys_config sync batch.
	syncedTenantSettings [][]store.TenantSettingEntry
}

func newFakeRepo() *fakeRepo {
	return &fakeRepo{
		records:      map[string]store.PluginRecord{},
		applied:      map[string]map[string]string{},
		failVersions: map[string]bool{},
		menuCodes:    map[string]uint64{},
	}
}

func (f *fakeRepo) MenuCodeIndex(context.Context) (map[string]uint64, error) {
	return f.menuCodes, nil
}

func (f *fakeRepo) SyncPermissionMenus(_ context.Context, buttons []menuperm.Button) error {
	f.syncCalls++
	f.syncedButtons = buttons
	return nil
}

func (f *fakeRepo) SyncPluginMenus(_ context.Context, pluginIDs []string, nodes []menuperm.MenuNode) error {
	f.syncedMenuPlugins = pluginIDs
	f.syncedMenus = nodes
	return nil
}

func (f *fakeRepo) Bootstrap(context.Context) error { return nil }
func (f *fakeRepo) Seed(context.Context) error      { return nil }

func (f *fakeRepo) SyncAuditCatalog(_ context.Context, entries []store.AuditCatalogEntry) error {
	f.syncedAuditCatalog = append([]store.AuditCatalogEntry(nil), entries...)
	return nil
}

func (f *fakeRepo) SyncTenantSettings(_ context.Context, _ []string, entries []store.TenantSettingEntry) error {
	f.syncedTenantSettings = append(f.syncedTenantSettings, append([]store.TenantSettingEntry(nil), entries...))
	return nil
}

func (f *fakeRepo) SyncCatalog(_ context.Context, entries []store.PluginCatalogEntry) error {
	for _, entry := range entries {
		record, exists := f.records[entry.ID]
		if !exists {
			record = store.PluginRecord{ID: entry.ID, Enabled: entry.Builtin}
		}
		record.Name = entry.Name
		record.Version = entry.Version
		record.Description = entry.Description
		record.Builtin = entry.Builtin
		if entry.Builtin {
			record.Enabled = true
		}
		f.records[entry.ID] = record
	}
	return nil
}

func (f *fakeRepo) ListPlugins(context.Context) ([]store.PluginRecord, error) {
	out := make([]store.PluginRecord, 0, len(f.records))
	for _, record := range f.records {
		out = append(out, record)
	}
	return out, nil
}

func (f *fakeRepo) SetPluginEnabled(_ context.Context, pluginID string, enabled bool) (bool, error) {
	record, ok := f.records[pluginID]
	if !ok || record.Builtin {
		return false, nil
	}
	record.Enabled = enabled
	if enabled {
		now := time.Now()
		record.EnabledAt = now
		if record.InstalledAt.IsZero() {
			record.InstalledAt = now
		}
	}
	f.records[pluginID] = record
	return true, nil
}

func (f *fakeRepo) MarkPluginInstalled(_ context.Context, pluginID string) (bool, error) {
	record, ok := f.records[pluginID]
	if !ok || record.Builtin {
		return false, nil
	}
	if record.InstalledAt.IsZero() {
		record.InstalledAt = time.Now()
	}
	f.records[pluginID] = record
	return true, nil
}

func (f *fakeRepo) SetPluginError(_ context.Context, pluginID, message string) error {
	record := f.records[pluginID]
	record.LastError = message
	f.records[pluginID] = record
	return nil
}

func (f *fakeRepo) AppliedMigrations(_ context.Context, pluginID string) (map[string]string, error) {
	out := map[string]string{}
	for version, sum := range f.applied[pluginID] {
		out[version] = sum
	}
	return out, nil
}

func (f *fakeRepo) AppliedMigrationsAll(_ context.Context) (map[string]map[string]bool, error) {
	out := map[string]map[string]bool{}
	for pluginID, versions := range f.applied {
		flags := map[string]bool{}
		for version := range versions {
			flags[version] = true
		}
		out[pluginID] = flags
	}
	return out, nil
}

func (f *fakeRepo) ApplyMigration(_ context.Context, pluginID, version, _, sum, _ string) error {
	f.applyCalls++
	if f.failVersions[pluginID+"/"+version] {
		return errors.New("synthetic migration failure")
	}
	if f.applied[pluginID] == nil {
		f.applied[pluginID] = map[string]string{}
	}
	f.applied[pluginID][version] = sum
	return nil
}

func (f *fakeRepo) AcquireMigrationLock(context.Context, time.Duration) (func(), error) {
	if f.lockHeld {
		return nil, store.ErrMigrationBusy
	}
	f.lockHeld = true
	return func() { f.lockHeld = false }, nil
}

// UninstallPlugin records what it was asked to drop, then mirrors the real
// repository's effect on the in-memory catalog.
func (f *fakeRepo) UninstallPlugin(_ context.Context, pluginID string, dropTables []string) error {
	f.uninstallCalls++
	f.droppedTables = append([]string(nil), dropTables...)
	delete(f.records, pluginID)
	delete(f.applied, pluginID)
	return nil
}

func metas() []plugin.Meta {
	return []plugin.Meta{
		{ID: "system", Name: "系统核心", Version: "1.0.0", Builtin: true},
		{ID: "demo", Name: "示例插件", Version: "0.1.0", DependsOn: []string{"system"},
			DropTables: []string{"demo"}},
		{ID: "extra", Name: "依赖 demo 的插件", Version: "0.1.0", DependsOn: []string{"demo"}},
	}
}

func sources() []plugin.MigrationSource {
	return []plugin.MigrationSource{{
		PluginID: "demo",
		Migrations: []plugin.Migration{
			{Version: "001", Name: "init", SQL: "CREATE TABLE demo (id BIGINT);"},
			{Version: "002", Name: "seed", SQL: "INSERT INTO demo VALUES (1);"},
		},
	}}
}

func newService(t *testing.T) (*Service, *fakeRepo) {
	t.Helper()
	repo := newFakeRepo()
	service, err := New(repo, metas(), sources(), nil)
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	return service, repo
}

func TestNewRejectsBadMigrationVersions(t *testing.T) {
	repo := newFakeRepo()
	_, err := New(repo, metas(), []plugin.MigrationSource{{
		PluginID:   "demo",
		Migrations: []plugin.Migration{{Version: "1", Name: "bad", SQL: "SELECT 1"}},
	}}, nil)
	if err == nil || !strings.Contains(err.Error(), "must match") {
		t.Fatalf("err = %v, want a version-format error", err)
	}
}

func TestNewRejectsDuplicateVersions(t *testing.T) {
	repo := newFakeRepo()
	_, err := New(repo, metas(), []plugin.MigrationSource{{
		PluginID: "demo",
		Migrations: []plugin.Migration{
			{Version: "001", Name: "a", SQL: "SELECT 1"},
			{Version: "001", Name: "b", SQL: "SELECT 2"},
		},
	}}, nil)
	if err == nil {
		t.Fatal("New: want a duplicate-version error")
	}
}

// Startup must leave builtins on and everything else off (ship dark).
func TestRunStartupShipsNewPluginsDisabled(t *testing.T) {
	service, _ := newService(t)

	if err := service.RunStartup(context.Background()); err != nil {
		t.Fatalf("RunStartup: %v", err)
	}
	if !service.Enabled("system") {
		t.Fatal("system must be enabled")
	}
	if service.Enabled("demo") || service.Enabled("extra") {
		t.Fatal("non-builtin plugins must start disabled")
	}
	if !service.Builtin("system") || service.Builtin("demo") {
		t.Fatal("builtin flags are wrong")
	}
}

func TestEnableRunsMigrationsThenFlipsFlag(t *testing.T) {
	service, repo := newService(t)
	if err := service.RunStartup(context.Background()); err != nil {
		t.Fatalf("RunStartup: %v", err)
	}

	if err := service.Enable(context.Background(), "demo"); err != nil {
		t.Fatalf("Enable: %v", err)
	}
	if !service.Enabled("demo") {
		t.Fatal("demo must be enabled")
	}
	if len(repo.applied["demo"]) != 2 {
		t.Fatalf("applied = %v, want both files", repo.applied["demo"])
	}

	// Re-enabling must be a no-op: no duplicate migration rows.
	before := repo.applyCalls
	if err := service.Enable(context.Background(), "demo"); err != nil {
		t.Fatalf("Enable again: %v", err)
	}
	if repo.applyCalls != before {
		t.Fatalf("applyCalls = %d, want %d (nothing to do)", repo.applyCalls, before)
	}
}

func TestEnableRejectsDisabledDependency(t *testing.T) {
	service, _ := newService(t)
	if err := service.RunStartup(context.Background()); err != nil {
		t.Fatalf("RunStartup: %v", err)
	}

	err := service.Enable(context.Background(), "extra")
	if !errors.Is(err, pluginstate.ErrDependencyDisabled) {
		t.Fatalf("err = %v, want ErrDependencyDisabled", err)
	}
}

func TestEnableKeepsPluginOffWhenMigrationFails(t *testing.T) {
	service, repo := newService(t)
	if err := service.RunStartup(context.Background()); err != nil {
		t.Fatalf("RunStartup: %v", err)
	}
	repo.failVersions["demo/002"] = true

	err := service.Enable(context.Background(), "demo")
	if !errors.Is(err, pluginstate.ErrMigrationFailed) {
		t.Fatalf("err = %v, want ErrMigrationFailed", err)
	}
	if service.Enabled("demo") {
		t.Fatal("demo must stay disabled after a failed migration")
	}
	if repo.records["demo"].LastError == "" {
		t.Fatal("last_error should explain the failure")
	}
	if len(repo.applied["demo"]) != 1 {
		t.Fatalf("applied = %v, want only 001 (resumable)", repo.applied["demo"])
	}
}

func TestDisableRejectsBuiltinAndInUse(t *testing.T) {
	service, _ := newService(t)
	if err := service.RunStartup(context.Background()); err != nil {
		t.Fatalf("RunStartup: %v", err)
	}
	if err := service.Enable(context.Background(), "demo"); err != nil {
		t.Fatalf("Enable demo: %v", err)
	}
	if err := service.Enable(context.Background(), "extra"); err != nil {
		t.Fatalf("Enable extra: %v", err)
	}

	if err := service.Disable(context.Background(), "system"); !errors.Is(err, pluginstate.ErrBuiltin) {
		t.Fatalf("Disable(system) = %v, want ErrBuiltin", err)
	}
	if err := service.Disable(context.Background(), "demo"); !errors.Is(err, pluginstate.ErrDependencyInUse) {
		t.Fatalf("Disable(demo) = %v, want ErrDependencyInUse", err)
	}

	if err := service.Disable(context.Background(), "extra"); err != nil {
		t.Fatalf("Disable(extra): %v", err)
	}
	if err := service.Disable(context.Background(), "demo"); err != nil {
		t.Fatalf("Disable(demo): %v", err)
	}
	if service.Enabled("demo") {
		t.Fatal("demo must be disabled")
	}
	// Disabling keeps the migration bookkeeping, so re-enabling is instant.
	if len(repo0(service).applied["demo"]) != 2 {
		t.Fatal("migration rows must survive a disable")
	}
}

func TestDisableUnknownPlugin(t *testing.T) {
	service, _ := newService(t)
	if err := service.RunStartup(context.Background()); err != nil {
		t.Fatalf("RunStartup: %v", err)
	}
	if err := service.Disable(context.Background(), "nope"); !errors.Is(err, pluginstate.ErrNotFound) {
		t.Fatalf("err = %v, want ErrNotFound", err)
	}
}

// Uninstall is destructive, so every guard must hold before any DDL runs.
func TestUninstallGuards(t *testing.T) {
	service, repo := newService(t)
	if err := service.RunStartup(context.Background()); err != nil {
		t.Fatalf("RunStartup: %v", err)
	}
	if err := service.Enable(context.Background(), "demo"); err != nil {
		t.Fatalf("Enable demo: %v", err)
	}
	if err := service.Enable(context.Background(), "extra"); err != nil {
		t.Fatalf("Enable extra: %v", err)
	}

	if err := service.Uninstall(context.Background(), "nope"); !errors.Is(err, pluginstate.ErrNotFound) {
		t.Fatalf("Uninstall(nope) = %v, want ErrNotFound", err)
	}
	if err := service.Uninstall(context.Background(), "system"); !errors.Is(err, pluginstate.ErrBuiltin) {
		t.Fatalf("Uninstall(system) = %v, want ErrBuiltin", err)
	}
	// An enabled plugin must be stopped before its data is thrown away.
	if err := service.Uninstall(context.Background(), "demo"); !errors.Is(err, pluginstate.ErrPluginEnabled) {
		t.Fatalf("Uninstall(demo, enabled) = %v, want ErrPluginEnabled", err)
	}
	if repo.uninstallCalls != 0 {
		t.Fatalf("UninstallPlugin called %d times, want 0 while guards reject", repo.uninstallCalls)
	}

	if err := service.Disable(context.Background(), "extra"); err != nil {
		t.Fatalf("Disable extra: %v", err)
	}
	// Now nothing depends on demo being live, so the guard that blocked the
	// uninstall is gone; the remaining check (enabled) still rejects.
	if err := service.Uninstall(context.Background(), "demo"); !errors.Is(err, pluginstate.ErrPluginEnabled) {
		t.Fatalf("Uninstall(demo, enabled) = %v, want ErrPluginEnabled", err)
	}
	if repo.uninstallCalls != 0 {
		t.Fatalf("UninstallPlugin called %d times, want 0 while a guard rejects", repo.uninstallCalls)
	}
}

func TestUninstallRejectsNoUninstallPlugin(t *testing.T) {
	repo := newFakeRepo()
	service, err := New(repo, []plugin.Meta{
		{ID: "system", Name: "系统核心", Version: "1.0.0", Builtin: true},
		{ID: "vault", Name: "受保护插件", Version: "0.1.0", NoUninstall: true},
	}, nil, nil)
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	if err := service.RunStartup(context.Background()); err != nil {
		t.Fatalf("RunStartup: %v", err)
	}
	if err := service.Enable(context.Background(), "vault"); err != nil {
		t.Fatalf("Enable vault: %v", err)
	}
	if err := service.Disable(context.Background(), "vault"); err != nil {
		t.Fatalf("Disable vault: %v", err)
	}
	if err := service.Uninstall(context.Background(), "vault"); !errors.Is(err, pluginstate.ErrUnremovable) {
		t.Fatalf("Uninstall(vault) = %v, want ErrUnremovable", err)
	}
	if repo.uninstallCalls != 0 {
		t.Fatalf("UninstallPlugin called %d times, want 0", repo.uninstallCalls)
	}
	items, err := service.List(context.Background())
	if err != nil {
		t.Fatalf("List: %v", err)
	}
	for _, item := range items {
		if item.ID == "vault" && !item.NoUninstall {
			t.Fatal("List: vault NoUninstall = false, want true")
		}
	}
}

func TestUninstallDropsDeclaredTablesAndResetsPlugin(t *testing.T) {
	service, repo := newService(t)
	if err := service.RunStartup(context.Background()); err != nil {
		t.Fatalf("RunStartup: %v", err)
	}
	if err := service.Enable(context.Background(), "demo"); err != nil {
		t.Fatalf("Enable demo: %v", err)
	}
	if err := service.Disable(context.Background(), "demo"); err != nil {
		t.Fatalf("Disable demo: %v", err)
	}

	if err := service.Uninstall(context.Background(), "demo"); err != nil {
		t.Fatalf("Uninstall(demo): %v", err)
	}
	if repo.uninstallCalls != 1 {
		t.Fatalf("UninstallPlugin called %d times, want 1", repo.uninstallCalls)
	}
	if len(repo.droppedTables) != 1 || repo.droppedTables[0] != "demo" {
		t.Fatalf("dropped tables = %v, want [demo]", repo.droppedTables)
	}
	// Migration bookkeeping is gone; the catalog row is recreated clean so the
	// plugin shows as Available (installed_at cleared) without a restart.
	if len(repo.applied["demo"]) != 0 {
		t.Fatalf("migration rows = %v, want none", repo.applied["demo"])
	}
	record, exists := repo.records["demo"]
	if !exists {
		t.Fatal("catalog row must be restored as Available after uninstall")
	}
	if !record.InstalledAt.IsZero() || !record.EnabledAt.IsZero() || record.Enabled {
		t.Fatalf("catalog after uninstall = %+v, want clean Available row", record)
	}
	if service.Enabled("demo") {
		t.Fatal("demo must not be enabled after uninstall")
	}
	infos, err := service.List(context.Background())
	if err != nil {
		t.Fatalf("List after uninstall: %v", err)
	}
	for _, info := range infos {
		if info.ID == "demo" && info.Installed {
			t.Fatal("demo must report installed=false after uninstall")
		}
	}

	// Install again without a process restart: stamps installed_at, stays disabled.
	// Background context has no tenant — the same shape that used to break
	// a plugin's 001 migration against sys_role_menu via app_fill_tenant_id.
	if err := service.Install(context.Background(), "demo"); err != nil {
		t.Fatalf("Install after uninstall: %v", err)
	}
	if service.Enabled("demo") {
		t.Fatal("demo must stay disabled after Install")
	}
	if repo.records["demo"].InstalledAt.IsZero() {
		t.Fatal("installed_at must be stamped after reinstall")
	}
}

// A non-builtin plugin whose startup migration fails is disabled, but the
// process still boots.
func TestRunStartupAutoDisablesOnMigrationFailure(t *testing.T) {
	repo := newFakeRepo()
	service, err := New(repo, metas(), sources(), nil)
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	// Pretend an earlier run enabled demo, and now its migration breaks.
	repo.records["demo"] = store.PluginRecord{ID: "demo", Enabled: true}
	repo.failVersions["demo/001"] = true

	if err := service.RunStartup(context.Background()); err != nil {
		t.Fatalf("RunStartup must not fail for a non-builtin plugin: %v", err)
	}
	if service.Enabled("demo") {
		t.Fatal("demo must be auto-disabled")
	}
	if repo.records["demo"].LastError == "" {
		t.Fatal("last_error should explain the auto-disable")
	}
}

func TestListReportsPendingMigrations(t *testing.T) {
	service, _ := newService(t)
	if err := service.RunStartup(context.Background()); err != nil {
		t.Fatalf("RunStartup: %v", err)
	}

	infos, err := service.List(context.Background())
	if err != nil {
		t.Fatalf("List: %v", err)
	}
	byID := map[string]pluginstate.Info{}
	for _, info := range infos {
		byID[info.ID] = info
	}
	if got := byID["demo"].PendingMigrations; got != 2 {
		t.Fatalf("demo pending = %d, want 2", got)
	}
	if got := byID["system"].PendingMigrations; got != 0 {
		t.Fatalf("system pending = %d, want 0", got)
	}
	if byID["demo"].DependsOn == nil {
		t.Fatal("DependsOn must never be nil in the JSON payload")
	}
	// Fresh catalog sync: demo has never been installed, so Uninstall must not
	// be offered. Builtin system is always installed.
	if byID["demo"].Installed {
		t.Fatal("demo must not be installed before the first install")
	}
	if !byID["system"].Installed {
		t.Fatal("system builtin must report installed")
	}

	// Install applies migrations without enabling.
	if err := service.Install(context.Background(), "demo"); err != nil {
		t.Fatalf("Install: %v", err)
	}
	infos, err = service.List(context.Background())
	if err != nil {
		t.Fatalf("List: %v", err)
	}
	for _, info := range infos {
		if info.ID != "demo" {
			continue
		}
		if info.PendingMigrations != 0 {
			t.Fatalf("demo pending after install = %d, want 0", info.PendingMigrations)
		}
		if !info.Installed {
			t.Fatal("demo must report installed after Install")
		}
		if info.Enabled {
			t.Fatal("demo must stay disabled after Install")
		}
	}
}

func TestInstallLeavesPluginDisabled(t *testing.T) {
	service, repo := newService(t)
	if err := service.RunStartup(context.Background()); err != nil {
		t.Fatalf("RunStartup: %v", err)
	}
	repo.syncedMenuPlugins = nil
	repo.syncCalls = 0

	if err := service.Install(context.Background(), "demo"); err != nil {
		t.Fatalf("Install: %v", err)
	}
	if service.Enabled("demo") {
		t.Fatal("demo must stay disabled after Install")
	}
	if repo.records["demo"].InstalledAt.IsZero() {
		t.Fatal("installed_at must be stamped")
	}
	if len(repo.applied["demo"]) != 2 {
		t.Fatalf("applied migrations = %d, want 2", len(repo.applied["demo"]))
	}
	// Menus and permission buttons stay unsynced until Enable.
	if len(repo.syncedMenuPlugins) != 0 {
		t.Fatalf("Install must not sync menus, got %v", repo.syncedMenuPlugins)
	}
	if repo.syncCalls != 0 {
		t.Fatalf("Install must not sync permission buttons, got %d calls", repo.syncCalls)
	}

	if err := service.Enable(context.Background(), "demo"); err != nil {
		t.Fatalf("Enable after Install: %v", err)
	}
	if !service.Enabled("demo") {
		t.Fatal("demo must be enabled after Enable")
	}
}

func TestEnableReportsBusyLock(t *testing.T) {
	service, repo := newService(t)
	if err := service.RunStartup(context.Background()); err != nil {
		t.Fatalf("RunStartup: %v", err)
	}
	repo.lockHeld = true

	err := service.Enable(context.Background(), "demo")
	if !errors.Is(err, pluginstate.ErrMigrationBusy) {
		t.Fatalf("err = %v, want ErrMigrationBusy", err)
	}
}

// repo0 is a test helper that reaches the fake repository behind a service.
func repo0(s *Service) *fakeRepo {
	return s.repo.(*fakeRepo)
}

// routeBound builds a kernel.Bound the way the registry would.
func routeBound(pluginID, permission, method, path string) kernel.Bound {
	return kernel.Bound{
		PluginID: pluginID,
		Route:    plugin.Route{Method: method, Path: path, Permission: permission},
	}
}

func TestRunStartupSyncsPermissionButtons(t *testing.T) {
	repo := newFakeRepo()
	repo.menuCodes = map[string]uint64{"system_user": 11}
	service, err := New(repo, metas(), sources(), []kernel.Bound{
		routeBound("system", "system:user:query", "GET", "/api/system/users"),
		routeBound("system", "system:user:create", "POST", "/api/system/users"),
	})
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	if err := service.RunStartup(context.Background()); err != nil {
		t.Fatalf("RunStartup: %v", err)
	}
	if len(repo.syncedButtons) != 2 {
		t.Fatalf("expected 2 buttons, got %d", len(repo.syncedButtons))
	}
	if repo.syncedButtons[0].ParentID != 11 || repo.syncedButtons[0].Code != "system:user:query" {
		t.Fatalf("unexpected button: %+v", repo.syncedButtons[0])
	}
	if repo.syncedButtons[0].Name != "查询用户" {
		t.Fatalf("name = %q, want 查询用户", repo.syncedButtons[0].Name)
	}
}

// A core route without an owning menu is a programming error: the button would
// be ungrantable and invisible, so the process must refuse to start.
func TestRunStartupRejectsBuiltinPermissionWithoutMenu(t *testing.T) {
	repo := newFakeRepo()
	service, err := New(repo, metas(), sources(), []kernel.Bound{
		routeBound("system", "system:missing:query", "GET", "/api/system/missing"),
	})
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	err = service.RunStartup(context.Background())
	if err == nil || !strings.Contains(err.Error(), "system:missing:query") {
		t.Fatalf("err = %v, want a missing-menu error naming the code", err)
	}
}

// A plugin whose page does not exist yet is normal before its first enable.
func TestRunStartupSkipsPluginPermissionWithoutMenu(t *testing.T) {
	repo := newFakeRepo()
	service, err := New(repo, metas(), sources(), []kernel.Bound{
		routeBound("demo", "demo:ping", "GET", "/api/demo/ping"),
	})
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	if err := service.RunStartup(context.Background()); err != nil {
		t.Fatalf("RunStartup: %v", err)
	}
	if len(repo.syncedButtons) != 0 {
		t.Fatalf("expected no buttons, got %d", len(repo.syncedButtons))
	}
}

// A disabled plugin contributes no menus: the row is an installation artifact,
// created when the plugin is enabled.
func TestRunStartupSkipsMenusOfDisabledPlugins(t *testing.T) {
	repo := newFakeRepo()
	service, err := New(repo, []plugin.Meta{
		{ID: "system", Name: "系统核心", Version: "1.0.0", Builtin: true},
		{ID: "demo", Name: "示例插件", Version: "0.1.0", DependsOn: []string{"system"},
			Menus: []plugin.Menu{{Code: "demo_page", Name: "示例"}}},
	}, nil, nil)
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	if err := service.RunStartup(context.Background()); err != nil {
		t.Fatalf("RunStartup: %v", err)
	}
	if len(repo.syncedMenus) != 0 {
		t.Fatalf("synced %d menus for a disabled plugin, want 0", len(repo.syncedMenus))
	}
	for _, id := range repo.syncedMenuPlugins {
		if id == "demo" {
			t.Fatal("a disabled plugin must not be in the menu sync scope")
		}
	}
}

// Enabling must upsert the declared menus before the flag flips, so the menu
// exists by the time the plugin is live.
func TestEnableSyncsDeclaredMenus(t *testing.T) {
	repo := newFakeRepo()
	service, err := New(repo, []plugin.Meta{
		{ID: "system", Name: "系统核心", Version: "1.0.0", Builtin: true},
		{ID: "demo", Name: "示例插件", Version: "0.1.0", DependsOn: []string{"system"},
			Menus: []plugin.Menu{{
				Code:       "demo_page",
				Name:       "示例",
				RoutePath:  "/demo",
				Component:  "/demo/index",
				ParentCode: "",
				Icon:       "lucide:box",
				Sort:       10,
				Type:       "",
				Redirect:   "",
			}}},
	}, nil, nil)
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	ctx := context.Background()
	if err := service.RunStartup(ctx); err != nil {
		t.Fatalf("RunStartup: %v", err)
	}
	if err := service.Enable(ctx, "demo"); err != nil {
		t.Fatalf("Enable: %v", err)
	}
	if len(repo.syncedMenus) != 1 {
		t.Fatalf("synced %d menus, want 1", len(repo.syncedMenus))
	}
	node := repo.syncedMenus[0]
	if node.Code != "demo_page" || node.PluginID != "demo" || node.RoutePath != "/demo" {
		t.Fatalf("node = %+v", node)
	}
	scoped := false
	for _, id := range repo.syncedMenuPlugins {
		if id == "demo" {
			scoped = true
		}
	}
	if !scoped {
		t.Fatalf("sync scope %v does not include the plugin being enabled", repo.syncedMenuPlugins)
	}
}

// A menu declared by two plugins is a programming error and must fail New,
// not silently overwrite one of them at enable time.
func TestNewRejectsMenuCodeDeclaredTwice(t *testing.T) {
	repo := newFakeRepo()
	_, err := New(repo, []plugin.Meta{
		{ID: "system", Name: "系统核心", Version: "1.0.0", Builtin: true},
		{ID: "demo", Name: "示例插件", Version: "0.1.0", Menus: []plugin.Menu{{Code: "shared_page"}}},
		{ID: "extra", Name: "另一个插件", Version: "0.1.0", Menus: []plugin.Menu{{Code: "shared_page"}}},
	}, nil, nil)
	if err == nil || !strings.Contains(err.Error(), "shared_page") {
		t.Fatalf("err = %v, want a duplicate-menu-code error", err)
	}
}

// A menu that is its own parent would make the tree query loop; New catches it.
func TestNewRejectsMenuCycle(t *testing.T) {
	repo := newFakeRepo()
	_, err := New(repo, []plugin.Meta{
		{ID: "system", Name: "系统核心", Version: "1.0.0", Builtin: true},
		{ID: "demo", Name: "示例插件", Version: "0.1.0",
			Menus: []plugin.Menu{{Code: "a", ParentCode: "b"}, {Code: "b", ParentCode: "a"}}},
	}, nil, nil)
	if err == nil {
		t.Fatal("New: want a menu-cycle error")
	}
}

func TestRunStartupSyncsDeclaredAuditCatalog(t *testing.T) {
	repo := newFakeRepo()
	service, err := New(repo, []plugin.Meta{
		{ID: "system", Name: "系统核心", Version: "1.0.0", Builtin: true},
		{
			ID: "demo", Name: "示例插件", Version: "0.1.0",
			AuditModules: []plugin.AuditEntry{{Code: "demo.invoice", ZH: "发票管理", EN: "Invoices"}},
			AuditActions: []plugin.AuditEntry{{Code: "reconcile", ZH: "对账", EN: "Reconcile"}},
		},
	}, nil, nil)
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	if err := service.RunStartup(context.Background()); err != nil {
		t.Fatalf("RunStartup: %v", err)
	}
	found := map[string]string{}
	for _, e := range repo.syncedAuditCatalog {
		found[e.Kind+":"+e.Code] = e.OwnerPlugin
	}
	if found["module:demo.invoice"] != "demo" || found["action:reconcile"] != "demo" {
		t.Fatalf("plugin audit contributions not synced: %v", found)
	}
	if found["module:system.user"] != "" || found["action:create"] != "" {
		t.Fatalf("core audit contributions must have an empty owner: %v", found)
	}
}
