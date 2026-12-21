package agent

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Easy5GCore/EasyDNS/internal/agentapi"
	"github.com/Easy5GCore/EasyDNS/internal/dnsplan"
)

const digSOA = `- type: MESSAGE
  message:
    type: RECURSIVE_RESPONSE
    query_time: !!timestamp 2026-12-21T22:40:37.315Z
    response_time: !!timestamp 2026-12-21T22:40:37.318Z
    message_size: 119b
    socket_family: INET
    socket_protocol: UDP
    response_address: "127.0.0.1"
    response_port: 53
    query_address: "0.0.0.0"
    query_port: 0
    response_message_data:
      opcode: QUERY
      status: NOERROR
      id: 47594
      flags: qr aa rd ra
      QUESTION: 1
      ANSWER: 1
      AUTHORITY: 0
      ADDITIONAL: 1
      OPT_PSEUDOSECTION:
        EDNS:
          version: 0
          flags: do
          udp: 1232
          COOKIE:
            CLIENT: 6922be643017b838
            SERVER: 010000006b29aae5988ce73d2723bf86
            STATUS: good
      QUESTION_SECTION:
        - 'example.net. IN SOA'
      ANSWER_SECTION:
        - 'example.net. 3600 IN SOA ns1.example.net. hostmaster.example.net. 2026122103 3600 900 1209600 300'
`

const digNX = `- type: MESSAGE
  message:
    type: AUTH_RESPONSE
    query_time: !!timestamp 2026-12-21T22:40:37.331Z
    response_time: !!timestamp 2026-12-21T22:40:37.332Z
    message_size: 124b
    socket_family: INET
    socket_protocol: TCP
    response_address: "127.0.0.1"
    response_port: 53
    response_message_data:
      opcode: QUERY
      status: NXDOMAIN
      id: 5593
      flags: qr aa ra
      OPT_PSEUDOSECTION:
        EDNS:
          version: 0
          flags:
          udp: 1232
      QUESTION_SECTION:
        - 'nope.example.net. IN A'
      AUTHORITY_SECTION:
        - 'example.net. 300 IN SOA ns1.example.net. hostmaster.example.net. 2026122103 3600 900 1209600 300'
      ADDITIONAL_SECTION:
        - 'ns1.example.net. 3600 IN A 192.0.2.53'
        - 'mail.example.net. 3600 IN TXT "v=spf1 a: -all" "two words"'
      TSIG_PSEUDOSECTION:
        - 'xfr. 0 ANY TSIG hmac-sha256. 1797892847 300 32 bWFjLW5vdC1hLXNlY3JldA== 5593 NOERROR 0'
`

const digErr = `- type: DIG_ERROR
  message: |
    no servers could be reached
`

func TestParseDigLookup(t *testing.T) {
	var r agentapi.BindLookupResult
	if err := parseDigLookup(digSOA, &r); err != nil {
		t.Fatal(err)
	}
	if r.Status != "NOERROR" || r.Opcode != "QUERY" || strings.Join(r.Flags, " ") != "qr aa rd ra" || r.Protocol != "UDP" {
		t.Fatalf("header: %+v", r)
	}
	if r.RTTMs != 3 || r.MessageSize != 119 {
		t.Fatalf("timing/size: %d %d", r.RTTMs, r.MessageSize)
	}
	if r.EDNS == nil || r.EDNS.UDP != 1232 || strings.Join(r.EDNS.Flags, " ") != "do" {
		t.Fatalf("edns: %+v", r.EDNS)
	}
	if len(r.Question) != 1 || r.Question[0].Name != "example.net." || r.Question[0].Type != "SOA" {
		t.Fatalf("question: %+v", r.Question)
	}
	if len(r.Answer) != 1 || r.Answer[0].TTL != 3600 || r.Answer[0].Data != "ns1.example.net. hostmaster.example.net. 2026122103 3600 900 1209600 300" {
		t.Fatalf("answer: %+v", r.Answer)
	}

	var nx agentapi.BindLookupResult
	if err := parseDigLookup(digNX, &nx); err != nil {
		t.Fatal(err)
	}
	if nx.Status != "NXDOMAIN" || len(nx.Answer) != 0 || len(nx.Authority) != 1 || len(nx.Additional) != 2 || nx.Protocol != "TCP" {
		t.Fatalf("nxdomain: %+v", nx)
	}
	if nx.Additional[1].Data != `"v=spf1 a: -all" "two words"` {
		t.Fatalf("txt data: %q", nx.Additional[1].Data)
	}
	if !nx.Signed {
		t.Fatal("a TSIG pseudo-section marks the answer signed")
	}
	for _, s := range [][]agentapi.BindLookupRecord{nx.Answer, nx.Authority, nx.Additional} {
		for _, rr := range s {
			if rr.Type == "TSIG" || strings.Contains(rr.Data, "bWFj") {
				t.Fatal("TSIG data in a section")
			}
		}
	}

	// dig 9.20 prints the TSIG pseudo-section's items at the key's indent.
	sameIndent := strings.Replace(digSOA, "        - 'example.net. 3600 IN SOA", "        - 'example.net. 3600 IN SOA", 1) +
		"      TSIG_PSEUDOSECTION:\n      - 'xfr. 0 ANY TSIG hmac-sha256. 1797893128 300 32 bWFjLW5vdC1hLXNlY3JldA== 18801 NOERROR 0 '\n"
	var sg agentapi.BindLookupResult
	if err := parseDigLookup(sameIndent, &sg); err != nil || !sg.Signed || len(sg.Answer) != 1 || len(sg.Additional) != 0 {
		t.Fatalf("signed answer: %+v %v", sg, err)
	}

	var e agentapi.BindLookupResult
	if err := parseDigLookup(digErr, &e); err != nil || e.Error != "dig: no servers could be reached" {
		t.Fatalf("dig error: %v %q", err, e.Error)
	}
	var none agentapi.BindLookupResult
	if err := parseDigLookup("", &none); err == nil {
		t.Fatal("empty output is an error")
	}
}

func TestLookupArgsAndKeyFile(t *testing.T) {
	f := newFakeBind(t)
	var argv []string
	var keyText string
	f.ops.run = func(_ context.Context, a ...string) (string, error) {
		argv = a
		for i, x := range a {
			if x == "-k" {
				b, err := os.ReadFile(a[i+1])
				if err != nil {
					t.Fatal(err)
				}
				keyText = string(b)
			}
		}
		return digSOA, nil
	}
	keys := filepath.Join(f.ops.root, dnsplan.KeysPath)
	if err := os.MkdirAll(filepath.Dir(keys), 0o755); err != nil {
		t.Fatal(err)
	}
	conf := "// header\n\nkey \"xfr\" {\n\talgorithm hmac-sha256;\n\tsecret \"" + testSecret + "\";\n};\n\nkey \"other\" {\n\talgorithm hmac-sha512;\n\tsecret \"b3RoZXI=\";\n};\n"
	if err := os.WriteFile(keys, []byte(conf), 0o640); err != nil {
		t.Fatal(err)
	}
	res, err := f.ops.Lookup(context.Background(), agentapi.BindLookupRequest{Server: "127.0.0.1", Name: "example.net", Type: "soa", DNSSEC: true, NoRec: true, TCP: true, Key: "xfr"})
	if err != nil {
		t.Fatal(err)
	}
	cmd := strings.Join(res.Command, " ")
	if cmd != "dig +yaml +time=3 +tries=1 +dnssec +norec +tcp -k (key xfr) -p 53 @127.0.0.1 example.net SOA" {
		t.Fatalf("command: %s", cmd)
	}
	if strings.Contains(strings.Join(argv, " "), testSecret) || strings.Contains(cmd, testSecret) {
		t.Fatal("the secret is in an argument")
	}
	if !strings.Contains(keyText, `key "xfr"`) || strings.Contains(keyText, "other") {
		t.Fatalf("key file holds exactly the one key: %q", keyText)
	}
	left, _ := os.ReadDir(filepath.Join(f.ops.root, lookupDir))
	if len(left) != 0 {
		t.Fatal("the key file is removed after the lookup")
	}

	for _, bad := range []agentapi.BindLookupRequest{
		{Server: "localhost", Name: "example.net", Type: "A"},
		{Server: "192.0.2.1", Name: "bad name", Type: "A"},
		{Server: "192.0.2.1", Name: "example.net", Type: "AXFR"},
		{Server: "192.0.2.1", Port: 70000, Name: "example.net", Type: "A"},
		{Server: "192.0.2.1", Name: "example.net", Type: "A", Key: "missing"},
		{Server: "192.0.2.1", Name: "example.net", Type: "A", Key: "../etc"},
	} {
		if _, err := f.ops.Lookup(context.Background(), bad); !errors.Is(err, errInvalid) {
			t.Fatalf("%+v: want invalid, got %v", bad, err)
		}
	}

	f.ops.run = func(context.Context, ...string) (string, error) {
		return digErr, errors.New("exit status 9")
	}
	res, err = f.ops.Lookup(context.Background(), agentapi.BindLookupRequest{Server: "2001:db8::53", Port: 5353, Name: "example.net.", Type: "AAAA"})
	if err != nil || res.Error == "" || res.Port != 5353 || res.Server != "2001:db8::53" {
		t.Fatalf("unreachable server: %+v %v", res, err)
	}
}
