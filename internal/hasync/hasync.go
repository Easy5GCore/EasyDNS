// Package hasync is the pair deploy on the active node of an EasyDNS
// high-availability pair (architecture §7.1): after each verified
// deployment the standby node is asked, over the pair link, to render the
// same version from the replicated database (hapeer), and its report is
// checked against the serials the active node serves. A standby that does
// not follow (unreachable, its render failed, replication behind, a serial
// that differs) marks the pair degraded; the active node serves on (no
// rollback), and a catch-up loop asks again until the standby serves the
// version in force. The package also takes the active role over for DNS
// when the API starts on a node that became active (deploy.Promote), and
// keeps the pair's internal TSIG key in the secret store. Its state lives in
// ha_pair_state (one row); never a key or a token.
package hasync

import (
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/Easy5GCore/EasyCore-HA/hanode"

	"github.com/Easy5GCore/EasyDNS/internal/audit"
	"github.com/Easy5GCore/EasyDNS/internal/deploy"
	"github.com/Easy5GCore/EasyDNS/internal/dnsplan"
	"github.com/Easy5GCore/EasyDNS/internal/hadns"
	"github.com/Easy5GCore/EasyDNS/internal/hapeer"
	_ "github.com/Easy5GCore/EasyDNS/internal/haprod" // the HA module's EasyDNS names
	"github.com/Easy5GCore/EasyDNS/internal/secretstore"
)

// KeyDescription describes the pair's internal TSIG key in the secret
// store.
const KeyDescription = "HA pair internal TSIG key (zone transfers between the nodes)"

// Actor is who the pair's own work is recorded as.
var Actor = audit.Actor{Type: "system", Name: "high availability"}

// State is the pair deploy's stored state (ha_pair_state).
type State struct {
	Degraded bool
	Reason   string
	// ReasonCode is hapeer's Reason* code.
	ReasonCode string
	Since      *time.Time
	// Version is the DNS version the standby last served.
	Version uint64
	// StandbyNode is the node (a or b) the state is about.
	StandbyNode string
	// Last is the standby's last render report.
	Last    *hapeer.RenderStatus
	Updated time.Time
}

// Store keeps the state.
type Store interface {
	Load(ctx context.Context) (State, bool, error)
	Save(ctx context.Context, st State) error
}

// Peer is the standby render over the pair link (hapeer.Client).
type Peer interface {
	Render(ctx context.Context, req hapeer.RenderRequest) (*hapeer.RenderStatus, bool, error)
}

// DNS is the provisioner.
type DNS interface {
	Applied(ctx context.Context) (*dnsplan.Plan, bool)
	LastVerified(ctx context.Context) (*deploy.DeployRecord, error)
	Running() uint64
	Promote(ctx context.Context, node dnsplan.Node, actor audit.Actor) (uint64, error)
}

// Secrets is the secret store.
type Secrets interface {
	Get(ctx context.Context, name string) (string, error)
	Put(ctx context.Context, name, value, description string) (bool, error)
}

// Pair is the pair deploy of the active node.
type Pair struct {
	Store Store
	Peer  Peer
	DNS   DNS
	// Node reads this node's identity (nil: node.yaml).
	Node func() (hanode.Node, error)
	// PeerLost reports whether the HA controller hears the peer on
	// neither path (nil: never).
	PeerLost func(ctx context.Context) bool
	// GTID is the replication position the version was written at
	// (SELECT @@gtid_binlog_pos).
	GTID    func(ctx context.Context) (string, error)
	Secrets Secrets
	// RoleFile is bind-role.json ("": hapeer.RoleFile); RedeployFile the
	// pairing commands' redeploy request ("": none checked).
	RoleFile, RedeployFile string
	Log                    *slog.Logger
	// Now is the clock (tests).
	Now func() time.Time
	// Every is the catch-up loop's period (0: 30 s); RetryAfter how long
	// a degraded pair waits between attempts (0: 60 s); PromoteRetry how
	// long a failed takeover waits (0: 5 min).
	Every, RetryAfter, PromoteRetry time.Duration

	mu        sync.Mutex // one render request at a time
	promoteMu sync.Mutex
	promoted  time.Time // the last takeover attempt
}

func (p *Pair) now() time.Time {
	if p.Now != nil {
		return p.Now()
	}
	return time.Now()
}

func (p *Pair) log() *slog.Logger {
	if p.Log != nil {
		return p.Log
	}
	return slog.Default()
}

func (p *Pair) node() (hanode.Node, error) {
	if p.Node != nil {
		return p.Node()
	}
	return hanode.Load(hanode.Path)
}

func (p *Pair) roleFile() string {
	if p.RoleFile == "" {
		return hapeer.RoleFile
	}
	return p.RoleFile
}

// EnsureKey creates the pair's internal TSIG key (the secret
// dnsplan.HAKeySecretRef: 32 random bytes, base64) when the store has none.
// The value is never returned or logged.
func EnsureKey(ctx context.Context, s Secrets) (created bool, err error) {
	if _, err := s.Get(ctx, dnsplan.HAKeySecretRef); err == nil {
		return false, nil
	} else if !errors.Is(err, secretstore.ErrNotFound) {
		return false, fmt.Errorf("the HA pair's internal TSIG key: %w", err)
	}
	b := make([]byte, 32)
	if _, err := rand.Read(b); err != nil {
		return false, err
	}
	v := base64.StdEncoding.EncodeToString(b)
	clear(b)
	if _, err := s.Put(ctx, dnsplan.HAKeySecretRef, v, KeyDescription); err != nil {
		return false, fmt.Errorf("the HA pair's internal TSIG key: %w", err)
	}
	return true, nil
}

// deployed is the version in force and the serials this node serves.
func (p *Pair) deployed(ctx context.Context) (*deploy.DeployRecord, uint64, error) {
	rec, err := p.DNS.LastVerified(ctx)
	if err != nil || rec == nil {
		return nil, 0, err
	}
	return rec, rec.VersionID, nil
}

// AfterDeploy implements deploy.PairSync: the standby renders version now.
func (p *Pair) AfterDeploy(ctx context.Context, version uint64) (string, error) {
	st, err := p.sync(ctx, version)
	if err != nil {
		return "", err
	}
	if st.Degraded {
		return "", errors.New(st.Reason)
	}
	return fmt.Sprintf("the standby node %s serves version %d", st.StandbyNode, version), nil
}

const lostReason = "the standby node is not heard: the HA controller hears it on neither path"

// sync asks the standby to render version and records the outcome. err is
// set only when the state could not be read or recorded; a standby that
// did not follow is a degraded state.
func (p *Pair) sync(ctx context.Context, version uint64) (State, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	n, err := p.node()
	if err != nil {
		return State{}, fmt.Errorf("this node's identity: %w", err)
	}
	peer := string(n.Peer.ID)
	cur, ok, err := p.Store.Load(ctx)
	if err != nil {
		return State{}, err
	}
	if !ok || cur.StandbyNode != peer {
		cur = State{StandbyNode: peer}
	}
	degrade := func(code, reason string, last *hapeer.RenderStatus) (State, error) {
		next := cur
		if !next.Degraded || next.Since == nil {
			t := p.now().UTC()
			next.Since = &t
		}
		next.Degraded, next.ReasonCode, next.Reason, next.Updated = true, code, truncate(reason, 1000), p.now().UTC()
		if last != nil {
			next.Last = last
		}
		if err := p.Store.Save(ctx, next); err != nil {
			return next, err
		}
		if !cur.Degraded || cur.Reason != next.Reason {
			p.log().Warn("ha pair: the standby does not serve the DNS version in force", "version", version, "reason", next.Reason)
		}
		return next, nil
	}
	if p.PeerLost != nil && p.PeerLost(ctx) {
		return degrade(hapeer.ReasonPeerLost, lostReason, nil)
	}
	gtid := ""
	if p.GTID != nil {
		if gtid, err = p.GTID(ctx); err != nil {
			return degrade(hapeer.ReasonUnreachable, "the replication position can't be read: "+err.Error(), nil)
		}
	}
	id := fmt.Sprintf("v%d-%d", version, p.now().UnixNano())
	rs, pending, err := p.Peer.Render(ctx, hapeer.RenderRequest{ID: id, GTID: strings.TrimSpace(gtid), Version: version})
	switch {
	case err != nil:
		return degrade(hapeer.ReasonUnreachable, "the standby can't be reached over the pair link: "+err.Error(), nil)
	case pending || rs == nil || rs.ID != id:
		return degrade(hapeer.ReasonTimeout, fmt.Sprintf("the standby did not finish rendering version %d in time", version), rs)
	case rs.State == hapeer.StateFailed && (strings.Contains(rs.Error, "replication is behind") || strings.Contains(rs.Error, "replication position")):
		return degrade(hapeer.ReasonReplicationBehind, "the standby's database did not reach the version: "+rs.Error, rs)
	case rs.State == hapeer.StateFailed:
		return degrade(hapeer.ReasonRenderFailed, "the standby's rendering failed: "+rs.Error, rs)
	}
	if bad := p.compare(ctx, n, rs); bad != "" {
		return degrade(hapeer.ReasonSerialMismatch, bad, rs)
	}
	next := State{Version: version, StandbyNode: peer, Last: rs, Updated: p.now().UTC()}
	if err := p.Store.Save(ctx, next); err != nil {
		return next, err
	}
	if cur.Degraded {
		p.log().Info("ha pair: the standby serves the DNS version in force again", "version", version)
	}
	return next, nil
}

// compare checks the standby's report against the serials this node
// serves: every zone this node serves as a primary must be there; a zone
// the standby holds as a primary too (an unsigned static zone) with the
// same serial, one it holds as a secondary of this node (a signed or
// dynamic zone) just present. "" when it matches.
func (p *Pair) compare(ctx context.Context, n hanode.Node, rs *hapeer.RenderStatus) string {
	rec, _, err := p.deployed(ctx)
	if err != nil {
		return "the DNS version in force can't be read: " + err.Error()
	}
	if rec == nil {
		return ""
	}
	secondary := map[string]bool{}
	if pl, ok := p.DNS.Applied(ctx); ok {
		for _, s := range standbySecondaries(*pl, n) {
			secondary[s] = true
		}
	}
	got := map[string]hapeer.ZoneSerial{}
	for _, z := range rs.Zones {
		got[key(z.Zone, z.View)] = z
	}
	var bad []string
	for _, z := range rec.Zones {
		name := z.Zone
		if z.View != "" {
			name += " (view " + z.View + ")"
		}
		s, ok := got[key(z.Zone, z.View)]
		switch {
		case !ok:
			bad = append(bad, name+" is missing")
		case secondary[key(z.Zone, z.View)]:
		case s.Serial != z.Serial:
			bad = append(bad, fmt.Sprintf("%s has serial %d, this node %d", name, s.Serial, z.Serial))
		}
	}
	if len(bad) == 0 {
		return ""
	}
	sort.Strings(bad)
	if len(bad) > 5 {
		bad = append(bad[:5], fmt.Sprintf("and %d more", len(bad)-5))
	}
	return "the standby's zones differ: " + strings.Join(bad, "; ")
}

func key(zone, view string) string { return zone + "\x00" + view }

// placeholderSecrets let the standby view render without the real secrets
// (only its zone statements are read).
type placeholderSecrets struct{}

func (placeholderSecrets) TSIGSecret(string) (string, error) { return "AAAAAAAAAAAAAAAAAAAAAA==", nil }

// standbySecondaries are the zones (key) the peer, as the standby, holds
// as secondaries of this node: the plan rendered for it.
func standbySecondaries(pl dnsplan.Plan, n hanode.Node) []string {
	peer := dnsplan.Node{Self: string(n.Peer.ID), Role: dnsplan.NodeStandby, Loopback: n.Peer.Loopback, PeerLoopback: n.Loopback,
		Link: n.Peer.Link, PeerLink: n.Link}
	out, err := dnsplan.Render(pl, dnsplan.RenderInput{Secrets: placeholderSecrets{}, Node: peer})
	if err != nil {
		return nil
	}
	keys := make([]string, 0, len(out.Secondaries))
	for _, s := range out.Secondaries {
		keys = append(keys, key(s.Zone, s.View))
	}
	return keys
}

// truncate keeps s within n characters.
func truncate(s string, n int) string {
	r := []rune(s)
	if len(r) <= n {
		return s
	}
	return string(r[:n-1]) + "…"
}

// PairState implements the API's HAPairStater: the pair deploy as this
// active node sees it.
func (p *Pair) PairState(ctx context.Context) (*hapeer.PairState, error) {
	rec, version, err := p.deployed(ctx)
	if err != nil {
		return nil, err
	}
	out := &hapeer.PairState{Version: version, Zones: []hapeer.ZoneSerial{}}
	if rec != nil {
		for _, z := range rec.Zones {
			out.Zones = append(out.Zones, hapeer.ZoneSerial{Zone: z.Zone, View: z.View, Serial: z.Serial})
		}
	}
	n, err := p.node()
	if err != nil {
		return nil, err
	}
	st, ok, err := p.Store.Load(ctx)
	if err != nil {
		return nil, err
	}
	if !ok || st.StandbyNode != string(n.Peer.ID) {
		return out, nil // nothing asked of this standby yet: the loop does it
	}
	out.Degraded, out.Reason, out.ReasonCode, out.Since, out.Standby = st.Degraded, st.Reason, st.ReasonCode, st.Since, st.Last
	if !st.Degraded {
		out.Reason, out.ReasonCode, out.Since = "", "", nil
	}
	return out, nil
}

// SyncStandby implements the API's HAStandbySyncer: the standby renders
// the version in force now (POST /ha/standby/sync; the API audits it). An
// error means the state could not be read or recorded; a standby that did
// not follow is a degraded state.
func (p *Pair) SyncStandby(ctx context.Context, _ audit.Actor) (*hapeer.PairState, error) {
	_, version, err := p.deployed(ctx)
	if err != nil {
		return nil, err
	}
	if _, err := p.sync(ctx, version); err != nil {
		return nil, err
	}
	return p.PairState(ctx)
}

// Start is the API's start on the active node of a pair: the pair's
// internal TSIG key exists before any deployment, and the DNS side of the
// active role is taken over when named still serves another view
// (bind-role.json is not "active"), unless the pairing commands' redeploy
// is pending (it deploys the active view itself). It does not wait for
// the takeover's job.
func (p *Pair) Start(ctx context.Context) {
	if p.Secrets != nil {
		if created, err := EnsureKey(ctx, p.Secrets); err != nil {
			p.log().Error("ha pair: the internal TSIG key", "err", err)
		} else if created {
			p.log().Info("ha pair: created the pair's internal TSIG key", "secret", dnsplan.HAKeySecretRef)
		}
	}
	p.takeOver(ctx, true)
}

// takeOver starts the promotion when named does not serve the active view
// (at start, or again after PromoteRetry when one failed).
func (p *Pair) takeOver(ctx context.Context, atStart bool) {
	p.promoteMu.Lock()
	defer p.promoteMu.Unlock()
	if r, ok, _ := hapeer.ReadBindRole(p.roleFile()); ok && r.Role == dnsplan.NodeActive {
		return
	}
	if p.RedeployFile != "" {
		if _, err := os.Stat(p.RedeployFile); err == nil {
			if _, deployed := p.DNS.Applied(ctx); deployed {
				if atStart {
					p.log().Info("ha pair: the pairing's redeploy is pending: it deploys the active view")
				}
				return
			}
		}
	}
	retry := p.PromoteRetry
	if retry <= 0 {
		retry = 5 * time.Minute
	}
	if !atStart && !p.promoted.IsZero() && p.now().Sub(p.promoted) < retry {
		return
	}
	if p.DNS.Running() != 0 {
		return
	}
	n, err := p.node()
	if err != nil {
		p.log().Error("ha pair: this node's identity", "err", err)
		return
	}
	p.promoted = p.now()
	id, err := p.DNS.Promote(ctx, hadns.NodeFrom(n, dnsplan.NodeActive), Actor)
	switch {
	case err != nil:
		p.log().Error("ha pair: taking the active role over for DNS did not start", "err", err)
	case id == 0:
		p.log().Info("ha pair: no DNS plan is deployed yet: named's role recorded as active")
	default:
		p.log().Info("ha pair: taking the active role over for DNS", "job", id)
	}
}

// Run is the catch-up loop on the active node: the takeover when it is
// still due, then, when the standby does not serve the version in force
// (degraded, behind, or never asked since this node became active) and the
// peer is heard, a render of the version in force; a lost peer marks the
// pair degraded at once.
func (p *Pair) Run(ctx context.Context) {
	every := p.Every
	if every <= 0 {
		every = 30 * time.Second
	}
	t := time.NewTicker(every)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
			p.tick(ctx)
		}
	}
}

func (p *Pair) tick(ctx context.Context) {
	if p.DNS.Running() != 0 {
		return // a deployment brings the standby along itself
	}
	p.takeOver(ctx, false)
	if p.DNS.Running() != 0 {
		return
	}
	_, version, err := p.deployed(ctx)
	if err != nil || version == 0 {
		return
	}
	n, err := p.node()
	if err != nil {
		return
	}
	st, ok, err := p.Store.Load(ctx)
	if err != nil {
		return
	}
	mine := ok && st.StandbyNode == string(n.Peer.ID)
	if p.PeerLost != nil && p.PeerLost(ctx) {
		if !mine || !st.Degraded || st.ReasonCode != hapeer.ReasonPeerLost {
			_, _ = p.sync(ctx, version) // records the lost peer
		}
		return
	}
	switch {
	case !mine, st.Degraded && st.ReasonCode == hapeer.ReasonPeerLost:
		// Never asked since this node became active, or heard again.
	case st.Degraded:
		retry := p.RetryAfter
		if retry <= 0 {
			retry = time.Minute
		}
		if p.now().Sub(st.Updated) < retry {
			return
		}
	case st.Version < version:
	default:
		return
	}
	if _, err := p.sync(ctx, version); err != nil {
		p.log().Warn("ha pair: recording the standby's state", "err", err)
	}
}

// SQLStore is the Store on the management database (ha_pair_state).
type SQLStore struct{ DB *sql.DB }

// Load implements Store.
func (s SQLStore) Load(ctx context.Context) (State, bool, error) {
	var st State
	var since sql.NullTime
	var last sql.NullString
	err := s.DB.QueryRowContext(ctx, `SELECT degraded, reason, reason_code, since, version, standby_node, last_status, updated FROM ha_pair_state WHERE id = 1`).
		Scan(&st.Degraded, &st.Reason, &st.ReasonCode, &since, &st.Version, &st.StandbyNode, &last, &st.Updated)
	if errors.Is(err, sql.ErrNoRows) {
		return State{}, false, nil
	}
	if err != nil {
		return State{}, false, err
	}
	if since.Valid {
		t := since.Time
		st.Since = &t
	}
	if last.Valid && last.String != "" {
		var rs hapeer.RenderStatus
		if err := json.Unmarshal([]byte(last.String), &rs); err == nil {
			if rs.Zones == nil {
				rs.Zones = []hapeer.ZoneSerial{}
			}
			if rs.Lines == nil {
				rs.Lines = []string{}
			}
			st.Last = &rs
		}
	}
	return st, true, nil
}

// Save implements Store.
func (s SQLStore) Save(ctx context.Context, st State) error {
	var since, last any
	if st.Since != nil {
		since = *st.Since
	}
	if st.Last != nil {
		b, err := json.Marshal(st.Last)
		if err != nil {
			return err
		}
		last = string(b)
	}
	_, err := s.DB.ExecContext(ctx, `INSERT INTO ha_pair_state (id, degraded, reason, reason_code, since, version, standby_node, last_status, updated)
		VALUES (1, ?, ?, ?, ?, ?, ?, ?, ?) ON DUPLICATE KEY UPDATE degraded = VALUES(degraded), reason = VALUES(reason), reason_code = VALUES(reason_code),
		since = VALUES(since), version = VALUES(version), standby_node = VALUES(standby_node), last_status = VALUES(last_status), updated = VALUES(updated)`,
		st.Degraded, truncate(st.Reason, 1000), st.ReasonCode, since, st.Version, st.StandbyNode, last, st.Updated)
	return err
}

// GTID is the replication position of db (SELECT @@gtid_binlog_pos).
func GTID(db *sql.DB) func(ctx context.Context) (string, error) {
	return func(ctx context.Context) (string, error) {
		var pos sql.NullString
		if err := db.QueryRowContext(ctx, `SELECT @@gtid_binlog_pos`).Scan(&pos); err != nil {
			return "", err
		}
		return pos.String, nil
	}
}
