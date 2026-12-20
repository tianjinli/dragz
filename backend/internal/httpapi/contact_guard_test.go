package httpapi

import (
	"database/sql"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"dragz-admin/backend/internal/app"
	"dragz-admin/backend/internal/pkg/ctxkey"
	"dragz-admin/backend/internal/store"
	"dragz-admin/backend/platform/mailer"

	"github.com/DATA-DOG/go-sqlmock"
)

// The send-code handler refuses when the delivery channel is unconfigured, but
// codes minted before the config was cancelled stay in the cache until their
// TTL ends. The submit handlers must therefore re-check the channel at
// consume time; otherwise a cancelled SMS/SMTP config can still be bypassed
// with a leftover code.

func contactGuardRequest(method, target, body string) *http.Request {
	req := httptest.NewRequest(method, target, strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	return req.WithContext(ctxkey.WithUserID(req.Context(), 42))
}

func decodeContactGuardEnvelope(t *testing.T, rec *httptest.ResponseRecorder) (code int, message string) {
	t.Helper()
	var payload struct {
		Code    int    `json:"code"`
		Message string `json:"message"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &payload); err != nil {
		t.Fatalf("decode: %v", err)
	}
	return payload.Code, payload.Message
}

func TestUpdateMobileRefusesWhenSmsUnconfiguredEvenWithCode(t *testing.T) {
	box := newSmsTestSecretBox(t)
	db, mock, err := sqlmock.New()
	if err != nil {
		t.Fatalf("sqlmock: %v", err)
	}
	defer func() {
		mock.ExpectClose()
		if err := db.Close(); err != nil {
			t.Fatalf("close db: %v", err)
		}
	}()
	repo := store.NewAuthRepository(&store.DB{DB: db})
	ctx := &app.Context{
		Auth:  repo,
		Sms:   app.NewConfigSmsSender(repo, box),
		Cache: nil, // must never be reached: the configured check runs first
	}
	// No default gateway: the cancelled/deleted SMS config row is gone.
	mock.ExpectQuery(`FROM sys_sms_config`).WillReturnError(sql.ErrNoRows)

	req := contactGuardRequest(http.MethodPut, "/api/auth/mobile", `{"mobile":"13900139000","code":"123456"}`)
	rec := httptest.NewRecorder()
	updateMobileHandler(ctx)(rec, req)

	if rec.Code != http.StatusServiceUnavailable {
		t.Fatalf("status = %d body=%s", rec.Code, rec.Body.String())
	}
	_, message := decodeContactGuardEnvelope(t, rec)
	if message != "errors.sms_unconfigured" {
		t.Fatalf("message = %q, want errors.sms_unconfigured", message)
	}
}

func TestUpdateEmailRefusesWhenMailUnconfiguredEvenWithCode(t *testing.T) {
	ctx := &app.Context{
		Mailer: mailer.Unconfigured{},
		Cache:  nil, // must never be reached: the configured check runs first
	}

	req := contactGuardRequest(http.MethodPut, "/api/auth/email", `{"email":"new@example.com","code":"123456"}`)
	rec := httptest.NewRecorder()
	updateEmailHandler(ctx)(rec, req)

	if rec.Code != http.StatusServiceUnavailable {
		t.Fatalf("status = %d body=%s", rec.Code, rec.Body.String())
	}
	_, message := decodeContactGuardEnvelope(t, rec)
	if message != "errors.mail_unconfigured" {
		t.Fatalf("message = %q, want errors.mail_unconfigured", message)
	}
}
