package agent

import (
	"net/http"
	"os"
	"os/user"

	"github.com/Easy5GCore/EasyDNS/internal/agentapi"
)

// handlePrereqs checks fixed paths and accounts; it takes no input.
func (s *Server) handlePrereqs(w http.ResponseWriter, _ *http.Request) {
	file := func(name, path, missing string) agentapi.Prerequisite {
		p := agentapi.Prerequisite{Name: name, Detail: path}
		if st, err := os.Stat(path); err == nil && !st.IsDir() {
			p.Installed = true
		} else {
			p.Detail = missing
		}
		return p
	}
	account := func(name string) agentapi.Prerequisite {
		p := agentapi.Prerequisite{Name: "user " + name}
		if _, err := user.Lookup(name); err == nil {
			p.Installed = true
		} else {
			p.Detail = "system account " + name + " does not exist"
		}
		return p
	}
	items := []agentapi.Prerequisite{
		file("mariadb", "/usr/bin/mariadb", "install mariadb-server"),
		file("nft", "/usr/sbin/nft", "install nftables"),
		// BIND is the product: named and its checkers.
		file("named", "/usr/sbin/named", "install bind9 (packaging/bind/install-bind.sh)"),
		file("named-checkconf", "/usr/bin/named-checkconf", "install bind9-utils (packaging/bind/install-bind.sh)"),
		file("named-checkzone", "/usr/bin/named-checkzone", "install bind9-utils (packaging/bind/install-bind.sh)"),
		account("bind"),
	}
	// FRR runs only in L3 mode (OSPF advertises the service addresses).
	for _, p := range []agentapi.Prerequisite{
		file("frr ospfd", "/usr/lib/frr/ospfd", "install frr (packaging/frr/install-frr.sh)"),
		file("frr-reload", "/usr/lib/frr/frr-reload.py", "install frr-pythontools"),
		file("vtysh", "/usr/bin/vtysh", "install frr"),
	} {
		p.Group = agentapi.PrereqL3
		items = append(items, p)
	}
	writeJSON(w, map[string]any{"items": items})
}
