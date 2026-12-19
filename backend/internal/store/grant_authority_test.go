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
			// A tenant administrator holds the built-in ALL-scope role and
			// must be able to delegate that same scope to another role.
			name:      "ALL-scope admin may grant ALL",
			authority: grantAuthority{scope: DataScope{All: true}},
			grants:    RoleGrants{DataScope: DataScopeAll},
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

func TestGrantableByAuthority(t *testing.T) {
	limited := grantAuthority{codes: map[string]struct{}{"system:user:query": {}}}
	tests := []struct {
		name      string
		menuType  string
		code      string
		authority grantAuthority
		want      bool
	}{
		{name: "unrestricted grants any button", menuType: "button", code: "platform:menu:update", authority: grantAuthority{unrestricted: true}, want: true},
		{name: "held button is grantable", menuType: "button", code: "system:user:query", authority: limited, want: true},
		{name: "missing button is refused", menuType: "button", code: "system:user:create", authority: limited, want: false},
		{name: "pages carry no permission code", menuType: "page", code: "system_user", authority: limited, want: true},
		{name: "directories are always grantable", menuType: "directory", code: "organization", authority: limited, want: true},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			if got := grantableByAuthority(test.menuType, test.code, test.authority); got != test.want {
				t.Fatalf("grantableByAuthority(%q, %q) = %v, want %v", test.menuType, test.code, got, test.want)
			}
		})
	}
}

func TestAddedGrantMenuIDsOnlyCountsNewGrants(t *testing.T) {
	got := addedGrantMenuIDs([]uint64{10, 11, 12}, []uint64{10, 11})
	if _, ok := got[10]; ok {
		t.Fatal("already-held menu 10 must not count as a new grant")
	}
	if _, ok := got[11]; ok {
		t.Fatal("already-held menu 11 must not count as a new grant")
	}
	if _, ok := got[12]; !ok {
		t.Fatal("new menu 12 must be checked against the caller's codes")
	}
	if len(got) != 1 {
		t.Fatalf("added = %v, want only {12}", got)
	}
}
