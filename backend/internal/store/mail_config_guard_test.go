package store

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/DATA-DOG/go-sqlmock"
)

func mailConfigRows(defaultRow bool) *sqlmock.Rows {
	return sqlmock.NewRows([]string{
		"id", "name", "smtp_host", "smtp_port", "encryption", "username",
		"password_encrypted", "sender_name", "sender_email",
		"is_default", "enabled", "updated_at",
	}).AddRow(7, "SMTP", "smtp.example.com", 465, "tls", "noreply@example.com", "", "", "", defaultRow, true, time.Now())
}

func expectMailConfigTxStart(mock sqlmock.Sqlmock) {
	mock.ExpectBegin()
	mock.ExpectExec(`SELECT set_config\('app\.tenant_id'`).
		WithArgs("0").
		WillReturnResult(sqlmock.NewResult(0, 0))
	mock.ExpectExec(`SELECT set_config\('app\.rls_bypass'`).
		WithArgs("false").
		WillReturnResult(sqlmock.NewResult(0, 0))
}

func TestCreateMailConfigRejectsDisabledDefault(t *testing.T) {
	db, mock, err := sqlmock.New()
	if err != nil {
		t.Fatalf("sqlmock: %v", err)
	}
	expectMailConfigTxStart(mock)
	mock.ExpectRollback()
	mock.ExpectClose()

	repo := NewAuthRepository(&DB{DB: db})
	_, err = repo.CreateMailConfig(context.Background(), SaveMailConfigInput{
		Name: "SMTP", IsDefault: true, Enabled: false,
	}, 1)
	if !errors.Is(err, ErrDefaultMailDisabled) {
		t.Fatalf("expected ErrDefaultMailDisabled, got %v", err)
	}
	if err := db.Close(); err != nil {
		t.Fatalf("close db: %v", err)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatalf("sql expectations: %v", err)
	}
}

func TestListMailConfigsKeepsCiphertextForHandler(t *testing.T) {
	db, mock, err := sqlmock.New()
	if err != nil {
		t.Fatalf("sqlmock: %v", err)
	}
	const ciphertext = "enc:v1:cipher-for-edit-form"
	mock.ExpectQuery(`SELECT id, name, smtp_host`).
		WillReturnRows(sqlmock.NewRows([]string{
			"id", "name", "smtp_host", "smtp_port", "encryption", "username",
			"password_encrypted", "sender_name", "sender_email",
			"is_default", "enabled", "updated_at",
		}).AddRow(7, "SMTP", "smtp.example.com", 465, "tls", "noreply@example.com", ciphertext, "", "", true, true, time.Now()))
	mock.ExpectClose()

	repo := NewAuthRepository(&DB{DB: db})
	items, err := repo.ListMailConfigs(context.Background())
	if err != nil {
		t.Fatalf("ListMailConfigs: %v", err)
	}
	if len(items) != 1 {
		t.Fatalf("items = %d, want 1", len(items))
	}
	// The handler decrypts this for the edit form; masking in the repository
	// would turn an empty-but-valid password into a fake "********" value.
	if items[0].Password != ciphertext {
		t.Fatalf("Password = %q, want ciphertext %q", items[0].Password, ciphertext)
	}
	if err := db.Close(); err != nil {
		t.Fatalf("close db: %v", err)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatalf("sql expectations: %v", err)
	}
}

func TestUpdateMailConfigAlwaysWritesPassword(t *testing.T) {
	db, mock, err := sqlmock.New()
	if err != nil {
		t.Fatalf("sqlmock: %v", err)
	}
	expectMailConfigTxStart(mock)
	mock.ExpectQuery(`SELECT id, name, smtp_host`).
		WithArgs(int64(7)).
		WillReturnRows(mailConfigRows(false))
	const emptyCiphertext = "enc:v1:cipher-for-empty-password"
	mock.ExpectExec(`UPDATE sys_mail_config SET name`).
		WithArgs(
			"SMTP", "smtp.example.com", int32(465), "tls", "noreply@example.com",
			emptyCiphertext, "", "", false, true, uint64(1), int64(7),
		).
		WillReturnResult(sqlmock.NewResult(0, 1))
	mock.ExpectCommit()
	mock.ExpectClose()

	repo := NewAuthRepository(&DB{DB: db})
	err = repo.UpdateMailConfig(context.Background(), 7, SaveMailConfigInput{
		Name: "SMTP", SmtpHost: "smtp.example.com", SmtpPort: 465,
		Encryption: "tls", Username: "noreply@example.com",
		PasswordEncrypted: emptyCiphertext, Enabled: true,
	}, 1)
	if err != nil {
		t.Fatalf("UpdateMailConfig: %v", err)
	}
	if err := db.Close(); err != nil {
		t.Fatalf("close db: %v", err)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatalf("sql expectations: %v", err)
	}
}

func TestSetDefaultMailConfigRejectsDisabledBackend(t *testing.T) {
	db, mock, err := sqlmock.New()
	if err != nil {
		t.Fatalf("sqlmock: %v", err)
	}
	expectMailConfigTxStart(mock)
	mock.ExpectQuery(`SELECT id, name, smtp_host`).
		WithArgs(int64(7)).
		WillReturnRows(sqlmock.NewRows([]string{
			"id", "name", "smtp_host", "smtp_port", "encryption", "username",
			"password_encrypted", "sender_name", "sender_email",
			"is_default", "enabled", "updated_at",
		}).AddRow(7, "SMTP", "smtp.example.com", 465, "tls", "noreply@example.com", "", "", "", false, false, time.Now()))
	mock.ExpectRollback()
	mock.ExpectClose()

	repo := NewAuthRepository(&DB{DB: db})
	err = repo.SetDefaultMailConfig(context.Background(), 7, 1)
	if !errors.Is(err, ErrDefaultMailDisabled) {
		t.Fatalf("expected ErrDefaultMailDisabled, got %v", err)
	}
	if err := db.Close(); err != nil {
		t.Fatalf("close db: %v", err)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatalf("sql expectations: %v", err)
	}
}

func TestUnsetDefaultMailConfigAllowsZeroDefaults(t *testing.T) {
	db, mock, err := sqlmock.New()
	if err != nil {
		t.Fatalf("sqlmock: %v", err)
	}
	expectMailConfigTxStart(mock)
	mock.ExpectExec(`UPDATE sys_mail_config SET is_default = FALSE`).
		WithArgs(int64(7), uint64(1)).
		WillReturnResult(sqlmock.NewResult(0, 1))
	mock.ExpectCommit()
	mock.ExpectClose()

	repo := NewAuthRepository(&DB{DB: db})
	if err := repo.UnsetDefaultMailConfig(context.Background(), 7, 1); err != nil {
		t.Fatalf("UnsetDefaultMailConfig: %v", err)
	}
	if err := db.Close(); err != nil {
		t.Fatalf("close db: %v", err)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatalf("sql expectations: %v", err)
	}
}

func TestUnsetDefaultMailConfigAlreadyDemotedIsNoop(t *testing.T) {
	db, mock, err := sqlmock.New()
	if err != nil {
		t.Fatalf("sqlmock: %v", err)
	}
	expectMailConfigTxStart(mock)
	mock.ExpectExec(`UPDATE sys_mail_config SET is_default = FALSE`).
		WithArgs(int64(7), uint64(1)).
		WillReturnResult(sqlmock.NewResult(0, 0))
	mock.ExpectQuery(`SELECT id, name, smtp_host`).
		WithArgs(int64(7)).
		WillReturnRows(mailConfigRows(false))
	mock.ExpectCommit()
	mock.ExpectClose()

	repo := NewAuthRepository(&DB{DB: db})
	if err := repo.UnsetDefaultMailConfig(context.Background(), 7, 1); err != nil {
		t.Fatalf("UnsetDefaultMailConfig: %v", err)
	}
	if err := db.Close(); err != nil {
		t.Fatalf("close db: %v", err)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatalf("sql expectations: %v", err)
	}
}

func TestDeleteMailConfigRejectsDefault(t *testing.T) {
	db, mock, err := sqlmock.New()
	if err != nil {
		t.Fatalf("sqlmock: %v", err)
	}
	expectMailConfigTxStart(mock)
	mock.ExpectQuery(`SELECT id, name, smtp_host`).
		WithArgs(int64(7)).
		WillReturnRows(mailConfigRows(true))
	mock.ExpectRollback()
	mock.ExpectClose()

	repo := NewAuthRepository(&DB{DB: db})
	err = repo.DeleteMailConfig(context.Background(), 7)
	if !errors.Is(err, ErrDefaultMailConfig) {
		t.Fatalf("expected ErrDefaultMailConfig, got %v", err)
	}
	if err := db.Close(); err != nil {
		t.Fatalf("close db: %v", err)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatalf("sql expectations: %v", err)
	}
}
