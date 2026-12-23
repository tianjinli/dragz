package httpapi

import (
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/DATA-DOG/go-sqlmock"

	"dragz-admin/backend/internal/app"
	"dragz-admin/backend/internal/security"
	"dragz-admin/backend/internal/store"
)

// A signed-in session starting an OAuth flow must be recognised so the
// callback can bind directly to that account. Invalid/absent tokens must not
// block the anonymous flow (they simply yield no bound user).
func TestOptionalCurrentUserID(t *testing.T) {
	tokens := security.NewTokenManager("test-secret", "dragz", 3600, 7200)
	pair, err := tokens.Issue(42, "admin", 0, 0, 0)
	if err != nil {
		t.Fatalf("issue token: %v", err)
	}

	newUserRows := func(enabled bool, tokenVersion int64) *sqlmock.Rows {
		return sqlmock.NewRows([]string{
			"id", "username", "password_hash", "nickname", "email", "mobile",
			"enabled", "is_super_admin", "must_change_password", "password_usable", "failed_login_count", "locked_until", "token_version", "avatar_file_id",
			"gender", "birthday", "bio", "created_at", "updated_at", "last_login_at", "password_changed_at",
		}).AddRow(42, "admin", "hash", "Admin", "", "", enabled, 0, 0, true, 0, nil, tokenVersion, nil, 0, nil, "", time.Now(), time.Now(), nil, nil)
	}

	t.Run("no bearer token", func(t *testing.T) {
		ctx := &app.Context{}
		req := httptest.NewRequest(http.MethodGet, "/api/auth/oauth/1/start", nil)
		if id, ok := optionalCurrentUserID(ctx, req); ok || id != 0 {
			t.Fatalf("got (%d, %v), want (0, false)", id, ok)
		}
	})

	t.Run("valid token resolves user", func(t *testing.T) {
		db, mock, err := sqlmock.New()
		if err != nil {
			t.Fatalf("sqlmock: %v", err)
		}
		defer db.Close()
		mock.ExpectQuery("SELECT id, username").WithArgs(int64(42)).WillReturnRows(newUserRows(true, 0))
		ctx := &app.Context{Tokens: tokens, Auth: store.NewAuthRepository(&store.DB{DB: db})}
		req := httptest.NewRequest(http.MethodGet, "/api/auth/oauth/1/start", nil)
		req.Header.Set("Authorization", "Bearer "+pair.AccessToken)
		id, ok := optionalCurrentUserID(ctx, req)
		if !ok || id != 42 {
			t.Fatalf("got (%d, %v), want (42, true)", id, ok)
		}
	})

	t.Run("disabled user is not bound", func(t *testing.T) {
		db, mock, err := sqlmock.New()
		if err != nil {
			t.Fatalf("sqlmock: %v", err)
		}
		defer db.Close()
		mock.ExpectQuery("SELECT id, username").WithArgs(int64(42)).WillReturnRows(newUserRows(false, 0))
		ctx := &app.Context{Tokens: tokens, Auth: store.NewAuthRepository(&store.DB{DB: db})}
		req := httptest.NewRequest(http.MethodGet, "/api/auth/oauth/1/start", nil)
		req.Header.Set("Authorization", "Bearer "+pair.AccessToken)
		if id, ok := optionalCurrentUserID(ctx, req); ok || id != 0 {
			t.Fatalf("got (%d, %v), want (0, false)", id, ok)
		}
	})

	t.Run("token version mismatch is not bound", func(t *testing.T) {
		db, mock, err := sqlmock.New()
		if err != nil {
			t.Fatalf("sqlmock: %v", err)
		}
		defer db.Close()
		mock.ExpectQuery("SELECT id, username").WithArgs(int64(42)).WillReturnRows(newUserRows(true, 9))
		ctx := &app.Context{Tokens: tokens, Auth: store.NewAuthRepository(&store.DB{DB: db})}
		req := httptest.NewRequest(http.MethodGet, "/api/auth/oauth/1/start", nil)
		req.Header.Set("Authorization", "Bearer "+pair.AccessToken)
		if id, ok := optionalCurrentUserID(ctx, req); ok || id != 0 {
			t.Fatalf("got (%d, %v), want (0, false)", id, ok)
		}
	})
}
