package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
)

// AdminUnbindSocialUser removes one binding as an administrator from the 用户管理
// edit drawer. The snapshot for the bind-log row is built inside the same
// transaction that deletes the binding, so the log always describes exactly
// what was removed. expectedUserID pins the owning account (0 skips the check);
// tenant scoping comes from sys_tenant_member RLS: in a tenant session a
// foreign identity row is invisible and surfaces as ErrNotFound. The platform
// console lists every global account, including ones without any membership,
// so the membership check only applies to tenant-scoped callers.
func (r *TenantRepository) AdminUnbindSocialUser(ctx context.Context, expectedUserID, identityID uint64, allTenants bool) (SocialBindLogInput, error) {
	var input SocialBindLogInput
	run := r.sessionTx
	if allTenants {
		run = r.platformTx
	}
	err := run(ctx, func(ctx context.Context, tx *Tx) error {
		var (
			ownerUserID, providerID uint64
			username                string
			passwordUsable          bool
			providerType            string
			providerName            string
			externalUserID          string
		)
		err := tx.QueryRowContext(ctx, sqlQuery("AdminUnbindSocialUserSnapshot"), identityID).Scan(
			&ownerUserID, &username, &passwordUsable, &providerID, &providerType, &providerName, &externalUserID,
		)
		if errors.Is(err, sql.ErrNoRows) {
			return ErrNotFound
		}
		if err != nil {
			return fmt.Errorf("load social user binding: %w", err)
		}
		if expectedUserID != 0 && ownerUserID != expectedUserID {
			return ErrNotFound
		}
		if !allTenants {
			var members int64
			if err := tx.QueryRowContext(ctx, sqlQuery("AdminUnbindSocialUserMemberCount"), ownerUserID).Scan(&members); err != nil {
				return fmt.Errorf("check social user membership: %w", err)
			}
			if members == 0 {
				// Tenant session: sys_tenant_member RLS hides the membership row
				// of an account outside the caller's tenant, so the binding is
				// not reachable either.
				return ErrNotFound
			}
		}
		var bindings int64
		if err := tx.QueryRowContext(ctx, sqlQuery("AdminUnbindSocialUserBindingCount"), ownerUserID).Scan(&bindings); err != nil {
			return fmt.Errorf("count social user bindings: %w", err)
		}
		if bindings <= 1 && !passwordUsable {
			// Same rule as the self-service unbind: OAuth auto-registered
			// accounts carry an unlearnable hash, so their last binding is
			// the only way back in. An account with a usable password may
			// lose its last binding.
			return ErrOAuthLastMethod
		}
		result, err := tx.ExecContext(ctx, sqlQuery("AdminUnbindSocialUserDelete"), identityID)
		if err != nil {
			return fmt.Errorf("delete social user binding: %w", err)
		}
		if affected, _ := result.RowsAffected(); affected == 0 {
			return ErrNotFound
		}
		input = SocialBindLogInput{
			Event: SocialBindLogUnbind, ProviderID: providerID,
			ProviderType: providerType, ProviderName: providerName,
			UserID: ownerUserID, Username: username, ExternalUserID: externalUserID,
			Success: true,
		}
		return nil
	})
	if err != nil {
		return SocialBindLogInput{}, err
	}
	return input, nil
}
