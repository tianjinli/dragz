package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"

	"dragz-admin/backend/internal/pkg/ctxkey"
	sqlcstore "dragz-admin/backend/internal/store/sqlc"
)

// Department is one sys_department row. Ancestors is the materialised path of parent IDs, which is what makes subtree queries a prefix match.
type Department struct {
	ID           uint64    `json:"id"`
	ParentID     uint64    `json:"parentId"`
	Ancestors    string    `json:"ancestors"`
	AncestorPath string    `json:"ancestorPath"`
	Code         string    `json:"code"`
	Name         string    `json:"name"`
	Remark       string    `json:"remark"`
	LeaderUserID *uint64   `json:"leaderUserId"`
	LeaderName   string    `json:"leaderName"`
	Sort         int       `json:"sort"`
	Status       int8      `json:"status"`
	CreatedAt    time.Time `json:"createdAt"`
}

// SaveDepartmentInput is the payload shared by create and update.
type SaveDepartmentInput struct {
	ParentID     uint64
	Code         string
	Name         string
	Remark       string
	LeaderUserID *uint64
	Sort         int
	Status       int8
}

// Position is one sys_position row together with its user count.
type Position struct {
	ID        uint64    `json:"id"`
	Code      string    `json:"code"`
	Name      string    `json:"name"`
	Sort      int       `json:"sort"`
	Status    int8      `json:"status"`
	Remark    string    `json:"remark"`
	UserCount int64     `json:"userCount"`
	CreatedAt time.Time `json:"createdAt"`
}

// SavePositionInput is the payload shared by create and update.
type SavePositionInput struct {
	Code   string
	Name   string
	Sort   int
	Status int8
	Remark string
}

// ListDepartments returns the whole department tree flat, with a human-readable ancestor path for the tree column.
//
// scope narrows the tree to what the caller administers. Ancestors of a covered
// department are kept even when they fall outside the scope: they are page
// structure, not data, and without them the covered child would surface as an
// orphan root. Keywords and status are filtered in SQL so the count stays
// consistent with the page.
func (r *AuthRepository) ListDepartments(ctx context.Context, keyword string, status *int8, scope *DataScope) ([]Department, error) {
	rows, err := r.queries.ListDepartmentsFiltered(ctx, sqlcstore.ListDepartmentsFilteredParams{
		KeywordPattern: optionalPattern(keyword), Status: optionalInt16(status),
	})
	if err != nil {
		return nil, err
	}
	items := make([]Department, 0, len(rows))
	for _, row := range rows {
		items = append(items, Department{
			ID: uint64(row.ID), ParentID: row.ParentID, Ancestors: row.Ancestors, Code: row.Code, Name: row.Name,
			Remark:       row.Remark,
			LeaderUserID: nullInt64Ptr(row.LeaderUserID), LeaderName: row.LeaderName,
			Sort: int(row.Sort), Status: int8(row.Status), CreatedAt: row.CreatedAt,
		})
	}
	if scope != nil && !scope.All {
		items = restrictDepartmentTree(items, *scope)
	}
	nameByID, err := r.departmentNameIndex(ctx)
	if err != nil {
		return nil, err
	}
	for i := range items {
		items[i].AncestorPath = formatDepartmentAncestorPath(items[i].Ancestors, nameByID)
	}
	return items, nil
}

// restrictDepartmentTree keeps the departments whose id the scope names, plus
// the ancestors that make them reachable. It never widens the result beyond the
// rows that already passed the keyword/status filter.
func restrictDepartmentTree(items []Department, scope DataScope) []Department {
	all := make(map[uint64]Department, len(items))
	for _, item := range items {
		all[item.ID] = item
	}
	keep := make(map[uint64]struct{}, len(scope.DepartmentIDs))
	for _, id := range scope.DepartmentIDs {
		item, ok := all[id]
		if !ok {
			continue
		}
		keep[id] = struct{}{}
		for _, part := range strings.Split(item.Ancestors, ",") {
			ancestor, parseErr := strconv.ParseUint(strings.TrimSpace(part), 10, 64)
			if parseErr != nil || ancestor == 0 {
				continue
			}
			if _, ok := all[ancestor]; ok {
				keep[ancestor] = struct{}{}
			}
		}
	}
	filtered := make([]Department, 0, len(keep))
	for _, item := range items {
		if _, ok := keep[item.ID]; ok {
			filtered = append(filtered, item)
		}
	}
	return filtered
}

// CreateDepartment derives the ancestors path from the parent and inserts the row.
func (r *AuthRepository) CreateDepartment(ctx context.Context, input SaveDepartmentInput) (uint64, error) {
	ancestors, err := r.departmentAncestors(ctx, input.ParentID)
	if err != nil {
		return 0, err
	}
	if err := r.validateDepartmentLeader(ctx, r.queries, input.LeaderUserID, false); err != nil {
		return 0, err
	}
	id, err := r.queries.CreateDepartment(ctx, sqlcstore.CreateDepartmentParams{
		ParentID: input.ParentID, Ancestors: ancestors, Code: input.Code, Name: input.Name,
		Remark:       input.Remark,
		LeaderUserID: ptrUint64Null(input.LeaderUserID), Sort: int32(input.Sort), Status: int16(input.Status),
		CreatedBy: actorID(ctx),
	})
	return uint64(id), wrapDuplicate(err)
}

// UpdateDepartment rewrites a department and, when it moved, rewrites the ancestors of its whole subtree in the same transaction. Disabling a department also disables its descendants, so no active child can hang under an inactive parent.
func (r *AuthRepository) UpdateDepartment(ctx context.Context, departmentID uint64, input SaveDepartmentInput) error {
	info, err := r.queries.GetDepartmentParentInfo(ctx, int64(departmentID))
	if err != nil {
		return err
	}
	oldParentID := info.ParentID
	oldAncestors := info.Ancestors
	if departmentID == 1 && input.ParentID != 0 {
		return ErrDepartmentProtected
	}
	if departmentID == input.ParentID {
		return ErrDepartmentCycle
	}
	// A parent disabled after this department was created is grandfathered:
	// the picker still shows it greyed out on edit, so submitting the unchanged
	// id must not fail the status check. Only a move to a different parent has
	// to land under an enabled chain.
	newAncestors, err := r.departmentAncestorsForUpdate(
		ctx, oldParentID, oldAncestors, input.ParentID,
	)
	if err != nil {
		return err
	}
	var oldLeader sql.NullInt64
	if err := r.db.QueryRowContext(ctx, `
SELECT leader_user_id FROM sys_department
WHERE id = $1 AND deleted_at IS NULL`, int64(departmentID)).Scan(&oldLeader); err != nil {
		return err
	}
	preserveLeader := oldLeader.Valid && input.LeaderUserID != nil &&
		uint64(oldLeader.Int64) == *input.LeaderUserID
	if containsAncestor(newAncestors, departmentID) {
		return ErrDepartmentCycle
	}

	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	q := r.qtx(tx)
	if err := r.validateDepartmentLeader(ctx, q, input.LeaderUserID, preserveLeader); err != nil {
		return err
	}
	affected, err := q.UpdateDepartment(ctx, sqlcstore.UpdateDepartmentParams{
		ParentID: input.ParentID, Ancestors: newAncestors, Code: input.Code, Name: input.Name,
		Remark:       input.Remark,
		LeaderUserID: ptrUint64Null(input.LeaderUserID), Sort: int32(input.Sort), Status: int16(input.Status),
		UpdatedBy: actorID(ctx),
		ID:        int64(departmentID),
	})
	if err != nil {
		return wrapDuplicate(err)
	}
	if affected != 1 {
		return ErrNotFound
	}
	if oldParentID != input.ParentID {
		oldPrefix := fmt.Sprintf("%s,%d", oldAncestors, departmentID)
		newPrefix := fmt.Sprintf("%s,%d", newAncestors, departmentID)
		if err := q.RewriteDepartmentAncestorsPrefix(ctx, sqlcstore.RewriteDepartmentAncestorsPrefixParams{
			Column1: newPrefix, Column2: oldPrefix, Ancestors: oldPrefix, Column4: oldPrefix,
			UpdatedBy: actorID(ctx),
		}); err != nil {
			return err
		}
	}
	if input.Status != 1 {
		prefix := fmt.Sprintf("%s,%d", newAncestors, departmentID)
		if err := q.DisableDepartmentDescendants(ctx, sqlcstore.DisableDepartmentDescendantsParams{
			Ancestors: prefix, Column2: prefix, UpdatedBy: actorID(ctx),
		}); err != nil {
			return err
		}
	}
	return tx.Commit()
}

// UpdateDepartmentStatus enables or disables a department. Disabling cascades to the subtree.
// Enabling is refused while any ancestor is still disabled: disable cascades
// down, so the inverse must hold too — otherwise an enabled department ends up
// hanging under a disabled parent and every tree consumer (data scope, pickers)
// sees a broken chain.
func (r *AuthRepository) UpdateDepartmentStatus(ctx context.Context, departmentID uint64, status int8) error {
	info, err := r.queries.GetDepartmentParentInfo(ctx, int64(departmentID))
	if err != nil {
		return err
	}
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	q := r.qtx(tx)
	if status == 1 && info.ParentID != 0 {
		if err := assertDepartmentChainEnabled(ctx, tx, info.ParentID); err != nil {
			return err
		}
	}
	affected, err := q.UpdateDepartmentStatus(ctx, sqlcstore.UpdateDepartmentStatusParams{
		Status: int16(status), ID: int64(departmentID), UpdatedBy: actorID(ctx),
	})
	if err != nil {
		return err
	}
	if affected != 1 {
		return ErrNotFound
	}
	if status != 1 {
		prefix := fmt.Sprintf("%s,%d", info.Ancestors, departmentID)
		if err := q.DisableDepartmentDescendants(ctx, sqlcstore.DisableDepartmentDescendantsParams{
			Ancestors: prefix, Column2: prefix, UpdatedBy: actorID(ctx),
		}); err != nil {
			return err
		}
	}
	return tx.Commit()
}

// DeleteDepartment soft deletes a leaf department that has neither children nor users.
func (r *AuthRepository) DeleteDepartment(ctx context.Context, departmentID uint64) error {
	if departmentID == 1 {
		return ErrDepartmentProtected
	}
	counts, err := r.queries.CountDepartmentChildrenAndUsers(ctx, sqlcstore.CountDepartmentChildrenAndUsersParams{
		ParentID: departmentID, DepartmentID: sql.NullInt64{Int64: int64(departmentID), Valid: true},
	})
	if err != nil {
		return err
	}
	if counts.ChildCount > 0 || counts.UserCount > 0 {
		return ErrDepartmentInUse
	}
	affected, err := r.queries.SoftDeleteDepartment(ctx, sqlcstore.SoftDeleteDepartmentParams{
		ID: int64(departmentID), UpdatedBy: actorID(ctx),
	})
	if err != nil {
		return err
	}
	if affected != 1 {
		return ErrNotFound
	}
	return nil
}

// validateDepartmentLeader refuses a leader who is not a member of the current
// tenant, and refuses a disabled account when the association is NEW. The UI
// queries only active users and keeps an already-assigned disabled leader greyed
// out, so an unrelated edit must not have to re-pick one.
//
// sys_department.leader_user_id has no foreign key and sys_user is a global
// table, so without the membership check a tenant could attach another tenant's
// account to its own department and read that account's nickname back through
// the department list (the list LEFT JOINs sys_user on the raw id).
func (r *AuthRepository) validateDepartmentLeader(ctx context.Context, q *sqlcstore.Queries, leaderUserID *uint64, preserveStatus bool) error {
	if leaderUserID == nil || *leaderUserID == 0 {
		return nil
	}
	tenantID, _ := ctxkey.TenantIDFrom(ctx)
	if tenantID == 0 {
		return nil
	}
	isMember, err := q.TenantMemberExists(ctx, sqlcstore.TenantMemberExistsParams{
		UserID: *leaderUserID, TenantID: tenantID,
	})
	if err != nil {
		return err
	}
	if !isMember {
		return ErrDepartmentLeaderInvalid
	}
	if preserveStatus {
		return nil
	}
	var status int16
	err = r.db.QueryRowContext(ctx, `
SELECT status FROM sys_user
WHERE id = $1 AND deleted_at IS NULL`, *leaderUserID).Scan(&status)
	if errors.Is(err, sql.ErrNoRows) {
		return ErrDepartmentLeaderInvalid
	}
	if err != nil {
		return err
	}
	if status != 1 {
		return ErrDepartmentLeaderInvalid
	}
	return nil
}

// assertDepartmentChainEnabled verifies that parentID and every ancestor above
// it are enabled. The ancestors column is the materialised path, so one query
// covers the whole chain; a "0" root entry matches no row and is harmless.
func assertDepartmentChainEnabled(ctx context.Context, tx *Tx, parentID uint64) error {
	parent, err := sqlcstore.New(tx).GetDepartmentAncestorsStatus(ctx, int64(parentID))
	if err != nil {
		return err
	}
	chain := strings.Split(parent.Ancestors, ",")
	chain = append(chain, strconv.FormatUint(parentID, 10))
	var disabled int64
	if err := tx.QueryRowContext(ctx, `
SELECT COUNT(*) FROM sys_department
WHERE deleted_at IS NULL AND status <> 1
  AND id = ANY(string_to_array($1, ',')::bigint[])`, strings.Join(chain, ",")).Scan(&disabled); err != nil {
		return err
	}
	if disabled > 0 || parent.Status != 1 {
		return ErrDepartmentParentDisabled
	}
	return nil
}

func (r *AuthRepository) departmentAncestors(ctx context.Context, parentID uint64) (string, error) {
	if parentID == 0 {
		return "0", nil
	}
	row, err := r.queries.GetDepartmentAncestorsStatus(ctx, int64(parentID))
	if err != nil {
		return "", err
	}
	if row.Status != 1 {
		return "", ErrDepartmentParentDisabled
	}
	return fmt.Sprintf("%s,%d", row.Ancestors, parentID), nil
}

// departmentAncestorsForUpdate preserves the materialised path when the parent
// did not change. The parent may have been disabled since; a move to a NEW
// parent still has to land under an enabled chain.
func (r *AuthRepository) departmentAncestorsForUpdate(
	ctx context.Context,
	oldParentID uint64,
	oldAncestors string,
	newParentID uint64,
) (string, error) {
	if newParentID == oldParentID {
		return oldAncestors, nil
	}
	return r.departmentAncestors(ctx, newParentID)
}

func containsAncestor(ancestors string, departmentID uint64) bool {
	target := fmt.Sprintf("%d", departmentID)
	for _, value := range strings.Split(ancestors, ",") {
		if value == target {
			return true
		}
	}
	return false
}

func (r *AuthRepository) departmentNameIndex(ctx context.Context) (map[uint64]string, error) {
	rows, err := r.queries.ListDepartmentNames(ctx)
	if err != nil {
		return nil, err
	}
	names := make(map[uint64]string, len(rows))
	for _, row := range rows {
		names[uint64(row.ID)] = row.Name
	}
	return names, nil
}

func formatDepartmentAncestorPath(ancestors string, nameByID map[uint64]string) string {
	segments := strings.Split(ancestors, ",")
	names := make([]string, 0, len(segments))
	for _, segment := range segments {
		if segment == "" || segment == "0" {
			continue
		}
		id, err := strconv.ParseUint(segment, 10, 64)
		if err != nil {
			continue
		}
		if name, ok := nameByID[id]; ok {
			names = append(names, name)
		}
	}
	return strings.Join(names, " / ")
}

// ListPositions returns one page of positions plus the total count.
func (r *AuthRepository) ListPositions(ctx context.Context, keyword string, status *int8, page, pageSize int) ([]Position, int64, error) {
	page, pageSize = normalizePage(page, pageSize)
	pattern := optionalPattern(keyword)
	st := optionalInt16(status)
	total, err := r.queries.CountPositionsFiltered(ctx, sqlcstore.CountPositionsFilteredParams{
		KeywordPattern: pattern, Status: st,
	})
	if err != nil {
		return nil, 0, err
	}
	rows, err := r.queries.ListPositionsFiltered(ctx, sqlcstore.ListPositionsFilteredParams{
		Limit: int32(pageSize), Offset: int32((page - 1) * pageSize),
		KeywordPattern: pattern, Status: st,
	})
	if err != nil {
		return nil, 0, err
	}
	items := make([]Position, 0, len(rows))
	for _, row := range rows {
		items = append(items, Position{
			ID: uint64(row.ID), Code: row.Code, Name: row.Name, Sort: int(row.Sort),
			Status: int8(row.Status), Remark: row.Remark, UserCount: row.UserCount, CreatedAt: row.CreatedAt,
		})
	}
	return items, total, nil
}

// CreatePosition inserts a position and reports a code clash as ErrDuplicateEntry.
func (r *AuthRepository) CreatePosition(ctx context.Context, input SavePositionInput) (uint64, error) {
	id, err := r.queries.CreatePosition(ctx, sqlcstore.CreatePositionParams{
		Code: input.Code, Name: input.Name, Sort: int32(input.Sort), Status: int16(input.Status), Remark: input.Remark,
		CreatedBy: actorID(ctx),
	})
	return uint64(id), wrapDuplicate(err)
}

// UpdatePosition rewrites a position and reports a code clash as ErrDuplicateEntry.
func (r *AuthRepository) UpdatePosition(ctx context.Context, positionID uint64, input SavePositionInput) error {
	affected, err := r.queries.UpdatePosition(ctx, sqlcstore.UpdatePositionParams{
		Code: input.Code, Name: input.Name, Sort: int32(input.Sort), Status: int16(input.Status),
		Remark: input.Remark, ID: int64(positionID), UpdatedBy: actorID(ctx),
	})
	if err != nil {
		return wrapDuplicate(err)
	}
	if affected != 1 {
		return ErrNotFound
	}
	return nil
}

// DeletePosition soft deletes a position that no user holds.
func (r *AuthRepository) DeletePosition(ctx context.Context, positionID uint64) error {
	count, err := r.queries.CountPositionUsers(ctx, positionID)
	if err != nil {
		return err
	}
	if count > 0 {
		return ErrPositionInUse
	}
	affected, err := r.queries.SoftDeletePosition(ctx, sqlcstore.SoftDeletePositionParams{
		ID: int64(positionID), UpdatedBy: actorID(ctx),
	})
	if err != nil {
		return err
	}
	if affected != 1 {
		return ErrNotFound
	}
	return nil
}

// UpdatePositionStatus enables or disables a position.
func (r *AuthRepository) UpdatePositionStatus(ctx context.Context, positionID uint64, status int8) error {
	affected, err := r.queries.UpdatePositionStatus(ctx, sqlcstore.UpdatePositionStatusParams{
		Status: int16(status), ID: int64(positionID), UpdatedBy: actorID(ctx),
	})
	if err != nil {
		return err
	}
	if affected != 1 {
		return ErrNotFound
	}
	return nil
}
