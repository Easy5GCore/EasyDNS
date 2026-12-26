package auth

import (
	"slices"
	"strings"
)

// RoleOwner is the built-in role of the service account an EasyOpen5GS
// claim creates (internal/owner, architecture §7.2). It covers everything
// the owning core drives over the API (the DNS plan and its deployment,
// appliances and telecom DNS, host networking, high availability, the
// handover, status), never user administration, full backups, reboots or
// Advanced mode. Holding the role does not make an account the owner:
// only the claim's account is (the owner record names it).
const RoleOwner = "owner"

// RoleManager is the built-in role of the service account an EasyManager claim creates (an EasyManager claim, or an
// owner transfer then its claim). EasyManager is the single console: everything a local administrator can do on this
// node, it can do through the API, so the role holds every permission admin holds (full backups and their restore,
// reboots and the system power actions, Advanced mode, jobs, users). It is the same as the core's and EasyIMS's
// manager roles. Holding the role does not make an account the owner: only the claim's account is.
const RoleManager = "easymanager-owner"

func init() {
	BuiltinRoles = append(BuiltinRoles, BuiltinRole{
		Name:        RoleManager,
		Description: "EasyManager ownership (given by an EasyManager claim): every permission, like admin; the single console drives the whole node",
		Permissions: allPerms(),
	})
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
		Description: "Ownership (given by an owner claim of EasyOpen5GS or EasyManager): DNS, appliances and telecom DNS, networking, high availability, handover, status; no user administration",
		Permissions: perms,
	}, BuiltinRole{
		Name:        RoleCoreDelegate,
		Description: "The EasyOpen5GS core after EasyManager took ownership (given by an owner transfer): DNS plan and deployment, appliances and telecom DNS, status; network, high availability and the handover are EasyManager's",
		Permissions: slices.Clone(perms),
	})
}
