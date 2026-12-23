package jobs

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"

	jobasynq "dragz-admin/backend/internal/jobs/asynq"
	"dragz-admin/backend/internal/pkg/ctxkey"
	"dragz-admin/backend/internal/security"
	"dragz-admin/backend/internal/store"
)

// HandlerEnv is what a maintenance handler is allowed to touch.
type HandlerEnv struct {
	DB      *store.DB
	Repo    *store.AuthRepository
	Secrets *security.SecretBox
	Tenants *store.TenantRepository
}

var AllowedHandlers = []string{
	"cleanup.refresh_tokens",
	"cleanup.audit_logs",
	"cleanup.failed_uploads",
	"cleanup.storage_test_files",
	"cleanup.orphan_files",
	"cleanup.job_logs",
	"notice.publish_due",
}

// HandlerAllowed reports whether a handler name is in the allowlist. A job row is data, so the handler name it carries must never reach arbitrary code.
func HandlerAllowed(handler string) bool {
	for _, candidate := range AllowedHandlers {
		if candidate == handler {
			return true
		}
	}
	return false
}

// QueueFor chooses the asynq queue for a handler. All scheduled jobs are
// platform-owned, so every handler lands on the platform queue.
func QueueFor(handler string) string {
	_ = handler
	return jobasynq.PlatformQueue
}

// runPlatformScope runs fn in a transaction with RLS bypass so a single
// platform job can clean every tenant's rows. Tenant tables use FORCE RLS;
// without bypass a pooled connection matches zero rows.
func runPlatformScope(ctx context.Context, db *store.DB, fn func(tx *store.Tx) error) error {
	tx, err := db.BeginTx(ctxkey.WithRLSBypass(ctx, true), nil)
	if err != nil {
		return err
	}
	if err := fn(tx); err != nil {
		_ = tx.Rollback()
		return err
	}
	return tx.Commit()
}

// RunHandler dispatches one allowlisted maintenance handler. Every limit in the payload is clamped here rather than in SQL, so a malformed payload cannot delete the whole table in one statement.
func RunHandler(ctx context.Context, env HandlerEnv, job store.ScheduledJob) (string, error) {
	payload := struct {
		RetentionDays  int `json:"retentionDays"`
		RetentionHours int `json:"retentionHours"`
		GraceDays      int `json:"graceDays"`
		RecycleDays    int `json:"recycleDays"`
		MaxFiles       int `json:"maxFiles"`
	}{}
	_ = json.Unmarshal(job.Payload, &payload)
	if payload.RetentionDays <= 0 {
		payload.RetentionDays = 30
	}
	if payload.RetentionDays > 3650 {
		return "", errors.New("retentionDays cannot exceed 3650")
	}
	cutoff := fmt.Sprintf("NOW() - (%d * INTERVAL '1 day')", payload.RetentionDays)
	var result sql.Result
	var err error
	switch job.Handler {
	case "cleanup.refresh_tokens":
		err = runPlatformScope(ctx, env.DB, func(tx *store.Tx) error {
			var txErr error
			result, txErr = tx.ExecContext(ctx, fmt.Sprintf(sqlQuery("RunHandlerDeleteSysRefreshToken"), cutoff, cutoff))
			return txErr
		})
	case "cleanup.audit_logs":
		total := int64(0)
		if err := runPlatformScope(ctx, env.DB, func(tx *store.Tx) error {
			for _, query := range []string{
				fmt.Sprintf(sqlQuery("RunHandlerDeleteSysLoginLog"), cutoff),
				fmt.Sprintf(sqlQuery("RunHandlerDeleteSysOperationLog"), cutoff),
			} {
				deleted, deleteErr := tx.ExecContext(ctx, query)
				if deleteErr != nil {
					return deleteErr
				}
				count, _ := deleted.RowsAffected()
				total += count
			}
			return nil
		}); err != nil {
			return "", err
		}
		return fmt.Sprintf("deleted %d audit records", total), nil
	case "cleanup.failed_uploads":
		err = runPlatformScope(ctx, env.DB, func(tx *store.Tx) error {
			var txErr error
			result, txErr = tx.ExecContext(ctx, fmt.Sprintf(sqlQuery("RunHandlerUpdateSysFile"), cutoff))
			return txErr
		})
	case "cleanup.storage_test_files":
		retentionHours := payload.RetentionHours
		if retentionHours <= 0 {
			retentionHours = 24
		}
		if retentionHours > 168 {
			return "", errors.New("retentionHours cannot exceed 168")
		}
		return cleanupStorageTestFiles(ctx, env.DB, env.Repo, env.Secrets, retentionHours)
	case "cleanup.orphan_files":
		if payload.MaxFiles > 5000 {
			return "", errors.New("maxFiles cannot exceed 5000")
		}
		return cleanupOrphanFiles(ctx, env.DB, env.Repo, env.Tenants, env.Secrets, payload.GraceDays, payload.MaxFiles, payload.RecycleDays)
	case "cleanup.job_logs":
		// sys_scheduled_job_log keeps one row per attempt and has no other retention
		// path, so without this handler the table only ever grows.
		err = runPlatformScope(ctx, env.DB, func(tx *store.Tx) error {
			var txErr error
			result, txErr = tx.ExecContext(ctx, fmt.Sprintf(sqlQuery("RunHandlerDeleteSysScheduledJobLog"), cutoff))
			return txErr
		})
	case "notice.publish_due":
		// A draft may carry a future publish_at. Promote due drafts so the
		// due-notify dispatcher (the notice plugin's Runner, which admin-api
		// starts in-process every 30s) delivers them in the same cycle.
		// published_by falls back to the author: the publish is system-triggered,
		// but recipients still expect someone in the 发布人 column.
		// Gate on sys_plugin.enabled and the table's existence in the same
		// transaction: jobs-runner has no in-memory plugin registry, and
		// promoting while disabled would mark notices published without pushing
		// them (they would then never be re-delivered after re-enable). The
		// to_regclass guard keeps the job harmless if the plugin drops its table.
		var publishAllowed bool
		err = runPlatformScope(ctx, env.DB, func(tx *store.Tx) error {
			if queryErr := tx.QueryRowContext(ctx, sqlQuery("RunHandlerNoticePublishAllowed"), "notice").Scan(&publishAllowed); queryErr != nil {
				return queryErr
			}
			if !publishAllowed {
				return nil
			}
			var txErr error
			result, txErr = tx.ExecContext(ctx, sqlQuery("RunHandlerUpdateSysNotice"))
			return txErr
		})
		if err != nil {
			return "", err
		}
		if !publishAllowed {
			return "notice plugin unavailable, skipped", nil
		}
	default:
		return "", errors.New("job handler is not allowlisted")
	}
	if err != nil {
		return "", err
	}
	count, err := result.RowsAffected()
	if err != nil {
		return "", err
	}
	return fmt.Sprintf("affected %d records", count), nil
}
