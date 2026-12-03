package store

import (
	"context"
	"testing"
	"time"

	"github.com/DATA-DOG/go-sqlmock"
	"github.com/lib/pq"
)

// TestListPlatformTenantsFillsAllDomains guards the console list showing every
// domain, not just the primary slug. The batched domain read must be one query
// for the whole page and must attach hosts to the right tenant.
func TestListPlatformTenantsFillsAllDomains(t *testing.T) {
	db, mock, err := sqlmock.New()
	if err != nil {
		t.Fatalf("sqlmock: %v", err)
	}
	defer db.Close()

	created := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)

	mock.ExpectBegin()
	mock.ExpectExec(`SELECT set_config\('app\.tenant_id'`).
		WithArgs("0").
		WillReturnResult(sqlmock.NewResult(0, 0))
	mock.ExpectExec(`SELECT set_config\('app\.rls_bypass'`).
		WithArgs("true").
		WillReturnResult(sqlmock.NewResult(0, 0))
	mock.ExpectQuery(`SELECT COUNT\(\*\) FROM sys_tenant`).
		WithArgs("", "%%", false, int16(0)).
		WillReturnRows(sqlmock.NewRows([]string{"count"}).AddRow(int64(2)))

	tenantCols := []string{
		"id", "code", "name", "status", "remark", "created_at", "purge_after",
		"purge_status", "slug", "plan_id", "plan_name", "subscription_status",
		"expires_at", "trial_ends_at", "seats_used", "seats_limit",
	}
	mock.ExpectQuery(`FROM sys_tenant t`).
		WithArgs("", "%%", false, int16(0), 20, 0).
		WillReturnRows(sqlmock.NewRows(tenantCols).
			AddRow(int64(1), "default", "Default", int16(1), "", created, nil, "", "root",
				int64(0), "", "", nil, nil, int64(0), int64(0)).
			AddRow(int64(2), "acme", "Acme", int16(1), "", created, nil, "", "acme",
				int64(0), "", "", nil, nil, int64(0), int64(0)))

	// One batched domain query for both tenants on the page.
	mock.ExpectQuery(`SELECT tenant_id, host FROM sys_tenant_domain`).
		WithArgs(pq.Array([]uint64{1, 2})).
		WillReturnRows(sqlmock.NewRows([]string{"tenant_id", "host"}).
			AddRow(int64(1), "root.example.com").
			AddRow(int64(2), "billing.example.com").
			AddRow(int64(2), "shop.example.com:5280"))
	mock.ExpectCommit()

	repo := NewTenantRepository(&DB{DB: db})
	page, err := repo.ListPlatformTenants(context.Background(), "", nil, 1, 20)
	if err != nil {
		t.Fatalf("ListPlatformTenants: %v", err)
	}
	if page.Total != 2 || len(page.Items) != 2 {
		t.Fatalf("page total=%d items=%d", page.Total, len(page.Items))
	}

	first := page.Items[0].Domains
	if len(first) != 1 || first[0] != "root.example.com" {
		t.Fatalf("tenant 1 domains = %v", first)
	}
	second := page.Items[1].Domains
	if len(second) != 2 || second[0] != "billing.example.com" || second[1] != "shop.example.com:5280" {
		t.Fatalf("tenant 2 domains = %v", second)
	}

	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatalf("sql expectations: %v", err)
	}
}

// TestListPlatformTenantsEmptyPageSkipsDomainQuery ensures an empty result does
// not fire an unnecessary batched query.
func TestListPlatformTenantsEmptyPageSkipsDomainQuery(t *testing.T) {
	db, mock, err := sqlmock.New()
	if err != nil {
		t.Fatalf("sqlmock: %v", err)
	}
	defer db.Close()

	mock.ExpectBegin()
	mock.ExpectExec(`SELECT set_config\('app\.tenant_id'`).
		WithArgs("0").
		WillReturnResult(sqlmock.NewResult(0, 0))
	mock.ExpectExec(`SELECT set_config\('app\.rls_bypass'`).
		WithArgs("true").
		WillReturnResult(sqlmock.NewResult(0, 0))
	mock.ExpectQuery(`SELECT COUNT\(\*\) FROM sys_tenant`).
		WithArgs("", "%%", false, int16(0)).
		WillReturnRows(sqlmock.NewRows([]string{"count"}).AddRow(int64(0)))
	mock.ExpectQuery(`FROM sys_tenant t`).
		WithArgs("", "%%", false, int16(0), 20, 0).
		WillReturnRows(sqlmock.NewRows([]string{
			"id", "code", "name", "status", "remark", "created_at", "purge_after",
			"purge_status", "slug", "plan_id", "plan_name", "subscription_status",
			"expires_at", "trial_ends_at", "seats_used", "seats_limit",
		}))
	mock.ExpectCommit()

	repo := NewTenantRepository(&DB{DB: db})
	page, err := repo.ListPlatformTenants(context.Background(), "", nil, 1, 20)
	if err != nil {
		t.Fatalf("ListPlatformTenants: %v", err)
	}
	if len(page.Items) != 0 {
		t.Fatalf("expected empty page, got %d items", len(page.Items))
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatalf("sql expectations: %v", err)
	}
}
