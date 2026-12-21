package dnsplan

import (
	"bufio"
	"fmt"
	"regexp"
	"strconv"
	"strings"
)

// Canonical is a zone read from canonical text.
type Canonical struct {
	// SOA and Serial come from the zone's SOA record (nil, 0 without one);
	// SOATTL is that record's TTL.
	SOA    *SOA   `json:"soa,omitempty"`
	Serial uint32 `json:"serial"`
	SOATTL uint32 `json:"soa_ttl"`
	// Sets are the record sets of the types the plan holds, in the order
	// their first record appears, with origin "imported" and explicit TTLs.
	Sets []RRSet `json:"sets"`
	// Unsupported are records of types the plan doesn't hold (RRSIG,
	// NSEC, HINFO, SVCB, ...): listed, never dropped silently.
	Unsupported []UnsupportedRecord `json:"unsupported,omitempty"`
}

// UnsupportedRecord is a record ParseCanonical can't represent.
type UnsupportedRecord struct {
	Line  int    `json:"line"`
	Owner string `json:"owner"`
	Type  string `json:"type"`
	Data  string `json:"data"`
}

var reCompileNoise = regexp.MustCompile(`^(zone \S+: .*|OK)$`)

// ParseCanonical reads the canonical text of zone, as
// `named-compilezone -s full -o - <zone> <file>` prints it: one record per
// line, "<fully qualified owner> <ttl> <class> <type> <rdata>". Comments,
// blank lines, $TTL and named-compilezone's own status lines are skipped.
// Owners come back relative to the zone ("@" at the apex) and rdata with
// its tokens separated by single spaces.
func ParseCanonical(zone, text string) (*Canonical, error) {
	if p := zoneNameProblem(zone); p != "" {
		return nil, fmt.Errorf("zone %q: %s", zone, p)
	}
	out := &Canonical{}
	index := map[string]int{}
	sc := bufio.NewScanner(strings.NewReader(text))
	sc.Buffer(make([]byte, 0, 64*1024), 1024*1024)
	n := 0
	for sc.Scan() {
		n++
		raw := strings.TrimRight(sc.Text(), "\r")
		line := strings.TrimSpace(raw)
		if line == "" || strings.HasPrefix(line, ";") || reCompileNoise.MatchString(line) {
			continue
		}
		if strings.HasPrefix(line, "$") {
			if strings.HasPrefix(line, "$TTL") {
				continue
			}
			return nil, fmt.Errorf("line %d: %s is not canonical text (named-compilezone -s full writes none)", n, strings.Fields(line)[0])
		}
		if raw[0] == ' ' || raw[0] == '\t' {
			return nil, fmt.Errorf("line %d: no owner: canonical text names the owner on every line", n)
		}
		ts, err := tokenize(line)
		if err != nil {
			return nil, fmt.Errorf("line %d: %v", n, err)
		}
		if len(ts) < 4 {
			return nil, fmt.Errorf("line %d: expected <owner> <ttl> <class> <type> <rdata>", n)
		}
		owner := ts[0].text
		if !strings.HasSuffix(owner, ".") {
			return nil, fmt.Errorf("line %d: owner %q is not fully qualified", n, owner)
		}
		if !inZone(owner, zone) {
			return nil, fmt.Errorf("line %d: %s is outside zone %s", n, owner, zone)
		}
		ttl, err := strconv.ParseUint(ts[1].text, 10, 32)
		if err != nil {
			return nil, fmt.Errorf("line %d: TTL %q is not a number of seconds", n, ts[1].text)
		}
		if !strings.EqualFold(ts[2].text, "IN") {
			return nil, fmt.Errorf("line %d: class %s: only IN zones are read", n, ts[2].text)
		}
		typ := strings.ToUpper(ts[3].text)
		f := make([]string, 0, len(ts)-4)
		for _, t := range ts[4:] {
			f = append(f, t.text)
		}
		data := strings.Join(f, " ")
		rel := relName(owner, zone)
		if typ == "SOA" {
			if rel != "@" {
				return nil, fmt.Errorf("line %d: an SOA record below the apex", n)
			}
			if out.SOA != nil {
				return nil, fmt.Errorf("line %d: a second SOA record", n)
			}
			if err := CheckRData("SOA", data); err != nil {
				return nil, fmt.Errorf("line %d: %v", n, err)
			}
			v := make([]uint32, 5)
			for i := range v {
				x, _ := strconv.ParseUint(f[2+i], 10, 32)
				v[i] = uint32(x)
			}
			out.SOA = &SOA{MName: f[0], RName: f[1], Refresh: v[1], Retry: v[2], Expire: v[3], Minimum: v[4]}
			out.Serial, out.SOATTL = v[0], uint32(ttl)
			continue
		}
		if !KnownType(typ) {
			out.Unsupported = append(out.Unsupported, UnsupportedRecord{Line: n, Owner: rel, Type: typ, Data: data})
			continue
		}
		key := strings.ToLower(rel) + " " + typ
		i, ok := index[key]
		if !ok {
			t := uint32(ttl)
			out.Sets = append(out.Sets, RRSet{Owner: rel, Type: typ, TTL: &t, Origin: Origin{Kind: OriginImported}})
			i = len(out.Sets) - 1
			index[key] = i
		}
		out.Sets[i].Data = append(out.Sets[i].Data, data)
	}
	if err := sc.Err(); err != nil {
		return nil, err
	}
	return out, nil
}
