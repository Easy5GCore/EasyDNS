package auth

import (
	"slices"
	"strings"
	"testing"
)

// The owner role holds every high-availability and handover permission
// this build has, so the owning core can drive the EasyDNS pair, and never
// user administration.
func TestOwnerRoleHolds(t *testing.T) {
	var owner *BuiltinRole
	for i := range BuiltinRoles {
		if BuiltinRoles[i].Name == RoleOwner {
			owner = &BuiltinRoles[i]
		}
	}
	if owner == nil {
		t.Fatal("no owner role")
	}
	for _, p := range []Permission{PermHARead, PermHAWrite} {
		if !slices.Contains(owner.Permissions, p) {
			t.Errorf("owner role lacks %s", p)
		}
	}
	for _, p := range AllPermissions {
		n := string(p.Name)
		if (strings.HasPrefix(n, "ha.") || strings.HasPrefix(n, "handover.")) && !slices.Contains(owner.Permissions, p.Name) {
			t.Errorf("owner role lacks %s", n)
		}
		if strings.HasPrefix(n, "users.") && slices.Contains(owner.Permissions, p.Name) {
			t.Errorf("owner role holds %s", n)
		}
	}
}

// The core-delegate role holds what the owner role holds (the owned-area
// check narrows it) and never user administration.
func TestCoreDelegateRole(t *testing.T) {
	var owner, del *BuiltinRole
	for i := range BuiltinRoles {
		switch BuiltinRoles[i].Name {
		case RoleOwner:
			owner = &BuiltinRoles[i]
		case RoleCoreDelegate:
			del = &BuiltinRoles[i]
		}
	}
	if owner == nil || del == nil {
		t.Fatal("owner or core-delegate role missing")
	}
	if !slices.Equal(owner.Permissions, del.Permissions) {
		t.Errorf("core-delegate %v differs from owner %v", del.Permissions, owner.Permissions)
	}
	for _, p := range del.Permissions {
		if strings.HasPrefix(string(p), "users.") || strings.HasPrefix(string(p), "backup.") {
			t.Errorf("core-delegate holds %s", p)
		}
	}
}
