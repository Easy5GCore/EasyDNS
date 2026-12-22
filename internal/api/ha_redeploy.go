package api

import (
	"context"
	"fmt"
	"os"
	"strings"
	"time"

	"github.com/Easy5GCore/EasyCore-HA/hactl"
	"github.com/Easy5GCore/EasyDNS/internal/audit"
	"github.com/Easy5GCore/EasyDNS/internal/deploy"
	_ "github.com/Easy5GCore/EasyDNS/internal/haprod" // the HA module's EasyDNS names
	"github.com/Easy5GCore/EasyDNS/internal/jobs"
	"github.com/Easy5GCore/EasyDNS/internal/network"
)

// HARedeployer is the normal deployment of what is in force, for a node
// that joined or left an HA pair: the network model first (a node of a pair
// renders it without the floating addresses, a single node with them),
// then the DNS plan.
type HARedeployer interface {
	// ApplyNetwork applies the network model in force as this node renders
	// it now; detail says what changed.
	ApplyNetwork(ctx context.Context, reason string) (detail string, err error)
	// RedeployHA deploys the DNS plan in force (0: none was ever deployed).
	RedeployHA(ctx context.Context, reason string) (uint64, error)
}

// haActor is who the pair's redeploy is recorded as.
var haActor = audit.Actor{Type: "system", Name: "high availability"}

// NewHARedeployer is the HA redeploy of the network service and the DNS
// provisioner.
func NewHARedeployer(net *network.Service, dns *deploy.Provisioner) HARedeployer {
	return haRedeployer{net: net, dns: dns}
}

type haRedeployer struct {
	net *network.Service
	dns *deploy.Provisioner
}

func (r haRedeployer) ApplyNetwork(ctx context.Context, reason string) (string, error) {
	if r.net == nil {
		return "no network service", nil
	}
	a := haActor
	a.Name += " (" + reason + ")"
	res, err := r.net.ApplyInForce(ctx, a)
	if err != nil {
		return "", err
	}
	if !res.Changed {
		return "the network files were already as this node renders them", nil
	}
	d := fmt.Sprintf("network change %s kept", res.TxID)
	if len(res.Files) > 0 {
		d += ": " + strings.Join(res.Files, ", ")
	}
	if res.Firewall {
		d += " (firewall reloaded)"
	}
	return d, nil
}

func (r haRedeployer) RedeployHA(ctx context.Context, reason string) (uint64, error) {
	if r.dns == nil {
		return 0, nil
	}
	pl, ok := r.dns.Applied(ctx)
	if !ok {
		return 0, nil
	}
	return r.dns.Deploy(ctx, deploy.DeployRequest{Plan: pl, KeepDraft: true, Actor: haActor, Source: deploy.SourceDeploy,
		Title: "Redeploy the DNS configuration for high availability", Trigger: reason})
}

// HARedeployFiles are the request and report files (tests change them).
var HARedeployFiles = struct{ Request, Status string }{hactl.RedeployRequestFile, hactl.RedeployStatusFile}

// haRedeployPoll is how often the deployment job is checked.
var haRedeployPoll = 2 * time.Second

// JobGetter reads a job (jobs.Runner).
type JobGetter interface {
	Get(ctx context.Context, id uint64) (*jobs.Job, error)
}

// FinishHARedeploy takes a redeploy request of the pairing commands
// (easydns-agent ha adopt, join, dissolve, as root) when the API starts in
// normal mode: it applies the network model in force and deploys the DNS
// plan in force through the normal path and reports in the status file,
// which the command waits for. The request is removed once the
// deployment ended (either way); a request the API cannot read is reported
// failed and removed.
func FinishHARedeploy(ctx context.Context, core HARedeployer, runner JobGetter, log interface {
	Info(string, ...any)
	Warn(string, ...any)
	Error(string, ...any)
}) {
	req, ok, err := hactl.ReadRedeployRequest(HARedeployFiles.Request)
	if !ok && err == nil {
		return
	}
	report := func(s hactl.RedeployStatus) {
		s.ID, s.Updated = req.ID, time.Now().UTC()
		if err := hactl.WriteRedeployStatus(HARedeployFiles.Status, s); err != nil {
			log.Warn("HA redeploy: writing the report failed", "err", err)
		}
	}
	done := func(s hactl.RedeployStatus) {
		report(s)
		if err := os.Remove(HARedeployFiles.Request); err != nil && !os.IsNotExist(err) {
			log.Warn("HA redeploy: removing the request failed", "err", err)
		}
	}
	if err != nil {
		log.Error("HA redeploy: unreadable request", "err", err)
		done(hactl.RedeployStatus{State: hactl.RedeployFailed, Error: err.Error()})
		return
	}
	log.Info("HA redeploy: applying the network in force", "request", req.ID, "reason", req.Reason)
	report(hactl.RedeployStatus{State: hactl.RedeployStarted, Detail: "applying the network configuration in force"})
	netDetail, err := core.ApplyNetwork(ctx, req.Reason)
	if err != nil {
		if ctx.Err() != nil {
			return // the request stays: the next start takes it again
		}
		log.Error("HA redeploy: the network could not be applied", "err", err)
		done(hactl.RedeployStatus{State: hactl.RedeployFailed, Error: "The network configuration could not be applied: " + err.Error()})
		return
	}
	log.Info("HA redeploy: network applied; deploying the DNS plan in force", "network", netDetail)
	jobID, err := core.RedeployHA(ctx, req.Reason)
	if err != nil {
		log.Error("HA redeploy: the deployment didn't start", "err", err)
		done(hactl.RedeployStatus{State: hactl.RedeployFailed, Error: "The deployment didn't start: " + err.Error()})
		return
	}
	if jobID == 0 {
		done(hactl.RedeployStatus{State: hactl.RedeployDone, Detail: "network: " + netDetail + "; no DNS plan was ever deployed: nothing to redeploy"})
		return
	}
	report(hactl.RedeployStatus{State: hactl.RedeployStarted, JobID: jobID, Detail: fmt.Sprintf("job %d", jobID)})
	waiting := ""
	for {
		select {
		case <-ctx.Done():
			return // the request stays: the next start takes it again
		case <-time.After(haRedeployPoll):
		}
		j, err := runner.Get(ctx, jobID)
		if err != nil {
			continue
		}
		if j.FinishedAt == nil {
			if d := networkWait(j); d != "" && d != waiting {
				waiting = d
				report(hactl.RedeployStatus{State: hactl.RedeployStarted, JobID: jobID,
					Detail: fmt.Sprintf("job %d: %s. Sign in and keep it on the Network page, or it is rolled back and the deployment fails", jobID, d)})
			}
			continue
		}
		if j.Status == jobs.StatusSucceeded {
			log.Info("HA redeploy: done", "job", jobID)
			done(hactl.RedeployStatus{State: hactl.RedeployDone, JobID: jobID, Detail: fmt.Sprintf("deployed (job %d)", jobID)})
		} else {
			log.Error("HA redeploy: the deployment failed", "job", jobID, "err", j.Error)
			done(hactl.RedeployStatus{State: hactl.RedeployFailed, JobID: jobID, Error: fmt.Sprintf("the deployment (job %d) failed: %s", jobID, j.Error)})
		}
		return
	}
}
