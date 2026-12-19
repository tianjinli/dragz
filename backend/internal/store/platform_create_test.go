package store

import (
	"context"
	"errors"
	"testing"
)

// Tenant creation must not fall back to an anonymous invite: any signed-in
// account could then claim tenant admin from a leaked link.
func TestCreatePlatformTenantRequiresAdminEmail(t *testing.T) {
	var repo TenantRepository
	_, err := repo.CreatePlatformTenant(context.Background(), CreatePlatformTenantInput{
		Code: "acme", Name: "Acme", PlanID: 1, AdminEmail: "   ",
	})
	if !errors.Is(err, ErrInviteEmailRequired) {
		t.Fatalf("err = %v, want ErrInviteEmailRequired", err)
	}
}
