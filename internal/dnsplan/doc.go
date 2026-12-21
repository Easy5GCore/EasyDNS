// Package dnsplan is the DNS plan of EasyDNS: the single structured model
// the GUI and the API edit, its validation, and the renderer that turns it
// into the BIND configuration and zone files (architecture §2 and §3).
//
// The package is pure: it uses the standard library only and imports
// nothing else from the repository. What it needs from outside comes in
// through small interfaces: the settings catalog (Catalog) types the BIND
// options the plan carries as Extra values, and a SecretResolver hands the
// renderer the TSIG secrets the plan names but never holds.
//
// BIND's own tools are the final word on validity: the agent stages the
// rendered set and runs named-checkconf -z and named-checkzone before
// anything is written. Validate catches what can be caught early, with
// field paths the forms can point at.
package dnsplan
