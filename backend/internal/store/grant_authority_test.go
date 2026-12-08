package store

import (
	"errors"
	"testing"
)

func TestGrantAuthorityCheckDataScope(t *testing.T) {
	limited := grantAuthority{scope: DataScope{DepartmentIDs: []uint64{2}}}

	tests := []struct {
		name        string
		authority   grantAuthority
		grants      RoleGrants
		wantRefused bool
	}{
		{
			name:      "super admin may grant ALL",
			authority: grantAuthority{unrestricted: true},
			grants:    RoleGrants{DataScope: DataScopeAll},
		},
		{
			name:        "limited admin may not grant ALL",
			authority:   limited,
			grants:      RoleGrants{DataScope: DataScopeAll},
			wantRefused: true,
		},
		{
			name:      "custom inside own scope",
			authority: limited,
			grants:    RoleGrants{DataScope: DataScopeCustom, DepartmentIDs: []uint64{2}},
		},
		{
			name:        "custom outside own scope",
			authority:   limited,
			grants:      RoleGrants{DataScope: DataScopeCustom, DepartmentIDs: []uint64{2, 9}},
			wantRefused: true,
		},
		{
			// SELF / DEPT resolve against the holder, not the grantor, so they
			// cannot reach past the grantor's own boundary.
			name:      "department scope is delegated",
			authority: limited,
			grants:    RoleGrants{DataScope: DataScopeDeptAndChildren},
		},
		{
			name:      "self scope is delegated",
			authority: limited,
			grants:    RoleGrants{DataScope: DataScopeSelf},
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			err := test.authority.checkDataScope(test.grants)
			if test.wantRefused && !errors.Is(err, ErrScopeEscalation) {
				t.Fatalf("err = %v, want ErrScopeEscalation", err)
			}
			if !test.wantRefused && err != nil {
				t.Fatalf("err = %v, want nil", err)
			}
		})
	}
}
