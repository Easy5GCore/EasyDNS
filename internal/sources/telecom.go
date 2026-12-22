package sources

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/Easy5GCore/EasyDNS/internal/audit"
	"github.com/Easy5GCore/EasyDNS/internal/deploy"
	"github.com/Easy5GCore/EasyDNS/internal/dnsplan"
	"github.com/Easy5GCore/EasyDNS/internal/telecom"
)

// SourceView is a paired appliance as the API shows it (never its token).
type SourceView struct {
	ID              string     `json:"id" example:"src_1a2b3c4d5e6f"`
	Kind            string     `json:"kind" enum:"core,ims" example:"core"`
	InstanceID      string     `json:"instance_id" example:"8d0c5a8e-3c1e-4a8e-9a43-1f0d6f5b2c11"`
	Name            string     `json:"name" example:"core1.example.net" doc:"The host the pairing link named"`
	Product         string     `json:"product" example:"EasyOpen5GS"`
	Version         string     `json:"version" example:"1.0.0"`
	BaseURL         string     `json:"base_url" example:"https://core1.example.net:8443"`
	Pin             string     `json:"pin" doc:"The pinned appliance CA (sha256 of its DER)"`
	LinkID          string     `json:"link_id" example:"lnk_01JFX3M7Q2"`
	Scopes          []string   `json:"scopes" example:"[\"link.peer\",\"dns.read\"]"`
	Policy          string     `json:"policy" enum:"auto,hold" doc:"auto: validated changes are deployed at once; hold: they wait for approval"`
	State           string     `json:"state" enum:"linked,unreachable,unlinked,trust_failed,error"`
	PairedAt        time.Time  `json:"paired_at"`
	PairedBy        string     `json:"paired_by"`
	LastHeartbeatAt *time.Time `json:"last_heartbeat_at" nullable:"true"`
	LastSyncAt      *time.Time `json:"last_sync_at" nullable:"true" doc:"The last DNS manifest fetch"`
	LastError       string     `json:"last_error"`
	LastErrorAt     *time.Time `json:"last_error_at" nullable:"true"`
	// Revision is the last manifest received; AcceptedRevision the one
	// the DNS plan serves.
	Revision         int64      `json:"revision" example:"7"`
	AcceptedRevision int64      `json:"accepted_revision" example:"7"`
	AcceptedAt       *time.Time `json:"accepted_at" nullable:"true"`
	// Held: a newer revision waits (HeldReason policy or conflict).
	Held       bool   `json:"held"`
	HeldReason string `json:"held_reason" enum:",policy,conflict"`
	Zones      int    `json:"zones" doc:"Zones of the accepted revision"`
	Records    int    `json:"records" doc:"Records of the accepted revision"`
	// HostLocalView serves the appliance's host-local records ("": none).
	HostLocalView string             `json:"view"`
	Conflicts     int                `json:"conflicts" doc:"Conflicts that involve the appliance"`
	Overrides     []telecom.Override `json:"overrides" doc:"Pinned sets standing where the appliance generates one"`
	Notes         []string           `json:"notes" doc:"What the sync changed or left out, in words"`
	// PeerLinkState is the link's state on the appliance (its last
	// heartbeat answer).
	PeerLinkState string `json:"peer_link_state" example:"linked"`
	// HA: the appliance is a high-availability pair (more than one node).
	HA    bool         `json:"ha" doc:"A high-availability pair: the link follows its active node"`
	Nodes []SourceNode `json:"nodes" doc:"The appliance's API endpoints: a pair's nodes (each with its own pinned CA) and the address paired with"`
	// Resync is the last full resync.
	Resync *Resync `json:"resync,omitempty" required:"false" doc:"The last full resync: the core's revision went back, or came back with other records (after a failover)"`
}

// SourceNode is one of an appliance's API endpoints as the API shows it.
type SourceNode struct {
	Node         string     `json:"node" enum:",a,b" doc:"a or b on a high-availability pair; empty: a single core, or the address paired with when it is neither node's"`
	Hostname     string     `json:"hostname,omitempty" required:"false"`
	URL          string     `json:"url" example:"https://core1.example.net:8443"`
	Role         string     `json:"role" enum:",active,standby,promoting,demoting,fault,unknown" doc:"What EasyDNS last saw: active (it served the link API), standby (503 ha.standby), or the pair's own word; empty on a single core"`
	RoleSeenAt   *time.Time `json:"role_seen_at,omitempty" required:"false"`
	Paired       bool       `json:"paired" doc:"The address the pairing link named"`
	Answering    bool       `json:"answering" doc:"The node the link follows now (it answered last)"`
	LastAnswerAt *time.Time `json:"last_answer_at,omitempty" required:"false"`
	LastError    string     `json:"last_error,omitempty" required:"false"`
	LastErrorAt  *time.Time `json:"last_error_at,omitempty" required:"false"`
	Pin          string     `json:"pin" doc:"The node's own CA, pinned (sha256 of its DER)"`
	PinState     string     `json:"pin_state" enum:"verified,mismatch,unknown" doc:"verified: its certificate chained to the pinned CA; mismatch: it did not, so the node is refused; unknown: not reached yet"`
	// ClientAddresses are the addresses this node reports.
	ClientAddresses []string `json:"client_addresses" doc:"Where this node asks from; the appliance's view matches every node's"`
}

// TelecomView is GET /telecom: the generated records by source, zone and
// rule, the conflicts, the held changes and what waits to be deployed.
type TelecomView struct {
	// AuthAddress is where the appliances' NS glue points (this EasyDNS).
	AuthAddress string          `json:"auth_address" example:"198.51.100.53"`
	Deployed    bool            `json:"deployed" doc:"A DNS plan is in force"`
	Sources     []SourceRecords `json:"sources"`
	Conflicts   []ConflictView  `json:"conflicts"`
	Held        []HeldChange    `json:"held"`
	Waiting     *TelecomWaiting `json:"waiting,omitempty" required:"false" doc:"Accepted records not deployed yet, and why"`
	Overrides   []OverrideView  `json:"overrides"`
	Notes       []NoteView      `json:"notes"`
	LastDeploy  *TelecomDeploy  `json:"last_deploy,omitempty" required:"false"`
}

// SourceRecords are one source's accepted records.
type SourceRecords struct {
	ID               string       `json:"id"`
	Name             string       `json:"name"`
	Kind             string       `json:"kind" enum:"core,ims"`
	InstanceID       string       `json:"instance_id"`
	Policy           string       `json:"policy" enum:"auto,hold"`
	State            string       `json:"state"`
	Revision         int64        `json:"revision"`
	AcceptedRevision int64        `json:"accepted_revision"`
	View             string       `json:"view"`
	ClientAddresses  []string     `json:"client_addresses"`
	Zones            []RecordZone `json:"zones"`
	Notes            []string     `json:"notes"`
}

// RecordZone is a source's zone, its sets grouped by rule.
type RecordZone struct {
	Zone    string       `json:"zone" example:"5gc.mnc001.mcc001.3gppnetwork.org"`
	Purpose string       `json:"purpose" example:"core-5gc"`
	Rules   []RecordRule `json:"rules"`
}

// RecordRule is the sets one rule made.
type RecordRule struct {
	Rule string      `json:"rule" example:"nf.address"`
	Sets []RecordSet `json:"sets"`
}

// Set statuses.
const (
	SetServed     = "served"     // the plan in force serves it
	SetPending    = "pending"    // accepted, not deployed yet
	SetOverridden = "overridden" // a pinned set stands instead
	SetConflict   = "conflict"   // it conflicts: not served until resolved
	SetCovered    = "covered"    // an identical administrator set serves it
)

// RecordSet is one generated set.
type RecordSet struct {
	Owner  string   `json:"owner" example:"amf"`
	Name   string   `json:"name" example:"amf.5gc.mnc001.mcc001.3gppnetwork.org."`
	Type   string   `json:"type" example:"A"`
	TTL    uint32   `json:"ttl" example:"300"`
	Data   []string `json:"data" example:"[\"192.0.2.104\"]"`
	Reason string   `json:"reason"`
	Scope  string   `json:"scope" enum:"global,host-local"`
	Views  []string `json:"views"`
	Status string   `json:"status" enum:"served,pending,overridden,conflict,covered"`
}

// ConflictView is a conflict with who stands behind each side.
type ConflictView struct {
	Zone  string     `json:"zone"`
	Owner string     `json:"owner"`
	Name  string     `json:"name"`
	Type  string     `json:"type"`
	Sides []SideView `json:"sides"`
	// Held: the conflict is in a held change (the plan is not affected
	// until it is approved); else it holds deployment now.
	Held bool `json:"held"`
	// Keep lists the resolutions: admin, a source's instance ID, all.
	Keep []string `json:"keep" example:"[\"admin\",\"8d0c5a8e-3c1e-4a8e-9a43-1f0d6f5b2c11\",\"all\"]"`
}

// SideView is one version of a conflicting set.
type SideView struct {
	telecom.Side
	// Who names the side: the administrator, an import, or the sources.
	Who string `json:"who" example:"core1.example.net"`
	// Keep is the keep value that serves this side.
	Keep string `json:"keep" example:"admin"`
}

// HeldChange is a source's newer revision waiting for approval.
type HeldChange struct {
	SourceID         string            `json:"source_id"`
	Name             string            `json:"name"`
	Revision         int64             `json:"revision"`
	AcceptedRevision int64             `json:"accepted_revision"`
	Reason           string            `json:"reason" enum:"policy,conflict" doc:"policy: the source's policy is hold; conflict: the change conflicts (resolve it first)"`
	Conflicts        int               `json:"conflicts"`
	Changes          []deploy.ZoneDiff `json:"changes" doc:"What approving it changes, zone by zone"`
}

// TelecomWaiting is what the accepted records still change in the plan in force.
type TelecomWaiting struct {
	Reason  string            `json:"reason" enum:"not_deployed,conflicts,deploy_failed,busy,pending"`
	Detail  string            `json:"detail"`
	Changes []deploy.ZoneDiff `json:"changes"`
}

// OverrideView is an override with the source's name.
type OverrideView struct {
	telecom.Override
	SourceName string `json:"source_name"`
}

// NoteView is a note with the source's name.
type NoteView struct {
	telecom.Note
	SourceName string `json:"source_name"`
}

// changed keeps the zones a diff changes.
func changed(zs []deploy.ZoneDiff) []deploy.ZoneDiff {
	out := []deploy.ZoneDiff{}
	for _, z := range zs {
		if z.Status != "unchanged" || len(z.Added)+len(z.Changed)+len(z.Removed) > 0 {
			out = append(out, z)
		}
	}
	return out
}

func conflictKey(zone, owner, typ string) string {
	return zone + "\x00" + strings.ToLower(owner) + "\x00" + typ
}

// state is what the views are built from.
type state struct {
	st      *deploy.State
	srcs    []*Source
	applied *dnsplan.Plan
	ref     dnsplan.Plan
	acc     []acceptedManifest
	names   map[string]string
}

func (s *Service) state(ctx context.Context) (*state, error) {
	st, err := s.o.DNS.Load(ctx)
	if err != nil {
		return nil, err
	}
	srcs, err := s.o.Store.List(ctx)
	if err != nil {
		return nil, err
	}
	x := &state{st: st, srcs: srcs, ref: st.Plan, acc: manifests(srcs, nil), names: map[string]string{}}
	if st.Applied != nil && st.Deployed {
		a := *st.Applied
		x.applied, x.ref = &a, a
	}
	for _, src := range srcs {
		x.names[src.InstanceID] = src.Name
	}
	return x, nil
}

func (x *state) name(id string) string {
	if n := x.names[id]; n != "" {
		return n
	}
	return id
}

// conflicts are the conflicts of the accepted records in the draft and the
// plan in force, then those of the held changes.
func (x *state) conflicts() []ConflictView {
	out := []ConflictView{}
	seen := map[string]bool{}
	add := func(cs []telecom.Conflict, held bool) {
		for _, c := range cs {
			k := conflictKey(c.Zone, c.Owner, c.Type)
			if seen[k] {
				continue
			}
			seen[k] = true
			cv := ConflictView{Zone: c.Zone, Owner: c.Owner, Name: c.Name, Type: c.Type, Held: held, Keep: []string{}}
			globals := 0
			for _, sd := range c.Sides {
				v := SideView{Side: sd}
				switch {
				case len(sd.Sources) > 0:
					var ns []string
					for _, id := range sd.Sources {
						ns = append(ns, x.name(id))
					}
					v.Who, v.Keep = strings.Join(ns, ", "), sd.Sources[0]
				case sd.Origin.Kind == dnsplan.OriginImported:
					v.Who, v.Keep = "Imported", "admin"
				default:
					v.Who, v.Keep = "Administrator", "admin"
				}
				if !slices.Contains(cv.Keep, v.Keep) {
					cv.Keep = append(cv.Keep, v.Keep)
				}
				if sd.Scope == dnsplan.ScopeGlobal {
					globals++
				}
				cv.Sides = append(cv.Sides, v)
			}
			if globals == len(c.Sides) {
				cv.Keep = append(cv.Keep, "all")
			}
			out = append(out, cv)
		}
	}
	add(mergeInto(x.st.Plan, x.acc).Conflicts, false)
	if x.applied != nil {
		add(mergeInto(*x.applied, x.acc).Conflicts, false)
	}
	for _, src := range x.srcs {
		if held(src) {
			add(mergeInto(x.ref, manifests(x.srcs, map[string]bool{src.ID: true})).Conflicts, true)
		}
	}
	return out
}

// Telecom builds GET /telecom.
func (s *Service) Telecom(ctx context.Context) (*TelecomView, error) {
	x, err := s.state(ctx)
	if err != nil {
		return nil, err
	}
	auth := telecom.AuthAddress(x.ref)
	out := &TelecomView{AuthAddress: auth, Deployed: x.applied != nil, Sources: []SourceRecords{}, Held: []HeldChange{},
		Overrides: []OverrideView{}, Notes: []NoteView{}}
	out.Conflicts = x.conflicts()
	rAcc := mergeInto(x.ref, x.acc)
	for _, o := range rAcc.Overrides {
		out.Overrides = append(out.Overrides, OverrideView{Override: o, SourceName: x.name(o.Source)})
	}
	for _, n := range rAcc.Notes {
		out.Notes = append(out.Notes, NoteView{Note: n, SourceName: x.name(n.Source)})
	}
	overridden, inConflict := map[string]bool{}, map[string]bool{}
	for _, o := range rAcc.Overrides {
		overridden[o.Source+"\x00"+conflictKey(o.Zone, o.Owner, o.Type)] = true
	}
	for _, c := range out.Conflicts {
		if !c.Held {
			inConflict[conflictKey(c.Zone, c.Owner, c.Type)] = true
		}
	}
	served := func(zone string, set dnsplan.RRSet) (bool, bool) {
		if x.applied == nil {
			return false, false
		}
		for _, z := range x.applied.Zones {
			if z.Name != zone {
				continue
			}
			for _, s := range z.Records {
				if strings.EqualFold(s.Owner, set.Owner) && s.Type == set.Type && sameData(s.Data, set.Data) {
					return true, s.Origin.Kind != dnsplan.OriginGenerated
				}
			}
		}
		return false, false
	}
	gen := generate(x.acc, auth)
	for _, src := range x.srcs {
		sr := SourceRecords{ID: src.ID, Name: src.Name, Kind: src.Kind, InstanceID: src.InstanceID, Policy: src.Policy, State: src.State,
			Revision: src.Revision, AcceptedRevision: src.AcceptedRevision, ClientAddresses: []string{}, Zones: []RecordZone{}, Notes: []string{}}
		for _, d := range gen {
			if d.Source != src.InstanceID {
				continue
			}
			sr.View, sr.ClientAddresses, sr.Notes = d.View, d.ClientAddresses, d.Notes
			for _, dz := range d.Zones {
				rz := RecordZone{Zone: dz.Name, Purpose: dz.Purpose, Rules: []RecordRule{}}
				for _, set := range dz.Sets {
					rs := RecordSet{Owner: set.Owner, Name: absName(set.Owner, dz.Name), Type: set.Type, TTL: dz.TTL, Data: set.Data,
						Reason: set.Origin.Reason, Scope: scopeName(set.Scope), Views: nonNilS(set.Views)}
					if set.TTL != nil {
						rs.TTL = *set.TTL
					}
					key := conflictKey(dz.Name, set.Owner, set.Type)
					ok, admin := served(dz.Name, set)
					switch {
					case overridden[src.InstanceID+"\x00"+key]:
						rs.Status = SetOverridden
					case inConflict[key]:
						rs.Status = SetConflict
					case ok && admin:
						rs.Status = SetCovered
					case ok:
						rs.Status = SetServed
					default:
						rs.Status = SetPending
					}
					i := slices.IndexFunc(rz.Rules, func(r RecordRule) bool { return r.Rule == set.Origin.Rule })
					if i < 0 {
						rz.Rules = append(rz.Rules, RecordRule{Rule: set.Origin.Rule})
						i = len(rz.Rules) - 1
					}
					rz.Rules[i].Sets = append(rz.Rules[i].Sets, rs)
				}
				sr.Zones = append(sr.Zones, rz)
			}
		}
		out.Sources = append(out.Sources, sr)
		if held(src) {
			trial := mergeInto(x.ref, manifests(x.srcs, map[string]bool{src.ID: true}))
			hc := HeldChange{SourceID: src.ID, Name: src.Name, Revision: src.Revision, AcceptedRevision: src.AcceptedRevision, Reason: "policy",
				Changes: changed(deploy.ZoneDiffs(&rAcc.Plan, trial.Plan))}
			for _, c := range trial.Conflicts {
				if c.Involves(src.InstanceID) {
					hc.Conflicts++
				}
			}
			if src.Policy == PolicyAuto || hc.Conflicts > 0 {
				hc.Reason = "conflict"
			}
			out.Held = append(out.Held, hc)
		}
	}
	s.mu.Lock()
	if s.last != nil {
		l := *s.last
		out.LastDeploy = &l
	}
	s.mu.Unlock()
	switch {
	case x.applied == nil:
		if len(x.acc) > 0 {
			out.Waiting = &TelecomWaiting{Reason: "not_deployed", Detail: "Nothing is deployed yet: the records are in the draft; deploy it from Deployments.", Changes: []deploy.ZoneDiff{}}
		}
	default:
		if cs := changed(deploy.ZoneDiffs(x.applied, rAcc.Plan)); len(cs) > 0 {
			w := &TelecomWaiting{Reason: "pending", Detail: "The telecom sync deploys them now.", Changes: cs}
			switch {
			case len(rAcc.Conflicts) > 0:
				w.Reason, w.Detail = "conflicts", fmt.Sprintf("%d conflicts hold the deployment: resolve them below.", len(rAcc.Conflicts))
			case s.o.DNS.Running() != 0:
				w.Reason, w.Detail = "busy", "A DNS deployment is running; the sync deploys after it."
			case out.LastDeploy != nil && (out.LastDeploy.Status == "failed" || out.LastDeploy.Status == "refused"):
				w.Reason, w.Detail = "deploy_failed", out.LastDeploy.Error
			}
			out.Waiting = w
		}
	}
	return out, nil
}

func sameData(a, b []string) bool {
	if len(a) != len(b) {
		return false
	}
	x, y := slices.Clone(a), slices.Clone(b)
	for i := range x {
		x[i], y[i] = strings.ToLower(x[i]), strings.ToLower(y[i])
	}
	slices.Sort(x)
	slices.Sort(y)
	return slices.Equal(x, y)
}

func absName(owner, zone string) string {
	if owner == "@" {
		return zone + "."
	}
	return owner + "." + zone + "."
}

func scopeName(s string) string {
	if s == dnsplan.ScopeHostLocal {
		return s
	}
	return dnsplan.ScopeGlobal
}

func nonNilS(l []string) []string {
	if l == nil {
		return []string{}
	}
	return slices.Clone(l)
}

// ViewOf is a source as the API shows it.
func (s *Service) ViewOf(ctx context.Context, src *Source) SourceView {
	v := SourceView{ID: src.ID, Kind: src.Kind, InstanceID: src.InstanceID, Name: src.Name, Product: src.Product, Version: src.Version,
		Pin: src.Pin, LinkID: src.LinkID, Scopes: nonNilS(src.Scopes), Policy: src.Policy, State: src.State, PairedAt: src.PairedAt,
		PairedBy: src.PairedBy, LastHeartbeatAt: src.LastHeartbeatAt, LastSyncAt: src.LastSyncAt, LastError: src.LastError,
		LastErrorAt: src.LastErrorAt, Revision: src.Revision, AcceptedRevision: src.AcceptedRevision, AcceptedAt: src.AcceptedAt,
		Overrides: []telecom.Override{}, Notes: []string{}}
	if len(src.BaseURLs) > 0 {
		v.BaseURL = src.BaseURLs[0]
	}
	v.Resync = src.Resync
	v.Nodes = []SourceNode{}
	for _, n := range nodes(src) {
		ps := n.PinState
		if ps == "" {
			ps = PinUnknown
		}
		v.Nodes = append(v.Nodes, SourceNode{Node: n.Node, Hostname: n.Hostname, URL: n.BaseURL, Role: n.Role, RoleSeenAt: n.RoleSeenAt,
			Paired: n.Paired, Answering: n.key() == src.ActiveNode, LastAnswerAt: n.LastAnswerAt, LastError: n.LastError,
			LastErrorAt: n.LastErrorAt, Pin: n.Pin, PinState: ps, ClientAddresses: nonNilS(n.ClientAddresses)})
		if n.Node != "" {
			v.HA = true
		}
	}
	if len(src.PeerStatus) > 0 {
		var ps SourceLinkStatus
		if json.Unmarshal(src.PeerStatus, &ps) == nil {
			v.PeerLinkState = ps.LinkState
		}
	}
	x, err := s.state(ctx)
	if err != nil {
		return v
	}
	auth := telecom.AuthAddress(x.ref)
	for _, d := range generate(manifests([]*Source{src}, nil), auth) {
		v.Zones, v.Records, v.HostLocalView, v.Notes = len(d.Zones), d.Records(), d.View, d.Notes
	}
	r := mergeInto(x.ref, x.acc)
	for _, o := range r.Overrides {
		if o.Source == src.InstanceID {
			v.Overrides = append(v.Overrides, o)
		}
	}
	for _, c := range r.Conflicts {
		if c.Involves(src.InstanceID) {
			v.Conflicts++
		}
	}
	if held(src) {
		v.Held, v.HeldReason = true, "policy"
		trial := mergeInto(x.ref, manifests(x.srcs, map[string]bool{src.ID: true}))
		for _, c := range trial.Conflicts {
			if c.Involves(src.InstanceID) {
				v.HeldReason = "conflict"
				v.Conflicts++
			}
		}
		if src.Policy == PolicyAuto {
			v.HeldReason = "conflict"
		}
	}
	return v
}

// Approve accepts a source's held revision and deploys it (unless it
// conflicts). It returns the deployment's job (0: none).
func (s *Service) Approve(ctx context.Context, id string, actor audit.Actor) (uint64, error) {
	s.rmu.Lock()
	defer s.rmu.Unlock()
	x, err := s.state(ctx)
	if err != nil {
		return 0, err
	}
	i := slices.IndexFunc(x.srcs, func(src *Source) bool { return src.ID == id })
	if i < 0 {
		return 0, ErrNotFound
	}
	src := x.srcs[i]
	if !held(src) {
		return 0, ErrNothingHeld
	}
	trial := mergeInto(x.ref, manifests(x.srcs, map[string]bool{src.ID: true}))
	if slices.ContainsFunc(trial.Conflicts, func(c telecom.Conflict) bool { return c.Involves(src.InstanceID) }) {
		return 0, ErrConflicts
	}
	now := s.now()
	var rev int64
	if _, err := s.update(ctx, id, func(x *Source) error {
		x.AcceptedManifest, x.AcceptedRevision, x.AcceptedHash, x.AcceptedAt, rev = x.Manifest, x.Revision, x.ManifestHash, &now, x.Revision
		return nil
	}); err != nil {
		return 0, err
	}
	s.auditWrite(ctx, audit.Entry{Actor: actor, Action: "telecom.approve", TargetType: "source", TargetID: id,
		Details: map[string]any{"name": src.Name, "revision": rev}})
	s.mu.Lock()
	s.failedHash = ""
	s.mu.Unlock()
	return s.reconcileLocked(ctx, fmt.Sprintf("%s revision %d approved by %s", src.Name, rev, actor.Name), actor, nil)
}

// ResolveConflictRequest resolves a conflict.
type ResolveConflictRequest struct {
	Zone  string `json:"zone" minLength:"1" example:"5gc.mnc001.mcc001.3gppnetwork.org"`
	Owner string `json:"owner" minLength:"1" example:"amf"`
	Type  string `json:"type" minLength:"1" example:"A"`
	Keep  string `json:"keep" minLength:"1" example:"8d0c5a8e-3c1e-4a8e-9a43-1f0d6f5b2c11" doc:"admin: keep the administrator's (or imported) set, pinned; a source's instance ID: serve that source's version (pinned when other sources disagree); all: serve every version (a pinned set holding them all)"`
}

// Resolve resolves a conflict in the draft and, when the plan is
// deployed, in the plan in force too (a deployment, through the sync).
// It returns the deployment's job (0: none).
func (s *Service) Resolve(ctx context.Context, in ResolveConflictRequest, actor audit.Actor) (uint64, error) {
	s.rmu.Lock()
	defer s.rmu.Unlock()
	x, err := s.state(ctx)
	if err != nil {
		return 0, err
	}
	all := map[string]bool{}
	for _, src := range x.srcs {
		all[src.ID] = true
	}
	latest := manifests(x.srcs, all)
	var c *telecom.Conflict
	find := func(pl dnsplan.Plan, ms []acceptedManifest) {
		for _, k := range mergeInto(pl, ms).Conflicts {
			if c == nil && k.Zone == in.Zone && strings.EqualFold(k.Owner, in.Owner) && k.Type == strings.ToUpper(in.Type) {
				k := k
				c = &k
			}
		}
	}
	find(x.st.Plan, x.acc)
	if x.applied != nil {
		find(*x.applied, x.acc)
	}
	find(x.ref, latest)
	if c == nil {
		return 0, ErrNoConflict
	}
	draft, err := resolveIn(x.st.Plan, *c, in.Keep)
	if err != nil {
		return 0, err
	}
	if !samePlan(draft, x.st.Plan) {
		if _, err := s.o.DNS.SaveDraft(ctx, draft); err != nil {
			return 0, err
		}
	}
	var base *dnsplan.Plan
	if x.applied != nil {
		b, err := resolveIn(*x.applied, *c, in.Keep)
		if err != nil {
			return 0, err
		}
		base = &b
	}
	s.auditWrite(ctx, audit.Entry{Actor: actor, Action: "telecom.resolve", TargetType: "dns", TargetID: c.Zone,
		Details: map[string]any{"zone": c.Zone, "owner": c.Owner, "type": c.Type, "keep": in.Keep}})
	s.mu.Lock()
	s.failedHash = ""
	s.mu.Unlock()
	who := in.Keep
	if n, ok := x.names[in.Keep]; ok {
		who = n
	}
	return s.reconcileLocked(ctx, fmt.Sprintf("Conflict on %s %s resolved by %s: %s", c.Name, c.Type, actor.Name, who), actor, base)
}

// resolveIn applies a resolution to a plan (unchanged when the zone isn't
// in it).
func resolveIn(pl dnsplan.Plan, c telecom.Conflict, keep string) (dnsplan.Plan, error) {
	out := clone(pl)
	zi := slices.IndexFunc(out.Zones, func(z dnsplan.Zone) bool { return z.Name == c.Zone })
	same := func(s dnsplan.RRSet) bool { return strings.EqualFold(s.Owner, c.Owner) && s.Type == c.Type }
	var side *telecom.Side
	adminSide, sourceSides := false, 0
	for i := range c.Sides {
		sd := &c.Sides[i]
		if len(sd.Sources) == 0 {
			adminSide = true
		} else {
			sourceSides++
			if slices.Contains(sd.Sources, keep) {
				side = sd
			}
		}
	}
	switch {
	case keep == "admin":
		if !adminSide {
			return pl, ErrKeep
		}
		if zi < 0 {
			return pl, nil
		}
		z := &out.Zones[zi]
		for j := range z.Records {
			if same(z.Records[j]) && z.Records[j].Origin.Kind != dnsplan.OriginGenerated {
				z.Records[j].Pinned = true
			}
		}
	case keep == "all":
		var data []string
		for _, sd := range c.Sides {
			if sd.Scope != dnsplan.ScopeGlobal {
				return pl, fmt.Errorf("%w: a host-local version can't be served to everyone; keep one version", ErrKeep)
			}
			for _, d := range sd.Data {
				if !slices.Contains(data, d) {
					data = append(data, d)
				}
			}
		}
		if zi < 0 {
			return pl, nil
		}
		z := &out.Zones[zi]
		z.Records = slices.DeleteFunc(z.Records, func(s dnsplan.RRSet) bool { return same(s) && !s.Pinned })
		z.Records = append(z.Records, dnsplan.RRSet{Owner: c.Owner, Type: c.Type, Data: data, Pinned: true,
			Origin: dnsplan.Origin{Kind: dnsplan.OriginAdmin, Reason: "Every version of a conflict is served (the administrator's choice)"}})
	case side != nil:
		if zi < 0 {
			return pl, nil
		}
		z := &out.Zones[zi]
		z.Records = slices.DeleteFunc(z.Records, func(s dnsplan.RRSet) bool { return same(s) && !s.Pinned && overlapsSide(s, *side) })
		if sourceSides > 1 {
			set := dnsplan.RRSet{Owner: c.Owner, Type: c.Type, Data: slices.Clone(side.Data), Origin: side.Origin, Pinned: true}
			if side.Scope == dnsplan.ScopeHostLocal {
				set.Scope, set.Views = dnsplan.ScopeHostLocal, slices.Clone(side.Views)
			}
			z.Records = append(z.Records, set)
		}
	default:
		return pl, ErrKeep
	}
	return out, nil
}

func clone(pl dnsplan.Plan) dnsplan.Plan {
	b, _ := json.Marshal(pl)
	var out dnsplan.Plan
	_ = json.Unmarshal(b, &out)
	return out
}

func overlapsSide(s dnsplan.RRSet, sd telecom.Side) bool {
	if scopeName(s.Scope) == dnsplan.ScopeGlobal || sd.Scope == dnsplan.ScopeGlobal {
		return true
	}
	for _, v := range s.Views {
		if slices.Contains(sd.Views, v) {
			return true
		}
	}
	return false
}
