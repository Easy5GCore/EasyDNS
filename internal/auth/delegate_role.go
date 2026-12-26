package auth

// RoleCoreDelegate is the built-in role of the service account of the
// EasyOpen5GS core once EasyManager owns this EasyDNS (internal/owner,
// the owner transfer). The core keeps its token and keeps generating the
// DNS plan: it may read everything the owner role reads, write and deploy
// the DNS plan (the zones and records the core generates) and write the
// appliances and telecom DNS the plan is built from.
//
// The role holds the same permissions as RoleOwner; what keeps the
// delegate out of the network settings, high availability and the handover
// is the owned-area check (409 managed_by_easymanager with the manager's
// URL), exactly as for a person. User administration, backups, upgrades
// and reboots were never in the owner role either, so they answer 403.
const RoleCoreDelegate = "core-delegate"
