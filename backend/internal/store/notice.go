package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"time"

	"github.com/lib/pq"

	"dragz-admin/backend/internal/pkg/ctxkey"
	sqlcstore "dragz-admin/backend/internal/store/sqlc"
)

// Notice is one announcement as the admin list shows it. Content is omitted from list responses.
type Notice struct {
	ID            uint64          `json:"id"`
	TenantID      uint64          `json:"tenantId,omitempty"`
	Title         string          `json:"title"`
	NoticeType    string          `json:"noticeType"`
	Priority      string          `json:"priority"`
	Content       string          `json:"content,omitempty"`
	TargetType    string          `json:"targetType"`
	TargetIDs     json.RawMessage `json:"targetIds"`
	Status        string          `json:"status"`
	IsPinned      bool            `json:"isPinned"`
	PublishAt     *time.Time      `json:"publishAt"`
	PublishedBy   *uint64         `json:"publishedBy"`
	PublisherName string          `json:"publisherName"`
	// PublisherAvatarFileID is resolved to a URL by the HTTP layer; it is only
	// JSON-encoded (as a relative content path) for realtime pushes.
	PublisherAvatarFileID uint64     `json:"-"`
	PublisherAvatar       string     `json:"publisherAvatar,omitempty"`
	NotifiedAt            *time.Time `json:"notifiedAt,omitempty"`
	RevokedAt             *time.Time `json:"revokedAt,omitempty"`
	RevokedBy             *uint64    `json:"revokedBy,omitempty"`
	RevokerName           string     `json:"revokerName,omitempty"`
	UpdatedBy             uint64     `json:"updatedBy,omitempty"`
	UpdaterName           string     `json:"updaterName,omitempty"`
	CreatedBy             uint64     `json:"createdBy"`
	CreatorName           string     `json:"creatorName"`
	Read                  bool       `json:"read"`
	ReadAt                *time.Time `json:"readAt,omitempty"`
	ReadCount             int64      `json:"readCount"`
	CreatedAt             time.Time  `json:"createdAt"`
	UpdatedAt             time.Time  `json:"updatedAt"`
}

// SaveNoticeInput is the payload shared by create and update.
type SaveNoticeInput struct {
	Title      string
	NoticeType string
	Priority   string
	Content    string
	TargetType string
	TargetIDs  json.RawMessage
	IsPinned   bool
	PublishAt  *time.Time
}

// ListNoticesInput carries the admin list filters. Empty strings and nil times
// are ignored.
type ListNoticesInput struct {
	Keyword     string
	Status      string
	NoticeType  string
	Priority    string
	CreatedFrom *time.Time
	CreatedTo   *time.Time
	Page        int
	PageSize    int
}

// ListNotices returns one page of announcements plus the total count.
func (r *AuthRepository) ListNotices(ctx context.Context, input ListNoticesInput) ([]Notice, int64, error) {
	page, pageSize := normalizePage(input.Page, input.PageSize)
	pattern := optionalPattern(input.Keyword)
	status := input.Status
	// "scheduled" is not a stored state: a future publish_at on a published
	// notice is what the UI calls scheduled. Keep the filter values mutually
	// exclusive so "published" means already visible to users.
	var scheduled sql.NullBool
	switch status {
	case "scheduled":
		status = ""
		scheduled = sql.NullBool{Bool: true, Valid: true}
	case NoticeStatusPublished:
		scheduled = sql.NullBool{Bool: false, Valid: true}
	}
	st := optionalString(status)
	noticeType := optionalString(input.NoticeType)
	priority := optionalString(input.Priority)
	createdFrom := nullTimeFromPtr(input.CreatedFrom)
	createdTo := nullTimeFromPtr(input.CreatedTo)
	total, err := r.queries.CountNoticesFiltered(ctx, sqlcstore.CountNoticesFilteredParams{
		KeywordPattern: pattern, Status: st, Scheduled: scheduled, NoticeType: noticeType,
		Priority: priority, CreatedFrom: createdFrom, CreatedTo: createdTo,
	})
	if err != nil {
		return nil, 0, err
	}
	rows, err := r.queries.ListNoticesFiltered(ctx, sqlcstore.ListNoticesFilteredParams{
		Limit: int32(pageSize), Offset: int32((page - 1) * pageSize),
		KeywordPattern: pattern, Status: st, Scheduled: scheduled, NoticeType: noticeType,
		Priority: priority, CreatedFrom: createdFrom, CreatedTo: createdTo,
	})
	if err != nil {
		return nil, 0, err
	}
	items := make([]Notice, 0, len(rows))
	for _, row := range rows {
		items = append(items, Notice{
			ID: uint64(row.ID), Title: row.Title, NoticeType: row.NoticeType, Priority: row.Priority,
			TargetType: row.TargetType, TargetIDs: nullRawArray(row.TargetIds), Status: row.Status,
			IsPinned: row.IsPinned, PublishAt: nullTimePtr(row.PublishAt),
			PublishedBy: nullInt64Ptr(row.PublishedBy), CreatedBy: row.CreatedBy, CreatorName: row.CreatorName,
			PublisherName: row.PublisherName,
			ReadCount:     row.ReadCount, CreatedAt: row.CreatedAt, UpdatedAt: row.UpdatedAt,
		})
	}
	return items, total, nil
}

// NoticeDetail loads one announcement and whether the given reader has already read it.
func (r *AuthRepository) NoticeDetail(ctx context.Context, noticeID, readerID uint64) (Notice, error) {
	row, err := r.queries.GetNoticeDetail(ctx, sqlcstore.GetNoticeDetailParams{
		UserID: readerID, ID: int64(noticeID),
	})
	if err != nil {
		return Notice{}, err
	}
	return Notice{
		ID: uint64(row.ID), Title: row.Title, NoticeType: row.NoticeType, Priority: row.Priority,
		Content: row.Content, TargetType: row.TargetType, TargetIDs: nullRawArray(row.TargetIds),
		Status: row.Status, IsPinned: row.IsPinned, PublishAt: nullTimePtr(row.PublishAt),
		PublishedBy: nullInt64Ptr(row.PublishedBy), PublisherName: row.PublisherName,
		NotifiedAt: nullTimePtr(row.NotifiedAt), RevokedAt: nullTimePtr(row.RevokedAt),
		RevokedBy: revokedByPtr(row.RevokedBy), RevokerName: row.RevokerName,
		UpdatedBy: row.UpdatedBy, UpdaterName: row.UpdaterName,
		CreatedBy: row.CreatedBy, CreatorName: row.CreatorName,
		Read: row.IsRead, ReadCount: row.ReadCount, CreatedAt: row.CreatedAt, UpdatedAt: row.UpdatedAt,
	}, nil
}

// ValidateNoticeTargets refuses audience ids that the picker would never have
// offered: soft-deleted, disabled, or outside the current tenant. The delivery
// job already filters live users, so a stale id would silently shrink the
// audience after the author thought the notice was addressed to them.
func (r *AuthRepository) ValidateNoticeTargets(ctx context.Context, targetType string, targetIDs []uint64) error {
	ids := distinctIDs(targetIDs)
	if len(ids) == 0 {
		return nil
	}
	var query string
	switch targetType {
	case "user":
		// A user is valid only while it is an active member of this tenant.
		query = sqlQuery("ValidateNoticeTargetsSelectSysUser")
	case "department":
		query = sqlQuery("ValidateNoticeTargetsSelectSysDepartment")
	case "role":
		query = sqlQuery("ValidateNoticeTargetsSelectSysRole")
	default:
		return nil
	}
	var valid int
	// Go through DBTX so the check runs on the request transaction, where
	// app.tenant_id / app.rls_bypass are set. r.db.QueryRowContext would grab a
	// bare pooled connection with no tenant session; under FORCE RLS the
	// department/role tables then return zero rows and every valid audience is
	// rejected as missing or foreign (the "所选发布对象..." error on save and
	// publish). The explicit tenant predicate in the SQL stays as defence in
	// depth, matching the picker's own query.
	if err := DBTX(ctx, r.db).QueryRowContext(ctx, query, tenantFilter(ctx), pq.Array(ids)).Scan(&valid); err != nil {
		return err
	}
	if valid != len(ids) {
		return ErrNoticeTargetInvalid
	}
	return nil
}

// CreateNotice inserts a draft; publishing is a separate step.
func (r *AuthRepository) CreateNotice(ctx context.Context, input SaveNoticeInput, creatorID uint64) (uint64, error) {
	id, err := r.queries.CreateNotice(ctx, sqlcstore.CreateNoticeParams{
		Title: input.Title, NoticeType: input.NoticeType, Priority: input.Priority, Content: input.Content,
		TargetType: input.TargetType, TargetIds: jsonNullRaw(input.TargetIDs), IsPinned: input.IsPinned,
		PublishAt: nullTimeFromPtr(input.PublishAt), CreatedBy: creatorID,
	})
	return uint64(id), err
}

// UpdateNotice edits a draft. A published notice is refused with ErrNotEditable, so the author has to revoke it first.
func (r *AuthRepository) UpdateNotice(ctx context.Context, noticeID uint64, input SaveNoticeInput) error {
	affected, err := r.queries.UpdateNoticeDraft(ctx, sqlcstore.UpdateNoticeDraftParams{
		Title: input.Title, NoticeType: input.NoticeType, Priority: input.Priority, Content: input.Content,
		TargetType: input.TargetType, TargetIds: jsonNullRaw(input.TargetIDs), IsPinned: input.IsPinned,
		PublishAt: nullTimeFromPtr(input.PublishAt), UpdatedBy: actorID(ctx), ID: int64(noticeID),
	})
	if err != nil {
		return err
	}
	if affected != 1 {
		return ErrNotEditable
	}
	return nil
}

// PublishNotice publishes a draft immediately and records who did it.
func (r *AuthRepository) PublishNotice(ctx context.Context, noticeID, publisherID uint64) error {
	affected, err := r.queries.PublishNotice(ctx, sqlcstore.PublishNoticeParams{
		PublishedBy: sql.NullInt64{Int64: int64(publisherID), Valid: true}, ID: int64(noticeID),
	})
	if err != nil {
		return err
	}
	if affected != 1 {
		return ErrCannotPublish
	}
	return nil
}

// PublishNoticeWithOutbox publishes the notice immediately and appends one
// outbox row in the same transaction. tenantID 0 is stored as the default tenant.
func (r *AuthRepository) PublishNoticeWithOutbox(ctx context.Context, noticeID, publisherID, tenantID uint64, eventType string, payload []byte) error {
	if tenantID == 0 {
		tenantID = 1
	}
	ctx = ctxkey.WithTenantID(ctx, tenantID)
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	affected, err := r.qtx(tx).PublishNotice(ctx, sqlcstore.PublishNoticeParams{
		PublishedBy: sql.NullInt64{Int64: int64(publisherID), Valid: true}, ID: int64(noticeID),
	})
	if err != nil {
		return err
	}
	if affected != 1 {
		return ErrCannotPublish
	}
	if _, err := NewTenantRepository(r.db).InsertOutbox(ctxkey.WithTx(ctx, tx.Tx), tenantID, eventType, payload); err != nil {
		return err
	}
	return tx.Commit()
}

// ListDueNoticesForNotify returns published notices whose publish_at has arrived
// but have not been pushed to their audience yet. Callers that scan every
// tenant (the scheduled notifier) must pass ctxkey.WithRLSBypass.
func (r *AuthRepository) ListDueNoticesForNotify(ctx context.Context, limit int) ([]Notice, error) {
	if limit <= 0 {
		limit = 50
	}
	var items []Notice
	err := r.withSession(ctx, func(q *sqlcstore.Queries) error {
		rows, err := q.ListDueNoticesForNotify(ctx, int32(limit))
		if err != nil {
			return err
		}
		items = make([]Notice, 0, len(rows))
		for _, row := range rows {
			items = append(items, Notice{
				ID: uint64(row.ID), TenantID: row.TenantID,
				Title: row.Title, NoticeType: row.NoticeType, Priority: row.Priority,
				Content: row.Content, TargetType: row.TargetType, PublishAt: nullTimePtr(row.PublishAt),
				PublishedBy: nullInt64Ptr(row.PublishedBy), Status: NoticeStatusPublished,
				PublisherName: row.PublisherName, PublisherAvatarFileID: row.PublisherAvatarFileID,
			})
		}
		return nil
	})
	return items, err
}

// MarkNoticeNotified records that realtime delivery has been attempted for a notice.
// The caller must carry the notice's tenant (or RLS bypass) in ctx.
func (r *AuthRepository) MarkNoticeNotified(ctx context.Context, noticeID uint64) (bool, error) {
	var affected int64
	err := r.withSession(ctx, func(q *sqlcstore.Queries) error {
		n, err := q.MarkNoticeNotified(ctx, int64(noticeID))
		affected = n
		return err
	})
	return affected == 1, err
}

// BackfillLegacyNoticeNotified marks older already-visible published notices as
// notified without pushing, so enabling scheduled delivery does not re-blast them.
func (r *AuthRepository) BackfillLegacyNoticeNotified(ctx context.Context) error {
	return r.withSession(ctxkey.WithRLSBypass(ctx, true), func(q *sqlcstore.Queries) error {
		_, err := q.BackfillLegacyNoticeNotified(ctx)
		return err
	})
}

// RevokeNotice moves a published notice to revoked.
func (r *AuthRepository) RevokeNotice(ctx context.Context, noticeID uint64) error {
	affected, err := r.queries.RevokeNotice(ctx, sqlcstore.RevokeNoticeParams{
		ID: int64(noticeID), RevokedBy: actorID(ctx),
	})
	if err != nil {
		return err
	}
	if affected != 1 {
		return ErrCannotRevoke
	}
	return nil
}

// DeleteNotice soft deletes a notice. A notice that is still published is refused with ErrCannotRevoke.
func (r *AuthRepository) DeleteNotice(ctx context.Context, noticeID uint64) error {
	affected, err := r.queries.SoftDeleteNotice(ctx, sqlcstore.SoftDeleteNoticeParams{
		ID: int64(noticeID), UpdatedBy: actorID(ctx),
	})
	if err != nil {
		return err
	}
	if affected != 1 {
		return ErrCannotRevoke
	}
	return nil
}

// ListMyNotices returns the announcements targeted at one user, optionally only the unread ones.
func (r *AuthRepository) ListMyNotices(ctx context.Context, userID uint64, unreadOnly bool, page, pageSize int) ([]Notice, int64, error) {
	page, pageSize = normalizePage(page, pageSize)
	total, err := r.queries.CountMyNotices(ctx, sqlcstore.CountMyNoticesParams{
		UserID: userID, UnreadOnly: unreadOnly,
	})
	if err != nil {
		return nil, 0, err
	}
	rows, err := r.queries.ListMyNotices(ctx, sqlcstore.ListMyNoticesParams{
		Limit: int32(pageSize), Offset: int32((page - 1) * pageSize),
		UserID: userID, UnreadOnly: unreadOnly,
	})
	if err != nil {
		return nil, 0, err
	}
	items := make([]Notice, 0, len(rows))
	for _, row := range rows {
		items = append(items, Notice{
			ID: uint64(row.ID), Title: row.Title, NoticeType: row.NoticeType, Priority: row.Priority,
			Content: row.Content, TargetType: row.TargetType, TargetIDs: nullRawArray(row.TargetIds), Status: row.Status,
			IsPinned: row.IsPinned, PublishAt: nullTimePtr(row.PublishAt),
			PublishedBy: nullInt64Ptr(row.PublishedBy), PublisherName: row.PublisherName,
			PublisherAvatarFileID: row.PublisherAvatarFileID,
			CreatedBy:             row.CreatedBy, CreatorName: row.CreatorName,
			Read: row.IsRead, ReadAt: nullTimePtr(row.ReadAt), CreatedAt: row.CreatedAt, UpdatedAt: row.UpdatedAt,
		})
	}
	return items, total, nil
}

// MarkNoticeRead records that a user has read a notice. Marking twice is a no-op.
func (r *AuthRepository) MarkNoticeRead(ctx context.Context, noticeID, userID uint64) error {
	return r.queries.MarkNoticeRead(ctx, sqlcstore.MarkNoticeReadParams{NoticeID: noticeID, UserID: userID})
}

// MyNoticeDetail returns a notice only when it is targeted at the user; otherwise it behaves like a missing row.
func (r *AuthRepository) MyNoticeDetail(ctx context.Context, noticeID, userID uint64) (Notice, error) {
	allowed, err := r.queries.NoticeAllowedForUser(ctx, sqlcstore.NoticeAllowedForUserParams{
		NoticeID: int64(noticeID), UserID: userID,
	})
	if err != nil {
		return Notice{}, err
	}
	if !allowed {
		return Notice{}, sql.ErrNoRows
	}
	return r.NoticeDetail(ctx, noticeID, userID)
}
