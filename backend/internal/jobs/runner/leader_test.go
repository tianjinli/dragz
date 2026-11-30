package runner

import (
	"context"
	"errors"
	"testing"

	"github.com/DATA-DOG/go-sqlmock"

	"dragz-admin/backend/internal/metrics"
)

func TestPostgresScheduleLockLifecycle(t *testing.T) {
	db, mock, err := sqlmock.New(sqlmock.QueryMatcherOption(sqlmock.QueryMatcherEqual))
	if err != nil {
		t.Fatal(err)
	}
	lock := newPostgresScheduleLock(db)
	mock.ExpectQuery(`SELECT pg_try_advisory_lock($1)`).WithArgs(schedulerAdvisoryLockKey).
		WillReturnRows(sqlmock.NewRows([]string{"pg_try_advisory_lock"}).AddRow(true))
	if err := lock.Acquire(context.Background()); err != nil {
		t.Fatalf("Acquire: %v", err)
	}
	mock.ExpectQuery(`
SELECT EXISTS (
  SELECT 1 FROM pg_locks
  WHERE locktype = 'advisory' AND pid = pg_backend_pid()
    AND classid = 0 AND objid = $1::oid
)`).WithArgs(schedulerAdvisoryLockKey).
		WillReturnRows(sqlmock.NewRows([]string{"exists"}).AddRow(true))
	if err := lock.Check(context.Background()); err != nil {
		t.Fatalf("Check: %v", err)
	}
	mock.ExpectExec(`SELECT pg_advisory_unlock($1)`).WithArgs(schedulerAdvisoryLockKey).
		WillReturnResult(sqlmock.NewResult(0, 1))
	if err := lock.Release(); err != nil {
		t.Fatalf("Release: %v", err)
	}
	mock.ExpectClose()
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}

func TestReconcileStopsWhenLeadershipIsLost(t *testing.T) {
	runner := &Runner{
		lock:       fakeScheduleLock{checkErr: errors.New("connection closed")},
		jobMetrics: newJobMetricsForTest(),
	}
	err := runner.reconcileScheduler(context.Background())
	if !errors.Is(err, errSchedulerLeadershipLost) {
		t.Fatalf("expected leadership loss, got %v", err)
	}
}

type fakeScheduleLock struct {
	checkErr error
}

func (f fakeScheduleLock) Acquire(context.Context) error { return nil }
func (f fakeScheduleLock) Check(context.Context) error   { return f.checkErr }
func (f fakeScheduleLock) Release() error                { return nil }

func newJobMetricsForTest() *metrics.JobRegistry {
	return metrics.NewJobRegistry()
}
