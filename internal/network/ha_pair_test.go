package network

import (
	"context"
	"strings"
	"testing"
)

// pairModel is a node of a pair as it should be: OSPF on one transit link
// (area 0, priority 0), the node loopback and two floating service /32s, all
// announced into OSPF.
func pairModel() Model {
	return Model{
		Interfaces: []Interface{
			{Name: "ens18", Kind: KindEthernet, Enabled: true, Addresses: []string{"192.0.2.10/24"}},
			{Name: "ens19", Kind: KindEthernet, Enabled: true, Addresses: []string{"198.51.100.10/29"}},
			{Name: HALoopbackInterface, Kind: KindDummy, Enabled: true, Addresses: []string{"203.0.113.1/32"}},
			{Name: "dummy-dns-auth", Kind: KindDummy, Enabled: true, Addresses: []string{"203.0.113.53/32"}},
			{Name: "dummy-dns-rec", Kind: KindDummy, Enabled: true, Addresses: []string{"203.0.113.54/32"}},
		},
		Routing: &Routing{
			Transits: []Transit{{Interface: "ens19", OSPF: &OSPFLink{Area: "0.0.0.0", Network: "broadcast", Auth: AuthNone}}},
			OSPF:     &OSPF{},
			Advertise: []Advertised{
				{Prefix: "203.0.113.1/32", Kind: "service-address", Interface: HALoopbackInterface, Via: []string{ProtoOSPF}},
				{Prefix: "203.0.113.53/32", Kind: "service-address", Interface: "dummy-dns-auth", Via: []string{ProtoOSPF}},
				{Prefix: "203.0.113.54/32", Kind: "service-address", Interface: "dummy-dns-rec", Via: []string{ProtoOSPF, ProtoBGP}},
			},
		},
	}
}

func TestPairNetworkOf(t *testing.T) {
	p := PairNetworkOf(pairModel())
	if len(p.Problems) != 0 {
		t.Fatalf("problems: %q", p.Problems)
	}
	if p.TransitInterface != "ens19" || p.TransitAddress != "198.51.100.10" || p.Loopback != "203.0.113.1/32" || !p.LoopbackAnnounced || len(p.Floating) != 2 {
		t.Fatalf("%+v", p)
	}
	for name, c := range map[string]struct {
		edit func(*Model)
		want string
	}{
		"routing off":     {func(m *Model) { m.Routing = nil }, "routing is off"},
		"OSPF off":        {func(m *Model) { m.Routing.OSPF = nil }, "OSPF is off"},
		"no OSPF transit": {func(m *Model) { m.Routing.Transits[0].OSPF = nil }, "no transit link runs OSPF"},
		"area 51":         {func(m *Model) { m.Routing.Transits[0].OSPF.Area = "0.0.0.51" }, "area 0"},
		"priority 1":      {func(m *Model) { m.Routing.Transits[0].OSPF.Priority = 1 }, "priority 0"},
		"no transit addr": {func(m *Model) { m.Interfaces[1].Addresses = nil }, "static IPv4"},
		"no loopback":     {func(m *Model) { m.Interfaces = append(m.Interfaces[:2], m.Interfaces[3:]...) }, "no node loopback"},
		"loopback /24":    {func(m *Model) { m.Interfaces[2].Addresses = []string{"203.0.113.0/24"} }, "one IPv4 /32 only"},
		"loopback down":   {func(m *Model) { m.Interfaces[2].Enabled = false }, "disabled"},
		"loopback silent": {func(m *Model) { m.Routing.Advertise = m.Routing.Advertise[1:] }, "not announced"},
		"floating silent": {func(m *Model) { m.Routing.Advertise[1].Via = []string{ProtoBGP} }, "floating address 203.0.113.53/32"},
		"floating IPv6":   {func(m *Model) { m.Interfaces[3].Addresses = append(m.Interfaces[3].Addresses, "2001:db8::53/128") }, "only IPv4 /32"},
		"no floating":     {func(m *Model) { m.Interfaces = m.Interfaces[:3] }, "no floating service address"},
	} {
		m := pairModel()
		c.edit(&m)
		got := strings.Join(PairNetworkOf(m).Problems, "; ")
		if !strings.Contains(got, c.want) {
			t.Errorf("%s: problems %q, want %q", name, got, c.want)
		}
	}
	if !isArea0("0") || !isArea0("0.0.0.0") || !isArea0("00") || isArea0("0.0.0.1") || isArea0("1") {
		t.Error("isArea0")
	}
}

// PreviewFor with forPair: what the pair needs blocks the change.
func TestPreviewForPair(t *testing.T) {
	s, _, _ := testService(t)
	ctx := context.Background()
	admin := Admin{ServerAddr: "192.0.2.10", ClientAddr: "192.0.2.178"}
	m := pairModel()
	m.Routing.Transits[0].OSPF.Priority = 1
	p, err := s.PreviewFor(ctx, m, admin, true)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(strings.Join(p.Problems, "\n"), "high availability: transit ens19: OSPF priority 1") {
		t.Fatalf("for a pair: %q", p.Problems)
	}
	p, err = s.PreviewFor(ctx, m, admin, false)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(strings.Join(append(p.Problems, p.Warnings...), "\n"), "high availability") {
		t.Fatalf("a single node got pair checks: %q %q", p.Problems, p.Warnings)
	}
}
