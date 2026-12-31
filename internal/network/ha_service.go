package network

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/netip"
	"slices"
	"time"

	"github.com/Easy5GCore/EasyDNS/internal/agentapi"
	"github.com/Easy5GCore/EasyDNS/internal/audit"
)

// ErrNoModel means no network configuration was ever confirmed, so there is
// nothing for a role to render.
var ErrNoModel = errors.New("no network configuration has been confirmed yet")

// RoleFiles renders what a role of an HA node needs: frr.conf for the role
// and cost (the same renderer and inputs as a deployment, so a later
// deployment's delta keeps them), and the floating addresses by persistent
// file. Secrets are substituted, so the result never leaves the controller.
func (s *Service) RoleFiles(ctx context.Context, h HA) (RoleFiles, error) {
	m, err := s.saved(ctx)
	if err != nil {
		return RoleFiles{}, err
	}
	if m == nil {
		return RoleFiles{}, ErrNoModel
	}
	out := RoleFiles{Floating: h.FloatingFiles(*m)}
	out.Links = floatingLinks(RenderHA(*m, &h), out.Floating)
	if m.Routing == nil {
		return out, nil
	}
	files := RenderFRR(*m, FRRInput{Guard: guardExtra(*m, Admin{}), ExporterPort: s.exporterPort(ctx), HA: &h, CorePools: s.corePoolPrefixes(ctx)})
	names := SecretPlaceholders(files.Conf)
	values := map[string]string{}
	if len(names) > 0 {
		if s.secrets == nil {
			return RoleFiles{}, errors.New("the secret store is not connected to the network service")
		}
		slices.Sort(names)
		if values, err = s.secrets.GetMany(ctx, names); err != nil {
			return RoleFiles{}, err
		}
	}
	conf, missing := SubstituteSecrets(files.Conf, values)
	if len(missing) > 0 {
		return RoleFiles{}, fmt.Errorf("routing secrets missing: %v", missing)
	}
	out.FRRConf = conf
	out.Daemons = files.Daemons
	return out, nil
}

// StandbyResult is what ApplyStandby did.
type StandbyResult struct {
	// Changed: files or the firewall changed and the change was kept.
	Changed bool
	// Files are the networkd files written, changed or removed.
	Files []string
	// Firewall: the ruleset was (re)loaded.
	Firewall bool
	// TxID is the agent's transaction.
	TxID string
}

// ApplyStandby puts the confirmed network model, as this node renders it
// (its own identity, the floating addresses left to the HA controller, the
// pair link), on the standby node of an HA pair, with its firewall. It never
// touches FRR (the controller applies the role's frr.conf) and writes
// nothing to the database (a standby's is a read-only replica), so it
// records no history and no audit entry. The change is kept at once when
// this node's management address is still on the host afterwards, and
// rolled back otherwise. An interface of the model that this host lacks is
// refused before anything is written.
func (s *Service) ApplyStandby(ctx context.Context) (StandbyResult, error) {
	var res StandbyResult
	h, err := s.ha()
	if err != nil {
		return res, err
	}
	if h == nil {
		return res, errors.New("not a node of a high-availability pair")
	}
	m, err := s.saved(ctx)
	if err != nil {
		return res, err
	}
	if m == nil {
		return res, ErrNoModel
	}
	return s.applyStandby(ctx, *m, h)
}

// applyStandby is ApplyStandby of the model m (this node's identity applied).
func (s *Service) applyStandby(ctx context.Context, model Model, h *HA) (StandbyResult, error) {
	return s.applyRendered(ctx, model, h, "HA standby: render the pair's network configuration", "high availability (standby rendering)", false)
}

// ApplyInForce puts the confirmed network model on this node as it renders
// now and keeps it at once: the pair's HA redeploy after a node joined or
// left a pair (easydns-agent ha adopt, join, dissolve). On a node of a pair
// the floating addresses leave the persistent files (the HA controller
// holds them under /run while the node is active) and the pair link is
// rendered; frr.conf is the controller's. On a single node (a dissolved
// pair) the floating addresses are back in the persistent files and FRR is
// rendered from the routing settings again. The model is unchanged, so no
// history entry is made; the change is audited as network.ha_redeploy.
// Nothing confirmed yet: nothing to apply (Changed false, no error).
func (s *Service) ApplyInForce(ctx context.Context, actor audit.Actor) (StandbyResult, error) {
	var res StandbyResult
	h, err := s.ha()
	if err != nil {
		return res, err
	}
	m, err := s.saved(ctx)
	if err != nil || m == nil {
		return res, err
	}
	summary := "HA redeploy: the network configuration in force as a single node"
	if h != nil {
		summary = "HA redeploy: the network configuration in force for the pair"
	}
	res, err = s.applyRendered(ctx, *m, h, summary, actor.Name, h == nil)
	if s.audit != nil && (res.Changed || err != nil) {
		result, errText := audit.ResultSuccess, ""
		if err != nil {
			result, errText = audit.ResultFailure, err.Error()
		}
		_ = s.audit.Write(context.WithoutCancel(ctx), audit.Entry{Actor: actor, Action: "network.ha_redeploy", TargetType: "network", TargetID: res.TxID,
			Result: result, Error: errText, Details: map[string]any{"summary": summary, "files": res.Files, "firewall": res.Firewall, "paired": h != nil}})
	}
	return res, err
}

// applyRendered applies model as this node renders it (h nil: a single
// node) and keeps it at once when the node's management address is still
// there (a single node: when the change applied). routing also renders FRR
// from the model (a single node only: a pair's frr.conf is the
// controller's).
func (s *Service) applyRendered(ctx context.Context, model Model, h *HA, summary, actor string, routing bool) (StandbyResult, error) {
	var res StandbyResult
	m := &model
	st, err := s.agent.NetState(ctx)
	if err != nil {
		return res, err
	}
	if st.Pending != nil {
		return res, fmt.Errorf("network change %s is waiting for confirmation", st.Pending.ID)
	}
	have := map[string]bool{}
	for _, l := range st.Links {
		have[l.Name] = true
	}
	var missing []string
	for _, f := range m.Interfaces {
		if f.Kind == KindEthernet && !have[f.Name] {
			missing = append(missing, f.Name)
		}
	}
	if len(missing) > 0 {
		return res, fmt.Errorf("the pair's network configuration uses interfaces this node lacks: %v (both nodes need the same interface names)", missing)
	}
	rendered := RenderHA(*m, h)
	prev := map[string]string{}
	for _, f := range st.ManagedFiles {
		prev[f.Name] = f.Content
	}
	files := make([]agentapi.NetFile, 0, len(rendered))
	changed := map[string]bool{}
	for _, f := range rendered {
		files = append(files, agentapi.NetFile{Name: f.Name, Content: f.Content})
		if before, ok := prev[f.Name]; !ok || before != f.Content {
			changed[f.Name] = true
		}
	}
	for name := range prev {
		if !slices.ContainsFunc(rendered, func(f Rendered) bool { return f.Name == name }) {
			changed[name] = true
		}
	}
	fw := s.firewallRuleset(ctx, *m)
	res.Firewall = fw != nil && (*fw != st.Firewall || (*fw != "" && !st.FirewallActive))
	var nr *agentapi.NetRouting
	if routing {
		p := &Preview{Problems: []string{}, Warnings: []string{}, Files: []FileChange{}}
		ra, err := s.previewRouting(ctx, st, *m, *m, Admin{}, nil, p)
		if err != nil {
			return res, err
		}
		if len(p.Problems) > 0 {
			return res, fmt.Errorf("routing: %v", p.Problems)
		}
		if ra != nil && p.Changed {
			nr = ra.req
		}
	}
	if len(changed) == 0 && !res.Firewall && nr == nil && st.Owned {
		return res, nil
	}
	var names []FileChange
	for name := range changed {
		res.Files = append(res.Files, name)
		names = append(names, FileChange{Name: name, Status: "changed"})
	}
	slices.Sort(res.Files)
	var links []string
	for _, f := range m.Interfaces {
		links = append(links, f.Name)
	}
	reconfigure := linksWithChangedFiles(names, links)
	if !st.Owned {
		reconfigure = links
	}
	meta, _ := json.Marshal(txMeta{Model: *m, Actor: actor, RoutingTouched: nr != nil})
	t, err := s.agent.NetApply(ctx, agentapi.NetApplyRequest{Files: files, Delete: []string{}, Reconfigure: reconfigure, Takeover: !st.Owned,
		TimeoutSec: 120, Meta: string(meta), Summary: summary, Firewall: fw, Routing: nr})
	if err != nil {
		return res, err
	}
	res.TxID = t.ID
	if h != nil {
		ok, why := s.managementKept(ctx, h.Node.Management)
		if !ok {
			_, rerr := s.agent.NetRollback(context.WithoutCancel(ctx), t.ID)
			return res, errors.Join(fmt.Errorf("rolled back network change %s: %s", t.ID, why), rerr)
		}
	}
	if _, err := s.agent.NetCommit(ctx, t.ID); err != nil {
		_, _ = s.agent.NetRollback(context.WithoutCancel(ctx), t.ID)
		return res, err
	}
	res.Changed = true
	return res, nil
}

// managementKept waits a little for this node's management address to be
// configured again after a network change.
func (s *Service) managementKept(ctx context.Context, mgmt netip.Addr) (bool, string) {
	why := "the management address " + mgmt.String() + " is gone from this host"
	for i := 0; i < 15; i++ {
		st, err := s.agent.NetState(ctx)
		if err == nil {
			for _, l := range st.Links {
				for _, a := range l.Addresses {
					if p, err := netip.ParsePrefix(a.CIDR); err == nil && p.Addr() == mgmt {
						return true, ""
					}
				}
			}
		} else {
			why = err.Error()
		}
		select {
		case <-ctx.Done():
			return false, ctx.Err().Error()
		case <-time.After(time.Second):
		}
	}
	return false, why
}
