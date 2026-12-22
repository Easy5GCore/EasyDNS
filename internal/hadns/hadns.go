// Package hadns is the DNS (BIND) part of an EasyDNS high-availability
// pair on each node: the node's identity as the DNS plan renders it
// (NodeFor), the standby node's rendering from the replicated database
// (RenderStandby: the same plan the active node deployed, with this node's
// own listeners, its secondaries of the active's signed and dynamic zones
// over the pair link, and the serials of the replicated deploy state), and
// the HA controller's hook that keeps named matching the node's role
// (RoleHook). The standby render is called by easydns-api
// -ha-render-standby (easydns-ha-render.service) and writes nothing to the
// database (it is a read-only replica).
package hadns

import (
	"context"
	"database/sql"
	"errors"
	"log/slog"
	"os"

	"github.com/Easy5GCore/EasyCore-HA/hanode"

	"github.com/Easy5GCore/EasyDNS/internal/agentapi"
	"github.com/Easy5GCore/EasyDNS/internal/deploy"
	"github.com/Easy5GCore/EasyDNS/internal/dnsplan"
	"github.com/Easy5GCore/EasyDNS/internal/hapeer"
	_ "github.com/Easy5GCore/EasyDNS/internal/haprod" // the HA module's EasyDNS names
	"github.com/Easy5GCore/EasyDNS/internal/secretstore"
)

// NodeFrom is node n of a pair as the DNS plan renders it in role
// (dnsplan.NodeActive or dnsplan.NodeStandby): its id, its loopback and
// HA link address and its peer's. The pair's internal TSIG key keeps its
// defaults (dnsplan.HAKeyName, secret dnsplan.HAKeySecretRef).
func NodeFrom(n hanode.Node, role string) dnsplan.Node {
	return dnsplan.Node{Self: string(n.ID), Role: role, Loopback: n.Loopback, PeerLoopback: n.Peer.Loopback, Link: n.Link, PeerLink: n.Peer.Link}
}

// NodeFor is this host's node identity (node.yaml) as the DNS plan renders
// it in role; ok is false on a single node (the zero node renders a
// standalone server).
func NodeFor(role string) (dnsplan.Node, bool, error) {
	n, err := hanode.LoadOrNil(hanode.Path)
	if err != nil || n == nil {
		return dnsplan.Node{}, false, err
	}
	return NodeFrom(*n, role), true, nil
}

// CurrentRole is this node's role as the controller made it: active while
// the active marker exists, else standby.
func CurrentRole() string {
	if _, err := os.Stat(hanode.ActiveMarker); err == nil {
		return dnsplan.NodeActive
	}
	return dnsplan.NodeStandby
}

// Deps are what a standby render uses.
type Deps struct {
	// DB is the read-only replica of the pair's database.
	DB *sql.DB
	// Secrets is the secret store (with the key-encryption key): TSIG and
	// DNSSEC material is decrypted here and handed to the agent only.
	Secrets *secretstore.Store
	// Agent writes the files and runs BIND's checks and rndc as root.
	Agent *agentapi.Client
	// Log is the render's logger (never log a key or a secret).
	Log *slog.Logger
	// Node is this node's identity (node.yaml).
	Node hanode.Node
	// Request is the active node's request (zero for a timer run).
	Request hapeer.RenderRequest
	// Active reports whether this node became active meanwhile (the render
	// then stops: the active node's files come from deployments).
	Active func() bool
	// RoleFile is bind-role.json ("": hapeer.RoleFile).
	RoleFile string
}

// Report is what a render did.
type Report struct {
	// Lines say what was done, one per step (no secret).
	Lines []string
	// Zones are the zones the standby serves now, with their serials (a
	// secondary's as loaded; 0 while it transfers).
	Zones []hapeer.ZoneSerial
}

// ErrBecameActive: the node became active before the render started.
var ErrBecameActive = errors.New("this node became active: its files come from deployments now")

// RenderStandby renders BIND's configuration for this standby node from
// the replicated plan in force (deploy.RenderNode in the standby role):
// BIND checks it, the agent installs it (the /etc/bind files replaced
// whole), named must serve every primary zone with the replicated serial
// on the node's own listeners (else the previous files are put back), and
// the secondaries of the active's signed and dynamic zones are reported as
// they load; after a role change (the view named served was not the
// standby's) they are transferred again first. bind-role.json records the
// standby view (or the failure).
func RenderStandby(ctx context.Context, d Deps) (*Report, error) {
	out := &Report{Lines: []string{}, Zones: []hapeer.ZoneSerial{}}
	if d.Active != nil && d.Active() {
		return out, ErrBecameActive
	}
	roleFile := d.RoleFile
	if roleFile == "" {
		roleFile = hapeer.RoleFile
	}
	log := d.Log
	if log == nil {
		log = slog.Default()
	}
	prov := deploy.New(deploy.Options{Store: deploy.NewSQLStore(d.DB), Agent: d.Agent, Secrets: d.Secrets, Log: log, RoleFile: roleFile})
	return renderStandby(ctx, prov, NodeFrom(d.Node, dnsplan.NodeStandby), roleFile, out)
}

// renderer is the provisioner's node render (tests fake it).
type renderer interface {
	RenderNode(ctx context.Context, req deploy.NodeRequest) (*deploy.NodeReport, error)
}

func renderStandby(ctx context.Context, prov renderer, node dnsplan.Node, roleFile string, out *Report) (*Report, error) {
	prev, ok, _ := hapeer.ReadBindRole(roleFile)
	retransfer := !ok || prev.Role != dnsplan.NodeStandby
	rep, err := prov.RenderNode(ctx, deploy.NodeRequest{Node: node, Retransfer: retransfer})
	if rep != nil {
		out.Lines = append(out.Lines, rep.Lines...)
		for _, z := range rep.Zones {
			out.Zones = append(out.Zones, hapeer.ZoneSerial{Zone: z.Zone, View: z.View, Serial: z.Serial})
		}
	}
	return out, err
}
