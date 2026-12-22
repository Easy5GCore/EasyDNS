package dnsplan

// SchemaVersion is the version of the plan document this package reads and
// writes. A stored plan carries it in "schema"; a later version of the
// model migrates older documents before validating them.
const SchemaVersion = 1

// Plan is the whole desired DNS state of one EasyDNS server.
type Plan struct {
	// Schema is the document version (SchemaVersion).
	Schema int    `json:"schema"`
	Server Server `json:"server"`
	// Views split the server by client or destination address. Rendered
	// only when the plan has any; then every zone sits in at least one.
	Views []View `json:"views,omitempty"`
	Zones []Zone `json:"zones"`
	// DNSSECPolicies are the key and signing policies zones refer to.
	DNSSECPolicies []DNSSECPolicy `json:"dnssec_policies,omitempty"`
}

// Server holds the server-wide settings (named.conf.options, keys.conf).
type Server struct {
	// Listeners are the addresses BIND answers on; listen-on and
	// listen-on-v6 list exactly these (none of a family = "none"). On a
	// node of an HA pair each node renders the ones its node role gives
	// it (Listener.Node), plus its own HA link address.
	Listeners []Listener `json:"listeners"`
	// NameServers are the name servers of an HA pair, one or more per
	// node. In a pair every primary zone's apex NS set lists them besides
	// its own NS records, each name inside a zone of the plan gets an
	// address record at its node's loopback, and every SOA names the
	// first node a name server as the zone's primary (MNAME). Pair only.
	NameServers []NameServer `json:"name_servers,omitempty"`
	Recursion   Recursion    `json:"recursion"`
	// AllowQuery, AllowTransfer: address match lists (see Validate for the
	// element forms). Empty = BIND's default.
	AllowQuery    []string `json:"allow_query,omitempty"`
	AllowTransfer []string `json:"allow_transfer,omitempty"`
	// Notify is BIND's notify: yes, no, explicit or primary-only ("" =
	// BIND's default, yes).
	Notify     string   `json:"notify,omitempty"`
	AlsoNotify []Remote `json:"also_notify,omitempty"`
	// ACLs are named address match lists, usable wherever a list is.
	ACLs []ACL `json:"acls,omitempty"`
	// Keys are the TSIG keys (keys.conf). The plan holds each key's name,
	// algorithm and a reference into the secret store, never the secret.
	Keys       []TSIGKey  `json:"keys,omitempty"`
	Logging    Logging    `json:"logging"`
	Statistics Statistics `json:"statistics"`
	// Extra are every other option of BIND's options block, typed by the
	// settings catalog (scope "options"), in plan order.
	Extra []Option `json:"extra,omitempty"`
	// Statements are other top-level statements (server, tls,
	// trust-anchors, http, remote-servers, controls, ...; scope "top"),
	// rendered after the options block.
	Statements []Option `json:"statements,omitempty"`
}

// Listener roles.
const (
	RoleAuth      = "auth"      // authoritative answers only (no recursion on it)
	RoleRecursive = "recursive" // the resolver address
	RoleBoth      = "both"
)

// Listener is one address BIND answers on.
type Listener struct {
	// Address is an IPv4 or IPv6 address; empty for a node-loopback
	// listener (Node "loopback"), which each node fills in with its own.
	Address string `json:"address"`
	// Port is the UDP/TCP port; 0 = 53.
	Port int `json:"port,omitempty"`
	// Role says what the address is for. With recursion on and any
	// auth-only listener, recursion and cache answers are refused on it
	// (allow-recursion-on / allow-query-cache-on list the others).
	Role string `json:"role"`
	// Service names the service /32 (network dummy) the address lives on,
	// e.g. "dns-auth", for the network layer; "" for a host address.
	Service string `json:"service,omitempty"`
	// Node is where the listener lives in an HA pair: "" both nodes (a
	// node puts its own loopback or HA link address where the plan holds
	// the peer's), "a" or "b" one node only, "floating" a service address
	// that moves with the active node (rendered on both nodes: BIND picks
	// it up when it arrives), "loopback" the node's own loopback (no
	// address). A standalone server takes "" and "floating" only.
	Node string `json:"node,omitempty"`
}

// NameServer is one name server of an HA pair.
type NameServer struct {
	// Name is fully qualified, with the trailing dot ("ns1.example.net.").
	Name string `json:"name"`
	// Node is the node it runs on: a or b. Its address is the node's
	// loopback.
	Node string `json:"node"`
}

// Recursion is the resolver half of the server.
type Recursion struct {
	Enabled bool `json:"enabled"`
	// AllowRecursion is the address match list allowed to recurse (and to
	// read the cache). Empty with recursion on = BIND's default
	// (localhost and localnets).
	AllowRecursion []string `json:"allow_recursion,omitempty"`
	// Forwarders, when given, receive the recursive queries first; Forward
	// is first (fall back to iteration) or only.
	Forwarders []Remote `json:"forwarders,omitempty"`
	Forward    string   `json:"forward,omitempty"`
	// DNSSECValidation is auto, yes or no.
	DNSSECValidation string `json:"dnssec_validation"`
}

// Remote is a remote server: a primary, a forwarder or a notify target.
type Remote struct {
	Address string `json:"address"`
	// Port; 0 = the default (53).
	Port int `json:"port,omitempty"`
	// Key names a TSIG key (Server.Keys) that signs the exchange; not for
	// forwarders.
	Key string `json:"key,omitempty"`
}

// ACL is a named address match list.
type ACL struct {
	Name     string   `json:"name"`
	Elements []string `json:"elements"`
}

// TSIGKey is a TSIG key reference.
type TSIGKey struct {
	Name string `json:"name"`
	// Algorithm is hmac-sha256 (and the other hmac-* BIND takes).
	Algorithm string `json:"algorithm"`
	// SecretRef names the secret in the secret store; the renderer
	// resolves it through a SecretResolver for keys.conf only.
	SecretRef string `json:"secret_ref"`
}

// Logging is BIND's logging statement. Empty = BIND's default logging.
type Logging struct {
	Channels   []LogChannel  `json:"channels,omitempty"`
	Categories []LogCategory `json:"categories,omitempty"`
}

// LogChannel is one logging channel.
type LogChannel struct {
	Name string `json:"name"`
	// Destination is file, syslog, stderr or null.
	Destination string `json:"destination"`
	// File destination: the path, and optionally the number of versions
	// kept and the size that rolls the file (e.g. "20m").
	File     string `json:"file,omitempty"`
	Versions int    `json:"versions,omitempty"`
	Size     string `json:"size,omitempty"`
	// Facility is the syslog facility (syslog destination; "" = daemon).
	Facility string `json:"facility,omitempty"`
	// Severity is critical, error, warning, notice, info, dynamic or
	// "debug N" ("" = info).
	Severity      string `json:"severity,omitempty"`
	PrintTime     bool   `json:"print_time,omitempty"`
	PrintCategory bool   `json:"print_category,omitempty"`
	PrintSeverity bool   `json:"print_severity,omitempty"`
}

// LogCategory routes a category to channels.
type LogCategory struct {
	Name     string   `json:"name"`
	Channels []string `json:"channels"`
}

// Statistics is BIND's statistics channel (the bind exporter reads it).
type Statistics struct {
	Enabled bool   `json:"enabled"`
	Address string `json:"address,omitempty"`
	Port    int    `json:"port,omitempty"`
	// Allow is the address match list allowed to read it.
	Allow []string `json:"allow,omitempty"`
}

// Option is one BIND option outside the structured fields: its name and
// its value written in BIND's syntax (e.g. "256m", "yes", "{ 192.0.2.1; }",
// "\"text\""). The catalog types it; the value can't leave its statement
// (quotes and braces must balance, ";" only inside braces, no comments).
type Option struct {
	Name  string `json:"name"`
	Value string `json:"value"`
}

// View is a BIND view.
type View struct {
	// Name: a-z, 0-9 and hyphens; also part of zone file names.
	Name              string   `json:"name"`
	MatchClients      []string `json:"match_clients,omitempty"`
	MatchDestinations []string `json:"match_destinations,omitempty"`
	// Recursion is yes, no or "" (the server's setting).
	Recursion string `json:"recursion,omitempty"`
	// Extra are other view options (scope "view").
	Extra []Option `json:"extra,omitempty"`
}

// Zone types.
const (
	ZonePrimary    = "primary"
	ZoneSecondary  = "secondary"
	ZoneForward    = "forward"
	ZoneStub       = "stub"
	ZoneStaticStub = "static-stub"
	ZoneMirror     = "mirror"
	ZoneRedirect   = "redirect"
)

// Zone is one zone, served in one or more views (or by the server when the
// plan has no views).
type Zone struct {
	// Name without the trailing dot, lower case ("." is the root).
	Name string `json:"name"`
	Type string `json:"type"`
	// Views serving the zone: none without views, at least one with. A
	// zone served by several views is loaded once and shared (in-view)
	// unless it has host-local records; then each view gets its own copy.
	Views []string `json:"views,omitempty"`
	// DefaultTTL is $TTL and the TTL of sets without one; 0 = 3600.
	DefaultTTL uint32 `json:"default_ttl,omitempty"`
	// SOA: primary zones (and redirect zones with records).
	SOA *SOA `json:"soa,omitempty"`
	// Primaries: secondary, stub, mirror (optional) and redirect zones
	// loaded from a primary.
	Primaries []Remote `json:"primaries,omitempty"`
	// Forwarders and Forward: forward zones (an empty list turns
	// forwarding off below the zone).
	Forwarders []Remote `json:"forwarders,omitempty"`
	Forward    string   `json:"forward,omitempty"`
	// ServerAddresses, ServerNames: static-stub zones.
	ServerAddresses []string `json:"server_addresses,omitempty"`
	ServerNames     []string `json:"server_names,omitempty"`
	// Address match lists; empty = the server's.
	AllowQuery    []string `json:"allow_query,omitempty"`
	AllowTransfer []string `json:"allow_transfer,omitempty"`
	AllowUpdate   []string `json:"allow_update,omitempty"`
	// Notify and AlsoNotify as in Server.
	Notify     string      `json:"notify,omitempty"`
	AlsoNotify []Remote    `json:"also_notify,omitempty"`
	DNSSEC     *ZoneDNSSEC `json:"dnssec,omitempty"`
	// Extra are other zone options (scope "zone").
	Extra []Option `json:"extra,omitempty"`
	// Records: primary and redirect zones.
	Records []RRSet `json:"records,omitempty"`
	// Origin: a zone an appliance's sync created (generated) is removed
	// when no appliance serves it any more and nothing else is left in
	// it; nil = the administrator's.
	Origin *Origin `json:"origin,omitempty" required:"false" doc:"Who created the zone; absent = the administrator"`

	// hold is how this node of a pair holds the zone (set by localize).
	hold hold
}

// SOA holds the zone's SOA fields; the serial is the renderer's
// (YYYYMMDDnn, bumped only when the zone's content changes).
type SOA struct {
	// MName, RName: fully qualified, with the trailing dot
	// ("ns1.example.net.", "hostmaster.example.net.").
	MName   string `json:"mname"`
	RName   string `json:"rname"`
	Refresh uint32 `json:"refresh"`
	Retry   uint32 `json:"retry"`
	Expire  uint32 `json:"expire"`
	// Minimum is the negative-caching TTL (RFC 2308).
	Minimum uint32 `json:"minimum"`
}

// ZoneDNSSEC signs a zone.
type ZoneDNSSEC struct {
	// Policy names a DNSSECPolicy or BIND's built-in default, insecure or
	// none.
	Policy string `json:"policy"`
	// InlineSigning is yes, no or "" (BIND's choice: inline signing for a
	// zone without dynamic updates).
	InlineSigning string `json:"inline_signing,omitempty"`
}

// Record origins.
const (
	OriginGenerated = "generated"
	OriginImported  = "imported"
	OriginAdmin     = "admin"
)

// Origin says where a record set comes from.
type Origin struct {
	// Kind is generated, imported or admin ("" = admin).
	Kind string `json:"kind,omitempty"`
	// Source is the appliance a generated or imported set comes from.
	Source string `json:"source,omitempty"`
	// Rule is the telecom rule that generated the set.
	Rule string `json:"rule,omitempty"`
	// Reason says why the set exists, in words.
	Reason string `json:"reason,omitempty"`
}

// Record scopes.
const (
	ScopeGlobal    = "global"
	ScopeHostLocal = "host-local"
)

// RRSet is one resource record set of a zone.
type RRSet struct {
	// Owner is relative to the zone ("@" = the apex, "www", "_sip._udp").
	Owner string `json:"owner"`
	Type  string `json:"type"`
	// TTL; nil = the zone's default TTL.
	TTL *uint32 `json:"ttl,omitempty"`
	// Data are the records' rdata in canonical presentation form (as
	// named-compilezone -s full prints it): names fully qualified.
	Data   []string `json:"data"`
	Origin Origin   `json:"origin" required:"false" doc:"Where the set comes from; left out = admin"`
	// Scope is global (every view of the zone) or host-local (only the
	// views listed in Views). "" = global.
	Scope string `json:"scope,omitempty"`
	// Views serving a host-local set.
	Views []string `json:"views,omitempty"`
	// Pinned sets are an administrator's override that sync never changes.
	Pinned bool `json:"pinned,omitempty"`
}

// DNSSECPolicy is a dnssec-policy (KASP) block. Durations are BIND
// durations: ISO 8601 ("P90D", "PT1H") or a number with a unit ("14d");
// "" leaves BIND's default.
type DNSSECPolicy struct {
	Name string      `json:"name"`
	Keys []PolicyKey `json:"keys"`
	// NSEC3, when set, denies existence with NSEC3 (nil = NSEC).
	NSEC3                    *NSEC3 `json:"nsec3,omitempty"`
	SignaturesValidity       string `json:"signatures_validity,omitempty"`
	SignaturesValidityDNSKEY string `json:"signatures_validity_dnskey,omitempty"`
	SignaturesRefresh        string `json:"signatures_refresh,omitempty"`
	SignaturesJitter         string `json:"signatures_jitter,omitempty"`
	DNSKEYTTL                string `json:"dnskey_ttl,omitempty"`
	MaxZoneTTL               string `json:"max_zone_ttl,omitempty"`
	PublishSafety            string `json:"publish_safety,omitempty"`
	RetireSafety             string `json:"retire_safety,omitempty"`
	PurgeKeys                string `json:"purge_keys,omitempty"`
	ZonePropagationDelay     string `json:"zone_propagation_delay,omitempty"`
	ParentDSTTL              string `json:"parent_ds_ttl,omitempty"`
	ParentPropagationDelay   string `json:"parent_propagation_delay,omitempty"`
	// CDNSKEY (yes/no) and CDSDigestTypes (e.g. ["sha-256"]) control
	// what the zone publishes for its parent.
	CDNSKEY        string   `json:"cdnskey,omitempty"`
	CDSDigestTypes []string `json:"cds_digest_types,omitempty"`
	// InlineSigning is yes, no or "" (BIND's default).
	InlineSigning string `json:"inline_signing,omitempty"`
	// OfflineKSK is yes, no or "".
	OfflineKSK string `json:"offline_ksk,omitempty"`
}

// PolicyKey is one key of a policy.
type PolicyKey struct {
	// Role is ksk, zsk or csk.
	Role string `json:"role"`
	// Algorithm is a BIND algorithm name (ecdsap256sha256, ed25519, ...).
	Algorithm string `json:"algorithm"`
	// Bits is the key size (RSA only); 0 = BIND's default.
	Bits int `json:"bits,omitempty"`
	// Lifetime is a duration or "unlimited" ("" = unlimited).
	Lifetime string `json:"lifetime,omitempty"`
}

// NSEC3 parameters. BIND 9.20 accepts zero iterations only.
type NSEC3 struct {
	Iterations int  `json:"iterations"`
	OptOut     bool `json:"optout,omitempty"`
	SaltLength int  `json:"salt_length,omitempty"`
}

// Problem is one finding of Validate, like the siblings' plan problems.
type Problem struct {
	// Field is the JSON path of the offending value, e.g.
	// "zones[2].records[0].data[1]".
	Field    string `json:"field"`
	Message  string `json:"message"`
	Severity string `json:"severity"` // "error" | "warning"
}

// Problem severities.
const (
	SeverityError   = "error"
	SeverityWarning = "warning"
)

// HasErrors reports whether any problem is an error.
func HasErrors(ps []Problem) bool {
	for _, p := range ps {
		if p.Severity == SeverityError {
			return true
		}
	}
	return false
}

// Catalog types the BIND options the plan carries as Extra values. scope
// is "options", "view", "zone" or "top" (top-level statements); ok is
// false when BIND has no such option there.
type Catalog interface {
	Option(scope, name string) (spec OptionSpec, ok bool)
}

// OptionSpec is what the catalog knows of an option.
type OptionSpec struct {
	// Type is int, string, bool, enum, list, flag or section (the
	// catalog's types).
	Type string
	// Values are an enum's values.
	Values []string
	// Range is "min-max" for an int.
	Range string
	// Multi options may be given more than once.
	Multi bool
	// Secret options hold secret material: never in the plan.
	Secret bool
}

// SecretResolver hands the renderer the secrets the plan refers to.
type SecretResolver interface {
	// TSIGSecret returns the base64 secret stored under ref.
	TSIGSecret(ref string) (string, error)
}

// U32 returns a pointer to n (for RRSet.TTL).
func U32(n uint32) *uint32 { return &n }
