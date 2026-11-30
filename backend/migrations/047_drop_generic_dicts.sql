-- 047: keep only the two presentation dictionaries (2026-11-30).
--
-- user_sex (性别) and priority (优先级) are the only dictionaries a generated
-- page reads at runtime. Everything else -- the old normal_disable / yes_no
-- templates, operator-created test types and their items -- is retired here,
-- along with the translations filed under those codes.
--
-- Dictionary type translations move from the legacy `dicttype.<code>` key to
-- `dict.<code>`, so a type and its items live under one namespace:
--   dict.priority        -> 优先级 / Priority
--   dict.priority.low    -> 低 / Low
--
-- Fresh installs never seed the retired rows: 001 only seeds these two types
-- and the bootstrap statements in store/plugin.go use the new key format.

BEGIN;

SELECT set_config('app.rls_bypass', 'on', true);

-- The preset-entity view joins RLS-protected dictionary tables. Run it with
-- the caller's rights so the platform identity used by translation management
-- can see dictionary types and items (the application role has no tenant
-- session on that page and would filter every row out).
ALTER VIEW v_preset_entity SET (security_invoker = true);

-- Drop abandoned dictionary items left soft-deleted under the kept types.
DELETE FROM sys_dict_item WHERE deleted_at IS NOT NULL;

DELETE FROM sys_dict_item
WHERE dict_type_id IN (
  SELECT id FROM sys_dict_type WHERE code NOT IN ('user_sex', 'priority')
);

DELETE FROM sys_dict_type WHERE code NOT IN ('user_sex', 'priority');

-- Legacy type keys and translations for any dictionary we no longer ship.
DELETE FROM sys_translation
WHERE code LIKE 'dicttype.%'
   OR (code LIKE 'dict.%'
       AND code NOT IN ('dict.user_sex', 'dict.priority')
       AND code NOT LIKE 'dict.user_sex.%'
       AND code NOT LIKE 'dict.priority.%');

-- Hidden-code markers for retired translations must not keep the new rows out
-- of the management page when an operator previously hid one of these codes.
DELETE FROM sys_translation_hidden_code
WHERE code LIKE 'dicttype.%'
   OR (code LIKE 'dict.%'
       AND code NOT IN ('dict.user_sex', 'dict.priority')
       AND code NOT LIKE 'dict.user_sex.%'
       AND code NOT LIKE 'dict.priority.%');

INSERT INTO sys_translation (code, lang, value)
SELECT v.code, v.lang, v.value
FROM (VALUES
  ('dict.user_sex', 'en', 'Gender'),
  ('dict.priority', 'en', 'Priority')
) AS v(code, lang, value)
WHERE NOT EXISTS (
  SELECT 1 FROM sys_translation t WHERE t.code = v.code AND t.lang = v.lang
);

COMMIT;
