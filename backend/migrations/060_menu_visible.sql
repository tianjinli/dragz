-- Menu visibility is independent of permission grants: a hidden menu still
-- exists in sys_menu (and its buttons still guard endpoints), it just does not
-- appear in the sidebar tree. Existing disabled rows stay hidden.
ALTER TABLE sys_menu ADD COLUMN IF NOT EXISTS visible BOOLEAN NOT NULL DEFAULT TRUE;

UPDATE sys_menu SET visible = FALSE WHERE deleted_at IS NULL AND status = 0;
