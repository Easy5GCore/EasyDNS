package dnsplan

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"net/netip"
	"sort"
	"strconv"
	"strings"
	"time"
)

// RenderInput is what the renderer takes besides the plan.
type RenderInput struct {
	// Secrets resolves the TSIG secrets for keys.conf.
	Secrets SecretResolver
	// Prior is the deployed state of each zone file, by path: its SOA
	// serial and content hash. A zone keeps its serial while its content
	// is unchanged.
	Prior map[string]ZoneState
	// Floor is, by path, the highest serial any deployment wrote to the
	// file, one that was put back included: a bumped serial exceeds it, so
	// a secondary that saw it still transfers the next change.
	Floor map[string]uint32
	// Now dates new serials (YYYYMMDDnn); zero = the current time.
	Now time.Time
	// Node is the node rendering: the zero value is a standalone server.
	// Both nodes of a pair render the same plan, Prior and Floor (the
	// serial state is replicated), each with its own Node.
	Node Node
}

// ZoneState is the deployed state of a zone file.
type ZoneState struct {
	Serial uint32 `json:"serial"`
	// Hash is "sha256:<hex>" of the file rendered with serial 0.
	Hash string `json:"hash"`
}

// ZoneFile is a rendered zone file.
type ZoneFile struct {
	Zone   string `json:"zone"`
	View   string `json:"view,omitempty"`
	Path   string `json:"path"`
	Serial uint32 `json:"serial"`
	Hash   string `json:"hash"`
	// Changed is set when the content differs from Prior (or there was
	// none): the serial was bumped.
	Changed bool `json:"changed"`
}

// State is the zone file's state to keep for the next rendering.
func (z ZoneFile) State() ZoneState { return ZoneState{Serial: z.Serial, Hash: z.Hash} }

// Output is a rendering: the content of every file EasyDNS renders, by
// path, and the zone files' serials.
type Output struct {
	Files map[string]string `json:"files"`
	Zones []ZoneFile        `json:"zones"`
	// Secondaries are the zones a standby node of a pair holds as
	// secondaries of the active (its signed and dynamic zones): nothing
	// is rendered for them; named transfers them over the HA link into
	// Path (StandbyDir). Serial and Hash are unset.
	Secondaries []ZoneFile `json:"secondaries,omitempty"`
}

// Render renders the plan into BIND's files: named.conf.options,
// easydns/keys.conf, easydns/policies.conf, named.conf.local,
// named.conf.root-hints and one zone file per primary (and redirect) zone
// and view, as in.Node holds them. The output is deterministic for a
// plan, input and date. A plan with validation errors (ValidateNode) is
// refused, as is an invalid node. Secrets appear in keys.conf only.
func Render(p Plan, in RenderInput) (*Output, error) {
	if err := in.Node.Check(); err != nil {
		return nil, fmt.Errorf("the HA node: %w", err)
	}
	if ps := ValidateNode(p, nil, in.Node); HasErrors(ps) {
		var msgs []string
		for _, pr := range ps {
			if pr.Severity == SeverityError {
				msgs = append(msgs, pr.Field+": "+pr.Message)
			}
		}
		if len(msgs) > 3 {
			msgs = append(msgs[:3], fmt.Sprintf("and %d more", len(msgs)-3))
		}
		return nil, errors.New("the plan has errors: " + strings.Join(msgs, "; "))
	}
	now := in.Now
	if now.IsZero() {
		now = time.Now()
	}
	p = localize(p, in.Node)
	keys, err := renderKeys(&p, in.Secrets)
	if err != nil {
		return nil, err
	}
	out := &Output{Files: map[string]string{
		OptionsPath:   renderOptions(&p),
		KeysPath:      keys,
		PoliciesPath:  renderPolicies(&p),
		LocalPath:     renderLocal(&p, &in.Node),
		RootHintsPath: renderRootHints(&p),
	}}
	for _, z := range sortedZones(&p) {
		if z.hold == holdStandby {
			for _, inst := range zoneInstances(&p, z) {
				if inst.define {
					out.Secondaries = append(out.Secondaries, ZoneFile{Zone: z.Name, View: inst.view, Path: inst.path})
				}
			}
			continue
		}
		if !hasSource(z) {
			continue
		}
		for _, inst := range zoneInstances(&p, z) {
			if !inst.define {
				continue
			}
			sets := viewSets(z, inst.view)
			render := func(serial uint32) string { return renderZoneFile(z, inst.view, sets, serial) }
			prior, ok := in.Prior[inst.path]
			if !ok {
				// A new file of a zone served before (a view added, a shared
				// zone split for host-local records): continue from the
				// zone's highest deployed serial, never below it.
				prior.Serial, ok = zoneFloor(in.Prior, z.Name)
			}
			zf := settle(render, prior, ok, in.Floor[inst.path], now)
			zf.Zone, zf.View, zf.Path = z.Name, inst.view, inst.path
			out.Files[inst.path] = render(zf.Serial)
			out.Zones = append(out.Zones, zf)
		}
	}
	sort.Slice(out.Zones, func(i, j int) bool { return out.Zones[i].Path < out.Zones[j].Path })
	sort.Slice(out.Secondaries, func(i, j int) bool { return out.Secondaries[i].Path < out.Secondaries[j].Path })
	return out, nil
}

// zoneFloor is the highest prior serial of any file of zone: its own
// file, with or without a view suffix.
func zoneFloor(prior map[string]ZoneState, zone string) (uint32, bool) {
	names := []string{zoneFileName(zone, "")}
	if zone == "." {
		names = append(names, zoneFileName("root-redirect", ""))
	}
	var max uint32
	found := false
	for path, st := range prior {
		base := path[strings.LastIndex(path, "/")+1:]
		for _, name := range names {
			rest, ok := strings.CutPrefix(base, name)
			if ok && (rest == "" || (strings.HasPrefix(rest, ".") && reViewName.MatchString(rest[1:]))) && (!found || st.Serial > max) {
				max, found = st.Serial, true
			}
		}
	}
	return max, found
}

// settle gives a zone its serial: the prior one while the content (hashed
// with serial 0) is unchanged, else a newer YYYYMMDDnn, always increasing
// (above floor too).
func settle(render func(uint32) string, prior ZoneState, havePrior bool, floor uint32, now time.Time) ZoneFile {
	sum := sha256.Sum256([]byte(render(0)))
	hash := "sha256:" + hex.EncodeToString(sum[:])
	if havePrior && prior.Hash == hash && prior.Serial != 0 {
		return ZoneFile{Serial: prior.Serial, Hash: hash}
	}
	prev := prior.Serial
	if floor != 0 && (!havePrior || int32(floor-prev) > 0) {
		prev, havePrior = floor, true
	}
	return ZoneFile{Serial: NextSerial(prev, havePrior, now), Hash: hash, Changed: true}
}

// NextSerial is the serial after prev: YYYYMMDD01 of today (UTC), or prev
// + 1 when that is larger, wrapping past 2^32-1 to 1 (RFC 1982).
func NextSerial(prev uint32, havePrev bool, now time.Time) uint32 {
	base, _ := strconv.ParseUint(now.UTC().Format("20060102")+"01", 10, 64)
	if havePrev && uint64(prev)+1 > base {
		base = uint64(prev) + 1
	}
	if base > 4294967295 {
		base = 1
	}
	return uint32(base)
}

// renderZoneFile renders one zone file in canonical form: fully qualified
// owners in DNSSEC canonical order (RFC 4034 §6.1), SOA first, then NS,
// then by type code, one record per line with its TTL.
func renderZoneFile(z *Zone, view string, sets []visible, serial uint32) string {
	var b strings.Builder
	what := "primary zone"
	if z.Type == ZoneRedirect {
		what = "redirect zone (answers instead of NXDOMAIN)"
	}
	in := ""
	if view != "" {
		in = " in view " + view
	}
	fmt.Fprintf(&b, "; Zone %s%s: %s.\n", z.Name, in, what)
	b.WriteString("; Managed by EasyDNS: rendered from the DNS plan. Edit the records in EasyDNS:\n; the next DNS deployment replaces changes made to this file.\n")
	ttl := z.DefaultTTL
	if ttl == 0 {
		ttl = DefaultZoneTTL
	}
	fmt.Fprintf(&b, "$TTL %d\n", ttl)
	apex := absName("@", z.Name)
	s := z.SOA
	rr := func(owner string, ttl uint32, typ, data string) {
		fmt.Fprintf(&b, "%-39s %-7d IN %-6s %s\n", owner, ttl, typ, data)
	}
	rr(apex, ttl, "SOA", fmt.Sprintf("%s %s %d %d %d %d %d", s.MName, s.RName, serial, s.Refresh, s.Retry, s.Expire, s.Minimum))
	type line struct {
		owner, typ, data string
		ttl              uint32
		sortKey          string
	}
	var lines []line
	for _, vs := range sets {
		set := vs.set
		t := ttl
		if set.TTL != nil {
			t = *set.TTL
		}
		owner := absName(set.Owner, z.Name)
		for _, d := range set.Data {
			lines = append(lines, line{owner: owner, typ: set.Type, data: joinTokens(d), ttl: t, sortKey: rdataSortKey(set.Type, d)})
		}
	}
	sort.SliceStable(lines, func(i, j int) bool {
		a, c := lines[i], lines[j]
		if !strings.EqualFold(a.owner, c.owner) {
			return canonLess(a.owner, c.owner)
		}
		if ra, rc := typeRank(a.typ), typeRank(c.typ); ra != rc {
			return ra < rc
		}
		return a.sortKey < c.sortKey
	})
	for _, l := range lines {
		rr(l.owner, l.ttl, l.typ, l.data)
	}
	return b.String()
}

// typeRank orders types in a zone file: SOA, NS, then by type code.
func typeRank(t string) int {
	switch t {
	case "SOA":
		return -2
	case "NS":
		return -1
	}
	return typeCode[t]
}

// rdataSortKey orders the records of a set: addresses by value, other
// data by their comparable form.
func rdataSortKey(typ, data string) string {
	if typ == "A" || typ == "AAAA" {
		if a, err := netip.ParseAddr(strings.TrimSpace(data)); err == nil {
			b := a.As16()
			return hex.EncodeToString(b[:])
		}
	}
	return normRData(typ, data)
}

// joinTokens writes rdata with single spaces between its tokens.
func joinTokens(d string) string {
	ts, err := tokenize(d)
	if err != nil {
		return strings.TrimSpace(d)
	}
	f := make([]string, len(ts))
	for i, t := range ts {
		f[i] = t.text
	}
	return strings.Join(f, " ")
}

// canonLess orders fully qualified names as DNSSEC does (RFC 4034 §6.1):
// by labels from the right, case-insensitively, a name before the names
// below it.
func canonLess(a, b string) bool {
	la := labelsRev(a)
	lb := labelsRev(b)
	for i := 0; i < len(la) && i < len(lb); i++ {
		if la[i] != lb[i] {
			return la[i] < lb[i]
		}
	}
	return len(la) < len(lb)
}

func labelsRev(n string) []string {
	n = strings.ToLower(strings.TrimSuffix(n, "."))
	if n == "" {
		return nil
	}
	ls := strings.Split(n, ".")
	for i, j := 0, len(ls)-1; i < j; i, j = i+1, j-1 {
		ls[i], ls[j] = ls[j], ls[i]
	}
	return ls
}
