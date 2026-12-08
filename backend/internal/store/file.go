package store

import (
	"context"
	"database/sql"
	"strconv"
	"strings"
	"time"

	sqlcstore "dragz-admin/backend/internal/store/sqlc"
)

// File is one sys_file row.
type File struct {
	ID           uint64 `json:"id"`
	StorageID    uint64 `json:"storageId"`
	StorageName  string `json:"storageName"`
	StorageType  string `json:"storageType,omitempty"`
	OriginalName string `json:"originalName"`
	ObjectKey    string `json:"objectKey,omitempty"`
	Extension    string `json:"extension"`
	MimeType     string `json:"mimeType"`
	Size         uint64 `json:"size"`
	SHA256       string `json:"sha256"`
	AccessType   string `json:"accessType"`
	Status       string `json:"status"`
	// QuotaConsumed mirrors sys_file.quota_consumed: the delete path releases
	// storage_bytes only for files whose bytes were actually charged.
	QuotaConsumed  bool       `json:"quotaConsumed"`
	UploaderID     uint64     `json:"uploaderId"`
	UploaderName   string     `json:"uploaderName"`
	UploadedAt     *time.Time `json:"uploadedAt"`
	RecycleAt      *time.Time `json:"recycleAt,omitempty"`
	PurgeAfter     *time.Time `json:"purgeAfter,omitempty"`
	ReferenceCount int64      `json:"referenceCount"`
	BusinessType   string     `json:"businessType,omitempty"`
	BusinessID     string     `json:"businessId,omitempty"`
	BusinessName   string     `json:"businessName,omitempty"`
	FieldName      string     `json:"fieldName,omitempty"`
	CreatedAt      time.Time  `json:"createdAt"`
	UpdatedAt      *time.Time `json:"updatedAt,omitempty"`
}

// FileReference records that a business row points at a file, which is what protects the file from being purged.
type FileReference struct {
	ID           uint64    `json:"id"`
	FileID       uint64    `json:"fileId"`
	BusinessType string    `json:"businessType"`
	BusinessID   string    `json:"businessId"`
	BusinessName string    `json:"businessName,omitempty"`
	FieldName    string    `json:"fieldName"`
	CreatedBy    uint64    `json:"createdBy"`
	CreatedAt    time.Time `json:"createdAt"`
}

// FileListFilter is the query string of the file list.
type FileListFilter struct {
	Keyword       string
	MimeType      string
	Status        string
	ExcludeStatus string
	UploaderID    uint64
	Uploader      string
	BusinessType  string
	FileCategory  string
	CreatedFrom   *time.Time
	CreatedTo     *time.Time
	Page          int
	PageSize      int
}

// FileReadyStats is the tenant-scoped ready-file summary shown above the list.
type FileReadyStats struct {
	TotalCount    uint64 `json:"totalCount"`
	TotalBytes    uint64 `json:"totalBytes"`
	ImageCount    uint64 `json:"imageCount"`
	DocumentCount uint64 `json:"documentCount"`
	OtherCount    uint64 `json:"otherCount"`
}

// CreatePendingFile records the metadata before the bytes are written, so a failed upload leaves a row that can be cleaned up.
func (r *AuthRepository) CreatePendingFile(ctx context.Context, file File) (uint64, error) {
	id, err := r.queries.CreatePendingFile(ctx, sqlcstore.CreatePendingFileParams{
		StorageID: file.StorageID, OriginalName: file.OriginalName, ObjectKey: file.ObjectKey,
		Extension: file.Extension, MimeType: file.MimeType, Size: file.Size,
		AccessType: file.AccessType, UploaderID: file.UploaderID,
	})
	return uint64(id), err
}

// CompleteFile marks a pending upload as ready and stores its checksum.
func (r *AuthRepository) CompleteFile(ctx context.Context, fileID uint64, sha256 string) error {
	affected, err := r.queries.CompleteFile(ctx, sqlcstore.CompleteFileParams{Sha256: sha256, ID: int64(fileID)})
	if err != nil {
		return err
	}
	if affected != 1 {
		return ErrFileStateConflict
	}
	return nil
}

// FailFile marks a pending upload as failed. The error is intentionally swallowed: the caller is already handling a failure.
func (r *AuthRepository) FailFile(ctx context.Context, fileID uint64, reason string) {
	_ = r.queries.FailFile(ctx, sqlcstore.FailFileParams{PurgeError: reason, ID: int64(fileID)})
}

// MarkFileQuotaConsumed records that this file's bytes were charged against
// the tenant's storage quota, so the delete path releases exactly what it
// consumed instead of blindly returning the size (FILE-QUOTA-001).
func (r *AuthRepository) MarkFileQuotaConsumed(ctx context.Context, fileID uint64) error {
	return r.queries.MarkFileQuotaConsumed(ctx, int64(fileID))
}

func fileKeywordPattern(keyword string) sql.NullString {
	keyword = strings.TrimSpace(keyword)
	if keyword == "" {
		return sql.NullString{}
	}
	escaped := escapeLikePattern(keyword)
	return sql.NullString{String: "%" + escaped + "%", Valid: true}
}

func escapeLikePattern(value string) string {
	replacer := strings.NewReplacer(`\`, `\\`, `%`, `\%`, `_`, `\_`)
	return replacer.Replace(value)
}

func optionalTimeNull(t *time.Time) sql.NullTime {
	if t == nil || t.IsZero() {
		return sql.NullTime{}
	}
	return sql.NullTime{Time: *t, Valid: true}
}

// ListFiles returns one page of files plus the total count.
func (r *AuthRepository) ListFiles(ctx context.Context, filter FileListFilter) ([]File, int64, error) {
	filter.Page, filter.PageSize = normalizePage(filter.Page, filter.PageSize)
	params := sqlcstore.CountFilesFilteredParams{
		KeywordPattern:  fileKeywordPattern(filter.Keyword),
		MimePattern:     optionalPrefix(filter.MimeType),
		Status:          optionalString(filter.Status),
		ExcludeStatus:   optionalString(filter.ExcludeStatus),
		UploaderID:      optionalUint64Null(filter.UploaderID),
		UploaderPattern: fileKeywordPattern(filter.Uploader),
		CreatedFrom:     optionalTimeNull(filter.CreatedFrom),
		CreatedTo:       optionalTimeNull(filter.CreatedTo),
		FileCategory:    optionalString(filter.FileCategory),
		BusinessType:    optionalString(filter.BusinessType),
	}
	total, err := r.queries.CountFilesFiltered(ctx, params)
	if err != nil {
		return nil, 0, err
	}
	rows, err := r.queries.ListFilesFiltered(ctx, sqlcstore.ListFilesFilteredParams{
		Limit: int32(filter.PageSize), Offset: int32((filter.Page - 1) * filter.PageSize),
		KeywordPattern: params.KeywordPattern, MimePattern: params.MimePattern,
		Status: params.Status, ExcludeStatus: params.ExcludeStatus, UploaderID: params.UploaderID,
		UploaderPattern: params.UploaderPattern, CreatedFrom: params.CreatedFrom, CreatedTo: params.CreatedTo,
		FileCategory: params.FileCategory, BusinessType: params.BusinessType,
	})
	if err != nil {
		return nil, 0, err
	}
	items := make([]File, 0, len(rows))
	for _, row := range rows {
		items = append(items, File{
			ID: uint64(row.ID), StorageID: row.StorageID, StorageName: row.StorageName,
			StorageType: row.StorageType, OriginalName: row.OriginalName, Extension: row.Extension,
			MimeType: row.MimeType, Size: row.Size, SHA256: row.Sha256, AccessType: row.AccessType,
			Status: row.Status, UploaderID: row.UploaderID, UploaderName: row.UploaderName,
			UploadedAt: nullTimePtr(row.UploadedAt), RecycleAt: nullTimePtr(row.RecycleAt),
			PurgeAfter: nullTimePtr(row.PurgeAfter), ReferenceCount: int64(row.ReferenceCount),
			BusinessType: row.BusinessType, BusinessID: row.BusinessID, BusinessName: row.BusinessName,
			FieldName: row.FieldName, CreatedAt: row.CreatedAt,
		})
	}
	return items, total, nil
}

// FileReadyStats returns tenant-scoped ready-file aggregates (RLS applies).
func (r *AuthRepository) FileReadyStats(ctx context.Context) (FileReadyStats, error) {
	row, err := r.queries.FileReadyStats(ctx)
	if err != nil {
		return FileReadyStats{}, err
	}
	other := row.TotalCount - row.ImageCount - row.DocumentCount
	if other < 0 {
		other = 0
	}
	return FileReadyStats{
		TotalCount: row.TotalCount, TotalBytes: row.TotalBytes,
		ImageCount: row.ImageCount, DocumentCount: row.DocumentCount, OtherCount: other,
	}, nil
}

// ListFileBusinessTypes returns distinct business_type values plus the synthetic user_avatar.
func (r *AuthRepository) ListFileBusinessTypes(ctx context.Context) ([]string, error) {
	rows, err := r.queries.ListFileBusinessTypes(ctx)
	if err != nil {
		return nil, err
	}
	seen := map[string]bool{"user_avatar": true}
	out := []string{"user_avatar"}
	for _, code := range rows {
		code = strings.TrimSpace(code)
		if code == "" || seen[code] {
			continue
		}
		seen[code] = true
		out = append(out, code)
	}
	return out, nil
}

func fileFromRow(row sqlcstore.GetFileByIDRow) File {
	updated := row.UpdatedAt
	return File{
		ID: uint64(row.ID), StorageID: row.StorageID, StorageName: row.StorageName,
		StorageType: row.StorageType, OriginalName: row.OriginalName, ObjectKey: row.ObjectKey,
		Extension: row.Extension, MimeType: row.MimeType, Size: row.Size, SHA256: row.Sha256,
		AccessType: row.AccessType, Status: row.Status, QuotaConsumed: row.QuotaConsumed,
		UploaderID: row.UploaderID, UploaderName: row.UploaderName,
		UploadedAt: nullTimePtr(row.UploadedAt),
		RecycleAt:  nullTimePtr(row.RecycleAt), PurgeAfter: nullTimePtr(row.PurgeAfter),
		ReferenceCount: int64(row.ReferenceCount), CreatedAt: row.CreatedAt, UpdatedAt: &updated,
	}
}

// FileByID loads one file by primary key on the tenant-bound application identity.
func (r *AuthRepository) FileByID(ctx context.Context, fileID uint64) (File, error) {
	row, err := r.queries.GetFileByID(ctx, int64(fileID))
	if err != nil {
		return File{}, err
	}
	return fileFromRow(row), nil
}

// PublicFileByID loads a file for the unauthenticated content endpoint using
// the cross-tenant platform identity. The public route has no session, so it
// has no app.tenant_id: the application role would be filtered out by RLS and
// every <img src> link would return 404. The platform identity bypasses RLS,
// therefore this method only ever returns rows explicitly marked public and
// ready — private, pending and recycled files stay hidden even if the numeric
// ID is guessed.
func (r *AuthRepository) PublicFileByID(ctx context.Context, fileID uint64) (File, error) {
	db := r.platformHandle()
	if db == nil {
		return File{}, sql.ErrNoRows
	}
	row, err := sqlcstore.New(db).GetFileByID(ctx, int64(fileID))
	if err != nil {
		return File{}, err
	}
	if row.AccessType != "public" || row.Status != FileStatusReady {
		return File{}, sql.ErrNoRows
	}
	return fileFromRow(row), nil
}

// RenameFile updates one file's display name. Rows that are missing or already
// purged (deleted_at set) match zero rows and report ErrNotFound.
func (r *AuthRepository) RenameFile(ctx context.Context, fileID uint64, name string) error {
	affected, err := r.queries.RenameFile(ctx, sqlcstore.RenameFileParams{ID: int64(fileID), OriginalName: name})
	if err != nil {
		return err
	}
	if affected != 1 {
		return ErrNotFound
	}
	return nil
}

// PurgeFileRecord deletes the reference rows, detaches live avatar links and
// marks the file purged in one transaction, so no business row or profile
// keeps pointing at a file whose bytes are already gone.
func (r *AuthRepository) PurgeFileRecord(ctx context.Context, fileID uint64) error {
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	q := r.qtx(tx)
	if err := q.DeleteFileReferences(ctx, fileID); err != nil {
		return err
	}
	if err := q.ClearAvatarFileByFileID(ctx, sql.NullInt64{Int64: int64(fileID), Valid: true}); err != nil {
		return err
	}
	affected, err := q.PurgeFileRecord(ctx, int64(fileID))
	if err != nil {
		return err
	}
	if affected != 1 {
		return ErrFileStateConflict
	}
	return tx.Commit()
}

// AddFileReference links a business row to a file.
func (r *AuthRepository) AddFileReference(ctx context.Context, reference FileReference) (uint64, error) {
	id, err := r.queries.AddFileReference(ctx, sqlcstore.AddFileReferenceParams{
		FileID: reference.FileID, BusinessType: reference.BusinessType, BusinessID: reference.BusinessID,
		FieldName: reference.FieldName, CreatedBy: reference.CreatedBy,
	})
	return uint64(id), err
}

// DeleteFileReference removes one link, which makes the file eligible for purging again.
func (r *AuthRepository) DeleteFileReference(ctx context.Context, referenceID uint64) error {
	affected, err := r.queries.DeleteFileReference(ctx, int64(referenceID))
	if err != nil {
		return err
	}
	if affected != 1 {
		return ErrNotFound
	}
	return nil
}

// ListFileReferences returns every business row that points at a file, including avatar owners.
func (r *AuthRepository) ListFileReferences(ctx context.Context, fileID uint64) ([]FileReference, error) {
	rows, err := r.queries.ListFileReferences(ctx, fileID)
	if err != nil {
		return nil, err
	}
	items := make([]FileReference, 0, len(rows)+2)
	for _, row := range rows {
		items = append(items, FileReference{
			ID: uint64(row.ID), FileID: row.FileID, BusinessType: row.BusinessType,
			BusinessID: row.BusinessID, BusinessName: row.BusinessName, FieldName: row.FieldName,
			CreatedBy: row.CreatedBy, CreatedAt: row.CreatedAt,
		})
	}
	avatars, err := r.queries.ListAvatarReferences(ctx, sql.NullInt64{Int64: int64(fileID), Valid: true})
	if err != nil {
		return nil, err
	}
	for _, row := range avatars {
		items = append(items, FileReference{
			FileID: fileID, BusinessType: "user_avatar",
			BusinessID: strconv.FormatInt(row.UserID, 10), BusinessName: row.Nickname, FieldName: "avatar",
		})
	}
	return items, nil
}
