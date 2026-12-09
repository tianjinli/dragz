-- name: DeleteStorageConfigSelect
SELECT set_config('app.rls_bypass', 'true', true)

-- name: DeleteStorageConfigSelect2
SELECT set_config('app.rls_bypass', 'false', true)

