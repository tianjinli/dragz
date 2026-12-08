package store

import (
	"context"
	"database/sql"
	"errors"
	"regexp"
	"testing"
	"time"

	"github.com/DATA-DOG/go-sqlmock"
	"github.com/lib/pq"
)

func TestWithTenantAdminRoleID(t *testing.T) {
	if got := withTenantAdminRoleID(nil, 0); got != nil {
		t.Fatalf("nil + zero = %v, want nil", got)
	}
	if got := withTenantAdminRoleID([]int64{3}, 9); len(got) != 2 || got[1] != 9 {
		t.Fatalf("append = %v, want [3 9]", got)
	}
	in := []int64{9, 3}
	if got := withTenantAdminRoleID(in, 9); len(got) != 2 || &got[0] != &in[0] {
		t.Fatalf("already present should return same slice: %v", got)
	}
}

func expectPlatformSession(mock sqlmock.Sqlmock) {
	mock.ExpectExec(`SELECT set_config\('app\.tenant_id'`).
		WithArgs("0").
		WillReturnResult(sqlmock.NewResult(0, 0))
	mock.ExpectExec(`SELECT set_config\('app\.rls_bypass'`).
		WithArgs("true").
		WillReturnResult(sqlmock.NewResult(0, 0))
}

// TenantAdmin invites without roleIds must still store the built-in admin role
// so accept grants menus without a second edit.
func TestCreateInviteMergesTenantAdminRole(t *testing.T) {
	db, mock, err := sqlmock.New()
	if err != nil {
		t.Fatalf("sqlmock: %v", err)
	}
	defer db.Close()

	now := time.Now().Add(7 * 24 * time.Hour)
	mock.ExpectBegin()
	expectPlatformSession(mock)
	mock.ExpectQuery(`SELECT EXISTS`).
		WithArgs(uint64(3), "admin@example.com").
		WillReturnRows(sqlmock.NewRows([]string{"exists"}).AddRow(false))
	mock.ExpectExec(`UPDATE sys_tenant_invite SET status = 'revoked'`).
		WithArgs(uint64(3), "admin@example.com", uint64(1)).
		WillReturnResult(sqlmock.NewResult(0, 0))
	mock.ExpectQuery(`SELECT id FROM sys_role`).
		WithArgs(uint64(3), "tenant_admin").
		WillReturnRows(sqlmock.NewRows([]string{"id"}).AddRow(uint64(88)))
	mock.ExpectQuery(regexp.QuoteMeta(`SELECT status FROM sys_role
WHERE id = $1 AND tenant_id = $2 AND deleted_at IS NULL`)).
		WithArgs(uint64(88), uint64(3)).
		WillReturnRows(sqlmock.NewRows([]string{"status"}).AddRow(int16(1)))
	mock.ExpectQuery(`INSERT INTO sys_tenant_invite`).
		WithArgs(uint64(3), "admin@example.com", sql.NullInt64{},
			pq.Array([]int64{88}), sql.NullInt64{}, pq.Array([]int64{}), true,
			sqlmock.AnyArg(), uint64(1), sqlmock.AnyArg()).
		WillReturnRows(sqlmock.NewRows([]string{
			"id", "tenant_id", "email", "invited_user_id", "role_ids", "department_id", "position_ids",
			"is_tenant_admin", "status", "invited_by", "expires_at", "accepted_by",
			"accepted_at", "created_at",
		}).AddRow(int64(10), int64(3), "admin@example.com", int64(0), "{88}", nil, "{}",
			true, "pending", int64(1), now, nil, nil, now))
	mock.ExpectCommit()

	repo := NewTenantRepository(&DB{DB: db})
	invite, _, err := repo.CreateInvite(context.Background(), InviteInput{
		TenantID:    3,
		Email:       "admin@example.com",
		TenantAdmin: true,
		InvitedBy:   1,
	})
	if err != nil {
		t.Fatalf("CreateInvite: %v", err)
	}
	if !invite.IsTenantAdmin {
		t.Fatal("expected IsTenantAdmin")
	}
	if len(invite.RoleIDs) != 1 || invite.RoleIDs[0] != 88 {
		t.Fatalf("RoleIDs = %v, want [88]", invite.RoleIDs)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatalf("sql expectations: %v", err)
	}
}

func TestCreateInviteRefusesDisabledDepartment(t *testing.T) {
	db, mock, err := sqlmock.New()
	if err != nil {
		t.Fatalf("sqlmock: %v", err)
	}
	defer db.Close()

	deptID := uint64(9)
	mock.ExpectBegin()
	expectPlatformSession(mock)
	mock.ExpectQuery(`SELECT EXISTS`).
		WithArgs(uint64(3), "new@example.com").
		WillReturnRows(sqlmock.NewRows([]string{"exists"}).AddRow(false))
	mock.ExpectExec(`UPDATE sys_tenant_invite SET status = 'revoked'`).
		WithArgs(uint64(3), "new@example.com", uint64(1)).
		WillReturnResult(sqlmock.NewResult(0, 0))
	mock.ExpectQuery(regexp.QuoteMeta(`SELECT status FROM sys_department
WHERE id = $1 AND tenant_id = $2 AND deleted_at IS NULL`)).
		WithArgs(deptID, uint64(3)).
		WillReturnRows(sqlmock.NewRows([]string{"status"}).AddRow(int16(0)))
	mock.ExpectRollback()

	repo := NewTenantRepository(&DB{DB: db})
	_, _, err = repo.CreateInvite(context.Background(), InviteInput{
		TenantID:     3,
		Email:        "new@example.com",
		RoleIDs:      []int64{5},
		DepartmentID: &deptID,
		InvitedBy:    1,
	})
	if !errors.Is(err, ErrDepartmentDisabled) {
		t.Fatalf("err = %v, want ErrDepartmentDisabled", err)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatalf("sql expectations: %v", err)
	}
}

func TestCreateInviteRefusesDisabledRole(t *testing.T) {
	db, mock, err := sqlmock.New()
	if err != nil {
		t.Fatalf("sqlmock: %v", err)
	}
	defer db.Close()

	mock.ExpectBegin()
	expectPlatformSession(mock)
	mock.ExpectQuery(`SELECT EXISTS`).
		WithArgs(uint64(3), "new@example.com").
		WillReturnRows(sqlmock.NewRows([]string{"exists"}).AddRow(false))
	mock.ExpectExec(`UPDATE sys_tenant_invite SET status = 'revoked'`).
		WithArgs(uint64(3), "new@example.com", uint64(1)).
		WillReturnResult(sqlmock.NewResult(0, 0))
	mock.ExpectQuery(regexp.QuoteMeta(`SELECT status FROM sys_role
WHERE id = $1 AND tenant_id = $2 AND deleted_at IS NULL`)).
		WithArgs(uint64(5), uint64(3)).
		WillReturnRows(sqlmock.NewRows([]string{"status"}).AddRow(int16(0)))
	mock.ExpectRollback()

	repo := NewTenantRepository(&DB{DB: db})
	_, _, err = repo.CreateInvite(context.Background(), InviteInput{
		TenantID:  3,
		Email:     "new@example.com",
		RoleIDs:   []int64{5},
		InvitedBy: 1,
	})
	if !errors.Is(err, ErrRoleDisabled) {
		t.Fatalf("err = %v, want ErrRoleDisabled", err)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatalf("sql expectations: %v", err)
	}
}

func TestCreateInviteRefusesDisabledPosition(t *testing.T) {
	db, mock, err := sqlmock.New()
	if err != nil {
		t.Fatalf("sqlmock: %v", err)
	}
	defer db.Close()

	mock.ExpectBegin()
	expectPlatformSession(mock)
	mock.ExpectQuery(`SELECT EXISTS`).
		WithArgs(uint64(3), "new@example.com").
		WillReturnRows(sqlmock.NewRows([]string{"exists"}).AddRow(false))
	mock.ExpectExec(`UPDATE sys_tenant_invite SET status = 'revoked'`).
		WithArgs(uint64(3), "new@example.com", uint64(1)).
		WillReturnResult(sqlmock.NewResult(0, 0))
	mock.ExpectQuery(regexp.QuoteMeta(`SELECT status FROM sys_role
WHERE id = $1 AND tenant_id = $2 AND deleted_at IS NULL`)).
		WithArgs(uint64(5), uint64(3)).
		WillReturnRows(sqlmock.NewRows([]string{"status"}).AddRow(int16(1)))
	mock.ExpectQuery(regexp.QuoteMeta(`SELECT status FROM sys_position
WHERE id = $1 AND tenant_id = $2 AND deleted_at IS NULL`)).
		WithArgs(uint64(8), uint64(3)).
		WillReturnRows(sqlmock.NewRows([]string{"status"}).AddRow(int16(0)))
	mock.ExpectRollback()

	repo := NewTenantRepository(&DB{DB: db})
	_, _, err = repo.CreateInvite(context.Background(), InviteInput{
		TenantID:    3,
		Email:       "new@example.com",
		RoleIDs:     []int64{5},
		PositionIDs: []int64{8},
		InvitedBy:   1,
	})
	if !errors.Is(err, ErrPositionDisabled) {
		t.Fatalf("err = %v, want ErrPositionDisabled", err)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatalf("sql expectations: %v", err)
	}
}

// Generic invites still allow an empty email; any signed-in account may accept
// them. Tenant creation no longer uses this path: its admin email is required.
func TestCreateInviteAllowsEmptyEmail(t *testing.T) {
	db, mock, err := sqlmock.New()
	if err != nil {
		t.Fatalf("sqlmock: %v", err)
	}
	defer db.Close()

	now := time.Now().Add(7 * 24 * time.Hour)
	mock.ExpectBegin()
	expectPlatformSession(mock)
	mock.ExpectQuery(`SELECT EXISTS`).
		WithArgs(uint64(3), "").
		WillReturnRows(sqlmock.NewRows([]string{"exists"}).AddRow(false))
	mock.ExpectExec(`UPDATE sys_tenant_invite SET status = 'revoked'`).
		WithArgs(uint64(3), "", uint64(1)).
		WillReturnResult(sqlmock.NewResult(0, 0))
	mock.ExpectQuery(`INSERT INTO sys_tenant_invite`).
		WithArgs(uint64(3), "", sql.NullInt64{}, pq.Array([]int64{}), sql.NullInt64{}, pq.Array([]int64{}), false,
			sqlmock.AnyArg(), uint64(1), sqlmock.AnyArg()).
		WillReturnRows(sqlmock.NewRows([]string{
			"id", "tenant_id", "email", "invited_user_id", "role_ids", "department_id", "position_ids",
			"is_tenant_admin", "status", "invited_by", "expires_at", "accepted_by",
			"accepted_at", "created_at",
		}).AddRow(int64(10), int64(3), "", int64(0), "{}", nil, "{}",
			false, "pending", int64(1), now, nil, nil, now))
	mock.ExpectCommit()

	repo := NewTenantRepository(&DB{DB: db})
	invite, token, err := repo.CreateInvite(context.Background(), InviteInput{
		TenantID: 3, InvitedBy: 1,
	})
	if err != nil {
		t.Fatalf("CreateInvite: %v", err)
	}
	if token == "" || invite.Email != "" {
		t.Fatalf("token=%q email=%q, want token and empty email", token, invite.Email)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatalf("sql expectations: %v", err)
	}
}

// Accepting a TenantAdmin invite with empty RoleIDs still binds tenant_admin.
func TestAcceptInviteEnsuresTenantAdminRole(t *testing.T) {
	db, mock, err := sqlmock.New()
	if err != nil {
		t.Fatalf("sqlmock: %v", err)
	}
	defer db.Close()

	now := time.Now().Add(time.Hour)
	mock.ExpectBegin()
	expectPlatformSession(mock)
	mock.ExpectQuery(`SELECT i.id, i.tenant_id, t.name`).
		WithArgs(HashInviteToken("tok")).
		WillReturnRows(sqlmock.NewRows([]string{
			"id", "tenant_id", "name", "email", "invited_user_id", "role_ids",
			"department_id", "position_ids", "is_tenant_admin", "status", "invited_by", "expires_at",
			"accepted_by", "accepted_at", "created_at",
		}).AddRow(int64(10), int64(3), "Acme", "admin@example.com", int64(0), "{}",
			nil, "{}", true, "pending", int64(1), now, nil, nil, now))
	mock.ExpectQuery(`SELECT EXISTS`).
		WithArgs(uint64(3), uint64(42)).
		WillReturnRows(sqlmock.NewRows([]string{"exists"}).AddRow(false))
	mock.ExpectQuery(`SELECT used_value, limit_value FROM sys_tenant_quota`).
		WithArgs(uint64(3)).
		WillReturnError(sql.ErrNoRows)
	mock.ExpectExec(`INSERT INTO sys_tenant_member`).
		WithArgs(uint64(3), uint64(42), sql.NullInt64{}, true, uint64(42)).
		WillReturnResult(sqlmock.NewResult(0, 1))
	mock.ExpectQuery(`SELECT id FROM sys_role`).
		WithArgs(uint64(3), "tenant_admin").
		WillReturnRows(sqlmock.NewRows([]string{"id"}).AddRow(uint64(88)))
	mock.ExpectExec(`INSERT INTO sys_user_role`).
		WithArgs(uint64(3), uint64(42), uint64(88), uint64(0)).
		WillReturnResult(sqlmock.NewResult(0, 1))
	mock.ExpectExec(`UPDATE sys_tenant_invite`).
		WithArgs(uint64(10), uint64(42)).
		WillReturnResult(sqlmock.NewResult(0, 1))
	mock.ExpectCommit()

	repo := NewTenantRepository(&DB{DB: db})
	invite, err := repo.AcceptInvite(context.Background(), "tok", 42, "admin@example.com")
	if err != nil {
		t.Fatalf("AcceptInvite: %v", err)
	}
	if invite.Status != InviteAccepted {
		t.Fatalf("status = %q, want accepted", invite.Status)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatalf("sql expectations: %v", err)
	}
}

func TestUpdateMemberPromoteEnsuresTenantAdminRole(t *testing.T) {
	db, mock, err := sqlmock.New()
	if err != nil {
		t.Fatalf("sqlmock: %v", err)
	}
	defer db.Close()

	admin := true
	mock.ExpectBegin()
	expectTenantSession(mock)
	mock.ExpectExec(`SELECT pg_advisory_xact_lock`).
		WithArgs(int64(3)).
		WillReturnResult(sqlmock.NewResult(0, 0))
	mock.ExpectQuery(`SELECT user_id FROM sys_tenant_member`).
		WithArgs(uint64(3), uint64(42)).
		WillReturnRows(sqlmock.NewRows([]string{"user_id"}).AddRow(uint64(42)))
	mock.ExpectQuery(`SELECT is_tenant_admin, department_id FROM sys_tenant_member`).
		WithArgs(uint64(3), uint64(42)).
		WillReturnRows(sqlmock.NewRows([]string{"is_tenant_admin", "department_id"}).AddRow(false, nil))
	mock.ExpectExec(`UPDATE sys_tenant_member SET is_tenant_admin`).
		WithArgs(uint64(3), uint64(42), true, uint64(0)).
		WillReturnResult(sqlmock.NewResult(0, 1))
	mock.ExpectQuery(`SELECT is_tenant_admin FROM sys_tenant_member`).
		WithArgs(uint64(3), uint64(42)).
		WillReturnRows(sqlmock.NewRows([]string{"is_tenant_admin"}).AddRow(true))
	mock.ExpectQuery(`SELECT id FROM sys_role`).
		WithArgs(uint64(3), "tenant_admin").
		WillReturnRows(sqlmock.NewRows([]string{"id"}).AddRow(uint64(88)))
	mock.ExpectExec(`INSERT INTO sys_user_role`).
		WithArgs(uint64(3), uint64(42), uint64(88), uint64(0)).
		WillReturnResult(sqlmock.NewResult(0, 1))
	mock.ExpectCommit()

	repo := NewTenantRepository(&DB{DB: db})
	if err := repo.UpdateMember(context.Background(), 3, 42, MemberUpdate{IsTenantAdmin: &admin}); err != nil {
		t.Fatalf("UpdateMember promote: %v", err)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatalf("sql expectations: %v", err)
	}
}

func TestUpdateMemberDemoteRevokesTenantAdminRole(t *testing.T) {
	db, mock, err := sqlmock.New()
	if err != nil {
		t.Fatalf("sqlmock: %v", err)
	}
	defer db.Close()

	admin := false
	mock.ExpectBegin()
	expectTenantSession(mock)
	mock.ExpectExec(`SELECT pg_advisory_xact_lock`).
		WithArgs(int64(3)).
		WillReturnResult(sqlmock.NewResult(0, 0))
	mock.ExpectQuery(`SELECT user_id FROM sys_tenant_member`).
		WithArgs(uint64(3), uint64(42)).
		WillReturnRows(sqlmock.NewRows([]string{"user_id"}).AddRow(uint64(42)))
	mock.ExpectQuery(`SELECT is_tenant_admin, department_id FROM sys_tenant_member`).
		WithArgs(uint64(3), uint64(42)).
		WillReturnRows(sqlmock.NewRows([]string{"is_tenant_admin", "department_id"}).AddRow(true, nil))
	mock.ExpectQuery(`SELECT COUNT\(\*\) FROM sys_tenant_member m`).
		WithArgs(uint64(3), uint64(42)).
		WillReturnRows(sqlmock.NewRows([]string{"count"}).AddRow(1))
	mock.ExpectExec(`UPDATE sys_tenant_member SET is_tenant_admin`).
		WithArgs(uint64(3), uint64(42), false, uint64(0)).
		WillReturnResult(sqlmock.NewResult(0, 1))
	mock.ExpectQuery(`SELECT is_tenant_admin FROM sys_tenant_member`).
		WithArgs(uint64(3), uint64(42)).
		WillReturnRows(sqlmock.NewRows([]string{"is_tenant_admin"}).AddRow(false))
	mock.ExpectQuery(`SELECT id FROM sys_role`).
		WithArgs(uint64(3), "tenant_admin").
		WillReturnRows(sqlmock.NewRows([]string{"id"}).AddRow(uint64(88)))
	mock.ExpectExec(`DELETE FROM sys_user_role`).
		WithArgs(uint64(3), uint64(42), uint64(88)).
		WillReturnResult(sqlmock.NewResult(0, 1))
	mock.ExpectCommit()

	repo := NewTenantRepository(&DB{DB: db})
	if err := repo.UpdateMember(context.Background(), 3, 42, MemberUpdate{IsTenantAdmin: &admin}); err != nil {
		t.Fatalf("UpdateMember demote: %v", err)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatalf("sql expectations: %v", err)
	}
}

// Stripping tenant_admin from roleIds while the admin flag stays on must not
// leave the member without menus (lockout): the role is merged back before
// DELETE+INSERT, then ensure stays idempotent.
func TestUpdateMemberKeepsTenantAdminRoleWhenFlagOn(t *testing.T) {
	db, mock, err := sqlmock.New()
	if err != nil {
		t.Fatalf("sqlmock: %v", err)
	}
	defer db.Close()

	mock.ExpectBegin()
	expectTenantSession(mock)
	mock.ExpectExec(`SELECT pg_advisory_xact_lock`).
		WithArgs(int64(3)).
		WillReturnResult(sqlmock.NewResult(0, 0))
	mock.ExpectQuery(`SELECT user_id FROM sys_tenant_member`).
		WithArgs(uint64(3), uint64(42)).
		WillReturnRows(sqlmock.NewRows([]string{"user_id"}).AddRow(uint64(42)))
	mock.ExpectQuery(`SELECT is_tenant_admin, department_id FROM sys_tenant_member`).
		WithArgs(uint64(3), uint64(42)).
		WillReturnRows(sqlmock.NewRows([]string{"is_tenant_admin", "department_id"}).AddRow(true, nil))
	mock.ExpectQuery(`SELECT is_tenant_admin FROM sys_tenant_member`).
		WithArgs(uint64(3), uint64(42)).
		WillReturnRows(sqlmock.NewRows([]string{"is_tenant_admin"}).AddRow(true))
	mock.ExpectQuery(`SELECT id FROM sys_role`).
		WithArgs(uint64(3), "tenant_admin").
		WillReturnRows(sqlmock.NewRows([]string{"id"}).AddRow(uint64(88)))
	mock.ExpectQuery(`SELECT role_id FROM sys_user_role`).
		WithArgs(uint64(3), uint64(42)).
		WillReturnRows(sqlmock.NewRows([]string{"role_id"}))
	mock.ExpectQuery(`SELECT status FROM sys_role`).
		WillReturnRows(sqlmock.NewRows([]string{"status"}).AddRow(int16(1)))
	mock.ExpectQuery(`SELECT status FROM sys_role`).
		WillReturnRows(sqlmock.NewRows([]string{"status"}).AddRow(int16(1)))
	mock.ExpectExec(regexp.QuoteMeta(`DELETE FROM sys_user_role WHERE tenant_id = $1 AND user_id = $2`)).
		WithArgs(uint64(3), uint64(42)).
		WillReturnResult(sqlmock.NewResult(0, 1))
	mock.ExpectExec(`INSERT INTO sys_user_role \(tenant_id, user_id, role_id, created_by\)
SELECT`).
		WithArgs(uint64(3), uint64(42), int64(55), uint64(0)).
		WillReturnResult(sqlmock.NewResult(0, 1))
	mock.ExpectExec(`INSERT INTO sys_user_role \(tenant_id, user_id, role_id, created_by\)
SELECT`).
		WithArgs(uint64(3), uint64(42), int64(88), uint64(0)).
		WillReturnResult(sqlmock.NewResult(0, 1))
	mock.ExpectQuery(`SELECT is_tenant_admin FROM sys_tenant_member`).
		WithArgs(uint64(3), uint64(42)).
		WillReturnRows(sqlmock.NewRows([]string{"is_tenant_admin"}).AddRow(true))
	mock.ExpectQuery(`SELECT id FROM sys_role`).
		WithArgs(uint64(3), "tenant_admin").
		WillReturnRows(sqlmock.NewRows([]string{"id"}).AddRow(uint64(88)))
	mock.ExpectExec(`INSERT INTO sys_user_role \(tenant_id, user_id, role_id, created_by\)
VALUES`).
		WithArgs(uint64(3), uint64(42), uint64(88), uint64(0)).
		WillReturnResult(sqlmock.NewResult(0, 1))
	mock.ExpectCommit()

	repo := NewTenantRepository(&DB{DB: db})
	if err := repo.UpdateMember(context.Background(), 3, 42, MemberUpdate{RoleIDs: []int64{55}}); err != nil {
		t.Fatalf("UpdateMember strip: %v", err)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatalf("sql expectations: %v", err)
	}
}

// A tenant that predates the built-in role (the bootstrap tenant 1) has no
// tenant_admin row. Saving such a member used to fail with ErrNotFound, which
// the HTTP layer reported as "member not found". The role is now created on
// demand, with its plan-bounded menu grants, so the save goes through.
func TestUpdateMemberHealsMissingTenantAdminRole(t *testing.T) {
	db, mock, err := sqlmock.New()
	if err != nil {
		t.Fatalf("sqlmock: %v", err)
	}
	defer db.Close()

	admin := true
	mock.ExpectBegin()
	expectTenantSession(mock)
	mock.ExpectExec(`SELECT pg_advisory_xact_lock`).
		WithArgs(int64(3)).
		WillReturnResult(sqlmock.NewResult(0, 0))
	mock.ExpectQuery(`SELECT user_id FROM sys_tenant_member`).
		WithArgs(uint64(3), uint64(42)).
		WillReturnRows(sqlmock.NewRows([]string{"user_id"}).AddRow(uint64(42)))
	mock.ExpectQuery(`SELECT is_tenant_admin, department_id FROM sys_tenant_member`).
		WithArgs(uint64(3), uint64(42)).
		WillReturnRows(sqlmock.NewRows([]string{"is_tenant_admin", "department_id"}).AddRow(false, nil))
	mock.ExpectExec(`UPDATE sys_tenant_member SET is_tenant_admin`).
		WithArgs(uint64(3), uint64(42), true, uint64(0)).
		WillReturnResult(sqlmock.NewResult(0, 1))
	mock.ExpectQuery(`SELECT is_tenant_admin FROM sys_tenant_member`).
		WithArgs(uint64(3), uint64(42)).
		WillReturnRows(sqlmock.NewRows([]string{"is_tenant_admin"}).AddRow(true))
	// The built-in role is missing: the lookup misses and the repair inserts it.
	mock.ExpectQuery(`SELECT id FROM sys_role`).
		WithArgs(uint64(3), "tenant_admin").
		WillReturnRows(sqlmock.NewRows([]string{"id"}))
	mock.ExpectQuery(`INSERT INTO sys_role \(tenant_id, code, name`).
		WithArgs(uint64(3), "tenant_admin").
		WillReturnRows(sqlmock.NewRows([]string{"id"}).AddRow(uint64(88)))
	mock.ExpectQuery(`SELECT COALESCE`).
		WithArgs(uint64(3)).
		WillReturnRows(sqlmock.NewRows([]string{"plan_id"}).AddRow(uint64(2)))
	mock.ExpectQuery(`WITH RECURSIVE`).
		WithArgs(uint64(2), sqlmock.AnyArg()).
		WillReturnRows(sqlmock.NewRows([]string{"id"}).AddRow(uint64(10)).AddRow(uint64(11)))
	mock.ExpectExec(`DELETE FROM sys_role_menu`).
		WithArgs(uint64(88), sqlmock.AnyArg()).
		WillReturnResult(sqlmock.NewResult(0, 0))
	mock.ExpectExec(`INSERT INTO sys_role_menu`).
		WithArgs(uint64(3), uint64(88), sqlmock.AnyArg()).
		WillReturnResult(sqlmock.NewResult(0, 2))
	mock.ExpectExec(`INSERT INTO sys_user_role \(tenant_id, user_id, role_id, created_by\)
VALUES`).
		WithArgs(uint64(3), uint64(42), uint64(88), uint64(0)).
		WillReturnResult(sqlmock.NewResult(0, 1))
	mock.ExpectCommit()

	repo := NewTenantRepository(&DB{DB: db})
	if err := repo.UpdateMember(context.Background(), 3, 42, MemberUpdate{IsTenantAdmin: &admin}); err != nil {
		t.Fatalf("UpdateMember with missing tenant_admin role: %v", err)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatalf("sql expectations: %v", err)
	}
}

// A membership that really is gone must stay distinguishable from the repair
// above: the handler maps only this sentinel to "member not found".
func TestUpdateMemberMissingMembershipIsMemberNotFound(t *testing.T) {
	db, mock, err := sqlmock.New()
	if err != nil {
		t.Fatalf("sqlmock: %v", err)
	}
	defer db.Close()

	mock.ExpectBegin()
	expectTenantSession(mock)
	mock.ExpectExec(`SELECT pg_advisory_xact_lock`).
		WithArgs(int64(3)).
		WillReturnResult(sqlmock.NewResult(0, 0))
	mock.ExpectQuery(`SELECT user_id FROM sys_tenant_member`).
		WithArgs(uint64(3), uint64(42)).
		WillReturnRows(sqlmock.NewRows([]string{"user_id"}))
	mock.ExpectRollback()

	repo := NewTenantRepository(&DB{DB: db})
	err = repo.UpdateMember(context.Background(), 3, 42, MemberUpdate{})
	if !errors.Is(err, ErrMemberNotFound) {
		t.Fatalf("err = %v, want ErrMemberNotFound", err)
	}
	if errors.Is(err, ErrNotFound) {
		t.Fatalf("ErrMemberNotFound must not satisfy errors.Is(ErrNotFound): %v", err)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatalf("sql expectations: %v", err)
	}
}
