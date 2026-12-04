// Package noticenotify pushes published notices to their audience when due.
package noticenotify

import (
	"context"
	"fmt"
	"time"

	"github.com/zeromicro/go-zero/core/logx"

	"dragz-admin/backend/internal/pkg/ctxkey"
	"dragz-admin/backend/internal/store"
)

// Pusher fans an event out to the given users inside one tenant (local sockets
// and/or Redis). The tenant is explicit because a socket belongs to exactly one
// tenant: the same user id in two tenants must not receive the same event.
type Pusher interface {
	Push(tenantID uint64, userIDs []uint64, payload any) error
	// PushTenant broadcasts to every socket of the tenant without an
	// audience list. Used for target_type='all' notices so delivery cost
	// stays O(connected sockets) at million-user scale.
	PushTenant(tenantID uint64, payload any) error
}

// DeliverOne pushes one published notice when its publish_at is due, then marks
// it notified. Future-dated notices are left for a later pass.
//
// Unread badges are updated client-side from the notice event itself; the old
// per-recipient UnreadMessageCounts loop (2 queries + 1 push per user) is gone,
// which was the dominant cost for large audiences.
func DeliverOne(ctx context.Context, repo *store.AuthRepository, push Pusher, notice store.Notice) (bool, error) {
	if push == nil || repo == nil {
		return false, nil
	}
	if notice.PublishAt != nil && notice.PublishAt.After(time.Now()) {
		return false, nil
	}
	if notice.TenantID == 0 {
		// Without a tenant the push would have to guess an audience, so the
		// notice is left un-notified rather than broadcast across tenants.
		return false, fmt.Errorf("notice %d has no tenant", notice.ID)
	}
	data := map[string]any{
		"id":            notice.ID,
		"title":         notice.Title,
		"content":       notice.Content,
		"noticeType":    notice.NoticeType,
		"priority":      notice.Priority,
		"isPinned":      notice.IsPinned,
		"publishAt":     notice.PublishAt,
		"publisherName": notice.PublisherName,
	}
	if notice.PublisherAvatarFileID != 0 {
		// Relative path: the client resolves it against its own origin.
		data["publisherAvatar"] = fmt.Sprintf("/api/system/files/%d/content", notice.PublisherAvatarFileID)
	}
	event := map[string]any{"type": "notice", "data": data}
	if notice.TargetType == "all" {
		// Broadcast: never expand the audience into user ids.
		if err := push.PushTenant(notice.TenantID, event); err != nil {
			return false, err
		}
		marked, err := repo.MarkNoticeNotified(ctx, notice.ID)
		if err != nil {
			return false, err
		}
		return marked, nil
	}
	ids, err := repo.ListNoticeAudienceUserIDs(ctx, notice.ID)
	if err != nil {
		return false, err
	}
	if len(ids) == 0 {
		// Still mark so empty audiences (e.g. deleted targets) do not retry forever.
		_, markErr := repo.MarkNoticeNotified(ctx, notice.ID)
		return false, markErr
	}
	if err := push.Push(notice.TenantID, ids, event); err != nil {
		return false, err
	}
	marked, err := repo.MarkNoticeNotified(ctx, notice.ID)
	if err != nil {
		return false, err
	}
	return marked, nil
}

// DeliverDue finds published notices whose publish_at has arrived and pushes them.
// The due list is platform-wide (RLS bypass); each push runs in that notice's tenant.
func DeliverDue(ctx context.Context, repo *store.AuthRepository, push Pusher, limit int) (int, error) {
	if limit <= 0 {
		limit = 50
	}
	items, err := repo.ListDueNoticesForNotify(ctxkey.WithRLSBypass(ctx, true), limit)
	if err != nil {
		return 0, err
	}
	delivered := 0
	for _, item := range items {
		tenantCtx := ctxkey.WithTenantID(ctxkey.WithRLSBypass(ctx, false), item.TenantID)
		ok, err := DeliverOne(tenantCtx, repo, push, item)
		if err != nil {
			logx.Errorf("deliver notice %d: %v", item.ID, err)
			continue
		}
		if ok {
			delivered++
		}
	}
	return delivered, nil
}
