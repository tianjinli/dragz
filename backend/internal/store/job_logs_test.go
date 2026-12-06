package store

import (
	"context"
	"testing"
	"time"

	"github.com/DATA-DOG/go-sqlmock"
)

func TestListJobLogsAppliesStatusAndTimeFilters(t *testing.T) {
	db, mock, err := sqlmock.New()
	if err != nil {
		t.Fatalf("sqlmock: %v", err)
	}
	defer db.Close()
	mock.MatchExpectationsInOrder(false)

	from := time.Date(2026, 9, 1, 0, 0, 0, 0, time.UTC)
	to := from.Add(30 * 24 * time.Hour)

	mock.ExpectQuery(`SELECT COUNT\(\*\) FROM sys_scheduled_job_log`).
		WithArgs(uint64(9), "false", from, to).
		WillReturnRows(sqlmock.NewRows([]string{"count"}).AddRow(int64(1)))
	mock.ExpectQuery(`SELECT id, job_id, trigger_type, started_at`).
		WithArgs(uint64(9), "false", from, to, int32(0), int32(20)).
		WillReturnRows(sqlmock.NewRows([]string{
			"id", "job_id", "trigger_type", "started_at", "finished_at",
			"success", "attempt", "output", "error_message", "created_at",
		}).AddRow(int64(7), uint64(9), "manual", from, nil, int16(0), int32(1), "", "boom", from))

	repo := NewAuthRepository(&DB{DB: db})
	items, total, err := repo.ListJobLogs(context.Background(), 9, JobLogFilter{
		Success: "false",
		From:    &from,
		To:      &to,
	}, 1, 20)
	if err != nil {
		t.Fatalf("ListJobLogs: %v", err)
	}
	if total != 1 || len(items) != 1 {
		t.Fatalf("ListJobLogs = (%d items, total %d); want (1, 1)", len(items), total)
	}
	if items[0].ErrorMessage != "boom" || items[0].Success == nil || *items[0].Success {
		t.Fatalf("mapped log = %+v", items[0])
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatalf("sql expectations: %v", err)
	}
}
