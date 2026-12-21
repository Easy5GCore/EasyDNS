package api

import (
	"reflect"
	"testing"

	"github.com/Easy5GCore/EasyDNS/internal/osupdate"
)

func TestClassifyOSUpdates(t *testing.T) {
	known := map[string][3]string{
		"mariadb.service":     {"mariadb", "MariaDB", "host"},
		"named.service":       {"dns", "DNS (BIND)", "dns"},
		"chrony.service":      {"time", "Time", "host"},
		"frr.service":         {"network", "FRR", "host"},
		"easydns-api.service": {"easydns", "EasyDNS", "management"},
	}
	rep := osupdate.ParseBatch("NEEDRESTART-SVC: named.service\nNEEDRESTART-SVC: mariadb.service\nNEEDRESTART-SVC: dbus.service\n" +
		"NEEDRESTART-SVC: frr.service\nNEEDRESTART-SVC: easydns-api.service\nNEEDRESTART-SVC: chrony.service\n")
	out := classifyOSUpdates(rep, known)
	if want := []string{"mariadb.service", "chrony.service", "named.service"}; !reflect.DeepEqual(out.RestartOrder, want) {
		t.Fatalf("order %v, want %v", out.RestartOrder, want)
	}
	by := map[string]OSUpdateUnit{}
	for _, u := range out.Units {
		by[u.Unit] = u
	}
	if !by["mariadb.service"].Restartable || by["dbus.service"].Managed || by["dbus.service"].Note == "" {
		t.Fatalf("units %+v", by)
	}
	if by["frr.service"].Restartable || by["frr.service"].Note == "" || by["easydns-api.service"].Restartable {
		t.Fatalf("frr/api must be left out: %+v", by)
	}
}

func TestPickRestartUnits(t *testing.T) {
	allowed := []string{"mariadb.service", "chrony.service", "named.service"}
	if got, err := pickRestartUnits(allowed, nil); err != nil || !reflect.DeepEqual(got, allowed) {
		t.Fatalf("%v %v", got, err)
	}
	got, err := pickRestartUnits(allowed, []string{"named.service", "mariadb.service"})
	if err != nil || !reflect.DeepEqual(got, []string{"mariadb.service", "named.service"}) {
		t.Fatalf("%v %v", got, err)
	}
	if _, err := pickRestartUnits(allowed, []string{"ssh.service"}); err == nil {
		t.Fatal("an unlisted unit was accepted")
	}
	if _, err := pickRestartUnits(nil, nil); err == nil {
		t.Fatal("nothing to restart must be an error")
	}
}
