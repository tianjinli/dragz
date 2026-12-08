package jobs

import (
	"context"
	"encoding/json"
	"testing"
	"time"

	"github.com/DATA-DOG/go-sqlmock"

	jobasynq "dragz-admin/backend/internal/jobs/asynq"
	"dragz-admin/backend/internal/store"
	"dragz-admin/backend/platform/eventbus"
)

func TestHandlerAllowlist(t *testing.T) {
	if !HandlerAllowed("cleanup.audit_logs") {
		t.Fatal("expected built-in handler to be allowed")
	}
	if !HandlerAllowed("cleanup.job_logs") {
		t.Fatal("expected job log retention handler to be allowed")
	}
	if !HandlerAllowed("outbox.publish") {
		t.Fatal("expected outbox relay handler to be allowed")
	}
	if !HandlerAllowed("billing.reconcile_subscriptions") {
		t.Fatal("expected billing reconcile handler to be allowed")
	}
	if !HandlerAllowed("tenant.purge_due") {
		t.Fatal("expected tenant purge handler to be allowed")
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

func TestPublishOutboxSetsTenantAndMarksSent(t *testing.T) {
	db, mock, err := sqlmock.New()
	if err != nil {
		t.Fatalf("sqlmock: %v", err)
	}
	defer db.Close()
	wrapped := &store.DB{DB: db}
	bus := eventbus.New()
	var published string
	bus.Subscribe("notice.published", func(_ context.Context, ev eventbus.Event) error {
		published = ev.Name
		body, _ := ev.Payload.(map[string]any)
		if body["tenantId"] != uint64(7) || body["id"] != uint64(8) {
			t.Fatalf("unexpected event payload: %#v", ev.Payload)
		}
		return nil
	})

	expectPendingOutbox(mock)
	expectMarkOutboxSent(mock)

	output, err := RunHandler(context.Background(), HandlerEnv{
		DB: wrapped, Repo: store.NewAuthRepository(wrapped),
		Tenants: store.NewTenantRepository(wrapped), Bus: bus,
	}, store.ScheduledJob{Handler: "outbox.publish"})
	if err != nil {
		t.Fatalf("publish outbox: %v", err)
	}
	if output != "published 1 outbox event(s), failed 0" || published != "notice.published" {
		t.Fatalf("output %q published %q", output, published)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatalf("sql expectations: %v", err)
	}
}

func TestPublishOutboxNilBusMarksSent(t *testing.T) {
	db, mock, err := sqlmock.New()
	if err != nil {
		t.Fatalf("sqlmock: %v", err)
	}
	defer db.Close()
	wrapped := &store.DB{DB: db}

	expectPendingOutbox(mock)
	expectMarkOutboxSent(mock)

	output, err := RunHandler(context.Background(), HandlerEnv{
		DB: wrapped, Repo: store.NewAuthRepository(wrapped),
		Tenants: store.NewTenantRepository(wrapped),
	}, store.ScheduledJob{Handler: "outbox.publish"})
	if err != nil {
		t.Fatalf("publish outbox: %v", err)
	}
	if output != "published 1 outbox event(s), failed 0" {
		t.Fatalf("output %q", output)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatalf("sql expectations: %v", err)
	}
}

func expectPendingOutbox(mock sqlmock.Sqlmock) {
	// The relay first returns rows stranded by a dead worker, then claims a
	// batch. Both run on the platform identity, so both carry the bypass.
	mock.ExpectBegin()
	mock.ExpectExec(`SELECT set_config\('app\.tenant_id'`).WithArgs("0").WillReturnResult(sqlmock.NewResult(0, 0))
	mock.ExpectExec(`SELECT set_config\('app\.rls_bypass'`).WithArgs("true").WillReturnResult(sqlmock.NewResult(0, 0))
	mock.ExpectExec(`ReclaimStaleOutbox`).WithArgs(int32(900)).WillReturnResult(sqlmock.NewResult(0, 0))
	mock.ExpectCommit()

	mock.ExpectBegin()
	mock.ExpectExec(`SELECT set_config\('app\.tenant_id'`).WithArgs("0").WillReturnResult(sqlmock.NewResult(0, 0))
	mock.ExpectExec(`SELECT set_config\('app\.rls_bypass'`).WithArgs("true").WillReturnResult(sqlmock.NewResult(0, 0))
	// The relay claims rather than lists: worker id plus batch size.
	mock.ExpectQuery(`FROM sys_outbox`).WithArgs(sqlmock.AnyArg(), int32(100)).
		WillReturnRows(sqlmock.NewRows([]string{"id", "tenant_id", "event_type", "payload", "created_at"}).
			AddRow(int64(8), uint64(7), "notice.published", []byte(`{"noticeId":1}`), time.Now()))
	mock.ExpectCommit()
}

func expectMarkOutboxSent(mock sqlmock.Sqlmock) {
	mock.ExpectBegin()
	mock.ExpectExec(`SELECT set_config\('app\.tenant_id'`).WithArgs("7").WillReturnResult(sqlmock.NewResult(0, 0))
	mock.ExpectExec(`SELECT set_config\('app\.rls_bypass'`).WithArgs("false").WillReturnResult(sqlmock.NewResult(0, 0))
	mock.ExpectExec(`UPDATE sys_outbox`).WithArgs(int64(8)).WillReturnResult(sqlmock.NewResult(0, 1))
	mock.ExpectCommit()
}

// A poison event must not block the batch: the failing row is marked failed
// (backoff + eventual dead-letter) and the next event is still delivered.
func TestPublishOutboxMarksFailedAndContinues(t *testing.T) {
	db, mock, err := sqlmock.New()
	if err != nil {
		t.Fatalf("sqlmock: %v", err)
	}
	defer db.Close()
	wrapped := &store.DB{DB: db}

	mock.ExpectBegin()
	mock.ExpectExec(`SELECT set_config\('app\.tenant_id'`).WithArgs("0").WillReturnResult(sqlmock.NewResult(0, 0))
	mock.ExpectExec(`SELECT set_config\('app\.rls_bypass'`).WithArgs("true").WillReturnResult(sqlmock.NewResult(0, 0))
	mock.ExpectExec(`ReclaimStaleOutbox`).WithArgs(int32(900)).WillReturnResult(sqlmock.NewResult(0, 0))
	mock.ExpectCommit()

	mock.ExpectBegin()
	mock.ExpectExec(`SELECT set_config\('app\.tenant_id'`).WithArgs("0").WillReturnResult(sqlmock.NewResult(0, 0))
	mock.ExpectExec(`SELECT set_config\('app\.rls_bypass'`).WithArgs("true").WillReturnResult(sqlmock.NewResult(0, 0))
	// Row 1 carries a payload that is not JSON, row 2 is fine.
	mock.ExpectQuery(`FROM sys_outbox`).WithArgs(sqlmock.AnyArg(), int32(100)).
		WillReturnRows(sqlmock.NewRows([]string{"id", "tenant_id", "event_type", "payload", "created_at"}).
			AddRow(int64(1), uint64(7), "notice.published", []byte(`not-json`), time.Now()).
			AddRow(int64(2), uint64(7), "notice.published", []byte(`{"noticeId":2}`), time.Now()))
	mock.ExpectCommit()

	// Failure marker for row 1 (tenant session, status stays retryable). The
	// statement takes the error text first and the row id second.
	mock.ExpectBegin()
	mock.ExpectExec(`SELECT set_config\('app\.tenant_id'`).WithArgs("7").WillReturnResult(sqlmock.NewResult(0, 0))
	mock.ExpectExec(`SELECT set_config\('app\.rls_bypass'`).WithArgs("false").WillReturnResult(sqlmock.NewResult(0, 0))
	mock.ExpectExec(`UPDATE sys_outbox`).WithArgs(sqlmock.AnyArg(), int64(1)).WillReturnResult(sqlmock.NewResult(0, 1))
	mock.ExpectCommit()

	// Row 2 is delivered (nil bus only marks it sent).
	mock.ExpectBegin()
	mock.ExpectExec(`SELECT set_config\('app\.tenant_id'`).WithArgs("7").WillReturnResult(sqlmock.NewResult(0, 0))
	mock.ExpectExec(`SELECT set_config\('app\.rls_bypass'`).WithArgs("false").WillReturnResult(sqlmock.NewResult(0, 0))
	mock.ExpectExec(`UPDATE sys_outbox`).WithArgs(int64(2)).WillReturnResult(sqlmock.NewResult(0, 1))
	mock.ExpectCommit()

	// A bus must be wired for the payload to be parsed at all: without one the
	// relay only advances the row and never looks at its body.
	output, err := RunHandler(context.Background(), HandlerEnv{
		DB: wrapped, Repo: store.NewAuthRepository(wrapped),
		Tenants: store.NewTenantRepository(wrapped), Bus: eventbus.New(),
	}, store.ScheduledJob{Handler: "outbox.publish"})
	if err != nil {
		t.Fatalf("publish outbox: %v", err)
	}
	if output != "published 1 outbox event(s), failed 1" {
		t.Fatalf("output %q", output)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatalf("sql expectations: %v", err)
	}
}
