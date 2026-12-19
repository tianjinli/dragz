-- Sync every sequence to the max id already present in its owning column.
--
-- 001_system_init.sql (and later migrations such as 013's tenant seed) insert
-- seed rows with EXPLICIT ids, which leaves the attached BIGSERIAL sequences
-- still positioned at 1. The first INSERT that relies on the sequence — the
-- application bootstrap seeding sys_menu — then collides on the primary key.
-- For every sequence with an owned column, set the sequence to max(id); for
-- empty tables reset it to 1 with is_called=false so the next value is 1.
-- Idempotent: re-running just recomputes the same values.
BEGIN;

-- FORCE ROW LEVEL SECURITY applies to the table owner too. Without bypassing
-- it, max(id) reads NULL for every tenant table and every sequence is reset
-- to 1, so the first bootstrap INSERT collides with an existing seed row.
SELECT set_config('app.rls_bypass', 'on', true);

DO $$
DECLARE
  r record;
  v_max BIGINT;
BEGIN
  FOR r IN
    SELECT c.relname AS seq_name, t.relname AS tbl_name, a.attname AS col_name
    FROM pg_class c
    JOIN pg_namespace n ON n.oid = c.relnamespace AND n.nspname = 'public'
    JOIN pg_depend d
      ON d.objid = c.oid AND d.classid = 'pg_class'::regclass AND d.deptype = 'a'
    JOIN pg_class t ON t.oid = d.refobjid
    JOIN pg_attribute a ON a.attrelid = t.oid AND a.attnum = d.refobjsubid
    WHERE c.relkind = 'S'
  LOOP
    EXECUTE format('SELECT max(%I) FROM public.%I', r.col_name, r.tbl_name) INTO v_max;
    IF v_max IS NULL THEN
      EXECUTE format('SELECT setval(%L, 1, false)', r.seq_name);
    ELSE
      EXECUTE format('SELECT setval(%L, %s, true)', r.seq_name, v_max);
    END IF;
  END LOOP;
END $$;

COMMIT;
