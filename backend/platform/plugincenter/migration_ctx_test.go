package plugincenter

import (
	"context"
	"testing"

	"dragz-admin/backend/internal/pkg/ctxkey"
)

func TestMigrationCtxPinsTenantAndBypass(t *testing.T) {
	ctx := migrationCtx(context.Background())
	tenant, ok := ctxkey.TenantIDFrom(ctx)
	if !ok || tenant != 1 {
		t.Fatalf("tenant = (%d, %v), want (1, true)", tenant, ok)
	}
	if !ctxkey.RLSBypassFrom(ctx) {
		t.Fatal("RLS bypass must be on for plugin migrations")
	}
}

func TestMigrationCtxOverridesCallerTenant(t *testing.T) {
	caller := ctxkey.WithTenantID(context.Background(), 9)
	ctx := migrationCtx(caller)
	tenant, _ := ctxkey.TenantIDFrom(ctx)
	if tenant != 1 {
		t.Fatalf("tenant = %d, want 1 (migration session, not caller)", tenant)
	}
}
