// Package haprod names EasyDNS to the shared HA module
// (github.com/Easy5GCore/EasyCore-HA): its directories (/etc/easydns,
// /var/lib/easydns, /run/easydns), units (easydns-ha-*), MariaDB database
// and texts. Every package that uses the module imports it, so the names are
// set before anything reads them (a test enforces the import).
package haprod

import "github.com/Easy5GCore/EasyCore-HA/hanode"

// Databases are the MariaDB databases of an EasyDNS node: the app database
// alone (a re-seed and an archive dump it; the binary log replicates the
// whole server).
var Databases = []string{"easydns"}

// Product is EasyDNS as the HA module sees it: MariaDB only (no MongoDB),
// the app's accounts copied at a re-seed (the installer creates them before
// a pair's binary log exists), no GTP-C restart counters.
var Product = hanode.Product{
	Name:         "easydns",
	Display:      "EasyDNS",
	Databases:    Databases,
	CopyAccounts: true,
}

func init() {
	if err := hanode.Configure(Product); err != nil {
		panic("EasyDNS HA product: " + err.Error())
	}
}
