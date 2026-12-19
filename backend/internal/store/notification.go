package store

import (
	"context"
	"database/sql"
	"errors"
	"time"

	"dragz-admin/backend/internal/pkg/ctxkey"
	sqlcstore "dragz-admin/backend/internal/store/sqlc"
)

// withPlatformInbox runs fn on the platform identity so a user's personal
// notifications are visible regardless of which tenant session is open.
// Invite notices are written into the invitee's existing memberships (or the
// invite tenant when they have none); listing must not be clipped by RLS.
func (r *AuthRepository) withPlatformInbox(ctx context.Context, fn func(context.Context, *sqlcstore.Queries) error) error {
	if ctx == nil {
		ctx = context.Background()
	}
	db := r.platformHandle()
	if db == nil {
		return ErrNotFound
	}
	ctx = ctxkey.WithRLSBypass(ctxkey.WithoutTx(ctx), true)
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	if err := fn(ctx, sqlcstore.New(tx)); err != nil {
		return err
	}
	return tx.Commit()
}

// Notification is one row in a user's in-app inbox.
type Notification struct {
	ID        uint64     `json:"id"`
	UserID    uint64     `json:"userId"`
	Channel   string     `json:"channel"`
	Title     string     `json:"title"`
	Content   string     `json:"content"`
	BizType   string     `json:"bizType"`
	BizID     string     `json:"bizId"`
	Read      bool       `json:"read"`
	ReadAt    *time.Time `json:"readAt"`
	CreatedAt time.Time  `json:"createdAt"`
}

// SaveNotificationInput is the payload for one user-targeted notification.
type SaveNotificationInput struct {
	UserID  uint64
	Channel string
	Title   string
	Content string
	BizType string
	BizID   string
}

// UnreadMessageCounts is the badge split between announcements and the inbox.
type UnreadMessageCounts struct {
	Notices       int64 `json:"notices"`
	Notifications int64 `json:"notifications"`
	Total         int64 `json:"total"`
}

// CreateUserNotification inserts a notification for the user. Preferences were
// removed from the product surface, so delivery is no longer gated by channel.
func (r *AuthRepository) CreateUserNotification(ctx context.Context, input SaveNotificationInput) (Notification, bool, error) {
	row, err := r.queries.CreateNotification(ctx, sqlcstore.CreateNotificationParams{
		UserID: input.UserID, Channel: input.Channel, Title: input.Title,
		Content: input.Content, BizType: input.BizType, BizID: input.BizID,
	})
	if err != nil {
		return Notification{}, false, err
	}
	return notificationFromRow(row.ID, row.UserID, row.Channel, row.Title, row.Content, row.BizType, row.BizID, row.ReadAt, row.CreatedAt), true, nil
}

// ListMyNotifications returns one page of a user's inbox.
func (r *AuthRepository) ListMyNotifications(ctx context.Context, userID uint64, unreadOnly bool, channel string, page, pageSize int) ([]Notification, int64, error) {
	page, pageSize = normalizePage(page, pageSize)
	filter := sqlcstore.CountMyNotificationsParams{
		UserID: userID, UnreadOnly: unreadOnly, Channel: optionalString(channel),
	}
	var (
		total int64
		items []Notification
	)
	err := r.withPlatformInbox(ctx, func(ctx context.Context, q *sqlcstore.Queries) error {
		var err error
		total, err = q.CountMyNotifications(ctx, filter)
		if err != nil {
			return err
		}
		rows, err := q.ListMyNotifications(ctx, sqlcstore.ListMyNotificationsParams{
			UserID: userID, UnreadOnly: unreadOnly, Channel: filter.Channel,
			RowLimit: int32(pageSize), RowOffset: int32((page - 1) * pageSize),
		})
		if err != nil {
			return err
		}
		items = make([]Notification, 0, len(rows))
		for _, row := range rows {
			items = append(items, notificationFromRow(row.ID, row.UserID, row.Channel, row.Title, row.Content, row.BizType, row.BizID, row.ReadAt, row.CreatedAt))
		}
		return nil
	})
	return items, total, err
}

// GetNotificationForUser loads one inbox row owned by the user.
func (r *AuthRepository) GetNotificationForUser(ctx context.Context, id, userID uint64) (Notification, error) {
	var item Notification
	err := r.withPlatformInbox(ctx, func(ctx context.Context, q *sqlcstore.Queries) error {
		row, err := q.GetNotificationForUser(ctx, sqlcstore.GetNotificationForUserParams{
			ID: int64(id), UserID: userID,
		})
		if err != nil {
			return err
		}
		item = notificationFromRow(row.ID, row.UserID, row.Channel, row.Title, row.Content, row.BizType, row.BizID, row.ReadAt, row.CreatedAt)
		return nil
	})
	return item, err
}

// MarkNotificationRead stamps read_at. Marking an already-read row is a no-op;
// a row the user does not own is sql.ErrNoRows.
func (r *AuthRepository) MarkNotificationRead(ctx context.Context, id, userID uint64) error {
	return r.withPlatformInbox(ctx, func(ctx context.Context, q *sqlcstore.Queries) error {
		affected, err := q.MarkNotificationRead(ctx, sqlcstore.MarkNotificationReadParams{
			ID: int64(id), UserID: userID,
		})
		if err != nil {
			return err
		}
		if affected > 0 {
			return nil
		}
		_, err = q.GetNotificationForUser(ctx, sqlcstore.GetNotificationForUserParams{
			ID: int64(id), UserID: userID,
		})
		if errors.Is(err, sql.ErrNoRows) {
			return err
		}
		return err
	})
}

// MarkAllNotificationsRead stamps every unread row for the user.
// An empty channel marks every channel.
func (r *AuthRepository) MarkAllNotificationsRead(ctx context.Context, userID uint64, channel string) error {
	return r.withPlatformInbox(ctx, func(ctx context.Context, q *sqlcstore.Queries) error {
		_, err := q.MarkAllNotificationsRead(ctx, sqlcstore.MarkAllNotificationsReadParams{
			UserID: userID, Channel: optionalString(channel),
		})
		return err
	})
}

// UnreadMessageCounts adds the user's unread announcements to the unread inbox.
func (r *AuthRepository) UnreadMessageCounts(ctx context.Context, userID uint64) (UnreadMessageCounts, error) {
	notices, err := r.queries.CountMyNotices(ctx, sqlcstore.CountMyNoticesParams{
		UserID: userID, UnreadOnly: true,
	})
	if err != nil {
		return UnreadMessageCounts{}, err
	}
	var notifications int64
	err = r.withPlatformInbox(ctx, func(ctx context.Context, q *sqlcstore.Queries) error {
		var err error
		notifications, err = q.CountUnreadNotifications(ctx, userID)
		return err
	})
	if err != nil {
		return UnreadMessageCounts{}, err
	}
	return UnreadMessageCounts{
		Notices: notices, Notifications: notifications, Total: notices + notifications,
	}, nil
}

// ListNoticeAudienceUserIDs returns the active users a published notice targets.
func (r *AuthRepository) ListNoticeAudienceUserIDs(ctx context.Context, noticeID uint64) ([]uint64, error) {
	var ids []uint64
	err := r.withSession(ctx, func(q *sqlcstore.Queries) error {
		rows, err := q.ListNoticeAudienceUserIDs(ctx, int64(noticeID))
		if err != nil {
			return err
		}
		ids = make([]uint64, 0, len(rows))
		for _, id := range rows {
			if id > 0 {
				ids = append(ids, uint64(id))
			}
		}
		return nil
	})
	return ids, err
}

func notificationFromRow(id int64, userID uint64, channel, title, content, bizType, bizID string, readAt sql.NullTime, createdAt time.Time) Notification {
	return Notification{
		ID: uint64(id), UserID: userID, Channel: channel, Title: title,
		Content: content, BizType: bizType, BizID: bizID,
		Read: readAt.Valid, ReadAt: nullTimePtr(readAt), CreatedAt: createdAt,
	}
}
