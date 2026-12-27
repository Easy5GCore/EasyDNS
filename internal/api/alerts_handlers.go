package api

import (
	"context"
	"net/http"
	"time"

	"github.com/danielgtaylor/huma/v2"

	"github.com/Easy5GCore/EasyDNS/internal/alerts"
	"github.com/Easy5GCore/EasyDNS/internal/auth"
)

// alertTracker keeps when each condition was first seen, for "since".
var alertTracker alerts.Tracker

func haForAlerts(b HAStatusBody) *alerts.HA {
	if !b.Paired {
		return nil
	}
	st := b.Status
	h := &alerts.HA{Role: string(st.Role), Stale: b.Stale, Isolated: st.Isolated, Unseeded: st.Unseeded, PeerLost: st.Peer.Lost,
		PeerBadMAC: st.Peer.BadMAC, HealthOK: st.Health.OK, HealthText: st.Health.Detail, Failing: st.Health.Failing,
		Invariants: st.Health.Invariants, NeedReseed: st.NeedReseed > 0}
	for _, a := range st.Alerts {
		h.Alerts = append(h.Alerts, alerts.HAAlert{Key: a.Key, Level: a.Level, Text: a.Text, Since: a.Since})
	}
	return h
}

// alertInput reads the node's current state for the rules.
func (s *Server) alertInput(ctx context.Context) alerts.Input {
	in := alerts.Input{Now: time.Now().UTC(), Standby: s.standby}
	known := s.knownUnits()
	names := make([]string, 0, len(known))
	for u := range known {
		names = append(names, u)
	}
	if us, err := s.d.Agent.Units(ctx, names); err != nil {
		in.UnitsErr = true
	} else {
		for _, u := range us {
			in.Units = append(in.Units, alerts.Unit{Name: u.Name, Title: known[u.Name][1], LoadState: u.LoadState, ActiveState: u.ActiveState,
				SubState: u.SubState, UnitFileState: u.UnitFileState})
		}
	}
	seen := map[uint64]bool{}
	for _, m := range []string{"/", "/var/lib", "/var/log"} {
		if f, ok := statfs(m); ok && !seen[f.Total<<20^f.Free] {
			seen[f.Total<<20^f.Free] = true
			in.Disks = append(in.Disks, alerts.Disk{Mount: f.Mount, Total: f.Total, Free: f.Free})
		}
	}
	if s.d.TLS != nil {
		if ci, err := s.d.TLS.Info(); err == nil {
			in.CertNotAfter = ci.NotAfter
		}
	}
	in.HA = haForAlerts(haStatusBody(ctx, s.d.HA))
	if up, err := s.d.Agent.OSUpdates(ctx); err == nil {
		in.RebootRequired = up.RebootRequired
		in.RestartServices = up.Services
	}
	return in
}

func (s *Server) registerAlerts() {
	huma.Register(s.api, huma.Operation{OperationID: "getActiveAlerts", Method: http.MethodGet, Path: "/alerts/active", Tags: []string{"alerts"},
		Summary: "This node's active alerts: services down, pair health, disk space, certificate expiry",
		Description: "Computed from the node's current state at each call; the node sends no notifications and keeps no history. The shape is EasyIMS's GET /alerts/active: " +
			"rule, key, title, detail, severity, since (when this node first saw the condition), firing (always true), last_sent (always zero) and rule_title. " +
			"Rules: service_down, health_warn, ha_state, disk_low (warning at 85 percent, critical at 95), cert_expiry (warning under 30 days, critical under 7 or expired), os_restart_pending. " +
			"Served on a standby to the owner token. EasyManager reads it from every node and holds the channels, rules, acknowledgements and silences. Needs system.read."},
		func(ctx context.Context, _ *struct{}) (*struct{ Body []alerts.Alert }, error) {
			if _, err := require(ctx, auth.PermSystemRead); err != nil {
				return nil, err
			}
			ctx, cancel := context.WithTimeout(ctx, 8*time.Second)
			defer cancel()
			out := alertTracker.Apply(alerts.Evaluate(s.alertInput(ctx)), time.Now().UTC())
			return &struct{ Body []alerts.Alert }{Body: out}, nil
		})
}
