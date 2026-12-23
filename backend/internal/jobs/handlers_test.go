package jobs

import (
	"context"
	"encoding/json"
	"testing"

	"github.com/DATA-DOG/go-sqlmock"

	jobasynq "dragz-admin/backend/internal/jobs/asynq"
	"dragz-admin/backend/internal/store"
)

func TestHandlerAllowlist(t *testing.T) {
	if !HandlerAllowed("cleanup.audit_logs") {
		t.Fatal("expected built-in handler to be allowed")
	}
	if !HandlerAllowed("cleanup.job_logs") {
		t.Fatal("expected job log retention handler to be allowed")
	}
	if HandlerAllowed("tenant.purge_due") {
		t.Fatal("retired tenant purge handler must not be allowed")
	}
	if !HandlerAllowed("notice.publish_due") {
		t.Fatal("expected scheduled notice publish handler to be allowed")
	}
	if HandlerAllowed("shell.exec") {
		t.Fatal("arbitrary handler must not be allowed")
	}
}

func TestQueueForUsesPlatformQueue(t *testing.T) {
	for _, handler := range AllowedHandlers {
		if QueueFor(handler) != jobasynq.PlatformQueue {
			t.Fatalf("%s must use the platform queue", handler)
		}
	}
}

func TestRunHandlerRejectsUnknownHandler(t *testing.T) {
	db, _, err := sqlmock.New()
	if err != nil {
		t.Fatalf("sqlmock: %v", err)
	}
	defer db.Close()
	wrapped := &store.DB{DB: db}

	_, err = RunHandler(context.Background(), HandlerEnv{DB: wrapped}, store.ScheduledJob{
		Handler: "unknown.handler",
		Payload: json.RawMessage(`{"retentionDays":30}`),
	})
	if err == nil {
		t.Fatal("expected error for unknown handler")
	}
}

func TestRunHandlerRejectsLargeRetention(t *testing.T) {
	db, _, err := sqlmock.New()
	if err != nil {
		t.Fatalf("sqlmock: %v", err)
	}
	defer db.Close()
	wrapped := &store.DB{DB: db}

	_, err = RunHandler(context.Background(), HandlerEnv{DB: wrapped}, store.ScheduledJob{
		Handler: "cleanup.refresh_tokens",
		Payload: json.RawMessage(`{"retentionDays":5000}`),
	})
	if err == nil {
		t.Fatal("expected error for excessive retentionDays")
	}
}

func TestRunHandlerCleanupJobLogsRunsWithBypass(t *testing.T) {
	db, mock, err := sqlmock.New()
	if err != nil {
		t.Fatalf("sqlmock: %v", err)
	}
	defer db.Close()
	wrapped := &store.DB{DB: db}

	mock.ExpectBegin()
	mock.ExpectExec(`SELECT set_config\('app\.tenant_id'`).WithArgs("0").WillReturnResult(sqlmock.NewResult(0, 0))
	mock.ExpectExec(`SELECT set_config\('app\.rls_bypass'`).WithArgs("true").WillReturnResult(sqlmock.NewResult(0, 0))
	mock.ExpectExec(`DELETE FROM sys_scheduled_job_log`).WillReturnResult(sqlmock.NewResult(0, 5))
	mock.ExpectCommit()

	output, err := RunHandler(context.Background(), HandlerEnv{DB: wrapped}, store.ScheduledJob{
		Handler: "cleanup.job_logs",
		Payload: json.RawMessage(`{"retentionDays":30}`),
	})
	if err != nil {
		t.Fatalf("cleanup job logs: %v", err)
	}
	if output != "affected 5 records" {
		t.Fatalf("output = %q", output)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatalf("sql expectations: %v", err)
	}
}

func TestRunHandlerPublishDueNoticesRunsWithBypass(t *testing.T) {
	db, mock, err := sqlmock.New()
	if err != nil {
		t.Fatalf("sqlmock: %v", err)
	}
	defer db.Close()
	wrapped := &store.DB{DB: db}

	mock.ExpectBegin()
	mock.ExpectExec(`SELECT set_config\('app\.tenant_id'`).WithArgs("0").WillReturnResult(sqlmock.NewResult(0, 0))
	mock.ExpectExec(`SELECT set_config\('app\.rls_bypass'`).WithArgs("true").WillReturnResult(sqlmock.NewResult(0, 0))
	mock.ExpectQuery(`SELECT COALESCE\(\(SELECT enabled FROM sys_plugin`).WithArgs("notice").
		WillReturnRows(sqlmock.NewRows([]string{"allowed"}).AddRow(true))
	mock.ExpectExec(`UPDATE sys_notice`).WillReturnResult(sqlmock.NewResult(0, 2))
	mock.ExpectCommit()

	output, err := RunHandler(context.Background(), HandlerEnv{DB: wrapped}, store.ScheduledJob{
		Handler: "notice.publish_due",
		Payload: json.RawMessage(`{}`),
	})
	if err != nil {
		t.Fatalf("publish due notices: %v", err)
	}
	if output != "affected 2 records" {
		t.Fatalf("output = %q", output)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatalf("sql expectations: %v", err)
	}
}

func TestRunHandlerPublishDueNoticesSkipsWhenPluginDisabled(t *testing.T) {
	for _, tc := range []struct {
		name    string
		enabled bool
	}{
		{name: "disabled", enabled: false},
		{name: "missing catalog row", enabled: false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			db, mock, err := sqlmock.New()
			if err != nil {
				t.Fatalf("sqlmock: %v", err)
			}
			defer db.Close()
			wrapped := &store.DB{DB: db}

			mock.ExpectBegin()
			mock.ExpectExec(`SELECT set_config\('app\.tenant_id'`).WithArgs("0").WillReturnResult(sqlmock.NewResult(0, 0))
			mock.ExpectExec(`SELECT set_config\('app\.rls_bypass'`).WithArgs("true").WillReturnResult(sqlmock.NewResult(0, 0))
			mock.ExpectQuery(`SELECT COALESCE\(\(SELECT enabled FROM sys_plugin`).WithArgs("notice").
				WillReturnRows(sqlmock.NewRows([]string{"allowed"}).AddRow(tc.enabled))
			mock.ExpectCommit()

			output, err := RunHandler(context.Background(), HandlerEnv{DB: wrapped}, store.ScheduledJob{
				Handler: "notice.publish_due",
				Payload: json.RawMessage(`{}`),
			})
			if err != nil {
				t.Fatalf("publish due notices: %v", err)
			}
			if output != "notice plugin unavailable, skipped" {
				t.Fatalf("output = %q", output)
			}
			if err := mock.ExpectationsWereMet(); err != nil {
				t.Fatalf("sql expectations: %v", err)
			}
		})
	}
}
