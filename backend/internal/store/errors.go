package store

import (
	"errors"
	"strings"

	"github.com/jackc/pgx/v5/pgconn"
)

var (
	// ErrNotFound means the row does not exist or is soft deleted.
	ErrNotFound = errors.New("not found")
	// ErrPasswordConflict means the stored password hash changed since the
	// caller read it, so a compare-and-swap password update lost the race.
	ErrPasswordConflict = errors.New("password changed concurrently")
	// ErrDuplicateEntry wraps a unique-constraint violation together with the driver error.
	ErrDuplicateEntry = errors.New("duplicate entry")
	// ErrProtected means the row is seeded or otherwise owned by the system.
	ErrProtected = errors.New("protected")
	// ErrInUse means another row still references this one.
	ErrInUse = errors.New("in use")
	// ErrHasChildren means the row has children and cannot be deleted.
	ErrHasChildren = errors.New("has children")
	// ErrHasDescendant means the move would place a node below itself.
	ErrHasDescendant = errors.New("descendant")
	// ErrReadonly means the row is exposed for reading only.
	ErrReadonly = errors.New("readonly")
	// ErrNotEditable means the row exists but may not be modified.
	ErrNotEditable = errors.New("not editable")
	// ErrCannotPublish means the notice is not in a publishable state.
	ErrCannotPublish = errors.New("cannot publish")
	// ErrCannotRevoke means the notice must be revoked before it can be deleted.
	ErrCannotRevoke = errors.New("must be revoked first")
	// ErrNoticeRevokeExpired means the revoke window after publishing has elapsed.
	ErrNoticeRevokeExpired = errors.New("revoke window expired")
	// ErrDefaultOrInUse means a storage config is the default one or still referenced by files.
	ErrDefaultOrInUse = errors.New("default or in use")
	// ErrCannotDisableDefault means the current default storage cannot be disabled.
	ErrCannotDisableDefault = errors.New("cannot disable default storage")
	// ErrFileInUse means the file still has business references and cannot be recycled.
	ErrFileInUse = errors.New("file still referenced")
	// ErrUserProtected means the user is missing or is the built-in administrator.
	ErrUserProtected = errors.New("user not found or protected")
	// ErrUserHasMemberships means the global account still has tenant
	// memberships (active or disabled). Remove every tenant membership first;
	// deleting the account would orphan those memberships.
	ErrUserHasMemberships = errors.New("user still belongs to a tenant")
	// ErrRoleProtected means the role is missing or is the built-in super administrator.
	ErrRoleProtected = errors.New("role not found or protected")
	// ErrMenuHasChildren means a menu with children cannot be deleted.
	ErrMenuHasChildren = errors.New("menu has children")
	// ErrMenuCycle means a menu was set as its own parent.
	ErrMenuCycle = errors.New("menu cannot be its own parent")
	// ErrMenuDescendant means a menu was moved below one of its own descendants.
	ErrMenuDescendant = errors.New("menu cannot be moved below its descendant")
	// ErrMenuCodeTaken means a declared code collides with a row the declaring
	// owner may not take over: a permission code that a page already uses, or a
	// menu code that belongs to another plugin. The sync refuses either one
	// instead of silently skipping it.
	ErrMenuCodeTaken = errors.New("menu code already taken by another owner")
	// ErrMenuParentMissing means a declared menu points at a parent code that
	// does not exist, which is almost always a typo.
	ErrMenuParentMissing = errors.New("declared menu parent does not exist")
	// ErrMenuButtonManaged means the caller tried to delete a row the startup
	// sync owns. Its status is no longer refused: status is a display flag the
	// administrator may toggle.
	ErrMenuButtonManaged = errors.New("permission buttons are managed by the route table")
	// ErrMenuParentInvalid means a button was given a parent that cannot own
	// one (a button, or a menu that does not exist).
	ErrMenuParentInvalid = errors.New("button parent must be an existing directory or page")
	// ErrDictHasItems means a dictionary type is seeded or still has items.
	ErrDictHasItems = errors.New("dictionary type is protected or has items")
	// ErrDictCodeLocked means a system dictionary's code cannot change: item
	// entity keys (dict.<code>.<value>) and the seed tenant template both key
	// off the code, so renaming it would silently orphan every reference.
	ErrDictCodeLocked = errors.New("system dictionary code is locked")
	// ErrDictItemInUse means the item value is still referenced by business
	// rows registered through RegisterDictReference, so disabling it would
	// leave historical data without a label and deleting it would orphan them.
	ErrDictItemInUse = errors.New("dictionary item is still referenced")
	// ErrDepartmentProtected means the row is the root department, which the
	// tree is anchored on and therefore cannot be moved or deleted.
	ErrDepartmentProtected = errors.New("root department is protected")
	// ErrDepartmentCycle means a department was set as its own parent or moved
	// below one of its own descendants.
	ErrDepartmentCycle = errors.New("department hierarchy would form a cycle")
	// ErrDepartmentInUse means the department still has children or users.
	ErrDepartmentInUse = errors.New("department still has children or users")
	// ErrDepartmentParentDisabled means the target parent is disabled, and an
	// active department may not hang under an inactive one.
	ErrDepartmentParentDisabled = errors.New("parent department is disabled")
	// ErrPositionInUse means the position is still assigned to a user.
	ErrPositionInUse = errors.New("position is still assigned to a user")
	// ErrTokenReused means a refresh token that was already rotated was
	// presented again. The caller must revoke the whole rotation family: this is
	// the signature of a stolen token being replayed.
	ErrTokenReused = errors.New("refresh token was already used")
	// ErrOAuthSubjectMissing means the provider returned no subject id, so no
	// identity can be resolved.
	ErrOAuthSubjectMissing = errors.New("external user id is missing")
	// ErrOAuthBindingRequired means no local account matched the external
	// identity and the provider is not allowed to auto-register.
	ErrOAuthBindingRequired = errors.New("external account requires manual binding")
	// ErrFileStateConflict means the file exists but is not in the state the
	// operation requires (for example, purging a file that is still ready).
	ErrFileStateConflict = errors.New("file is not in the required state")
	// ErrMigrationBusy is returned when another process holds the advisory
	// lock that serialises plugin schema changes.
	ErrMigrationBusy = errors.New("migration is busy")
	// ErrQuotaExceeded means a tenant quota row is missing or the increment
	// would pass its limit.
	ErrQuotaExceeded = errors.New("tenant quota exceeded")
	// ErrInvalidSubscriptionTransition means the requested status is not a
	// legal move from the tenant's open subscription.
	ErrInvalidSubscriptionTransition = errors.New("invalid subscription transition")
	// ErrPurgeNotCancelable means the tenant is not waiting on a future purge.
	ErrPurgeNotCancelable = errors.New("purge cannot be cancelled")
	// ErrInvalidPurgeWindow means the requested purge delay is out of range.
	ErrInvalidPurgeWindow = errors.New("purge window is invalid")
	// ErrInviteInvalid means an invitation token is unknown, already used,
	// revoked or expired.
	ErrInviteInvalid = errors.New("invitation is invalid or expired")
	// ErrInviteEmailMismatch means the signed-in account does not own the
	// address the invitation was sent to.
	ErrInviteEmailMismatch = errors.New("invitation belongs to another email address")
	// ErrInviteUserMismatch means the invitation was issued to a specific
	// account and the signed-in user is someone else.
	ErrInviteUserMismatch = errors.New("invitation belongs to another account")
	// ErrInviteEmailRequired means create/register needs a non-empty invite email.
	ErrInviteEmailRequired = errors.New("invitation email is required")
	// ErrInviteEmailRegistered means the invite address already has an account;
	// the visitor should sign in instead of registering under the invite.
	ErrInviteEmailRegistered = errors.New("invitation email already registered")
	// ErrAlreadyMember means the chosen account already belongs to the tenant.
	ErrAlreadyMember = errors.New("user is already a tenant member")
	// ErrLastTenantAdmin means demoting, disabling, or unbinding the only
	// active tenant administrator. A platform super administrator in the
	// tenant does not waive the rule; recovery is via platform enter / invite.
	ErrLastTenantAdmin = errors.New("tenant must keep at least one administrator")
	// ErrMemberNotFound means the account holds no membership row in the
	// requested tenant. It is deliberately narrower than ErrNotFound: a
	// membership write can also miss on an unrelated row (the built-in
	// tenant_admin role, for one), and reporting that as "member not found"
	// sends the administrator looking for a member that is right there.
	ErrMemberNotFound = errors.New("tenant membership not found")
	// ErrTenantInactive means the tenant is disabled, so it cannot be entered.
	ErrTenantInactive = errors.New("tenant is disabled")
	// ErrPlanMenuInvalid means a plan binding names a menu that cannot belong
	// to a plan: an unknown id, a permission button, or a platform-only page.
	ErrPlanMenuInvalid = errors.New("plan menu is invalid")
	// ErrMenuOutOfPlanBound means a role was granted a menu outside the
	// tenant's plan. The grant is refused, not trimmed: trimming would hide a
	// caller that believes it saved something.
	ErrMenuOutOfPlanBound = errors.New("menu is outside the plan bound")
	// ErrNotOverridable means a config key is not allowlisted for tenant
	// overrides (sys_config.tenant_overridable), so no sys_tenant_config row
	// may be written for it.
	ErrNotOverridable = errors.New("config key is not tenant overridable")
)

// ConstraintName returns the unique-index name behind a duplicate-key error.
// An error that is not a Postgres unique violation returns "".
func ConstraintName(err error) string {
	var pgErr *pgconn.PgError
	if errors.As(err, &pgErr) {
		return pgErr.ConstraintName
	}
	return ""
}

func wrapDuplicate(err error) error {
	if err == nil {
		return nil
	}
	var pgErr *pgconn.PgError
	message := strings.ToLower(err.Error())
	if (errors.As(err, &pgErr) && pgErr.Code == "23505") ||
		strings.Contains(message, "duplicate entry") ||
		strings.Contains(message, "duplicate key") {
		return errors.Join(ErrDuplicateEntry, err)
	}
	return err
}
