-- name: filterExistingSourcesSelectTables
SELECT table_name FROM information_schema.tables
	WHERE table_schema = current_schema() AND table_name = ANY(string_to_array($1, ','))

-- name: filterExistingSourcesSelectSysFile
	SELECT id, storage_id, object_key, tenant_id, size
	FROM sys_file
	WHERE status = 'recycled' AND deleted_at IS NULL
	  AND purge_after IS NOT NULL AND purge_after < NOW()
	ORDER BY purge_after
	LIMIT $1::int

-- name: filterExistingSourcesUpdateSysFile
UPDATE sys_file SET status = 'purged', deleted_at = NOW()
	WHERE id = $1 AND status = 'recycled' AND deleted_at IS NULL

-- name: filterExistingSourcesDeleteSysFileReference
DELETE FROM sys_file_reference WHERE file_id = $1

