package app

import (
	"context"
	"database/sql"
	"encoding/base64"
	"errors"
	"testing"
	"time"

	"github.com/DATA-DOG/go-sqlmock"

	"dragz-admin/backend/internal/security"
	"dragz-admin/backend/internal/store"
	"dragz-admin/backend/platform/mailer"
)

func newMailTestSecretBox(t *testing.T) *security.SecretBox {
	t.Helper()
	box, err := security.NewSecretBox(base64.StdEncoding.EncodeToString(make([]byte, 32)))
	if err != nil {
		t.Fatalf("secret box: %v", err)
	}
	return box
}

func TestConfigFromStoreDecryptsPassword(t *testing.T) {
	box := newMailTestSecretBox(t)
	ciphertext, err := box.Encrypt("smtp-secret")
	if err != nil {
		t.Fatalf("encrypt: %v", err)
	}
	sender := &ConfigMailer{secrets: box}
	cfg, err := sender.ConfigFromStore(store.MailConfig{
		SmtpHost: "smtp.example.com", SmtpPort: 587, Encryption: "starttls",
		Username: "noreply@example.com", Password: ciphertext,
	})
	if err != nil {
		t.Fatalf("ConfigFromStore: %v", err)
	}
	if cfg.Host != "smtp.example.com" || cfg.Port != 587 || cfg.Encryption != "starttls" {
		t.Fatalf("unexpected SMTP settings: %+v", cfg)
	}
	if cfg.From != "noreply@example.com" || cfg.Password != "smtp-secret" {
		t.Fatalf("sender or password wrong: %+v", cfg)
	}
}

func TestConfigFromStoreRejectsUndecryptablePassword(t *testing.T) {
	box := newMailTestSecretBox(t)
	_, err := (&ConfigMailer{secrets: box}).ConfigFromStore(store.MailConfig{
		SmtpHost: "smtp.example.com", SmtpPort: 465, Encryption: "tls",
		Username: "noreply@example.com", Password: "********",
	})
	if err == nil {
		t.Fatal("an undecryptable password must fail instead of being silently ignored")
	}
}

func TestConfigFromStoreNeedsHostAndSender(t *testing.T) {
	box := newMailTestSecretBox(t)
	_, err := (&ConfigMailer{secrets: box}).ConfigFromStore(store.MailConfig{
		SmtpPort: 465, Encryption: "tls",
	})
	if !errors.Is(err, mailer.ErrUnconfigured) {
		t.Fatalf("expected ErrUnconfigured, got %v", err)
	}
}

func TestLoadConfigUsesDefaultMailEntity(t *testing.T) {
	db, mock, err := sqlmock.New()
	if err != nil {
		t.Fatalf("sqlmock: %v", err)
	}
	t.Cleanup(func() { _ = db.Close() })
	box := newMailTestSecretBox(t)
	ciphertext, err := box.Encrypt("entity-secret")
	if err != nil {
		t.Fatalf("encrypt: %v", err)
	}
	mock.ExpectQuery(`SELECT id, name, smtp_host`).
		WillReturnRows(sqlmock.NewRows([]string{
			"id", "name", "smtp_host", "smtp_port", "encryption", "username",
			"password_encrypted", "sender_name", "sender_email",
			"is_default", "enabled", "updated_at",
		}).AddRow(3, "本地邮件", "smtp.example.com", 465, "tls", "noreply@example.com", ciphertext, "", "", true, true, time.Now()))

	sender := NewConfigMailer(store.NewAuthRepository(&store.DB{DB: db}), box)
	config, err := sender.loadConfigRow(context.Background())
	if err != nil {
		t.Fatalf("loadConfigRow: %v", err)
	}
	cfg, err := sender.ConfigFromStore(config)
	if err != nil {
		t.Fatalf("ConfigFromStore: %v", err)
	}
	if cfg.Password != "entity-secret" || cfg.Host != "smtp.example.com" {
		t.Fatalf("unexpected config: %+v", cfg)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatalf("sql expectations: %v", err)
	}
}

func TestConfigMailerConfiguredRequiresUsableDefault(t *testing.T) {
	db, mock, err := sqlmock.New()
	if err != nil {
		t.Fatalf("sqlmock: %v", err)
	}
	t.Cleanup(func() { _ = db.Close() })
	box := newMailTestSecretBox(t)
	ciphertext, err := box.Encrypt("smtp-secret")
	if err != nil {
		t.Fatalf("encrypt: %v", err)
	}
	sender := NewConfigMailer(store.NewAuthRepository(&store.DB{DB: db}), box)
	columns := []string{
		"id", "name", "smtp_host", "smtp_port", "encryption", "username",
		"password_encrypted", "sender_name", "sender_email",
		"is_default", "enabled", "updated_at",
	}

	// No persisted default account means mail is not configured.
	mock.ExpectQuery(`SELECT id, name, smtp_host`).WillReturnError(sql.ErrNoRows)
	if sender.Configured(context.Background()) {
		t.Fatal("Configured = true without a default mail account")
	}

	// A complete default account makes the sender usable.
	mock.ExpectQuery(`SELECT id, name, smtp_host`).
		WillReturnRows(sqlmock.NewRows(columns).AddRow(
			3, "SMTP", "smtp.example.com", 465, "tls", "noreply@example.com",
			ciphertext, "", "", true, true, time.Now()))
	if !sender.Configured(context.Background()) {
		t.Fatal("Configured = false with a complete default account")
	}

	// An incomplete row (empty host) is still unconfigured.
	mock.ExpectQuery(`SELECT id, name, smtp_host`).
		WillReturnRows(sqlmock.NewRows(columns).AddRow(
			4, "empty", "", 465, "tls", "", "", "", "", true, true, time.Now()))
	if sender.Configured(context.Background()) {
		t.Fatal("Configured = true for an incomplete default account")
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatalf("sql expectations: %v", err)
	}
}
