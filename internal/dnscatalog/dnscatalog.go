// Package dnscatalog types the DNS plan's Extra options from the BIND
// settings catalog: it implements dnsplan.Catalog over catalog.Project, so
// the pure dnsplan package stays free of repository imports.
package dnscatalog

import (
	"errors"
	"strings"

	"github.com/Easy5GCore/EasyDNS/internal/catalog"
	"github.com/Easy5GCore/EasyDNS/internal/dnsplan"
)

// component is the config engine component whose files BIND reads.
const component = "dns"

// Options answers dnsplan's option lookups from the BIND catalog.
type Options struct {
	p *catalog.Project
}

// New returns the BIND options of a catalog.
func New(c *catalog.Catalog) (*Options, error) {
	if c == nil || c.Project(catalog.Bind) == nil {
		return nil, errors.New("the catalog has no BIND project")
	}
	return &Options{p: c.Project(catalog.Bind)}, nil
}

// Option implements dnsplan.Catalog. Scopes: "options" (the options
// block), "view" (a view takes the options block's options), "zone" (the
// zone statement's options, else the options-block option of the name:
// BIND takes most server options per zone, and the catalog's zone grammar
// is the primary zone's) and "top" (top-level statements).
func (o *Options) Option(scope, name string) (dnsplan.OptionSpec, bool) {
	if name == "" || strings.ContainsAny(name, ".:# ") {
		return dnsplan.OptionSpec{}, false
	}
	var keys []string
	switch scope {
	case "options", "view":
		keys = []string{"bind:options." + name}
	case "zone":
		keys = []string{"bind:zone." + name, "bind:options." + name}
	case "top":
		keys = []string{"bind:" + name}
	default:
		return dnsplan.OptionSpec{}, false
	}
	for _, k := range keys {
		e, ok := o.p.Lookup(component, k)
		if !ok {
			continue
		}
		return dnsplan.OptionSpec{Type: e.Type, Values: e.Values, Range: e.Range, Multi: e.Multi, Secret: e.Secret}, true
	}
	return dnsplan.OptionSpec{}, false
}
