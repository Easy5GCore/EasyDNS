package dnsplan

import (
	"encoding/base64"
	"errors"
	"fmt"
	"net/netip"
	"slices"
	"sort"
	"strconv"
	"strings"
)

// managed heads every rendered named.conf file.
const managed = "// Managed by EasyDNS: rendered from the DNS plan. Your edits are kept: the next\n// DNS deployment merges them into its new rendering.\n"

// confWriter writes indented named.conf statements.
type confWriter struct {
	b     strings.Builder
	depth int
}

func (w *confWriter) line(format string, a ...any) {
	w.b.WriteString(strings.Repeat("\t", w.depth))
	fmt.Fprintf(&w.b, format, a...)
	w.b.WriteByte('\n')
}

func (w *confWriter) open(format string, a ...any) {
	w.line(format+" {", a...)
	w.depth++
}

func (w *confWriter) close() {
	w.depth--
	w.line("};")
}

func (w *confWriter) blank() { w.b.WriteByte('\n') }

func q(s string) string { return `"` + s + `"` }

// amlText renders an address match list: { a; !b; key "k"; }.
func amlText(list []string) string {
	if len(list) == 0 {
		return "{ none; }"
	}
	var b strings.Builder
	b.WriteString("{ ")
	for _, e := range list {
		b.WriteString(amlElem(e))
		b.WriteString("; ")
	}
	b.WriteString("}")
	return b.String()
}

// amlElem renders one element: "!" kept, key names quoted.
func amlElem(e string) string {
	e = strings.TrimSpace(e)
	neg := ""
	if strings.HasPrefix(e, "!") {
		neg, e = "!", strings.TrimSpace(e[1:])
	}
	if k, ok := strings.CutPrefix(e, "key "); ok {
		e = "key " + q(strings.TrimSpace(k))
	}
	return neg + e
}

// remoteText renders one remote: 192.0.2.1 [port N] [key "k"].
func remoteText(r Remote) string {
	s := r.Address
	if r.Port != 0 {
		s += " port " + strconv.Itoa(r.Port)
	}
	if r.Key != "" {
		s += " key " + q(r.Key)
	}
	return s
}

func remotesText(rs []Remote) string {
	if len(rs) == 0 {
		return "{ }"
	}
	var b strings.Builder
	b.WriteString("{ ")
	for _, r := range rs {
		b.WriteString(remoteText(r))
		b.WriteString("; ")
	}
	b.WriteString("}")
	return b.String()
}

func writeOptions(w *confWriter, opts []Option) {
	for _, o := range opts {
		if strings.TrimSpace(o.Value) == "" {
			w.line("%s;", o.Name)
			continue
		}
		w.line("%s %s;", o.Name, strings.TrimSpace(o.Value))
	}
}

// renderOptions renders named.conf.options: the includes of keys.conf and
// policies.conf, the ACLs, the options block, logging, the statistics
// channel and the other top-level statements.
func renderOptions(p *Plan) string {
	s := &p.Server
	w := &confWriter{}
	w.line("// BIND options, ACLs, logging and the statistics channel.")
	w.b.WriteString(managed)
	w.blank()
	w.line("include %s;", q(KeysPath))
	w.line("include %s;", q(PoliciesPath))
	w.blank()
	for _, a := range s.ACLs {
		w.open("acl %s", q(a.Name))
		for _, e := range a.Elements {
			w.line("%s;", amlElem(e))
		}
		w.close()
		w.blank()
	}
	w.open("options")
	w.line("directory %s;", q(WorkDir))
	w.line("key-directory %s;", q(KeyDir))
	listen(w, s.Listeners)
	r := &s.Recursion
	if r.Enabled {
		w.line("recursion yes;")
		if len(r.AllowRecursion) > 0 {
			w.line("allow-recursion %s;", amlText(r.AllowRecursion))
		}
		if slices.ContainsFunc(s.Listeners, func(l Listener) bool { return l.Role == RoleAuth }) {
			var on []string
			for _, l := range s.Listeners {
				if l.Role != RoleAuth && !slices.Contains(on, l.Address) {
					on = append(on, l.Address)
				}
			}
			w.line("allow-recursion-on %s;", amlText(on))
			w.line("allow-query-cache-on %s;", amlText(on))
		}
		if r.Forward != "" {
			w.line("forward %s;", r.Forward)
		}
		if len(r.Forwarders) > 0 {
			w.line("forwarders %s;", remotesText(r.Forwarders))
		}
	} else {
		w.line("recursion no;")
	}
	if r.DNSSECValidation != "" {
		w.line("dnssec-validation %s;", r.DNSSECValidation)
	}
	if len(s.AllowQuery) > 0 {
		w.line("allow-query %s;", amlText(s.AllowQuery))
	}
	if len(s.AllowTransfer) > 0 {
		w.line("allow-transfer %s;", amlText(s.AllowTransfer))
	}
	if s.Notify != "" {
		w.line("notify %s;", s.Notify)
	}
	if len(s.AlsoNotify) > 0 {
		w.line("also-notify %s;", remotesText(s.AlsoNotify))
	}
	writeOptions(w, s.Extra)
	w.close()
	if lg := &s.Logging; len(lg.Channels)+len(lg.Categories) > 0 {
		w.blank()
		w.open("logging")
		for _, ch := range lg.Channels {
			w.open("channel %s", ch.Name)
			switch ch.Destination {
			case "file":
				f := "file " + q(ch.File)
				if ch.Versions > 0 {
					f += " versions " + strconv.Itoa(ch.Versions)
				}
				if ch.Size != "" {
					f += " size " + ch.Size
				}
				w.line("%s;", f)
			case "syslog":
				if ch.Facility != "" {
					w.line("syslog %s;", ch.Facility)
				} else {
					w.line("syslog;")
				}
			default:
				w.line("%s;", ch.Destination)
			}
			if ch.Severity != "" {
				w.line("severity %s;", ch.Severity)
			}
			for _, pr := range []struct {
				name string
				on   bool
			}{{"print-time", ch.PrintTime}, {"print-category", ch.PrintCategory}, {"print-severity", ch.PrintSeverity}} {
				if pr.on {
					w.line("%s yes;", pr.name)
				}
			}
			w.close()
		}
		for _, ct := range lg.Categories {
			w.line("category %s { %s; };", ct.Name, strings.Join(ct.Channels, "; "))
		}
		w.close()
	}
	if st := &s.Statistics; st.Enabled {
		w.blank()
		w.open("statistics-channels")
		l := fmt.Sprintf("inet %s port %d", st.Address, st.Port)
		if len(st.Allow) > 0 {
			l += " allow " + amlText(st.Allow)
		}
		w.line("%s;", l)
		w.close()
	}
	if len(s.Statements) > 0 {
		w.blank()
		writeOptions(w, s.Statements)
	}
	return w.b.String()
}

// listen renders listen-on and listen-on-v6 per port; a family without
// listeners gets "none" (BIND's default would be every address).
func listen(w *confWriter, ls []Listener) {
	for _, fam := range []struct {
		stmt string
		v4   bool
	}{{"listen-on", true}, {"listen-on-v6", false}} {
		byPort := map[int][]string{}
		for _, l := range ls {
			a, err := netip.ParseAddr(l.Address)
			if err != nil || a.Is4() != fam.v4 {
				continue
			}
			port := l.Port
			if port == 0 {
				port = 53
			}
			byPort[port] = append(byPort[port], l.Address)
		}
		if len(byPort) == 0 {
			w.line("%s { none; };", fam.stmt)
			continue
		}
		ports := make([]int, 0, len(byPort))
		for p := range byPort {
			ports = append(ports, p)
		}
		sort.Ints(ports)
		for _, p := range ports {
			w.line("%s port %d %s;", fam.stmt, p, amlText(byPort[p]))
		}
	}
}

// renderKeys renders keys.conf, resolving each key's secret. The secret
// appears nowhere else, errors included.
func renderKeys(p *Plan, sr SecretResolver) (string, error) {
	w := &confWriter{}
	w.line("// TSIG keys. Managed by EasyDNS: rendered from the DNS plan and the secret")
	w.line("// store (root:bind 0640). Never shown, diffed or kept in history.")
	if len(p.Server.Keys) > 0 && sr == nil {
		return "", errors.New("the plan has TSIG keys but no secret resolver was given")
	}
	for _, k := range p.Server.Keys {
		sec, err := sr.TSIGSecret(k.SecretRef)
		if err != nil {
			return "", fmt.Errorf("TSIG key %s: the secret %s is unavailable: %w", k.Name, k.SecretRef, err)
		}
		if b, err := base64.StdEncoding.DecodeString(sec); err != nil || len(b) == 0 {
			return "", fmt.Errorf("TSIG key %s: the secret stored under %s is not base64", k.Name, k.SecretRef)
		}
		w.blank()
		w.open("key %s", q(k.Name))
		w.line("algorithm %s;", k.Algorithm)
		w.line("secret %s;", q(sec))
		w.close()
	}
	return w.b.String(), nil
}

// renderPolicies renders policies.conf.
func renderPolicies(p *Plan) string {
	w := &confWriter{}
	w.line("// DNSSEC key and signing policies.")
	w.b.WriteString(managed)
	for _, d := range p.DNSSECPolicies {
		w.blank()
		w.open("dnssec-policy %s", q(d.Name))
		w.open("keys")
		for _, k := range d.Keys {
			life := k.Lifetime
			if life == "" {
				life = "unlimited"
			}
			alg := k.Algorithm
			if k.Bits != 0 {
				alg += " " + strconv.Itoa(k.Bits)
			}
			w.line("%s key-directory lifetime %s algorithm %s;", k.Role, life, alg)
		}
		w.close()
		if n := d.NSEC3; n != nil {
			w.line("nsec3param iterations %d optout %s salt-length %d;", n.Iterations, yesNo(n.OptOut), n.SaltLength)
		}
		for _, o := range []struct{ name, v string }{
			{"signatures-validity", d.SignaturesValidity}, {"signatures-validity-dnskey", d.SignaturesValidityDNSKEY},
			{"signatures-refresh", d.SignaturesRefresh}, {"signatures-jitter", d.SignaturesJitter},
			{"dnskey-ttl", d.DNSKEYTTL}, {"max-zone-ttl", d.MaxZoneTTL}, {"publish-safety", d.PublishSafety},
			{"retire-safety", d.RetireSafety}, {"purge-keys", d.PurgeKeys},
			{"zone-propagation-delay", d.ZonePropagationDelay}, {"parent-ds-ttl", d.ParentDSTTL},
			{"parent-propagation-delay", d.ParentPropagationDelay}, {"cdnskey", d.CDNSKEY},
			{"inline-signing", d.InlineSigning}, {"offline-ksk", d.OfflineKSK},
		} {
			if o.v != "" {
				w.line("%s %s;", o.name, o.v)
			}
		}
		if len(d.CDSDigestTypes) > 0 {
			w.line("cds-digest-types { %s; };", strings.Join(d.CDSDigestTypes, "; "))
		}
		w.close()
	}
	return w.b.String()
}

func yesNo(b bool) string {
	if b {
		return "yes"
	}
	return "no"
}

// stockRootHints is Ubuntu's named.conf.root-hints, which stock named.conf
// includes after named.conf.local.
const stockRootHints = `// prime the server with knowledge of the root servers
zone "." {
	type hint;
	file "/usr/share/dns/root.hints";
};
`

// renderRootHints keeps Ubuntu's root hints without views. With views it
// is empty: BIND refuses a zone outside the views once there are any, and
// recursive views use BIND's built-in root hints.
func renderRootHints(p *Plan) string {
	if len(p.Views) == 0 {
		return stockRootHints
	}
	return "// Root hints. Managed by EasyDNS: the plan has views, and BIND refuses a zone\n" +
		"// outside them, so the hint zone is left out; recursive views use BIND's\n" +
		"// built-in root hints. Without views this file is Ubuntu's again.\n"
}

// sortedZones are the plan's zones by name, redirect zones after the
// others of their name.
func sortedZones(p *Plan) []*Zone {
	out := make([]*Zone, len(p.Zones))
	for i := range p.Zones {
		out[i] = &p.Zones[i]
	}
	sort.SliceStable(out, func(i, j int) bool {
		if out[i].Name != out[j].Name {
			return canonLess(absName("@", out[i].Name), absName("@", out[j].Name))
		}
		return out[i].Type != ZoneRedirect && out[j].Type == ZoneRedirect
	})
	return out
}

// renderLocal renders named.conf.local: the zones, inside views when the
// plan has any, as node n holds them.
func renderLocal(p *Plan, n *Node) string {
	w := &confWriter{}
	w.line("// Zones and views.")
	w.b.WriteString(managed)
	zones := sortedZones(p)
	if len(p.Views) == 0 {
		for _, z := range zones {
			w.blank()
			writeZone(w, p, n, z, zoneInstances(p, z)[0])
		}
		return w.b.String()
	}
	for _, v := range p.Views {
		w.blank()
		w.open("view %s", q(v.Name))
		if len(v.MatchClients) > 0 {
			w.line("match-clients %s;", amlText(v.MatchClients))
		}
		if len(v.MatchDestinations) > 0 {
			w.line("match-destinations %s;", amlText(v.MatchDestinations))
		}
		if v.Recursion != "" {
			w.line("recursion %s;", v.Recursion)
		}
		writeOptions(w, v.Extra)
		for _, z := range zones {
			for _, in := range zoneInstances(p, z) {
				if in.view == v.Name {
					w.blank()
					writeZone(w, p, n, z, in)
				}
			}
		}
		w.close()
	}
	return w.b.String()
}

func writeZone(w *confWriter, p *Plan, n *Node, z *Zone, in instance) {
	w.open("zone %s", q(z.Name))
	defer w.close()
	if !in.define {
		w.line("in-view %s;", q(in.inView))
		return
	}
	if z.hold == holdStandby {
		writeStandby(w, p, n, z, in)
		return
	}
	w.line("type %s;", z.Type)
	if in.path != "" {
		w.line("file %s;", q(in.path))
	}
	if len(z.Primaries) > 0 {
		w.line("primaries %s;", remotesText(z.Primaries))
	}
	if z.Type == ZoneForward {
		if z.Forward != "" {
			w.line("forward %s;", z.Forward)
		}
		w.line("forwarders %s;", remotesText(z.Forwarders))
	}
	if len(z.ServerAddresses) > 0 {
		w.line("server-addresses { %s; };", strings.Join(z.ServerAddresses, "; "))
	}
	if len(z.ServerNames) > 0 {
		names := make([]string, len(z.ServerNames))
		for i, n := range z.ServerNames {
			names[i] = q(n)
		}
		w.line("server-names { %s; };", strings.Join(names, "; "))
	}
	if z.hold == holdActive {
		// The standby queries and transfers the zone with the internal key.
		key := n.keyName(in.view)
		if s, ok := pairACL(p, in.view, "allow-query", z.AllowQuery, p.Server.AllowQuery, key); ok {
			w.line("allow-query %s;", s)
		}
		s, ok := pairACL(p, in.view, "allow-transfer", z.AllowTransfer, p.Server.AllowTransfer, key)
		if !ok {
			s = amlText([]string{"key " + key})
		}
		w.line("allow-transfer %s;", s)
	} else {
		if len(z.AllowQuery) > 0 {
			w.line("allow-query %s;", amlText(z.AllowQuery))
		}
		if len(z.AllowTransfer) > 0 {
			w.line("allow-transfer %s;", amlText(z.AllowTransfer))
		}
	}
	if len(z.AllowUpdate) > 0 {
		w.line("allow-update %s;", amlText(z.AllowUpdate))
	}
	if z.hold == holdActive {
		writePairNotify(w, p, n, z, in.view)
	} else {
		if z.Notify != "" {
			w.line("notify %s;", z.Notify)
		}
		if len(z.AlsoNotify) > 0 {
			w.line("also-notify %s;", remotesText(z.AlsoNotify))
		}
	}
	if d := z.DNSSEC; d != nil {
		w.line("dnssec-policy %s;", q(d.Policy))
		if d.InlineSigning != "" {
			w.line("inline-signing %s;", d.InlineSigning)
		}
	}
	writeOptions(w, z.Extra)
}
