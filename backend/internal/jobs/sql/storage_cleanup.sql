-- name: cleanupStorageTestFilesUpdateSysFile
UPDATE sys_file SET deleted_at = NOW(), status = 'purged'
			WHERE deleted_at IS NULL AND status IN ('ready', 'failed')
			  AND object_key LIKE '_storage-test/%' AND created_at < $1

