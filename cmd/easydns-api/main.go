// Command easydns-api serves the EasyDNS web UI and REST API. It runs as
// the unprivileged easydns user; privileged operations go through
// easydns-agent.
package main

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"flag"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"strconv"
	"sync"
	"sync/atomic"
	"syscall"
	"time"

	"github.com/Easy5GCore/EasyCore-HA/diag"
	"github.com/Easy5GCore/EasyCore-HA/hactl"
	"github.com/Easy5GCore/EasyDNS/internal/agentapi"
	"github.com/Easy5GCore/EasyDNS/internal/api"
	"github.com/Easy5GCore/EasyDNS/internal/appconfig"
	"github.com/Easy5GCore/EasyDNS/internal/audit"
	"github.com/Easy5GCore/EasyDNS/internal/auth"
	"github.com/Easy5GCore/EasyDNS/internal/catalog"
	"github.com/Easy5GCore/EasyDNS/internal/configengine"
	"github.com/Easy5GCore/EasyDNS/internal/db"
	"github.com/Easy5GCore/EasyDNS/internal/deploy"
	"github.com/Easy5GCore/EasyDNS/internal/dnscatalog"
	"github.com/Easy5GCore/EasyDNS/internal/dnsplan"
	"github.com/Easy5GCore/EasyDNS/internal/hadns"
	"github.com/Easy5GCore/EasyDNS/internal/hapeer"
	_ "github.com/Easy5GCore/EasyDNS/internal/haprod" // the HA module's EasyDNS names, before anything reads them
	"github.com/Easy5GCore/EasyDNS/internal/hasync"
	"github.com/Easy5GCore/EasyDNS/internal/jobs"
	"github.com/Easy5GCore/EasyDNS/internal/live"
	"github.com/Easy5GCore/EasyDNS/internal/logging"
	"github.com/Easy5GCore/EasyDNS/internal/logs"
	"github.com/Easy5GCore/EasyDNS/internal/network"
	"github.com/Easy5GCore/EasyDNS/internal/osnode"
	"github.com/Easy5GCore/EasyDNS/internal/owner"
	"github.com/Easy5GCore/EasyDNS/internal/relenv"
	"github.com/Easy5GCore/EasyDNS/internal/relnode"
	"github.com/Easy5GCore/EasyDNS/internal/secrets"
	"github.com/Easy5GCore/EasyDNS/internal/secretstore"
	"github.com/Easy5GCore/EasyDNS/internal/sources"
	"github.com/Easy5GCore/EasyDNS/internal/tlsutil"
	"github.com/Easy5GCore/EasyDNS/internal/version"
	"github.com/Easy5GCore/EasyDNS/internal/ws"
)

// frrExporterPort is prometheus-frr-exporter's port (L3 mode).
const frrExporterPort = 9342

// exitModeChange is the exit status of an API that stops because its HA mode
// changed (standby to active or back): the unit restarts it on that status
// (RestartForceExitStatus) without counting a failure (SuccessExitStatus).
const exitModeChange = 75

var errModeChange = errors.New("high-availability role changed; restarting in the other mode")

func main() {
	cfgPath := flag.String("config", "", "configuration file (default /etc/easydns/easydns.yaml or $EASYDNS_CONFIG)")
	showVersion := flag.Bool("version", false, "print the version and exit")
	dumpSpec := flag.Bool("openapi", false, "print the OpenAPI document and exit")
	renderStandby := flag.Bool("ha-render-standby", false, "render this standby HA node's network and DNS from the replicated data once and exit (easydns-ha-render.service)")
	flag.Parse()
	if *showVersion {
		fmt.Println(version.Version, version.Commit)
		return
	}
	if *dumpSpec {
		b, err := api.OpenAPISpec()
		if err != nil {
			fmt.Fprintln(os.Stderr, "easydns-api:", err)
			os.Exit(1)
		}
		os.Stdout.Write(append(b, '\n'))
		return
	}
	if *renderStandby {
		if err := runRenderStandby(*cfgPath); err != nil {
			fmt.Fprintln(os.Stderr, "easydns-api:", err)
			os.Exit(1)
		}
		return
	}
	if err := run(*cfgPath); err != nil {
		fmt.Fprintln(os.Stderr, "easydns-api:", err)
		if errors.Is(err, errModeChange) {
			// Straight into the other mode: no systemd restart delay.
			// Only when that fails does the unit restart it (exit 75).
			if xerr := reexecSelf(); xerr != nil {
				fmt.Fprintln(os.Stderr, "easydns-api: restarting in place failed (systemd restarts it):", xerr)
			}
			os.Exit(exitModeChange)
		}
		os.Exit(1)
	}
}

func run(cfgPath string) error {
	cfg, err := appconfig.Load(cfgPath)
	if err != nil {
		return err
	}
	log := logging.New(logging.Options{Level: logging.ParseLevel(cfg.Log.Level), JSON: cfg.Log.JSON})
	slog.SetDefault(log)
	log.Info("starting", "version", version.Version, "commit", version.Commit, "listen", cfg.HTTP.Listen)

	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()

	// High availability: a paired node whose controller does not publish the
	// role "active" runs as the standby (no database access at all: its
	// MariaDB is a read-only replica). A single node (no node.yaml) is
	// unchanged.
	ctl := hactl.Control{}
	mode, err := ctl.Mode()
	if err != nil {
		return fmt.Errorf("high availability: %w", err)
	}
	if mode.Standby() {
		return runStandby(ctx, cfg, log, ctl)
	}
	var modeChanged atomic.Bool
	if mode.Paired {
		go func() {
			if watchMode(ctx, ctl.Mode, time.Now, true, modeTick, modeUpAfter, modeDown) {
				log.Warn("this node is no longer active: restarting as the standby")
				modeChanged.Store(true)
				stop()
			}
		}()
	}

	kek, err := secrets.LoadKEK(cfg.Secrets.KEKCredential, cfg.Secrets.KEKFile)
	if err != nil {
		return fmt.Errorf("load key-encryption key: %w", err)
	}
	box, err := secrets.New(kek)
	if err != nil {
		return err
	}
	clear(kek)

	database, err := db.Open(ctx, cfg.Database)
	if err != nil {
		return fmt.Errorf("database: %w", err)
	}
	defer database.Close()
	if err := db.Migrate(ctx, database); err != nil {
		return fmt.Errorf("migrate: %w", err)
	}

	authSvc := auth.NewService(database, box, cfg.Auth)
	if err := authSvc.SeedBuiltinRoles(ctx); err != nil {
		return fmt.Errorf("seed roles: %w", err)
	}
	auditLog := audit.New(database)
	// Entries written where the audit log could not be (this node's
	// standby API, the root CLI): imported now that it can be, and every
	// 30 s while the API runs (the CLI spools on a running single node).
	importSpool := func(n int, err error) {
		if err != nil {
			log.Warn("audit spool", "imported", n, "err", err)
		} else {
			log.Info("audit spool imported", "entries", n)
		}
	}
	if n, err := auditLog.ImportSpool(ctx, audit.SpoolPath(cfg.StateDir)); n > 0 || err != nil {
		importSpool(n, err)
	}
	go audit.WatchSpool(ctx, audit.SpoolPath(cfg.StateDir), 30*time.Second, auditLog.Write, importSpool)
	// What this node, as a standby, could not send to the active node (its
	// owner-token scope's audit entries): written to its own log now.
	if n, err := auditLog.ImportSpool(ctx, audit.QueuePath(cfg.StateDir)); n > 0 || err != nil {
		importSpool(n, err)
	}
	go audit.WatchSpool(ctx, audit.QueuePath(cfg.StateDir), 30*time.Second, auditLog.Write, importSpool)
	hub := ws.NewHub(log)
	runner := jobs.NewRunner(database, hub, log)
	if err := runner.RecoverInterrupted(ctx); err != nil {
		log.Warn("recover interrupted jobs", "err", err)
	}
	agent := agentapi.NewClient(cfg.Agent.Socket)
	store := secretstore.New(database, box)
	// High availability, active node: the pair's internal TSIG key (zone
	// transfers between the nodes) exists before any DNS deployment.
	if mode.Paired {
		if created, err := hasync.EnsureKey(ctx, store); err != nil {
			log.Error("high availability: the pair's internal TSIG key", "err", err)
		} else if created {
			log.Info("high availability: created the pair's internal TSIG key", "secret", dnsplan.HAKeySecretRef)
		}
	}
	// Workflows that run as jobs use the traced agent: every privileged
	// operation they make is recorded in the job's detailed log.
	traced := jobs.Trace(agent)
	engine := configengine.New(database, traced, store, runner, auditLog, hub, log, configengine.DefaultComponents())
	// The firewall knows the web UI's listener and the DNS listeners of the
	// plan in force (TCP and UDP from anywhere: named's ACLs decide who
	// gets answers and recursion). Network changes wait while the DNS plan
	// deploys (netSvc.SetGuard).
	var dnsProv *deploy.Provisioner
	netSvc := network.NewService(database, agent, auditLog, netServices(cfg, &dnsProv))
	// An HA node opens the API's port on the pair link to its peer.
	if _, port, err := net.SplitHostPort(cfg.HTTP.Listen); err == nil {
		if p, err := strconv.Atoi(port); err == nil {
			netSvc.SetAPIPort(p)
		}
	}
	// Dynamic routing: keys and passwords in the secret store, each change
	// as a job, and the FRR exporter's port.
	netSvc.SetSecrets(store)
	netSvc.SetJobs(runner)
	netSvc.SetFRRExporterPort(func(context.Context) int { return frrExporterPort })

	// The DNS plan provisioner: the draft, its deployment through BIND's
	// checks and the agent, the plan's history and its TSIG secrets. A fresh
	// install has no plan deployed: named stays disabled until the first
	// deployment.
	bindCat, err := catalog.Default()
	if err != nil {
		return fmt.Errorf("BIND option catalog: %w", err)
	}
	dnsCat, err := dnscatalog.New(bindCat)
	if err != nil {
		return fmt.Errorf("BIND option catalog: %w", err)
	}
	// On a node of a pair the plan renders for this node (the active
	// node's view) and every deployment brings the standby along (the pair
	// deploy, hasync).
	dnsOpts := deploy.Options{Store: deploy.NewSQLStore(database), Agent: traced, Engine: engine, Secrets: store, Jobs: runner,
		Audit: auditLog, Firewall: netSvc, Catalog: dnsCat, Log: log, RoleFile: hapeer.RoleFile}
	var pair *hasync.Pair
	if mode.Paired {
		apiPort := 0
		if _, port, err := net.SplitHostPort(cfg.HTTP.Listen); err == nil {
			apiPort, _ = strconv.Atoi(port)
		}
		pair = &hasync.Pair{Store: hasync.SQLStore{DB: database},
			Peer: &hapeer.Client{Port: apiPort, Key: agent.HAEndpointKey, Token: agent.HAStandbyRenderToken},
			PeerLost: func(ctx context.Context) bool {
				st, stale, err := ctl.Status(ctx)
				return err == nil && !stale && st.Peer.Lost
			},
			GTID: hasync.GTID(database), Secrets: store, RoleFile: hapeer.RoleFile, RedeployFile: api.HARedeployFiles.Request, Log: log}
		dnsOpts.Node = func(context.Context) (dnsplan.Node, error) {
			n, _, err := hadns.NodeFor(hadns.CurrentRole())
			return n, err
		}
		dnsOpts.Pair = pair
	}
	dnsProv = deploy.New(dnsOpts)
	if pair != nil {
		pair.DNS = dnsProv
	}
	netSvc.SetGuard(dnsProv.Busy)

	// The paired appliances (EasyOpen5GS cores): their DNS manifests are
	// followed and merged into the DNS plan; conflicts and edited generated
	// sets hold deployment.
	srcSvc := sources.New(sources.Options{Store: sources.NewSQLStore(database), Secrets: store, DNS: dnsProv, Audit: auditLog, Log: log,
		Version: version.Version, UIURL: uiURL(cfg.HTTP.Listen, cfg.HTTP.Insecure)})
	if err := srcSvc.Load(ctx); err != nil {
		log.Warn("paired appliances: load", "err", err)
	}
	dnsProv.SetChecks(srcSvc.Checks)
	dnsProv.SetDraftHook(srcSvc.DraftHook)
	// The FRR import always accepts the paired cores' UE pools (their data
	// networks), so EasyDNS tracks a core's pools without a frozen accept
	// list: a pool added to the core is accepted on the next render.
	netSvc.SetCorePools(func(context.Context) []network.CorePool {
		pools := srcSvc.CorePools()
		out := make([]network.CorePool, 0, len(pools))
		for _, p := range pools {
			out = append(out, network.CorePool{DNN: p.Name, Subnet: p.Subnet})
		}
		return out
	})

	// Ownership by EasyOpen5GS: the owner code, the claim, the owned areas.
	ownerSvc := owner.New(owner.Options{DB: database, Box: box, Accounts: authSvc, Audit: auditLog, Instance: srcSvc.InstanceID,
		Version: version.Version, Log: log})
	if err := ownerSvc.EnsureOwnerRole(ctx); err != nil {
		log.Warn("owner role: could not set the owner account's role", "err", err)
	}

	known := map[string]bool{"easydns-api.service": true, "easydns-agent.service": true}
	for _, c := range engine.Components() {
		for _, u := range c.Units {
			known[u] = true
		}
	}
	logSvc := logs.NewService(database, agent, store, auditLog, engine.Components, log)
	hub.SetStreamStarter(api.LogStreamStarter(agent, func(u string) bool { return known[u] }, logSvc.StartStream))

	setup, err := newSetupToken(ctx, cfg.StateDir, authSvc, log)
	if err != nil {
		return err
	}

	tlsStore, err := setupTLS(ctx, cfg, log)
	if err != nil {
		return err
	}
	// Claim at birth: an owner preseed the installer left becomes the offer.
	takeOwnerPreseed(ctx, cfg, ownerSvc, tlsStore, log)

	deps := api.Deps{
		Config: cfg, DB: database, Auth: authSvc, Audit: auditLog, Agent: agent, Jobs: runner, Hub: hub, Network: netSvc, TLS: tlsStore,
		Config2: engine, Secrets: store, Log: log, SetupToken: setup.get, SetupDone: setup.done, Logs: logSvc,
		DNS: dnsProv, CoreSites: api.DNSCoreSites(dnsProv), Rotator: api.DNSRotator(dnsProv), Sources: srcSvc,
		HA:    ctl,
		Owner: ownerSvc,
	}
	if pair != nil {
		deps.PairState, deps.StandbySync = pair, pair
	}
	// An HA pair's API endpoints: this node's record, and the peer's read
	// and verified every minute.
	deps.OSNode = newOSNode(cfg, agent)
	deps.Diag = newDiag(cfg, agent)
	deps.Releases = newReleases(cfg, agent) // the release-push upgrade (/system/releases, /system/upgrade)
	deps.Endpoints = api.NewEndpoints(cfg.HTTP.Listen, tlsStore, ctl, agent)
	go deps.Endpoints.Peer.Run(ctx, log.Info)
	apiServer := api.NewServer(deps)
	handler := apiServer.Handler()
	// Live status: one shared poller per status topic while a browser
	// subscribes; event sources call live.Changed.
	liveMgr := live.New(hub, nil)
	apiServer.LiveManager(liveMgr)
	hub.SetStreamStarter(liveMgr.Starter(api.LogStreamStarter(agent, func(u string) bool { return known[u] }, logSvc.StartStream)))
	hub.SetInitial(liveMgr.Current)
	live.SetDefault(liveMgr)
	go apiServer.WatchHARole(ctx)

	_ = auditLog.Write(ctx, audit.Entry{Actor: audit.SystemActor, Action: "system.start", Details: map[string]any{"version": version.Version}})

	var bg sync.WaitGroup
	bg.Add(5)
	// The config-file watcher records edits made outside EasyDNS. After
	// a full restore (ADR-0032) the restored plan is redeployed first;
	// the watcher starts once that is done.
	// After a full restore the restored DNS plan is deployed again.
	restored := api.FinishRestore(ctx, agent, dnsProv, runner, auditLog, log)
	// The paired appliances' sync starts once a restored plan is back.
	go func() {
		select {
		case <-restored:
		case <-ctx.Done():
			return
		}
		if err := srcSvc.Start(ctx); err != nil {
			log.Error("paired appliances: start", "err", err)
		}
	}()
	go func() {
		defer bg.Done()
		select {
		case <-restored:
		case <-ctx.Done():
			return
		}
		// A node that became active takes the DNS side of the role over
		// first (the job holds the dns component, so the watcher does not
		// take the standby rendering for hand edits; the takeover records
		// this node's files as the base).
		if pair != nil {
			pair.Start(ctx)
		}
		engine.Watch(ctx, 20*time.Second)
	}()
	// High availability, active node: the standby catches up with the
	// version in force (and a takeover that failed is tried again).
	if pair != nil {
		bg.Add(1)
		go func() {
			defer bg.Done()
			select {
			case <-restored:
			case <-ctx.Done():
				return
			}
			pair.Run(ctx)
		}()
	}
	// High availability: the pairing commands (adopt, join, dissolve) ask
	// for the normal deployment of what is in force (a node that joined or
	// left a pair renders differently): the network, then the DNS plan;
	// after a restore's redeployment, if any.
	bg.Add(1)
	go func() {
		defer bg.Done()
		select {
		case <-restored:
		case <-ctx.Done():
			return
		}
		api.FinishHARedeploy(ctx, api.NewHARedeployer(netSvc, dnsProv, agent), runner, log)
	}()
	// Scheduled backups (ADR-0034): starts the jobs of the Backup & restore schedule.
	bg.Add(1)
	go func() { defer bg.Done(); apiServer.RunBackupSchedule(ctx) }()
	// Routing neighbor states, for the events list and the pending
	// change's job log.
	go func() { defer bg.Done(); netSvc.WatchRouting(ctx) }()
	// Re-mask secret values stored in the history under older masking
	// rules, once per rules version (counts only in the log and audit).
	go func() {
		defer bg.Done()
		rep, err := engine.ScrubHistoryOnce(ctx)
		switch {
		case err != nil:
			log.Error("history scrub failed", "err", err)
		case rep != nil:
			log.Info("history scrub done", "rules_version", rep.RulesVersion, "rows_changed", rep.RowsChanged,
				"values_masked", rep.ValuesMasked, "kept_in_store", rep.Kept, "remaining", rep.Remaining, "audit_records_flagged", rep.AuditRecords)
		}
	}()
	// Log shipping runs here, reading the journal through the agent: the
	// private keys stay in this process (decrypted from the secret store
	// only when used) and the root agent never talks to remote servers.
	go func() { defer bg.Done(); logSvc.Run(ctx) }()
	go func() {
		defer bg.Done()
		t := time.NewTicker(10 * time.Minute)
		defer t.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-t.C:
				if err := authSvc.PurgeExpiredSessions(ctx); err != nil {
					log.Warn("purge sessions", "err", err)
				}
			}
		}
	}()

	srv := &http.Server{
		Addr:              cfg.HTTP.Listen,
		Handler:           handler,
		ReadHeaderTimeout: 10 * time.Second,
		IdleTimeout:       120 * time.Second,
		ErrorLog:          slog.NewLogLogger(log.Handler(), slog.LevelWarn),
	}
	lns := linkListeners(cfg, mode, log)
	if cfg.HTTP.Insecure {
		log.Warn("serving plain HTTP (http.insecure is set); use only for development")
	}
	watchListen(ctx, log, cfg, tlsStore, func() { modeChanged.Store(true); stop() })
	errCh := serve(ctx, log, srv, lns, cfg, tlsStore)

	select {
	case <-ctx.Done():
	case err := <-errCh:
		if !errors.Is(err, http.ErrServerClosed) {
			stop()
			bg.Wait()
			return err
		}
	}
	log.Info("shutting down")
	shCtx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	_ = srv.Shutdown(shCtx)
	bg.Wait()
	runner.Wait()
	if modeChanged.Load() {
		return errModeChange
	}
	return nil
}

// setupToken guards first-run administrator creation: while no user exists
// a random token is written to <state>/setup-token (mode 0600, readable by
// whoever installed the appliance) and must be presented to the setup
// wizard. It's removed once the first administrator exists.
type setupToken struct {
	mu    sync.Mutex
	token string
	path  string
	log   *slog.Logger
}

func newSetupToken(ctx context.Context, stateDir string, a *auth.Service, log *slog.Logger) (*setupToken, error) {
	st := &setupToken{path: filepath.Join(stateDir, "setup-token"), log: log}
	n, err := a.UserCount(ctx)
	if err != nil {
		return nil, err
	}
	if n > 0 {
		_ = os.Remove(st.path)
		_ = os.Remove(st.hashPath())
		return st, nil
	}
	// A preseeded token (the installer's answers file, setup_token_sha256):
	// only its hash is on the node, and the clear token is the manager's.
	if h, ok := api.ReadSetupTokenHash(st.hashPath()); ok {
		st.token = h
		log.Warn("no administrator exists yet: create one with the preseeded setup token", "hash_file", st.hashPath())
		return st, nil
	}
	if b, err := os.ReadFile(st.path); err == nil && len(b) >= 32 {
		st.token = string(trimNL(b))
	} else {
		raw := make([]byte, 24)
		if _, err := rand.Read(raw); err != nil {
			return nil, err
		}
		st.token = hex.EncodeToString(raw)
		if err := os.MkdirAll(stateDir, 0o750); err != nil {
			return nil, err
		}
		if err := os.WriteFile(st.path, []byte(st.token+"\n"), 0o600); err != nil {
			return nil, fmt.Errorf("write setup token: %w", err)
		}
	}
	log.Warn("no administrator exists yet: open the web UI and enter the setup token", "token_file", st.path)
	return st, nil
}

// hashPath is where a preseeded token's SHA-256 is kept.
func (s *setupToken) hashPath() string { return s.path + ".sha256" }

func trimNL(b []byte) []byte {
	for len(b) > 0 && (b[len(b)-1] == '\n' || b[len(b)-1] == '\r' || b[len(b)-1] == ' ') {
		b = b[:len(b)-1]
	}
	return b
}

func (s *setupToken) get() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.token
}

func (s *setupToken) done() {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.token = ""
	for _, p := range []string{s.path, s.hashPath()} {
		if err := os.Remove(p); err != nil && !errors.Is(err, os.ErrNotExist) {
			s.log.Warn("remove setup token", "err", err)
		}
	}
}

// netServices is what EasyDNS listens on, for the network service's checks
// and firewall: the web UI, and the DNS listeners of the plan in force.
func netServices(cfg appconfig.Config, prov **deploy.Provisioner) func(ctx context.Context) network.Services {
	return func(ctx context.Context) network.Services {
		out := network.Services{}
		if host, port, err := net.SplitHostPort(currentListen(cfg)); err == nil {
			out.UIListen = net.JoinHostPort(host, port)
			out.Bindings = append(out.Bindings, network.Binding{Address: host, UsedBy: "The EasyDNS web UI", Proto: "tcp", Ports: port, From: network.FromMgmt})
		}
		if p := *prov; p != nil {
			if pl, ok := p.Applied(ctx); ok {
				node, _, _ := hadns.NodeFor(dnsplan.NodeActive)
				out.Bindings = append(out.Bindings, dnsBindings(pl, node)...)
			}
		}
		return out
	}
}

// dnsBindings are the firewall bindings of a plan's listeners as node n
// renders them (loopback ones need none): on a node of a pair its own and
// the floating ones (the pair link's DNS has the HA rules).
func dnsBindings(pl *dnsplan.Plan, n dnsplan.Node) []network.Binding {
	var out []network.Binding
	ls := pl.Server.Listeners
	if n.Paired() {
		ls = dnsplan.ListenersFor(*pl, n)
	}
	for _, l := range ls {
		if n.Paired() && l.Address == n.Link.String() {
			continue
		}
		ip := net.ParseIP(l.Address)
		if ip == nil || ip.IsLoopback() {
			continue
		}
		port := l.Port
		if port == 0 {
			port = 53
		}
		used := "DNS (named, authoritative)"
		switch l.Role {
		case dnsplan.RoleRecursive:
			used = "DNS (named, recursive resolver)"
		case dnsplan.RoleBoth:
			used = "DNS (named, authoritative and recursive)"
		}
		addr := l.Address
		if ip.IsUnspecified() {
			addr = ""
		}
		out = append(out, network.Binding{Address: addr, UsedBy: used, Proto: "tcp+udp", Ports: strconv.Itoa(port), From: network.FromAny})
	}
	return out
}

// uiURL is the web UI's address as the appliances' link pages show it.
func uiURL(listen string, insecure bool) string {
	host, port, err := net.SplitHostPort(listen)
	if err != nil {
		return ""
	}
	if ip := net.ParseIP(host); host == "" || (ip != nil && ip.IsUnspecified()) {
		if h, err := os.Hostname(); err == nil {
			host = h
		}
	}
	scheme := "https"
	if insecure {
		scheme = "http"
	}
	return scheme + "://" + net.JoinHostPort(host, port) + "/"
}

// setupTLS creates (first start), renews and serves the UI certificate: it
// is created self-signed on first start, then replaced from the GUI
// (appliance CA or upload) without a restart. nil when the API serves plain
// HTTP (development).
func setupTLS(ctx context.Context, cfg appconfig.Config, log *slog.Logger) (*tlsutil.Store, error) {
	var tlsStore *tlsutil.Store
	if !cfg.HTTP.Insecure {
		host, _, _ := net.SplitHostPort(cfg.HTTP.Listen)
		var ips []net.IP
		if ip := net.ParseIP(host); ip != nil && !ip.IsLoopback() && !ip.IsUnspecified() {
			ips = append(ips, ip)
		}
		created, err := tlsutil.EnsureSelfSigned(cfg.HTTP.TLSCert, cfg.HTTP.TLSKey, ips)
		if err != nil {
			return nil, fmt.Errorf("tls: %w", err)
		}
		if tlsStore, err = tlsutil.NewStore(cfg.HTTP.TLSCert, cfg.HTTP.TLSKey); err != nil {
			return nil, fmt.Errorf("tls: %w", err)
		}
		if created {
			// A fresh install: serve a certificate from the appliance CA right
			// away, so trusting the downloadable CA once is enough.
			if _, err := tlsStore.Issue(tlsutil.HostNames(), append(ips, net.IPv4(127, 0, 0, 1))); err != nil {
				log.Warn("issuing the first UI certificate from the appliance CA failed; serving a self-signed one", "err", err)
			} else {
				log.Info("issued the UI certificate from the appliance CA", "cert", cfg.HTTP.TLSCert)
			}
		}
		if renewed, err := tlsStore.RenewIfDue(); err != nil {
			log.Warn("renewing the UI certificate failed", "err", err)
		} else if renewed {
			log.Info("renewed the UI certificate from the appliance CA")
		}
		go func() {
			t := time.NewTicker(24 * time.Hour)
			defer t.Stop()
			for {
				select {
				case <-ctx.Done():
					return
				case <-t.C:
					if renewed, err := tlsStore.RenewIfDue(); err != nil {
						log.Warn("renewing the UI certificate failed", "err", err)
					} else if renewed {
						log.Info("renewed the UI certificate from the appliance CA")
					}
				}
			}
		}()
	}
	return tlsStore, nil
}

// newReleases is the release-push upgrade's API side; the agent starts the
// jobs it queues.
func newReleases(cfg appconfig.Config, agent *agentapi.Client) *relnode.Manager {
	return &relnode.Manager{Env: relenv.New(cfg), Kick: agent.DispatchHostjob}
}

// newDiag is the diagnostics' API side; the agent starts the jobs it queues. The API reads the
// captures and bundles through its group, so the group id is not needed here.
func newDiag(cfg appconfig.Config, agent *agentapi.Client) *diag.Manager {
	return &diag.Manager{Cfg: relenv.Diag(cfg, -1), Kick: agent.DispatchHostjob}
}

// newOSNode is the OS settings' API side; the agent starts the jobs it queues.
func newOSNode(cfg appconfig.Config, agent *agentapi.Client) *osnode.Manager {
	return &osnode.Manager{Env: relenv.OSNode(cfg), Kick: agent.DispatchHostjob}
}

// stateDirOf is the state directory of a configuration.
func stateDirOf(cfg appconfig.Config) string {
	if cfg.StateDir != "" {
		return cfg.StateDir
	}
	return "/var/lib/easydns"
}
