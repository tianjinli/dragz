package errors

import (
	"database/sql"
	"errors"
	"net/http"

	"dragz-admin/backend/internal/store"
)

// HTTPError is the transport-level shape of a failure: status, business code, i18n message key and optional template data.
type HTTPError struct {
	Status  int
	Code    int
	Message string
	Data    map[string]any
}

func subjectData(subjectKey string) map[string]any {
	return map[string]any{"SubjectKey": subjectKey}
}

// MapRBAC maps a role or menu error. subjectKey names the object in the message so the UI can say what was not found or was protected.
func MapRBAC(err error, subjectKey string) HTTPError {
	data := subjectData(subjectKey)
	if err == nil {
		return HTTPError{Status: http.StatusInternalServerError, Code: CodeInternal, Message: "errors.rbac.failed", Data: data}
	}
	if errors.Is(err, store.ErrDuplicateEntry) {
		return HTTPError{Status: http.StatusConflict, Code: CodeDuplicate, Message: "errors.rbac.duplicate", Data: data}
	}
	if errors.Is(err, store.ErrMenuParentInvalid) {
		return HTTPError{Status: http.StatusBadRequest, Code: CodeValidation, Message: "errors.menu_parent_invalid"}
	}
	if errors.Is(err, store.ErrMenuButtonManaged) {
		return HTTPError{Status: http.StatusConflict, Code: CodeProtected, Message: "errors.menu_button_managed"}
	}
	// A grant outside the tenant's plan is refused, not trimmed: the caller
	// asked to save something the plan does not include.
	if errors.Is(err, store.ErrMenuOutOfPlanBound) {
		return HTTPError{Status: http.StatusConflict, Code: CodeConflict, Message: "errors.rbac.menu_out_of_bound"}
	}
	// Delegation stops at the caller's own authority. This is a forbidden
	// action, not a conflict: the request is well-formed but out of bounds.
	if errors.Is(err, store.ErrScopeEscalation) {
		return HTTPError{Status: http.StatusForbidden, Code: CodeForbidden, Message: "errors.rbac.scope_escalation"}
	}
	// Custom data-scope departments follow the same "added must be enabled"
	// rule as member invites: the picker greys them out, so the API must too.
	if errors.Is(err, store.ErrDepartmentDisabled) {
		return HTTPError{Status: http.StatusBadRequest, Code: CodeValidation, Message: "errors.org.department_disabled"}
	}
	if errors.Is(err, store.ErrRelationOutOfTenant) {
		return HTTPError{Status: http.StatusBadRequest, Code: CodeValidation, Message: "errors.user.relation_out_of_tenant"}
	}
	if errors.Is(err, store.ErrProtected) || errors.Is(err, store.ErrInUse) ||
		errors.Is(err, store.ErrHasChildren) || errors.Is(err, store.ErrHasDescendant) ||
		errors.Is(err, store.ErrMenuHasChildren) || errors.Is(err, store.ErrMenuCycle) ||
		errors.Is(err, store.ErrMenuDescendant) || errors.Is(err, store.ErrRoleProtected) {
		return HTTPError{Status: http.StatusConflict, Code: CodeProtected, Message: "errors.rbac.protected", Data: data}
	}
	if errors.Is(err, sql.ErrNoRows) || errors.Is(err, store.ErrNotFound) {
		return HTTPError{Status: http.StatusNotFound, Code: CodeNotFound, Message: "errors.rbac.not_found", Data: data}
	}
	return HTTPError{Status: http.StatusInternalServerError, Code: CodeInternal, Message: "errors.rbac.failed", Data: data}
}

// MapUserSave maps an account error. A missing user is reported as protected rather than not found, because the built-in administrator and a deleted user are indistinguishable to the caller.
func MapUserSave(err error) HTTPError {
	if errors.Is(err, store.ErrDuplicateEntry) {
		return HTTPError{Status: http.StatusConflict, Code: CodeDuplicate, Message: "errors.user.duplicate"}
	}
	if errors.Is(err, store.ErrLastTenantAdmin) {
		return HTTPError{Status: http.StatusConflict, Code: CodeConflict, Message: "errors.member_last_admin"}
	}
	if errors.Is(err, store.ErrUserProtected) || errors.Is(err, store.ErrNotFound) {
		return HTTPError{Status: http.StatusConflict, Code: CodeConflict, Message: "errors.user.protected"}
	}
	// A role/position id from another tenant is a bad request, not a server
	// fault: the form picked something the tenant cannot own.
	if errors.Is(err, store.ErrRelationOutOfTenant) {
		return HTTPError{Status: http.StatusBadRequest, Code: CodeValidation, Message: "errors.user.relation_out_of_tenant"}
	}
	// Disabled-reference guards (shared status convention): only ADDED
	// references reach these sentinels — kept disabled ones pass the diff.
	if errors.Is(err, store.ErrRoleDisabled) {
		return HTTPError{Status: http.StatusBadRequest, Code: CodeValidation, Message: "errors.rbac.role_disabled"}
	}
	if errors.Is(err, store.ErrPositionDisabled) {
		return HTTPError{Status: http.StatusBadRequest, Code: CodeValidation, Message: "errors.rbac.position_disabled"}
	}
	if errors.Is(err, store.ErrDepartmentDisabled) {
		return HTTPError{Status: http.StatusBadRequest, Code: CodeValidation, Message: "errors.org.department_disabled"}
	}
	// Seats are enforced on create; a plan limit is a conflict, not a server
	// fault, and the client needs to say which limit was hit.
	if errors.Is(err, store.ErrQuotaExceeded) {
		return HTTPError{Status: http.StatusConflict, Code: CodeConflict, Message: "errors.quota_exceeded"}
	}
	return HTTPError{Status: http.StatusInternalServerError, Code: CodeInternal, Message: "errors.user.save_failed"}
}

// MapDictionary maps a dictionary error.
func MapDictionary(err error) HTTPError {
	if errors.Is(err, store.ErrDuplicateEntry) {
		return HTTPError{Status: http.StatusConflict, Code: CodeDuplicate, Message: "errors.dict.duplicate"}
	}
	if errors.Is(err, store.ErrDictCodeLocked) {
		return HTTPError{Status: http.StatusConflict, Code: CodeProtected, Message: "errors.dict.code_locked"}
	}
	if errors.Is(err, store.ErrDictItemInUse) {
		return HTTPError{Status: http.StatusConflict, Code: CodeProtected, Message: "errors.dict.item_in_use"}
	}
	if errors.Is(err, store.ErrDictHasItems) || errors.Is(err, store.ErrProtected) {
		return HTTPError{Status: http.StatusConflict, Code: CodeProtected, Message: "errors.dict.protected"}
	}
	if errors.Is(err, store.ErrNotFound) || errors.Is(err, sql.ErrNoRows) {
		return HTTPError{Status: http.StatusNotFound, Code: CodeNotFound, Message: "errors.dict.not_found"}
	}
	return HTTPError{Status: http.StatusInternalServerError, Code: CodeInternal, Message: "errors.dict.failed"}
}

// MapSettings maps a configuration, provider or storage error.
func MapSettings(err error) HTTPError {
	if errors.Is(err, store.ErrReadonly) || errors.Is(err, store.ErrNotOverridable) {
		return HTTPError{Status: http.StatusConflict, Code: CodeProtected, Message: "errors.settings.readonly"}
	}
	if errors.Is(err, store.ErrNotFound) || errors.Is(err, sql.ErrNoRows) {
		return HTTPError{Status: http.StatusNotFound, Code: CodeNotFound, Message: "errors.settings.not_found"}
	}
	if errors.Is(err, store.ErrInUse) || errors.Is(err, store.ErrDefaultOrInUse) {
		return HTTPError{Status: http.StatusConflict, Code: CodeProtected, Message: "errors.settings.protected"}
	}
	if errors.Is(err, store.ErrCannotDisableDefault) {
		return HTTPError{Status: http.StatusConflict, Code: CodeConflict, Message: "errors.storage_cannot_disable_default"}
	}
	if errors.Is(err, store.ErrDefaultStorageDisabled) {
		return HTTPError{Status: http.StatusConflict, Code: CodeConflict, Message: "errors.storage_default_requires_enabled"}
	}
	if errors.Is(err, store.ErrStorageDefaultUnset) {
		return HTTPError{Status: http.StatusConflict, Code: CodeConflict, Message: "errors.storage_cannot_unset_default"}
	}
	if errors.Is(err, store.ErrStorageLocationImmutable) {
		return HTTPError{Status: http.StatusConflict, Code: CodeConflict, Message: "errors.storage_location_immutable"}
	}
	if errors.Is(err, store.ErrDefaultMailConfig) {
		return HTTPError{Status: http.StatusConflict, Code: CodeConflict, Message: "errors.mail_config_default_protected"}
	}
	if errors.Is(err, store.ErrDefaultMailDisabled) {
		return HTTPError{Status: http.StatusConflict, Code: CodeConflict, Message: "errors.mail_config_default_requires_enabled"}
	}
	if errors.Is(err, store.ErrDefaultSmsConfig) {
		return HTTPError{Status: http.StatusConflict, Code: CodeConflict, Message: "errors.sms_config_default_protected"}
	}
	if errors.Is(err, store.ErrDefaultSmsDisabled) {
		return HTTPError{Status: http.StatusConflict, Code: CodeConflict, Message: "errors.sms_config_default_requires_enabled"}
	}
	return HTTPError{Status: http.StatusInternalServerError, Code: CodeInternal, Message: "errors.settings.failed"}
}

// MapNotice maps an announcement error.
func MapNotice(err error) HTTPError {
	if errors.Is(err, store.ErrNotFound) || errors.Is(err, sql.ErrNoRows) {
		return HTTPError{Status: http.StatusNotFound, Code: CodeNotFound, Message: "errors.notice.not_found"}
	}
	if errors.Is(err, store.ErrNoticeRevokeExpired) {
		return HTTPError{Status: http.StatusConflict, Code: CodeConflict, Message: "errors.notice.revoke_window_expired"}
	}
	if errors.Is(err, store.ErrNotEditable) ||
		errors.Is(err, store.ErrCannotPublish) || errors.Is(err, store.ErrCannotRevoke) {
		return HTTPError{Status: http.StatusConflict, Code: CodeConflict, Message: "errors.notice.conflict"}
	}
	return HTTPError{Status: http.StatusInternalServerError, Code: CodeInternal, Message: "errors.notice.failed"}
}

// MapStore is a generic sentinel mapper for domains without a specialized mapper.
func MapStore(err error, notFoundKey, failedKey string) HTTPError {
	if errors.Is(err, store.ErrNotFound) || errors.Is(err, sql.ErrNoRows) {
		return HTTPError{Status: http.StatusNotFound, Code: CodeNotFound, Message: notFoundKey}
	}
	if errors.Is(err, store.ErrDuplicateEntry) {
		return HTTPError{Status: http.StatusConflict, Code: CodeDuplicate, Message: "errors.rbac.duplicate"}
	}
	return HTTPError{Status: http.StatusInternalServerError, Code: CodeInternal, Message: failedKey}
}
