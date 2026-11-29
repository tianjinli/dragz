-- Drop the short-lived scheduled_at / status='scheduled' split. Planned and
-- actual publication both use publish_at again: a draft may carry a future
-- publish_at, and publishing keeps it via COALESCE(publish_at, NOW()).
-- Idempotent: no-ops when scheduled_at was never added.
BEGIN;

DO $$
BEGIN
  IF EXISTS (
    SELECT 1
    FROM information_schema.columns
    WHERE table_schema = 'public'
      AND table_name = 'sys_notice'
      AND column_name = 'scheduled_at'
  ) THEN
    -- Rows that were promoted to 'scheduled' are equivalent to published
    -- notices waiting for a future publish_at; fold them back first.
    UPDATE sys_notice
    SET status = 'published',
        publish_at = COALESCE(publish_at, scheduled_at, NOW())
    WHERE status = 'scheduled';

    -- Drafts that only stored a plan on scheduled_at keep that plan on publish_at.
    UPDATE sys_notice
    SET publish_at = scheduled_at
    WHERE status = 'draft'
      AND publish_at IS NULL
      AND scheduled_at IS NOT NULL;

    DROP INDEX IF EXISTS idx_notice_due_publish;
    ALTER TABLE sys_notice DROP COLUMN scheduled_at;
  END IF;
END $$;

COMMIT;
