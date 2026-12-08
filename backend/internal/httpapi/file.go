package httpapi

import (
	"bytes"
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"mime"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/google/uuid"

	"dragz-admin/backend/internal/app"
	"dragz-admin/backend/internal/filestore"
	"dragz-admin/backend/internal/pkg/ctxkey"
	"dragz-admin/backend/internal/store"
)

// tenantObjectPrefix is the leading path segment of every stored object.
//
// Object keys used to be date + uuid only, so two tenants shared one flat
// namespace: a bucket listing, a replayed presigned URL, or a mis-scoped
// deletion could cross tenants. The tenant now leads the key, which makes the
// boundary visible in the bucket itself and lets maintenance prune per tenant.
// prefix stays first so the storage-test reaper still matches on it.
func tenantObjectPrefix(ctx context.Context, prefix string) string {
	tenantID, _ := ctxkey.TenantIDFrom(ctx)
	if tenantID == 0 {
		// Uploads always arrive on an authenticated, tenant-scoped request, so a
		// missing tenant is a wiring bug. Filing the object under the default
		// tenant keeps it out of a shared namespace instead of failing the
		// upload; the alternative — a global prefix — is what this replaces.
		tenantID = 1
	}
	return fmt.Sprintf("%st%d/", prefix, tenantID)
}

type saveFileReferenceRequest struct {
	BusinessType string `json:"businessType"`
	BusinessID   string `json:"businessId"`
	FieldName    string `json:"fieldName"`
}

func listFilesHandler(ctx *app.Context) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		query := r.URL.Query()
		page, pageSize := queryInt(query.Get("page"), 1), queryInt(query.Get("pageSize"), 20)
		filter := fileListFilterFromQuery(query, page, pageSize)
		items, total, err := ctx.Auth.ListFiles(r.Context(), filter)
		if err != nil {
			fail(w, r, http.StatusInternalServerError, 50000, "errors.file_list_failed")
			return
		}
		stats, err := ctx.Auth.FileReadyStats(r.Context())
		if err != nil {
			fail(w, r, http.StatusInternalServerError, 50000, "errors.file_list_failed")
			return
		}
		businessTypes, err := ctx.Auth.ListFileBusinessTypes(r.Context())
		if err != nil {
			fail(w, r, http.StatusInternalServerError, 50000, "errors.file_list_failed")
			return
		}
		ok(w, r, map[string]any{
			"items": items, "total": total, "page": page, "pageSize": pageSize,
			"stats": stats, "businessTypes": businessTypes,
		})
	}
}

// fileListFilterFromQuery maps supported list filters onto store.FileListFilter.
// 回收站机制已下线：列表固定只展示正常文件（ready）。
func fileListFilterFromQuery(query url.Values, page, pageSize int) store.FileListFilter {
	filter := store.FileListFilter{
		Keyword: query.Get("keyword"), MimeType: query.Get("mimeType"),
		Status: store.FileStatusReady, UploaderID: queryUint64(query.Get("uploaderId")),
		Uploader: query.Get("uploader"), BusinessType: query.Get("businessType"),
		FileCategory: query.Get("fileCategory"),
		Page:         page, PageSize: pageSize,
	}
	if from := parseQueryTime(query.Get("createdFrom")); from != nil {
		filter.CreatedFrom = from
	}
	if to := parseQueryTime(query.Get("createdTo")); to != nil {
		filter.CreatedTo = to
	}
	return filter
}

func parseQueryTime(raw string) *time.Time {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return nil
	}
	if t, err := time.Parse(time.RFC3339, raw); err == nil {
		return &t
	}
	if t, err := time.Parse("2006-01-02", raw); err == nil {
		return &t
	}
	return nil
}

func getFileHandler(ctx *app.Context) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		id, valid := pathID(r)
		if !valid {
			fail(w, r, http.StatusBadRequest, 40001, "errors.file_id_invalid")
			return
		}
		item, err := ctx.Auth.FileByID(r.Context(), id)
		if errors.Is(err, sql.ErrNoRows) {
			fail(w, r, http.StatusNotFound, 40401, "errors.file_not_found")
			return
		}
		if err != nil {
			fail(w, r, http.StatusInternalServerError, 50000, "errors.file_detail_failed")
			return
		}
		references, err := ctx.Auth.ListFileReferences(r.Context(), id)
		if err != nil {
			fail(w, r, http.StatusInternalServerError, 50000, "errors.file_ref_list_failed")
			return
		}
		ok(w, r, map[string]any{"file": item, "references": references})
	}
}

// markUploadQuotaCharged flags the pending file when its bytes were charged
// against the tenant's storage quota (FILE-QUOTA-001). Delete then releases
// exactly what was consumed instead of returning the size unconditionally —
// bytes uploaded while the plan did not meter storage must not grant unearned
// headroom later. Returns false when the flag could not be written; callers
// treat that like any other metadata failure.
func markUploadQuotaCharged(ctx *app.Context, r *http.Request, reserved bool, fileID uint64) bool {
	if !reserved {
		return true
	}
	return ctx.Auth.MarkFileQuotaConsumed(r.Context(), fileID) == nil
}

func uploadFileHandler(ctx *app.Context) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		r.Body = http.MaxBytesReader(w, r.Body, 1024*1024*1024)
		if err := r.ParseMultipartForm(32 << 20); err != nil {
			fail(w, r, http.StatusBadRequest, 40001, "errors.file_upload_form_invalid")
			return
		}
		storageID := queryUint64(r.FormValue("storageId"))
		config, err := loadStorageConfig(ctx, r, storageID)
		if err != nil {
			fail(w, r, http.StatusBadRequest, 40002, "errors.storage_unavailable")
			return
		}
		file, header, err := r.FormFile("file")
		if err != nil {
			fail(w, r, http.StatusBadRequest, 40003, "errors.file_required")
			return
		}
		defer file.Close()
		if header.Size <= 0 || uint64(header.Size) > config.MaxFileSize {
			fail(w, r, http.StatusBadRequest, 40004, "errors.file_too_large")
			return
		}
		extension := strings.ToLower(strings.TrimPrefix(filepath.Ext(header.Filename), "."))
		if !extensionAllowed(extension, config.AllowedExtensions) {
			fail(w, r, http.StatusBadRequest, 40005, "errors.file_ext_not_allowed")
			return
		}
		// Storage is a metered quota (quota.storage_bytes). Reserve the bytes
		// before writing anything: a plan that cannot hold the object must fail
		// before the bucket is billed for it. The reservation is released on
		// every failure path below.
		tenantID, _ := ctxkey.TenantIDFrom(r.Context())
		reserved := false
		if tenantID != 0 && ctx.Tenants != nil {
			if err := ctx.Tenants.ConsumeQuotaIfConfigured(r.Context(), tenantID, "storage_bytes", uint64(header.Size)); err != nil {
				if errors.Is(err, store.ErrQuotaExceeded) {
					fail(w, r, http.StatusConflict, 40900, "errors.quota_exceeded")
					return
				}
				fail(w, r, http.StatusInternalServerError, 50000, "errors.internal")
				return
			}
			reserved = true
		}
		releaseStorage := func() {
			if reserved && tenantID != 0 && ctx.Tenants != nil {
				_ = ctx.Tenants.ReleaseQuota(r.Context(), tenantID, "storage_bytes", uint64(header.Size))
				reserved = false
			}
		}
		contentType := strings.TrimSpace(header.Header.Get("Content-Type"))
		if contentType == "" {
			contentType = "application/octet-stream"
		}
		accessType := strings.TrimSpace(r.FormValue("accessType"))
		if accessType == "" {
			if config.PrivateAccess {
				accessType = "private"
			} else {
				accessType = "public"
			}
		}
		if accessType != "private" && accessType != "public" {
			fail(w, r, http.StatusBadRequest, 40006, "errors.file_access_invalid")
			return
		}
		objectKey := tenantObjectPrefix(r.Context(), "") +
			time.Now().Format("2006/01/02") + "/" + uuid.NewString()
		if extension != "" {
			objectKey += "." + extension
		}
		uploaderID, _ := currentUserID(r.Context())
		fileID, err := ctx.Auth.CreatePendingFile(r.Context(), store.File{
			StorageID: config.ID, OriginalName: filepath.Base(header.Filename), ObjectKey: objectKey,
			Extension: extension, MimeType: contentType, Size: uint64(header.Size),
			AccessType: accessType, UploaderID: uploaderID,
		})
		if err != nil {
			releaseStorage()
			fail(w, r, http.StatusInternalServerError, 50000, "errors.file_meta_create_failed")
			return
		}
		if !markUploadQuotaCharged(ctx, r, reserved, fileID) {
			releaseStorage()
			ctx.Auth.FailFile(r.Context(), fileID, "mark quota_consumed failed")
			fail(w, r, http.StatusInternalServerError, 50000, "errors.file_meta_create_failed")
			return
		}
		provider, err := storageProvider(ctx, config)
		if err != nil {
			releaseStorage()
			ctx.Auth.FailFile(r.Context(), fileID, err.Error())
			fail(w, r, http.StatusInternalServerError, 50000, "errors.storage_driver_failed")
			return
		}
		hash := sha256.New()
		if err := provider.Put(r.Context(), objectKey, io.TeeReader(file, hash), header.Size, contentType); err != nil {
			releaseStorage()
			ctx.Auth.FailFile(r.Context(), fileID, err.Error())
			fail(w, r, http.StatusBadGateway, 50201, "errors.file_write_failed")
			return
		}
		checksum := hex.EncodeToString(hash.Sum(nil))
		if err := ctx.Auth.CompleteFile(r.Context(), fileID, checksum); err != nil {
			releaseStorage()
			_ = provider.Delete(r.Context(), objectKey)
			ctx.Auth.FailFile(r.Context(), fileID, err.Error())
			fail(w, r, http.StatusInternalServerError, 50000, "errors.file_confirm_failed")
			return
		}
		item, _ := ctx.Auth.FileByID(r.Context(), fileID)
		payload := map[string]any{
			"id": item.ID, "storageId": item.StorageID, "storageName": item.StorageName,
			"originalName": item.OriginalName, "objectKey": item.ObjectKey, "extension": item.Extension,
			"mimeType": item.MimeType, "size": item.Size, "sha256": item.SHA256,
			"accessType": item.AccessType, "status": item.Status, "uploaderId": item.UploaderID,
			"uploaderName": item.UploaderName, "uploadedAt": item.UploadedAt, "createdAt": item.CreatedAt,
		}
		if item.AccessType == "public" {
			payload["url"] = systemStoragePublicURL(config, item.ObjectKey, fileID)
		}
		ok(w, r, payload)
	}
}

// avatarMaxBytes caps self-service avatar uploads. The cropper always emits a
// small JPEG; anything larger is almost certainly not a profile picture.
const avatarMaxBytes = 2 << 20

// uploadAvatarHandler is the login-only self-service path for 个人中心. It
// must not require system:file:upload: every signed-in user can change their
// own avatar. The file is forced public + image/*, then wired onto the
// caller's profile in the same request.
func uploadAvatarHandler(ctx *app.Context) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		userID, valid := currentUserID(r.Context())
		if !valid {
			fail(w, r, http.StatusUnauthorized, 40100, "errors.invalid_session")
			return
		}
		r.Body = http.MaxBytesReader(w, r.Body, avatarMaxBytes+1024)
		if err := r.ParseMultipartForm(avatarMaxBytes + 1024); err != nil {
			fail(w, r, http.StatusBadRequest, 40001, "errors.file_upload_form_invalid")
			return
		}
		config, err := loadStorageConfig(ctx, r, 0)
		if err != nil {
			fail(w, r, http.StatusBadRequest, 40002, "errors.storage_unavailable")
			return
		}
		file, header, err := r.FormFile("file")
		if err != nil {
			fail(w, r, http.StatusBadRequest, 40003, "errors.file_required")
			return
		}
		defer file.Close()
		limit := config.MaxFileSize
		if limit == 0 || limit > avatarMaxBytes {
			limit = avatarMaxBytes
		}
		if header.Size <= 0 || uint64(header.Size) > limit {
			fail(w, r, http.StatusBadRequest, 40004, "errors.file_too_large")
			return
		}
		extension := strings.ToLower(strings.TrimPrefix(filepath.Ext(header.Filename), "."))
		if extension == "" {
			extension = "jpg"
		}
		if !extensionAllowed(extension, "jpg,jpeg,png,webp,gif") {
			fail(w, r, http.StatusBadRequest, 40005, "errors.file_ext_not_allowed")
			return
		}
		if config.AllowedExtensions != "" && !extensionAllowed(extension, config.AllowedExtensions) {
			fail(w, r, http.StatusBadRequest, 40005, "errors.file_ext_not_allowed")
			return
		}
		contentType := strings.TrimSpace(header.Header.Get("Content-Type"))
		if contentType == "" {
			contentType = mime.TypeByExtension("." + extension)
		}
		if !strings.HasPrefix(contentType, "image/") ||
			strings.EqualFold(strings.TrimSpace(contentType), "image/svg+xml") {
			// SVG can carry scripts: served inline from the public content
			// endpoint it becomes same-origin XSS, so the avatar path refuses
			// it regardless of the (extension-based) allow list.
			fail(w, r, http.StatusBadRequest, 40005, "errors.file_ext_not_allowed")
			return
		}
		tenantID, _ := ctxkey.TenantIDFrom(r.Context())
		reserved := false
		if tenantID != 0 && ctx.Tenants != nil {
			if err := ctx.Tenants.ConsumeQuotaIfConfigured(r.Context(), tenantID, "storage_bytes", uint64(header.Size)); err != nil {
				if errors.Is(err, store.ErrQuotaExceeded) {
					fail(w, r, http.StatusConflict, 40900, "errors.quota_exceeded")
					return
				}
				fail(w, r, http.StatusInternalServerError, 50000, "errors.internal")
				return
			}
			reserved = true
		}
		releaseStorage := func() {
			if reserved && tenantID != 0 && ctx.Tenants != nil {
				_ = ctx.Tenants.ReleaseQuota(r.Context(), tenantID, "storage_bytes", uint64(header.Size))
				reserved = false
			}
		}
		objectKey := tenantObjectPrefix(r.Context(), "") +
			time.Now().Format("2006/01/02") + "/" + uuid.NewString() + "." + extension
		fileID, err := ctx.Auth.CreatePendingFile(r.Context(), store.File{
			StorageID: config.ID, OriginalName: filepath.Base(header.Filename), ObjectKey: objectKey,
			Extension: extension, MimeType: contentType, Size: uint64(header.Size),
			AccessType: "public", UploaderID: userID,
		})
		if err != nil {
			releaseStorage()
			fail(w, r, http.StatusInternalServerError, 50000, "errors.file_meta_create_failed")
			return
		}
		if !markUploadQuotaCharged(ctx, r, reserved, fileID) {
			releaseStorage()
			ctx.Auth.FailFile(r.Context(), fileID, "mark quota_consumed failed")
			fail(w, r, http.StatusInternalServerError, 50000, "errors.file_meta_create_failed")
			return
		}
		provider, err := storageProvider(ctx, config)
		if err != nil {
			releaseStorage()
			ctx.Auth.FailFile(r.Context(), fileID, err.Error())
			fail(w, r, http.StatusInternalServerError, 50000, "errors.storage_driver_failed")
			return
		}
		hash := sha256.New()
		if err := provider.Put(r.Context(), objectKey, io.TeeReader(file, hash), header.Size, contentType); err != nil {
			releaseStorage()
			ctx.Auth.FailFile(r.Context(), fileID, err.Error())
			fail(w, r, http.StatusBadGateway, 50201, "errors.file_write_failed")
			return
		}
		checksum := hex.EncodeToString(hash.Sum(nil))
		if err := ctx.Auth.CompleteFile(r.Context(), fileID, checksum); err != nil {
			releaseStorage()
			_ = provider.Delete(r.Context(), objectKey)
			ctx.Auth.FailFile(r.Context(), fileID, err.Error())
			fail(w, r, http.StatusInternalServerError, 50000, "errors.file_confirm_failed")
			return
		}
		current, err := ctx.Auth.FindUserByID(r.Context(), userID)
		if err != nil {
			releaseStorage()
			fail(w, r, http.StatusNotFound, 40401, "errors.user_not_found")
			return
		}
		nickname := strings.TrimSpace(current.Nickname)
		if nickname == "" {
			nickname = current.Username
		}
		if err := ctx.Auth.UpdateSelfProfile(r.Context(), userID, store.SelfProfileInput{
			Nickname:     nickname,
			AvatarFileID: sql.NullInt64{Int64: int64(fileID), Valid: true},
		}); err != nil {
			releaseStorage()
			fail(w, r, http.StatusNotFound, 40401, "errors.user_not_found")
			return
		}
		ok(w, r, map[string]any{
			"success": true,
			"id":      fileID,
			"url":     systemStoragePublicURL(config, objectKey, fileID),
		})
	}
}

func downloadFileHandler(ctx *app.Context) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		id, valid := pathID(r)
		if !valid {
			fail(w, r, http.StatusBadRequest, 40001, "errors.file_id_invalid")
			return
		}
		item, err := ctx.Auth.FileByID(r.Context(), id)
		if err != nil || item.Status != store.FileStatusReady {
			fail(w, r, http.StatusNotFound, 40401, "errors.file_not_downloadable")
			return
		}
		inline := false
		if raw := strings.TrimSpace(r.URL.Query().Get("inline")); raw != "" {
			inline, _ = strconv.ParseBool(raw)
		}
		writeFileContent(w, r, ctx, item, !inline)
	}
}

// publicFileContentHandler serves ready public files for <img src> / CDN-style access.
// It has no session, so the lookup must use the platform identity: the tenant
// application role is filtered out by RLS without app.tenant_id and would make
// every public link 404. PublicFileByID still restricts the result to files
// explicitly marked public and ready.
func publicFileContentHandler(ctx *app.Context) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		id, valid := pathID(r)
		if !valid {
			fail(w, r, http.StatusBadRequest, 40001, "errors.file_id_invalid")
			return
		}
		item, err := ctx.Auth.PublicFileByID(r.Context(), id)
		if errors.Is(err, sql.ErrNoRows) {
			fail(w, r, http.StatusNotFound, 40401, "errors.file_not_found")
			return
		}
		if err != nil {
			fail(w, r, http.StatusInternalServerError, 50000, "errors.file_read_failed")
			return
		}
		writeFileContent(w, r, ctx, item, false)
	}
}

// systemPublicFileURL returns the origin-relative public content URL for
// echo/preview. It deliberately ignores Host / X-Forwarded-* headers
// (FILE-HDR-001): those are client-controlled on any direct request, and a
// forged value would poison every URL echoed back into admin pages. The
// browser resolves the relative path against the current origin; the storage
// CDN branch (systemStoragePublicURL) stays absolute because PublicBaseURL is
// a platform-configured trusted value.
func systemPublicFileURL(fileID uint64) string {
	return fmt.Sprintf("/api/system/files/%d/content", fileID)
}

// storagePublicURLString returns the CDN public URL when publicBaseURL is configured,
// e.g. https://img.diy.cszqq.top/<objectKey>. Empty string means not configured.
func storagePublicURLString(publicBaseURL, objectKey string) string {
	base := strings.TrimSpace(publicBaseURL)
	if base == "" {
		return ""
	}
	lower := strings.ToLower(base)
	if !strings.HasPrefix(lower, "http://") && !strings.HasPrefix(lower, "https://") {
		return ""
	}
	key := strings.TrimLeft(strings.TrimSpace(objectKey), "/")
	if key == "" {
		return ""
	}
	return strings.TrimRight(base, "/") + "/" + key
}

// systemStoragePublicURL prefers the storage CDN address and falls back to the proxy URL.
func systemStoragePublicURL(config store.StorageConfig, objectKey string, fileID uint64) string {
	if publicURL := storagePublicURLString(config.PublicBaseURL, objectKey); publicURL != "" {
		return publicURL
	}
	return systemPublicFileURL(fileID)
}

func writeFileContent(w http.ResponseWriter, r *http.Request, ctx *app.Context, item store.File, asAttachment bool) {
	config, err := ctx.Auth.StorageConfigByID(r.Context(), item.StorageID)
	if err != nil {
		fail(w, r, http.StatusInternalServerError, 50000, "errors.storage_config_load_failed")
		return
	}
	// mime_type is whatever the uploading client declared, so the response is
	// never trusted to be what it claims (FILE-XSS-001). nosniff always; a
	// browser-executable type is forced into a download and never redirected
	// to the CDN, whose headers we do not control.
	w.Header().Set("X-Content-Type-Options", "nosniff")
	if inlineUnsafeMime(item.MimeType) {
		asAttachment = true
	} else if !asAttachment {
		if redirect := storagePublicURLString(config.PublicBaseURL, item.ObjectKey); redirect != "" {
			http.Redirect(w, r, redirect, http.StatusFound)
			return
		}
	}
	provider, err := storageProvider(ctx, config)
	if err != nil {
		fail(w, r, http.StatusInternalServerError, 50000, "errors.storage_driver_failed")
		return
	}
	reader, err := provider.Open(r.Context(), item.ObjectKey)
	if err != nil {
		fail(w, r, http.StatusBadGateway, 50201, "errors.storage_read_failed")
		return
	}
	defer reader.Close()
	w.Header().Set("Content-Type", item.MimeType)
	w.Header().Set("Content-Length", fmt.Sprintf("%d", item.Size))
	if asAttachment {
		w.Header().Set("Content-Disposition", mime.FormatMediaType("attachment", map[string]string{"filename": item.OriginalName}))
	} else {
		w.Header().Set("Cache-Control", "public, max-age=86400")
	}
	w.WriteHeader(http.StatusOK)
	_, _ = io.Copy(w, reader)
}

// deleteFileHandler 彻底删除文件：先删存储对象，再把元数据置为 purged（保留行）。
// 回收站机制已下线，ready 文件可直接删除；failed 行没有对象可删，只清元数据。
func deleteFileHandler(ctx *app.Context) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		id, valid := pathID(r)
		if !valid {
			fail(w, r, http.StatusBadRequest, 40001, "errors.file_id_invalid")
			return
		}
		item, err := ctx.Auth.FileByID(r.Context(), id)
		if err != nil {
			fail(w, r, http.StatusNotFound, 40401, "errors.file_not_found")
			return
		}
		if item.Status != store.FileStatusReady && item.Status != store.FileStatusRecycled && item.Status != store.FileStatusFailed {
			fail(w, r, http.StatusNotFound, 40401, "errors.file_not_found")
			return
		}
		// ReferenceCount covers sys_file_reference rows plus live avatar links
		// (see GetFileByID). References exist to keep business URLs and profile
		// avatars working, so a referenced file must not vanish behind them:
		// the caller clears the references (or re-uploads the avatar) first.
		if item.ReferenceCount > 0 {
			fail(w, r, http.StatusConflict, 40902, "errors.file_referenced")
			return
		}
		config, err := ctx.Auth.StorageConfigByID(r.Context(), item.StorageID)
		if err == nil && item.Status != store.FileStatusFailed {
			provider, providerErr := storageProvider(ctx, config)
			if providerErr != nil || provider.Delete(r.Context(), item.ObjectKey) != nil {
				fail(w, r, http.StatusBadGateway, 50201, "errors.storage_delete_failed")
				return
			}
		}
		if err := ctx.Auth.PurgeFileRecord(r.Context(), id); err != nil {
			fail(w, r, http.StatusInternalServerError, 50000, "errors.file_meta_purge_failed")
			return
		}
		// The bytes are gone from the bucket, so the metered storage quota has
		// to give them back — but only for bytes that were actually charged at
		// upload time (FILE-QUOTA-001). Files uploaded while the plan did not
		// meter storage never consumed anything and must not grant headroom.
		if tenantID, okTenant := ctxkey.TenantIDFrom(r.Context()); okTenant && tenantID != 0 && ctx.Tenants != nil && item.Size > 0 && item.QuotaConsumed {
			_ = ctx.Tenants.ReleaseQuota(r.Context(), tenantID, "storage_bytes", item.Size)
		}
		ok(w, r, map[string]bool{"success": true})
	}
}

type renameFileRequest struct {
	Name string `json:"name"`
}

// renameFileHandler 行内改名：trim 后非空且不超过 255 个字符。
func renameFileHandler(ctx *app.Context) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		id, valid := pathID(r)
		if !valid {
			fail(w, r, http.StatusBadRequest, 40001, "errors.file_id_invalid")
			return
		}
		var req renameFileRequest
		if !decode(w, r, &req) {
			return
		}
		name := strings.TrimSpace(req.Name)
		if name == "" || utf8.RuneCountInString(name) > 255 {
			fail(w, r, http.StatusBadRequest, 40002, "errors.file_name_invalid")
			return
		}
		if err := ctx.Auth.RenameFile(r.Context(), id, name); err != nil {
			if errors.Is(err, store.ErrNotFound) {
				fail(w, r, http.StatusNotFound, 40401, "errors.file_not_found")
				return
			}
			fail(w, r, http.StatusInternalServerError, 50000, "errors.file_detail_failed")
			return
		}
		ok(w, r, map[string]bool{"success": true})
	}
}

type uploadFileURLRequest struct {
	URL string `json:"url"`
}

// uploadURLFileHandler 拉取远程链接的文件并按现有上传链路入库。
// 仅允许 http/https；整体 10 秒超时；最多跟随一次重定向；大小上限与直传一致；
// 类型按响应 Content-Type 存储。连接层拒绝一切非公网地址（FILE-SSRF-001）：
// 回环、私网、链路本地（含 169.254 云元数据）、CGNAT 在拨号时按解析后的 IP
// 拦截，重定向目标与 DNS 解析结果同样受检。
func uploadURLFileHandler(ctx *app.Context) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var req uploadFileURLRequest
		if !decode(w, r, &req) {
			return
		}
		rawURL := strings.TrimSpace(req.URL)
		parsed, err := url.Parse(rawURL)
		if err != nil || (parsed.Scheme != "http" && parsed.Scheme != "https") || parsed.Host == "" {
			fail(w, r, http.StatusBadRequest, 40001, "errors.file_url_invalid")
			return
		}
		storageID := queryUint64(r.URL.Query().Get("storageId"))
		config, err := loadStorageConfig(ctx, r, storageID)
		if err != nil {
			fail(w, r, http.StatusBadRequest, 40002, "errors.storage_unavailable")
			return
		}
		client := ssrfSafeClient()
		fetchReq, err := http.NewRequestWithContext(r.Context(), http.MethodGet, rawURL, nil)
		if err != nil {
			fail(w, r, http.StatusBadRequest, 40001, "errors.file_url_invalid")
			return
		}
		resp, err := client.Do(fetchReq)
		if err != nil {
			fail(w, r, http.StatusBadGateway, 50202, "errors.file_url_fetch_failed")
			return
		}
		defer resp.Body.Close()
		if resp.StatusCode < 200 || resp.StatusCode >= 300 {
			fail(w, r, http.StatusBadGateway, 50202, "errors.file_url_fetch_failed")
			return
		}
		size := resp.ContentLength
		var body io.Reader = resp.Body
		var tempFile *os.File
		defer func() {
			if tempFile != nil {
				_ = tempFile.Close()
				_ = os.Remove(tempFile.Name())
			}
		}()
		if size <= 0 {
			// 没有 Content-Length 时先流式落到临时文件（FILE-MEM-001）：
			// 上限由 MaxFileSize 决定，可能是 GB 级，整块进内存会被并发请求
			// 打爆实例；磁盘缓冲 + 超限即失败与直传语义一致。
			buffered, createErr := os.CreateTemp("", "upload-url-*")
			if createErr != nil {
				fail(w, r, http.StatusInternalServerError, 50000, "errors.internal")
				return
			}
			tempFile = buffered
			written, copyErr := io.Copy(tempFile, io.LimitReader(resp.Body, int64(config.MaxFileSize)+1))
			if copyErr != nil {
				fail(w, r, http.StatusBadGateway, 50202, "errors.file_url_fetch_failed")
				return
			}
			if uint64(written) > config.MaxFileSize {
				fail(w, r, http.StatusBadRequest, 40004, "errors.file_too_large")
				return
			}
			size = written
			if _, seekErr := tempFile.Seek(0, io.SeekStart); seekErr != nil {
				fail(w, r, http.StatusInternalServerError, 50000, "errors.internal")
				return
			}
			body = tempFile
		}
		if size <= 0 || uint64(size) > config.MaxFileSize {
			fail(w, r, http.StatusBadRequest, 40004, "errors.file_too_large")
			return
		}
		name := filepath.Base(parsed.Path)
		if name == "" || name == "." || name == "/" {
			name = "upload"
		}
		extension := strings.ToLower(strings.TrimPrefix(filepath.Ext(name), "."))
		if !extensionAllowed(extension, config.AllowedExtensions) {
			fail(w, r, http.StatusBadRequest, 40005, "errors.file_ext_not_allowed")
			return
		}
		contentType := strings.TrimSpace(resp.Header.Get("Content-Type"))
		if idx := strings.Index(contentType, ";"); idx >= 0 {
			contentType = strings.TrimSpace(contentType[:idx])
		}
		if contentType == "" {
			contentType = "application/octet-stream"
		}
		accessType := "public"
		if config.PrivateAccess {
			accessType = "private"
		}
		tenantID, _ := ctxkey.TenantIDFrom(r.Context())
		reserved := false
		if tenantID != 0 && ctx.Tenants != nil {
			if err := ctx.Tenants.ConsumeQuotaIfConfigured(r.Context(), tenantID, "storage_bytes", uint64(size)); err != nil {
				if errors.Is(err, store.ErrQuotaExceeded) {
					fail(w, r, http.StatusConflict, 40900, "errors.quota_exceeded")
					return
				}
				fail(w, r, http.StatusInternalServerError, 50000, "errors.internal")
				return
			}
			reserved = true
		}
		releaseStorage := func() {
			if reserved && tenantID != 0 && ctx.Tenants != nil {
				_ = ctx.Tenants.ReleaseQuota(r.Context(), tenantID, "storage_bytes", uint64(size))
				reserved = false
			}
		}
		objectKey := tenantObjectPrefix(r.Context(), "") +
			time.Now().Format("2006-01-02") + "/" + uuid.NewString()
		if extension != "" {
			objectKey += "." + extension
		}
		uploaderID, _ := currentUserID(r.Context())
		fileID, err := ctx.Auth.CreatePendingFile(r.Context(), store.File{
			StorageID: config.ID, OriginalName: name, ObjectKey: objectKey,
			Extension: extension, MimeType: contentType, Size: uint64(size),
			AccessType: accessType, UploaderID: uploaderID,
		})
		if err != nil {
			releaseStorage()
			fail(w, r, http.StatusInternalServerError, 50000, "errors.file_meta_create_failed")
			return
		}
		if !markUploadQuotaCharged(ctx, r, reserved, fileID) {
			releaseStorage()
			ctx.Auth.FailFile(r.Context(), fileID, "mark quota_consumed failed")
			fail(w, r, http.StatusInternalServerError, 50000, "errors.file_meta_create_failed")
			return
		}
		provider, err := storageProvider(ctx, config)
		if err != nil {
			releaseStorage()
			ctx.Auth.FailFile(r.Context(), fileID, err.Error())
			fail(w, r, http.StatusInternalServerError, 50000, "errors.storage_driver_failed")
			return
		}
		hash := sha256.New()
		if err := provider.Put(r.Context(), objectKey, io.TeeReader(body, hash), size, contentType); err != nil {
			releaseStorage()
			ctx.Auth.FailFile(r.Context(), fileID, err.Error())
			fail(w, r, http.StatusBadGateway, 50201, "errors.file_write_failed")
			return
		}
		checksum := hex.EncodeToString(hash.Sum(nil))
		if err := ctx.Auth.CompleteFile(r.Context(), fileID, checksum); err != nil {
			releaseStorage()
			_ = provider.Delete(r.Context(), objectKey)
			ctx.Auth.FailFile(r.Context(), fileID, err.Error())
			fail(w, r, http.StatusInternalServerError, 50000, "errors.file_confirm_failed")
			return
		}
		item, _ := ctx.Auth.FileByID(r.Context(), fileID)
		payload := map[string]any{
			"id": item.ID, "originalName": item.OriginalName, "mimeType": item.MimeType,
			"size": item.Size, "accessType": item.AccessType, "status": item.Status,
		}
		if item.AccessType == "public" {
			payload["url"] = systemStoragePublicURL(config, item.ObjectKey, fileID)
		}
		ok(w, r, payload)
	}
}

func addFileReferenceHandler(ctx *app.Context) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		id, valid := pathID(r)
		if !valid {
			fail(w, r, http.StatusBadRequest, 40001, "errors.file_id_invalid")
			return
		}
		var req saveFileReferenceRequest
		if !decode(w, r, &req) {
			return
		}
		req.BusinessType, req.BusinessID, req.FieldName = strings.TrimSpace(req.BusinessType), strings.TrimSpace(req.BusinessID), strings.TrimSpace(req.FieldName)
		if req.BusinessType == "" || req.BusinessID == "" || len(req.BusinessType) > 64 || len(req.BusinessID) > 128 {
			fail(w, r, http.StatusBadRequest, 40002, "errors.file_ref_biz_required")
			return
		}
		if req.FieldName == "" {
			req.FieldName = "attachments"
		}
		userID, _ := currentUserID(r.Context())
		referenceID, err := ctx.Auth.AddFileReference(r.Context(), store.FileReference{
			FileID: id, BusinessType: req.BusinessType, BusinessID: req.BusinessID,
			FieldName: req.FieldName, CreatedBy: userID,
		})
		if err != nil {
			fail(w, r, http.StatusConflict, 40901, "errors.file_ref_conflict")
			return
		}
		ok(w, r, map[string]uint64{"id": referenceID})
	}
}

func deleteFileReferenceHandler(ctx *app.Context) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		id, valid := pathID(r)
		if !valid {
			fail(w, r, http.StatusBadRequest, 40001, "errors.file_ref_id_invalid")
			return
		}
		if err := ctx.Auth.DeleteFileReference(r.Context(), id); err != nil {
			fail(w, r, http.StatusNotFound, 40401, "errors.file_ref_not_found")
			return
		}
		ok(w, r, map[string]bool{"success": true})
	}
}

func testStorageConfigHandler(ctx *app.Context) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		id, valid := pathID(r)
		if !valid {
			fail(w, r, http.StatusBadRequest, 40001, "errors.storage_id_invalid")
			return
		}
		config, err := ctx.Auth.StorageConfigByID(r.Context(), id)
		if err != nil {
			fail(w, r, http.StatusNotFound, 40401, "errors.storage_not_found")
			return
		}
		provider, err := storageProvider(ctx, config)
		if err != nil {
			fail(w, r, http.StatusBadGateway, 50201, "errors.storage_test_failed")
			return
		}
		size := int64(len(storageTestFaviconSVG))
		// Unique key per run so every connectivity test shows up as its own
		// row in file management and expires independently. The
		// _storage-test/ prefix is reaped by cleanup.storage_test_files.
		objectKey := tenantObjectPrefix(r.Context(), filestore.StorageTestPrefix) +
			time.Now().Format("2006/01/02") + "/test-" + uuid.NewString() + ".svg"
		uploaderID, _ := currentUserID(r.Context())
		fileID, err := ctx.Auth.CreatePendingFile(r.Context(), store.File{
			StorageID: config.ID, OriginalName: "storage-connection-test.svg", ObjectKey: objectKey,
			Extension: "svg", MimeType: "image/svg+xml", Size: uint64(size),
			AccessType: "private", UploaderID: uploaderID,
		})
		if err != nil {
			fail(w, r, http.StatusInternalServerError, 50000, "errors.storage_test_failed")
			return
		}
		if err := provider.Put(r.Context(), objectKey, bytes.NewReader(storageTestFaviconSVG), size, "image/svg+xml"); err != nil {
			ctx.Auth.FailFile(r.Context(), fileID, err.Error())
			fail(w, r, http.StatusBadGateway, 50201, "errors.storage_test_failed")
			return
		}
		sum := sha256.Sum256(storageTestFaviconSVG)
		if err := ctx.Auth.CompleteFile(r.Context(), fileID, hex.EncodeToString(sum[:])); err != nil {
			fail(w, r, http.StatusInternalServerError, 50000, "errors.storage_test_failed")
			return
		}
		ok(w, r, map[string]any{"success": true})
	}
}

func loadStorageConfig(ctx *app.Context, r *http.Request, storageID uint64) (store.StorageConfig, error) {
	var config store.StorageConfig
	var err error
	if storageID > 0 {
		config, err = ctx.Auth.StorageConfigByID(r.Context(), storageID)
	} else {
		config, err = ctx.Auth.DefaultStorageConfig(r.Context())
	}
	if err != nil || config.Status != 1 {
		return store.StorageConfig{}, errors.New("storage config is unavailable")
	}
	return config, nil
}

func storageProvider(ctx *app.Context, config store.StorageConfig) (filestore.Provider, error) {
	accessKey, err := ctx.Secrets.Decrypt(config.AccessKey)
	if err != nil {
		return nil, err
	}
	secretKey, err := ctx.Secrets.Decrypt(config.SecretKey)
	if err != nil {
		return nil, err
	}
	return filestore.New(filestore.Config{
		Type: config.StorageType, Endpoint: config.Endpoint, Bucket: config.Bucket,
		Region: config.Region, AccessKey: accessKey, SecretKey: secretKey,
		BasePath: config.BasePath, UseHTTPS: config.UseHTTPS, PathStyle: config.PathStyle,
	})
}

func extensionAllowed(extension, allowed string) bool {
	if strings.TrimSpace(allowed) == "" {
		return true
	}
	for _, value := range strings.Split(allowed, ",") {
		if strings.EqualFold(strings.Trim(strings.TrimSpace(value), "."), extension) {
			return true
		}
	}
	return false
}
