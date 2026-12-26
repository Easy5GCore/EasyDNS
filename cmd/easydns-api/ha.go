package main

import (
	"context"
	"crypto/tls"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"net/netip"
	"sync"
	"sync/atomic"
	"syscall"
	"time"

	"golang.org/x/sys/unix"

	"github.com/Easy5GCore/EasyCore-HA/hactl"
	"github.com/Easy5GCore/EasyDNS/internal/agentapi"
	"github.com/Easy5GCore/EasyDNS/internal/api"
	"github.com/Easy5GCore/EasyDNS/internal/appconfig"
	"github.com/Easy5GCore/EasyDNS/internal/auth"
	"github.com/Easy5GCore/EasyDNS/internal/db"
	"github.com/Easy5GCore/EasyDNS/internal/owner"
	"github.com/Easy5GCore/EasyDNS/internal/secrets"
	"github.com/Easy5GCore/EasyDNS/internal/tlsutil"
)

// listeners are the API's listeners: http.listen, and on a node of a pair
// also the node's pair link address (ha0) on the same port, where the active
// node reaches its standby (the standby render, the endpoint record). The
// link address may not be up yet (ha0 comes with the controller), so it is
// bound with IP_FREEBIND. A listen address that is unspecified covers the
// link already.
func listeners(cfg appconfig.Config, mode hactl.Mode, log *slog.Logger) ([]net.Listener, error) {
	ln, err := net.Listen("tcp", cfg.HTTP.Listen)
	if err != nil {
		return nil, err
	}
	out := []net.Listener{ln}
	link := mode.Node.Link
	if !mode.Paired || !link.IsValid() {
		return out, nil
	}
	host, port, err := net.SplitHostPort(cfg.HTTP.Listen)
	if err != nil {
		return out, nil
	}
	if a, err := netip.ParseAddr(host); host == "" || (err == nil && (a.IsUnspecified() || a.Unmap() == link)) {
		return out, nil
	}
	lc := net.ListenConfig{Control: func(_, _ string, c syscall.RawConn) error {
		var serr error
		if err := c.Control(func(fd uintptr) {
			serr = unix.SetsockoptInt(int(fd), unix.IPPROTO_IP, unix.IP_FREEBIND, 1)
		}); err != nil {
			return err
		}
		return serr
	}}
	addr := net.JoinHostPort(link.String(), port)
	l2, err := lc.Listen(context.Background(), "tcp", addr)
	if err != nil {
		// The management listener serves on; the active node cannot reach
		// this node over the pair link until the API restarts.
		log.Error("high availability: listening on the pair link address failed", "addr", addr, "err", err)
		return out, nil
	}
	log.Info("high availability: also listening on the pair link", "addr", addr)
	return append(out, l2), nil
}

// serve serves srv on every listener (TLS unless http.insecure); the first
// error of any is sent on the channel.
func serve(srv *http.Server, lns []net.Listener, cfg appconfig.Config, tlsStore *tlsutil.Store) <-chan error {
	errCh := make(chan error, len(lns))
	if !cfg.HTTP.Insecure {
		if tlsStore == nil {
			errCh <- errors.New("tls: no certificate store")
			return errCh
		}
		srv.TLSConfig = &tls.Config{MinVersion: tls.VersionTLS12, GetCertificate: tlsStore.GetCertificate}
	}
	for _, ln := range lns {
		go func(ln net.Listener) {
			if cfg.HTTP.Insecure {
				errCh <- srv.Serve(ln)
				return
			}
			errCh <- srv.ServeTLS(ln, "", "")
		}(ln)
	}
	return errCh
}

// runStandby serves the standby node's API (see api.StandbyHandler): no
// migrations, no role seeding, no long-lived database connection and no
// background loop; only the UI, /healthz, the HA role and status, this
// node's API endpoint record, the end of a pairing, Leave the pair and the
// standby render. It returns errModeChange when this node becomes active.
func runStandby(ctx context.Context, cfg appconfig.Config, log *slog.Logger, ctl hactl.Control) error {
	log.Info("high availability: this node is not active; serving the standby API only")
	ctx, stop := context.WithCancel(ctx)
	defer stop()
	mode, err := ctl.Mode()
	if err != nil {
		return fmt.Errorf("high availability: %w", err)
	}
	tlsStore, err := setupTLS(ctx, cfg, log)
	if err != nil {
		return err
	}
	agent := agentapi.NewClient(cfg.Agent.Socket)
	apiSrv := api.NewServer(api.Deps{Config: cfg, Log: log, HA: ctl, Agent: agent, StandbyAuth: &standbyAuth{cfg: cfg}, TLS: tlsStore,
		Endpoints: api.NewEndpoints(cfg.HTTP.Listen, tlsStore, ctl, agent), Releases: newReleases(cfg, agent)})
	srv := &http.Server{
		Addr:              cfg.HTTP.Listen,
		Handler:           apiSrv.StandbyHandler(),
		ReadHeaderTimeout: 10 * time.Second,
		IdleTimeout:       120 * time.Second,
		ErrorLog:          slog.NewLogLogger(log.Handler(), slog.LevelWarn),
	}
	lns, err := listeners(cfg, mode, log)
	if err != nil {
		return err
	}
	// The owner-token scope's audit entries go to the active node.
	go apiSrv.RunStandbyAuditForwarder(ctx)
	var changed atomic.Bool
	go func() {
		if watchMode(ctx, ctl.Mode, time.Now, false, modeTick, modeUpAfter, modeDown) {
			log.Info("this node is now active or no longer in a pair: restarting in normal mode")
			changed.Store(true)
			stop()
		}
	}()
	errCh := serve(srv, lns, cfg, tlsStore)
	select {
	case <-ctx.Done():
	case err := <-errCh:
		if !errors.Is(err, http.ErrServerClosed) {
			return err
		}
	}
	if changed.Load() {
		// A Leave the pair run caused the change: answer it first.
		wCtx, wCancel := context.WithTimeout(context.Background(), 3*time.Minute)
		apiSrv.WaitLeaves(wCtx)
		wCancel()
	}
	shCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	_ = srv.Shutdown(shCtx)
	if changed.Load() {
		return errModeChange
	}
	return nil
}

// standbyAuth is the standby's credential check (Leave the pair): it opens
// the read-only replica and the key-encryption key on first use (the
// standby API needs neither otherwise) and again after a failure.
type standbyAuth struct {
	cfg   appconfig.Config
	mu    sync.Mutex
	check *auth.StandbyCheck
	owner *owner.Service
}

func (a *standbyAuth) get(ctx context.Context) (*auth.StandbyCheck, error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.check != nil {
		return a.check, nil
	}
	kek, err := secrets.LoadKEK(a.cfg.Secrets.KEKCredential, a.cfg.Secrets.KEKFile)
	if err != nil {
		return nil, fmt.Errorf("load key-encryption key: %w", err)
	}
	box, err := secrets.New(kek)
	clear(kek)
	if err != nil {
		return nil, err
	}
	database, err := db.Open(ctx, a.cfg.Database)
	if err != nil {
		return nil, fmt.Errorf("database: %w", err)
	}
	// No long-lived connection on a standby: each check opens one and
	// closes it when done.
	database.SetMaxIdleConns(0)
	a.check = auth.NewService(database, box, a.cfg.Auth).StandbyCheck()
	a.owner = owner.New(owner.Options{DB: database, Box: box})
	return a.check, nil
}

// OwnerRecord reads the owner record from the replica (nil: no owner).
func (a *standbyAuth) OwnerRecord(ctx context.Context) (*owner.Record, error) {
	if _, err := a.get(ctx); err != nil {
		return nil, err
	}
	a.mu.Lock()
	o := a.owner
	a.mu.Unlock()
	return o.Current(ctx)
}

func (a *standbyAuth) Verify(ctx context.Context, username, password, code, ip string, perm auth.Permission) (*auth.Principal, error) {
	c, err := a.get(ctx)
	if err != nil {
		return nil, err
	}
	return c.Verify(ctx, username, password, code, ip, perm)
}

func (a *standbyAuth) VerifyToken(ctx context.Context, token, ip string, perm auth.Permission) (*auth.Principal, error) {
	c, err := a.get(ctx)
	if err != nil {
		return nil, err
	}
	return c.VerifyToken(ctx, token, ip, perm)
}
