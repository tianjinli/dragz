package store

import (
	"testing"
	"time"

	"github.com/DATA-DOG/go-sqlmock"
)

// Postgres returns bigint[] as a driver string such as "{11,12}". Scanning it
// straight into a []int64 fails at runtime, which used to make every tenant
// creation die after the invite INSERT with a 500. pq.Array is the supported
// decoder for the invite row shapes.
func TestScanInviteDecodesPostgresArray(t *testing.T) {
	db, mock, err := sqlmock.New()
	if err != nil {
		t.Fatalf("sqlmock: %v", err)
	}
	defer db.Close()

	cols := []string{"id", "tenant_id", "tenant_name", "email", "invited_user_id", "role_ids", "department_id",
		"position_ids", "is_tenant_admin", "status", "invited_by", "expires_at", "accepted_by", "accepted_at", "created_at"}
	now := time.Date(2026, 12, 3, 0, 0, 0, 0, time.UTC)
	rows := sqlmock.NewRows(cols).
		AddRow(int64(1), int64(2), "Acme", "a@example.com", int64(3), "{11,12}", nil, "{21}", true,
			"pending", int64(4), now, nil, nil, now).
		AddRow(int64(2), int64(2), "Acme", "", int64(0), "{}", nil, "{}", false,
			"pending", int64(4), now, nil, nil, now)
	mock.ExpectQuery(`SELECT .* FROM sys_tenant_invite`).WillReturnRows(rows)

	result, err := db.Query(`SELECT * FROM sys_tenant_invite`)
	if err != nil {
		t.Fatalf("query: %v", err)
	}
	defer result.Close()

	if !result.Next() {
		t.Fatal("no first row")
	}
	first, err := scanInviteWithTenant(result)
	if err != nil {
		t.Fatalf("scanInviteWithTenant: %v", err)
	}
	if len(first.RoleIDs) != 2 || first.RoleIDs[0] != 11 || first.RoleIDs[1] != 12 {
		t.Fatalf("RoleIDs = %v, want [11 12]", first.RoleIDs)
	}

	if !result.Next() {
		t.Fatal("no second row")
	}
	second, err := scanInviteWithTenant(result)
	if err != nil {
		t.Fatalf("scanInviteWithTenant empty array: %v", err)
	}
	if len(second.RoleIDs) != 0 {
		t.Fatalf("RoleIDs = %v, want empty", second.RoleIDs)
	}
	if err := result.Err(); err != nil {
		t.Fatalf("rows: %v", err)
	}
}
