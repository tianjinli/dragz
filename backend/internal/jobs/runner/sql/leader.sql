-- name: AcquireSelect
SELECT pg_try_advisory_lock($1)

-- name: CheckSelectPgLocks
SELECT EXISTS (
  SELECT 1 FROM pg_locks
  WHERE locktype = 'advisory' AND pid = pg_backend_pid()
    AND classid = 0 AND objid = $1::oid
)

-- name: ReleaseSelect
SELECT pg_advisory_unlock($1)

