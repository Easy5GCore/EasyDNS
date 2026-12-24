package api

import (
	"context"
	"errors"
	"net/http"
	"net/netip"
	"os"
	"time"

	"github.com/danielgtaylor/huma/v2"

	"github.com/Easy5GCore/EasyDNS/internal/auth"
	"github.com/Easy5GCore/EasyDNS/internal/cluster"
	"github.com/Easy5GCore/EasyDNS/internal/dnsplan"
	"github.com/Easy5GCore/EasyDNS/internal/haendpoint"
	"github.com/Easy5GCore/EasyDNS/internal/sources"
	"github.com/Easy5GCore/EasyDNS/internal/version"
)

// The cluster view (EasyCore's easycore.cluster/v1): the whole stack's pairs
// as the packet core sees them, with EasyDNS's own pair replaced by this
// node's local, fresher view. The active node reads the core (GET /link/dns,
// live); the standby has no database and no link, so it serves what the
// active node signs (GET /ha/cluster-report over the pair link) and falls
// back to its own pair when the active node cannot be read.

// ClusterReader reads the core's cluster view (sources.Service.Cluster).
type ClusterReader interface {
	Cluster(ctx context.Context) (*cluster.Model, time.Time, error)
}

// clusterReader is the reader in use: Deps.Cluster, else the sources.
func (s *Server) clusterReader() ClusterReader {
	if s.d.Cluster != nil {
		return s.d.Cluster
	}
	if s.d.Sources != nil {
		return s.d.Sources
	}
	return nil
}

// clusterModel is GET /ha/cluster on the active node and on a single node,
// with every pair's switch for this node.
func (s *Server) clusterModel(ctx context.Context) *cluster.Model {
	local := s.localCluster(ctx, true)
	r := s.clusterReader()
	if r == nil {
		m := cluster.Fallback(local, sources.ErrNoSource.Error(), time.Now())
		s.annotateSwitch(ctx, m, nil, time.Time{}, sources.ErrNoSource)
		return m
	}
	core, at, err := r.Cluster(ctx)
	var m *cluster.Model
	switch {
	case err == nil && core != nil:
		m = cluster.Merge(core, local)
	case errors.Is(err, sources.ErrNoSource):
		m = cluster.Fallback(local, sources.ErrNoSource.Error(), time.Now())
	default:
		if err == nil {
			err = errors.New("no view")
		}
		m = cluster.Fallback(local, "the core's cluster view could not be read: "+err.Error(), time.Now())
	}
	s.annotateSwitch(ctx, m, core, at, err)
	return m
}

// standbyClusterModel is GET /ha/cluster on the standby: the active node's
// signed model, or this node's own pair with the others unknown.
func (s *Server) standbyClusterModel(ctx context.Context) *cluster.Model {
	m := s.standbyClusterView(ctx)
	noSwitchHere(m, cluster.SwitchStandby)
	return m
}

// standbyClusterView is the standby's model before its switch is set.
func (s *Server) standbyClusterView(ctx context.Context) *cluster.Model {
	local := s.localCluster(ctx, false)
	e := s.d.Endpoints
	if e == nil {
		return cluster.Fallback(local, "this node cannot reach the active EasyDNS node", time.Now())
	}
	base, _, ok := e.peerBase(ctx)
	if !ok {
		return cluster.Fallback(local, "this node cannot reach the active EasyDNS node", time.Now())
	}
	key, err := e.endpointKey(ctx)
	if err != nil {
		return cluster.Fallback(local, "the active node's cluster view could not be read: "+err.Error(), time.Now())
	}
	var m cluster.Model
	if err := haendpoint.FetchClusterReport(ctx, base, key, &m); err != nil {
		return cluster.Fallback(local, "the active node's cluster view could not be read: "+err.Error(), time.Now())
	}
	// The active node's model holds every pair (its own dns pair too).
	return cluster.Merge(&m, pairOf(&m, local))
}

// pairOf is the dns entry of m (the active node's own view), else local.
func pairOf(m *cluster.Model, local cluster.Pair) cluster.Pair {
	for _, p := range m.Pairs {
		if p.Kind == cluster.KindDNS {
			return p
		}
	}
	return local
}

// localCluster builds EasyDNS's own pair from this node's HA controller
// status, its HA identity and its service addresses. active: the database
// and the DNS plan are reachable (the standby has neither: its service
// addresses and name server names stay empty).
func (s *Server) localCluster(ctx context.Context, active bool) cluster.Pair {
	l := cluster.Local{Now: time.Now(), Self: "a"}
	var plan *dnsplan.Plan
	if active && s.d.DNS != nil {
		if st, err := s.d.DNS.Load(ctx); err == nil {
			plan = st.Applied
			if plan == nil {
				plan = &st.Plan
			}
		}
	}
	mode, err := s.d.HA.Mode()
	if err != nil {
		p := cluster.Unknown(cluster.KindDNS, "this node's HA identity is unreadable: "+err.Error())
		p.Source = "local"
		return p
	}
	if !mode.Paired {
		host, _ := os.Hostname()
		l.Nodes = []cluster.LocalNode{{ID: "a", Hostname: host, Version: version.Version}}
		l.Auth, l.Recursive = serviceAddrs(plan, false)
		return l.Pair()
	}
	n := mode.Node
	l.Paired, l.Self = true, string(n.ID)
	ns := nameServers(plan)
	l.Nodes = []cluster.LocalNode{
		{ID: string(n.ID), Hostname: n.Hostname, Management: addrText(n.Management), Transit: addrText(n.Transit), Loopback: addrText(n.Loopback),
			Link: addrText(n.Link), NSName: ns[string(n.ID)], Version: version.Version},
		{ID: string(n.Peer.ID), Hostname: n.Peer.Hostname, Management: addrText(n.Peer.Management), Transit: addrText(n.Peer.Transit),
			Loopback: addrText(n.Peer.Loopback), Link: addrText(n.Peer.Link), NSName: ns[string(n.Peer.ID)]},
	}
	st, fresh, _ := s.d.HA.ReadStatus()
	if fresh {
		l.SelfRole, l.PeerRole = string(st.Role), string(st.Peer.Role)
		l.PeerLost, l.PeerSeenLink, l.PeerSeenMgmt = st.Peer.Lost, st.Peer.SeenLink, st.Peer.SeenMgmt
	} else {
		l.Degraded, l.Reason = true, "the HA controller is not publishing a status"
	}
	if active && s.d.PairState != nil {
		if ps, err := s.d.PairState.PairState(ctx); err == nil && ps != nil && ps.Degraded {
			l.Degraded = true
			l.Reason = ps.Reason
			if l.Reason == "" {
				l.Reason = ps.ReasonCode
			}
		}
	}
	if fresh {
		// This node's own view of the pair link: the peer's controller was
		// heard on it recently.
		up := !st.Peer.SeenLink.IsZero() && l.Now.Sub(st.Peer.SeenLink) < linkFreshFor
		l.LinkUp = cluster.Bool(up)
	}
	if peer := s.peerNodeReport(ctx); peer != nil {
		l.PeerVersion = peer.Version
		l.PeerLinkUp = cluster.Bool(peer.LinkUp)
	}
	l.Auth, l.Recursive = serviceAddrs(plan, true)
	return l.Pair()
}

// linkFreshFor is how recently the peer must have been heard on the pair link
// for this node to call the link up.
const linkFreshFor = 30 * time.Second

// peerNodeReport asks the peer for its own facts (version, link) over the
// same signed channel as the other pair reports; nil when it cannot be read.
func (s *Server) peerNodeReport(ctx context.Context) *haendpoint.NodeReport {
	e := s.d.Endpoints
	if e == nil {
		return nil
	}
	base, _, ok := e.peerBase(ctx)
	if !ok {
		return nil
	}
	key, err := e.endpointKey(ctx)
	if err != nil {
		return nil
	}
	fetch := e.FetchNode
	if fetch == nil {
		fetch = haendpoint.FetchNodeReport
	}
	var r haendpoint.NodeReport
	if err := fetch(ctx, base, key, &r); err != nil {
		return nil
	}
	return &r
}

// ownNodeReport is this node's signed report for its peer.
func (s *Server) ownNodeReport(ctx context.Context) (haendpoint.Signed, int, error) {
	e := s.d.Endpoints
	if e == nil {
		return haendpoint.Signed{}, http.StatusNotFound, errEndpointNotPaired
	}
	mode, err := e.HA.Mode()
	if err != nil || !mode.Paired {
		return haendpoint.Signed{}, http.StatusNotFound, errEndpointNotPaired
	}
	key, err := e.endpointKey(ctx)
	if err != nil {
		return haendpoint.Signed{}, http.StatusServiceUnavailable, errors.New("the endpoint key: " + err.Error())
	}
	r := haendpoint.NodeReport{Node: string(mode.Node.ID), Version: version.Version}
	if st, fresh, _ := e.HA.ReadStatus(); fresh {
		r.LinkUp = !st.Peer.SeenLink.IsZero() && time.Since(st.Peer.SeenLink) < linkFreshFor
	}
	sg, err := haendpoint.SignNodeReport(key, r)
	if err != nil {
		return sg, http.StatusInternalServerError, err
	}
	return sg, http.StatusOK, nil
}

// standbyNodeReport serves GET /api/v1/ha/node-report on the standby.
func (s *Server) standbyNodeReport(w http.ResponseWriter, req *http.Request, writeJSON func(http.ResponseWriter, any)) {
	sg, status, err := s.ownNodeReport(req.Context())
	if err != nil {
		writeProblem(w, problem(status, "ha.node_report", err.Error()))
		return
	}
	writeJSON(w, sg)
}

// nameServers maps a node id to the first name server it serves (the plan's
// server.name_servers: ns1 on node a, ns2 on node b).
func nameServers(p *dnsplan.Plan) map[string]string {
	out := map[string]string{}
	if p == nil {
		return out
	}
	for _, ns := range p.Server.NameServers {
		if _, ok := out[ns.Node]; !ok {
			out[ns.Node] = ns.Name
		}
	}
	return out
}

// serviceAddrs are the authoritative and the recursive service addresses of
// the plan: on a pair the floating listeners (they move with the active
// node), else the server's own listeners (loopback and unspecified ones
// left out).
func serviceAddrs(p *dnsplan.Plan, paired bool) (auth, recursive []string) {
	if p == nil {
		return nil, nil
	}
	seenA, seenR := map[string]bool{}, map[string]bool{}
	for _, l := range p.Server.Listeners {
		a, err := netip.ParseAddr(l.Address)
		if err != nil || a.IsLoopback() || a.IsUnspecified() {
			continue
		}
		if paired && l.Node != dnsplan.NodeFloating {
			continue
		}
		if !paired && l.Node != "" && l.Node != dnsplan.NodeFloating {
			continue
		}
		if (l.Role == dnsplan.RoleAuth || l.Role == dnsplan.RoleBoth) && !seenA[l.Address] {
			seenA[l.Address] = true
			auth = append(auth, l.Address)
		}
		if (l.Role == dnsplan.RoleRecursive || l.Role == dnsplan.RoleBoth) && !seenR[l.Address] {
			seenR[l.Address] = true
			recursive = append(recursive, l.Address)
		}
	}
	return auth, recursive
}

func (s *Server) registerHACluster() {
	type clusterOut struct{ Body cluster.Model }
	type reportOut struct{ Body haendpoint.Signed }
	huma.Register(s.api, huma.Operation{OperationID: "getHACluster", Method: http.MethodGet, Path: "/ha/cluster", Tags: []string{"ha"},
		Summary: "The whole stack's high-availability pairs (the EasyCore cluster view)",
		Description: "The cluster model easycore.cluster/v1: four pairs in the order core, ims, epdg, dns, each with its state, active node, floating addresses and nodes, in the same shape the packet core serves. " +
			"The core's own, EasyIMS's and the ePDG's pairs come from the packet core this EasyDNS is linked to (read live from its link, falling back to the last view it sent); " +
			"EasyDNS's own pair is this node's local, fresher view (source local). Without a core link, with a core that sends no cluster view, or when it cannot be read, the other three pairs " +
			"answer state unknown with the reason. Lists are never null. The standby serves the same answer without a sign-in, from the active node's signed report. Needs ha.read."},
		func(ctx context.Context, _ *struct{}) (*clusterOut, error) {
			if _, err := haAuthorize(ctx, auth.PermHARead); err != nil {
				return nil, err
			}
			return &clusterOut{Body: *s.clusterModel(ctx)}, nil
		})
	huma.Register(s.api, huma.Operation{OperationID: "getHANodeReport", Method: http.MethodGet, Path: "/ha/node-report", Tags: []string{"ha"},
		Summary: "This node's own facts, signed for its peer (public)",
		Description: "Needs no sign-in; the standby serves it too. The version this node runs and whether it hears its peer on the pair link, with a MAC under a key both nodes derive from the pair key. " +
			"The active node reads the standby's report so the cluster view shows the standby's version and link. A single node answers 404."},
		func(ctx context.Context, _ *struct{}) (*reportOut, error) {
			sg, status, err := s.ownNodeReport(ctx)
			if err != nil {
				return nil, huma.NewError(status, err.Error())
			}
			return &reportOut{Body: sg}, nil
		})
	huma.Register(s.api, huma.Operation{OperationID: "getHAClusterReport", Method: http.MethodGet, Path: "/ha/cluster-report", Tags: []string{"ha"},
		Summary: "The active node's cluster view, signed for its peer (public)",
		Description: "Needs no sign-in. The cluster model (see GET /ha/cluster) and a MAC under a key both nodes derive from the pair key. The standby reads it over the pair link and serves it as its own GET /ha/cluster " +
			"(it has no database and no core link). A single node answers 404 ha.not_paired."},
		func(ctx context.Context, _ *struct{}) (*reportOut, error) {
			e := s.d.Endpoints
			if e == nil {
				return nil, huma.NewError(http.StatusNotFound, "this node is not part of a high-availability pair")
			}
			if mode, err := e.HA.Mode(); err != nil || !mode.Paired {
				return nil, huma.NewError(http.StatusNotFound, errEndpointNotPaired.Error())
			}
			key, err := e.endpointKey(ctx)
			if err != nil {
				return nil, huma.NewError(http.StatusServiceUnavailable, "the endpoint key: "+err.Error())
			}
			sg, err := haendpoint.SignClusterReport(key, s.clusterModel(ctx))
			if err != nil {
				return nil, huma.Error500InternalServerError(err.Error())
			}
			return &reportOut{Body: sg}, nil
		})
}

// standbyCluster serves GET /api/v1/ha/cluster on the standby.
func (s *Server) standbyCluster(w http.ResponseWriter, req *http.Request, writeJSON func(http.ResponseWriter, any)) {
	writeJSON(w, s.standbyClusterModel(req.Context()))
}
