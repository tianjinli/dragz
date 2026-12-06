package httpapi

import (
	"database/sql"
	"encoding/json"
	"errors"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/zeromicro/go-zero/core/logx"

	"dragz-admin/backend/internal/app"
	"dragz-admin/backend/internal/pkg/ctxkey"
	apierrors "dragz-admin/backend/internal/pkg/errors"
	"dragz-admin/backend/internal/store"
)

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
		page, pageSize := queryInt(query.Get("page"), 1), queryInt(query.Get("pageSize"), 20)
		var createdFrom, createdTo *time.Time
		if value := strings.TrimSpace(query.Get("createdFrom")); value != "" {
			parsed, err := time.Parse(time.RFC3339, value)
			if err != nil {
				fail(w, r, http.StatusBadRequest, 40001, "errors.bad_request")
				return
			}
			createdFrom = &parsed
		}
		if value := strings.TrimSpace(query.Get("createdTo")); value != "" {
			parsed, err := time.Parse(time.RFC3339, value)
			if err != nil {
				fail(w, r, http.StatusBadRequest, 40001, "errors.bad_request")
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
			fail(w, r, http.StatusInternalServerError, 50000, "errors.notice_list_failed")
			return
		}
		ok(w, r, map[string]any{"items": items, "total": total, "page": page, "pageSize": pageSize})
	}
}

func getNoticeHandler(ctx *app.Context) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		id, valid := pathID(r)
		if !valid {
			fail(w, r, http.StatusBadRequest, 40001, "errors.notice_id_invalid")
			return
		}
		readerID, _ := currentUserID(r.Context())
		item, err := ctx.Auth.NoticeDetail(r.Context(), id, readerID)
		if errors.Is(err, sql.ErrNoRows) {
			fail(w, r, http.StatusNotFound, 40401, "errors.notice.not_found")
			return
		}
		if err != nil {
			fail(w, r, http.StatusInternalServerError, 50000, "errors.notice_detail_failed")
			return
		}
		ok(w, r, item)
	}
}

func createNoticeHandler(ctx *app.Context) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var req saveNoticeRequest
		if !decode(w, r, &req) || !validateNotice(w, r, req) {
			return
		}
		creatorID, _ := currentUserID(r.Context())
		input := noticeInput(req)
		id, err := ctx.Auth.CreateNotice(r.Context(), input, creatorID)
		if err != nil {
			fail(w, r, http.StatusInternalServerError, 50000, "errors.notice_save_failed")
			return
		}
		annotateAuditChange(r, "create", "notice", strconv.FormatUint(id, 10), input.Title,
			nil, noticeAuditFromInput(input))
		ok(w, r, map[string]uint64{"id": id})
	}
}

func updateNoticeHandler(ctx *app.Context) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		id, valid := pathID(r)
		if !valid {
			fail(w, r, http.StatusBadRequest, 40001, "errors.notice_id_invalid")
			return
		}
		var req saveNoticeRequest
		if !decode(w, r, &req) || !validateNotice(w, r, req) {
			return
		}
		readerID, _ := currentUserID(r.Context())
		input := noticeInput(req)
		if current, err := ctx.Auth.NoticeDetail(r.Context(), id, readerID); err == nil {
			annotateAuditChange(r, "update", "notice", strconv.FormatUint(id, 10), current.Title,
				noticeAuditFromDetail(current), noticeAuditFromInput(input))
		}
		if err := ctx.Auth.UpdateNotice(r.Context(), id, input); err != nil {
			writeNoticeError(w, r, err)
			return
		}
		ok(w, r, map[string]bool{"success": true})
	}
}

func publishNoticeHandler(ctx *app.Context) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		id, valid := pathID(r)
		if !valid {
			fail(w, r, http.StatusBadRequest, 40001, "errors.notice_id_invalid")
			return
		}
		publisherID, _ := currentUserID(r.Context())
		tenantID, _ := ctxkey.TenantIDFrom(r.Context())
		if current, err := ctx.Auth.NoticeDetail(r.Context(), id, publisherID); err == nil {
			annotateAuditChange(r, "publish", "notice", strconv.FormatUint(id, 10), current.Title,
				map[string]any{"status": current.Status},
				map[string]any{"status": "published"},
			)
		}
		body, _ := json.Marshal(map[string]any{"noticeId": id, "publishedBy": publisherID})
		if err := ctx.Auth.PublishNoticeWithOutbox(r.Context(), id, publisherID, tenantID, "notice.published", body); err != nil {
			writeNoticeError(w, r, err)
			return
		}
		notifyNoticePublished(ctx, r, id, publisherID)
		ok(w, r, map[string]bool{"success": true})
	}
}

func revokeNoticeHandler(ctx *app.Context) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		id, valid := pathID(r)
		if !valid {
			fail(w, r, http.StatusBadRequest, 40001, "errors.notice_id_invalid")
			return
		}
		window, err := ctx.Auth.NoticeRevokeWindowMinutes(r.Context())
		if err != nil {
			fail(w, r, http.StatusInternalServerError, 50000, "errors.notice.failed")
			return
		}
		// Detail is fetched once while the notice is still published: it feeds
		// both the revoke-window check and the broadcast decision below.
		publisherID, _ := currentUserID(r.Context())
		detail, err := ctx.Auth.NoticeDetail(r.Context(), id, publisherID)
		if err != nil {
			writeNoticeError(w, r, err)
			return
		}
		if window > 0 && detail.PublishAt != nil && time.Since(*detail.PublishAt) > time.Duration(window)*time.Minute {
			writeNoticeError(w, r, store.ErrNoticeRevokeExpired)
			return
		}
		annotateAuditChange(r, "revoke", "notice", strconv.FormatUint(id, 10), detail.Title,
			map[string]any{"status": detail.Status},
			map[string]any{"status": "revoked"},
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
		ok(w, r, map[string]bool{"success": true})
	}
}

func deleteNoticeHandler(ctx *app.Context) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		id, valid := pathID(r)
		if !valid {
			fail(w, r, http.StatusBadRequest, 40001, "errors.notice_id_invalid")
			return
		}
		readerID, _ := currentUserID(r.Context())
		if current, err := ctx.Auth.NoticeDetail(r.Context(), id, readerID); err == nil {
			annotateAuditChange(r, "delete", "notice", strconv.FormatUint(id, 10), current.Title,
				noticeAuditFromDetail(current), nil)
		}
		if err := ctx.Auth.DeleteNotice(r.Context(), id); err != nil {
			writeNoticeError(w, r, err)
			return
		}
		ok(w, r, map[string]bool{"success": true})
	}
}

func listMyNoticesHandler(ctx *app.Context) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		userID, _ := currentUserID(r.Context())
		query := r.URL.Query()
		page, pageSize := queryInt(query.Get("page"), 1), queryInt(query.Get("pageSize"), 20)
		items, total, err := ctx.Auth.ListMyNotices(r.Context(), userID, query.Get("unreadOnly") == "true", page, pageSize)
		if err != nil {
			fail(w, r, http.StatusInternalServerError, 50000, "errors.notice_inbox_failed")
			return
		}
		for i := range items {
			if items[i].PublisherAvatarFileID != 0 {
				items[i].PublisherAvatar = systemPublicFileURL(r, items[i].PublisherAvatarFileID)
			}
		}
		ok(w, r, map[string]any{"items": items, "total": total, "page": page, "pageSize": pageSize})
	}
}

func markNoticeReadHandler(ctx *app.Context) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		id, valid := pathID(r)
		if !valid {
			fail(w, r, http.StatusBadRequest, 40001, "errors.notice_id_invalid")
			return
		}
		userID, _ := currentUserID(r.Context())
		if _, err := ctx.Auth.MyNoticeDetail(r.Context(), id, userID); err != nil {
			fail(w, r, http.StatusNotFound, 40401, "errors.notice_message_not_found")
			return
		}
		if err := ctx.Auth.MarkNoticeRead(r.Context(), id, userID); err != nil {
			fail(w, r, http.StatusInternalServerError, 50000, "errors.notice_mark_read_failed")
			return
		}
		ok(w, r, map[string]bool{"success": true})
	}
}

func getMyNoticeHandler(ctx *app.Context) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		id, valid := pathID(r)
		if !valid {
			fail(w, r, http.StatusBadRequest, 40001, "errors.notice_id_invalid")
			return
		}
		userID, _ := currentUserID(r.Context())
		item, err := ctx.Auth.MyNoticeDetail(r.Context(), id, userID)
		if errors.Is(err, sql.ErrNoRows) {
			fail(w, r, http.StatusNotFound, 40401, "errors.notice_message_not_found")
			return
		}
		if err != nil {
			fail(w, r, http.StatusInternalServerError, 50000, "errors.notice_message_detail_failed")
			return
		}
		ok(w, r, item)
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
		items := make([]noticeTargetOption, 0, 50)
		switch targetType {
		case "user":
			// The whole tenant, not a page of the user list: the picker has to
			// offer every colleague, the tenant super administrator included.
			rows, err := ctx.Auth.ListNoticeTargetUsers(r.Context(), keyword)
			if err != nil {
				fail(w, r, http.StatusInternalServerError, 50000, "errors.notice_list_failed")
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
			rows, err := ctx.Auth.ListDepartments(r.Context(), keyword, nil)
			if err != nil {
				fail(w, r, http.StatusInternalServerError, 50000, "errors.notice_list_failed")
				return
			}
			for _, row := range rows {
				label := strings.TrimSpace(row.Name)
				if label == "" {
					label = strconv.FormatUint(row.ID, 10)
				}
				items = append(items, noticeTargetOption{ID: row.ID, Label: label, ParentID: row.ParentID})
			}
		case "role":
			rows, err := ctx.Auth.ListRoles(r.Context(), keyword, nil)
			if err != nil {
				fail(w, r, http.StatusInternalServerError, 50000, "errors.notice_list_failed")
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
			fail(w, r, http.StatusBadRequest, 40001, "errors.validation")
			return
		}
		ok(w, r, map[string]any{"items": items})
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

func validateNotice(w http.ResponseWriter, r *http.Request, req saveNoticeRequest) bool {
	if strings.TrimSpace(req.Title) == "" || len(req.Title) > 255 || strings.TrimSpace(req.Content) == "" {
		fail(w, r, http.StatusBadRequest, 40001, "errors.notice_fields_invalid")
		return false
	}
	if normalizeNoticeType(req.NoticeType) == "" {
		fail(w, r, http.StatusBadRequest, 40001, "errors.notice_type_invalid")
		return false
	}
	switch req.Priority {
	case "normal", "important", "urgent":
	default:
		fail(w, r, http.StatusBadRequest, 40001, "errors.notice_priority_invalid")
		return false
	}
	// publishAt is a scheduled publish time, never a backdated one: a notice
	// saved with a past time would be visible to recipients immediately.
	if req.PublishAt != nil && !req.PublishAt.After(time.Now()) {
		fail(w, r, http.StatusBadRequest, 40001, "errors.notice_publish_at_invalid")
		return false
	}
	noticeType := normalizeNoticeType(req.NoticeType)
	if noticeType == "announcement" {
		return true
	}
	switch req.TargetType {
	case "user", "department", "role":
		if len(req.TargetIDs) == 0 || !json.Valid(req.TargetIDs) || string(req.TargetIDs) == "[]" || string(req.TargetIDs) == "null" {
			fail(w, r, http.StatusBadRequest, 40001, "errors.notice_targets_required")
			return false
		}
		return true
	default:
		fail(w, r, http.StatusBadRequest, 40001, "errors.notice_scope_invalid")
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
	failHTTP(w, r, apierrors.MapNotice(err))
}
