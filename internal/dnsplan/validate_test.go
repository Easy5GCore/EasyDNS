package dnsplan

import (
	"strings"
	"testing"
)

func TestDefaultIsValid(t *testing.T) {
	if ps := Validate(Default(), testCatalog); len(ps) > 0 {
		t.Fatalf("Default() has problems: %+v", ps)
	}
}

// TestValidate mutates a valid plan and expects one problem at a path.
func TestValidate(t *testing.T) {
	cases := []struct {
		name   string
		base   func() Plan
		mutate func(p *Plan)
		field  string
		sev    string
		msg    string
	}{
		// Document and server.
		{"schema", minimalPlan, func(p *Plan) { p.Schema = 2 }, "schema", SeverityError, "schema 2"},
		{"no listeners", minimalPlan, func(p *Plan) { p.Server.Listeners = nil }, "server.listeners", SeverityError, "at least one listener"},
		{"bad listener address", minimalPlan, func(p *Plan) { p.Server.Listeners[0].Address = "192.0.2" }, "server.listeners[0].address", SeverityError, "not an IPv4 or IPv6"},
		{"unspecified listener", minimalPlan, func(p *Plan) { p.Server.Listeners[0].Address = "0.0.0.0" }, "server.listeners[0].address", SeverityError, "List the addresses"},
		{"duplicate listener", minimalPlan, func(p *Plan) { p.Server.Listeners[1] = Listener{Address: "127.0.0.1", Role: RoleBoth} }, "server.listeners[1].address", SeverityError, "listed twice"},
		{"listener role", minimalPlan, func(p *Plan) { p.Server.Listeners[0].Role = "primary" }, "server.listeners[0].role", SeverityError, "auth, recursive or both"},
		{"recursive listener without recursion", minimalPlan, func(p *Plan) {
			p.Server.Recursion = Recursion{DNSSECValidation: "auto"}
			p.Server.Listeners[0].Role = RoleRecursive
		}, "server.listeners[0].role", SeverityError, "needs recursion on"},
		{"auth-only with recursion", minimalPlan, func(p *Plan) {
			for i := range p.Server.Listeners {
				p.Server.Listeners[i].Role = RoleAuth
			}
		}, "server.recursion.enabled", SeverityWarning, "every listener is auth-only"},
		{"open resolver", minimalPlan, func(p *Plan) { p.Server.Recursion.AllowRecursion = []string{"any"} }, "server.recursion.allow_recursion[0]", SeverityWarning, "open resolver"},
		{"forward without forwarders", minimalPlan, func(p *Plan) { p.Server.Recursion.Forward = "only" }, "server.recursion.forward", SeverityError, "needs forwarders"},
		{"forwarder with key", minimalPlan, func(p *Plan) {
			p.Server.Recursion.Forwarders = []Remote{{Address: "192.0.2.53", Key: "k"}}
		}, "server.recursion.forwarders[0].key", SeverityError, "no TSIG key"},
		{"dnssec-validation", minimalPlan, func(p *Plan) { p.Server.Recursion.DNSSECValidation = "maybe" }, "server.recursion.dnssec_validation", SeverityError, "not one of"},
		{"notify", minimalPlan, func(p *Plan) { p.Server.Notify = "master-ish" }, "server.notify", SeverityError, "not one of"},
		// Address match lists, ACLs and keys.
		{"host bits", minimalPlan, func(p *Plan) { p.Server.AllowQuery = []string{"192.0.2.1/24"} }, "server.allow_query[0]", SeverityError, "host bits"},
		{"undefined ACL", minimalPlan, func(p *Plan) { p.Server.AllowQuery = []string{"friends"} }, "server.allow_query[0]", SeverityError, `no ACL named "friends"`},
		{"undefined key in list", minimalPlan, func(p *Plan) { p.Server.AllowTransfer = []string{"key xfr"} }, "server.allow_transfer[0]", SeverityError, `no TSIG key named "xfr"`},
		{"garbage element", minimalPlan, func(p *Plan) { p.Server.AllowQuery = []string{"192.0.2.1; any"} }, "server.allow_query[0]", SeverityError, "not an address"},
		{"builtin ACL name", minimalPlan, func(p *Plan) { p.Server.ACLs = []ACL{{Name: "any", Elements: []string{"none"}}} }, "server.acls[0].name", SeverityError, "built-in"},
		{"duplicate ACL", minimalPlan, func(p *Plan) {
			p.Server.ACLs = []ACL{{Name: "a", Elements: []string{"none"}}, {Name: "a", Elements: []string{"none"}}}
		}, "server.acls[1].name", SeverityError, "already an ACL"},
		{"ACL cycle", minimalPlan, func(p *Plan) {
			p.Server.ACLs = []ACL{{Name: "a", Elements: []string{"b"}}, {Name: "b", Elements: []string{"!a"}}}
		}, "server.acls[0].elements", SeverityError, "refers to itself"},
		{"empty ACL", minimalPlan, func(p *Plan) { p.Server.ACLs = []ACL{{Name: "a"}} }, "server.acls[0].elements", SeverityError, "at least one element"},
		{"key algorithm", tsigPlan, func(p *Plan) { p.Server.Keys[0].Algorithm = "hmac-sha3" }, "server.keys[0].algorithm", SeverityError, "one of"},
		{"weak key", tsigPlan, func(p *Plan) { p.Server.Keys[0].Algorithm = "hmac-md5" }, "server.keys[0].algorithm", SeverityWarning, "weak"},
		{"key without secret ref", tsigPlan, func(p *Plan) { p.Server.Keys[0].SecretRef = "" }, "server.keys[0].secret_ref", SeverityError, "secret-store reference"},
		{"duplicate key", tsigPlan, func(p *Plan) { p.Server.Keys[1].Name = "xfr-example" }, "server.keys[1].name", SeverityError, "already a key"},
		// Logging and statistics.
		{"log category", resolverPlan, func(p *Plan) { p.Server.Logging.Categories[0].Name = "everything" }, "server.logging.categories[0].name", SeverityError, "no logging category"},
		{"log channel ref", resolverPlan, func(p *Plan) { p.Server.Logging.Categories[0].Channels = []string{"nowhere"} }, "server.logging.categories[0].channels[0]", SeverityError, "no channel"},
		{"log destination", resolverPlan, func(p *Plan) { p.Server.Logging.Channels[1].Destination = "kafka" }, "server.logging.channels[1].destination", SeverityError, "file, syslog"},
		{"log path", resolverPlan, func(p *Plan) { p.Server.Logging.Channels[0].File = "/tmp/q.log" }, "server.logging.channels[0].file", SeverityWarning, "AppArmor"},
		{"log severity", resolverPlan, func(p *Plan) { p.Server.Logging.Channels[0].Severity = "loud" }, "server.logging.channels[0].severity", SeverityError, "critical, error"},
		{"statistics port", minimalPlan, func(p *Plan) { p.Server.Statistics.Port = 0 }, "server.statistics.port", SeverityError, "1 to 65535"},
		{"statistics open", minimalPlan, func(p *Plan) { p.Server.Statistics.Allow = nil }, "server.statistics.allow", SeverityWarning, "everyone"},
		// Extra options and statements.
		{"unknown option", minimalPlan, func(p *Plan) { p.Server.Extra = []Option{{Name: "turbo-mode", Value: "yes"}} }, "server.extra[0].name", SeverityError, "no server option"},
		{"owned option", minimalPlan, func(p *Plan) { p.Server.Extra = []Option{{Name: "listen-on", Value: "{ any; }"}} }, "server.extra[0].name", SeverityError, "server.listeners"},
		{"secret option", minimalPlan, func(p *Plan) { p.Server.Extra = []Option{{Name: "cookie-secret", Value: `"00"`}} }, "server.extra[0].name", SeverityError, "secret material"},
		{"enum option", minimalPlan, func(p *Plan) { p.Server.Extra = []Option{{Name: "querylog", Value: "maybe"}} }, "server.extra[0].value", SeverityError, "one of yes, no"},
		{"int option", minimalPlan, func(p *Plan) { p.Server.Extra = []Option{{Name: "tcp-clients", Value: "many"}} }, "server.extra[0].value", SeverityError, "whole number"},
		{"int range", minimalPlan, func(p *Plan) { p.Server.Extra = []Option{{Name: "tcp-clients", Value: "0"}} }, "server.extra[0].value", SeverityError, "outside 1-65535"},
		{"repeated option", minimalPlan, func(p *Plan) {
			p.Server.Extra = []Option{{Name: "version", Value: "none"}, {Name: "version", Value: `"x"`}}
		}, "server.extra[1].name", SeverityError, "BIND takes it once"},
		{"value escapes statement", minimalPlan, func(p *Plan) {
			p.Server.Extra = []Option{{Name: "version", Value: `none; }; include "/etc/shadow"; options {`}}
		}, "server.extra[0].value", SeverityError, "ends the statement"},
		{"value comment", minimalPlan, func(p *Plan) { p.Server.Extra = []Option{{Name: "max-cache-size", Value: "1m // }"}} }, "server.extra[0].value", SeverityError, "comments"},
		{"value open brace", minimalPlan, func(p *Plan) { p.Server.Extra = []Option{{Name: "rate-limit", Value: "{ window 5;"}} }, "server.extra[0].value", SeverityError, "not closed"},
		{"owned statement", minimalPlan, func(p *Plan) { p.Server.Statements = []Option{{Name: "zone", Value: `"x" { type hint; }`}} }, "server.statements[0].name", SeverityError, "zones"},
		// Views.
		{"view name", viewsPlan, func(p *Plan) { p.Views[0].Name = "Core 01" }, "views[0].name", SeverityError, "View names"},
		{"view everyone first", viewsPlan, func(p *Plan) { p.Views[0].MatchClients = []string{"any"} }, "views[0].match_clients", SeverityWarning, "never answer"},
		{"zone outside views", viewsPlan, func(p *Plan) { p.Zones[2].Views = nil }, "zones[2].views", SeverityError, "every zone sits"},
		{"zone in unknown view", viewsPlan, func(p *Plan) { p.Zones[2].Views = []string{"lab"} }, "zones[2].views[0]", SeverityError, `no view named "lab"`},
		{"views without views", minimalPlan, func(p *Plan) { p.Zones[0].Views = []string{"x"} }, "zones[0].views", SeverityError, "no views"},
		{"host-local without views", minimalPlan, func(p *Plan) { p.Zones[0].Records[3] = hostLocal(p.Zones[0].Records[3], "x") }, "zones[0].records[3].scope", SeverityError, "need views"},
		{"host-local outside zone views", viewsPlan, func(p *Plan) { p.Zones[0].Records[3].Views = []string{"lab"} }, "zones[0].records[3].views[0]", SeverityError, "not served in view"},
		{"global and host-local clash", viewsPlan, func(p *Plan) { p.Zones[0].Records[4].Views = []string{"core-01"} }, "zones[0].records[4]", SeverityError, "already defined"},
		{"global with views", viewsPlan, func(p *Plan) { p.Zones[0].Records[2].Views = []string{"core-01"} }, "zones[0].records[2].views", SeverityError, "Only host-local"},
		{"zone twice in a view", viewsPlan, func(p *Plan) { p.Zones[2].Name = "example.net" }, "zones[2].name", SeverityError, "already defined in view default"},
		// Zones.
		{"zone name", minimalPlan, func(p *Plan) { p.Zones[0].Name = "Example.net" }, "zones[0].name", SeverityError, "lower case"},
		{"zone trailing dot", minimalPlan, func(p *Plan) { p.Zones[0].Name = "example.net." }, "zones[0].name", SeverityError, "trailing dot"},
		{"zone twice", minimalPlan, func(p *Plan) { p.Zones[1].Name = "example.net" }, "zones[1].name", SeverityError, "already defined"},
		{"zone type", minimalPlan, func(p *Plan) { p.Zones[0].Type = "master" }, "zones[0].type", SeverityError, "zone type is one of"},
		{"no SOA", minimalPlan, func(p *Plan) { p.Zones[0].SOA = nil }, "zones[0].soa", SeverityError, "needs an SOA"},
		{"SOA rname email", minimalPlan, func(p *Plan) { p.Zones[0].SOA.RName = "hostmaster@example.net" }, "zones[0].soa.rname", SeverityError, "written as a name"},
		{"SOA zero retry", minimalPlan, func(p *Plan) { p.Zones[0].SOA.Retry = 0 }, "zones[0].soa.retry", SeverityError, "1 to"},
		{"SOA short expire", minimalPlan, func(p *Plan) { p.Zones[0].SOA.Expire = 1000 }, "zones[0].soa.expire", SeverityWarning, "shorter than refresh"},
		{"default TTL", minimalPlan, func(p *Plan) { p.Zones[0].DefaultTTL = MaxTTL + 1 }, "zones[0].default_ttl", SeverityError, "TTLs are"},
		{"secondary without primaries", delegationPlan, func(p *Plan) { p.Zones[0].Primaries = nil }, "zones[0].primaries", SeverityError, "at least one primary"},
		{"secondary with records", delegationPlan, func(p *Plan) { p.Zones[0].Records = []RRSet{set("@", "A", "192.0.2.1")} }, "zones[0].records", SeverityError, "takes no records"},
		{"forward with allow-transfer", delegationPlan, func(p *Plan) { p.Zones[1].AllowTransfer = []string{"any"} }, "zones[1].allow_transfer", SeverityError, "takes no allow transfer"},
		{"static-stub empty", delegationPlan, func(p *Plan) { p.Zones[4].ServerAddresses = nil }, "zones[4].server_addresses", SeverityError, "server addresses or server names"},
		{"static-stub name", delegationPlan, func(p *Plan) { p.Zones[5].ServerNames = []string{"ns1.example.org"} }, "zones[5].server_names[0]", SeverityError, "fully qualified"},
		{"redirect name", delegationPlan, func(p *Plan) { p.Zones[7].Name = "example.net" }, "zones[7].name", SeverityError, "root zone"},
		{"mirror without primaries", delegationPlan, func(p *Plan) { p.Zones[6].Name = "example.net" }, "zones[6].primaries", SeverityError, "mirror zone other than the root"},
		{"update on secondary", delegationPlan, func(p *Plan) { p.Zones[0].AllowUpdate = []string{"any"} }, "zones[0].allow_update", SeverityError, "takes no allow update"},
		{"undefined policy", dnssecPlan, func(p *Plan) { p.Zones[0].DNSSEC.Policy = "gold" }, "zones[0].dnssec.policy", SeverityError, `no DNSSEC policy named "gold"`},
		{"zone owned option", tsigPlan, func(p *Plan) { p.Zones[0].Extra = []Option{{Name: "file", Value: `"/etc/passwd"`}} }, "zones[0].extra[0].name", SeverityError, "zone file"},
		{"shared file", delegationPlan, func(p *Plan) {
			p.Zones = append(p.Zones, Zone{Name: "root-redirect", Type: ZonePrimary, SOA: soa("root-redirect"), Records: []RRSet{set("@", "NS", "ns1.example.net.")}})
			p.Zones[7].Name = "."
		}, "zones[8].name", SeverityError, "share its file"},
		// Policies.
		{"policy without keys", dnssecPlan, func(p *Plan) { p.DNSSECPolicies[1].Keys = nil }, "dnssec_policies[1].keys", SeverityError, "at least one key"},
		{"ksk without zsk", dnssecPlan, func(p *Plan) { p.DNSSECPolicies[0].Keys = p.DNSSECPolicies[0].Keys[:1] }, "dnssec_policies[0].keys", SeverityError, "needs a zsk"},
		{"nsec3 iterations", dnssecPlan, func(p *Plan) { p.DNSSECPolicies[0].NSEC3.Iterations = 5 }, "dnssec_policies[0].nsec3.iterations", SeverityError, "zero NSEC3 iterations"},
		{"policy algorithm", dnssecPlan, func(p *Plan) { p.DNSSECPolicies[1].Keys[0].Algorithm = "gost" }, "dnssec_policies[1].keys[0].algorithm", SeverityError, "one of"},
		{"bits on ecdsa", dnssecPlan, func(p *Plan) { p.DNSSECPolicies[1].Keys[0].Bits = 2048 }, "dnssec_policies[1].keys[0].bits", SeverityError, "Only RSA"},
		{"duration", dnssecPlan, func(p *Plan) { p.DNSSECPolicies[0].SignaturesValidity = "two weeks" }, "dnssec_policies[0].signatures_validity", SeverityError, "not a duration"},
		{"builtin policy name", dnssecPlan, func(p *Plan) { p.DNSSECPolicies[1].Name = "default" }, "dnssec_policies[1].name", SeverityError, "built-in"},
		// Records.
		{"owner absolute", minimalPlan, func(p *Plan) { p.Zones[0].Records[3].Owner = "ns1.example.net." }, "zones[0].records[3].owner", SeverityError, "relative to the zone"},
		{"owner label", minimalPlan, func(p *Plan) { p.Zones[0].Records[3].Owner = "ns 1" }, "zones[0].records[3].owner", SeverityError, "labels are"},
		{"A owner not a host name", minimalPlan, func(p *Plan) { p.Zones[0].Records[3].Owner = "_ns1" }, "zones[0].records[3].owner", SeverityError, "check-names"},
		{"unknown type", minimalPlan, func(p *Plan) { p.Zones[0].Records[2].Type = "SPF" }, "zones[0].records[2].type", SeverityError, "EasyDNS holds"},
		{"SOA set", minimalPlan, func(p *Plan) {
			p.Zones[0].Records = append(p.Zones[0].Records, set("@", "SOA", "ns1.example.net. hostmaster.example.net. 1 2 3 4 5"))
		}, "zones[0].records[9].type", SeverityError, "zone's SOA settings"},
		{"TTL range", minimalPlan, func(p *Plan) { p.Zones[0].Records[3].TTL = U32(MaxTTL + 1) }, "zones[0].records[3].ttl", SeverityError, "TTLs are"},
		{"empty set", minimalPlan, func(p *Plan) { p.Zones[0].Records[3].Data = nil }, "zones[0].records[3].data", SeverityError, "at least one record"},
		{"bad rdata", minimalPlan, func(p *Plan) { p.Zones[0].Records[1].Data = []string{"10 mail"} }, "zones[0].records[1].data[0]", SeverityError, "fully qualified"},
		{"duplicate rdata", minimalPlan, func(p *Plan) { p.Zones[0].Records[7].Data = []string{"192.0.2.80", "192.0.2.80"} }, "zones[0].records[7].data[1]", SeverityError, "listed twice"},
		{"duplicate set", minimalPlan, func(p *Plan) { p.Zones[0].Records = append(p.Zones[0].Records, set("WWW", "A", "192.0.2.82")) }, "zones[0].records[9]", SeverityError, "already defined"},
		{"CNAME and other data", minimalPlan, func(p *Plan) { p.Zones[0].Records = append(p.Zones[0].Records, set("ftp", "TXT", `"x"`)) }, "zones[0].records[8]", SeverityError, "CNAME stands alone"},
		{"CNAME twice", minimalPlan, func(p *Plan) { p.Zones[0].Records[8].Data = []string{"www.example.net.", "mail.example.net."} }, "zones[0].records[8].data", SeverityError, "holds one record"},
		{"CNAME at apex", minimalPlan, func(p *Plan) { p.Zones[0].Records[8].Owner = "@" }, "zones[0].records[8].type", SeverityError, "apex can't be a CNAME"},
		{"no apex NS", minimalPlan, func(p *Plan) { p.Zones[0].Records[0].Owner = "sub" }, "zones[0].records", SeverityError, "NS records at its apex"},
		{"missing glue", minimalPlan, func(p *Plan) { p.Zones[0].Records[3].Owner, p.Zones[0].Records[4].Owner = "ns3", "ns3" }, "zones[0].records[0].data[0]", SeverityError, "no A or AAAA record (glue)"},
		{"NS to CNAME", minimalPlan, func(p *Plan) { p.Zones[0].Records[0].Data = []string{"ftp.example.net."} }, "zones[0].records[0].data[0]", SeverityError, "is a CNAME"},
		{"MX to CNAME", minimalPlan, func(p *Plan) { p.Zones[0].Records[1].Data = []string{"10 ftp.example.net."} }, "zones[0].records[1].data[0]", SeverityError, "is a CNAME"},
		{"NS target not a host name", minimalPlan, func(p *Plan) { p.Zones[0].Records[0].Data = []string{"_ns.example.org."} }, "zones[0].records[0].data[0]", SeverityError, "check-names"},
		{"DS at apex", dnssecPlan, func(p *Plan) { p.Zones[0].Records[11].Owner = "@" }, "zones[0].records[11].type", SeverityError, "not at this zone's apex"},
		{"DS without delegation", dnssecPlan, func(p *Plan) { p.Zones[0].Records[11].Owner = "other" }, "zones[0].records[11].type", SeverityError, "no NS records"},
		{"occluded data", dnssecPlan, func(p *Plan) { p.Zones[0].Records = append(p.Zones[0].Records, set("x.sub", "TXT", `"hidden"`)) }, "zones[0].records[14].owner", SeverityWarning, "below the delegation"},
		{"generated without rule", minimalPlan, func(p *Plan) { p.Zones[0].Records[3].Origin = Origin{Kind: OriginGenerated, Source: "core-01"} }, "zones[0].records[3].origin", SeverityError, "source and rule"},
		{"origin kind", minimalPlan, func(p *Plan) { p.Zones[0].Records[3].Origin.Kind = "magic" }, "zones[0].records[3].origin.kind", SeverityError, "generated, imported or admin"},
		{"scope", minimalPlan, func(p *Plan) { p.Zones[0].Records[3].Scope = "local" }, "zones[0].records[3].scope", SeverityError, "global or host-local"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			p := c.base()
			if ps := Validate(p, testCatalog); len(ps) > 0 {
				t.Fatalf("base plan has problems: %+v", ps)
			}
			c.mutate(&p)
			ps := Validate(p, testCatalog)
			for _, pr := range ps {
				if pr.Field == c.field && pr.Severity == c.sev && strings.Contains(pr.Message, c.msg) {
					return
				}
			}
			t.Errorf("no %s at %s containing %q; got:", c.sev, c.field, c.msg)
			for _, pr := range ps {
				t.Logf("  %s %s: %s", pr.Severity, pr.Field, pr.Message)
			}
		})
	}
}

// TestValidateWithoutCatalog checks only the syntax of Extra values.
func TestValidateWithoutCatalog(t *testing.T) {
	p := minimalPlan()
	p.Server.Extra = []Option{{Name: "turbo-mode", Value: "yes"}}
	if ps := Validate(p, nil); len(ps) > 0 {
		t.Errorf("without a catalog an unknown option is BIND's to judge: %+v", ps)
	}
	p.Server.Extra = []Option{{Name: "turbo-mode", Value: "yes; }"}}
	if !HasErrors(Validate(p, nil)) {
		t.Error("a value leaving its statement is refused without a catalog too")
	}
}

// TestCatalogEnumGrammar: an enum the catalog could not split (check-names
// takes "<class> <action>") is checked for syntax only.
func TestCatalogEnumGrammar(t *testing.T) {
	p := minimalPlan()
	p.Server.Extra = []Option{{Name: "check-names", Value: "primary warn"}, {Name: "check-names", Value: "response ignore"}}
	if ps := Validate(p, testCatalog); len(ps) > 0 {
		t.Errorf("got %+v", ps)
	}
}
