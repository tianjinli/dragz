package store

import (
	"context"
	"database/sql"
	"errors"
	"testing"
	"time"

	"github.com/DATA-DOG/go-sqlmock"
)

func smsConfigRows(defaultRow bool) *sqlmock.Rows {
	return sqlmock.NewRows([]string{
		"id", "name", "provider", "access_key_encrypted", "secret_key_encrypted",
		"sign_name", "template_id", "app_id", "region", "endpoint",
		"is_default", "enabled", "updated_at",
	}).AddRow(7, "阿里云短信", "aliyun", "enc:ak", "enc:sk", "签名", "SMS_1", "", "", "", defaultRow, true, time.Now())
}

func expectSmsConfigTxStart(mock sqlmock.Sqlmock) {
	mock.ExpectBegin()
	mock.ExpectExec(`SELECT set_config\('app\.tenant_id'`).
		WithArgs("0").
		WillReturnResult(sqlmock.NewResult(0, 0))
	mock.ExpectExec(`SELECT set_config\('app\.rls_bypass'`).
		WithArgs("false").
		WillReturnResult(sqlmock.NewResult(0, 0))
}

func TestCreateSmsConfigRejectsDisabledDefault(t *testing.T) {
	db, mock, err := sqlmock.New()
	if err != nil {
		t.Fatalf("sqlmock: %v", err)
	}
	expectSmsConfigTxStart(mock)
	mock.ExpectRollback()
	mock.ExpectClose()

	repo := NewAuthRepository(&DB{DB: db})
	_, err = repo.CreateSmsConfig(context.Background(), SaveSmsConfigInput{
		Name: "短信", IsDefault: true, Enabled: false,
	}, 1)
	if !errors.Is(err, ErrDefaultSmsDisabled) {
		t.Fatalf("expected ErrDefaultSmsDisabled, got %v", err)
	}
	if err := db.Close(); err != nil {
		t.Fatalf("close db: %v", err)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatalf("sql expectations: %v", err)
	}
}

func TestListSmsConfigsKeepsCiphertextForHandler(t *testing.T) {
	db, mock, err := sqlmock.New()
	if err != nil {
		t.Fatalf("sqlmock: %v", err)
	}
	mock.ExpectQuery(`SELECT id, name, provider`).
		WillReturnRows(sqlmock.NewRows([]string{
			"id", "name", "provider", "access_key_encrypted", "secret_key_encrypted",
			"sign_name", "template_id", "app_id", "region", "endpoint",
			"is_default", "enabled", "updated_at",
		}).AddRow(7, "阿里云短信", "aliyun", "enc:ak", "enc:sk", "签名", "SMS_1", "", "", "", true, true, time.Now()))
	mock.ExpectClose()

	repo := NewAuthRepository(&DB{DB: db})
	items, err := repo.ListSmsConfigs(context.Background())
	if err != nil {
		t.Fatalf("ListSmsConfigs: %v", err)
	}
	if len(items) != 1 {
		t.Fatalf("items = %d, want 1", len(items))
	}
	if items[0].AccessKey != "enc:ak" || items[0].SecretKey != "enc:sk" {
		t.Fatalf("keys = %q/%q, want ciphertext for the edit form", items[0].AccessKey, items[0].SecretKey)
	}
	if items[0].Provider != "aliyun" || items[0].SignName != "签名" {
		t.Fatalf("row not mapped: %+v", items[0])
	}
	if err := db.Close(); err != nil {
		t.Fatalf("close db: %v", err)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatalf("sql expectations: %v", err)
	}
}

func TestDeleteSmsConfigProtectsDefault(t *testing.T) {
	db, mock, err := sqlmock.New()
	if err != nil {
		t.Fatalf("sqlmock: %v", err)
	}
	expectSmsConfigTxStart(mock)
	// GetSmsConfigByID reads the row and sees is_default = true.
	mock.ExpectQuery(`SELECT id, name, provider`).WillReturnRows(smsConfigRows(true))
	mock.ExpectRollback()
	mock.ExpectClose()

	repo := NewAuthRepository(&DB{DB: db})
	err = repo.DeleteSmsConfig(context.Background(), 7)
	if !errors.Is(err, ErrDefaultSmsConfig) {
		t.Fatalf("expected ErrDefaultSmsConfig, got %v", err)
	}
	if err := db.Close(); err != nil {
		t.Fatalf("close db: %v", err)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatalf("sql expectations: %v", err)
	}
}

func TestCreateSmsConfigInsertsRow(t *testing.T) {
	db, mock, err := sqlmock.New()
	if err != nil {
		t.Fatalf("sqlmock: %v", err)
	}
	expectSmsConfigTxStart(mock)
	mock.ExpectQuery(`INSERT INTO sys_sms_config`).
		WithArgs("阿里云短信", "aliyun", "enc:ak", "enc:sk", "签名", "SMS_1", "", "", "", false, true, uint64(1)).
		WillReturnRows(sqlmock.NewRows([]string{"id"}).AddRow(7))
	mock.ExpectCommit()
	mock.ExpectClose()

	repo := NewAuthRepository(&DB{DB: db})
	id, err := repo.CreateSmsConfig(context.Background(), SaveSmsConfigInput{
		Name: "阿里云短信", Provider: "aliyun", AccessKeyEncrypted: "enc:ak",
		SecretKeyEncrypted: "enc:sk", SignName: "签名", TemplateID: "SMS_1", Enabled: true,
	}, 1)
	if err != nil {
		t.Fatalf("CreateSmsConfig: %v", err)
	}
	if id != 7 {
		t.Fatalf("id = %d, want 7", id)
	}
	if err := db.Close(); err != nil {
		t.Fatalf("close db: %v", err)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatalf("sql expectations: %v", err)
	}
}

func TestCreateSmsConfigDefaultClearsOldDefaults(t *testing.T) {
	db, mock, err := sqlmock.New()
	if err != nil {
		t.Fatalf("sqlmock: %v", err)
	}
	expectSmsConfigTxStart(mock)
	mock.ExpectExec(`UPDATE sys_sms_config SET is_default = FALSE WHERE deleted_at IS NULL`).
		WillReturnResult(sqlmock.NewResult(0, 1))
	mock.ExpectQuery(`INSERT INTO sys_sms_config`).
		WithArgs("腾讯短信", "tencent", "enc:ak", "enc:sk", "", "SMS_2", "", "ap-guangzhou", "", true, true, uint64(1)).
		WillReturnRows(sqlmock.NewRows([]string{"id"}).AddRow(8))
	mock.ExpectCommit()
	mock.ExpectClose()

	repo := NewAuthRepository(&DB{DB: db})
	id, err := repo.CreateSmsConfig(context.Background(), SaveSmsConfigInput{
		Name: "腾讯短信", Provider: "tencent", AccessKeyEncrypted: "enc:ak",
		SecretKeyEncrypted: "enc:sk", TemplateID: "SMS_2", Region: "ap-guangzhou",
		IsDefault: true, Enabled: true,
	}, 1)
	if err != nil {
		t.Fatalf("CreateSmsConfig: %v", err)
	}
	if id != 8 {
		t.Fatalf("id = %d, want 8", id)
	}
	if err := db.Close(); err != nil {
		t.Fatalf("close db: %v", err)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatalf("sql expectations: %v", err)
	}
}

func TestSmsConfigByIDReturnsRow(t *testing.T) {
	db, mock, err := sqlmock.New()
	if err != nil {
		t.Fatalf("sqlmock: %v", err)
	}
	mock.ExpectQuery(`SELECT id, name, provider`).WithArgs(int64(7)).WillReturnRows(smsConfigRows(false))
	mock.ExpectClose()

	repo := NewAuthRepository(&DB{DB: db})
	item, err := repo.SmsConfigByID(context.Background(), 7)
	if err != nil {
		t.Fatalf("SmsConfigByID: %v", err)
	}
	if item.ID != 7 || item.Provider != "aliyun" || item.AccessKey != "enc:ak" ||
		item.SecretKey != "enc:sk" || item.SignName != "签名" || item.TemplateID != "SMS_1" || !item.Enabled {
		t.Fatalf("row not mapped: %+v", item)
	}
	if err := db.Close(); err != nil {
		t.Fatalf("close db: %v", err)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatalf("sql expectations: %v", err)
	}
}

func TestDefaultSmsConfigReturnsRow(t *testing.T) {
	db, mock, err := sqlmock.New()
	if err != nil {
		t.Fatalf("sqlmock: %v", err)
	}
	mock.ExpectQuery(`(?s)SELECT id, name, provider.*WHERE is_default = TRUE`).WillReturnRows(smsConfigRows(true))
	mock.ExpectClose()

	repo := NewAuthRepository(&DB{DB: db})
	item, err := repo.DefaultSmsConfig(context.Background())
	if err != nil {
		t.Fatalf("DefaultSmsConfig: %v", err)
	}
	if item.ID != 7 || !item.IsDefault {
		t.Fatalf("default not mapped: %+v", item)
	}
	if err := db.Close(); err != nil {
		t.Fatalf("close db: %v", err)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatalf("sql expectations: %v", err)
	}
}

func TestUpdateSmsConfigWritesSecrets(t *testing.T) {
	db, mock, err := sqlmock.New()
	if err != nil {
		t.Fatalf("sqlmock: %v", err)
	}
	expectSmsConfigTxStart(mock)
	mock.ExpectQuery(`SELECT id, name, provider`).WithArgs(int64(7)).WillReturnRows(smsConfigRows(false))
	mock.ExpectExec(`UPDATE sys_sms_config SET name = \$1, provider = \$2`).
		WithArgs("阿里云短信", "aliyun", "enc:new-ak", "enc:new-sk", "签名", "SMS_1", "", "cn-hangzhou", "", false, true, uint64(1), int64(7)).
		WillReturnResult(sqlmock.NewResult(0, 1))
	mock.ExpectCommit()
	mock.ExpectClose()

	repo := NewAuthRepository(&DB{DB: db})
	err = repo.UpdateSmsConfig(context.Background(), 7, SaveSmsConfigInput{
		Name: "阿里云短信", Provider: "aliyun", AccessKeyEncrypted: "enc:new-ak",
		SecretKeyEncrypted: "enc:new-sk", SignName: "签名", TemplateID: "SMS_1",
		Region: "cn-hangzhou", Enabled: true,
	}, 1)
	if err != nil {
		t.Fatalf("UpdateSmsConfig: %v", err)
	}
	if err := db.Close(); err != nil {
		t.Fatalf("close db: %v", err)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatalf("sql expectations: %v", err)
	}
}

func TestUpdateSmsConfigPromotesDefault(t *testing.T) {
	db, mock, err := sqlmock.New()
	if err != nil {
		t.Fatalf("sqlmock: %v", err)
	}
	expectSmsConfigTxStart(mock)
	mock.ExpectQuery(`SELECT id, name, provider`).WithArgs(int64(7)).WillReturnRows(smsConfigRows(false))
	mock.ExpectExec(`UPDATE sys_sms_config SET is_default = FALSE WHERE id <> \$1`).
		WithArgs(int64(7)).
		WillReturnResult(sqlmock.NewResult(0, 1))
	mock.ExpectExec(`UPDATE sys_sms_config SET name = \$1, provider = \$2`).
		WithArgs("阿里云短信", "aliyun", "enc:ak", "enc:sk", "签名", "SMS_1", "", "", "", true, true, uint64(1), int64(7)).
		WillReturnResult(sqlmock.NewResult(0, 1))
	mock.ExpectCommit()
	mock.ExpectClose()

	repo := NewAuthRepository(&DB{DB: db})
	err = repo.UpdateSmsConfig(context.Background(), 7, SaveSmsConfigInput{
		Name: "阿里云短信", Provider: "aliyun", AccessKeyEncrypted: "enc:ak",
		SecretKeyEncrypted: "enc:sk", SignName: "签名", TemplateID: "SMS_1",
		IsDefault: true, Enabled: true,
	}, 1)
	if err != nil {
		t.Fatalf("UpdateSmsConfig: %v", err)
	}
	if err := db.Close(); err != nil {
		t.Fatalf("close db: %v", err)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatalf("sql expectations: %v", err)
	}
}

func TestUpdateSmsConfigRejectsDisablingDefault(t *testing.T) {
	db, mock, err := sqlmock.New()
	if err != nil {
		t.Fatalf("sqlmock: %v", err)
	}
	expectSmsConfigTxStart(mock)
	mock.ExpectQuery(`SELECT id, name, provider`).WithArgs(int64(7)).WillReturnRows(smsConfigRows(true))
	mock.ExpectRollback()
	mock.ExpectClose()

	repo := NewAuthRepository(&DB{DB: db})
	err = repo.UpdateSmsConfig(context.Background(), 7, SaveSmsConfigInput{
		Name: "阿里云短信", Provider: "aliyun", Enabled: false,
	}, 1)
	if !errors.Is(err, ErrDefaultSmsConfig) {
		t.Fatalf("expected ErrDefaultSmsConfig, got %v", err)
	}
	if err := db.Close(); err != nil {
		t.Fatalf("close db: %v", err)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatalf("sql expectations: %v", err)
	}
}

func TestUpdateSmsConfigNotFound(t *testing.T) {
	db, mock, err := sqlmock.New()
	if err != nil {
		t.Fatalf("sqlmock: %v", err)
	}
	expectSmsConfigTxStart(mock)
	mock.ExpectQuery(`SELECT id, name, provider`).WithArgs(int64(7)).WillReturnRows(smsConfigRows(false))
	mock.ExpectExec(`UPDATE sys_sms_config SET name = \$1, provider = \$2`).
		WithArgs("阿里云短信", "aliyun", "enc:ak", "enc:sk", "", "", "", "", "", false, true, uint64(1), int64(7)).
		WillReturnResult(sqlmock.NewResult(0, 0))
	mock.ExpectRollback()
	mock.ExpectClose()

	repo := NewAuthRepository(&DB{DB: db})
	err = repo.UpdateSmsConfig(context.Background(), 7, SaveSmsConfigInput{
		Name: "阿里云短信", Provider: "aliyun", AccessKeyEncrypted: "enc:ak",
		SecretKeyEncrypted: "enc:sk", Enabled: true,
	}, 1)
	if !errors.Is(err, ErrNotFound) {
		t.Fatalf("expected ErrNotFound, got %v", err)
	}
	if err := db.Close(); err != nil {
		t.Fatalf("close db: %v", err)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatalf("sql expectations: %v", err)
	}
}

func TestUpdateSmsConfigStatusProtectsDefault(t *testing.T) {
	db, mock, err := sqlmock.New()
	if err != nil {
		t.Fatalf("sqlmock: %v", err)
	}
	expectSmsConfigTxStart(mock)
	mock.ExpectQuery(`SELECT id, name, provider`).WithArgs(int64(7)).WillReturnRows(smsConfigRows(true))
	mock.ExpectRollback()
	mock.ExpectClose()

	repo := NewAuthRepository(&DB{DB: db})
	err = repo.UpdateSmsConfigStatus(context.Background(), 7, false, 1)
	if !errors.Is(err, ErrDefaultSmsConfig) {
		t.Fatalf("expected ErrDefaultSmsConfig, got %v", err)
	}
	if err := db.Close(); err != nil {
		t.Fatalf("close db: %v", err)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatalf("sql expectations: %v", err)
	}
}

func TestUpdateSmsConfigStatusUpdatesRow(t *testing.T) {
	db, mock, err := sqlmock.New()
	if err != nil {
		t.Fatalf("sqlmock: %v", err)
	}
	expectSmsConfigTxStart(mock)
	mock.ExpectQuery(`SELECT id, name, provider`).WithArgs(int64(7)).WillReturnRows(smsConfigRows(false))
	mock.ExpectExec(`UPDATE sys_sms_config SET enabled`).
		WithArgs(int64(7), false, uint64(1)).
		WillReturnResult(sqlmock.NewResult(0, 1))
	mock.ExpectCommit()
	mock.ExpectClose()

	repo := NewAuthRepository(&DB{DB: db})
	if err := repo.UpdateSmsConfigStatus(context.Background(), 7, false, 1); err != nil {
		t.Fatalf("UpdateSmsConfigStatus: %v", err)
	}
	if err := db.Close(); err != nil {
		t.Fatalf("close db: %v", err)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatalf("sql expectations: %v", err)
	}
}

func TestUpdateSmsConfigStatusNotFound(t *testing.T) {
	db, mock, err := sqlmock.New()
	if err != nil {
		t.Fatalf("sqlmock: %v", err)
	}
	expectSmsConfigTxStart(mock)
	mock.ExpectQuery(`SELECT id, name, provider`).WithArgs(int64(7)).WillReturnRows(smsConfigRows(false))
	mock.ExpectExec(`UPDATE sys_sms_config SET enabled`).
		WithArgs(int64(7), false, uint64(1)).
		WillReturnResult(sqlmock.NewResult(0, 0))
	mock.ExpectRollback()
	mock.ExpectClose()

	repo := NewAuthRepository(&DB{DB: db})
	err = repo.UpdateSmsConfigStatus(context.Background(), 7, false, 1)
	if !errors.Is(err, ErrNotFound) {
		t.Fatalf("expected ErrNotFound, got %v", err)
	}
	if err := db.Close(); err != nil {
		t.Fatalf("close db: %v", err)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatalf("sql expectations: %v", err)
	}
}

func TestSetDefaultSmsConfigRejectsDisabledGateway(t *testing.T) {
	db, mock, err := sqlmock.New()
	if err != nil {
		t.Fatalf("sqlmock: %v", err)
	}
	expectSmsConfigTxStart(mock)
	mock.ExpectQuery(`SELECT id, name, provider`).WithArgs(int64(7)).
		WillReturnRows(sqlmock.NewRows([]string{
			"id", "name", "provider", "access_key_encrypted", "secret_key_encrypted",
			"sign_name", "template_id", "app_id", "region", "endpoint",
			"is_default", "enabled", "updated_at",
		}).AddRow(7, "阿里云短信", "aliyun", "enc:ak", "enc:sk", "签名", "SMS_1", "", "", "", false, false, time.Now()))
	mock.ExpectRollback()
	mock.ExpectClose()

	repo := NewAuthRepository(&DB{DB: db})
	err = repo.SetDefaultSmsConfig(context.Background(), 7, 1)
	if !errors.Is(err, ErrDefaultSmsDisabled) {
		t.Fatalf("expected ErrDefaultSmsDisabled, got %v", err)
	}
	if err := db.Close(); err != nil {
		t.Fatalf("close db: %v", err)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatalf("sql expectations: %v", err)
	}
}

func TestSetDefaultSmsConfigPromotesEnabledGateway(t *testing.T) {
	db, mock, err := sqlmock.New()
	if err != nil {
		t.Fatalf("sqlmock: %v", err)
	}
	expectSmsConfigTxStart(mock)
	mock.ExpectQuery(`SELECT id, name, provider`).WithArgs(int64(7)).WillReturnRows(smsConfigRows(false))
	mock.ExpectExec(`UPDATE sys_sms_config SET is_default = FALSE WHERE id <> \$1`).
		WithArgs(int64(7)).
		WillReturnResult(sqlmock.NewResult(0, 1))
	mock.ExpectExec(`UPDATE sys_sms_config SET is_default = TRUE`).
		WithArgs(int64(7), uint64(1)).
		WillReturnResult(sqlmock.NewResult(0, 1))
	mock.ExpectCommit()
	mock.ExpectClose()

	repo := NewAuthRepository(&DB{DB: db})
	if err := repo.SetDefaultSmsConfig(context.Background(), 7, 1); err != nil {
		t.Fatalf("SetDefaultSmsConfig: %v", err)
	}
	if err := db.Close(); err != nil {
		t.Fatalf("close db: %v", err)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatalf("sql expectations: %v", err)
	}
}

func TestSetDefaultSmsConfigAlreadyDefaultIsNoop(t *testing.T) {
	db, mock, err := sqlmock.New()
	if err != nil {
		t.Fatalf("sqlmock: %v", err)
	}
	expectSmsConfigTxStart(mock)
	mock.ExpectQuery(`SELECT id, name, provider`).WithArgs(int64(7)).WillReturnRows(smsConfigRows(true))
	mock.ExpectCommit()
	mock.ExpectClose()

	repo := NewAuthRepository(&DB{DB: db})
	if err := repo.SetDefaultSmsConfig(context.Background(), 7, 1); err != nil {
		t.Fatalf("SetDefaultSmsConfig: %v", err)
	}
	if err := db.Close(); err != nil {
		t.Fatalf("close db: %v", err)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatalf("sql expectations: %v", err)
	}
}

func TestUnsetDefaultSmsConfigAllowsZeroDefaults(t *testing.T) {
	db, mock, err := sqlmock.New()
	if err != nil {
		t.Fatalf("sqlmock: %v", err)
	}
	expectSmsConfigTxStart(mock)
	mock.ExpectExec(`UPDATE sys_sms_config SET is_default = FALSE, updated_by`).
		WithArgs(int64(7), uint64(1)).
		WillReturnResult(sqlmock.NewResult(0, 1))
	mock.ExpectCommit()
	mock.ExpectClose()

	repo := NewAuthRepository(&DB{DB: db})
	if err := repo.UnsetDefaultSmsConfig(context.Background(), 7, 1); err != nil {
		t.Fatalf("UnsetDefaultSmsConfig: %v", err)
	}
	if err := db.Close(); err != nil {
		t.Fatalf("close db: %v", err)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatalf("sql expectations: %v", err)
	}
}

func TestUnsetDefaultSmsConfigAlreadyDemotedIsNoop(t *testing.T) {
	db, mock, err := sqlmock.New()
	if err != nil {
		t.Fatalf("sqlmock: %v", err)
	}
	expectSmsConfigTxStart(mock)
	mock.ExpectExec(`UPDATE sys_sms_config SET is_default = FALSE, updated_by`).
		WithArgs(int64(7), uint64(1)).
		WillReturnResult(sqlmock.NewResult(0, 0))
	mock.ExpectQuery(`SELECT id, name, provider`).WithArgs(int64(7)).WillReturnRows(smsConfigRows(false))
	mock.ExpectCommit()
	mock.ExpectClose()

	repo := NewAuthRepository(&DB{DB: db})
	if err := repo.UnsetDefaultSmsConfig(context.Background(), 7, 1); err != nil {
		t.Fatalf("UnsetDefaultSmsConfig: %v", err)
	}
	if err := db.Close(); err != nil {
		t.Fatalf("close db: %v", err)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatalf("sql expectations: %v", err)
	}
}

func TestUnsetDefaultSmsConfigMissingRow(t *testing.T) {
	db, mock, err := sqlmock.New()
	if err != nil {
		t.Fatalf("sqlmock: %v", err)
	}
	expectSmsConfigTxStart(mock)
	mock.ExpectExec(`UPDATE sys_sms_config SET is_default = FALSE, updated_by`).
		WithArgs(int64(7), uint64(1)).
		WillReturnResult(sqlmock.NewResult(0, 0))
	mock.ExpectQuery(`SELECT id, name, provider`).WithArgs(int64(7)).
		WillReturnRows(sqlmock.NewRows([]string{
			"id", "name", "provider", "access_key_encrypted", "secret_key_encrypted",
			"sign_name", "template_id", "region", "endpoint",
			"is_default", "enabled", "updated_at",
		}))
	mock.ExpectRollback()
	mock.ExpectClose()

	repo := NewAuthRepository(&DB{DB: db})
	err = repo.UnsetDefaultSmsConfig(context.Background(), 7, 1)
	if !errors.Is(err, sql.ErrNoRows) {
		t.Fatalf("expected sql.ErrNoRows, got %v", err)
	}
	if err := db.Close(); err != nil {
		t.Fatalf("close db: %v", err)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatalf("sql expectations: %v", err)
	}
}

func TestDeleteSmsConfigSoftDeletesRow(t *testing.T) {
	db, mock, err := sqlmock.New()
	if err != nil {
		t.Fatalf("sqlmock: %v", err)
	}
	expectSmsConfigTxStart(mock)
	mock.ExpectQuery(`SELECT id, name, provider`).WithArgs(int64(7)).WillReturnRows(smsConfigRows(false))
	mock.ExpectExec(`UPDATE sys_sms_config SET deleted_at = NOW\(\)`).
		WithArgs(int64(7), uint64(0)).
		WillReturnResult(sqlmock.NewResult(0, 1))
	mock.ExpectCommit()
	mock.ExpectClose()

	repo := NewAuthRepository(&DB{DB: db})
	if err := repo.DeleteSmsConfig(context.Background(), 7); err != nil {
		t.Fatalf("DeleteSmsConfig: %v", err)
	}
	if err := db.Close(); err != nil {
		t.Fatalf("close db: %v", err)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatalf("sql expectations: %v", err)
	}
}

func TestDeleteSmsConfigNotFound(t *testing.T) {
	db, mock, err := sqlmock.New()
	if err != nil {
		t.Fatalf("sqlmock: %v", err)
	}
	expectSmsConfigTxStart(mock)
	mock.ExpectQuery(`SELECT id, name, provider`).WithArgs(int64(7)).WillReturnRows(smsConfigRows(false))
	mock.ExpectExec(`UPDATE sys_sms_config SET deleted_at = NOW\(\)`).
		WithArgs(int64(7), uint64(0)).
		WillReturnResult(sqlmock.NewResult(0, 0))
	mock.ExpectRollback()
	mock.ExpectClose()

	repo := NewAuthRepository(&DB{DB: db})
	err = repo.DeleteSmsConfig(context.Background(), 7)
	if !errors.Is(err, ErrNotFound) {
		t.Fatalf("expected ErrNotFound, got %v", err)
	}
	if err := db.Close(); err != nil {
		t.Fatalf("close db: %v", err)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatalf("sql expectations: %v", err)
	}
}
