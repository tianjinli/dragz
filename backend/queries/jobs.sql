-- name: ListJobs :many
SELECT id, name, handler, cron_expression,
  COALESCE(payload, '{}'::jsonb) AS payload, timeout_seconds, max_retries, enabled, last_run_at,
  next_run_at, created_at, updated_at
FROM sys_scheduled_job
WHERE deleted_at IS NULL
ORDER BY id DESC;

-- name: GetJobByID :one
SELECT id, name, handler, cron_expression,
  COALESCE(payload, '{}'::jsonb) AS payload, timeout_seconds, max_retries, enabled, last_run_at,
  next_run_at, created_at, updated_at
FROM sys_scheduled_job
WHERE id = $1 AND deleted_at IS NULL;

-- name: CreateJob :one
INSERT INTO sys_scheduled_job
  (name, handler, cron_expression, payload, timeout_seconds, max_retries, enabled, next_run_at,
   created_by, updated_by)
VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $9)
RETURNING id;

-- name: UpdateJob :execrows
UPDATE sys_scheduled_job SET name = $1,
  handler = $2, cron_expression = $3, payload = $4, timeout_seconds = $5, max_retries = $6,
  enabled = $7, next_run_at = $8, updated_by = $9
WHERE id = $10 AND deleted_at IS NULL;

-- name: SoftDeleteJob :execrows
UPDATE sys_scheduled_job SET deleted_at = NOW(), enabled = FALSE, next_run_at = NULL, updated_by = $2
WHERE id = $1 AND deleted_at IS NULL;

-- name: ListEnabledJobs :many
-- Jobs are a platform catalog; the scheduler registers every enabled row once.
SELECT id, name, handler, cron_expression,
  COALESCE(payload, '{}'::jsonb) AS payload, timeout_seconds, max_retries, enabled, last_run_at,
  next_run_at, created_at, updated_at
FROM sys_scheduled_job
WHERE deleted_at IS NULL AND enabled = TRUE
ORDER BY id;

-- name: UpdateJobNextRunAt :exec
UPDATE sys_scheduled_job SET next_run_at = $1
WHERE id = $2 AND deleted_at IS NULL;

-- name: TouchJobLastRunAt :exec
UPDATE sys_scheduled_job SET last_run_at = NOW() WHERE id = $1;

-- name: LatestJobLogSince :one
SELECT id, job_id, trigger_type, started_at,
  finished_at, success, attempt, COALESCE(output, '') AS output,
  COALESCE(error_message, '') AS error_message, created_at
FROM sys_scheduled_job_log
WHERE job_id = $1 AND trigger_type = $2 AND started_at >= $3
ORDER BY id DESC
LIMIT 1;

-- name: StartJobLog :one
INSERT INTO sys_scheduled_job_log (job_id, trigger_type, started_at, attempt)
VALUES ($1, $2, NOW(), $3)
RETURNING id;

-- name: FinishJobLog :exec
UPDATE sys_scheduled_job_log SET finished_at = NOW(), success = $1,
  output = $2, error_message = $3
WHERE id = $4 AND job_id = $5;

-- name: CountJobLogs :one
SELECT COUNT(*) FROM sys_scheduled_job_log
WHERE job_id = sqlc.arg(job_id)
  AND (
    sqlc.arg(success_filter)::text = ''
    OR (sqlc.arg(success_filter)::text = 'running' AND success IS NULL)
    OR (sqlc.arg(success_filter)::text = 'true' AND success = TRUE)
    OR (sqlc.arg(success_filter)::text = 'false' AND success = FALSE)
  )
  AND (sqlc.narg(from_at)::timestamptz IS NULL OR started_at >= sqlc.narg(from_at)::timestamptz)
  AND (sqlc.narg(to_at)::timestamptz IS NULL OR started_at <= sqlc.narg(to_at)::timestamptz);

-- name: ListJobLogs :many
SELECT id, job_id, trigger_type, started_at,
  finished_at, success, attempt, COALESCE(output, '') AS output,
  COALESCE(error_message, '') AS error_message, created_at
FROM sys_scheduled_job_log
WHERE job_id = sqlc.arg(job_id)
  AND (
    sqlc.arg(success_filter)::text = ''
    OR (sqlc.arg(success_filter)::text = 'running' AND success IS NULL)
    OR (sqlc.arg(success_filter)::text = 'true' AND success = TRUE)
    OR (sqlc.arg(success_filter)::text = 'false' AND success = FALSE)
  )
  AND (sqlc.narg(from_at)::timestamptz IS NULL OR started_at >= sqlc.narg(from_at)::timestamptz)
  AND (sqlc.narg(to_at)::timestamptz IS NULL OR started_at <= sqlc.narg(to_at)::timestamptz)
ORDER BY id DESC
LIMIT sqlc.arg(row_limit) OFFSET sqlc.arg(row_offset);

-- name: HasRunningJobLog :one
SELECT EXISTS(
  SELECT 1 FROM sys_scheduled_job_log WHERE job_id = $1 AND finished_at IS NULL
) AS running;

-- name: ReapStaleJobLogs :execrows
-- A worker that died mid-run left its attempt row open forever. Once the
-- job's own timeout plus a grace period has passed, nothing can still be
-- writing that row, so mark it failed the way the executor would have.
UPDATE sys_scheduled_job_log jl
SET finished_at = NOW(), success = FALSE,
  error_message = 'skipped: reaped stale run (worker lost before completion)'
FROM sys_scheduled_job j
WHERE jl.job_id = j.id
  AND jl.finished_at IS NULL
  AND jl.started_at < NOW() - ((GREATEST(j.timeout_seconds, 1) + sqlc.arg(grace_seconds)::int) * INTERVAL '1 second');

-- name: RecordSkippedJobLog :exec
-- A run the runner refused before it started (deferral exhausted) still has
-- to show up in the job log, or the admin UI reports a silently clean record.
INSERT INTO sys_scheduled_job_log (job_id, trigger_type, started_at, finished_at, success, attempt, error_message)
VALUES ($1, $2, NOW(), NOW(), FALSE, $3, $4);
