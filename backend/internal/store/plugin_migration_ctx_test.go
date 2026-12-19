package store

import (
	"context"
	"testing"

	"github.com/DATA-DOG/go-sqlmock"

	"dragz-admin/backend/internal/pkg/ctxkey"
)

// Install/Enable are HTTP-triggered, so the request already carries a
// transaction opened by tenantHook on the application role. Schema work must
// not inherit it: *DB.BeginTx would then open a savepoint on that connection
// and run the DDL as dragz_app, which has no CREATE on schema public
// (SQLSTATE 42501). The migration context has to drop the transaction while
// keeping the RLS bypass and the seed tenant.
func TestPluginMigrationCtxDropsRequestTransaction(t *testing.T) {
	sqlDB, mock, err := sqlmock.New()
	if err != nil {
		t.Fatalf("sqlmock: %v", err)
	}
	defer func() { _ = sqlDB.Close() }()

	mock.ExpectBegin()
	parent, err := sqlDB.BeginTx(context.Background(), nil)
	if err != nil {
		t.Fatalf("begin request transaction: %v", err)
	}
	mock.ExpectRollback()
	defer func() { _ = parent.Rollback() }()

	migCtx := pluginMigrationCtx(ctxkey.WithTx(context.Background(), parent))

	if _, ok := ctxkey.TxFrom(migCtx); ok {
		t.Fatal("migration context still carries the request transaction")
	}
	if id, ok := ctxkey.TenantIDFrom(migCtx); !ok || id != 1 {
		t.Fatalf("tenant = %d (ok = %v), want 1", id, ok)
	}
	if !ctxkey.RLSBypassFrom(migCtx) {
		t.Fatal("migration context must bypass RLS")
	}
}
