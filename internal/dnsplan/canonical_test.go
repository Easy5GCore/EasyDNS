package dnsplan

import (
	"os"
	"strings"
	"testing"
)

// testdata/canonical/example.net.txt is named-compilezone -s full output
// (status lines included) for a public-safe zone.
func TestParseCanonical(t *testing.T) {
	b, err := os.ReadFile("testdata/canonical/example.net.txt")
	if err != nil {
		t.Fatal(err)
	}
	c, err := ParseCanonical("example.net", string(b))
	if err != nil {
		t.Fatal(err)
	}
	wantSOA := SOA{MName: "ns1.example.net.", RName: "hostmaster.example.net.", Refresh: 3600, Retry: 900, Expire: 604800, Minimum: 300}
	if c.SOA == nil || *c.SOA != wantSOA || c.Serial != 2026010103 || c.SOATTL != 3600 {
		t.Fatalf("SOA %+v serial %d ttl %d", c.SOA, c.Serial, c.SOATTL)
	}
	got := map[string]RRSet{}
	for _, s := range c.Sets {
		got[s.Owner+" "+s.Type] = s
		if s.Origin.Kind != OriginImported || s.TTL == nil {
			t.Errorf("%s %s: origin %+v ttl %v", s.Owner, s.Type, s.Origin, s.TTL)
		}
	}
	want := map[string][]string{
		"@ NS":               {"ns1.example.net.", "ns2.example.org."},
		"@ TXT":              {`"v=spf1 -all" "second string"`, `"semi;colon \"quoted\""`},
		"@ DNSKEY":           {"257 3 13 GojIhhXUN/u4v54ZQqGSnyhWJwaubCvTmeexv7bR6edb krSqQpF64cYbcB7wNcP+e+MAnLr+Wi9xMWyQLc8NAA=="},
		"@ CAA":              {`0 issue "ca.example.net"`},
		"@ MX":               {"10 mail.example.net."},
		"* A":                {"192.0.2.9"},
		"_sip._udp SRV":      {"10 60 5060 sip.example.net."},
		"enum NAPTR":         {`100 10 "u" "E2U+sip" "!^.*$!sip:info@example.net!" .`},
		"mail A":             {"192.0.2.25", "192.0.2.26"},
		"ns1 A":              {"192.0.2.1"},
		"ns1 AAAA":           {"2001:db8::1"},
		"sub NS":             {"ns.sub.example.net."},
		"sub DS":             {"12345 13 2 0123456789ABCDEF0123456789ABCDEF0123456789ABCDEF01234567 89ABCDEF"},
		"ns.sub A":           {"192.0.2.53"},
		"www CNAME":          {"ns1.example.net."},
		"_443._tcp.www TLSA": {"3 1 1 0123456789ABCDEF0123456789ABCDEF0123456789ABCDEF01234567 89ABCDEF"},
	}
	if len(got) != len(want) {
		t.Errorf("%d sets, want %d", len(got), len(want))
	}
	for k, data := range want {
		s, ok := got[k]
		if !ok {
			t.Errorf("no %s set", k)
			continue
		}
		if strings.Join(s.Data, "|") != strings.Join(data, "|") {
			t.Errorf("%s: %q, want %q", k, s.Data, data)
		}
		for _, d := range s.Data {
			if err := CheckRData(s.Type, d); err != nil {
				t.Errorf("%s %q: %v", k, d, err)
			}
		}
	}
	if *got["* A"].TTL != 300 {
		t.Errorf("wildcard TTL %d", *got["* A"].TTL)
	}
	if len(c.Unsupported) != 2 || c.Unsupported[0].Type != "RRSIG" || c.Unsupported[1].Type != "HINFO" || c.Unsupported[1].Owner != "host" {
		t.Errorf("unsupported %+v", c.Unsupported)
	}
}

func TestParseCanonicalRefuses(t *testing.T) {
	soa := "example.net. 3600 IN SOA ns1.example.net. hostmaster.example.net. 1 3600 900 604800 300\n"
	cases := []struct{ name, text, msg string }{
		{"outside the zone", "www.example.org. 3600 IN A 192.0.2.1\n", "outside zone"},
		{"relative owner", "www 3600 IN A 192.0.2.1\n", "not fully qualified"},
		{"no owner", "\t3600 IN A 192.0.2.1\n", "no owner"},
		{"class", "www.example.net. 3600 CH TXT \"x\"\n", "only IN"},
		{"ttl", "www.example.net. 1h IN A 192.0.2.1\n", "TTL"},
		{"second SOA", soa + soa, "second SOA"},
		{"SOA below apex", "x.example.net. 3600 IN SOA ns1.example.net. h.example.net. 1 2 3 4 5\n", "below the apex"},
		{"directive", "$ORIGIN example.net.\n", "not canonical"},
		{"short", "www.example.net. 3600 IN\n", "expected"},
		{"open quote", "www.example.net. 3600 IN TXT \"open\n", "not closed"},
	}
	for _, c := range cases {
		_, err := ParseCanonical("example.net", c.text)
		if err == nil || !strings.Contains(err.Error(), c.msg) {
			t.Errorf("%s: err = %v, want %q", c.name, err, c.msg)
		}
	}
	if _, err := ParseCanonical("example.net.", ""); err == nil {
		t.Error("a zone name with a trailing dot is refused")
	}
}

func TestParseCanonicalRoot(t *testing.T) {
	c, err := ParseCanonical(".", ". 86400 IN NS a.root-servers.example.\nexample. 3600 IN NS ns.example.\n")
	if err != nil {
		t.Fatal(err)
	}
	if len(c.Sets) != 2 || c.Sets[0].Owner != "@" || c.Sets[1].Owner != "example" {
		t.Errorf("sets %+v", c.Sets)
	}
}
