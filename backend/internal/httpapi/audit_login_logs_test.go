package httpapi

import (
	"database/sql"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/DATA-DOG/go-sqlmock"

	"dragz-admin/backend/internal/app"
	"dragz-admin/backend/internal/store"
)

func TestListLoginLogsHandlerRejectsInvalidTimeRange(t *testing.T) {
	for _, parameter := range []string{"loginFrom", "loginTo"} {
		t.Run(parameter, func(t *testing.T) {
			handler := listLoginLogsHandler(&app.Context{})
			req := httptest.NewRequest(http.MethodGet, "/api/system/logs/login?"+parameter+"=not-a-time", nil)
			rec := httptest.NewRecorder()
			handler.ServeHTTP(rec, req)
			if rec.Code != http.StatusBadRequest {
				t.Fatalf("status=%d body=%s, want 400", rec.Code, rec.Body.String())
			}
		})
	}
}

func TestListLoginLogsHandlerPassesFiltersAndReturnsDisplayFields(t *testing.T) {
	db, mock, err := sqlmock.New()
	if err != nil {
		t.Fatalf("sqlmock: %v", err)
	}
	mock.MatchExpectationsInOrder(false)
	mock.ExpectClose()

	createdFrom := time.Date(2026, 11, 29, 0, 0, 0, 0, time.UTC)
	createdTo := time.Date(2026, 11, 29, 23, 59, 59, 0, time.UTC)
	createdAt := time.Date(2026, 11, 29, 8, 30, 0, 0, time.UTC)
	username := sql.NullString{String: "%admin%", Valid: true}
	ip := sql.NullString{String: "%10.%", Valid: true}
	loginMethod := sql.NullString{String: "oauth:github", Valid: true}
	success := sql.NullBool{Bool: false, Valid: true}
	from := sql.NullTime{Time: createdFrom, Valid: true}
	to := sql.NullTime{Time: createdTo, Valid: true}

	mock.ExpectQuery(`COUNT\(\*\) FROM sys_login_log l`).
		WithArgs(nil, success, username, ip, loginMethod, from, to).
		WillReturnRows(sqlmock.NewRows([]string{"count"}).AddRow(1))
	mock.ExpectQuery(`FROM sys_login_log l[\s\S]+LEFT JOIN sys_user u`).
		WithArgs(int32(20), int32(0), nil, success, username, ip, loginMethod, from, to).
		WillReturnRows(sqlmock.NewRows([]string{
			"id", "user_id", "username", "login_method", "success", "failure_reason",
			"ip", "location", "user_agent", "is_suspicious", "created_at", "nickname",
		}).AddRow(
			11, sql.NullInt64{Int64: 7, Valid: true}, "admin", "oauth:github", false,
			"Invalid credentials", "10.0.0.8", "", "Mozilla/5.0", false, createdAt, "管理员",
		))

	handler := listLoginLogsHandler(&app.Context{Auth: store.NewAuthRepository(&store.DB{DB: db})})
	req := httptest.NewRequest(http.MethodGet,
		"/api/system/logs/login?username=admin&ip=10.&loginMethod=oauth:github&success=false&loginFrom="+
			createdFrom.Format(time.RFC3339)+"&loginTo="+createdTo.Format(time.RFC3339), nil)
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("status=%d body=%s", rec.Code, rec.Body.String())
	}

	var envelope struct {
		Data struct {
			Items []struct {
				Nickname      string `json:"Nickname"`
				LoginMethod   string `json:"loginMethod"`
				FailureReason string `json:"failureReason"`
				Location      string `json:"location"`
			} `json:"items"`
		} `json:"data"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &envelope); err != nil {
		t.Fatalf("decode response: %v", err)
	}
	if len(envelope.Data.Items) != 1 {
		t.Fatalf("items=%+v, want one row", envelope.Data.Items)
	}
	got := envelope.Data.Items[0]
	if got.Nickname != "管理员" || got.LoginMethod != "oauth:github" || got.FailureReason != "Invalid credentials" || got.Location != "ipgeo.private" {
		t.Fatalf("unexpected response row: %+v", got)
	}
	if err := db.Close(); err != nil {
		t.Fatalf("close db: %v", err)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatalf("sql expectations: %v", err)
	}
}
