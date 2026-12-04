package httpapi

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/DATA-DOG/go-sqlmock"
	"github.com/zeromicro/go-zero/rest/pathvar"

	"dragz-admin/backend/internal/app"
	"dragz-admin/backend/internal/pkg/ctxkey"
	"dragz-admin/backend/internal/security"
	"dragz-admin/backend/internal/store"
)

func TestWriteRefreshCookieIsVisibleToSystemAPI(t *testing.T) {
	rec := httptest.NewRecorder()
	writeRefreshCookie(rec, &app.Context{
		Config: app.ConfigView{RefreshCookieName: "ua_refresh_token", RefreshExpire: 3600},
	}, "live-refresh")
	cookies := rec.Result().Cookies()
	paths := map[string]bool{}
	for _, cookie := range cookies {
		if cookie.Name == "ua_refresh_token" && cookie.Value == "live-refresh" {
			paths[cookie.Path] = true
		}
	}
	if !paths[refreshCookiePath] {
		t.Fatalf("missing Path=%q cookie so /api/system/sessions can read it; got %+v", refreshCookiePath, cookies)
	}
	if !paths[legacyRefreshCookiePath] {
		t.Fatalf("missing legacy Path=%q cookie for auth refresh; got %+v", legacyRefreshCookiePath, cookies)
	}
}

func TestRevokeUserSessionsHandlerRejectsSelf(t *testing.T) {
	handler := revokeUserSessionsHandler(&app.Context{})
	req := pathvar.WithVars(
		httptest.NewRequest(http.MethodPost, "/api/system/sessions/by-user/42/revoke", nil),
		map[string]string{"id": "42"},
	)
	req = req.WithContext(context.WithValue(req.Context(), ctxkey.UserID, uint64(42)))
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusConflict {
		t.Fatalf("status=%d body=%s, want 409", rec.Code, rec.Body.String())
	}
}

func TestRevokeSessionHandlerRejectsCurrentAccessSid(t *testing.T) {
	db, mock, err := sqlmock.New()
	if err != nil {
		t.Fatalf("sqlmock: %v", err)
	}
	defer func() { _ = db.Close() }()
	mock.MatchExpectationsInOrder(false)
	mock.ExpectClose()

	tokens := security.NewTokenManager("01234567890123456789012345678901", "dragz-admin-test", 3600, 7200)
	access, _, err := tokens.IssueAccess(7, "admin", 0, 0, 0, 99)
	if err != nil {
		t.Fatalf("IssueAccess: %v", err)
	}
	mock.ExpectQuery(`FindRefreshSessionByID|rt\.id = \$1`).
		WithArgs(int64(99)).
		WillReturnRows(sqlmock.NewRows([]string{
			"id", "user_id", "tenant_id", "username", "token_hash", "family_id", "expires_at", "revoked_at",
		}).AddRow(
			int64(99), uint64(7), sql.NullInt64{}, "admin", "hash",
			"family", time.Now().Add(time.Hour), sql.NullTime{},
		))

	handler := revokeSessionHandler(&app.Context{
		Config: app.ConfigView{RefreshCookieName: "ua_refresh_token"},
		Auth:   store.NewAuthRepository(&store.DB{DB: db}),
		Tokens: tokens,
	})
	req := pathvar.WithVars(
		httptest.NewRequest(http.MethodPost, "/api/system/sessions/99/revoke", nil),
		map[string]string{"id": "99"},
	)
	req.Header.Set("Authorization", "Bearer "+access)
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusConflict {
		t.Fatalf("status=%d body=%s, want 409", rec.Code, rec.Body.String())
	}
}

func TestRevokeSessionHandlerRejectsCurrentCookieSession(t *testing.T) {
	db, mock, err := sqlmock.New()
	if err != nil {
		t.Fatalf("sqlmock: %v", err)
	}
	defer func() { _ = db.Close() }()
	mock.MatchExpectationsInOrder(false)
	mock.ExpectClose()

	mock.ExpectQuery(`FROM sys_refresh_token rt`).
		WithArgs(security.HashOpaqueToken("live-refresh")).
		WillReturnRows(sqlmock.NewRows([]string{
			"id", "user_id", "tenant_id", "username", "token_hash", "family_id", "expires_at", "revoked_at",
		}).AddRow(
			int64(99), uint64(7), sql.NullInt64{}, "admin", security.HashOpaqueToken("live-refresh"),
			"family", time.Now().Add(time.Hour), sql.NullTime{},
		))

	handler := revokeSessionHandler(&app.Context{
		Config: app.ConfigView{RefreshCookieName: "ua_refresh_token"},
		Auth:   store.NewAuthRepository(&store.DB{DB: db}),
	})
	req := pathvar.WithVars(
		httptest.NewRequest(http.MethodPost, "/api/system/sessions/99/revoke", nil),
		map[string]string{"id": "99"},
	)
	req.AddCookie(&http.Cookie{Name: "ua_refresh_token", Value: "live-refresh"})
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusConflict {
		t.Fatalf("status=%d body=%s, want 409", rec.Code, rec.Body.String())
	}
}

func TestListSessionsMarksCurrentViaAccessSidWithoutCookie(t *testing.T) {
	db, mock, err := sqlmock.New()
	if err != nil {
		t.Fatalf("sqlmock: %v", err)
	}
	mock.MatchExpectationsInOrder(false)
	mock.ExpectClose()

	created := time.Date(2026, 11, 28, 10, 0, 0, 0, time.UTC)
	expires := time.Date(2026, 12, 6, 10, 0, 0, 0, time.UTC)
	tokens := security.NewTokenManager("01234567890123456789012345678901", "dragz-admin-test", 3600, 7200)
	access, _, err := tokens.IssueAccess(7, "admin", 0, 0, 0, 11)
	if err != nil {
		t.Fatalf("IssueAccess: %v", err)
	}

	mock.ExpectQuery(`CountSessionsByUser|rt\.user_id = \$1`).
		WithArgs(uint64(7), nil, nil).
		WillReturnRows(sqlmock.NewRows([]string{"count"}).AddRow(2))
	mock.ExpectQuery(`ListSessionsByUser|ORDER BY COALESCE\(rt\.last_used_at, rt\.created_at\) DESC`).
		WithArgs(uint64(7), int32(200), int32(0), nil, nil).
		WillReturnRows(sqlmock.NewRows([]string{
			"id", "user_id", "username", "display_name", "device_id", "device_name",
			"login_method", "ip", "user_agent", "expires_at", "last_used_at", "created_at",
		}).AddRow(
			11, uint64(7), "admin", "管理员", "d1", "Chrome",
			"password", "127.0.0.1", "Mozilla/5.0", expires, sql.NullTime{}, created,
		).AddRow(
			12, uint64(7), "admin", "管理员", "d2", "Edge",
			"password", "8.8.8.8", "Mozilla/5.0", expires, sql.NullTime{}, created,
		))
	mock.ExpectQuery(`FindRefreshSessionByID|rt\.id = \$1`).
		WithArgs(int64(11)).
		WillReturnRows(sqlmock.NewRows([]string{
			"id", "user_id", "tenant_id", "username", "token_hash", "family_id", "expires_at", "revoked_at",
		}).AddRow(
			int64(11), uint64(7), sql.NullInt64{}, "admin", "hash", "family", expires, sql.NullTime{},
		))

	handler := listSessionsHandler(&app.Context{
		Config: app.ConfigView{RefreshCookieName: "ua_refresh_token"},
		Auth:   store.NewAuthRepository(&store.DB{DB: db}),
		Tokens: tokens,
	})
	req := httptest.NewRequest(http.MethodGet, "/api/system/sessions?userId=7&page=1&pageSize=200", nil)
	req.Header.Set("Authorization", "Bearer "+access)
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("status=%d body=%s", rec.Code, rec.Body.String())
	}

	var envelope struct {
		Data struct {
			CurrentSessionID uint64 `json:"currentSessionId"`
			Items            []struct {
				ID        uint64 `json:"id"`
				IsCurrent bool   `json:"isCurrent"`
			} `json:"items"`
		} `json:"data"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &envelope); err != nil {
		t.Fatalf("decode: %v body=%s", err, rec.Body.String())
	}
	if envelope.Data.CurrentSessionID != 11 {
		t.Fatalf("currentSessionId=%d, want 11", envelope.Data.CurrentSessionID)
	}
	var marked bool
	for _, item := range envelope.Data.Items {
		if item.ID == 11 {
			marked = item.IsCurrent
		}
		if item.ID == 12 && item.IsCurrent {
			t.Fatal("non-current token must not be marked isCurrent")
		}
	}
	if !marked {
		t.Fatal("expected item 11 isCurrent=true from access sid")
	}
	if err := db.Close(); err != nil {
		t.Fatalf("close db: %v", err)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatalf("sql expectations: %v", err)
	}
}

func TestRevokeSessionsBatchHandlerRejectsCurrentCookieSession(t *testing.T) {
	db, mock, err := sqlmock.New()
	if err != nil {
		t.Fatalf("sqlmock: %v", err)
	}
	defer func() { _ = db.Close() }()
	mock.MatchExpectationsInOrder(false)
	mock.ExpectClose()

	mock.ExpectQuery(`FROM sys_refresh_token rt`).
		WithArgs(security.HashOpaqueToken("live-refresh")).
		WillReturnRows(sqlmock.NewRows([]string{
			"id", "user_id", "tenant_id", "username", "token_hash", "family_id", "expires_at", "revoked_at",
		}).AddRow(
			int64(11), uint64(7), sql.NullInt64{}, "admin", security.HashOpaqueToken("live-refresh"),
			"family", time.Now().Add(time.Hour), sql.NullTime{},
		))

	raw, err := json.Marshal(map[string]any{"ids": []uint64{11, 12}})
	if err != nil {
		t.Fatalf("marshal: %v", err)
	}
	handler := revokeSessionsBatchHandler(&app.Context{
		Config: app.ConfigView{RefreshCookieName: "ua_refresh_token"},
		Auth:   store.NewAuthRepository(&store.DB{DB: db}),
	})
	req := httptest.NewRequest(http.MethodPost, "/api/system/sessions/revoke-batch", bytes.NewReader(raw))
	req.Header.Set("Content-Type", "application/json")
	req.AddCookie(&http.Cookie{Name: "ua_refresh_token", Value: "live-refresh"})
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusConflict {
		t.Fatalf("status=%d body=%s, want 409", rec.Code, rec.Body.String())
	}
}
