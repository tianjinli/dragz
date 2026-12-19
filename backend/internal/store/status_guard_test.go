package store

import (
	"context"
	"database/sql"
	"errors"
	"testing"
	"time"

	"github.com/DATA-DOG/go-sqlmock"
)

func TestLogMailRequiresExplicitStatus(t *testing.T) {
	repo := NewTenantRepository(&DB{})
	err := repo.LogMail(context.Background(), MailLogInput{
		Source: MailSourceTest, Recipient: "user@example.com", Status: "  ",
	})
	if err == nil {
		t.Fatal("expected an error for an empty mail status")
	}
}

func TestLogMailSnapshotsConfigName(t *testing.T) {
	db, mock, err := sqlmock.New()
	if err != nil {
		t.Fatalf("sqlmock: %v", err)
	}
	defer db.Close()
	mock.ExpectBegin()
	mock.ExpectExec(`set_config\('app\.tenant_id'`).WithArgs("0").
		WillReturnResult(sqlmock.NewResult(0, 1))
	mock.ExpectExec(`set_config\('app\.rls_bypass'`).WithArgs("true").
		WillReturnResult(sqlmock.NewResult(0, 1))
	mock.ExpectExec(`INSERT INTO sys_mail_log`).
		WithArgs(uint64(9), uint64(7), "主 SMTP", "", "user@example.com",
			"subject", "body", "sent", "", sqlmock.AnyArg(), "code", "zh").
		WillReturnResult(sqlmock.NewResult(1, 1))
	mock.ExpectCommit()

	repo := NewTenantRepository(&DB{DB: db})
	sentAt := time.Now()
	err = repo.LogMail(context.Background(), MailLogInput{
		TenantID: 9, MailConfigID: 7, MailConfigName: "主 SMTP", Source: "",
		Recipient: "user@example.com", Subject: "subject", Content: "body",
		Status: "sent", SentAt: &sentAt, TemplateCode: "code", TemplateLang: "zh",
	})
	if err != nil {
		t.Fatalf("LogMail: %v", err)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatalf("sql expectations: %v", err)
	}
}

func TestCreateStorageConfigRejectsDisabledDefault(t *testing.T) {
	db, mock, err := sqlmock.New()
	if err != nil {
		t.Fatalf("sqlmock: %v", err)
	}
	mock.ExpectBegin()
	mock.ExpectExec(`SELECT set_config\('app\.tenant_id'`).
		WithArgs("0").
		WillReturnResult(sqlmock.NewResult(0, 0))
	mock.ExpectExec(`SELECT set_config\('app\.rls_bypass'`).
		WithArgs("false").
		WillReturnResult(sqlmock.NewResult(0, 0))
	mock.ExpectQuery(`SELECT id, name, storage_type`).
		WillReturnError(sql.ErrNoRows)
	mock.ExpectRollback()
	mock.ExpectClose()

	repo := NewAuthRepository(&DB{DB: db})
	_, err = repo.CreateStorageConfig(context.Background(), SaveStorageConfigInput{
		Name: "local", StorageType: "local", IsDefault: true, Enabled: false,
	}, 1)
	if !errors.Is(err, ErrCannotDisableDefault) {
		t.Fatalf("expected ErrCannotDisableDefault, got %v", err)
	}
	if err := db.Close(); err != nil {
		t.Fatalf("close db: %v", err)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatalf("sql expectations: %v", err)
	}
}

func storageConfigMockRow(isDefault, enabled bool) *sqlmock.Rows {
	return sqlmock.NewRows([]string{
		"id", "name", "storage_type", "endpoint", "bucket", "region",
		"access_key_encrypted", "secret_key_encrypted", "base_path",
		"public_base_url", "use_https", "private_access", "max_file_size",
		"allowed_extensions", "is_default", "path_style", "enabled", "updated_at",
	}).AddRow(7, "local", "local", "", "", "", "", "", "./data", "", 1, 1, 100, "", isDefault, false, enabled, time.Now())
}

func expectStorageTxStart(mock sqlmock.Sqlmock) {
	mock.ExpectBegin()
	mock.ExpectExec(`SELECT set_config\('app\.tenant_id'`).
		WithArgs("0").
		WillReturnResult(sqlmock.NewResult(0, 0))
	mock.ExpectExec(`SELECT set_config\('app\.rls_bypass'`).
		WithArgs("false").
		WillReturnResult(sqlmock.NewResult(0, 0))
}

func TestUpdateStorageConfigRejectsUnsettingDefault(t *testing.T) {
	db, mock, err := sqlmock.New()
	if err != nil {
		t.Fatalf("sqlmock: %v", err)
	}
	expectStorageTxStart(mock)
	mock.ExpectQuery(`SELECT id, name, storage_type`).
		WithArgs(int64(7)).
		WillReturnRows(storageConfigMockRow(true, true))
	mock.ExpectRollback()
	mock.ExpectClose()

	repo := NewAuthRepository(&DB{DB: db})
	err = repo.UpdateStorageConfig(context.Background(), 7, SaveStorageConfigInput{
		Name: "local", StorageType: "local", BasePath: "./data",
		MaxFileSize: 100, IsDefault: false, Enabled: true,
	}, 1)
	if !errors.Is(err, ErrStorageDefaultUnset) {
		t.Fatalf("expected ErrStorageDefaultUnset, got %v", err)
	}
	if err := db.Close(); err != nil {
		t.Fatalf("close db: %v", err)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatalf("sql expectations: %v", err)
	}
}

func TestUpdateStorageConfigRejectsMovingBackendWithFiles(t *testing.T) {
	db, mock, err := sqlmock.New()
	if err != nil {
		t.Fatalf("sqlmock: %v", err)
	}
	expectStorageTxStart(mock)
	mock.ExpectQuery(`SELECT id, name, storage_type`).
		WithArgs(int64(7)).
		WillReturnRows(storageConfigMockRow(false, true))
	mock.ExpectExec(`SELECT set_config\('app\.rls_bypass', 'true'`).
		WillReturnResult(sqlmock.NewResult(0, 0))
	mock.ExpectQuery(`SELECT s.is_default`).
		WithArgs(int64(7)).
		WillReturnRows(sqlmock.NewRows([]string{"is_default", "file_count"}).AddRow(false, 1))
	mock.ExpectExec(`SELECT set_config\('app\.rls_bypass', 'false'`).
		WillReturnResult(sqlmock.NewResult(0, 0))
	mock.ExpectRollback()
	mock.ExpectClose()

	repo := NewAuthRepository(&DB{DB: db})
	err = repo.UpdateStorageConfig(context.Background(), 7, SaveStorageConfigInput{
		Name: "local", StorageType: "local", BasePath: "./moved",
		MaxFileSize: 100, IsDefault: false, Enabled: true,
	}, 1)
	if !errors.Is(err, ErrStorageLocationImmutable) {
		t.Fatalf("expected ErrStorageLocationImmutable, got %v", err)
	}
	if err := db.Close(); err != nil {
		t.Fatalf("close db: %v", err)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatalf("sql expectations: %v", err)
	}
}

func TestCreateStorageConfigPromotesFirstBackendToDefault(t *testing.T) {
	db, mock, err := sqlmock.New()
	if err != nil {
		t.Fatalf("sqlmock: %v", err)
	}
	expectStorageTxStart(mock)
	mock.ExpectQuery(`SELECT id, name, storage_type`).
		WillReturnError(sql.ErrNoRows)
	mock.ExpectExec(`UPDATE sys_storage_config SET is_default = FALSE`).
		WillReturnResult(sqlmock.NewResult(0, 1))
	mock.ExpectQuery(`INSERT INTO sys_storage_config`).
		WillReturnRows(sqlmock.NewRows([]string{"id"}).AddRow(9))
	mock.ExpectCommit()
	mock.ExpectClose()

	repo := NewAuthRepository(&DB{DB: db})
	id, err := repo.CreateStorageConfig(context.Background(), SaveStorageConfigInput{
		Name: "local", StorageType: "local", BasePath: "./data",
		MaxFileSize: 100, IsDefault: false, Enabled: true,
	}, 1)
	if err != nil {
		t.Fatalf("create storage config: %v", err)
	}
	if id != 9 {
		t.Fatalf("expected id 9, got %d", id)
	}
	if err := db.Close(); err != nil {
		t.Fatalf("close db: %v", err)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatalf("sql expectations: %v", err)
	}
}

func TestSetDefaultStorageConfigRejectsDisabledBackend(t *testing.T) {
	db, mock, err := sqlmock.New()
	if err != nil {
		t.Fatalf("sqlmock: %v", err)
	}
	mock.ExpectBegin()
	mock.ExpectExec(`SELECT set_config\('app\.tenant_id'`).
		WithArgs("0").
		WillReturnResult(sqlmock.NewResult(0, 0))
	mock.ExpectExec(`SELECT set_config\('app\.rls_bypass'`).
		WithArgs("false").
		WillReturnResult(sqlmock.NewResult(0, 0))
	mock.ExpectQuery(`SELECT id, name, storage_type`).
		WithArgs(int64(7)).
		WillReturnRows(sqlmock.NewRows([]string{
			"id", "name", "storage_type", "endpoint", "bucket", "region",
			"access_key_encrypted", "secret_key_encrypted", "base_path",
			"public_base_url", "use_https", "private_access", "max_file_size",
			"allowed_extensions", "is_default", "path_style", "enabled", "updated_at",
		}).AddRow(7, "local", "local", "", "", "", "", "", "./data", "", 1, 1, 100, "", false, false, false, time.Now()))
	mock.ExpectRollback()
	mock.ExpectClose()

	repo := NewAuthRepository(&DB{DB: db})
	err = repo.SetDefaultStorageConfig(context.Background(), 7, 1)
	if !errors.Is(err, ErrDefaultStorageDisabled) {
		t.Fatalf("expected ErrDefaultStorageDisabled, got %v", err)
	}
	if err := db.Close(); err != nil {
		t.Fatalf("close db: %v", err)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatalf("sql expectations: %v", err)
	}
}
