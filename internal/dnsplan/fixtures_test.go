package dnsplan

import (
	"errors"
	"net/netip"
	"time"
)

// Fixtures use public-safe values only: RFC 5737 / RFC 3849 addresses,
// PLMN 001/01, example.net and example.org.

var fixedNow = time.Date(2026, 12, 21, 12, 0, 0, 0, time.UTC)

// fakeSecrets resolves secret references from a map.
type fakeSecrets map[string]string

func (f fakeSecrets) TSIGSecret(ref string) (string, error) {
	s, ok := f[ref]
	if !ok {
		return "", errors.New("no such secret")
	}
	return s, nil
}

// testSecrets are dummy base64 values made for the tests.
var testSecrets = fakeSecrets{
	"tsig/xfr-example": "dGVzdC1vbmx5LXRzaWctc2VjcmV0LW5vdC1yZWFs",
	"tsig/ddns-update": "dGVzdC1vbmx5LWRkbnMtc2VjcmV0LW5vdC1yZWFsLWVpdGhlcg==",
	HAKeySecretRef:     "dGVzdC1vbmx5LWhhLXBhaXItc2VjcmV0LW5vdC1yZWFs",
}

// stubCatalog knows the options the fixtures and tests use, typed as the
// BIND catalog types them.
type stubCatalog map[string]OptionSpec

func (s stubCatalog) Option(scope, name string) (OptionSpec, bool) {
	if scope == "view" {
		scope = "options"
	}
	o, ok := s[scope+":"+name]
	return o, ok
}

var testCatalog = stubCatalog{
	"options:max-cache-size":     {Type: "string"},
	"options:version":            {Type: "string"},
	"options:prefetch":           {Type: "string"},
	"options:rate-limit":         {Type: "string"},
	"options:querylog":           {Type: "enum", Values: []string{"yes", "no"}},
	"options:tcp-clients":        {Type: "int", Range: "1-65535"},
	"options:minimal-responses":  {Type: "string"},
	"options:cookie-secret":      {Type: "string", Multi: true, Secret: true},
	"options:disable-empty-zone": {Type: "string", Multi: true},
	"options:check-names": {Type: "enum", Multi: true,
		Values: []string{"primary", "master", "secondary", "slave", "response ) ( fail", "warn"}},
	"zone:zone-statistics":             {Type: "string"},
	"zone:max-journal-size":            {Type: "string"},
	"zone:notify-delay":                {Type: "int"},
	"zone:check-names":                 {Type: "enum", Values: []string{"fail", "warn", "ignore"}},
	"zone:serial-update-method":        {Type: "enum", Values: []string{"date", "increment", "unixtime"}},
	"zone:update-policy":               {Type: "string"},
	"options:allow-transfer":           {Type: "string"},
	"options:automatic-interface-scan": {Type: "enum", Values: []string{"yes", "no"}},
	"options:dnssec-policy":            {Type: "string"},
	"top:server":                       {Type: "string", Multi: true},
}

func set(owner, typ string, data ...string) RRSet {
	return RRSet{Owner: owner, Type: typ, Data: data, Origin: Origin{Kind: OriginAdmin}}
}

func gen(source, rule, reason string, s RRSet) RRSet {
	s.Origin = Origin{Kind: OriginGenerated, Source: source, Rule: rule, Reason: reason}
	return s
}

func hostLocal(s RRSet, views ...string) RRSet {
	s.Scope, s.Views = ScopeHostLocal, views
	return s
}

func withTTL(s RRSet, ttl uint32) RRSet { s.TTL = U32(ttl); return s }

func soa(zone string) *SOA {
	return &SOA{MName: "ns1." + zone + ".", RName: "hostmaster." + zone + ".", Refresh: 3600, Retry: 900, Expire: 1209600, Minimum: 300}
}

// exampleNet is a small primary zone.
func exampleNet() Zone {
	return Zone{
		Name: "example.net", Type: ZonePrimary, SOA: soa("example.net"),
		Records: []RRSet{
			set("@", "NS", "ns1.example.net.", "ns2.example.net."),
			set("@", "MX", "10 mail.example.net."),
			set("@", "TXT", `"v=spf1 mx -all"`),
			set("ns1", "A", "192.0.2.30"),
			set("ns1", "AAAA", "2001:db8::30"),
			set("ns2", "A", "198.51.100.30"),
			set("mail", "A", "192.0.2.25"),
			withTTL(set("www", "A", "192.0.2.80", "192.0.2.81"), 300),
			set("ftp", "CNAME", "www.example.net."),
		},
	}
}

func reverseZone() Zone {
	return Zone{
		Name: "2.0.192.in-addr.arpa", Type: ZonePrimary, SOA: soa("example.net"),
		Records: []RRSet{
			set("@", "NS", "ns1.example.net."),
			set("25", "PTR", "mail.example.net."),
			set("30", "PTR", "ns1.example.net."),
			set("80", "PTR", "www.example.net."),
		},
	}
}

type goldenCase struct {
	name string
	make func() Plan
	// node renders the case (zero: standalone).
	node Node
}

var goldenCases = []goldenCase{
	{"standalone-minimal", minimalPlan, Node{}},
	{"resolver", resolverPlan, Node{}},
	{"views-host-local", viewsPlan, Node{}},
	{"secondary-forward-stub", delegationPlan, Node{}},
	{"dnssec-policy", dnssecPlan, Node{}},
	{"tsig-transfer", tsigPlan, Node{}},
	{"telecom", telecomPlan, Node{}},
	{"pair-node-a-active", pairPlan, nodeAActive},
	{"pair-node-b-standby", pairPlan, nodeBStandby},
	{"pair-views-node-a-active", pairViewsPlan, nodeAActive},
	{"pair-views-node-b-standby", pairViewsPlan, nodeBStandby},
}

// minimalPlan is the default plan with one zone and its reverse zone.
func minimalPlan() Plan {
	p := Default()
	p.Zones = []Zone{exampleNet(), reverseZone()}
	return p
}

// resolverPlan is a recursive resolver with forwarders, named ACLs, an
// authoritative-only address, logging and extra options.
func resolverPlan() Plan {
	p := Default()
	s := &p.Server
	s.Listeners = []Listener{
		{Address: "192.0.2.30", Port: 53, Role: RoleAuth, Service: "dns-auth"},
		{Address: "192.0.2.31", Port: 53, Role: RoleRecursive, Service: "dns-rec"},
		{Address: "2001:db8::31", Port: 53, Role: RoleRecursive, Service: "dns-rec"},
		{Address: "127.0.0.1", Port: 53, Role: RoleBoth},
		{Address: "::1", Port: 53, Role: RoleBoth},
	}
	s.ACLs = []ACL{
		{Name: "blocked", Elements: []string{"203.0.113.66", "203.0.113.67"}},
		{Name: "clients", Elements: []string{"!blocked", "198.51.100.0/24", "203.0.113.0/24", "2001:db8:100::/48"}},
	}
	s.Recursion = Recursion{
		Enabled:        true,
		AllowRecursion: []string{"localhost", "clients"},
		Forwarders:     []Remote{{Address: "192.0.2.53"}, {Address: "198.51.100.53", Port: 5353}, {Address: "2001:db8::53"}},
		Forward:        "first", DNSSECValidation: "auto",
	}
	s.AllowQuery = []string{"any"}
	s.Logging = Logging{
		Channels: []LogChannel{
			{Name: "queries_log", Destination: "file", File: "/var/log/named/queries.log", Versions: 3, Size: "20m", Severity: "info", PrintTime: true},
			{Name: "security_log", Destination: "syslog", Facility: "daemon", Severity: "notice", PrintCategory: true, PrintSeverity: true},
		},
		Categories: []LogCategory{
			{Name: "queries", Channels: []string{"queries_log"}},
			{Name: "security", Channels: []string{"security_log", "default_syslog"}},
			{Name: "lame-servers", Channels: []string{"null"}},
		},
	}
	s.Extra = []Option{
		{Name: "max-cache-size", Value: "256m"},
		{Name: "version", Value: "none"},
		{Name: "prefetch", Value: "2 9"},
		{Name: "rate-limit", Value: "{ responses-per-second 20; window 5; }"},
		{Name: "tcp-clients", Value: "300"},
	}
	p.Zones = []Zone{{
		Name: "example.net", Type: ZonePrimary, SOA: soa("example.net"),
		AllowQuery: []string{"any"},
		Records: []RRSet{
			set("@", "NS", "ns1.example.net."),
			set("ns1", "A", "192.0.2.30"),
			set("resolver", "A", "192.0.2.31"),
			set("resolver", "AAAA", "2001:db8::31"),
		},
	}}
	return p
}

// viewsPlan splits the server into a view for one core appliance (which
// gets its loopback NF records) and a default view for everyone else.
func viewsPlan() Plan {
	p := Default()
	p.Server.Listeners = []Listener{
		{Address: "192.0.2.30", Port: 53, Role: RoleBoth, Service: "dns-auth"},
		{Address: "127.0.0.1", Port: 53, Role: RoleBoth},
	}
	p.Server.Recursion.AllowRecursion = []string{"localhost", "198.51.100.0/24"}
	p.Views = []View{
		{Name: "core-01", MatchClients: []string{"198.51.100.10"}, Recursion: "yes"},
		{Name: "default", MatchClients: []string{"any"}, Recursion: "yes"},
	}
	const z = "5gc.mnc001.mcc001.3gppnetwork.org"
	const why = "core-01 runs this NF on a loopback address: only core-01 resolves it there"
	p.Zones = []Zone{
		{
			Name: z, Type: ZonePrimary, Views: []string{"core-01", "default"},
			SOA: &SOA{MName: "ns." + z + ".", RName: "hostmaster." + z + ".", Refresh: 3600, Retry: 900, Expire: 604800, Minimum: 300},
			Records: []RRSet{
				set("@", "NS", "ns."+z+"."),
				set("ns", "A", "192.0.2.30"),
				gen("core-01", "nf-address", "AMF N2 address", set("amf", "A", "198.51.100.10")),
				hostLocal(gen("core-01", "nf-loopback", why, set("nrf", "A", "127.0.0.10")), "core-01"),
				hostLocal(gen("core-01", "nf-address", "NRF SBI address", set("nrf", "A", "198.51.100.12")), "default"),
				hostLocal(gen("core-01", "nf-loopback", why, set("smf", "A", "127.0.0.4")), "core-01"),
				hostLocal(gen("core-01", "nf-address", "SMF SBI address", set("smf", "A", "198.51.100.11")), "default"),
			},
		},
		func() Zone { z := exampleNet(); z.Views = []string{"core-01", "default"}; return z }(),
		func() Zone { z := reverseZone(); z.Views = []string{"default"}; return z }(),
	}
	return p
}

// delegationPlan holds every zone type but primary: secondary, forward,
// stub, static-stub, a root mirror and a redirect zone.
func delegationPlan() Plan {
	p := Default()
	p.Zones = []Zone{
		{Name: "example.org", Type: ZoneSecondary, Primaries: []Remote{{Address: "192.0.2.1"}, {Address: "2001:db8::1", Port: 5353}}},
		{Name: "corp.example.net", Type: ZoneForward, Forward: "only", Forwarders: []Remote{{Address: "198.51.100.53"}, {Address: "198.51.100.54"}}},
		{Name: "nofwd.example.net", Type: ZoneForward},
		{Name: "partner.example.net", Type: ZoneStub, Primaries: []Remote{{Address: "203.0.113.53"}}},
		{Name: "internal.example.net", Type: ZoneStaticStub, ServerAddresses: []string{"192.0.2.60", "2001:db8::60"}},
		{Name: "lab.example.net", Type: ZoneStaticStub, ServerNames: []string{"ns1.example.org."}},
		{Name: ".", Type: ZoneMirror},
		{
			Name: ".", Type: ZoneRedirect,
			SOA: &SOA{MName: "localhost.", RName: "hostmaster.example.net.", Refresh: 3600, Retry: 900, Expire: 604800, Minimum: 300},
			Records: []RRSet{
				set("@", "NS", "localhost."),
				set("localhost", "A", "127.0.0.1"),
				set("*", "A", "192.0.2.99"),
				set("*", "AAAA", "2001:db8::99"),
			},
		},
	}
	return p
}

// dnssecPlan signs two zones with two policies (NSEC3 and NSEC) and holds
// the DNSSEC-related record types.
func dnssecPlan() Plan {
	p := Default()
	p.DNSSECPolicies = []DNSSECPolicy{
		{
			Name: "standard",
			Keys: []PolicyKey{
				{Role: "ksk", Algorithm: "ecdsap256sha256", Lifetime: "unlimited"},
				{Role: "zsk", Algorithm: "ecdsap256sha256", Lifetime: "P90D"},
			},
			NSEC3:              &NSEC3{Iterations: 0, SaltLength: 0},
			SignaturesValidity: "14d", SignaturesRefresh: "5d", DNSKEYTTL: "3600", MaxZoneTTL: "86400",
			PublishSafety: "1h", RetireSafety: "1h", PurgeKeys: "P90D", ZonePropagationDelay: "300",
			ParentDSTTL: "3600", ParentPropagationDelay: "1h", CDSDigestTypes: []string{"sha-256"},
		},
		{Name: "csk-ed25519", Keys: []PolicyKey{{Role: "csk", Algorithm: "ed25519"}}, CDNSKEY: "yes"},
	}
	signed := exampleNet()
	signed.DNSSEC = &ZoneDNSSEC{Policy: "standard"}
	signed.Records = append(signed.Records,
		set("sub", "NS", "ns.sub.example.net."),
		set("ns.sub", "A", "192.0.2.53"),
		set("sub", "DS", "12345 13 2 0123456789ABCDEF0123456789ABCDEF0123456789ABCDEF0123456789ABCDEF"),
		set("_443._tcp.www", "TLSA", "3 1 1 0123456789ABCDEF0123456789ABCDEF0123456789ABCDEF0123456789ABCDEF"),
		set("@", "CAA", `0 issue "ca.example.net"`, `0 iodef "mailto:security@example.net"`),
	)
	org := Zone{
		Name: "example.org", Type: ZonePrimary, SOA: soa("example.org"),
		DNSSEC: &ZoneDNSSEC{Policy: "csk-ed25519", InlineSigning: "yes"},
		Records: []RRSet{
			set("@", "NS", "ns1.example.org."),
			set("ns1", "A", "192.0.2.31"),
			set("@", "A", "192.0.2.31"),
		},
	}
	// A zone carrying a DNSKEY by hand (the RFC 6605 example key), unsigned.
	keys := Zone{
		Name: "keys.example.net", Type: ZonePrimary, SOA: soa("keys.example.net"),
		Records: []RRSet{
			set("@", "NS", "ns1.example.net."),
			set("@", "DNSKEY", "257 3 13 GojIhhXUN/u4v54ZQqGSnyhWJwaubCvTmeexv7bR6edbkrSqQpF64cYbcB7wNcP+e+MAnLr+Wi9xMWyQLc8NAA=="),
		},
	}
	p.Zones = []Zone{signed, org, keys}
	return p
}

// tsigPlan transfers zones with TSIG: a primary that allows transfers by
// key and notifies its secondaries, a secondary that transfers with a key,
// and a dynamic zone updated by key.
func tsigPlan() Plan {
	p := Default()
	s := &p.Server
	s.Keys = []TSIGKey{
		{Name: "xfr-example", Algorithm: "hmac-sha256", SecretRef: "tsig/xfr-example"},
		{Name: "ddns-update", Algorithm: "hmac-sha512", SecretRef: "tsig/ddns-update"},
	}
	s.ACLs = []ACL{{Name: "secondaries", Elements: []string{"key xfr-example", "198.51.100.2"}}}
	s.Statements = []Option{{Name: "server", Value: `192.0.2.1 { keys "xfr-example"; }`}}
	primary := exampleNet()
	primary.AllowTransfer = []string{"secondaries"}
	primary.Notify = "explicit"
	primary.AlsoNotify = []Remote{{Address: "198.51.100.2", Key: "xfr-example"}, {Address: "2001:db8::2", Port: 5353}}
	primary.Extra = []Option{{Name: "zone-statistics", Value: "full"}, {Name: "notify-delay", Value: "5"}}
	dyn := Zone{
		Name: "dyn.example.net", Type: ZonePrimary, SOA: soa("dyn.example.net"),
		AllowUpdate: []string{"key ddns-update"},
		Extra:       []Option{{Name: "max-journal-size", Value: "10m"}, {Name: "serial-update-method", Value: "increment"}},
		Records: []RRSet{
			set("@", "NS", "ns1.example.net."),
			set("printer", "A", "192.0.2.150"),
		},
	}
	p.Zones = []Zone{
		primary,
		dyn,
		{Name: "example.org", Type: ZoneSecondary, Primaries: []Remote{{Address: "192.0.2.1", Key: "xfr-example"}}, AllowTransfer: []string{"none"}},
	}
	return p
}

// telecomPlan is a core and IMS DNS for PLMN 001/01: the EPC, 5GC and IMS
// zones with NAPTR and SRV records, generated from two appliances.
func telecomPlan() Plan {
	p := Default()
	s := &p.Server
	s.Listeners = []Listener{
		{Address: "192.0.2.30", Port: 53, Role: RoleAuth, Service: "dns-auth"},
		{Address: "192.0.2.31", Port: 53, Role: RoleRecursive, Service: "dns-rec"},
		{Address: "127.0.0.1", Port: 53, Role: RoleBoth},
	}
	s.ACLs = []ACL{{Name: "ue-pools", Elements: []string{"203.0.113.0/24"}}, {Name: "appliances", Elements: []string{"198.51.100.0/24"}}}
	s.Recursion.AllowRecursion = []string{"localhost", "ue-pools", "appliances"}
	const (
		epc = "epc.mnc001.mcc001.3gppnetwork.org"
		c5g = "5gc.mnc001.mcc001.3gppnetwork.org"
		ims = "ims.mnc001.mcc001.3gppnetwork.org"
		pub = "epc.mnc001.mcc001.pub.3gppnetwork.org"
	)
	tz := func(name string, recs ...RRSet) Zone {
		base := []RRSet{set("@", "NS", "ns."+name+"."), set("ns", "A", "192.0.2.30")}
		return Zone{
			Name: name, Type: ZonePrimary, DefaultTTL: 300,
			SOA:     &SOA{MName: "ns." + name + ".", RName: "hostmaster." + name + ".", Refresh: 3600, Retry: 900, Expire: 604800, Minimum: 300},
			Records: append(base, recs...),
		}
	}
	core := func(rule, reason string, s RRSet) RRSet { return gen("core-01", rule, reason, s) }
	imsg := func(rule, reason string, s RRSet) RRSet { return gen("ims-01", rule, reason, s) }
	p.Zones = []Zone{
		tz(epc,
			core("diameter-realm", "Diameter realm: S6a over SCTP (TS 29.272)",
				set("@", "NAPTR", `10 50 "s" "aaa+ap16777251:diameter.sctp" "" _diameter._sctp.`+epc+`.`)),
			core("diameter-realm", "Diameter peer for the realm", set("_diameter._sctp", "SRV", "10 50 3868 hss."+epc+".")),
			core("nf-address", "HSS S6a address", set("hss", "A", "198.51.100.23")),
			core("mme-address", "MME of group 8001, code 01", set("mmec01.mmegi8001.mme", "A", "198.51.100.20")),
			core("apn-pgw", "PGW selection for APN internet (TS 29.303)",
				set("internet.apn", "NAPTR", `10 50 "a" "x-3gpp-pgw:x-s5-gtp:x-s8-gtp:x-s2b-gtp" "" topon.pgw1.node.`+epc+`.`)),
			core("tai-sgw", "SGW selection for TAC 0x0001 (TS 29.303)",
				set("tac-lb01.tac-hb00.tac", "NAPTR", `10 50 "a" "x-3gpp-sgw:x-s5-gtp:x-s11" "" topon.sgw1.node.`+epc+`.`)),
			core("nf-address", "PGW S5/S8 and S2b address", set("topon.pgw1.node", "A", "198.51.100.21")),
			core("nf-address", "SGW S11 address", set("topon.sgw1.node", "A", "198.51.100.22")),
		),
		tz(c5g,
			core("nf-address", "AMF N2 address", set("amf", "A", "198.51.100.10")),
			core("nf-address", "SMF SBI address", set("smf", "A", "198.51.100.11")),
			core("nf-address", "NRF SBI address", set("nrf", "A", "198.51.100.12")),
			core("nf-address", "NRF SBI address (IPv6)", set("nrf", "AAAA", "2001:db8:5::12")),
			core("nf-address", "UPF N4 address", set("upf", "A", "198.51.100.13")),
		),
		tz(ims,
			imsg("icscf", "I-CSCF for the home domain (TS 24.229)",
				set("@", "NAPTR", `10 50 "s" "SIP+D2U" "" _sip._udp.`+ims+`.`, `20 50 "s" "SIP+D2T" "" _sip._tcp.`+ims+`.`)),
			imsg("icscf", "I-CSCF over UDP", set("_sip._udp", "SRV", "10 50 5060 icscf."+ims+".")),
			imsg("icscf", "I-CSCF over TCP", set("_sip._tcp", "SRV", "10 50 5060 icscf."+ims+".")),
			imsg("pcscf", "P-CSCF discovery",
				set("pcscf", "NAPTR", `10 50 "s" "SIP+D2U" "" _sip._udp.pcscf.`+ims+`.`, `20 50 "s" "SIP+D2T" "" _sip._tcp.pcscf.`+ims+`.`)),
			imsg("pcscf", "P-CSCF over UDP", set("_sip._udp.pcscf", "SRV", "10 50 5060 pcscf1."+ims+".")),
			imsg("pcscf", "P-CSCF over TCP", set("_sip._tcp.pcscf", "SRV", "10 50 5060 pcscf1."+ims+".")),
			imsg("nf-address", "P-CSCF Gm address", set("pcscf1", "A", "198.51.100.30")),
			imsg("nf-address", "I-CSCF address", set("icscf", "A", "198.51.100.32")),
			imsg("nf-address", "S-CSCF address", set("scscf", "A", "198.51.100.31")),
			imsg("rx", "PCRF Rx peer over TCP", set("_diameter._tcp.pcrf", "SRV", "10 50 3868 pcrf."+ims+".")),
			imsg("nf-address", "PCRF Rx address", set("pcrf", "A", "198.51.100.24")),
		),
		tz(pub,
			imsg("epdg", "ePDG for Wi-Fi calling (TS 23.003 §19.4.2.9)", set("epdg", "A", "203.0.113.40")),
		),
	}
	return p
}

// The pair: node loopbacks 192.0.2.11 (a, ns1) and 192.0.2.12 (b, ns2),
// HA link 203.0.113.251 (a) and 203.0.113.252 (b), floating service
// addresses .30 (authoritative) and .31 (recursive).
var (
	loopA, loopB = netip.MustParseAddr("192.0.2.11"), netip.MustParseAddr("192.0.2.12")
	linkA, linkB = netip.MustParseAddr("203.0.113.251"), netip.MustParseAddr("203.0.113.252")
	nodeAActive  = Node{Self: NodeA, Role: NodeActive, Loopback: loopA, PeerLoopback: loopB, Link: linkA, PeerLink: linkB}
	nodeBStandby = Node{Self: NodeB, Role: NodeStandby, Loopback: loopB, PeerLoopback: loopA, Link: linkB, PeerLink: linkA}
)

// pairPlan is an HA pair's plan: listeners on both nodes, on each node's
// loopback, floating service addresses and a node-a-only address; the
// pair's name servers; a static zone and its reverse zone (primaries on
// both nodes), a signed zone and two dynamic zones (the active's; the
// standby's secondaries).
func pairPlan() Plan {
	p := Default()
	s := &p.Server
	s.Listeners = []Listener{
		{Address: "127.0.0.1", Port: 53, Role: RoleBoth},
		{Address: "::1", Port: 53, Role: RoleBoth},
		{Node: NodeLoopback, Role: RoleBoth},
		{Address: "192.0.2.30", Port: 53, Role: RoleAuth, Service: "dns-auth", Node: NodeFloating},
		{Address: "192.0.2.31", Port: 53, Role: RoleRecursive, Service: "dns-rec", Node: NodeFloating},
		{Address: "2001:db8::a53", Port: 53, Role: RoleAuth, Node: NodeA},
	}
	s.NameServers = []NameServer{{Name: "ns1.example.net.", Node: NodeA}, {Name: "ns2.example.net.", Node: NodeB}}
	s.ACLs = []ACL{{Name: "clients", Elements: []string{"localhost", "192.0.2.0/24", "198.51.100.0/24"}}}
	s.AllowQuery = []string{"clients"}
	s.Recursion.AllowRecursion = []string{"clients"}
	s.Keys = []TSIGKey{{Name: "ddns-update", Algorithm: "hmac-sha512", SecretRef: "tsig/ddns-update"}}
	p.DNSSECPolicies = []DNSSECPolicy{{Name: "csk", Keys: []PolicyKey{{Role: "csk", Algorithm: "ecdsap256sha256"}}}}
	static := Zone{
		Name: "example.net", Type: ZonePrimary, SOA: soa("example.net"),
		Records: []RRSet{
			// The zone's own NS: kept beside the pair's.
			set("@", "NS", "ns.example.org."),
			set("@", "MX", "10 mail.example.net."),
			set("mail", "A", "192.0.2.25"),
			withTTL(set("www", "A", "192.0.2.80"), 300),
			set("ftp", "CNAME", "www.example.net."),
		},
	}
	reverse := reverseZone()
	signed := Zone{
		Name: "example.org", Type: ZonePrimary, SOA: soa("example.org"),
		DNSSEC: &ZoneDNSSEC{Policy: "csk"},
		Extra:  []Option{{Name: "zone-statistics", Value: "full"}},
		Records: []RRSet{
			set("@", "A", "192.0.2.80"),
			set("ns", "A", "198.51.100.53"),
		},
	}
	dyn := Zone{
		Name: "dyn.example.net", Type: ZonePrimary, SOA: soa("dyn.example.net"),
		AllowUpdate: []string{"key ddns-update"},
		Notify:      "explicit",
		AlsoNotify:  []Remote{{Address: "198.51.100.2"}},
		Extra:       []Option{{Name: "max-journal-size", Value: "10m"}, {Name: "serial-update-method", Value: "increment"}},
		Records:     []RRSet{set("printer", "A", "192.0.2.150")},
	}
	upd := Zone{
		Name: "upd.example.net", Type: ZonePrimary, SOA: soa("upd.example.net"),
		AllowTransfer: []string{"198.51.100.2"},
		Notify:        "no",
		Extra:         []Option{{Name: "update-policy", Value: "{ grant ddns-update zonesub ANY; }"}},
		Records:       []RRSet{set("@", "NS", "ns1.example.net."), set("host", "A", "192.0.2.151")},
	}
	// A secondary signed here (inline): one signer too.
	sec := Zone{Name: "sec.example.org", Type: ZoneSecondary, Primaries: []Remote{{Address: "198.51.100.7"}},
		DNSSEC: &ZoneDNSSEC{Policy: "csk", InlineSigning: "yes"}}
	p.Zones = []Zone{static, reverse, signed, dyn, upd, sec}
	return p
}

// pairViewsPlan is a pair with views: a static zone split per view, a
// dynamic zone shared by both views, and a signed zone in the external
// view, whose transfers the view's options open to a secondary.
func pairViewsPlan() Plan {
	p := pairPlan()
	p.Views = []View{
		{Name: "internal", MatchClients: []string{"clients"}, Recursion: "yes"},
		{Name: "external", MatchDestinations: []string{"192.0.2.30"}, Recursion: "no",
			Extra: []Option{{Name: "allow-transfer", Value: "{ 198.51.100.2; }"}}},
	}
	both := []string{"internal", "external"}
	static := p.Zones[0]
	static.Views = both
	static.Records = append(static.Records, hostLocal(set("intranet", "A", "192.0.2.90"), "internal"))
	reverse := p.Zones[1]
	reverse.Views = both
	signed := p.Zones[2]
	signed.Views = []string{"external"}
	dyn := p.Zones[3]
	dyn.Views = both
	p.Zones = []Zone{static, reverse, signed, dyn}
	return p
}
