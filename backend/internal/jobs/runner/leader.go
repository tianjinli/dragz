package runner

import (
	"context"
	"database/sql"
	"fmt"
	"sync"
	"time"
)

const schedulerAdvisoryLockKey int64 = 1129523023

type scheduleLock interface {
	Acquire(context.Context) error
	Check(context.Context) error
	Release() error
}

type postgresScheduleLock struct {
	db   *sql.DB
	mu   sync.Mutex
	conn *sql.Conn
}

func newPostgresScheduleLock(db *sql.DB) *postgresScheduleLock {
	return &postgresScheduleLock{db: db}
}

func (l *postgresScheduleLock) Acquire(ctx context.Context) error {
	conn, err := l.db.Conn(ctx)
	if err != nil {
		return fmt.Errorf("open scheduler lock connection: %w", err)
	}
	l.mu.Lock()
	l.conn = conn
	l.mu.Unlock()
	for {
		var acquired bool
		if err := conn.QueryRowContext(ctx, `SELECT pg_try_advisory_lock($1)`, schedulerAdvisoryLockKey).Scan(&acquired); err != nil {
			l.mu.Lock()
			l.conn = nil
			l.mu.Unlock()
			_ = conn.Close()
			return fmt.Errorf("acquire scheduler lock: %w", err)
		}
		if acquired {
			return nil
		}
		timer := time.NewTimer(2 * time.Second)
		select {
		case <-ctx.Done():
			timer.Stop()
			l.mu.Lock()
			l.conn = nil
			l.mu.Unlock()
			_ = conn.Close()
			return ctx.Err()
		case <-timer.C:
		}
	}
}

func (l *postgresScheduleLock) Check(ctx context.Context) error {
	l.mu.Lock()
	conn := l.conn
	l.mu.Unlock()
	if conn == nil {
		return sql.ErrConnDone
	}
	var held bool
	if err := conn.QueryRowContext(ctx, `
SELECT EXISTS (
  SELECT 1 FROM pg_locks
  WHERE locktype = 'advisory' AND pid = pg_backend_pid()
    AND classid = 0 AND objid = $1::oid
)`, schedulerAdvisoryLockKey).Scan(&held); err != nil {
		return fmt.Errorf("check scheduler lock: %w", err)
	}
	if !held {
		return fmt.Errorf("scheduler leadership lock was lost")
	}
	return nil
}

func (l *postgresScheduleLock) Release() error {
	l.mu.Lock()
	conn := l.conn
	l.conn = nil
	l.mu.Unlock()
	if conn == nil {
		return nil
	}
	_, lockErr := conn.ExecContext(context.Background(), `SELECT pg_advisory_unlock($1)`, schedulerAdvisoryLockKey)
	closeErr := conn.Close()
	if lockErr != nil {
		return lockErr
	}
	return closeErr
}
