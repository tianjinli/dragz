package httpapi

import (
	"database/sql"
	"errors"
	"net/http"
	"regexp"
	"strings"

	"github.com/zeromicro/go-zero/core/logx"

	"dragz-admin/backend/internal/app"
	"dragz-admin/backend/internal/noticenotify"
	"dragz-admin/backend/internal/pkg/ctxkey"
	"dragz-admin/backend/internal/store"
)

var notifyChannelPattern = regexp.MustCompile(`^[A-Za-z][A-Za-z0-9_-]{0,31}$`)

type testNotificationRequest struct {
	UserID  uint64 `json:"userId"`
	Channel string `json:"channel"`
	Title   string `json:"title"`
	Content string `json:"content"`
	BizType string `json:"bizType"`
	BizID   string `json:"bizId"`
}

func listMyNotificationsHandler(ctx *app.Context) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		userID, _ := currentUserID(r.Context())
		query := r.URL.Query()
		page, pageSize := queryInt(query.Get("page"), 1), queryInt(query.Get("pageSize"), 20)
		items, total, err := ctx.Auth.ListMyNotifications(r.Context(), userID, query.Get("unreadOnly") == "true", query.Get("channel"), page, pageSize)
		if err != nil {
			fail(w, r, http.StatusInternalServerError, 50000, "errors.notification_list_failed")
			return
		}
		for i := range items {
			items[i].Title = localizedStored(r, items[i].Title)
			items[i].Content = localizedStored(r, items[i].Content)
		}
		ok(w, r, map[string]any{"items": items, "total": total, "page": page, "pageSize": pageSize})
	}
}

func markNotificationReadHandler(ctx *app.Context) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		id, valid := pathID(r)
		if !valid {
			fail(w, r, http.StatusBadRequest, 40001, "errors.notification_id_invalid")
			return
		}
		userID, _ := currentUserID(r.Context())
		if err := ctx.Auth.MarkNotificationRead(r.Context(), id, userID); err != nil {
			if errors.Is(err, sql.ErrNoRows) {
				fail(w, r, http.StatusNotFound, 40401, "errors.notification_not_found")
				return
			}
			fail(w, r, http.StatusInternalServerError, 50000, "errors.notification_mark_read_failed")
			return
		}
		ok(w, r, map[string]bool{"success": true})
		pushUnread(ctx, r, userID)
	}
}

func markAllNotificationsReadHandler(ctx *app.Context) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		userID, _ := currentUserID(r.Context())
		channel := strings.TrimSpace(r.URL.Query().Get("channel"))
		if channel != "" && !validNotifyChannel(channel) {
			fail(w, r, http.StatusBadRequest, 40001, "errors.notification_channel_invalid")
			return
		}
		if err := ctx.Auth.MarkAllNotificationsRead(r.Context(), userID, channel); err != nil {
			fail(w, r, http.StatusInternalServerError, 50000, "errors.notification_read_all_failed")
			return
		}
		ok(w, r, map[string]bool{"success": true})
		pushUnread(ctx, r, userID)
	}
}

func testNotificationHandler(ctx *app.Context) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var req testNotificationRequest
		if !decode(w, r, &req) {
			return
		}
		req.Channel = strings.TrimSpace(req.Channel)
		if !validNotifyChannel(req.Channel) {
			fail(w, r, http.StatusBadRequest, 40001, "errors.notification_channel_invalid")
			return
		}
		title := strings.TrimSpace(req.Title)
		if title == "" || len(title) > 255 {
			fail(w, r, http.StatusBadRequest, 40001, "errors.notification_fields_invalid")
			return
		}
		if len(req.Content) > maxRichTextContentBytes {
			fail(w, r, http.StatusBadRequest, 40001, "errors.notification_fields_invalid")
			return
		}
		userID := req.UserID
		if userID == 0 {
			userID, _ = currentUserID(r.Context())
		}
		if userID == 0 {
			fail(w, r, http.StatusBadRequest, 40001, "errors.notification_fields_invalid")
			return
		}
		item, created, err := ctx.Auth.CreateUserNotification(r.Context(), store.SaveNotificationInput{
			UserID: userID, Channel: req.Channel, Title: title, Content: req.Content,
			BizType: strings.TrimSpace(req.BizType), BizID: strings.TrimSpace(req.BizID),
		})
		if err != nil {
			fail(w, r, http.StatusInternalServerError, 50000, "errors.notification_test_failed")
			return
		}
		if created {
			pushEvent(ctx, r, []uint64{userID}, map[string]any{"type": "notification", "data": item})
			pushUnread(ctx, r, userID)
		}
		ok(w, r, map[string]any{"id": item.ID, "created": created})
	}
}

func notifyNoticePublished(ctx *app.Context, r *http.Request, noticeID, publisherID uint64) {
	if ctx.WS == nil {
		return
	}
	item, err := ctx.Auth.NoticeDetail(r.Context(), noticeID, publisherID)
	if err != nil {
		logx.Errorf("notice %d detail: %v", noticeID, err)
		return
	}
	// GetNoticeDetail predates the tenant-scoped push and returns no tenant;
	// the publisher's request tenant is the notice's tenant under RLS.
	if item.TenantID == 0 {
		tenantID, _ := ctxkey.TenantIDFrom(r.Context())
		item.TenantID = tenantID
	}
	if _, err := noticenotify.DeliverOne(r.Context(), ctx.Auth, ctx.WS, item); err != nil {
		logx.Errorf("notice %d deliver: %v", noticeID, err)
	}
}

// notifyNoticeRevoked sync-deletes a revoked notice from client inboxes. For
// broadcast notices it pushes a tenant-scoped envelope instead of an audience
// list, so revoke cost stays O(connected sockets) at large audiences. The
// targeted branch sends one batched push without per-user unread counts
// (NOTICE-REV-001): clients already reconcile the badge from the event and
// their periodic refresh, mirroring the publish path.
func notifyNoticeRevoked(ctx *app.Context, r *http.Request, noticeID uint64, broadcast bool, audienceIDs []uint64) {
	if ctx.WS == nil {
		return
	}
	event := map[string]any{
		"type": "notice_revoked",
		"data": map[string]any{"id": noticeID},
	}
	if broadcast {
		tenantID, _ := ctxkey.TenantIDFrom(r.Context())
		if tenantID == 0 {
			logx.Errorf("notice revoke broadcast skipped: no tenant on request")
			return
		}
		if err := ctx.WS.PushTenant(tenantID, event); err != nil {
			logx.Errorf("notice revoke broadcast: %v", err)
		}
		return
	}
	if len(audienceIDs) == 0 {
		return
	}
	pushEvent(ctx, r, audienceIDs, event)
}

func pushUnread(ctx *app.Context, r *http.Request, userIDs ...uint64) {
	if ctx.WS == nil {
		return
	}
	for _, userID := range userIDs {
		counts, err := ctx.Auth.UnreadMessageCounts(r.Context(), userID)
		if err != nil {
			logx.Errorf("unread counts for %d: %v", userID, err)
			continue
		}
		pushEvent(ctx, r, []uint64{userID}, map[string]any{"type": "unread", "data": counts})
	}
}

// pushEvent delivers a realtime event inside the request's tenant. The tenant
// comes from ctx rather than from the caller so no handler can accidentally
// address another tenant's sockets.
func pushEvent(ctx *app.Context, r *http.Request, userIDs []uint64, payload any) {
	if ctx == nil || ctx.WS == nil || len(userIDs) == 0 {
		return
	}
	tenantID, _ := ctxkey.TenantIDFrom(r.Context())
	if tenantID == 0 {
		logx.Errorf("notification push skipped: no tenant on request")
		return
	}
	if err := ctx.WS.Push(tenantID, userIDs, payload); err != nil {
		logx.Errorf("notification push: %v", err)
	}
}

func validNotifyChannel(channel string) bool {
	return notifyChannelPattern.MatchString(channel)
}
