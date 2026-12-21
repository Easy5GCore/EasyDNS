package dnsplan

import "testing"

func TestCheckRData(t *testing.T) {
	hex64 := "0123456789ABCDEF0123456789ABCDEF0123456789ABCDEF0123456789ABCDEF"
	cases := []struct {
		typ, data string
		ok        bool
	}{
		{"A", "192.0.2.1", true},
		{"A", "192.0.2.256", false},
		{"A", "2001:db8::1", false},
		{"A", "192.0.2.1 192.0.2.2", false},
		{"A", `"192.0.2.1"`, false},
		{"AAAA", "2001:db8::1", true},
		{"AAAA", "::ffff:192.0.2.1", true},
		{"AAAA", "192.0.2.1", false},
		{"AAAA", "fe80::1%eth0", false},
		{"CNAME", "www.example.net.", true},
		{"CNAME", "www.example.net", false},
		{"CNAME", "www..example.net.", false},
		{"PTR", "host.example.net.", true},
		{"NS", "ns1.example.net.", true},
		{"NS", "ns1.example.net. ns2.example.net.", false},
		{"MX", "10 mail.example.net.", true},
		{"MX", "0 .", true},
		{"MX", "70000 mail.example.net.", false},
		{"MX", "mail.example.net.", false},
		{"TXT", `"v=spf1 -all"`, true},
		{"TXT", `"one" "two"`, true},
		{"TXT", `unquoted`, true},
		{"TXT", `"semi;colon" "q\"uote" "back\\slash" "\233"`, true},
		{"TXT", `"not closed`, false},
		{"TXT", `bare;semicolon`, false},
		{"TXT", `"\999"`, false},
		{"TXT", `"` + repeat("x", 256) + `"`, false},
		{"TXT", `"` + repeat("x", 255) + `"`, true},
		{"TXT", "( \"multi\" )", false},
		{"SRV", "10 60 5060 sip.example.net.", true},
		{"SRV", "0 0 0 .", true},
		{"SRV", "10 60 sip.example.net.", false},
		{"SRV", "10 60 99999 sip.example.net.", false},
		{"NAPTR", `10 50 "s" "SIP+D2U" "" _sip._udp.example.net.`, true},
		{"NAPTR", `100 10 "u" "E2U+sip" "!^.*$!sip:info@example.net!" .`, true},
		{"NAPTR", `100 10 "u" "E2U+sip" "!^.*$!sip:info@example.net!" sip.example.net.`, false},
		{"NAPTR", `10 50 "s+" "SIP+D2U" "" _sip._udp.example.net.`, false},
		{"NAPTR", `10 50 "s" "SIP+D2U" _sip._udp.example.net.`, false},
		{"SOA", "ns1.example.net. hostmaster.example.net. 1 3600 900 604800 300", true},
		{"SOA", "ns1.example.net. hostmaster.example.net. 1 3600 900 604800", false},
		{"CAA", `0 issue "ca.example.net"`, true},
		{"CAA", `128 iodef "mailto:security@example.net"`, true},
		{"CAA", `256 issue "ca.example.net"`, false},
		{"CAA", `0 is-sue "ca.example.net"`, false},
		{"TLSA", "3 1 1 " + hex64, true},
		{"TLSA", "3 1 1 " + hex64[:32] + " " + hex64[32:], true},
		{"TLSA", "3 1 1 " + hex64[:40], false},
		{"TLSA", "4 1 1 " + hex64, false},
		{"TLSA", "3 1 0 ABCD", true},
		{"TLSA", "3 1 0 XYZ0", false},
		{"DS", "12345 13 2 " + hex64, true},
		{"DS", "12345 13 1 " + hex64, false},
		{"DS", "70000 13 2 " + hex64, false},
		{"DNSKEY", "257 3 13 GojIhhXUN/u4v54ZQqGSnyhWJwaubCvTmeexv7bR6edbkrSqQpF64cYbcB7wNcP+e+MAnLr+Wi9xMWyQLc8NAA==", true},
		{"DNSKEY", "257 3 13 GojIhhXUN/u4v54ZQqGSnyhWJwaubCvTmeexv7bR6edb krSqQpF64cYbcB7wNcP+e+MAnLr+Wi9xMWyQLc8NAA==", true},
		{"DNSKEY", "257 2 13 GojIhhXUN/u4v54ZQqGSnyhWJwaubCvTmeexv7bR6edbkrSqQpF64cYbcB7wNcP+e+MAnLr+Wi9xMWyQLc8NAA==", false},
		{"DNSKEY", "257 3 13 not-base64!", false},
		{"HINFO", `"cpu" "os"`, false},
		{"A", "", false},
	}
	for _, c := range cases {
		err := CheckRData(c.typ, c.data)
		if (err == nil) != c.ok {
			t.Errorf("CheckRData(%s, %q) = %v, want ok=%v", c.typ, c.data, err, c.ok)
		}
	}
}

func repeat(s string, n int) string {
	b := make([]byte, 0, len(s)*n)
	for i := 0; i < n; i++ {
		b = append(b, s...)
	}
	return string(b)
}

func TestNormRData(t *testing.T) {
	cases := []struct{ typ, a, b string }{
		{"AAAA", "2001:DB8:0:0::1", "2001:db8::1"},
		{"CNAME", "WWW.Example.NET.", "www.example.net."},
		{"MX", "10   Mail.example.net.", "10 mail.example.net."},
		{"DS", "1 13 2 abcd EF01", "1 13 2 ABCDEF01"},
		{"DNSKEY", "257 3 13 AbCd EfGh", "257 3 13 AbCdEfGh"},
		{"TXT", `"a"   "b"`, `"a" "b"`},
	}
	for _, c := range cases {
		if x, y := normRData(c.typ, c.a), normRData(c.typ, c.b); x != y {
			t.Errorf("%s: %q and %q normalise to %q and %q", c.typ, c.a, c.b, x, y)
		}
	}
	if normRData("TXT", `"A"`) == normRData("TXT", `"a"`) {
		t.Error("TXT data is case-sensitive")
	}
}
