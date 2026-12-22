package dnsplan

import (
	"regexp"
	"slices"
	"strings"
)

// Files and directories EasyDNS renders (architecture §2).
const (
	OptionsPath   = "/etc/bind/named.conf.options"
	LocalPath     = "/etc/bind/named.conf.local"
	KeysPath      = "/etc/bind/easydns/keys.conf"
	PoliciesPath  = "/etc/bind/easydns/policies.conf"
	RootHintsPath = "/etc/bind/named.conf.root-hints"
	// WorkDir is BIND's working directory (Ubuntu's stock "directory").
	WorkDir = "/var/cache/bind"
	// ZoneDir holds the primary zone sources; named writes .jnl and
	// .signed files beside them.
	ZoneDir = "/var/lib/bind/easydns/zones"
	// CacheDir holds secondary, stub and mirror data.
	CacheDir = "/var/cache/bind/easydns"
	// KeyDir is BIND's DNSSEC key-directory. Nothing from it is ever
	// returned through the API.
	KeyDir = "/var/lib/bind/easydns/keys"
	// DefaultZoneTTL is the TTL of a zone whose DefaultTTL is 0.
	DefaultZoneTTL = 3600
	// MaxTTL is the largest TTL (RFC 2181 §8).
	MaxTTL = 2147483647
)

// Dir is a directory the rendered files need.
type Dir struct {
	Path  string `json:"path"`
	Mode  uint32 `json:"mode"`
	User  string `json:"user"`
	Group string `json:"group"`
}

// Directories are the directories the deployment creates before writing
// the rendered files (AppArmor: /etc/bind read-only for named,
// /var/lib/bind and /var/cache/bind writable).
var Directories = []Dir{
	{Path: "/etc/bind/easydns", Mode: 0o755, User: "root", Group: "bind"},
	{Path: ZoneDir, Mode: 0o775, User: "root", Group: "bind"},
	{Path: KeyDir, Mode: 0o750, User: "bind", Group: "bind"},
	{Path: CacheDir, Mode: 0o775, User: "root", Group: "bind"},
	{Path: StandbyDir, Mode: 0o775, User: "root", Group: "bind"},
}

// FileMode is the mode of a rendered file: keys.conf is root:bind 0640,
// everything else 0644.
func FileMode(path string) uint32 {
	if path == KeysPath {
		return 0o640
	}
	return 0o644
}

// IsSecretFile reports whether a rendered file holds secret material
// (keys.conf): it is written, never shown, diffed or kept in history.
func IsSecretFile(path string) bool { return path == KeysPath }

var (
	reZoneLabel = regexp.MustCompile(`^[a-z0-9_-]{1,63}$`)
	reLabel     = regexp.MustCompile(`^[A-Za-z0-9_-]{1,63}$`)
	reHostLabel = regexp.MustCompile(`^[A-Za-z0-9]([A-Za-z0-9-]{0,61}[A-Za-z0-9])?$`)
	reViewName  = regexp.MustCompile(`^[a-z0-9][a-z0-9-]{0,62}$`)
	reACLName   = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9_-]{0,62}$`)
	reKeyName   = regexp.MustCompile(`^[a-z0-9]([a-z0-9._-]{0,251}[a-z0-9])?$`)
	reSecretRef = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._/-]{0,127}$`)
	reService   = regexp.MustCompile(`^[a-z0-9][a-z0-9-]{0,31}$`)
	reOptName   = regexp.MustCompile(`^[a-z0-9][a-z0-9-]{0,63}$`)
)

// zoneNameProblem says what is wrong with a zone name, or "".
func zoneNameProblem(n string) string {
	if n == "." {
		return ""
	}
	if n == "" {
		return "a zone needs a name"
	}
	if strings.HasSuffix(n, ".") {
		return "zone names are written without the trailing dot"
	}
	if len(n) > 253 {
		return "longer than 253 characters"
	}
	for _, l := range strings.Split(n, ".") {
		if !reZoneLabel.MatchString(l) {
			return "labels are 1 to 63 characters of a-z, 0-9, hyphen and underscore (lower case)"
		}
	}
	return ""
}

// ownerProblem says what is wrong with a relative owner name, or "".
func ownerProblem(o, zone string) string {
	if o == "@" {
		return ""
	}
	if o == "" {
		return `an owner is needed ("@" for the zone's apex)`
	}
	if strings.HasSuffix(o, ".") {
		return `owners are relative to the zone ("www", "@" for the apex), without a trailing dot`
	}
	if len(absName(o, zone)) > 254 {
		return "the full name is longer than 253 characters"
	}
	for i, l := range strings.Split(o, ".") {
		if l == "*" && i == 0 {
			continue
		}
		if !reLabel.MatchString(l) {
			return "labels are 1 to 63 characters of letters, digits, hyphen and underscore (a leading \"*\" for a wildcard)"
		}
	}
	return ""
}

// fqdnProblem says what is wrong with a fully qualified name in rdata, or "".
func fqdnProblem(n string) string {
	if n == "." {
		return ""
	}
	if !strings.HasSuffix(n, ".") {
		return "names in record data are fully qualified, ending with a dot"
	}
	t := strings.TrimSuffix(n, ".")
	if len(t) > 253 {
		return "longer than 253 characters"
	}
	for _, l := range strings.Split(t, ".") {
		if !reLabel.MatchString(l) {
			return "labels are 1 to 63 characters of letters, digits, hyphen and underscore"
		}
	}
	return ""
}

// isHostname reports whether an absolute or relative name is a host name
// (RFC 952/1123 letters, digits and hyphens), as BIND's check-names wants
// for A, AAAA and MX owners and for NS, MX and SRV targets. A leading "*"
// label is accepted when wildcard is set.
func isHostname(n string, wildcard bool) bool {
	n = strings.TrimSuffix(n, ".")
	if n == "" || n == "@" {
		return true
	}
	for i, l := range strings.Split(n, ".") {
		if wildcard && i == 0 && l == "*" {
			continue
		}
		if !reHostLabel.MatchString(l) {
			return false
		}
	}
	return true
}

// absName is the fully qualified form (with the trailing dot) of a
// relative owner in zone.
func absName(owner, zone string) string {
	z := zone + "."
	if zone == "." {
		z = "."
	}
	if owner == "@" || owner == "" {
		return z
	}
	if zone == "." {
		return owner + "."
	}
	return owner + "." + z
}

// inZone reports whether the fully qualified name lies at or below zone.
func inZone(name, zone string) bool {
	name = strings.ToLower(name)
	if zone == "." {
		return strings.HasSuffix(name, ".")
	}
	z := zone + "."
	return name == z || strings.HasSuffix(name, "."+z)
}

// relName is the owner of a fully qualified name in zone ("@" at the apex).
func relName(name, zone string) string {
	if strings.EqualFold(name, absName("@", zone)) {
		return "@"
	}
	if zone == "." {
		return strings.TrimSuffix(name, ".")
	}
	return name[:len(name)-len(zone)-2]
}

// zoneFileName is "db.<zone>[.<view>]" ("root" for the root zone).
func zoneFileName(zone, view string) string {
	n := zone
	if zone == "." {
		n = "root"
	}
	if view != "" {
		n += "." + view
	}
	return "db." + n
}

// zoneFilePath is where a zone's data lives: primary sources (and redirect
// zones with records) in ZoneDir, transferred data in CacheDir, "" for
// zones without data (forward, static-stub).
func zoneFilePath(z *Zone, view string) string {
	switch z.Type {
	case ZonePrimary:
		if z.hold == holdStandby {
			return StandbyDir + "/" + zoneFileName(z.Name, view)
		}
		return ZoneDir + "/" + zoneFileName(z.Name, view)
	case ZoneRedirect:
		n := zoneFileName("root-redirect", view)
		if len(z.Primaries) == 0 {
			return ZoneDir + "/" + n
		}
		return CacheDir + "/" + n
	case ZoneSecondary, ZoneStub, ZoneMirror:
		return CacheDir + "/" + zoneFileName(z.Name, view)
	}
	return ""
}

// hasSource reports whether the zone's data is rendered from the plan (a
// standby node's copy of a single-writer zone is transferred instead).
func hasSource(z *Zone) bool {
	return (z.Type == ZonePrimary && z.hold != holdStandby) || (z.Type == ZoneRedirect && len(z.Primaries) == 0)
}

// instance is one zone statement: a zone in one view (or without views).
type instance struct {
	view   string
	path   string // the zone's data file ("" for forward and static-stub zones)
	define bool   // false: in-view reference to inView
	inView string
}

// zoneInstances are the zone statements of z: one without views; with
// views, a definition in the zone's first view (plan order) and in-view
// references in the others, or a definition (and file) per view when the
// zone has host-local sets.
func zoneInstances(p *Plan, z *Zone) []instance {
	if len(p.Views) == 0 {
		return []instance{{path: zoneFilePath(z, ""), define: true}}
	}
	var vs []string
	for _, v := range p.Views {
		if slices.Contains(z.Views, v.Name) && !slices.Contains(vs, v.Name) {
			vs = append(vs, v.Name)
		}
	}
	split := slices.ContainsFunc(z.Records, func(s RRSet) bool { return s.Scope == ScopeHostLocal })
	var out []instance
	for i, v := range vs {
		if i == 0 || split {
			out = append(out, instance{view: v, path: zoneFilePath(z, v), define: true})
		} else {
			out = append(out, instance{view: v, path: zoneFilePath(z, vs[0]), inView: vs[0]})
		}
	}
	return out
}
