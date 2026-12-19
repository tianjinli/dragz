-- Retire the error-log page, API and server-side failure capture (2026-11-29).
-- Repeated in bootstrapStatements because migrations only touch an empty PGDATA.
BEGIN;

SELECT set_config('app.rls_bypass', 'on', true);

DROP TABLE IF EXISTS sys_error_log;

COMMIT;
