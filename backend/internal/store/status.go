package store

// File lifecycle values. Keep in sync with the ck_sys_file_status CHECK added
// by migrations/092_status_semantics.sql.
const (
	FileStatusPending  = "pending"
	FileStatusReady    = "ready"
	FileStatusFailed   = "failed"
	FileStatusRecycled = "recycled"
	FileStatusPurged   = "purged"
)

// Notice lifecycle values. Keep in sync with the ck_sys_notice_status CHECK
// added by migrations/092_status_semantics.sql. A published notice whose
// publish_at is still in the future is displayed as "scheduled" by the UI; the
// stored state intentionally stays published.
const (
	NoticeStatusDraft     = "draft"
	NoticeStatusPublished = "published"
	NoticeStatusRevoked   = "revoked"
)
