package cluster

import "time"

// Products are the product names of the four pairs.
var Products = map[string]string{KindCore: "EasyOpen5GS", KindIMS: "EasyIMS", KindEPDG: "EasyCore-ePDG", KindDNS: "EasyDNS"}

// Unknown is the entry of a pair this EasyDNS could not read: state
// unknown, nothing to list, and the reason in words.
func Unknown(kind, reason string) Pair {
	p := Absent(kind, Products[kind])
	p.State, p.Reason = "unknown", reason
	return p
}

// Fallback is the model when the core's is not available: the local EasyDNS
// pair in place and the other three unknown, with the reason.
func Fallback(local Pair, reason string, now time.Time) *Model {
	m := &Model{SchemaID: Schema, At: now.UTC(), Pairs: []Pair{}}
	for _, k := range Kinds {
		if k == KindDNS {
			m.Pairs = append(m.Pairs, local)
			continue
		}
		m.Pairs = append(m.Pairs, Unknown(k, reason))
	}
	return m.normalized()
}

// Merge is the core's model with its EasyDNS pair replaced by local (matched
// by kind, appended when missing). The core's schema, time and reporter stay.
// The input is not changed. A pair the core's model lacks is filled in as
// unknown.
func Merge(core *Model, local Pair) *Model {
	m := &Model{SchemaID: core.SchemaID, At: core.At, Reporter: core.Reporter, Pairs: []Pair{}, BGP: append([]BGPSession{}, core.BGP...), Manager: core.Manager}
	if m.SchemaID == "" {
		m.SchemaID = Schema
	}
	have := map[string]Pair{}
	for _, p := range core.Pairs {
		have[p.Kind] = p
	}
	have[KindDNS] = local
	for _, k := range Kinds {
		p, ok := have[k]
		if !ok {
			p = Unknown(k, "the core's cluster view has no entry for it")
		}
		m.Pairs = append(m.Pairs, p)
	}
	return m.normalized()
}

// normalized gives every pair its empty lists (never null) and returns m.
func (m *Model) normalized() *Model {
	if m.Pairs == nil {
		m.Pairs = []Pair{}
	}
	m.NormalizeBGP()
	for i := range m.Pairs {
		m.Pairs[i].Normalize()
	}
	return m
}
