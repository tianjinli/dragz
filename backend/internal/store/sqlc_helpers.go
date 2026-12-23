package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"strings"
	"time"

	"github.com/sqlc-dev/pqtype"

	"dragz-admin/backend/internal/pkg/ctxkey"
	sqlcstore "dragz-admin/backend/internal/store/sqlc"
)

func (r *AuthRepository) qtx(tx *Tx) *sqlcstore.Queries {
	return r.queries.WithTx(tx.Tx)
}

// tenantFilter renders the request tenant as a nullable SQL parameter. A zero
// tenant is the platform view: the query's tenant clause is skipped. Tenant
// handlers always have a tenant on ctx, so the platform case only applies to
// startup, bootstrap, and platform-console code.
func tenantFilter(ctx context.Context) sql.NullInt64 {
	tenantID, _ := ctxkey.TenantIDFrom(ctx)
	if tenantID == 0 {
		return sql.NullInt64{}
	}
	return sql.NullInt64{Int64: int64(tenantID), Valid: true}
}

func smallIntBool(v int16) bool { return v != 0 }

func boolSmallInt16(v bool) int16 {
	if v {
		return 1
	}
	return 0
}

func nullInt64Ptr(v sql.NullInt64) *uint64 {
	if !v.Valid {
		return nil
	}
	x := uint64(v.Int64)
	return &x
}

func nullTimePtr(v sql.NullTime) *time.Time {
	if !v.Valid {
		return nil
	}
	t := v.Time
	return &t
}

// revokedByPtr maps the revoked_by sentinel 0 (nobody revoked) to nil.
func revokedByPtr(v uint64) *uint64 {
	if v == 0 {
		return nil
	}
	return &v
}

func ptrUint64Null(v *uint64) sql.NullInt64 {
	if v == nil {
		return sql.NullInt64{}
	}
	return sql.NullInt64{Int64: int64(*v), Valid: true}
}

func optionalPattern(keyword string) sql.NullString {
	keyword = strings.TrimSpace(keyword)
	if keyword == "" {
		return sql.NullString{}
	}
	// Escape LIKE wildcards so a keyword like "50%" or "a_b" searches for the
	// literal text. PostgreSQL LIKE treats backslash as the default escape
	// character, so no ESCAPE clause is needed in the queries that take this
	// pattern. Mirrors escapeLikePattern used by the file list.
	return sql.NullString{String: "%" + escapeLikePattern(keyword) + "%", Valid: true}
}

func optionalInt16(v *int8) sql.NullInt16 {
	if v == nil {
		return sql.NullInt16{}
	}
	return sql.NullInt16{Int16: int16(*v), Valid: true}
}

func optionalBool(v *bool) sql.NullBool {
	if v == nil {
		return sql.NullBool{}
	}
	return sql.NullBool{Bool: *v, Valid: true}
}

func optionalString(s string) sql.NullString {
	s = strings.TrimSpace(s)
	if s == "" {
		return sql.NullString{}
	}
	return sql.NullString{String: s, Valid: true}
}

func optionalPrefix(s string) sql.NullString {
	s = strings.TrimSpace(s)
	if s == "" {
		return sql.NullString{}
	}
	return sql.NullString{String: s + "%", Valid: true}
}

func optionalUint64Null(v uint64) sql.NullInt64 {
	if v == 0 {
		return sql.NullInt64{}
	}
	return sql.NullInt64{Int64: int64(v), Valid: true}
}

func optionalBoolFilter(v *bool) sql.NullBool {
	return optionalBool(v)
}

// uint64SliceOrEmpty returns a non-nil empty slice when ids is nil/empty (sqlc bigint[] narg).
func uint64SliceOrEmpty(ids []uint64) []uint64 {
	if len(ids) == 0 {
		return []uint64{}
	}
	return ids
}

func jsonNullRaw(value json.RawMessage) pqtype.NullRawMessage {
	if len(value) == 0 || string(value) == "null" {
		return pqtype.NullRawMessage{}
	}
	return pqtype.NullRawMessage{RawMessage: value, Valid: true}
}

func rawFromNull(v pqtype.NullRawMessage) json.RawMessage {
	if !v.Valid {
		return json.RawMessage(`{}`)
	}
	return json.RawMessage(v.RawMessage)
}

func nullTimeFromPtr(v *time.Time) sql.NullTime {
	if v == nil {
		return sql.NullTime{}
	}
	return sql.NullTime{Time: *v, Valid: true}
}

func nullBoolSmallInt(v bool) sql.NullInt16 {
	return sql.NullInt16{Int16: boolSmallInt16(v), Valid: true}
}

// nullRawArray decodes a nullable JSON column that holds an array, returning an
// empty array when the column is NULL. It is used for the notice target list.
func nullRawArray(v pqtype.NullRawMessage) json.RawMessage {
	if !v.Valid {
		return json.RawMessage(`[]`)
	}
	return json.RawMessage(v.RawMessage)
}

func mapAuthUser(row sqlcstore.GetUserByIDRow) User {
	return User{
		ID:                 uint64(row.ID),
		Username:           row.Username,
		PasswordHash:       row.PasswordHash,
		Nickname:           row.Nickname,
		Email:              row.Email,
		Mobile:             row.Mobile,
		Gender:             int8(row.Gender),
		Birthday:           row.Birthday,
		Bio:                row.Bio,
		Enabled:            row.Enabled,
		IsSuperAdmin:       row.IsSuperAdmin,
		MustChangePassword: row.MustChangePassword,
		PasswordUsable:     row.PasswordUsable,
		FailedLoginCount:   int(row.FailedLoginCount),
		LockedUntil:        row.LockedUntil,
		TokenVersion:       int64(row.TokenVersion),
		AvatarFileID:       row.AvatarFileID,
		CreatedAt:          row.CreatedAt,
		UpdatedAt:          row.UpdatedAt,
		LastLoginAt:        row.LastLoginAt,
		PasswordChangedAt:  row.PasswordChangedAt,
	}
}

func mapAuthUserByUsername(row sqlcstore.GetUserByUsernameRow) User {
	return User{
		ID:                 uint64(row.ID),
		Username:           row.Username,
		PasswordHash:       row.PasswordHash,
		Nickname:           row.Nickname,
		Email:              row.Email,
		Mobile:             row.Mobile,
		Enabled:            row.Enabled,
		IsSuperAdmin:       row.IsSuperAdmin,
		MustChangePassword: row.MustChangePassword,
		PasswordUsable:     row.PasswordUsable,
		FailedLoginCount:   int(row.FailedLoginCount),
		LockedUntil:        row.LockedUntil,
		TokenVersion:       int64(row.TokenVersion),
	}
}
