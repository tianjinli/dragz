package jobs

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"

	"dragz-admin/backend/internal/pkg/ctxkey"
	jobasynq "dragz-admin/backend/internal/jobs/asynq"
	"dragz-admin/backend/internal/noticenotify"
	"dragz-admin/backend/internal/security"
	"dragz-admin/backend/internal/store"
	"dragz-admin/backend/platform/eventbus"
)

// HandlerEnv is what a maintenance handler is allowed to touch.
type HandlerEnv struct {
	DB      *store.DB
	Repo    *store.AuthRepository
	Secrets *security.SecretBox
	WS      noticenotify.Pusher
	Tenants *store.TenantRepository
	Bus     *eventbus.Bus
}

var AllowedHandlers = []string{
	"maintenance.cleanup_refresh_tokens",
	"maintenance.cleanup_audit_logs",
	"maintenance.cleanup_failed_uploads",
	"maintenance.cleanup_storage_test_files",
	"maintenance.cleanup_orphan_files",
	"maintenance.cleanup_job_logs",
	"notice.publish_due",
	"notice.notify_due",
	"outbox.publish",
	"billing.reconcile_subscriptions",
	"tenant.purge_due",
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
	case "maintenance.cleanup_refresh_tokens":
		err = runPlatformScope(ctx, env.DB, func(tx *store.Tx) error {
			var txErr error
			result, txErr = tx.ExecContext(ctx, `DELETE FROM sys_refresh_token
      WHERE id IN (
        SELECT id FROM sys_refresh_token
        WHERE expires_at < `+cutoff+`
           OR (revoked_at IS NOT NULL AND revoked_at < `+cutoff+`)
        LIMIT 10000
      )`)
			return txErr
		})
	case "maintenance.cleanup_audit_logs":
		total := int64(0)
		if err := runPlatformScope(ctx, env.DB, func(tx *store.Tx) error {
			for _, query := range []string{
				`DELETE FROM sys_login_log WHERE id IN (
        SELECT id FROM sys_login_log WHERE created_at < ` + cutoff + ` LIMIT 10000)`,
				`DELETE FROM sys_operation_log WHERE id IN (
        SELECT id FROM sys_operation_log WHERE created_at < ` + cutoff + ` LIMIT 10000)`,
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
	case "maintenance.cleanup_failed_uploads":
		err = runPlatformScope(ctx, env.DB, func(tx *store.Tx) error {
			var txErr error
			result, txErr = tx.ExecContext(ctx, `UPDATE sys_file SET deleted_at = NOW(), status = 'purged'
      WHERE id IN (
        SELECT id FROM sys_file
        WHERE status = 'failed' AND deleted_at IS NULL
          AND created_at < `+cutoff+`
        LIMIT 10000
      )`)
			return txErr
		})
	case "maintenance.cleanup_storage_test_files":
		retentionHours := payload.RetentionHours
		if retentionHours <= 0 {
			retentionHours = 24
		}
		if retentionHours > 168 {
			return "", errors.New("retentionHours cannot exceed 168")
		}
		return cleanupStorageTestFiles(ctx, env.DB, env.Repo, env.Secrets, retentionHours)
	case "maintenance.cleanup_orphan_files":
		if payload.MaxFiles > 5000 {
			return "", errors.New("maxFiles cannot exceed 5000")
		}
		return cleanupOrphanFiles(ctx, env.DB, env.Repo, env.Tenants, env.Secrets, payload.GraceDays, payload.MaxFiles, payload.RecycleDays)
	case "maintenance.cleanup_job_logs":
		// sys_job_log keeps one row per attempt and has no other retention
		// path, so without this handler the table only ever grows.
		err = runPlatformScope(ctx, env.DB, func(tx *store.Tx) error {
			var txErr error
			result, txErr = tx.ExecContext(ctx, `DELETE FROM sys_job_log
      WHERE id IN (
        SELECT id FROM sys_job_log
        WHERE started_at < `+cutoff+`
        LIMIT 10000
      )`)
			return txErr
		})
	case "notice.publish_due":
		// A draft may carry a future publish_at. Promote due drafts so the
		// existing due-notify dispatcher can deliver them in the same cycle.
		// published_by falls back to the author: the publish is system-triggered,
		// but recipients still expect someone in the 发布人 column.
		err = runPlatformScope(ctx, env.DB, func(tx *store.Tx) error {
			var txErr error
			result, txErr = tx.ExecContext(ctx, `UPDATE sys_notice
      SET status = 'published', published_by = created_by,
          notified_at = NULL, updated_by = created_by
      WHERE id IN (
        SELECT id FROM sys_notice
        WHERE deleted_at IS NULL AND status = 'draft'
          AND publish_at IS NOT NULL AND publish_at <= NOW()
        LIMIT 1000
      )`)
			return txErr
		})
	case "notice.notify_due":
		delivered, deliverErr := noticenotify.DeliverDue(ctx, env.Repo, env.WS, 50)
		if deliverErr != nil {
			return "", deliverErr
		}
		return fmt.Sprintf("delivered %d notice(s)", delivered), nil
	case "outbox.publish":
		return publishOutbox(ctx, env)
	case "billing.reconcile_subscriptions":
		return reconcileSubscriptions(ctx, env)
	case "tenant.purge_due":
		return purgeDueTenants(ctx, env)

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
