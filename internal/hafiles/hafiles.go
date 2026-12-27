// Package hafiles copies the DNS state that does not live in MariaDB from
// the active node of a pair to the standby, over the pair link (ha0): the
// DNSSEC key directory (dnsplan.KeyDir), so a promoted node takes over the
// signing with the same keys (the DS records in the parents stay valid).
// MariaDB replicates everything else (the module's hadb); the zones
// themselves are rendered on each node from it.
//
// The active node serves the files (filesync.Server on its link address,
// port network.FileSyncPort, a token derived from the pair key, answered
// only while the node is active); the standby passes every 30 s and never
// while it is, or is becoming, active: the network part's Activate pauses
// the passes first (Network). The keys never leave the pair link; no file
// content is logged or returned by any API (the status counts files).
package hafiles

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"net"
	"net/http"
	"net/netip"
	"os"
	"strconv"
	"sync"
	"time"

	"github.com/Easy5GCore/EasyCore-HA/filesync"
	"github.com/Easy5GCore/EasyCore-HA/ha"
	"github.com/Easy5GCore/EasyCore-HA/hanode"

	"github.com/Easy5GCore/EasyDNS/internal/dnsplan"
	_ "github.com/Easy5GCore/EasyDNS/internal/haprod" // the HA module's EasyDNS names
	"github.com/Easy5GCore/EasyDNS/internal/network"
)

// Paths are the single files the pair copies: none (named's key directory
// is a tree).
var Paths []string

// Trees are the directory trees the pair copies: the DNSSEC key directory
// (bind:bind 0750; the owners and modes go with the files). A file that
// vanished on the active (a key named purged) goes to the standby's trash
// (TrashDir, root only), and a pass that would trash a large part of the
// tree is refused (an alert): an emptied key directory on the active must
// not empty the standby's.
var Trees = []string{dnsplan.KeyDir}

// TrashDir keeps what vanished from a tree on the active for 30 days.
var TrashDir = "/var/lib/easydns/ha/trash"

// MaxSize bounds one file (a key file is a few kB).
const MaxSize = 1 << 20

// Interval is how often a standby passes.
const Interval = 30 * time.Second

// StatusFile is the last pass's result, for the HA page and the alerts.
var StatusFile = hanode.RunDir + "/filesync.json"

// Status is a standby's file sync state.
type Status struct {
	At      time.Time `json:"at"`
	OK      bool      `json:"ok"`
	Error   string    `json:"error,omitempty"`
	Checked int       `json:"checked"`
	Written int       `json:"written"`
	Trashed int       `json:"trashed"`
	// Refused are the trees whose deletions the guard refused.
	Refused []string `json:"refused,omitempty"`
	// LastOK is the last pass that succeeded.
	LastOK time.Time `json:"last_ok"`
}

// ReadStatus reads the published status (false: none).
func ReadStatus() (Status, bool) {
	b, err := os.ReadFile(StatusFile)
	if err != nil {
		return Status{}, false
	}
	var s Status
	if json.Unmarshal(b, &s) != nil {
		return Status{}, false
	}
	return s, true
}

// Files is the file part of a pair node.
type Files struct {
	node   hanode.Node
	token  string
	log    *slog.Logger
	marker string

	// Root prefixes every path (tests).
	Root string
	// Source replaces the peer (tests).
	Source filesync.Source

	mu      sync.Mutex
	paused  bool
	cancel  context.CancelFunc
	running chan struct{}
	last    Status
}

// New returns the file part of node (key: the pair key).
func New(node hanode.Node, key []byte, log *slog.Logger) *Files {
	if log == nil {
		log = slog.Default()
	}
	return &Files{node: node, token: filesync.Token(key), log: log, marker: hanode.ActiveMarker}
}

// Handler serves this node's files to the standby while this node is
// active (503 otherwise: a standby never serves its copy).
func (f *Files) Handler() http.Handler {
	srv := &filesync.Server{Paths: Paths, Trees: Trees, Root: f.Root, Token: f.token, MaxSize: MaxSize, Log: f.log}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !f.active() {
			http.Error(w, "this node is not active", http.StatusServiceUnavailable)
			return
		}
		srv.ServeHTTP(w, r)
	})
}

func (f *Files) active() bool {
	_, err := os.Stat(f.marker)
	return err == nil
}

// Serve listens on this node's link address until ctx ends (retrying while
// ha0 is not up yet).
func (f *Files) Serve(ctx context.Context) {
	addr := net.JoinHostPort(f.node.Link.String(), strconv.Itoa(network.FileSyncPort))
	hs := &http.Server{Handler: f.Handler(), ReadHeaderTimeout: 10 * time.Second}
	go func() {
		<-ctx.Done()
		sctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		_ = hs.Shutdown(sctx)
	}()
	for ctx.Err() == nil {
		l, err := net.Listen("tcp", addr)
		if err != nil {
			f.log.Debug("file sync: the pair link is not up yet", "addr", addr, "err", err)
			select {
			case <-ctx.Done():
				return
			case <-time.After(5 * time.Second):
			}
			continue
		}
		if err := hs.Serve(l); err != nil && !errors.Is(err, http.ErrServerClosed) {
			f.log.Warn("file sync server stopped", "err", err)
		}
	}
}

func (f *Files) syncer() *filesync.Syncer {
	src := f.Source
	if src == nil {
		base := "http://" + net.JoinHostPort(f.node.Peer.Link.String(), strconv.Itoa(network.FileSyncPort))
		src = filesync.HTTPSource{Base: base, Token: f.token, MaxSize: MaxSize, Client: &http.Client{Timeout: 2 * time.Minute}}
	}
	return &filesync.Syncer{Source: src, Paths: Paths, Trees: Trees, Root: f.Root, TrashDir: TrashDir, MaxSize: MaxSize, Log: f.log}
}

// Pause stops the passes (the node is becoming active): a running pass is
// cancelled and waited for. Resume undoes it.
func (f *Files) Pause() {
	f.mu.Lock()
	f.paused = true
	cancel, running := f.cancel, f.running
	f.mu.Unlock()
	if cancel != nil {
		cancel()
		<-running
	}
}

// Resume allows the passes again (the node is not active).
func (f *Files) Resume() {
	f.mu.Lock()
	f.paused = false
	f.mu.Unlock()
}

// Pass runs one standby pass unless the node is active or paused.
func (f *Files) Pass(ctx context.Context) (filesync.Result, error) {
	f.mu.Lock()
	if f.paused || f.active() {
		f.mu.Unlock()
		return filesync.Result{}, nil
	}
	pctx, cancel := context.WithCancel(ctx)
	running := make(chan struct{})
	f.cancel, f.running = cancel, running
	f.mu.Unlock()
	defer func() {
		cancel()
		f.mu.Lock()
		f.cancel, f.running = nil, nil
		f.mu.Unlock()
		close(running)
	}()
	res, err := f.syncer().Pass(pctx)
	f.publish(res, err)
	return res, err
}

func (f *Files) publish(res filesync.Result, err error) {
	f.mu.Lock()
	s := Status{At: time.Now().UTC(), OK: err == nil, Checked: res.Checked, Written: len(res.Changed), Trashed: len(res.Trashed),
		Refused: res.Refused, LastOK: f.last.LastOK}
	if err != nil {
		s.Error = err.Error()
	} else {
		s.LastOK = s.At
	}
	f.last = s
	f.mu.Unlock()
	if b, merr := json.Marshal(s); merr == nil {
		tmp := StatusFile + ".tmp"
		if os.WriteFile(tmp, b, 0o644) == nil {
			_ = os.Rename(tmp, StatusFile)
		}
	}
	switch {
	case errors.Is(err, filesync.ErrMassDelete):
		f.log.Error("file sync: refused to trash DNSSEC key files the active no longer lists", "trees", res.Refused)
	case err != nil:
		f.log.Warn("file sync pass failed", "err", err)
	}
}

// Run passes every Interval until ctx ends.
func (f *Files) Run(ctx context.Context) {
	t := time.NewTicker(Interval)
	defer t.Stop()
	for {
		_, _ = f.Pass(ctx)
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
	}
}

// Network is the node's ha.Network with the file passes paused before the
// node becomes active and allowed again once it is not.
type Network struct {
	ha.Network
	Files *Files
}

// Activate pauses the passes, then activates.
func (n Network) Activate(ctx context.Context, cost int) error {
	n.Files.Pause()
	return n.Network.Activate(ctx, cost)
}

// Standby makes the node standby, then allows the passes.
func (n Network) Standby(ctx context.Context, role ha.Role) error {
	err := n.Network.Standby(ctx, role)
	if err == nil {
		n.Files.Resume()
	}
	return err
}

// Release gives the service up, then allows the passes.
func (n Network) Release(ctx context.Context) error {
	err := n.Network.Release(ctx)
	if err == nil {
		n.Files.Resume()
	}
	return err
}

// ReleaseStaged is Release with the controller's early notice (ha.StagedReleaser):
// the wrapped network calls held once the addresses are off. One that cannot
// stage calls held after the whole release, which is Release as it was.
func (n Network) ReleaseStaged(ctx context.Context, held func(context.Context) error) error {
	var err error
	if sr, ok := n.Network.(ha.StagedReleaser); ok {
		err = sr.ReleaseStaged(ctx, held)
	} else if err = n.Network.Release(ctx); err == nil && held != nil {
		err = held(ctx)
	}
	if err == nil {
		n.Files.Resume()
	}
	return err
}

// Kill gives the service up at once; the passes resume at the next
// Standby.
func (n Network) Kill(ctx context.Context) error { return n.Network.Kill(ctx) }

var (
	_ ha.Network        = Network{}
	_ ha.StagedReleaser = Network{}
)

// LinkAddr is the address the file server listens on (tests).
func LinkAddr(n hanode.Node) netip.AddrPort {
	return netip.AddrPortFrom(n.Link, network.FileSyncPort)
}
