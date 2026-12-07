-- Retired: route_name was a duplicate Vue-router label. The access menu tree
-- uses sys_menu.code (and meta.title from name) instead.

ALTER TABLE sys_menu DROP COLUMN IF EXISTS route_name;