package store

import (
	"context"
	"testing"
	"time"

	"github.com/DATA-DOG/go-sqlmock"

	"dragz-admin/backend/internal/pkg/ctxkey"
)

// A tenant's mail log query must run inside the request transaction: RLS reads
// app.tenant_id from that transaction's SET LOCAL. A bare pool query has no
// tenant session and would return zero rows for every tenant member.
func TestListMailLogsTenantViewUsesTenantSession(t *testing.T) {
	db, mock, err := sqlmock.New()
	if err != nil {
		t.Fatalf("sqlmock: %v", err)
	}
	defer db.Close()
	mock.MatchExpectationsInOrder(true)

	createdAt := time.Date(2026, 12, 15, 14, 21, 26, 0, time.UTC)
	mock.ExpectBegin()
	mock.ExpectExec(`set_config\('app\.tenant_id'`).WithArgs("990922").
		WillReturnResult(sqlmock.NewResult(0, 1))
	mock.ExpectExec(`set_config\('app\.rls_bypass'`).WithArgs("false").
		WillReturnResult(sqlmock.NewResult(0, 1))
	mock.ExpectQuery(`SELECT COUNT\(\*\) FROM sys_mail_log`).WithArgs("", "").
		WillReturnRows(sqlmock.NewRows([]string{"count"}).AddRow(1))
	mock.ExpectQuery(`SELECT l\.id, l\.tenant_id, l\.source, l\.recipient`).WithArgs("", "", 20, 0).
		WillReturnRows(sqlmock.NewRows([]string{
			"id", "tenant_id", "source", "recipient", "subject",
			"content", "status", "error", "created_at",
			"mail_config_id", "mail_config_name", "sent_at",
			"template_code", "template_lang",
		}).AddRow(52, 990922, "invite", "2@dragz.com", "邀请加入 test7",
			"邀请正文", "sent", "", createdAt, 3, "本地邮件", createdAt.Add(-3*time.Second),
			"tenant_member_invite", "zh"))
	mock.ExpectCommit()

	ctx := ctxkey.WithTenantID(context.Background(), 990922)
	repo := NewTenantRepository(&DB{DB: db})
	items, total, err := repo.ListMailLogs(ctx, MailLogFilter{Page: 1, PageSize: 20})
	if err != nil {
		t.Fatalf("ListMailLogs: %v", err)
	}
	if total != 1 || len(items) != 1 {
		t.Fatalf("got total=%d len=%d, want 1/1", total, len(items))
	}
	if items[0].TenantID != 990922 || items[0].Recipient != "2@dragz.com" {
		t.Fatalf("unexpected row: %+v", items[0])
	}
	if items[0].MailConfigID != 3 || items[0].MailConfigName != "本地邮件" {
		t.Fatalf("mail config not joined: %+v", items[0])
	}
	if items[0].SentAt == nil || !items[0].SentAt.Equal(createdAt.Add(-3*time.Second)) {
		t.Fatalf("sent_at not scanned: %+v", items[0].SentAt)
	}
	if items[0].TemplateCode != "tenant_member_invite" || items[0].TemplateLang != "zh" {
		t.Fatalf("template snapshot not scanned: %+v", items[0])
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatalf("sql expectations: %v", err)
	}
}
