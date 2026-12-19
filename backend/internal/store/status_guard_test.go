package store

import (
	"context"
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
