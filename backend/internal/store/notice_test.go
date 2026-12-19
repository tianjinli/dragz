package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"testing"
	"time"

	"github.com/DATA-DOG/go-sqlmock"

	"dragz-admin/backend/internal/pkg/ctxkey"
)

func TestListDueNoticesForNotifyIncludesTargetType(t *testing.T) {
	db, mock, err := sqlmock.New()
	if err != nil {
		t.Fatalf("sqlmock: %v", err)
	}
	defer db.Close()

	publishAt := time.Date(2026, 11, 28, 8, 0, 0, 0, time.UTC)
	mock.ExpectBegin()
	mock.ExpectExec(`SELECT set_config\('app\.tenant_id'`).WithArgs("0").WillReturnResult(sqlmock.NewResult(0, 0))
	mock.ExpectExec(`SELECT set_config\('app\.rls_bypass'`).WithArgs("false").WillReturnResult(sqlmock.NewResult(0, 0))
	mock.ExpectQuery(`SELECT n.id, n.tenant_id, n.title, n.notice_type, n.priority, n.content, n.target_type`).
		WithArgs(int32(50)).
		WillReturnRows(sqlmock.NewRows([]string{
			"id", "tenant_id", "title", "notice_type", "priority", "content", "target_type", "publish_at", "published_by",
			"publisher_name", "publisher_avatar_file_id",
		}).AddRow(int64(9), uint64(7), "everyone", "announcement", "normal", "body", "all", publishAt, nil, "发布者", uint64(3)))
	mock.ExpectCommit()

	repo := NewAuthRepository(&DB{DB: db})
	items, err := repo.ListDueNoticesForNotify(context.Background(), 0)
	if err != nil {
		t.Fatalf("ListDueNoticesForNotify: %v", err)
	}
	if len(items) != 1 || items[0].TargetType != "all" {
		t.Fatalf("items = %+v, want one all-audience notice", items)
	}
	if items[0].PublisherName != "发布者" || items[0].PublisherAvatarFileID != 3 {
		t.Fatalf("publisher = %+v, want 发布者/3", items[0])
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatalf("sql expectations: %v", err)
	}
}

func TestBackfillLegacyNoticeNotified(t *testing.T) {
	db, mock, err := sqlmock.New()
	if err != nil {
		t.Fatalf("sqlmock: %v", err)
	}
	defer db.Close()

	mock.ExpectBegin()
	mock.ExpectExec(`SELECT set_config\('app\.tenant_id'`).WithArgs("0").WillReturnResult(sqlmock.NewResult(0, 0))
	mock.ExpectExec(`SELECT set_config\('app\.rls_bypass'`).WithArgs("true").WillReturnResult(sqlmock.NewResult(0, 0))
	mock.ExpectExec(`UPDATE sys_notice SET notified_at`).
		WillReturnResult(sqlmock.NewResult(0, 1))
	mock.ExpectCommit()

	repo := NewAuthRepository(&DB{DB: db})
	if err := repo.BackfillLegacyNoticeNotified(context.Background()); err != nil {
		t.Fatalf("BackfillLegacyNoticeNotified: %v", err)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatalf("sql expectations: %v", err)
	}
}

func TestPublishNoticeWithOutboxEmitsEvent(t *testing.T) {
	db, mock, err := sqlmock.New()
	if err != nil {
		t.Fatalf("sqlmock: %v", err)
	}
	defer db.Close()

	mock.ExpectBegin()
	mock.ExpectExec(`SELECT set_config\('app\.tenant_id'`).WithArgs("7").WillReturnResult(sqlmock.NewResult(0, 0))
	mock.ExpectExec(`SELECT set_config\('app\.rls_bypass'`).WithArgs("false").WillReturnResult(sqlmock.NewResult(0, 0))
	mock.ExpectExec(`UPDATE sys_notice SET status = 'published',.*publish_at = COALESCE\(publish_at, NOW\(\)\), published_by`).
		WithArgs(sql.NullInt64{Int64: 4, Valid: true}, int64(9)).
		WillReturnResult(sqlmock.NewResult(0, 1))
	mock.ExpectQuery(`INSERT INTO sys_outbox`).
		WithArgs(uint64(7), "notice.published", json.RawMessage(`{"noticeId":9}`)).
		WillReturnRows(sqlmock.NewRows([]string{"id"}).AddRow(int64(11)))
	mock.ExpectCommit()

	repo := NewAuthRepository(&DB{DB: db})
	if err := repo.PublishNoticeWithOutbox(context.Background(), 9, 4, 7, "notice.published", []byte(`{"noticeId":9}`)); err != nil {
		t.Fatalf("PublishNoticeWithOutbox: %v", err)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatalf("sql expectations: %v", err)
	}
}

func TestValidateNoticeTargets(t *testing.T) {
	db, mock, err := sqlmock.New()
	if err != nil {
		t.Fatalf("sqlmock: %v", err)
	}
	defer db.Close()
	repo := NewAuthRepository(&DB{DB: db})
	base := ctxkey.WithTenantID(context.Background(), 7)

	// The audience check must run on the request transaction: a bare pooled
	// connection has no app.tenant_id session and FORCE RLS would report zero
	// live rows, rejecting every valid target. DBTX(ctx, r.db) is what makes
	// the check share the transaction's RLS session with the picker queries.
	begin := func() (*sql.Tx, context.Context) {
		mock.ExpectBegin()
		mock.ExpectExec(`SELECT set_config\('app\.tenant_id'`).WithArgs("7").WillReturnResult(sqlmock.NewResult(0, 0))
		mock.ExpectExec(`SELECT set_config\('app\.rls_bypass'`).WithArgs("false").WillReturnResult(sqlmock.NewResult(0, 0))
		tx, err := repo.db.BeginTx(base, nil)
		if err != nil {
			t.Fatalf("BeginTx: %v", err)
		}
		return tx.Tx, ctxkey.WithTx(base, tx.Tx)
	}

	tx, ctx := begin()
	mock.ExpectQuery(`SELECT COUNT\(\*\)[\s\S]*FROM sys_department`).
		WillReturnRows(sqlmock.NewRows([]string{"count"}).AddRow(2))
	if err := repo.ValidateNoticeTargets(ctx, "department", []uint64{3, 4, 3}); err != nil {
		t.Fatalf("all live targets should pass: %v", err)
	}
	_ = tx.Commit()

	tx, ctx = begin()
	mock.ExpectQuery(`SELECT COUNT\(\*\)[\s\S]*FROM sys_department`).
		WillReturnRows(sqlmock.NewRows([]string{"count"}).AddRow(1))
	if err := repo.ValidateNoticeTargets(ctx, "department", []uint64{3, 4}); !errors.Is(err, ErrNoticeTargetInvalid) {
		t.Fatalf("disabled/foreign target should fail, got %v", err)
	}
	_ = tx.Rollback()

	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatalf("sql expectations: %v", err)
	}
}
