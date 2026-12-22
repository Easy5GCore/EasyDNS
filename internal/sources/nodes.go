package sources

import (
	"crypto/sha256"
	"crypto/x509"
	"encoding/hex"
	"encoding/json"
	"encoding/pem"
	"errors"
	"fmt"
	"net/url"
	"slices"
	"strings"
	"time"

	"github.com/Easy5GCore/EasyDNS/internal/telecom"
)

// A core that is a high-availability pair has two nodes, each with its own
// API address and its own appliance CA; only the active node serves the
// link API (the standby answers 503 ha.standby). EasyDNS learns the nodes
// from the core's api_nodes (in its link manifest, and in /link/dns when
// the core sends them there), read only over a connection it already
// trusts: the pair vouches for each node's CA (the nodes sign their
// records with the pair key), and EasyDNS pins each node's CA for that
// node's address. A source with no node list is a single node: the
// address it was paired with.

// Node is one API endpoint of a paired appliance.
type Node struct {
	// Node is a or b on a high-availability pair; empty for a single core
	// (or the address paired with, when it is none of the pair's).
	Node     string `json:"node"`
	Hostname string `json:"hostname,omitempty"`
	BaseURL  string `json:"base_url"`
	CAPEM    string `json:"ca_pem"`
	Pin      string `json:"pin"`
	// Paired marks the address the pairing link named.
	Paired bool `json:"paired,omitempty"`
	// Role is what EasyDNS last saw: active (it served the link API),
	// standby (503 ha.standby), or the pair's own word (api_nodes, GET
	// /ha/role).
	Role         string     `json:"role,omitempty"`
	RoleSeenAt   *time.Time `json:"role_seen_at,omitempty"`
	LastAnswerAt *time.Time `json:"last_answer_at,omitempty"`
	LastError    string     `json:"last_error,omitempty"`
	LastErrorAt  *time.Time `json:"last_error_at,omitempty"`
	// PinState: verified (its certificate chained to the pinned CA),
	// mismatch (it did not: refused), unknown (not reached yet).
	PinState string `json:"pin_state,omitempty"`
	// ClientAddresses are the addresses this node reports in its DNS
	// manifest; the appliance's view matches the union of every node's.
	ClientAddresses []string `json:"client_addresses,omitempty"`
}

// Pin states.
const (
	PinVerified = "verified"
	PinMismatch = "mismatch"
	PinUnknown  = "unknown"
)

// pairedKey is the key of the address paired with when it is none of the
// pair's nodes (and of a single core).
const pairedKey = "paired"

func (n Node) key() string {
	if n.Node != "" {
		return n.Node
	}
	return pairedKey
}

// Resync records a full resync: the core's revision went back or its
// content changed under the same revision (a failover to a node whose
// replica differs).
type Resync struct {
	At     time.Time `json:"at"`
	Reason string    `json:"reason"`
}

// APINode is one node of a high-availability core as its manifest states
// it (api_nodes).
type APINode struct {
	Node     string `json:"node"`
	Hostname string `json:"hostname"`
	URL      string `json:"url"`
	CAPEM    string `json:"ca_pem"`
	Role     string `json:"role"`
}

// checkAPINode accepts a node a or b with an https://host:port URL and a
// CA certificate.
func checkAPINode(n APINode) error {
	if n.Node != "a" && n.Node != "b" {
		return fmt.Errorf("node %q: want a or b", n.Node)
	}
	u, err := url.Parse(n.URL)
	if err != nil || u.Scheme != "https" || u.Host == "" || u.Port() == "" || (u.Path != "" && u.Path != "/") || u.User != nil || u.RawQuery != "" {
		return fmt.Errorf("node %s: %q is not an https://host:port URL", n.Node, n.URL)
	}
	b, _ := pem.Decode([]byte(n.CAPEM))
	if b == nil || b.Type != "CERTIFICATE" {
		return fmt.Errorf("node %s: the CA is not a PEM certificate", n.Node)
	}
	c, err := x509.ParseCertificate(b.Bytes)
	if err != nil || !c.IsCA {
		return fmt.Errorf("node %s: the CA certificate is not readable as a CA", n.Node)
	}
	return nil
}

// apiNodes reads a manifest's api_nodes. present is false when the
// manifest has no such field (a core without high availability support,
// or a /link/dns that doesn't carry them): it says nothing about the
// nodes. Nodes that don't check are left out and reported.
func apiNodes(raw []byte) (nodes []Node, present bool, bad []error) {
	var probe map[string]json.RawMessage
	if json.Unmarshal(raw, &probe) != nil {
		return nil, false, nil
	}
	field, ok := probe["api_nodes"]
	if !ok {
		return nil, false, nil
	}
	var in []APINode
	if err := json.Unmarshal(field, &in); err != nil {
		return nil, false, []error{fmt.Errorf("api_nodes: %w", err)}
	}
	seen := map[string]bool{}
	for _, n := range in {
		if err := checkAPINode(n); err != nil {
			bad = append(bad, err)
			continue
		}
		if seen[n.Node] {
			bad = append(bad, fmt.Errorf("node %s is listed twice", n.Node))
			continue
		}
		seen[n.Node] = true
		pin, err := Pin([]byte(n.CAPEM))
		if err != nil {
			bad = append(bad, err)
			continue
		}
		nodes = append(nodes, Node{Node: n.Node, Hostname: n.Hostname, BaseURL: strings.TrimSuffix(n.URL, "/"), CAPEM: n.CAPEM, Pin: pin, Role: n.Role})
	}
	return nodes, true, bad
}

func sameBase(a, b string) bool {
	return strings.EqualFold(strings.TrimSuffix(a, "/"), strings.TrimSuffix(b, "/"))
}

// pairedNode is the address paired with, as a node.
func pairedNode(src *Source) Node {
	base := ""
	if len(src.BaseURLs) > 0 {
		base = src.BaseURLs[0]
	}
	return Node{BaseURL: base, CAPEM: src.CAPEM, Pin: src.Pin, Paired: true, PinState: PinUnknown}
}

// nodes returns a source's nodes (the address paired with alone when none
// were learned).
func nodes(src *Source) []Node {
	if len(src.Nodes) == 0 {
		return []Node{pairedNode(src)}
	}
	return src.Nodes
}

// mergeNodes updates a source's nodes from the pair's api_nodes, read over
// a trusted connection. A node the list leaves out is kept (a newly active
// node lists its peer once it has read and verified the peer's record); an
// empty list (a single core) leaves the address paired with alone. What
// EasyDNS saw of a node (answers, errors, client addresses) is kept; the
// pair's role is taken until EasyDNS sees one itself. It reports the
// changes worth a log line.
func mergeNodes(src *Source, fresh []Node, now time.Time) []string {
	old := nodes(src)
	byKey := map[string]Node{}
	for _, o := range old {
		byKey[o.key()] = o
	}
	paired := pairedNode(src)
	var notes []string
	if len(fresh) == 0 {
		// A single core: the address paired with, with what was seen of it.
		p := paired
		for _, o := range old {
			if o.Paired || sameBase(o.BaseURL, paired.BaseURL) {
				keepSeen(&p, o)
			}
		}
		p.Node, p.Paired, p.CAPEM, p.Pin, p.Role, p.RoleSeenAt = "", true, src.CAPEM, src.Pin, "", nil
		if len(old) > 1 {
			notes = append(notes, "the core is a single node again")
		}
		src.Nodes = []Node{p}
		if src.ActiveNode != "" {
			src.ActiveNode = pairedKey
		}
		return notes
	}
	var merged []Node
	for _, f := range fresh {
		n := f
		t := now
		n.RoleSeenAt = &t
		if o, ok := byKey[f.Node]; ok {
			keepSeen(&n, o)
			if o.Pin != f.Pin {
				notes = append(notes, fmt.Sprintf("node %s's CA changed (%s → %s)", f.Node, o.Pin, f.Pin))
			}
		} else {
			notes = append(notes, fmt.Sprintf("node %s learned at %s (CA %s)", f.Node, f.BaseURL, f.Pin))
			// The address paired with is this node: what was seen of it.
			if p, ok := byKey[pairedKey]; ok && sameBase(p.BaseURL, f.BaseURL) {
				keepSeen(&n, p)
			}
		}
		if n.PinState == "" {
			n.PinState = PinUnknown
		}
		n.Paired = sameBase(n.BaseURL, paired.BaseURL)
		merged = append(merged, n)
	}
	for _, o := range old {
		if o.Node != "" && !slices.ContainsFunc(fresh, func(f Node) bool { return f.Node == o.Node }) {
			merged = append(merged, o)
		}
	}
	slices.SortStableFunc(merged, func(a, b Node) int { return strings.Compare(a.Node, b.Node) })
	// The address paired with stays as the last resort when it is none of
	// the nodes' (its CA is the one the pairing link pinned).
	if !slices.ContainsFunc(merged, func(n Node) bool { return n.Paired }) {
		p := paired
		if o, ok := byKey[pairedKey]; ok {
			keepSeen(&p, o)
		}
		merged = append(merged, p)
	}
	src.Nodes = merged
	if src.ActiveNode == pairedKey {
		for _, n := range merged {
			if n.Paired && n.Node != "" {
				src.ActiveNode = n.Node
			}
		}
	}
	return notes
}

// keepSeen copies what EasyDNS saw of o into n.
func keepSeen(n *Node, o Node) {
	n.LastAnswerAt, n.LastError, n.LastErrorAt, n.ClientAddresses = o.LastAnswerAt, o.LastError, o.LastErrorAt, o.ClientAddresses
	n.PinState = ""
	if o.Pin == n.Pin {
		n.PinState = o.PinState
	}
	// A role EasyDNS saw itself, after the pair's word, outranks it.
	if o.Role != "" && o.RoleSeenAt != nil && (n.RoleSeenAt == nil || o.RoleSeenAt.After(*n.RoleSeenAt)) {
		n.Role, n.RoleSeenAt = o.Role, o.RoleSeenAt
	}
}

// order is the order to try a source's nodes in: the node that answered
// last, then the pair's nodes, then the address paired with.
func order(src *Source) []Node {
	ns := slices.Clone(nodes(src))
	rank := func(n Node) int {
		switch {
		case n.key() == src.ActiveNode:
			return 0
		case n.Node != "":
			return 1
		}
		return 2
	}
	slices.SortStableFunc(ns, func(a, b Node) int { return rank(a) - rank(b) })
	return ns
}

// noteAttempts records what each node did in a call.
func noteAttempts(src *Source, tried []Attempt, now time.Time) {
	if len(tried) == 0 {
		return
	}
	if len(src.Nodes) == 0 {
		src.Nodes = []Node{pairedNode(src)}
	}
	for _, a := range tried {
		i := slices.IndexFunc(src.Nodes, func(n Node) bool { return n.key() == a.Key })
		if i < 0 {
			continue
		}
		n := &src.Nodes[i]
		t := now
		var e *Error
		switch {
		case a.Answered:
			n.LastAnswerAt, n.PinState = &t, PinVerified
			switch {
			case a.Err == nil:
				n.LastError, n.LastErrorAt = "", nil
				if n.Node != "" {
					n.Role, n.RoleSeenAt = "active", &t
				}
			case IsStandby(a.Err):
				n.Role, n.RoleSeenAt, n.LastError, n.LastErrorAt = "standby", &t, "", nil
			case errors.As(a.Err, &e):
				n.LastError, n.LastErrorAt = a.Err.Error(), &t
			}
		case TrustError(a.Err):
			n.PinState, n.LastError, n.LastErrorAt = PinMismatch, "refused: its certificate does not chain to the CA pinned for it ("+a.Err.Error()+")", &t
		case a.Err != nil:
			n.LastError, n.LastErrorAt = a.Err.Error(), &t
		}
		if a.Err == nil {
			src.ActiveNode = a.Key
		}
	}
}

// unionClients is every node's client addresses, sorted.
func unionClients(src *Source) []string {
	out := []string{}
	for _, n := range nodes(src) {
		for _, a := range n.ClientAddresses {
			if !slices.Contains(out, a) {
				out = append(out, a)
			}
		}
	}
	slices.Sort(out)
	return out
}

// contentHash identifies what EasyDNS serves of a manifest: its records,
// whether it is deployed and the client addresses (the union over the
// nodes). The core's revision, generation time, product and node list
// are left out: after a failover the revision can repeat with other
// content or go back, so changes are told by this hash, never by it.
func contentHash(m *telecom.Manifest) string {
	b, _ := json.Marshal(struct {
		InstanceID      string         `json:"instance_id"`
		Deployed        bool           `json:"deployed"`
		Zones           []telecom.Zone `json:"zones"`
		ClientAddresses []string       `json:"client_addresses"`
	}{m.InstanceID, m.Deployed, m.Zones, m.ClientAddresses})
	sum := sha256.Sum256(b)
	return "sha256:" + hex.EncodeToString(sum[:])
}
