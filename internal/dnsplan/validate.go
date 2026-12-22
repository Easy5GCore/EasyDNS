package dnsplan

import (
	"fmt"
	"net/netip"
	"regexp"
	"slices"
	"sort"
	"strconv"
	"strings"
)

// checker collects the problems of one plan.
type checker struct {
	ps       []Problem
	seen     map[string]bool
	cat      Catalog
	p        *Plan
	acls     map[string]int
	keys     map[string]bool
	policies map[string]bool
	views    map[string]int
	// node is the node the plan is checked for (zero: standalone).
	node Node
}

func (c *checker) add(sev, field, format string, a ...any) {
	m := fmt.Sprintf(format, a...)
	k := sev + "\x00" + field + "\x00" + m
	if c.seen[k] {
		return
	}
	c.seen[k] = true
	c.ps = append(c.ps, Problem{Field: field, Message: m, Severity: sev})
}

func (c *checker) err(field, format string, a ...any)  { c.add(SeverityError, field, format, a...) }
func (c *checker) warn(field, format string, a ...any) { c.add(SeverityWarning, field, format, a...) }

// Validate checks a plan for a standalone server and returns its
// problems, each with the JSON path of the offending value. cat types the
// Extra options; with a nil catalog only their syntax is checked. BIND's
// tools have the final word when the agent stages the rendered files.
// It is ValidateNode with the zero (standalone) node.
func Validate(p Plan, cat Catalog) []Problem { return ValidateNode(p, cat, Node{}) }

// ValidateNode checks a plan as node n renders it. On a standalone node
// the pair's constructs (node a, node b and node-loopback listeners, name
// servers) are errors; on a node of a pair the pair's mistakes are found
// too (name servers, listeners on the nodes' own addresses, zones whose
// name servers only float). Both nodes of a pair find the same problems,
// except where the node's own addresses are compared. The node itself is
// not checked here (Node.Check; Render does both).
func ValidateNode(p Plan, cat Catalog, n Node) []Problem {
	c := &checker{seen: map[string]bool{}, cat: cat, p: &p, acls: map[string]int{}, keys: map[string]bool{}, policies: map[string]bool{}, views: map[string]int{}, node: n}
	if p.Schema != SchemaVersion {
		c.err("schema", "The plan is schema %d; this EasyDNS reads schema %d.", p.Schema, SchemaVersion)
	}
	c.declarations()
	c.server()
	c.nameServers()
	c.pairServer()
	c.viewList()
	c.policyList()
	c.zones()
	c.pairZones()
	return c.ps
}

// builtinACLs are BIND's predefined address match lists.
var builtinACLs = map[string]bool{"any": true, "none": true, "localhost": true, "localnets": true}

// builtinPolicies are BIND's predefined DNSSEC policies.
var builtinPolicies = map[string]bool{"default": true, "insecure": true, "none": true}

// declarations indexes the names other parts refer to (ACLs, keys,
// policies, views), reporting bad and duplicate names.
func (c *checker) declarations() {
	s := &c.p.Server
	for i, a := range s.ACLs {
		f := fmt.Sprintf("server.acls[%d].name", i)
		switch _, dup := c.acls[a.Name]; {
		case !reACLName.MatchString(a.Name):
			c.err(f, "ACL names are letters, digits, hyphen and underscore (63 at most), starting with a letter or digit.")
		case builtinACLs[a.Name]:
			c.err(f, "%q is one of BIND's built-in lists (any, none, localhost, localnets).", a.Name)
		case dup:
			c.err(f, "There is already an ACL named %q.", a.Name)
		default:
			c.acls[a.Name] = i
		}
	}
	haKey := c.node.key().Name
	for i, k := range s.Keys {
		f := fmt.Sprintf("server.keys[%d].name", i)
		switch {
		case !reKeyName.MatchString(k.Name):
			c.err(f, "Key names are lower-case letters, digits, dots, hyphens and underscores, like a domain name.")
		case k.Name == haKey || strings.HasPrefix(k.Name, haKey+"-"):
			c.err(f, "%q is reserved for the internal keys of an HA pair (%s, and %s-<view> with views).", k.Name, haKey, haKey)
		case c.keys[k.Name]:
			c.err(f, "There is already a key named %q.", k.Name)
		default:
			c.keys[k.Name] = true
		}
	}
	for i, d := range c.p.DNSSECPolicies {
		f := fmt.Sprintf("dnssec_policies[%d].name", i)
		switch {
		case !reACLName.MatchString(d.Name):
			c.err(f, "Policy names are letters, digits, hyphen and underscore (63 at most), starting with a letter or digit.")
		case builtinPolicies[d.Name]:
			c.err(f, "%q is one of BIND's built-in policies (default, insecure, none): use it without defining it.", d.Name)
		case c.policies[d.Name]:
			c.err(f, "There is already a policy named %q.", d.Name)
		default:
			c.policies[d.Name] = true
		}
	}
	for i, v := range c.p.Views {
		f := fmt.Sprintf("views[%d].name", i)
		_, dup := c.views[v.Name]
		switch {
		case !reViewName.MatchString(v.Name):
			c.err(f, "View names are lower-case letters, digits and hyphens (63 at most), starting with a letter or digit.")
		case dup:
			c.err(f, "There is already a view named %q.", v.Name)
		default:
			c.views[v.Name] = i
		}
	}
}

// aml checks an address match list.
func (c *checker) aml(field string, list []string) {
	for i, e := range list {
		f := fmt.Sprintf("%s[%d]", field, i)
		el := strings.TrimSpace(e)
		el = strings.TrimSpace(strings.TrimPrefix(el, "!"))
		switch {
		case el == "":
			c.err(f, "An empty entry.")
		case builtinACLs[el]:
		case strings.HasPrefix(el, "key "):
			k := strings.TrimSpace(strings.TrimPrefix(el, "key "))
			if !c.keys[k] {
				c.err(f, "There is no TSIG key named %q (server.keys).", k)
			}
		case strings.Contains(el, "/"):
			pf, err := netip.ParsePrefix(el)
			if err != nil {
				c.err(f, "%q is not a network (address/prefix length).", el)
			} else if pf.Masked() != pf {
				c.err(f, "%s has host bits set: the network is %s.", el, pf.Masked())
			}
		default:
			if a, err := netip.ParseAddr(el); err == nil {
				if a.Zone() != "" {
					c.err(f, "%q: addresses are written without a zone.", el)
				}
				continue
			}
			if !reACLName.MatchString(el) {
				c.err(f, "%q is not an address, a network, any, none, localhost, localnets, an ACL name or \"key <name>\".", el)
			} else if _, ok := c.acls[el]; !ok {
				c.err(f, "There is no ACL named %q (server.acls).", el)
			}
		}
	}
}

// remote checks a remote server.
func (c *checker) remote(field string, r Remote, keyOK bool) {
	if a, err := netip.ParseAddr(r.Address); err != nil || a.Zone() != "" {
		c.err(field+".address", "%q is not an IPv4 or IPv6 address.", r.Address)
	} else if a.IsUnspecified() {
		c.err(field+".address", "%s is not a server's address.", r.Address)
	}
	if r.Port < 0 || r.Port > 65535 {
		c.err(field+".port", "Ports are 1 to 65535 (0 = 53).")
	}
	switch {
	case r.Key == "":
	case !keyOK:
		c.err(field+".key", "Forwarders take no TSIG key.")
	case !c.keys[r.Key]:
		c.err(field+".key", "There is no TSIG key named %q (server.keys).", r.Key)
	}
}

func (c *checker) remotes(field string, rs []Remote, keyOK bool) {
	seen := map[string]bool{}
	for i, r := range rs {
		f := fmt.Sprintf("%s[%d]", field, i)
		c.remote(f, r, keyOK)
		k := r.Address + " " + strconv.Itoa(r.Port)
		if seen[k] {
			c.err(f+".address", "%s is listed twice.", r.Address)
		}
		seen[k] = true
	}
}

func (c *checker) oneOf(field, v string, allowed ...string) {
	if v != "" && !slices.Contains(allowed, v) {
		c.err(field, "%q is not one of %s.", v, strings.Join(allowed, ", "))
	}
}

// serverOwned are the options-block options the structured fields set.
var serverOwned = map[string]string{
	"listen-on": "server.listeners", "listen-on-v6": "server.listeners",
	"allow-recursion-on": "the listener roles", "allow-query-cache-on": "the listener roles",
	"recursion": "server.recursion.enabled", "allow-recursion": "server.recursion.allow_recursion",
	"forwarders": "server.recursion.forwarders", "forward": "server.recursion.forward",
	"dnssec-validation": "server.recursion.dnssec_validation",
	"allow-query":       "server.allow_query", "allow-transfer": "server.allow_transfer",
	"notify": "server.notify", "also-notify": "server.also_notify",
	"directory": "EasyDNS (BIND's working directory)", "key-directory": "EasyDNS (the DNSSEC key directory)",
}

// statementsOwned are the top-level statements the plan's structure renders.
var statementsOwned = map[string]string{
	"acl": "server.acls", "key": "server.keys", "dnssec-policy": "dnssec_policies",
	"logging": "server.logging", "options": "server.extra", "statistics-channels": "server.statistics",
	"view": "views", "zone": "zones", "include": "EasyDNS", "masters": "zone primaries", "primaries": "zone primaries",
}

var viewOwned = map[string]string{
	"match-clients": "match_clients", "match-destinations": "match_destinations", "recursion": "recursion",
	"key-directory": "EasyDNS (the DNSSEC key directory)",
}

var zoneOwned = map[string]string{
	"type": "type", "file": "EasyDNS (the zone file)", "primaries": "primaries", "masters": "primaries",
	"forwarders": "forwarders", "forward": "forward", "server-addresses": "server_addresses",
	"server-names": "server_names", "allow-query": "allow_query", "allow-transfer": "allow_transfer",
	"allow-update": "allow_update", "notify": "notify", "also-notify": "also_notify",
	"dnssec-policy": "dnssec.policy", "inline-signing": "dnssec.inline_signing", "in-view": "views",
	"key-directory": "EasyDNS (the DNSSEC key directory)",
}

// secretOptions hold secret material and are never kept in the plan.
var secretOptions = map[string]bool{"cookie-secret": true, "secret": true}

var listeningRoles = []string{RoleAuth, RoleRecursive, RoleBoth}

func (c *checker) server() {
	s := &c.p.Server
	if len(s.Listeners) == 0 {
		c.err("server.listeners", "BIND needs at least one listener: without any it answers on every address.")
	}
	seen := map[string]bool{}
	for i, l := range s.Listeners {
		f := fmt.Sprintf("server.listeners[%d]", i)
		addr := l.Address
		if l.Node == NodeLoopback {
			addr = "the node loopback"
			if l.Address != "" {
				c.err(f+".address", "A node-loopback listener takes no address: each node of the pair answers on its own loopback.")
			}
		} else {
			a, err := netip.ParseAddr(l.Address)
			switch {
			case err != nil || a.Zone() != "":
				c.err(f+".address", "%q is not an IPv4 or IPv6 address.", l.Address)
			case a.IsUnspecified():
				c.err(f+".address", "List the addresses BIND answers on instead of %s.", l.Address)
			default:
				c.listenerNode(f, l, a)
			}
		}
		if l.Port < 0 || l.Port > 65535 {
			c.err(f+".port", "Ports are 1 to 65535 (0 = 53).")
		}
		port := l.Port
		if port == 0 {
			port = 53
		}
		if k := addr + " " + strconv.Itoa(port); seen[k] {
			c.err(f+".address", "%s port %d is listed twice.", addr, port)
		} else {
			seen[k] = true
		}
		switch l.Node {
		case "", NodeFloating:
		case NodeA, NodeB:
			if !c.node.Paired() {
				c.err(f+".node", "This server is not part of an HA pair: a listener of node %s only is never rendered. Make it a listener of both nodes or remove it.", l.Node)
			}
		case NodeLoopback:
			if !c.node.Paired() {
				c.err(f+".node", "This server is not part of an HA pair: it has no node loopback. Give the listener an address instead.")
			}
			if l.Service != "" {
				c.err(f+".service", "A node's loopback is not a service address: leave the service empty.")
			}
		default:
			c.err(f+".node", "The node is empty (both nodes), a, b, floating or loopback.")
		}
		if !slices.Contains(listeningRoles, l.Role) {
			c.err(f+".role", "The role is auth, recursive or both.")
		} else if l.Role == RoleRecursive && !s.Recursion.Enabled {
			c.err(f+".role", "A recursive listener needs recursion on (server.recursion.enabled).")
		}
		if l.Service != "" && !reService.MatchString(l.Service) {
			c.err(f+".service", "Service names are lower-case letters, digits and hyphens (32 at most).")
		}
	}
	if c.node.Paired() && len(s.Listeners) > 0 {
		for _, id := range []string{NodeA, NodeB} {
			if !slices.ContainsFunc(s.Listeners, func(l Listener) bool { return l.Node == "" || l.Node == id || l.Node == NodeLoopback }) {
				c.warn("server.listeners", "Node %s has no listener of its own (both nodes, node %s only or the node loopback): while it is standby it answers on its HA link only.", id, id)
			}
		}
	}
	r := &s.Recursion
	if r.Enabled && len(s.Listeners) > 0 && !slices.ContainsFunc(s.Listeners, func(l Listener) bool { return l.Role != RoleAuth }) {
		c.warn("server.recursion.enabled", "Recursion is on but every listener is auth-only: nothing answers recursive queries.")
	}
	c.aml("server.recursion.allow_recursion", r.AllowRecursion)
	if r.Enabled {
		for i, e := range r.AllowRecursion {
			if strings.TrimSpace(e) == "any" {
				c.warn(fmt.Sprintf("server.recursion.allow_recursion[%d]", i), "\"any\" lets every address recurse through BIND: an open resolver. Name the client networks instead.")
			}
		}
	} else if len(r.AllowRecursion) > 0 || len(r.Forwarders) > 0 {
		c.warn("server.recursion", "Recursion is off: the recursion clients and forwarders are not used.")
	}
	c.remotes("server.recursion.forwarders", r.Forwarders, false)
	c.oneOf("server.recursion.forward", r.Forward, "first", "only")
	if r.Forward != "" && len(r.Forwarders) == 0 {
		c.err("server.recursion.forward", "Forwarding needs forwarders.")
	}
	c.oneOf("server.recursion.dnssec_validation", r.DNSSECValidation, "auto", "yes", "no")
	c.aml("server.allow_query", s.AllowQuery)
	c.aml("server.allow_transfer", s.AllowTransfer)
	c.oneOf("server.notify", s.Notify, "yes", "no", "explicit", "primary-only")
	c.remotes("server.also_notify", s.AlsoNotify, true)
	for i, a := range s.ACLs {
		f := fmt.Sprintf("server.acls[%d].elements", i)
		if len(a.Elements) == 0 {
			c.err(f, "An ACL lists at least one element (\"none\" for an empty list).")
		}
		c.aml(f, a.Elements)
	}
	c.aclCycles()
	for i, k := range s.Keys {
		f := fmt.Sprintf("server.keys[%d]", i)
		if !slices.Contains(tsigAlgorithms, k.Algorithm) {
			c.err(f+".algorithm", "The algorithm is one of %s.", strings.Join(tsigAlgorithms, ", "))
		} else if k.Algorithm == "hmac-md5" || k.Algorithm == "hmac-sha1" {
			c.warn(f+".algorithm", "%s is weak: prefer hmac-sha256.", k.Algorithm)
		}
		if !reSecretRef.MatchString(k.SecretRef) {
			c.err(f+".secret_ref", "The key needs a secret-store reference (letters, digits, '.', '_', '/', '-'); the secret itself is never part of the plan.")
		}
	}
	c.logging()
	c.statistics()
	c.options("server.extra", "options", s.Extra, serverOwned)
	c.options("server.statements", "top", s.Statements, statementsOwned)
}

var tsigAlgorithms = []string{"hmac-sha256", "hmac-sha384", "hmac-sha512", "hmac-sha224", "hmac-sha1", "hmac-md5"}

// aclCycles reports ACLs that refer to themselves, directly or not.
func (c *checker) aclCycles() {
	acls := c.p.Server.ACLs
	refs := func(i int) []int {
		var out []int
		for _, e := range acls[i].Elements {
			e = strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(e), "!"))
			if j, ok := c.acls[e]; ok && acls[j].Name == e {
				out = append(out, j)
			}
		}
		return out
	}
	for i := range acls {
		if c.acls[acls[i].Name] != i {
			continue
		}
		seen := map[int]bool{}
		stack := refs(i)
		for len(stack) > 0 {
			j := stack[len(stack)-1]
			stack = stack[:len(stack)-1]
			if j == i {
				c.err(fmt.Sprintf("server.acls[%d].elements", i), "ACL %q refers to itself.", acls[i].Name)
				break
			}
			if !seen[j] {
				seen[j] = true
				stack = append(stack, refs(j)...)
			}
		}
	}
}

var builtinChannels = map[string]bool{"default_syslog": true, "default_debug": true, "default_stderr": true, "null": true}

var logCategories = []string{"default", "client", "cname", "config", "database", "delegation-only", "dispatch", "dnssec",
	"dnstap", "edns-disabled", "general", "lame-servers", "network", "notify", "nsid", "queries", "query-errors",
	"rate-limit", "resolver", "rpz", "rpz-passthru", "security", "serve-stale", "spill", "sslkeylog",
	"trust-anchor-telemetry", "unmatched", "update", "update-security", "xfer-in", "xfer-out", "zoneload"}

var syslogFacilities = []string{"kern", "user", "mail", "daemon", "auth", "syslog", "lpr", "news", "uucp", "cron",
	"authpriv", "ftp", "local0", "local1", "local2", "local3", "local4", "local5", "local6", "local7"}

var (
	reSeverity = regexp.MustCompile(`^(critical|error|warning|notice|info|dynamic|debug( [0-9]{1,2})?)$`)
	reSize     = regexp.MustCompile(`^([0-9]+[kKmMgG]?|unlimited|default)$`)
	reLogPath  = regexp.MustCompile(`^/[A-Za-z0-9._/-]+$`)
)

func (c *checker) logging() {
	lg := &c.p.Server.Logging
	chans := map[string]bool{}
	for i, ch := range lg.Channels {
		f := fmt.Sprintf("server.logging.channels[%d]", i)
		switch {
		case !reACLName.MatchString(ch.Name):
			c.err(f+".name", "Channel names are letters, digits, hyphen and underscore.")
		case builtinChannels[ch.Name]:
			c.err(f+".name", "%q is one of BIND's built-in channels: use it without defining it.", ch.Name)
		case chans[ch.Name]:
			c.err(f+".name", "There is already a channel named %q.", ch.Name)
		}
		chans[ch.Name] = true
		switch ch.Destination {
		case "file":
			if !reLogPath.MatchString(ch.File) {
				c.err(f+".file", "A file channel needs an absolute path (letters, digits, '.', '_', '-', '/').")
			} else if !strings.HasPrefix(ch.File, "/var/log/named/") {
				c.warn(f+".file", "named may only write log files under /var/log/named/ (AppArmor).")
			}
			if ch.Versions < 0 {
				c.err(f+".versions", "Versions are 0 or more.")
			}
			if ch.Size != "" && !reSize.MatchString(ch.Size) {
				c.err(f+".size", "The size is a number with an optional k, m or g (\"20m\"), unlimited or default.")
			}
		case "syslog":
			c.oneOf(f+".facility", ch.Facility, syslogFacilities...)
		case "stderr", "null":
		default:
			c.err(f+".destination", "The destination is file, syslog, stderr or null.")
		}
		if ch.Destination != "file" && (ch.File != "" || ch.Versions != 0 || ch.Size != "") {
			c.err(f+".file", "Only file channels take a file, versions and size.")
		}
		if ch.Destination != "syslog" && ch.Facility != "" {
			c.err(f+".facility", "Only syslog channels take a facility.")
		}
		if ch.Severity != "" && !reSeverity.MatchString(ch.Severity) {
			c.err(f+".severity", "The severity is critical, error, warning, notice, info, dynamic or debug [level].")
		}
	}
	cats := map[string]bool{}
	for i, ct := range lg.Categories {
		f := fmt.Sprintf("server.logging.categories[%d]", i)
		if !slices.Contains(logCategories, ct.Name) {
			c.err(f+".name", "BIND has no logging category %q.", ct.Name)
		} else if cats[ct.Name] {
			c.err(f+".name", "Category %q is listed twice.", ct.Name)
		}
		cats[ct.Name] = true
		if len(ct.Channels) == 0 {
			c.err(f+".channels", "A category goes to at least one channel (\"null\" discards it).")
		}
		for j, n := range ct.Channels {
			if !builtinChannels[n] && !chans[n] {
				c.err(fmt.Sprintf("%s.channels[%d]", f, j), "There is no channel named %q.", n)
			}
		}
	}
}

func (c *checker) statistics() {
	st := &c.p.Server.Statistics
	if !st.Enabled {
		if st.Address != "" || st.Port != 0 || len(st.Allow) > 0 {
			c.warn("server.statistics", "The statistics channel is off: its address and allow list are not used.")
		}
		return
	}
	if a, err := netip.ParseAddr(st.Address); err != nil || a.Zone() != "" {
		c.err("server.statistics.address", "%q is not an IPv4 or IPv6 address.", st.Address)
	}
	if st.Port < 1 || st.Port > 65535 {
		c.err("server.statistics.port", "Ports are 1 to 65535.")
	}
	if len(st.Allow) == 0 {
		c.warn("server.statistics.allow", "Without an allow list everyone who reaches the address reads the statistics.")
	}
	c.aml("server.statistics.allow", st.Allow)
}

// options checks Extra options of one scope.
func (c *checker) options(field, scope string, opts []Option, owned map[string]string) {
	count, first := map[string]int{}, map[string]int{}
	for i, o := range opts {
		if count[o.Name] == 0 {
			first[o.Name] = i
		}
		count[o.Name]++
	}
	for i, o := range opts {
		f := fmt.Sprintf("%s[%d]", field, i)
		if !reOptName.MatchString(o.Name) {
			c.err(f+".name", "%q is not an option name.", o.Name)
			continue
		}
		if where, ok := owned[o.Name]; ok {
			c.err(f+".name", "%s is set through %s.", o.Name, where)
			continue
		}
		if secretOptions[o.Name] {
			c.err(f+".name", "%s holds secret material, which the plan never keeps.", o.Name)
			continue
		}
		var spec OptionSpec
		if c.cat != nil {
			s, ok := c.cat.Option(scope, o.Name)
			if !ok {
				c.err(f+".name", "BIND has no %s option %q.", scopeWords[scope], o.Name)
				continue
			}
			if s.Secret {
				c.err(f+".name", "%s holds secret material, which the plan never keeps.", o.Name)
				continue
			}
			spec = s
			if count[o.Name] > 1 && !s.Multi && first[o.Name] != i {
				c.err(f+".name", "%s is given more than once (first at %s[%d]); BIND takes it once.", o.Name, field, first[o.Name])
			}
		}
		if err := checkOptionValue(o.Value, spec); err != "" {
			c.err(f+".value", "%s: %s", o.Name, err)
		}
	}
}

var scopeWords = map[string]string{"options": "server", "view": "view", "zone": "zone", "top": "top-level"}

// checkOptionValue checks an Extra value against its catalog type and
// makes sure it can't leave its statement. "" when fine.
func checkOptionValue(v string, spec OptionSpec) string {
	if strings.TrimSpace(v) == "" {
		if spec.Type == "flag" {
			return ""
		}
		return "a value is needed"
	}
	if msg := lexCheck(v); msg != "" {
		return msg
	}
	t := strings.TrimSpace(v)
	switch spec.Type {
	case "int":
		n, err := strconv.ParseInt(t, 10, 64)
		if err != nil {
			return fmt.Sprintf("%q is not a whole number", t)
		}
		if lo, hi, ok := parseRange(spec.Range); ok && (n < lo || n > hi) {
			return fmt.Sprintf("%d is outside %s", n, spec.Range)
		}
	case "bool":
		if !slices.Contains([]string{"yes", "no", "true", "false", "1", "0"}, t) {
			return "the value is yes or no"
		}
	case "enum":
		for _, e := range spec.Values {
			if strings.ContainsAny(e, " ()") { // a grammar the catalog couldn't split
				return ""
			}
		}
		if len(spec.Values) > 0 && !slices.Contains(spec.Values, t) {
			return fmt.Sprintf("the value is one of %s", strings.Join(spec.Values, ", "))
		}
	}
	return ""
}

func parseRange(r string) (lo, hi int64, ok bool) {
	a, b, found := strings.Cut(r, "-")
	if !found {
		return 0, 0, false
	}
	lo, err1 := strconv.ParseInt(strings.TrimSpace(a), 10, 64)
	hi, err2 := strconv.ParseInt(strings.TrimSpace(b), 10, 64)
	return lo, hi, err1 == nil && err2 == nil
}

// lexCheck makes sure a value stays inside its statement: quotes close,
// braces balance, ";" only inside braces, no comments, no control
// characters. "" when fine.
func lexCheck(v string) string {
	depth, inQ := 0, false
	for i := 0; i < len(v); i++ {
		ch := v[i]
		if ch < 0x20 && ch != '\t' && ch != '\n' || ch == 0x7f {
			return "control characters are not allowed"
		}
		if inQ {
			switch ch {
			case '\\':
				i++
			case '"':
				inQ = false
			case '\n':
				return "a quoted string spans lines"
			}
			continue
		}
		switch ch {
		case '"':
			inQ = true
		case '{':
			depth++
		case '}':
			depth--
			if depth < 0 {
				return `a "}" closes nothing`
			}
		case ';':
			if depth == 0 {
				return `";" ends the statement: only use it inside { }`
			}
		case '#':
			return "comments are not allowed"
		case '/':
			if i+1 < len(v) && (v[i+1] == '/' || v[i+1] == '*') {
				return "comments are not allowed"
			}
		}
	}
	if inQ {
		return "a quoted string is not closed"
	}
	if depth != 0 {
		return `a "{" is not closed`
	}
	return ""
}

func (c *checker) viewList() {
	for i, v := range c.p.Views {
		f := fmt.Sprintf("views[%d]", i)
		c.aml(f+".match_clients", v.MatchClients)
		c.aml(f+".match_destinations", v.MatchDestinations)
		c.oneOf(f+".recursion", v.Recursion, "yes", "no")
		if v.Recursion == "yes" && !c.p.Server.Recursion.Enabled {
			c.warn(f+".recursion", "The view recurses while the server's recursion is off: its clients are BIND's defaults (localhost, localnets) unless the view sets allow-recursion.")
		}
		c.options(f+".extra", "view", v.Extra, viewOwned)
	}
	// A view that matches everyone hides the views after it.
	for i, v := range c.p.Views {
		if i < len(c.p.Views)-1 && len(v.MatchDestinations) == 0 && slices.Equal(v.MatchClients, []string{"any"}) {
			c.warn(fmt.Sprintf("views[%d].match_clients", i), "View %q matches every client: the views after it never answer.", v.Name)
		}
	}
}

var (
	dnssecAlgorithms = []string{"ecdsap256sha256", "ecdsap384sha384", "ed25519", "ed448", "rsasha256", "rsasha512", "rsasha1", "nsec3rsasha1"}
	reDuration       = regexp.MustCompile(`(?i)^(P([0-9]+Y)?([0-9]+M)?([0-9]+W)?([0-9]+D)?(T([0-9]+H)?([0-9]+M)?([0-9]+S)?)?|[0-9]+[smhdwy]?)$`)
)

func durationProblem(v string) bool {
	return v != "" && (!reDuration.MatchString(v) || strings.EqualFold(v, "P") || strings.HasSuffix(strings.ToUpper(v), "T"))
}

func (c *checker) policyList() {
	for i, d := range c.p.DNSSECPolicies {
		f := fmt.Sprintf("dnssec_policies[%d]", i)
		if len(d.Keys) == 0 {
			c.err(f+".keys", "A policy has at least one key (a csk, or a ksk and a zsk).")
		}
		roles := map[string]bool{}
		for j, k := range d.Keys {
			kf := fmt.Sprintf("%s.keys[%d]", f, j)
			if !slices.Contains([]string{"ksk", "zsk", "csk"}, k.Role) {
				c.err(kf+".role", "The role is ksk, zsk or csk.")
			}
			roles[k.Role] = true
			if !slices.Contains(dnssecAlgorithms, k.Algorithm) {
				c.err(kf+".algorithm", "The algorithm is one of %s.", strings.Join(dnssecAlgorithms, ", "))
			} else if strings.Contains(k.Algorithm, "sha1") {
				c.warn(kf+".algorithm", "%s is deprecated: prefer ecdsap256sha256.", k.Algorithm)
			}
			isRSA := strings.HasPrefix(k.Algorithm, "rsa") || k.Algorithm == "nsec3rsasha1"
			switch {
			case k.Bits != 0 && !isRSA:
				c.err(kf+".bits", "Only RSA keys take a size.")
			case k.Bits != 0 && (k.Bits < 1024 || k.Bits > 4096):
				c.err(kf+".bits", "RSA keys are 1024 to 4096 bits.")
			}
			if k.Lifetime != "unlimited" && durationProblem(k.Lifetime) {
				c.err(kf+".lifetime", "The lifetime is a duration (\"P90D\", \"90d\") or unlimited.")
			}
		}
		if roles["ksk"] != roles["zsk"] {
			c.err(f+".keys", "A ksk needs a zsk and a zsk needs a ksk (or use one csk).")
		}
		if n := d.NSEC3; n != nil {
			if n.Iterations != 0 {
				c.err(f+".nsec3.iterations", "BIND 9.20 takes zero NSEC3 iterations only (RFC 9276).")
			}
			if n.SaltLength < 0 || n.SaltLength > 255 {
				c.err(f+".nsec3.salt_length", "The salt length is 0 to 255.")
			}
		}
		for _, dv := range []struct{ field, v string }{
			{"signatures_validity", d.SignaturesValidity}, {"signatures_validity_dnskey", d.SignaturesValidityDNSKEY},
			{"signatures_refresh", d.SignaturesRefresh}, {"signatures_jitter", d.SignaturesJitter},
			{"dnskey_ttl", d.DNSKEYTTL}, {"max_zone_ttl", d.MaxZoneTTL}, {"publish_safety", d.PublishSafety},
			{"retire_safety", d.RetireSafety}, {"purge_keys", d.PurgeKeys},
			{"zone_propagation_delay", d.ZonePropagationDelay}, {"parent_ds_ttl", d.ParentDSTTL},
			{"parent_propagation_delay", d.ParentPropagationDelay},
		} {
			if durationProblem(dv.v) {
				c.err(f+"."+dv.field, "%q is not a duration (\"P14D\", \"14d\", \"PT1H\", \"3600\").", dv.v)
			}
		}
		c.oneOf(f+".cdnskey", d.CDNSKEY, "yes", "no")
		c.oneOf(f+".inline_signing", d.InlineSigning, "yes", "no")
		c.oneOf(f+".offline_ksk", d.OfflineKSK, "yes", "no")
		for j, t := range d.CDSDigestTypes {
			c.oneOf(fmt.Sprintf("%s.cds_digest_types[%d]", f, j), t, "sha-256", "sha-384", "2", "4")
		}
	}
}

// zoneKey identifies a zone definition in a view; redirect zones live
// apart from the others.
func zoneKey(z *Zone, view string) string {
	k := z.Name
	if z.Type == ZoneRedirect {
		k += " (redirect)"
	}
	return k + "\x00" + view
}

func (c *checker) zones() {
	withViews := len(c.p.Views) > 0
	defined := map[string]int{}
	files := map[string]string{}
	for i := range c.p.Zones {
		z := &c.p.Zones[i]
		f := fmt.Sprintf("zones[%d]", i)
		if p := zoneNameProblem(z.Name); p != "" {
			c.err(f+".name", "%q: %s.", z.Name, p)
		}
		types := []string{ZonePrimary, ZoneSecondary, ZoneForward, ZoneStub, ZoneStaticStub, ZoneMirror, ZoneRedirect}
		if !slices.Contains(types, z.Type) {
			c.err(f+".type", "The zone type is one of %s.", strings.Join(types, ", "))
			continue
		}
		views := z.Views
		switch {
		case !withViews && len(z.Views) > 0:
			c.err(f+".views", "The plan has no views: a zone lists none.")
			views = nil
		case withViews && len(z.Views) == 0:
			c.err(f+".views", "Once the plan has views, every zone sits in at least one.")
		}
		vseen := map[string]bool{}
		for j, v := range z.Views {
			vf := fmt.Sprintf("%s.views[%d]", f, j)
			if _, ok := c.views[v]; withViews && !ok {
				c.err(vf, "There is no view named %q.", v)
			}
			if vseen[v] {
				c.err(vf, "View %q is listed twice.", v)
			}
			vseen[v] = true
		}
		if len(views) == 0 {
			views = []string{""}
		}
		for _, v := range views {
			k := zoneKey(z, v)
			if j, dup := defined[k]; dup {
				where := ""
				if v != "" {
					where = " in view " + v
				}
				c.err(f+".name", "Zone %s is already defined%s (zones[%d]).", z.Name, where, j)
			} else {
				defined[k] = i
			}
		}
		for _, inst := range zoneInstances(c.p, z) {
			if inst.path == "" || !inst.define {
				continue
			}
			if other, dup := files[inst.path]; dup {
				c.err(f+".name", "Zone %s would share its file %s with %s.", z.Name, inst.path, other)
			}
			files[inst.path] = z.Name
		}
		if z.DefaultTTL > MaxTTL {
			c.err(f+".default_ttl", "TTLs are 0 to %d seconds.", MaxTTL)
		}
		c.zoneType(f, z)
		c.aml(f+".allow_query", z.AllowQuery)
		c.aml(f+".allow_transfer", z.AllowTransfer)
		c.aml(f+".allow_update", z.AllowUpdate)
		c.oneOf(f+".notify", z.Notify, "yes", "no", "explicit", "primary-only")
		c.remotes(f+".also_notify", z.AlsoNotify, true)
		if d := z.DNSSEC; d != nil {
			if d.Policy == "" {
				c.err(f+".dnssec.policy", "Name a DNSSEC policy (or none).")
			} else if !builtinPolicies[d.Policy] && !c.policies[d.Policy] {
				c.err(f+".dnssec.policy", "There is no DNSSEC policy named %q.", d.Policy)
			}
			c.oneOf(f+".dnssec.inline_signing", d.InlineSigning, "yes", "no")
		}
		c.options(f+".extra", "zone", z.Extra, zoneOwned)
		if hasSource(z) {
			c.records(f, z)
		}
	}
}

// zoneType checks the fields each zone type takes.
func (c *checker) zoneType(f string, z *Zone) {
	not := func(field string, set bool) {
		if set {
			c.err(f+"."+field, "A %s zone takes no %s.", z.Type, strings.ReplaceAll(field, "_", " "))
		}
	}
	data := z.Type == ZonePrimary || (z.Type == ZoneRedirect && len(z.Primaries) == 0)
	not("records", !data && len(z.Records) > 0)
	not("soa", !data && z.SOA != nil)
	not("default_ttl", !data && z.DefaultTTL != 0)
	not("forwarders", z.Type != ZoneForward && len(z.Forwarders) > 0)
	not("forward", z.Type != ZoneForward && z.Forward != "")
	not("server_addresses", z.Type != ZoneStaticStub && len(z.ServerAddresses) > 0)
	not("server_names", z.Type != ZoneStaticStub && len(z.ServerNames) > 0)
	not("allow_update", z.Type != ZonePrimary && len(z.AllowUpdate) > 0)
	not("dnssec", z.Type != ZonePrimary && z.Type != ZoneSecondary && z.DNSSEC != nil)
	switch z.Type {
	case ZonePrimary, ZoneRedirect:
		not("primaries", z.Type == ZonePrimary && len(z.Primaries) > 0)
		if z.Type == ZoneRedirect && z.Name != "." {
			c.err(f+".name", "A redirect zone is the root zone (\".\").")
		}
		if data {
			c.soa(f+".soa", z)
		}
	case ZoneSecondary, ZoneStub:
		if len(z.Primaries) == 0 {
			c.err(f+".primaries", "A %s zone needs at least one primary.", z.Type)
		}
	case ZoneMirror:
		if len(z.Primaries) == 0 && z.Name != "." {
			c.err(f+".primaries", "A mirror zone other than the root needs at least one primary.")
		}
	case ZoneForward:
		c.remotes(f+".forwarders", z.Forwarders, false)
		c.oneOf(f+".forward", z.Forward, "first", "only")
		not("allow_query", len(z.AllowQuery) > 0)
		not("allow_transfer", len(z.AllowTransfer) > 0)
		not("notify", z.Notify != "")
		not("also_notify", len(z.AlsoNotify) > 0)
	case ZoneStaticStub:
		if len(z.ServerAddresses) == 0 && len(z.ServerNames) == 0 {
			c.err(f+".server_addresses", "A static-stub zone needs server addresses or server names.")
		}
		for j, a := range z.ServerAddresses {
			if ip, err := netip.ParseAddr(a); err != nil || ip.Zone() != "" {
				c.err(fmt.Sprintf("%s.server_addresses[%d]", f, j), "%q is not an IPv4 or IPv6 address.", a)
			}
		}
		for j, n := range z.ServerNames {
			if p := fqdnProblem(n); p != "" || n == "." {
				c.err(fmt.Sprintf("%s.server_names[%d]", f, j), "%q is not a fully qualified name ending with a dot.", n)
			}
		}
		not("allow_transfer", len(z.AllowTransfer) > 0)
		not("notify", z.Notify != "")
		not("also_notify", len(z.AlsoNotify) > 0)
	}
	if z.Type != ZoneForward && z.Type != ZoneStaticStub {
		c.remotes(f+".primaries", z.Primaries, true)
	}
}

func (c *checker) soa(f string, z *Zone) {
	s := z.SOA
	if s == nil {
		c.err(f, "A %s zone with records needs an SOA (primary server, mailbox and timers).", z.Type)
		return
	}
	if p := fqdnProblem(s.MName); p != "" || s.MName == "." {
		c.err(f+".mname", "The primary server is a fully qualified name ending with a dot (\"ns1.example.net.\").")
	}
	if p := fqdnProblem(s.RName); p != "" || s.RName == "." || strings.Contains(s.RName, "@") {
		c.err(f+".rname", "The mailbox is written as a name: hostmaster@example.net is \"hostmaster.example.net.\".")
	}
	for _, t := range []struct {
		field string
		v     uint32
	}{{"refresh", s.Refresh}, {"retry", s.Retry}, {"expire", s.Expire}, {"minimum", s.Minimum}} {
		if t.v == 0 || t.v > MaxTTL {
			c.err(f+"."+t.field, "The %s is 1 to %d seconds.", t.field, MaxTTL)
		}
	}
	if s.Expire != 0 && s.Expire < s.Refresh+s.Retry {
		c.warn(f+".expire", "The expire time is shorter than refresh plus retry: secondaries may drop the zone between attempts.")
	}
	if s.Minimum > 86400 {
		c.warn(f+".minimum", "Negative answers are cached for at most 3 hours by BIND (max-ncache-ttl); %d seconds is longer.", s.Minimum)
	}
}

// visible is a set of a zone as one view serves it.
type visible struct {
	idx int
	set *RRSet
}

func (c *checker) records(f string, z *Zone) {
	zoneViews := map[string]bool{}
	for _, v := range z.Views {
		zoneViews[v] = true
	}
	for j := range z.Records {
		c.rrset(fmt.Sprintf("%s.records[%d]", f, j), z, &z.Records[j], zoneViews)
	}
	views := z.Views
	if len(views) == 0 {
		views = []string{""}
	}
	for _, v := range views {
		c.projection(f, z, viewSets(z, v))
	}
}

// viewSets are the sets of z that view v serves (all of them with no views).
func viewSets(z *Zone, v string) []visible {
	var out []visible
	for j := range z.Records {
		s := &z.Records[j]
		if s.Scope == ScopeHostLocal && v != "" && !slices.Contains(s.Views, v) {
			continue
		}
		if s.Scope == ScopeHostLocal && v == "" {
			continue
		}
		out = append(out, visible{j, s})
	}
	return out
}

func (c *checker) rrset(f string, z *Zone, s *RRSet, zoneViews map[string]bool) {
	if p := ownerProblem(s.Owner, z.Name); p != "" {
		c.err(f+".owner", "%q: %s.", s.Owner, p)
	}
	if !KnownType(s.Type) {
		c.err(f+".type", "EasyDNS holds %s records.", strings.Join(Types, ", "))
		return
	}
	if s.Type == "SOA" {
		c.err(f+".type", "The SOA record comes from the zone's SOA settings (soa).")
		return
	}
	if s.TTL != nil && *s.TTL > MaxTTL {
		c.err(f+".ttl", "TTLs are 0 to %d seconds.", MaxTTL)
	}
	if len(s.Data) == 0 {
		c.err(f+".data", "A record set holds at least one record.")
	}
	seen := map[string]bool{}
	for k, d := range s.Data {
		df := fmt.Sprintf("%s.data[%d]", f, k)
		if err := CheckRData(s.Type, d); err != nil {
			c.err(df, "%s", capital(err.Error())+".")
			continue
		}
		n := normRData(s.Type, d)
		if seen[n] {
			c.err(df, "The record is listed twice in the set.")
		}
		seen[n] = true
		if t := rdataTarget(s.Type, d); t != "" && t != "." && (s.Type == "NS" || s.Type == "MX" || s.Type == "SRV") && !isHostname(t, false) {
			c.err(df, "%s is not a host name (letters, digits and hyphens): BIND's check-names refuses it as a %s target.", t, s.Type)
		}
	}
	if (s.Type == "A" || s.Type == "AAAA" || s.Type == "MX") && ownerProblem(s.Owner, z.Name) == "" && !isHostname(s.Owner, true) {
		c.err(f+".owner", "%q is not a host name (letters, digits and hyphens): BIND's check-names refuses it as a %s owner.", s.Owner, s.Type)
	}
	if s.Type == "CNAME" && len(s.Data) > 1 {
		c.err(f+".data", "A CNAME set holds one record.")
	}
	if s.Owner == "@" {
		switch s.Type {
		case "CNAME":
			c.err(f+".type", "The zone's apex can't be a CNAME (it holds the SOA and NS records).")
		case "DS":
			c.err(f+".type", "DS records belong in the parent zone, at the delegation; not at this zone's apex.")
		}
	}
	switch s.Origin.Kind {
	case "", OriginAdmin, OriginImported:
	case OriginGenerated:
		if s.Origin.Source == "" || s.Origin.Rule == "" {
			c.err(f+".origin", "A generated set names its source and rule.")
		}
	default:
		c.err(f+".origin.kind", "The origin is generated, imported or admin.")
	}
	switch s.Scope {
	case "", ScopeGlobal:
		if len(s.Views) > 0 {
			c.err(f+".views", "Only host-local sets list views; a global set is served in every view of the zone.")
		}
	case ScopeHostLocal:
		if len(c.p.Views) == 0 {
			c.err(f+".scope", "Host-local records need views: the plan has none.")
		} else if len(s.Views) == 0 {
			c.err(f+".views", "A host-local set lists the views that serve it.")
		}
		for k, v := range s.Views {
			if len(c.p.Views) > 0 && !zoneViews[v] {
				c.err(fmt.Sprintf("%s.views[%d]", f, k), "The zone is not served in view %q.", v)
			}
		}
	default:
		c.err(f+".scope", "The scope is global or host-local.")
	}
}

// projection checks the sets one view serves together: duplicates, CNAME
// exclusivity, apex NS, glue and delegations.
func (c *checker) projection(f string, z *Zone, sets []visible) {
	type ownerInfo struct {
		types map[string]int // type -> set index
	}
	owners := map[string]*ownerInfo{}
	var order []string
	for _, vs := range sets {
		o := strings.ToLower(vs.set.Owner)
		oi := owners[o]
		if oi == nil {
			oi = &ownerInfo{types: map[string]int{}}
			owners[o] = oi
			order = append(order, o)
		}
		if j, dup := oi.types[vs.set.Type]; dup {
			c.err(fmt.Sprintf("%s.records[%d]", f, vs.idx), "The %s set of %s is already defined (records[%d]): one set per name and type.", vs.set.Type, vs.set.Owner, j)
			continue
		}
		oi.types[vs.set.Type] = vs.idx
	}
	sort.Strings(order)
	for _, o := range order {
		oi := owners[o]
		if j, ok := oi.types["CNAME"]; ok && len(oi.types) > 1 {
			c.err(fmt.Sprintf("%s.records[%d]", f, j), "%s has a CNAME and other records: a CNAME stands alone.", o)
		}
	}
	if !hasType(sets, "@", "NS") && !c.pairNS(z) {
		c.err(f+".records", "The zone needs NS records at its apex (\"@\").")
	}
	// Delegations: owners below the apex with NS records.
	var cuts []string
	for _, o := range order {
		if o != "@" && hasType(sets, o, "NS") {
			cuts = append(cuts, o)
		}
	}
	under := func(o string) string {
		for _, cut := range cuts {
			if o != cut && strings.HasSuffix(o, "."+cut) {
				return cut
			}
		}
		return ""
	}
	addr := func(name string) bool {
		if !inZone(name, z.Name) {
			return true
		}
		o := strings.ToLower(relName(name, z.Name))
		return hasType(sets, o, "A") || hasType(sets, o, "AAAA")
	}
	isCNAME := func(name string) bool {
		return inZone(name, z.Name) && hasType(sets, strings.ToLower(relName(name, z.Name)), "CNAME")
	}
	for _, vs := range sets {
		s := vs.set
		sf := fmt.Sprintf("%s.records[%d]", f, vs.idx)
		o := strings.ToLower(s.Owner)
		if cut := under(o); cut != "" && s.Type != "A" && s.Type != "AAAA" {
			c.warn(sf+".owner", "%s lies below the delegation %s: BIND does not serve it.", s.Owner, cut)
		}
		if s.Type == "DS" && o != "@" && !hasType(sets, o, "NS") {
			c.err(sf+".type", "DS records sit at a delegation: %s has no NS records.", s.Owner)
		}
		for k, d := range s.Data {
			t := rdataTarget(s.Type, d)
			if t == "" || t == "." {
				continue
			}
			df := fmt.Sprintf("%s.data[%d]", sf, k)
			switch s.Type {
			case "NS":
				if !addr(t) && !(c.pairNS(z) && c.isPairName(t)) {
					c.err(df, "The name server %s is inside the zone but has no A or AAAA record (glue).", t)
				}
				if isCNAME(t) {
					c.err(df, "The name server %s is a CNAME: NS records point at a name with addresses.", t)
				}
			case "MX":
				if isCNAME(t) {
					c.err(df, "The mail exchange %s is a CNAME: MX records point at a name with addresses.", t)
				}
			case "SRV":
				if isCNAME(t) {
					c.warn(df, "The target %s is a CNAME: SRV targets should have addresses (RFC 2782).", t)
				}
			}
		}
	}
}

func hasType(sets []visible, owner, typ string) bool {
	for _, vs := range sets {
		if vs.set.Type == typ && strings.ToLower(vs.set.Owner) == owner {
			return true
		}
	}
	return false
}

func capital(s string) string {
	if s == "" {
		return s
	}
	return strings.ToUpper(s[:1]) + s[1:]
}
