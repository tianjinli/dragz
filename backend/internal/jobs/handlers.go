package jobs

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"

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

// IsPlatformHandler reports handlers that scan every tenant. They run on the
// platform queue and do not consume the creating tenant's concurrency slots.
func IsPlatformHandler(handler string) bool {
	switch handler {
	case "notice.notify_due", "outbox.publish", "billing.reconcile_subscriptions", "tenant.purge_due":
		return true
	default:
		return false
	}
}

// QueueFor chooses the asynq queue for a handler.
func QueueFor(handler string) string {
	if IsPlatformHandler(handler) {
		return jobasynq.PlatformQueue
	}
	return jobasynq.DefaultQueue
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
		result, err = env.DB.ExecContext(ctx, `DELETE FROM sys_refresh_token
      WHERE id IN (
        SELECT id FROM sys_refresh_token
        WHERE expires_at < `+cutoff+`
           OR (revoked_at IS NOT NULL AND revoked_at < `+cutoff+`)
        LIMIT 10000
      )`)
	case "maintenance.cleanup_audit_logs":
		tx, txErr := env.DB.BeginTx(ctx, nil)
		if txErr != nil {
			return "", txErr
		}
		defer func() { _ = tx.Rollback() }()
		total := int64(0)
		for _, query := range []string{
			`DELETE FROM sys_login_log WHERE id IN (
        SELECT id FROM sys_login_log WHERE created_at < ` + cutoff + ` LIMIT 10000)`,
			`DELETE FROM sys_operation_log WHERE id IN (
        SELECT id FROM sys_operation_log WHERE created_at < ` + cutoff + ` LIMIT 10000)`,
		} {
			deleted, deleteErr := tx.ExecContext(ctx, query)
			if deleteErr != nil {
				return "", deleteErr
			}
			count, _ := deleted.RowsAffected()
			total += count
		}
		if err := tx.Commit(); err != nil {
			return "", err
		}
		return fmt.Sprintf("deleted %d audit records", total), nil
	case "maintenance.cleanup_failed_uploads":
		result, err = env.DB.ExecContext(ctx, `UPDATE sys_file SET deleted_at = NOW(), status = 'purged'
      WHERE id IN (
        SELECT id FROM sys_file
        WHERE status = 'failed' AND deleted_at IS NULL
          AND created_at < `+cutoff+`
        LIMIT 10000
      )`)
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
