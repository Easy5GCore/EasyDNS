package auth

import "strings"

// RoleOwner is the built-in role of the service account an EasyOpen5GS
// claim creates (internal/owner, architecture §7.2). It covers everything
// the owning core drives over the API (the DNS plan and its deployment,
// appliances and telecom DNS, host networking, high availability, the
// handover, status), never user administration, full backups, reboots or
// Advanced mode. Holding the role does not make an account the owner:
// only the claim's account is (the owner record names it).
const RoleOwner = "owner"

func init() {
	perms := []Permission{
		PermSystemRead, PermServicesRead, PermLogsRead, PermJobsRead, PermConfigRead,
		PermNetworkRead, PermNetworkWrite,
		PermDNSRead, PermDNSWrite, PermDNSDeploy,
		PermSourcesRead, PermSourcesWrite,
	}
	// High availability and the handover: every ha.* and handover.*
	// permission this build has.
	for _, p := range AllPermissions {
		if n := string(p.Name); strings.HasPrefix(n, "ha.") || strings.HasPrefix(n, "handover.") {
			perms = append(perms, p.Name)
		}
	}
	BuiltinRoles = append(BuiltinRoles, BuiltinRole{
		Name:        RoleOwner,
		Description: "EasyOpen5GS ownership (given by an owner claim): DNS, appliances and telecom DNS, networking, high availability, handover, status; no user administration",
		Permissions: perms,
	})
}
