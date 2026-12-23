package notice

import (
	"database/sql"
	"encoding/json"
	"errors"
	"net/http"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/zeromicro/go-zero/core/logx"

	"dragz-admin/backend/internal/app"
	"dragz-admin/backend/internal/auditlog"
	"dragz-admin/backend/internal/pkg/ctxkey"
	apierrors "dragz-admin/backend/internal/pkg/errors"
	"dragz-admin/backend/internal/store"
	"dragz-admin/backend/platform/httpx"
)

// systemPublicFileURL matches the core public content route
// (/api/system/files/:id/content) that the browser resolves against its origin.
func systemPublicFileURL(fileID uint64) string {
	return "/api/system/files/" + strconv.FormatUint(fileID, 10) + "/content"
}

// ---------------------------------------------------------------------------
// Notices
// ---------------------------------------------------------------------------

type saveNoticeRequest struct {
	Title      string          `json:"title"`
	NoticeType string          `json:"noticeType"`
	Priority   string          `json:"priority"`
	Content    string          `json:"content"`
	TargetType string          `json:"targetType"`
	TargetIDs  json.RawMessage `json:"targetIds"`
	IsPinned   bool            `json:"isPinned"`
	PublishAt  *time.Time      `json:"publishAt"`
}

func listNoticesHandler(ctx *app.Context) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		query := r.URL.Query()
		page, pageSize := httpx.QueryInt(query.Get("page"), 1), httpx.QueryInt(query.Get("pageSize"), 20)
		var createdFrom, createdTo *time.Time
		if value := strings.TrimSpace(query.Get("createdFrom")); value != "" {
			parsed, err := time.Parse(time.RFC3339, value)
			if err != nil {
				httpx.Fail(w, r, http.StatusBadRequest, 40001, "errors.bad_request")
				return
			}
			createdFrom = &parsed
		}
		if value := strings.TrimSpace(query.Get("createdTo")); value != "" {
			parsed, err := time.Parse(time.RFC3339, value)
			if err != nil {
				httpx.Fail(w, r, http.StatusBadRequest, 40001, "errors.bad_request")
				return
			}
			createdTo = &parsed
		}
		items, total, err := ctx.Auth.ListNotices(r.Context(), store.ListNoticesInput{
			Keyword: query.Get("keyword"), Status: query.Get("status"),
			NoticeType: query.Get("noticeType"), Priority: query.Get("priority"),
			CreatedFrom: createdFrom, CreatedTo: createdTo,
			Page: page, PageSize: pageSize,
		})
		if err != nil {
			httpx.Fail(w, r, http.StatusInternalServerError, 50000, "errors.notice_list_failed")
			return
		}
		httpx.OK(w, r, map[string]any{"items": items, "total": total, "page": page, "pageSize": pageSize})
	}
}

func getNoticeHandler(ctx *app.Context) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		id, valid := httpx.PathID(r)
		if !valid {
			httpx.Fail(w, r, http.StatusBadRequest, 40001, "errors.notice_id_invalid")
			return
		}
		readerID, _ := httpx.CurrentUserID(r.Context())
		item, err := ctx.Auth.NoticeDetail(r.Context(), id, readerID)
		if errors.Is(err, sql.ErrNoRows) {
			httpx.Fail(w, r, http.StatusNotFound, 40401, "errors.notice.not_found")
			return
		}
		if err != nil {
			httpx.Fail(w, r, http.StatusInternalServerError, 50000, "errors.notice_detail_failed")
			return
		}
		httpx.OK(w, r, item)
	}
}

func createNoticeHandler(ctx *app.Context) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var req saveNoticeRequest
		if !httpx.Decode(w, r, &req) || !validateNotice(ctx, w, r, req) {
			return
		}
		creatorID, _ := httpx.CurrentUserID(r.Context())
		input := noticeInput(req)
		id, err := ctx.Auth.CreateNotice(r.Context(), input, creatorID)
		if err != nil {
			httpx.Fail(w, r, http.StatusInternalServerError, 50000, "errors.notice_save_failed")
			return
		}
		auditlog.AnnotateChange(r, "create", "notice", strconv.FormatUint(id, 10), input.Title,
			nil, noticeAuditFromInput(input))
		httpx.OK(w, r, map[string]uint64{"id": id})
	}
}

func updateNoticeHandler(ctx *app.Context) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		id, valid := httpx.PathID(r)
		if !valid {
			httpx.Fail(w, r, http.StatusBadRequest, 40001, "errors.notice_id_invalid")
			return
		}
		var req saveNoticeRequest
		if !httpx.Decode(w, r, &req) || !validateNotice(ctx, w, r, req) {
			return
		}
		readerID, _ := httpx.CurrentUserID(r.Context())
		input := noticeInput(req)
		if current, err := ctx.Auth.NoticeDetail(r.Context(), id, readerID); err == nil {
			auditlog.AnnotateChange(r, "update", "notice", strconv.FormatUint(id, 10), current.Title,
				noticeAuditFromDetail(current), noticeAuditFromInput(input))
		}
		if err := ctx.Auth.UpdateNotice(r.Context(), id, input); err != nil {
			writeNoticeError(w, r, err)
			return
		}
		httpx.OK(w, r, map[string]bool{"success": true})
	}
}

func publishNoticeHandler(ctx *app.Context) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		id, valid := httpx.PathID(r)
		if !valid {
			httpx.Fail(w, r, http.StatusBadRequest, 40001, "errors.notice_id_invalid")
			return
		}
		publisherID, _ := httpx.CurrentUserID(r.Context())
		current, err := ctx.Auth.NoticeDetail(r.Context(), id, publisherID)
		if err != nil {
			writeNoticeError(w, r, err)
			return
		}
		auditlog.AnnotateChange(r, "publish", "notice", strconv.FormatUint(id, 10), current.Title,
			map[string]any{"status": current.Status},
			map[string]any{"status": store.NoticeStatusPublished},
		)
		if !validateNoticeAudience(ctx, w, r, normalizeNoticeType(current.NoticeType), current.TargetType, current.TargetIDs) {
			return
		}
		if err := ctx.Auth.PublishNotice(r.Context(), id, publisherID); err != nil {
			writeNoticeError(w, r, err)
			return
		}
		notifyNoticePublished(ctx, r, id, publisherID)
		httpx.OK(w, r, map[string]bool{"success": true})
	}
}

func revokeNoticeHandler(ctx *app.Context) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		id, valid := httpx.PathID(r)
		if !valid {
			httpx.Fail(w, r, http.StatusBadRequest, 40001, "errors.notice_id_invalid")
			return
		}
		window, err := ctx.Auth.NoticeRevokeWindowMinutes(r.Context())
		if err != nil {
			httpx.Fail(w, r, http.StatusInternalServerError, 50000, "errors.notice.failed")
			return
		}
		// Detail is fetched once while the notice is still published: it feeds
		// both the revoke-window check and the broadcast decision below.
		publisherID, _ := httpx.CurrentUserID(r.Context())
		detail, err := ctx.Auth.NoticeDetail(r.Context(), id, publisherID)
		if err != nil {
			writeNoticeError(w, r, err)
			return
		}
		if window > 0 && detail.PublishAt != nil && time.Since(*detail.PublishAt) > time.Duration(window)*time.Minute {
			writeNoticeError(w, r, store.ErrNoticeRevokeExpired)
			return
		}
		auditlog.AnnotateChange(r, "revoke", "notice", strconv.FormatUint(id, 10), detail.Title,
			map[string]any{"status": detail.Status},
			map[string]any{"status": store.NoticeStatusRevoked},
		)
		// Resolve audience before revoking (the audience query needs status
		// 'published'). Broadcast notices skip audience expansion entirely:
		// the revoke event is tenant-scoped.
		isBroadcast := detail.TargetType == "all"
		var audienceIDs []uint64
		var audienceErr error
		if !isBroadcast {
			audienceIDs, audienceErr = ctx.Auth.ListNoticeAudienceUserIDs(r.Context(), id)
		}
		if err := ctx.Auth.RevokeNotice(r.Context(), id); err != nil {
			writeNoticeError(w, r, err)
			return
		}
		switch {
		case isBroadcast:
			notifyNoticeRevoked(ctx, r, id, true, nil)
		case audienceErr != nil:
			logx.Errorf("notice %d audience before revoke: %v", id, audienceErr)
		default:
			notifyNoticeRevoked(ctx, r, id, false, audienceIDs)
		}
		httpx.OK(w, r, map[string]bool{"success": true})
	}
}

func deleteNoticeHandler(ctx *app.Context) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		id, valid := httpx.PathID(r)
		if !valid {
			httpx.Fail(w, r, http.StatusBadRequest, 40001, "errors.notice_id_invalid")
			return
		}
		readerID, _ := httpx.CurrentUserID(r.Context())
		if current, err := ctx.Auth.NoticeDetail(r.Context(), id, readerID); err == nil {
			auditlog.AnnotateChange(r, "delete", "notice", strconv.FormatUint(id, 10), current.Title,
				noticeAuditFromDetail(current), nil)
		}
		if err := ctx.Auth.DeleteNotice(r.Context(), id); err != nil {
			writeNoticeError(w, r, err)
			return
		}
		httpx.OK(w, r, map[string]bool{"success": true})
	}
}

func listMyNoticesHandler(ctx *app.Context) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		userID, _ := httpx.CurrentUserID(r.Context())
		query := r.URL.Query()
		page, pageSize := httpx.QueryInt(query.Get("page"), 1), httpx.QueryInt(query.Get("pageSize"), 20)
		items, total, err := ctx.Auth.ListMyNotices(r.Context(), userID, query.Get("unreadOnly") == "true", page, pageSize)
		if err != nil {
			httpx.Fail(w, r, http.StatusInternalServerError, 50000, "errors.notice_inbox_failed")
			return
		}
		for i := range items {
			if items[i].PublisherAvatarFileID != 0 {
				items[i].PublisherAvatar = systemPublicFileURL(items[i].PublisherAvatarFileID)
			}
		}
		httpx.OK(w, r, map[string]any{"items": items, "total": total, "page": page, "pageSize": pageSize})
	}
}

func markNoticeReadHandler(ctx *app.Context) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		id, valid := httpx.PathID(r)
		if !valid {
			httpx.Fail(w, r, http.StatusBadRequest, 40001, "errors.notice_id_invalid")
			return
		}
		userID, _ := httpx.CurrentUserID(r.Context())
		if _, err := ctx.Auth.MyNoticeDetail(r.Context(), id, userID); err != nil {
			httpx.Fail(w, r, http.StatusNotFound, 40401, "errors.notice_message_not_found")
			return
		}
		if err := ctx.Auth.MarkNoticeRead(r.Context(), id, userID); err != nil {
			httpx.Fail(w, r, http.StatusInternalServerError, 50000, "errors.notice_mark_read_failed")
			return
		}
		httpx.OK(w, r, map[string]bool{"success": true})
	}
}

func getMyNoticeHandler(ctx *app.Context) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		id, valid := httpx.PathID(r)
		if !valid {
			httpx.Fail(w, r, http.StatusBadRequest, 40001, "errors.notice_id_invalid")
			return
		}
		userID, _ := httpx.CurrentUserID(r.Context())
		item, err := ctx.Auth.MyNoticeDetail(r.Context(), id, userID)
		if errors.Is(err, sql.ErrNoRows) {
			httpx.Fail(w, r, http.StatusNotFound, 40401, "errors.notice_message_not_found")
			return
		}
		if err != nil {
			httpx.Fail(w, r, http.StatusInternalServerError, 50000, "errors.notice_message_detail_failed")
			return
		}
		httpx.OK(w, r, item)
	}
}

// noticeTargetOption is the minimal row the "投放对象" picker needs. ParentID is
// only set for departments, so the picker can draw them as a tree.
type noticeTargetOption struct {
	ID       uint64 `json:"id"`
	Label    string `json:"label"`
	ParentID uint64 `json:"parentId,omitempty"`
}

// listNoticeTargetsHandler serves the notice audience picker. It is gated by
// the notice permission alone, so a tenant administrator who may publish
// notices does not also need user, department or role management access just to
// fill in the audience.
func listNoticeTargetsHandler(ctx *app.Context) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		query := r.URL.Query()
		targetType := strings.TrimSpace(query.Get("targetType"))
		keyword := strings.TrimSpace(query.Get("keyword"))
		// A disabled department or role must not be offered as a notice
		// audience: the delivery job only notifies live members.
		enabledOnly := true
		items := make([]noticeTargetOption, 0, 50)
		switch targetType {
		case "user":
			// The whole tenant, not a page of the user list: the picker has to
			// offer every colleague, the tenant super administrator included.
			rows, err := ctx.Auth.ListNoticeTargetUsers(r.Context(), keyword)
			if err != nil {
				httpx.Fail(w, r, http.StatusInternalServerError, 50000, "errors.notice_list_failed")
				return
			}
			for _, row := range rows {
				label := strings.TrimSpace(row.Nickname)
				if label == "" {
					label = row.Username
				}
				if label == "" {
					label = strconv.FormatUint(row.ID, 10)
				}
				items = append(items, noticeTargetOption{ID: row.ID, Label: label})
			}
		case "department":
			// The audience picker is deliberately not data-scoped: an author
			// with a narrow scope may still address any department in the
			// tenant. Same decision as ListNoticeTargetUsers, and the reason
			// the nil scope is explicit here rather than forgotten.
			//
			// Load every department (no status filter), then offer only the
			// enabled ones. An enabled department under a disabled ancestor is
			// re-parented to its nearest enabled ancestor (or the root), so the
			// tree select does not orphan it under a node the picker dropped.
			rows, err := ctx.Auth.ListDepartments(r.Context(), "", nil, nil)
			if err != nil {
				httpx.Fail(w, r, http.StatusInternalServerError, 50000, "errors.notice_list_failed")
				return
			}
			enabledByID := make(map[uint64]bool, len(rows))
			parentByID := make(map[uint64]uint64, len(rows))
			for _, row := range rows {
				enabledByID[row.ID] = row.Enabled
				parentByID[row.ID] = row.ParentID
			}
			needle := strings.ToLower(strings.TrimSpace(keyword))
			for _, row := range rows {
				if !enabledByID[row.ID] {
					continue
				}
				if needle != "" &&
					!strings.Contains(strings.ToLower(row.Name), needle) &&
					!strings.Contains(strings.ToLower(row.Code), needle) {
					continue
				}
				parent := row.ParentID
				// Walk up to the nearest enabled ancestor; bounded walk guards
				// against a corrupted ancestors chain.
				for step := 0; parent != 0 && !enabledByID[parent] && step < len(rows); step++ {
					parent = parentByID[parent]
				}
				if parent != 0 && !enabledByID[parent] {
					parent = 0
				}
				label := strings.TrimSpace(row.Name)
				if label == "" {
					label = strconv.FormatUint(row.ID, 10)
				}
				items = append(items, noticeTargetOption{ID: row.ID, Label: label, ParentID: parent})
			}
		case "role":
			rows, err := ctx.Auth.ListRoles(r.Context(), keyword, &enabledOnly)
			if err != nil {
				httpx.Fail(w, r, http.StatusInternalServerError, 50000, "errors.notice_list_failed")
				return
			}
			for _, row := range rows {
				label := strings.TrimSpace(row.Name)
				if label == "" {
					label = row.Code
				}
				if label == "" {
					label = strconv.FormatUint(row.ID, 10)
				}
				items = append(items, noticeTargetOption{ID: row.ID, Label: label})
			}
		default:
			httpx.Fail(w, r, http.StatusBadRequest, 40001, "errors.validation")
			return
		}
		httpx.OK(w, r, map[string]any{"items": items})
	}
}

func normalizeNoticeType(raw string) string {
	switch strings.TrimSpace(raw) {
	case "notification":
		return "notification"
	case "announcement", "notice", "":
		return "announcement"
	default:
		return ""
	}
}

// maxRichTextContentBytes caps rich-text bodies at the server edge (AUDIT
// NOTICE-LEN-001): the column is TEXT and the editor constrains its own UI,
// but a direct API call could otherwise park arbitrarily large payloads.
const maxRichTextContentBytes = 1 << 20 // 1 MiB

func validateNotice(ctx *app.Context, w http.ResponseWriter, r *http.Request, req saveNoticeRequest) bool {
	if strings.TrimSpace(req.Title) == "" || len(req.Title) > 255 || strings.TrimSpace(req.Content) == "" {
		httpx.Fail(w, r, http.StatusBadRequest, 40001, "errors.notice_fields_invalid")
		return false
	}
	if len(req.Content) > maxRichTextContentBytes {
		httpx.Fail(w, r, http.StatusBadRequest, 40001, "errors.notice_content_too_long")
		return false
	}
	if normalizeNoticeType(req.NoticeType) == "" {
		httpx.Fail(w, r, http.StatusBadRequest, 40001, "errors.notice_type_invalid")
		return false
	}
	switch req.Priority {
	case "normal", "important", "urgent":
	default:
		httpx.Fail(w, r, http.StatusBadRequest, 40001, "errors.notice_priority_invalid")
		return false
	}
	// publishAt is a scheduled publish time, never a backdated one: a notice
	// saved with a past time would be visible to recipients immediately.
	if req.PublishAt != nil && !req.PublishAt.After(time.Now()) {
		httpx.Fail(w, r, http.StatusBadRequest, 40001, "errors.notice_publish_at_invalid")
		return false
	}
	return validateNoticeAudience(ctx, w, r, normalizeNoticeType(req.NoticeType), req.TargetType, req.TargetIDs)
}

// validateNoticeAudience is shared by save and publish: a draft may outlive the
// users, departments or roles it addressed. Publishing must re-check the saved
// ids so the audience cannot shrink silently between the two requests.
func validateNoticeAudience(
	ctx *app.Context,
	w http.ResponseWriter,
	r *http.Request,
	noticeType string,
	targetType string,
	rawIDs json.RawMessage,
) bool {
	if noticeType == "announcement" || targetType == "all" {
		return true
	}
	switch targetType {
	case "user", "department", "role":
		if len(rawIDs) == 0 || !json.Valid(rawIDs) || string(rawIDs) == "[]" || string(rawIDs) == "null" {
			httpx.Fail(w, r, http.StatusBadRequest, 40001, "errors.notice_targets_required")
			return false
		}
		var targetIDs []uint64
		if err := json.Unmarshal(rawIDs, &targetIDs); err != nil {
			httpx.Fail(w, r, http.StatusBadRequest, 40001, "errors.notice_targets_invalid")
			return false
		}
		liveIDs := make([]uint64, 0, len(targetIDs))
		for _, id := range targetIDs {
			if id > 0 {
				liveIDs = append(liveIDs, id)
			}
		}
		if len(liveIDs) == 0 {
			httpx.Fail(w, r, http.StatusBadRequest, 40001, "errors.notice_targets_required")
			return false
		}
		// A direct API call may name a target the picker no longer offers.
		// Refuse it here so the saved audience cannot silently shrink later.
		if err := ctx.Auth.ValidateNoticeTargets(r.Context(), targetType, liveIDs); err != nil {
			if errors.Is(err, store.ErrNoticeTargetInvalid) {
				httpx.Fail(w, r, http.StatusBadRequest, 40001, "errors.notice_targets_invalid")
				return false
			}
			httpx.Fail(w, r, http.StatusInternalServerError, 50000, "errors.notice_list_failed")
			return false
		}
		return true
	default:
		httpx.Fail(w, r, http.StatusBadRequest, 40001, "errors.notice_scope_invalid")
		return false
	}
}

func noticeInput(req saveNoticeRequest) store.SaveNoticeInput {
	noticeType := normalizeNoticeType(req.NoticeType)
	targetType := "all"
	targetIDs := json.RawMessage("[]")
	if noticeType == "notification" {
		targetType = req.TargetType
		if len(req.TargetIDs) > 0 && json.Valid(req.TargetIDs) {
			targetIDs = req.TargetIDs
		}
	}
	return store.SaveNoticeInput{
		Title:      strings.TrimSpace(req.Title),
		NoticeType: noticeType,
		Priority:   req.Priority,
		Content:    req.Content,
		TargetType: targetType,
		TargetIDs:  targetIDs,
		IsPinned:   req.IsPinned,
		PublishAt:  req.PublishAt,
	}
}

func noticeAuditFromDetail(item store.Notice) map[string]any {
	return map[string]any{
		"title":      item.Title,
		"noticeType": item.NoticeType,
		"priority":   item.Priority,
		"content":    item.Content,
		"targetType": item.TargetType,
		"status":     item.Status,
		"isPinned":   item.IsPinned,
	}
}

func noticeAuditFromInput(input store.SaveNoticeInput) map[string]any {
	return map[string]any{
		"title":      input.Title,
		"noticeType": input.NoticeType,
		"priority":   input.Priority,
		"content":    input.Content,
		"targetType": input.TargetType,
		"isPinned":   input.IsPinned,
	}
}

func writeNoticeError(w http.ResponseWriter, r *http.Request, err error) {
	httpx.FailHTTP(w, r, apierrors.MapNotice(err))
}

// ---------------------------------------------------------------------------
// Inbox notifications
// ---------------------------------------------------------------------------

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
		userID, _ := httpx.CurrentUserID(r.Context())
		query := r.URL.Query()
		page, pageSize := httpx.QueryInt(query.Get("page"), 1), httpx.QueryInt(query.Get("pageSize"), 20)
		items, total, err := ctx.Auth.ListMyNotifications(r.Context(), userID, query.Get("unreadOnly") == "true", query.Get("channel"), page, pageSize)
		if err != nil {
			httpx.Fail(w, r, http.StatusInternalServerError, 50000, "errors.notification_list_failed")
			return
		}
		for i := range items {
			items[i].Title = httpx.LocalizedStored(r, items[i].Title)
			items[i].Content = httpx.LocalizedStored(r, items[i].Content)
		}
		httpx.OK(w, r, map[string]any{"items": items, "total": total, "page": page, "pageSize": pageSize})
	}
}

func markNotificationReadHandler(ctx *app.Context) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		id, valid := httpx.PathID(r)
		if !valid {
			httpx.Fail(w, r, http.StatusBadRequest, 40001, "errors.notification_id_invalid")
			return
		}
		userID, _ := httpx.CurrentUserID(r.Context())
		if err := ctx.Auth.MarkNotificationRead(r.Context(), id, userID); err != nil {
			if errors.Is(err, sql.ErrNoRows) {
				httpx.Fail(w, r, http.StatusNotFound, 40401, "errors.notification_not_found")
				return
			}
			httpx.Fail(w, r, http.StatusInternalServerError, 50000, "errors.notification_mark_read_failed")
			return
		}
		httpx.OK(w, r, map[string]bool{"success": true})
		pushUnread(ctx, r, userID)
	}
}

func markAllNotificationsReadHandler(ctx *app.Context) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		userID, _ := httpx.CurrentUserID(r.Context())
		channel := strings.TrimSpace(r.URL.Query().Get("channel"))
		if channel != "" && !validNotifyChannel(channel) {
			httpx.Fail(w, r, http.StatusBadRequest, 40001, "errors.notification_channel_invalid")
			return
		}
		if err := ctx.Auth.MarkAllNotificationsRead(r.Context(), userID, channel); err != nil {
			httpx.Fail(w, r, http.StatusInternalServerError, 50000, "errors.notification_read_all_failed")
			return
		}
		httpx.OK(w, r, map[string]bool{"success": true})
		pushUnread(ctx, r, userID)
	}
}

func testNotificationHandler(ctx *app.Context) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var req testNotificationRequest
		if !httpx.Decode(w, r, &req) {
			return
		}
		req.Channel = strings.TrimSpace(req.Channel)
		if !validNotifyChannel(req.Channel) {
			httpx.Fail(w, r, http.StatusBadRequest, 40001, "errors.notification_channel_invalid")
			return
		}
		title := strings.TrimSpace(req.Title)
		if title == "" || len(title) > 255 {
			httpx.Fail(w, r, http.StatusBadRequest, 40001, "errors.notification_fields_invalid")
			return
		}
		if len(req.Content) > maxRichTextContentBytes {
			httpx.Fail(w, r, http.StatusBadRequest, 40001, "errors.notification_fields_invalid")
			return
		}
		userID := req.UserID
		if userID == 0 {
			userID, _ = httpx.CurrentUserID(r.Context())
		}
		if userID == 0 {
			httpx.Fail(w, r, http.StatusBadRequest, 40001, "errors.notification_fields_invalid")
			return
		}
		item, created, err := ctx.Auth.CreateUserNotification(r.Context(), store.SaveNotificationInput{
			UserID: userID, Channel: req.Channel, Title: title, Content: req.Content,
			BizType: strings.TrimSpace(req.BizType), BizID: strings.TrimSpace(req.BizID),
		})
		if err != nil {
			httpx.Fail(w, r, http.StatusInternalServerError, 50000, "errors.notification_test_failed")
			return
		}
		if created {
			pushEvent(ctx, r, []uint64{userID}, map[string]any{"type": "notification", "data": item})
			pushUnread(ctx, r, userID)
		}
		httpx.OK(w, r, map[string]any{"id": item.ID, "created": created})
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
	if _, err := deliverOne(r.Context(), ctx.Auth, ctx.WS, item); err != nil {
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
