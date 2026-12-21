// Package telecom turns the DNS manifests of paired Easy5GCore appliances
// (EasyOpen5GS's GET /link/dns, schema easyopen5gs.dns/v1) into record sets
// of the DNS plan, and merges the sets of every source into the plan beside
// the administrator's and the imported ones.
//
// It is pure: no I/O, no clock, no repo-internal imports besides
// internal/dnsplan. The same manifests and plan give the same result.
//
//   - Generate: one manifest -> the zones and record sets it asks for, each
//     with Origin{generated, <instance_id>, rule, reason} and its scope. The
//     core's loopback NS glue (127.0.0.1, meaningful only on the core) is
//     rewritten to this EasyDNS's authoritative address; other loopback
//     records stay host-local, served only to that appliance (its view,
//     matched by its client_addresses).
//   - Merge: every source's sets + the plan's admin and imported sets ->
//     the plan. Generated sets that no source produces any more go;
//     administrator and imported sets never do. The same name and type with
//     different data from different origins is a conflict: never resolved
//     here, reported (and it holds deployment). A pinned set (an
//     administrator's override) is left alone and reported as an override.
package telecom

import (
	"encoding/json"
	"errors"
	"fmt"
	"strings"
)

// SchemaCore is the DNS manifest schema of EasyOpen5GS.
const SchemaCore = "easyopen5gs.dns/v1"

// Source kinds.
const (
	KindCore = "core" // EasyOpen5GS
	KindIMS  = "ims"  // EasyIMS (later)
)

// Manifest is GET /link/dns (the parts EasyDNS reads; unknown fields are
// ignored, so newer appliances keep working).
type Manifest struct {
	Schema          string          `json:"schema" example:"easyopen5gs.dns/v1"`
	InstanceID      string          `json:"instance_id" example:"8d0c5a8e-3c1e-4a8e-9a43-1f0d6f5b2c11"`
	Revision        int64           `json:"revision" example:"7"`
	GeneratedAt     string          `json:"generated_at" example:"2026-12-17T08:00:00Z"`
	Product         Product         `json:"product"`
	Deployed        bool            `json:"deployed" doc:"false: the appliance deployed nothing yet (no zones)"`
	Mode            string          `json:"mode" example:"l3"`
	PLMN            PLMN            `json:"plmn"`
	Domains         Domains         `json:"domains"`
	DNS             Service         `json:"dns"`
	Zones           []Zone          `json:"zones"`
	Facts           json.RawMessage `json:"facts,omitempty" required:"false" doc:"The appliance's plan facts, kept as sent"`
	ClientAddresses []string        `json:"client_addresses" example:"[\"198.51.100.20\",\"192.0.2.97\"]" doc:"Where the appliance asks from: its host-local records are answered only to these"`
}

// Product names the appliance.
type Product struct {
	Name    string `json:"name" example:"EasyOpen5GS"`
	Version string `json:"version" example:"1.0.0"`
}

// PLMN is the appliance's PLMN.
type PLMN struct {
	MCC string `json:"mcc" example:"001"`
	MNC string `json:"mnc" example:"01"`
}

// Domains are the core's 3GPP domains.
type Domains struct {
	EPC    string `json:"epc" example:"epc.mnc001.mcc001.3gppnetwork.org"`
	FiveGC string `json:"5gc" example:"5gc.mnc001.mcc001.3gppnetwork.org"`
	IMS    string `json:"ims" example:"ims.mnc001.mcc001.3gppnetwork.org"`
}

// Service is how the appliance's own DNS works.
type Service struct {
	Mode   string   `json:"mode" example:"local"`
	Listen []string `json:"listen" example:"[\"192.0.2.113\"]"`
}

// Zone is one zone the appliance's BIND serves.
type Zone struct {
	Name    string   `json:"name" example:"5gc.mnc001.mcc001.3gppnetwork.org"`
	Purpose string   `json:"purpose" example:"core-5gc"`
	TTL     int      `json:"ttl" example:"300"`
	SOA     SOA      `json:"soa"`
	Records []Record `json:"records"`
}

// SOA is a zone's start of authority (the serial is the appliance's).
type SOA struct {
	MName   string `json:"mname" example:"ns.5gc.mnc001.mcc001.3gppnetwork.org."`
	RName   string `json:"rname" example:"hostmaster.5gc.mnc001.mcc001.3gppnetwork.org."`
	Refresh int    `json:"refresh" example:"3600"`
	Retry   int    `json:"retry" example:"900"`
	Expire  int    `json:"expire" example:"604800"`
	Minimum int    `json:"minimum" example:"300"`
	Serial  int64  `json:"serial" example:"7"`
}

// Record is one record of a zone.
type Record struct {
	Name   string `json:"name" example:"amf.5gc.mnc001.mcc001.3gppnetwork.org."`
	Type   string `json:"type" example:"A"`
	TTL    int    `json:"ttl" example:"300"`
	RData  string `json:"rdata" example:"192.0.2.104"`
	Rule   string `json:"rule" example:"nf.address"`
	Reason string `json:"reason" example:"AMF address (network.l3.nf_addresses.amf)"`
	Scope  string `json:"scope" example:"global" doc:"global or host-local"`
}

// ErrSchema means the manifest is not one EasyDNS reads.
var ErrSchema = errors.New("unsupported DNS manifest")

// Decode reads and checks a manifest of the given source kind.
func Decode(kind string, raw []byte) (*Manifest, error) {
	var m Manifest
	if err := json.Unmarshal(raw, &m); err != nil {
		return nil, fmt.Errorf("%w: %v", ErrSchema, err)
	}
	if err := m.Check(kind); err != nil {
		return nil, err
	}
	return &m, nil
}

// Check verifies the manifest's schema and identity.
func (m *Manifest) Check(kind string) error {
	switch kind {
	case KindCore:
		if m.Schema != SchemaCore {
			return fmt.Errorf("%w: schema %q (EasyDNS reads %s)", ErrSchema, m.Schema, SchemaCore)
		}
	default:
		return fmt.Errorf("%w: source kind %q", ErrSchema, kind)
	}
	if strings.TrimSpace(m.InstanceID) == "" {
		return fmt.Errorf("%w: no instance_id", ErrSchema)
	}
	return nil
}

// Count is the number of records the manifest holds.
func (m *Manifest) Count() int {
	n := 0
	for _, z := range m.Zones {
		n += len(z.Records)
	}
	return n
}
