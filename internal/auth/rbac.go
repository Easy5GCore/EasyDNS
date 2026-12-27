package auth

import "slices"

// Permission is a fine-grained capability checked by API operations.
type Permission string

// Permissions. Keep in sync with the UI (web/src/lib/permissions.ts).
const (
	PermSystemRead  Permission = "system.read"
	PermSystemWrite Permission = "system.write"
	// PermSystemPower reboots the host and installs or rolls back a release. Admin only.
	PermSystemPower     Permission = "system.power"
	PermUsersManage     Permission = "users.manage"
	PermAuditRead       Permission = "audit.read"
	PermServicesRead    Permission = "services.read"
	PermServicesControl Permission = "services.control"
	PermLogsRead        Permission = "logs.read"
	PermConfigRead      Permission = "config.read"
	PermConfigWrite     Permission = "config.write"
	PermConfigAdvanced  Permission = "config.advanced"
	PermNetworkRead     Permission = "network.read"
	PermNetworkWrite    Permission = "network.write"
	PermJobsRead        Permission = "jobs.read"
	// PermDNSRead views the DNS plan, its history, the preview of a
	// deployment and named's state (never a TSIG secret or DNSSEC key).
	PermDNSRead Permission = "dns.read"
	// PermDNSWrite saves the DNS plan draft and manages TSIG keys.
	PermDNSWrite Permission = "dns.write"
	// PermDNSDeploy deploys the DNS plan and rolls it back.
	PermDNSDeploy Permission = "dns.deploy"
	// PermSourcesRead views the paired appliances (EasyOpen5GS cores) and
	// the telecom records they generate (never a link token).
	PermSourcesRead Permission = "sources.read"
	// PermSourcesWrite pairs and unpairs appliances, syncs them now,
	// rotates their link tokens and sets their deploy policy.
	PermSourcesWrite Permission = "sources.write"
	// PermHARead views the high-availability pair (role, status, settings,
	// history, pairing state); PermHAWrite pairs, switches over, sets
	// maintenance, re-seeds, forces a release, dissolves and leaves. Admin
	// only for ha.write.
	PermHARead  Permission = "ha.read"
	PermHAWrite Permission = "ha.write"
	// PermBackupFull makes, downloads, schedules and restores full backups
	// (ADR-0032): they hold every secret, including the encryption key and
	// the DNS keys (TSIG, DNSSEC). Admin only.
	PermBackupFull Permission = "backup.full"
	// PermDiagRun runs the node's diagnostic tools (ping, traceroute, dig, port checks,
	// interface and socket dumps, journal reads, a packet capture) and builds and downloads
	// the support bundle. A capture holds DNS traffic and a bundle holds the configuration,
	// so it is admin and operator only.
	PermDiagRun Permission = "diag.run"
)

// AllPermissions lists every permission with a description.
var AllPermissions = []struct {
	Name        Permission `json:"name"`
	Description string     `json:"description"`
}{
	{PermSystemRead, "View system status and settings"},
	{PermSystemWrite, "Change system settings"},
	{PermSystemPower, "Reboot the host and install or roll back a release (DNS service stops until it is back)"},
	{PermUsersManage, "Manage users, roles and API tokens"},
	{PermAuditRead, "Read the audit log"},
	{PermServicesRead, "View service status"},
	{PermServicesControl, "Start, stop, restart and reload services"},
	{PermLogsRead, "Read service logs"},
	{PermConfigRead, "View component configuration"},
	{PermConfigWrite, "Change component settings through the GUI"},
	{PermConfigAdvanced, "Edit configuration files directly (Advanced mode)"},
	{PermNetworkRead, "View host networking"},
	{PermNetworkWrite, "Change host networking and firewall"},
	{PermJobsRead, "View jobs and workflow progress"},
	{PermDNSRead, "View the DNS plan (zones, records, server settings), its history and named's state"},
	{PermDNSWrite, "Change the DNS plan draft and manage TSIG keys (their secrets are write-only)"},
	{PermDNSDeploy, "Deploy the DNS plan to named and roll it back"},
	{PermSourcesRead, "View the paired appliances (EasyOpen5GS) and the telecom records, conflicts and held changes they bring"},
	{PermSourcesWrite, "Pair and unpair appliances, sync them now, rotate their link tokens and set their deploy policy"},
	{PermHARead, "View the high-availability pair: role, status, settings, history and the pairing state"},
	{PermHAWrite, "Pair this node, switch the pair over, set maintenance mode, re-seed the standby, force a release, dissolve or leave the pair"},
	{PermDiagRun, "Run the diagnostic tools (ping, traceroute, dig, port check, packet capture, journal reads) and build and download the support bundle (a capture holds DNS traffic)"},
	{PermBackupFull, "Create, download, schedule and restore full backups (they hold every secret: the encryption key, TSIG and DNSSEC keys)"},
}

// BuiltinRole describes a role created at first start.
type BuiltinRole struct {
	Name        string
	Description string
	Permissions []Permission
}

// BuiltinRoles are seeded on first start; they can't be deleted.
var BuiltinRoles = []BuiltinRole{
	{
		Name:        "admin",
		Description: "Full control, including users and Advanced mode",
		Permissions: allPerms(),
	},
	{
		Name:        "operator",
		Description: "Day-to-day operation: services, settings, DNS, network",
		Permissions: []Permission{
			PermSystemRead, PermAuditRead, PermServicesRead, PermServicesControl, PermLogsRead,
			PermConfigRead, PermConfigWrite,
			PermNetworkRead, PermNetworkWrite, PermJobsRead,
			PermDNSRead, PermDNSWrite, PermDNSDeploy,
			PermSourcesRead, PermSourcesWrite, PermHARead, PermDiagRun,
		},
	},
	{
		Name:        "viewer",
		Description: "Read-only access",
		Permissions: []Permission{
			PermSystemRead, PermServicesRead, PermLogsRead, PermConfigRead,
			PermNetworkRead, PermJobsRead, PermDNSRead, PermSourcesRead, PermHARead,
		},
	},
}

// Built-in roles for service accounts (automation); people can hold them
// too.
func init() {
	var reads []Permission
	for _, p := range AllPermissions {
		if len(p.Name) > 5 && string(p.Name[len(p.Name)-5:]) == ".read" {
			reads = append(reads, p.Name)
		}
	}
	BuiltinRoles = append(BuiltinRoles,
		BuiltinRole{Name: "automation-readonly", Description: "Machines: read everything, change nothing", Permissions: reads},
	)
}

func allPerms() []Permission {
	out := make([]Permission, 0, len(AllPermissions))
	for _, p := range AllPermissions {
		out = append(out, p.Name)
	}
	return out
}

// ValidPermission reports whether p is a known permission.
func ValidPermission(p Permission) bool {
	return slices.Contains(allPerms(), p)
}
