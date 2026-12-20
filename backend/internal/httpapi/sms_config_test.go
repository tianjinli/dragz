package httpapi

import (
	"database/sql"
	"encoding/base64"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/DATA-DOG/go-sqlmock"
	"github.com/zeromicro/go-zero/rest/pathvar"

	"dragz-admin/backend/internal/app"
	"dragz-admin/backend/internal/security"
	"dragz-admin/backend/internal/store"
)

func smsConfigColumns() []string {
	return []string{
		"id", "name", "provider", "access_key_encrypted", "secret_key_encrypted",
		"sign_name", "template_id", "app_id", "region", "endpoint",
		"is_default", "enabled", "updated_at",
	}
}

func smsConfigRows(isDefault, enabled bool, accessKey, secretKey string) *sqlmock.Rows {
	return sqlmock.NewRows(smsConfigColumns()).
		AddRow(7, "阿里云短信", "aliyun", accessKey, secretKey, "签名", "SMS_1", "", "cn-hangzhou", "", isDefault, enabled, time.Now())
}

func newSmsTestSecretBox(t *testing.T) *security.SecretBox {
	t.Helper()
	box, err := security.NewSecretBox(base64.StdEncoding.EncodeToString(make([]byte, 32)))
	if err != nil {
		t.Fatalf("new secret box: %v", err)
	}
	return box
}

func newSmsTestContext(t *testing.T, box *security.SecretBox) (*app.Context, sqlmock.Sqlmock, *sql.DB) {
	t.Helper()
	db, mock, err := sqlmock.New()
	if err != nil {
		t.Fatalf("sqlmock: %v", err)
	}
	ctx := &app.Context{Auth: store.NewAuthRepository(&store.DB{DB: db}), Secrets: box}
	return ctx, mock, db
}

func expectSmsTxStart(mock sqlmock.Sqlmock) {
	mock.ExpectBegin()
	mock.ExpectExec(`SELECT set_config\('app\.tenant_id'`).
		WithArgs("0").
		WillReturnResult(sqlmock.NewResult(0, 0))
	mock.ExpectExec(`SELECT set_config\('app\.rls_bypass'`).
		WithArgs("false").
		WillReturnResult(sqlmock.NewResult(0, 0))
}

func closeSmsMock(t *testing.T, db *sql.DB, mock sqlmock.Sqlmock) {
	t.Helper()
	if err := db.Close(); err != nil {
		t.Fatalf("close db: %v", err)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatalf("sql expectations: %v", err)
	}
}

func smsConfigJSONRequest(method, target, body, id string) *http.Request {
	req := httptest.NewRequest(method, target, strings.NewReader(body))
	if body != "" {
		req.Header.Set("Content-Type", "application/json")
	}
	if id != "" {
		req = pathvar.WithVars(req, map[string]string{"id": id})
	}
	return req
}

func TestValidateSmsConfig(t *testing.T) {
	base := saveSmsConfigRequest{
		Name: "主短信", Provider: "aliyun", AccessKey: "ak", SecretKey: "sk", SignName: "签名",
	}
	tests := []struct {
		name    string
		mutate  func(*saveSmsConfigRequest)
		want    bool
		wantMsg string
	}{
		{name: "valid aliyun", mutate: func(*saveSmsConfigRequest) {}, want: true},
		{
			name:   "valid tencent",
			mutate: func(r *saveSmsConfigRequest) { r.Provider = "tencent"; r.AppID = "1400000000" },
			want:   true,
		},
		{
			name:    "tencent missing app id",
			mutate:  func(r *saveSmsConfigRequest) { r.Provider = "tencent" },
			wantMsg: "errors.sms_config_appid_required",
		},
		{
			name: "valid custom",
			mutate: func(r *saveSmsConfigRequest) {
				r.Provider = "custom"
				r.Endpoint = "https://relay.example.com/sms"
			},
			want: true,
		},
		{
			name:    "custom missing endpoint",
			mutate:  func(r *saveSmsConfigRequest) { r.Provider = "custom" },
			wantMsg: "errors.sms_config_endpoint_required",
		},
		{
			name: "custom endpoint not absolute url",
			mutate: func(r *saveSmsConfigRequest) {
				r.Provider = "custom"
				r.Endpoint = "relay.example.com/sms"
			},
			wantMsg: "errors.sms_config_endpoint_invalid",
		},
		{name: "missing name", mutate: func(r *saveSmsConfigRequest) { r.Name = " " }, wantMsg: "errors.sms_config_fields_invalid"},
		{name: "unsupported provider", mutate: func(r *saveSmsConfigRequest) { r.Provider = "twilio" }, wantMsg: "errors.sms_config_provider_invalid"},
		{name: "missing access key", mutate: func(r *saveSmsConfigRequest) { r.AccessKey = " " }, wantMsg: "errors.sms_config_keys_required"},
		{name: "missing secret key", mutate: func(r *saveSmsConfigRequest) { r.SecretKey = " " }, wantMsg: "errors.sms_config_keys_required"},
		{name: "missing sign name", mutate: func(r *saveSmsConfigRequest) { r.SignName = " " }, wantMsg: "errors.sms_config_signname_required"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			reqBody := base
			tc.mutate(&reqBody)
			rec := httptest.NewRecorder()
			req := httptest.NewRequest(http.MethodPost, "/api/system/sms-configs", nil)
			if got := validateSmsConfig(rec, req, reqBody); got != tc.want {
				t.Fatalf("validateSmsConfig = %v, want %v (status %d body %s)", got, tc.want, rec.Code, rec.Body.String())
			}
			if !tc.want {
				if body := decodeEnvelope(t, rec); body.Message != tc.wantMsg {
					t.Fatalf("message = %q, want %q", body.Message, tc.wantMsg)
				}
			}
		})
	}
}

func TestSmsConfigInputTrimsText(t *testing.T) {
	input := smsConfigInput(saveSmsConfigRequest{
		Name: " 主短信 ", Provider: "tencent", AccessKey: "cipher-ak", SecretKey: "cipher-sk",
		SignName: " 签名 ", TemplateID: " SMS_9 ", AppID: " 1400000000 ", Region: " ap-guangzhou ", Endpoint: " https://sms.example.com ",
		IsDefault: true, Enabled: true,
	}, "cipher-ak", "cipher-sk")
	if input.Name != "主短信" || input.SignName != "签名" || input.TemplateID != "SMS_9" ||
		input.AppID != "1400000000" || input.Region != "ap-guangzhou" || input.Endpoint != "https://sms.example.com" {
		t.Fatalf("input not trimmed: %+v", input)
	}
	if input.Provider != "tencent" || input.AccessKeyEncrypted != "cipher-ak" ||
		input.SecretKeyEncrypted != "cipher-sk" || !input.IsDefault || !input.Enabled {
		t.Fatalf("input lost values: %+v", input)
	}
}

func TestListSmsConfigsHandlerDecryptsSecrets(t *testing.T) {
	box := newSmsTestSecretBox(t)
	encAccess, err := box.Encrypt("ak-plain")
	if err != nil {
		t.Fatalf("encrypt access key: %v", err)
	}
	encSecret, err := box.Encrypt("sk-plain")
	if err != nil {
		t.Fatalf("encrypt secret key: %v", err)
	}
	ctx, mock, db := newSmsTestContext(t, box)
	rows := sqlmock.NewRows(smsConfigColumns()).
		AddRow(7, "主短信", "aliyun", encAccess, encSecret, "签名", "SMS_1", "", "", "", true, true, time.Now()).
		AddRow(8, "坏密钥", "tencent", "not-encrypted", "not-encrypted", "", "", "", "", "", false, true, time.Now())
	mock.ExpectQuery(`SELECT id, name, provider`).WillReturnRows(rows)
	mock.ExpectClose()

	rec := httptest.NewRecorder()
	listSmsConfigsHandler(ctx)(rec, httptest.NewRequest(http.MethodGet, "/api/system/sms-configs", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, body %s", rec.Code, rec.Body.String())
	}
	var body struct {
		Code int `json:"code"`
		Data []struct {
			ID        uint64 `json:"id"`
			AccessKey string `json:"accessKey"`
			SecretKey string `json:"secretKey"`
		} `json:"data"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatalf("decode list: %v", err)
	}
	if len(body.Data) != 2 {
		t.Fatalf("items = %d, want 2", len(body.Data))
	}
	if body.Data[0].AccessKey != "ak-plain" || body.Data[0].SecretKey != "sk-plain" {
		t.Fatalf("secrets not decrypted for edit: %+v", body.Data[0])
	}
	// Undecryptable values degrade to empty so the edit form can ask for them again.
	if body.Data[1].AccessKey != "" || body.Data[1].SecretKey != "" {
		t.Fatalf("undecryptable secrets should be blank: %+v", body.Data[1])
	}
	closeSmsMock(t, db, mock)
}

func TestListSmsConfigsHandlerReportsLoadFailure(t *testing.T) {
	ctx, mock, db := newSmsTestContext(t, newSmsTestSecretBox(t))
	mock.ExpectQuery(`SELECT id, name, provider`).WillReturnError(errors.New("boom"))
	mock.ExpectClose()

	rec := httptest.NewRecorder()
	listSmsConfigsHandler(ctx)(rec, httptest.NewRequest(http.MethodGet, "/api/system/sms-configs", nil))
	if rec.Code != http.StatusInternalServerError {
		t.Fatalf("status = %d, want 500", rec.Code)
	}
	if body := decodeEnvelope(t, rec); body.Message != "errors.sms_config_load_failed" {
		t.Fatalf("message = %q", body.Message)
	}
	closeSmsMock(t, db, mock)
}

func TestCreateSmsConfigHandler(t *testing.T) {
	box := newSmsTestSecretBox(t)
	payload := `{"name":" 主短信 ","provider":"aliyun","accessKey":"ak","secretKey":"sk","signName":" 签名 ","templateId":" SMS_1 ","region":" cn-hangzhou ","endpoint":"","isDefault":false,"enabled":true}`

	t.Run("inserts encrypted config", func(t *testing.T) {
		ctx, mock, db := newSmsTestContext(t, box)
		expectSmsTxStart(mock)
		mock.ExpectQuery(`INSERT INTO sys_sms_config`).
			WithArgs("主短信", "aliyun", sqlmock.AnyArg(), sqlmock.AnyArg(), "签名", "SMS_1", "", "cn-hangzhou", "", false, true, uint64(0)).
			WillReturnRows(sqlmock.NewRows([]string{"id"}).AddRow(9))
		mock.ExpectCommit()
		mock.ExpectClose()

		rec := httptest.NewRecorder()
		createSmsConfigHandler(ctx)(rec, smsConfigJSONRequest(http.MethodPost, "/api/system/sms-configs", payload, ""))
		if rec.Code != http.StatusOK {
			t.Fatalf("status = %d, body %s", rec.Code, rec.Body.String())
		}
		var body struct {
			Code int `json:"code"`
			Data struct {
				ID uint64 `json:"id"`
			} `json:"data"`
		}
		if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
			t.Fatalf("decode create: %v", err)
		}
		if body.Data.ID != 9 {
			t.Fatalf("id = %d, want 9", body.Data.ID)
		}
		closeSmsMock(t, db, mock)
	})

	t.Run("rejects missing keys", func(t *testing.T) {
		ctx := &app.Context{}
		rec := httptest.NewRecorder()
		bad := `{"name":"主短信","provider":"aliyun","accessKey":"","secretKey":"","enabled":true}`
		createSmsConfigHandler(ctx)(rec, smsConfigJSONRequest(http.MethodPost, "/api/system/sms-configs", bad, ""))
		if rec.Code != http.StatusBadRequest {
			t.Fatalf("status = %d, want 400", rec.Code)
		}
		if body := decodeEnvelope(t, rec); body.Message != "errors.sms_config_keys_required" {
			t.Fatalf("message = %q", body.Message)
		}
	})
}

func TestUpdateSmsConfigHandler(t *testing.T) {
	box := newSmsTestSecretBox(t)
	payload := `{"name":"阿里云短信","provider":"aliyun","accessKey":"ak","secretKey":"sk","signName":"签名","templateId":"SMS_1","region":"cn-hangzhou","endpoint":"","isDefault":false,"enabled":true}`

	t.Run("updates config", func(t *testing.T) {
		ctx, mock, db := newSmsTestContext(t, box)
		expectSmsTxStart(mock)
		mock.ExpectQuery(`SELECT id, name, provider`).WithArgs(int64(7)).WillReturnRows(smsConfigRows(false, true, "enc:ak", "enc:sk"))
		mock.ExpectExec(`UPDATE sys_sms_config SET name = \$1, provider = \$2`).
			WithArgs("阿里云短信", "aliyun", sqlmock.AnyArg(), sqlmock.AnyArg(), "签名", "SMS_1", "", "cn-hangzhou", "", false, true, uint64(0), int64(7)).
			WillReturnResult(sqlmock.NewResult(0, 1))
		mock.ExpectCommit()
		mock.ExpectClose()

		rec := httptest.NewRecorder()
		updateSmsConfigHandler(ctx)(rec, smsConfigJSONRequest(http.MethodPut, "/api/system/sms-configs/7", payload, "7"))
		if rec.Code != http.StatusOK {
			t.Fatalf("status = %d, body %s", rec.Code, rec.Body.String())
		}
		if body := decodeEnvelope(t, rec); body.Code != 0 {
			t.Fatalf("code = %d", body.Code)
		}
		closeSmsMock(t, db, mock)
	})

	t.Run("reports default protection conflict", func(t *testing.T) {
		ctx, mock, db := newSmsTestContext(t, box)
		expectSmsTxStart(mock)
		mock.ExpectQuery(`SELECT id, name, provider`).WithArgs(int64(7)).WillReturnRows(smsConfigRows(true, true, "enc:ak", "enc:sk"))
		mock.ExpectRollback()
		mock.ExpectClose()

		disabled := `{"name":"阿里云短信","provider":"aliyun","accessKey":"ak","secretKey":"sk","signName":"签名","isDefault":true,"enabled":false}`
		rec := httptest.NewRecorder()
		updateSmsConfigHandler(ctx)(rec, smsConfigJSONRequest(http.MethodPut, "/api/system/sms-configs/7", disabled, "7"))
		if rec.Code != http.StatusConflict {
			t.Fatalf("status = %d, want 409", rec.Code)
		}
		if body := decodeEnvelope(t, rec); body.Message != "errors.sms_config_default_protected" {
			t.Fatalf("message = %q", body.Message)
		}
		closeSmsMock(t, db, mock)
	})
}

func TestUpdateSmsConfigStatusHandler(t *testing.T) {
	box := newSmsTestSecretBox(t)
	payload := `{"enabled":false}`

	t.Run("toggles status", func(t *testing.T) {
		ctx, mock, db := newSmsTestContext(t, box)
		expectSmsTxStart(mock)
		mock.ExpectQuery(`SELECT id, name, provider`).WithArgs(int64(7)).WillReturnRows(smsConfigRows(false, true, "enc:ak", "enc:sk"))
		mock.ExpectExec(`UPDATE sys_sms_config SET enabled`).
			WithArgs(int64(7), false, uint64(0)).
			WillReturnResult(sqlmock.NewResult(0, 1))
		mock.ExpectCommit()
		mock.ExpectClose()

		rec := httptest.NewRecorder()
		updateSmsConfigStatusHandler(ctx)(rec, smsConfigJSONRequest(http.MethodPut, "/api/system/sms-configs/7/enabled", payload, "7"))
		if rec.Code != http.StatusOK {
			t.Fatalf("status = %d, body %s", rec.Code, rec.Body.String())
		}
		closeSmsMock(t, db, mock)
	})

	t.Run("rejects disabling default", func(t *testing.T) {
		ctx, mock, db := newSmsTestContext(t, box)
		expectSmsTxStart(mock)
		mock.ExpectQuery(`SELECT id, name, provider`).WithArgs(int64(7)).WillReturnRows(smsConfigRows(true, true, "enc:ak", "enc:sk"))
		mock.ExpectRollback()
		mock.ExpectClose()

		rec := httptest.NewRecorder()
		updateSmsConfigStatusHandler(ctx)(rec, smsConfigJSONRequest(http.MethodPut, "/api/system/sms-configs/7/enabled", payload, "7"))
		if rec.Code != http.StatusConflict {
			t.Fatalf("status = %d, want 409", rec.Code)
		}
		if body := decodeEnvelope(t, rec); body.Message != "errors.sms_config_default_protected" {
			t.Fatalf("message = %q", body.Message)
		}
		closeSmsMock(t, db, mock)
	})
}

func TestSetDefaultSmsConfigHandler(t *testing.T) {
	box := newSmsTestSecretBox(t)

	t.Run("promotes enabled config", func(t *testing.T) {
		ctx, mock, db := newSmsTestContext(t, box)
		expectSmsTxStart(mock)
		mock.ExpectQuery(`SELECT id, name, provider`).WithArgs(int64(7)).WillReturnRows(smsConfigRows(false, true, "enc:ak", "enc:sk"))
		mock.ExpectExec(`UPDATE sys_sms_config SET is_default = FALSE WHERE id <> \$1`).
			WithArgs(int64(7)).
			WillReturnResult(sqlmock.NewResult(0, 1))
		mock.ExpectExec(`UPDATE sys_sms_config SET is_default = TRUE`).
			WithArgs(int64(7), uint64(0)).
			WillReturnResult(sqlmock.NewResult(0, 1))
		mock.ExpectCommit()
		mock.ExpectClose()

		rec := httptest.NewRecorder()
		setDefaultSmsConfigHandler(ctx)(rec, smsConfigJSONRequest(http.MethodPut, "/api/system/sms-configs/7/default", "", "7"))
		if rec.Code != http.StatusOK {
			t.Fatalf("status = %d, body %s", rec.Code, rec.Body.String())
		}
		closeSmsMock(t, db, mock)
	})

	t.Run("rejects disabled config", func(t *testing.T) {
		ctx, mock, db := newSmsTestContext(t, box)
		expectSmsTxStart(mock)
		mock.ExpectQuery(`SELECT id, name, provider`).WithArgs(int64(7)).WillReturnRows(smsConfigRows(false, false, "enc:ak", "enc:sk"))
		mock.ExpectRollback()
		mock.ExpectClose()

		rec := httptest.NewRecorder()
		setDefaultSmsConfigHandler(ctx)(rec, smsConfigJSONRequest(http.MethodPut, "/api/system/sms-configs/7/default", "", "7"))
		if rec.Code != http.StatusConflict {
			t.Fatalf("status = %d, want 409", rec.Code)
		}
		if body := decodeEnvelope(t, rec); body.Message != "errors.sms_config_default_requires_enabled" {
			t.Fatalf("message = %q", body.Message)
		}
		closeSmsMock(t, db, mock)
	})
}

func TestUnsetDefaultSmsConfigHandler(t *testing.T) {
	ctx, mock, db := newSmsTestContext(t, newSmsTestSecretBox(t))
	expectSmsTxStart(mock)
	mock.ExpectExec(`UPDATE sys_sms_config SET is_default = FALSE, updated_by`).
		WithArgs(int64(7), uint64(0)).
		WillReturnResult(sqlmock.NewResult(0, 1))
	mock.ExpectCommit()
	mock.ExpectClose()

	rec := httptest.NewRecorder()
	unsetDefaultSmsConfigHandler(ctx)(rec, smsConfigJSONRequest(http.MethodDelete, "/api/system/sms-configs/7/default", "", "7"))
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, body %s", rec.Code, rec.Body.String())
	}
	closeSmsMock(t, db, mock)
}

func TestDeleteSmsConfigHandler(t *testing.T) {
	box := newSmsTestSecretBox(t)

	t.Run("soft deletes non-default config", func(t *testing.T) {
		ctx, mock, db := newSmsTestContext(t, box)
		expectSmsTxStart(mock)
		mock.ExpectQuery(`SELECT id, name, provider`).WithArgs(int64(7)).WillReturnRows(smsConfigRows(false, true, "enc:ak", "enc:sk"))
		mock.ExpectExec(`UPDATE sys_sms_config SET deleted_at = NOW\(\)`).
			WithArgs(int64(7), uint64(0)).
			WillReturnResult(sqlmock.NewResult(0, 1))
		mock.ExpectCommit()
		mock.ExpectClose()

		rec := httptest.NewRecorder()
		deleteSmsConfigHandler(ctx)(rec, smsConfigJSONRequest(http.MethodDelete, "/api/system/sms-configs/7", "", "7"))
		if rec.Code != http.StatusOK {
			t.Fatalf("status = %d, body %s", rec.Code, rec.Body.String())
		}
		closeSmsMock(t, db, mock)
	})

	t.Run("reports default protection conflict", func(t *testing.T) {
		ctx, mock, db := newSmsTestContext(t, box)
		expectSmsTxStart(mock)
		mock.ExpectQuery(`SELECT id, name, provider`).WithArgs(int64(7)).WillReturnRows(smsConfigRows(true, true, "enc:ak", "enc:sk"))
		mock.ExpectRollback()
		mock.ExpectClose()

		rec := httptest.NewRecorder()
		deleteSmsConfigHandler(ctx)(rec, smsConfigJSONRequest(http.MethodDelete, "/api/system/sms-configs/7", "", "7"))
		if rec.Code != http.StatusConflict {
			t.Fatalf("status = %d, want 409", rec.Code)
		}
		if body := decodeEnvelope(t, rec); body.Message != "errors.sms_config_default_protected" {
			t.Fatalf("message = %q", body.Message)
		}
		closeSmsMock(t, db, mock)
	})
}
