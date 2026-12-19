package app

import (
	"context"
	"testing"
	"time"

	"github.com/DATA-DOG/go-sqlmock"

	"dragz-admin/backend/internal/pkg/casbinx"
	"dragz-admin/backend/internal/store"
)

// fakeEpochStore records the epoch key without a Redis dependency.
type fakeEpochStore struct {
	value string
	sets  int
}

func (f *fakeEpochStore) Get(key string) (string, error) { return f.value, nil }
func (f *fakeEpochStore) Set(key, value string) error {
	f.value = value
	f.sets++
	return nil
}

func newEpochTestContext(t *testing.T) (*Context, sqlmock.Sqlmock, *fakeEpochStore) {
	t.Helper()
	db, mock, err := sqlmock.New()
	if err != nil {
		t.Fatalf("sqlmock: %v", err)
	}
	t.Cleanup(func() { _ = db.Close() })
	enforcer, err := casbinx.NewEnforcer()
	if err != nil {
		t.Fatalf("casbin: %v", err)
	}
	epoch := &fakeEpochStore{}
	ctx := &Context{
		Auth:               store.NewAuthRepository(&store.DB{DB: db}),
		Casbin:             enforcer,
		epochStoreOverride: epoch,
	}
	return ctx, mock, epoch
}

func expectPolicies(mock sqlmock.Sqlmock, rows ...[]driverAny) {
	// ListCasbinPolicies opens its own short transaction with the RLS-bypass
	// session installed, reads, then rolls the read-only tx back.
	mock.ExpectBegin()
	mock.ExpectExec(`SELECT set_config\('app\.tenant_id'`).WithArgs("0").WillReturnResult(sqlmock.NewResult(0, 0))
	mock.ExpectExec(`SELECT set_config\('app\.rls_bypass'`).WithArgs("true").WillReturnResult(sqlmock.NewResult(0, 0))
	result := mock.NewRows([]string{"role_id", "tenant_id", "code"})
	for _, row := range rows {
		result.AddRow(row[0], row[1], row[2])
	}
	mock.ExpectQuery("SELECT rm\\.role_id").WillReturnRows(result)
	mock.ExpectCommit()
}

type driverAny = any

func TestReloadAuthorizationPublishesEpoch(t *testing.T) {
	ctx, mock, epoch := newEpochTestContext(t)
	expectPolicies(mock, []driverAny{int64(3), int64(1), "system:user:query"})

	if err := ctx.ReloadAuthorization(context.Background()); err != nil {
		t.Fatalf("reload: %v", err)
	}
	if epoch.sets != 1 || epoch.value == "" {
		t.Fatalf("epoch store: sets=%d value=%q, want one publish", epoch.sets, epoch.value)
	}
	if !ctx.Casbin.AllowAny([]uint64{3}, 1, "system:user:query") {
		t.Fatalf("policy not loaded into enforcer")
	}
	if stored, _ := ctx.authzEpoch.Load().(string); stored != epoch.value {
		t.Fatalf("local epoch %q != published %q", stored, epoch.value)
	}
}

func TestRefreshAuthorizationIfStale(t *testing.T) {
	ctx, mock, epoch := newEpochTestContext(t)

	// No epoch published yet: nothing to do, no queries expected.
	if err := ctx.RefreshAuthorizationIfStale(context.Background()); err != nil {
		t.Fatalf("stale check with empty store: %v", err)
	}

	// Another replica published epoch e1 with a policy set; ours must adopt it.
	expectPolicies(mock, []driverAny{int64(7), int64(2), "system:role:grant"})
	epoch.value = "e1"
	if err := ctx.RefreshAuthorizationIfStale(context.Background()); err != nil {
		t.Fatalf("refresh: %v", err)
	}
	if !ctx.Casbin.AllowAny([]uint64{7}, 2, "system:role:grant") {
		t.Fatalf("foreign epoch policy not adopted")
	}
	// Adopting must NOT re-publish, or replicas would ping-pong reloads.
	if epoch.sets != 0 {
		t.Fatalf("adopting a foreign epoch published %d times, want 0", epoch.sets)
	}

	// Unchanged epoch: no reload (no further query expectations on the mock).
	if err := ctx.RefreshAuthorizationIfStale(context.Background()); err != nil {
		t.Fatalf("second check: %v", err)
	}
}

func TestPermissionEpochKeyShape(t *testing.T) {
	// The epoch lives in the same Redis namespace as permission caches; keep it
	// outside the per-user key space so cache admin scans cannot delete it.
	if len(permissionEpochKey) >= len(permissionCachePrefix) &&
		permissionEpochKey[:len(permissionCachePrefix)] == permissionCachePrefix {
		t.Fatalf("epoch key %q must not collide with the per-user prefix %q", permissionEpochKey, permissionCachePrefix)
	}
	_ = time.Second
}
