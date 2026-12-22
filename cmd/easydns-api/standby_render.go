package main

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"os"
	"os/signal"
	"strconv"
	"syscall"
	"time"

	"github.com/Easy5GCore/EasyCore-HA/ha"
	"github.com/Easy5GCore/EasyCore-HA/hactl"
	"github.com/Easy5GCore/EasyCore-HA/hanode"
	"github.com/Easy5GCore/EasyDNS/internal/agentapi"
	"github.com/Easy5GCore/EasyDNS/internal/appconfig"
	"github.com/Easy5GCore/EasyDNS/internal/db"
	"github.com/Easy5GCore/EasyDNS/internal/deploy"
	"github.com/Easy5GCore/EasyDNS/internal/hadns"
	"github.com/Easy5GCore/EasyDNS/internal/hapeer"
	"github.com/Easy5GCore/EasyDNS/internal/logging"
	"github.com/Easy5GCore/EasyDNS/internal/network"
	"github.com/Easy5GCore/EasyDNS/internal/secrets"
	"github.com/Easy5GCore/EasyDNS/internal/secretstore"
)

// gtidWait is how long the render waits for replication to reach the
// request's GTID (seconds; MASTER_GTID_WAIT's timeout).
const gtidWait = 60

// runRenderStandby renders the standby HA node's network and DNS from the
// replicated data once (easydns-ha-render.service: after a join, on a
// timer, and for the active node's render requests over the pair link). It
// reads the request (hapeer.Files.Request) if there is one, reports in
// hapeer.Files.Status (started, then done or failed with the zones and
// what was done), waits for replication to reach the request's GTID, applies
// the host network as this node renders it, then BIND (hadns). Read-only: no
// migration, no seeding, no job, no history, no audit and no database write
// (the standby's database is a replica). A failure exits non-zero (the join
// shows the journal's tail).
func runRenderStandby(cfgPath string) error {
	cfg, err := appconfig.Load(cfgPath)
	if err != nil {
		return err
	}
	log := logging.New(logging.Options{Level: logging.ParseLevel(cfg.Log.Level), JSON: cfg.Log.JSON})
	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()

	ctl := hactl.Control{}
	// Active, or on the way to or from it: the controller owns the host
	// then (it also stops this service when it promotes the node).
	active := func() bool {
		if _, err := os.Stat(hanode.ActiveMarker); err == nil {
			return true
		}
		m, err := ctl.Mode()
		if err != nil || m.Active {
			return true
		}
		st, fresh, _ := ctl.ReadStatus()
		return fresh && (st.Role == ha.RolePromoting || st.Role == ha.RoleDemoting)
	}
	if !ctl.Paired() {
		fmt.Println("single node: nothing to render")
		return nil
	}
	if active() {
		fmt.Println("this node is active: its files come from deployments")
		return nil
	}
	mode, err := ctl.Mode()
	if err != nil {
		return err
	}

	req, hasReq, err := hapeer.ReadRequest(hapeer.Files.Request)
	if err != nil {
		log.Warn("standby render: unreadable request (rendering without one)", "err", err)
		_ = os.Remove(hapeer.Files.Request)
		req, hasReq = hapeer.RenderRequest{}, false
	}
	r := &renderRun{log: log, st: hapeer.RenderStatus{ID: req.ID, State: hapeer.StateStarted, Started: time.Now().UTC(),
		GTID: req.GTID, Version: req.Version, Zones: []hapeer.ZoneSerial{}, Lines: []string{}}}
	if hasReq {
		r.line("request %s: version %d", req.ID, req.Version)
	} else {
		r.line("no request: a periodic render")
	}
	r.write()
	err = r.render(ctx, cfg, mode.Node, req, active)
	if ctx.Err() != nil && err == nil {
		err = errors.New("the render was stopped")
	}
	r.finish(err)
	if hasReq {
		if rerr := hapeer.RemoveRequest(hapeer.Files.Request, req.ID); rerr != nil {
			log.Warn("standby render: removing the request", "err", rerr)
		}
	}
	for _, l := range r.st.Lines {
		fmt.Println(l)
	}
	if errors.Is(err, errBecameActive) {
		fmt.Println("this node is not the standby (it became active): nothing rendered")
		return nil
	}
	if err != nil {
		return err
	}
	fmt.Println("standby network and DNS rendered from the replicated data")
	return nil
}

// errBecameActive: the node became active during the render.
var errBecameActive = errors.New("this node became active during the render: its files come from deployments now")

// renderRun is one render and its report.
type renderRun struct {
	log *slog.Logger
	st  hapeer.RenderStatus
}

func (r *renderRun) line(f string, a ...any) { r.st.Lines = append(r.st.Lines, fmt.Sprintf(f, a...)) }

func (r *renderRun) write() {
	if err := hapeer.WriteStatus(hapeer.Files.Status, r.st); err != nil {
		r.log.Warn("standby render: writing the report", "err", err)
	}
}

func (r *renderRun) finish(err error) {
	now := time.Now().UTC()
	r.st.Finished = &now
	r.st.State = hapeer.StateDone
	if err != nil {
		r.st.State, r.st.Error = hapeer.StateFailed, err.Error()
	}
	r.write()
}

// render waits for replication, applies the network and renders BIND.
func (r *renderRun) render(ctx context.Context, cfg appconfig.Config, node hanode.Node, req hapeer.RenderRequest, active func() bool) error {
	kek, err := secrets.LoadKEK(cfg.Secrets.KEKCredential, cfg.Secrets.KEKFile)
	if err != nil {
		return fmt.Errorf("load key-encryption key: %w", err)
	}
	box, err := secrets.New(kek)
	clear(kek)
	if err != nil {
		return err
	}
	database, err := db.Open(ctx, cfg.Database)
	if err != nil {
		return fmt.Errorf("database: %w", err)
	}
	defer database.Close()

	if req.GTID != "" {
		if err := waitGTID(ctx, database, req.GTID); err != nil {
			return err
		}
		r.line("replication reached %s", req.GTID)
	}
	if active() {
		return errBecameActive
	}

	agent := agentapi.NewClient(cfg.Agent.Socket)
	store := secretstore.New(database, box)
	// Read-only services: no audit log, no job runner, no history.
	prov := deploy.New(deploy.Options{Store: deploy.NewSQLStore(database), Log: r.log})
	netSvc := network.NewService(database, agent, nil, netServices(cfg, &prov))
	netSvc.SetSecrets(store)
	netSvc.SetFRRExporterPort(func(context.Context) int { return frrExporterPort })
	if _, port, err := net.SplitHostPort(cfg.HTTP.Listen); err == nil {
		if p, err := strconv.Atoi(port); err == nil {
			netSvc.SetAPIPort(p)
		}
	}
	nres, err := netSvc.ApplyStandby(ctx)
	switch {
	case errors.Is(err, network.ErrNoModel):
		r.line("network: no network configuration was confirmed yet: nothing applied")
	case err != nil:
		return fmt.Errorf("network: %w", err)
	case nres.Changed:
		r.line("network: change %s kept (%d file(s), firewall reloaded: %t)", nres.TxID, len(nres.Files), nres.Firewall)
	default:
		r.line("network: already as this node renders it")
	}
	if active() {
		return errBecameActive
	}

	rep, err := hadns.RenderStandby(ctx, hadns.Deps{DB: database, Secrets: store, Agent: agent, Log: r.log, Node: node, Request: req, Active: active})
	if rep != nil {
		r.st.Lines = append(r.st.Lines, rep.Lines...)
		if rep.Zones != nil {
			r.st.Zones = rep.Zones
		}
	}
	if errors.Is(err, hadns.ErrBecameActive) {
		return errBecameActive
	}
	return err
}

// waitGTID waits until the replica has applied pos (MASTER_GTID_WAIT: 0
// reached, -1 timeout, NULL when the wait could not run).
func waitGTID(ctx context.Context, database *sql.DB, pos string) error {
	var res sql.NullInt64
	if err := database.QueryRowContext(ctx, "SELECT MASTER_GTID_WAIT(?, ?)", pos, gtidWait).Scan(&res); err != nil {
		return fmt.Errorf("replication position %s: %w", pos, err)
	}
	switch {
	case !res.Valid:
		return fmt.Errorf("replication position %s could not be waited for (is replication running?)", pos)
	case res.Int64 == -1:
		return fmt.Errorf("replication is behind: position %s not reached within %d s", pos, gtidWait)
	case res.Int64 != 0:
		return fmt.Errorf("replication position %s: MASTER_GTID_WAIT answered %d", pos, res.Int64)
	}
	return nil
}
