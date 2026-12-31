// Package sources is EasyDNS's side of the Easy5GCore link, for many
// appliances at once: one row per paired EasyOpen5GS core (EasyIMS later).
// The administrator pastes an appliance's one-time pairing link; EasyDNS
// pins the appliance CA the link names, exchanges the code for a link token
// (kept in the secret store, never shown), then follows the appliance's DNS
// manifest: a long poll of GET /link/dns with its ETag, a heartbeat every
// minute (whose answer carries the manifest's ETag, as a fallback) and a
// full reconcile every 5 minutes.
//
// Every manifest received is merged into the DNS plan by internal/telecom:
// the draft gets the accepted records at once; the plan in force gets them
// through the deploy pipeline (internal/deploy) as a job with the reason,
// at once under the auto policy (the default) or after an administrator's
// approval under hold. A change that conflicts is always held, and every
// conflict in a plan holds its deployment until it is resolved.
package sources

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"os"
	"regexp"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/Easy5GCore/EasyDNS/internal/audit"
	"github.com/Easy5GCore/EasyDNS/internal/deploy"
	"github.com/Easy5GCore/EasyDNS/internal/dnsplan"
	"github.com/Easy5GCore/EasyDNS/internal/secretstore"
	"github.com/Easy5GCore/EasyDNS/internal/telecom"
)

// DNS is the part of the DNS plan provisioner the sync uses.
type DNS interface {
	Load(ctx context.Context) (*deploy.State, error)
	SaveDraft(ctx context.Context, pl dnsplan.Plan) (*deploy.State, error)
	Deploy(ctx context.Context, req deploy.DeployRequest) (uint64, error)
	Running() uint64
}

// Secrets is the secret store.
type Secrets interface {
	Put(ctx context.Context, name, value, description string) (bool, error)
	Get(ctx context.Context, name string) (string, error)
	Delete(ctx context.Context, name string) error
}

// Options configure the service.
type Options struct {
	Store   Store
	Secrets Secrets
	DNS     DNS
	Audit   *audit.Logger
	Log     *slog.Logger
	Now     func() time.Time
	// HTTP builds the client pinned to an appliance CA (nil: PinnedHTTP).
	HTTP func(caPEM []byte) (*http.Client, error)
	// Hello fetches the public greeting (nil: HelloUnverified).
	Hello func(ctx context.Context, host string) (*Hello, error)
	// PeerName is EasyDNS's name towards the appliances (nil: the host
	// name); UIURL its web UI; Version its version.
	PeerName string
	UIURL    string
	Version  string
	// Heartbeat, Reconcile: the intervals (60 s, 5 min); Wait the long
	// poll in seconds (50); Backoff the first retry delay after a failure
	// (5 s, doubling to 60 s); BusyRetry how soon a sync that found a
	// deployment running tries again (5 s); JobPoll how often a deployment
	// job is looked at (1 s).
	Heartbeat time.Duration
	Reconcile time.Duration
	Wait      int
	Backoff   time.Duration
	BusyRetry time.Duration
	JobPoll   time.Duration
}

// Errors.
var (
	ErrPin           = errors.New("the appliance's certificate authority does not match the pin in the pairing link: this is not the appliance the link was made for")
	ErrAlreadyPaired = errors.New("this appliance is already paired")
	ErrPolicy        = errors.New("the policy is auto or hold")
	ErrNothingHeld   = errors.New("no change of this appliance is waiting for approval")
	ErrConflicts     = errors.New("the change conflicts with other records: resolve the conflicts first")
	ErrNoConflict    = errors.New("no such conflict")
	ErrKeep          = errors.New("keep names a side of the conflict: admin, a source's instance ID, or all")
)

const (
	instanceSetting = "sources.instance_id"
	tokenPrefix     = "sources."
)

// SystemActor is the sync's actor in audit entries and jobs.
var SystemActor = audit.Actor{Type: "system", Name: "telecom sync"}

// Service pairs appliances and keeps their records in the DNS plan.
type Service struct {
	o Options

	// smu serialises every read-modify-write of a source row.
	smu sync.Mutex
	// rmu serialises the merges into the DNS plan.
	rmu sync.Mutex

	mu      sync.Mutex
	runCtx  context.Context
	workers map[string]*worker
	// accepted: every source's accepted manifest, in pairing order (the
	// deployment checks use it).
	accepted []acceptedManifest
	names    map[string]string
	// last is the telecom sync's last deployment; failedHash a target
	// whose deployment failed (not retried until something changes).
	last       *TelecomDeploy
	failedHash string
	retrying   bool

	// cmu guards the kept cluster view and the short live-read cache (see
	// cluster.go).
	cmu     sync.Mutex
	lmu     sync.Mutex // one live read at a time
	cluster keptCluster
	liveAt  time.Time
}

// TelecomDeploy is the telecom sync's last deployment.
type TelecomDeploy struct {
	JobID  uint64    `json:"job_id"`
	Status string    `json:"status" enum:"running,verified,failed,refused"`
	Reason string    `json:"reason"`
	Error  string    `json:"error,omitempty"`
	At     time.Time `json:"at"`
}

// New returns the service; Start runs it.
func New(o Options) *Service {
	if o.Log == nil {
		o.Log = slog.Default()
	}
	if o.Now == nil {
		o.Now = time.Now
	}
	if o.HTTP == nil {
		o.HTTP = PinnedHTTP
	}
	if o.Hello == nil {
		o.Hello = HelloUnverified
	}
	if o.Heartbeat == 0 {
		o.Heartbeat = time.Minute
	}
	if o.Reconcile == 0 {
		o.Reconcile = 5 * time.Minute
	}
	if o.Wait == 0 {
		o.Wait = 50
	}
	if o.Backoff == 0 {
		o.Backoff = 5 * time.Second
	}
	if o.BusyRetry == 0 {
		o.BusyRetry = 5 * time.Second
	}
	if o.JobPoll == 0 {
		o.JobPoll = time.Second
	}
	return &Service{o: o, workers: map[string]*worker{}, names: map[string]string{}}
}

func (s *Service) now() time.Time { return s.o.Now().UTC() }

func (s *Service) auditWrite(ctx context.Context, e audit.Entry) {
	if s.o.Audit != nil {
		_ = s.o.Audit.Write(ctx, e)
	}
}

// Load reads the accepted records (the deployment checks need them before
// anything is served).
func (s *Service) Load(ctx context.Context) error {
	srcs, err := s.o.Store.List(ctx)
	if err != nil {
		return err
	}
	acc, names := manifests(srcs, nil), map[string]string{}
	for _, src := range srcs {
		names[src.InstanceID] = src.Name
	}
	s.mu.Lock()
	s.accepted, s.names = acc, names
	s.mu.Unlock()
	return nil
}

// Start loads the sources and follows each until ctx ends.
func (s *Service) Start(ctx context.Context) error {
	s.mu.Lock()
	s.runCtx = ctx
	s.mu.Unlock()
	if err := s.Load(ctx); err != nil {
		return err
	}
	srcs, err := s.o.Store.List(ctx)
	if err != nil {
		return err
	}
	for _, src := range srcs {
		s.startWorker(src.ID)
	}
	// The first merge after a start: what arrived while EasyDNS was down
	// is fetched by the workers; this one catches policies and removals.
	go s.reconcile(ctx, "Telecom sync after a start", SystemActor, nil)
	return nil
}

// ---------------------------------------------------------------- identity

func (s *Service) instanceID(ctx context.Context) (string, error) {
	raw, ok, err := s.o.Store.Setting(ctx, instanceSetting)
	if err != nil {
		return "", err
	}
	if ok {
		var id string
		if json.Unmarshal(raw, &id) == nil && id != "" {
			return id, nil
		}
	}
	b := make([]byte, 16)
	_, _ = rand.Read(b)
	id := fmt.Sprintf("%x-%x-%x-%x-%x", b[0:4], b[4:6], b[6:8], b[8:10], b[10:16])
	enc, _ := json.Marshal(id)
	return id, s.o.Store.PutSetting(ctx, instanceSetting, enc)
}

var badName = regexp.MustCompile(`[^A-Za-z0-9._-]`)

func (s *Service) peerName() string {
	h := s.o.PeerName
	if h == "" {
		h, _ = os.Hostname()
	}
	h = strings.Trim(badName.ReplaceAllString(h, "-"), "-._")
	if h == "" {
		h = "easydns"
	}
	if len(h) > 55 {
		h = h[:55]
	}
	return h
}

func randomID() string {
	b := make([]byte, 6)
	_, _ = rand.Read(b)
	return "src_" + hex.EncodeToString(b)
}

func tokenSecret(id string) string { return tokenPrefix + id + ".token" }

// ---------------------------------------------------------------- clients

// client is a client of a source's nodes, each trusting only its own CA,
// the node that answered last first.
func (s *Service) client(ctx context.Context, src *Source, withToken bool) (*Client, error) {
	c := &Client{}
	var bad error
	for _, n := range order(src) {
		hc, err := s.o.HTTP([]byte(n.CAPEM))
		if err != nil {
			bad = fmt.Errorf("node %s: %w", n.key(), err)
			continue
		}
		c.Endpoints = append(c.Endpoints, Endpoint{Key: n.key(), Base: n.BaseURL, HTTP: hc})
	}
	if len(c.Endpoints) == 0 {
		if bad == nil {
			bad = errors.New("no address to reach the appliance at")
		}
		return nil, bad
	}
	if withToken {
		tok, err := s.o.Secrets.Get(ctx, src.TokenSecret)
		if err != nil {
			return nil, fmt.Errorf("the link token is missing: unpair and pair again (%w)", err)
		}
		c.Token = tok
	}
	return c, nil
}

// note records what each node did in c's last call (not for a call the
// caller cancelled).
func (s *Service) note(ctx context.Context, id string, c *Client) {
	if c == nil || len(c.Tried) == 0 || ctx.Err() != nil {
		return
	}
	now := s.now()
	_, _ = s.update(ctx, id, func(x *Source) error { noteAttempts(x, c.Tried, now); return nil })
}

// logNotes logs what a node list update changed.
func (s *Service) logNotes(name string, notes []string) {
	for _, n := range notes {
		s.o.Log.Info("sources: nodes", "source", name, "change", n)
	}
}

// update reads, changes and writes a source under the row lock.
func (s *Service) update(ctx context.Context, id string, f func(src *Source) error) (*Source, error) {
	s.smu.Lock()
	defer s.smu.Unlock()
	src, err := s.o.Store.Get(ctx, id)
	if err != nil {
		return nil, err
	}
	if err := f(src); err != nil {
		return nil, err
	}
	return src, s.o.Store.Put(ctx, src)
}

// ---------------------------------------------------------------- pairing

// PairSourceRequest pairs an appliance.
type PairSourceRequest struct {
	Link   string `json:"link" minLength:"1" example:"eo5glink://core.example.net:8443?v=1&code=K7QF-9MZD-2WXC-HT4N-PV8R-6JLA&pin=sha256:3q2-7wQ9uYdM0kW1Z1o1n7b6q6m1e9cX0kq2b3b4d5c&exp=2026-12-17T08:15:00Z&kind=easydns" doc:"The appliance's one-time pairing link (EasyOpen5GS: IMS & voice → Pair → EasyDNS)"`
	Policy string `json:"policy,omitempty" required:"false" enum:"auto,hold" doc:"auto (absent): deploy the appliance's validated changes at once; hold: wait for approval"`
}

// Pair pairs an appliance from its pairing link: it checks the CA against
// the link's pin before anything is sent, exchanges the code for the link
// token, stores the token in the secret store, then fetches and merges the
// appliance's DNS manifest.
func (s *Service) Pair(ctx context.Context, in PairSourceRequest, actor audit.Actor) (*Source, error) {
	pol := in.Policy
	if pol == "" {
		pol = PolicyAuto
	}
	if pol != PolicyAuto && pol != PolicyHold {
		return nil, ErrPolicy
	}
	pl, err := ParsePairingLink(in.Link)
	if err != nil {
		return nil, err
	}
	if !pl.Exp.IsZero() && s.now().After(pl.Exp) {
		return nil, fmt.Errorf("%w: it expired at %s; make a new one on the appliance", ErrPairingLink, pl.Exp.UTC().Format(time.RFC3339))
	}
	h, err := s.o.Hello(ctx, pl.Host)
	if err != nil {
		return nil, fmt.Errorf("reach the appliance at %s: %w", pl.Host, err)
	}
	if h.Product != "EasyOpen5GS" {
		return nil, fmt.Errorf("%s is not an EasyOpen5GS core (it says %q)", pl.Host, h.Product)
	}
	if pin, err := Pin([]byte(h.TLS.CAPEM)); err != nil || pin != pl.Pin || h.TLS.Pin != pl.Pin {
		return nil, ErrPin
	}
	s.smu.Lock()
	srcs, err := s.o.Store.List(ctx)
	s.smu.Unlock()
	if err != nil {
		return nil, err
	}
	for _, x := range srcs {
		if x.Kind == telecom.KindCore && x.InstanceID == h.InstanceID {
			return nil, fmt.Errorf("%w (%s, paired %s): unpair it first to pair it again", ErrAlreadyPaired, x.Name, x.PairedAt.Format(time.RFC3339))
		}
	}
	myID, err := s.instanceID(ctx)
	if err != nil {
		return nil, err
	}
	name := pl.Host
	if host, _, err := net.SplitHostPort(pl.Host); err == nil {
		name = host
	}
	src := &Source{ID: randomID(), Kind: telecom.KindCore, InstanceID: h.InstanceID, Name: name, Product: h.Product,
		BaseURLs: []string{"https://" + pl.Host}, CAPEM: h.TLS.CAPEM, Pin: pl.Pin, Policy: pol, State: StateLinked,
		PairedAt: s.now(), PairedBy: actor.Name}
	src.TokenSecret = tokenSecret(src.ID)
	c, err := s.client(ctx, src, false)
	if err != nil {
		return nil, err
	}
	res, err := c.Pair(ctx, pl.Code, Peer{Kind: PeerKind, InstanceID: myID, Name: s.peerName(), UIURL: s.o.UIURL, Version: s.o.Version, LinkAPI: []int{1}})
	if err != nil {
		return nil, err
	}
	var ci CoreInfo
	_ = json.Unmarshal(res.CoreManifest, &ci)
	src.LinkID, src.Scopes, src.Version = res.LinkID, res.Scopes, ci.Product.Version
	if src.Scopes == nil {
		src.Scopes = []string{}
	}
	// The nodes: the address paired with, and a pair's nodes as its
	// manifest states them (read over the connection the pin verified).
	now := s.now()
	src.Nodes = []Node{pairedNode(src)}
	noteAttempts(src, c.Tried, now)
	if ns, present, bad := apiNodes(res.CoreManifest); present {
		s.logNotes(name, mergeNodes(src, ns, now))
		for _, b := range bad {
			s.o.Log.Warn("sources: a node in the core's api_nodes is left out", "source", name, "err", b)
		}
	}
	if _, err := s.o.Secrets.Put(ctx, src.TokenSecret, res.Token, "EasyOpen5GS link token ("+name+")"); err != nil {
		s.undoPair(ctx, c, res.Token)
		return nil, err
	}
	res.Token = ""
	s.smu.Lock()
	err = s.o.Store.Put(ctx, src)
	s.smu.Unlock()
	if err != nil {
		tok, _ := s.o.Secrets.Get(ctx, src.TokenSecret)
		s.undoPair(ctx, c, tok)
		_ = s.o.Secrets.Delete(ctx, src.TokenSecret)
		return nil, err
	}
	s.auditWrite(ctx, audit.Entry{Actor: actor, Action: "sources.pair", TargetType: "source", TargetID: src.ID,
		Details: map[string]any{"kind": src.Kind, "instance_id": src.InstanceID, "name": src.Name, "link_id": src.LinkID, "policy": pol}})
	// The first manifest, now: the answer shows what the appliance serves.
	if _, err := s.fetch(ctx, src.ID, true, actor); err != nil {
		s.o.Log.Warn("sources: first DNS manifest", "source", src.Name, "err", err)
	}
	s.startWorker(src.ID)
	return s.o.Store.Get(ctx, src.ID)
}

// undoPair tells the appliance to drop a link EasyDNS could not keep.
func (s *Service) undoPair(ctx context.Context, c *Client, token string) {
	if token == "" {
		return
	}
	cc := *c
	cc.Token = token
	_ = cc.Unpair(ctx)
}

// UnpairSourceResult says how an unpairing went.
type UnpairSourceResult struct {
	// Note, when set, says the appliance could not be told.
	Note  string `json:"note,omitempty"`
	JobID uint64 `json:"job_id,omitempty" doc:"The deployment that removes the appliance's records (0: none needed or nothing deployed yet)"`
}

// Unpair unlinks an appliance on both sides (the appliance is told first,
// best effort), forgets its token and removes its records from the plan
// (pinned sets stay).
func (s *Service) Unpair(ctx context.Context, id string, actor audit.Actor) (*UnpairSourceResult, error) {
	src, err := s.o.Store.Get(ctx, id)
	if err != nil {
		return nil, err
	}
	s.stopWorker(id)
	out := &UnpairSourceResult{}
	if c, err := s.client(ctx, src, true); err == nil {
		if uerr := c.Unpair(ctx); uerr != nil && Code(uerr) != "link.token_revoked" && Code(uerr) != "not_found" {
			out.Note = "the appliance could not be told (" + uerr.Error() + "): remove the EasyDNS link on it too"
		}
	} else {
		out.Note = err.Error()
	}
	if err := s.o.Secrets.Delete(ctx, src.TokenSecret); err != nil && !errors.Is(err, secretstore.ErrNotFound) {
		return nil, err
	}
	s.smu.Lock()
	err = s.o.Store.Delete(ctx, id)
	s.smu.Unlock()
	if err != nil {
		return nil, err
	}
	s.auditWrite(ctx, audit.Entry{Actor: actor, Action: "sources.unpair", TargetType: "source", TargetID: id,
		Details: map[string]any{"name": src.Name, "instance_id": src.InstanceID, "note": out.Note}})
	out.JobID, _ = s.reconcile(ctx, fmt.Sprintf("%s was unpaired: its records are removed", src.Name), actor, nil)
	return out, nil
}

// Rotate replaces the link token (the old one works 10 more minutes on
// the appliance).
func (s *Service) Rotate(ctx context.Context, id string, actor audit.Actor) (*Source, error) {
	src, err := s.o.Store.Get(ctx, id)
	if err != nil {
		return nil, err
	}
	c, err := s.client(ctx, src, true)
	if err != nil {
		return nil, err
	}
	r, err := c.Rotate(ctx)
	s.note(ctx, id, c)
	if err != nil {
		s.failed(ctx, id, err)
		return nil, err
	}
	if _, err := s.o.Secrets.Put(ctx, src.TokenSecret, r.Token, "EasyOpen5GS link token ("+src.Name+")"); err != nil {
		return nil, err
	}
	r.Token = ""
	s.auditWrite(ctx, audit.Entry{Actor: actor, Action: "sources.rotate", TargetType: "source", TargetID: id, Details: map[string]any{"name": src.Name}})
	return s.o.Store.Get(ctx, id)
}

// SetPolicy sets a source's policy; switching to auto lets a held change
// through when it doesn't conflict.
func (s *Service) SetPolicy(ctx context.Context, id, policy string, actor audit.Actor) (*Source, error) {
	if policy != PolicyAuto && policy != PolicyHold {
		return nil, ErrPolicy
	}
	src, err := s.update(ctx, id, func(src *Source) error { src.Policy = policy; return nil })
	if err != nil {
		return nil, err
	}
	s.auditWrite(ctx, audit.Entry{Actor: actor, Action: "sources.policy", TargetType: "source", TargetID: id, Details: map[string]any{"policy": policy}})
	if policy == PolicyAuto {
		_, _ = s.reconcile(ctx, fmt.Sprintf("%s's policy is auto", src.Name), actor, nil)
	}
	return s.o.Store.Get(ctx, id)
}

// SyncNow fetches a source's manifest at once and merges it.
func (s *Service) SyncNow(ctx context.Context, id string, actor audit.Actor) (*Source, error) {
	if _, err := s.fetch(ctx, id, true, actor); err != nil {
		return nil, err
	}
	s.nudge(id)
	return s.o.Store.Get(ctx, id)
}

// SourceLinkStatus asks the appliance for the link's status (GET /link/status).
func (s *Service) LinkStatus(ctx context.Context, id string) (*SourceLinkStatus, error) {
	src, err := s.o.Store.Get(ctx, id)
	if err != nil {
		return nil, err
	}
	c, err := s.client(ctx, src, true)
	if err != nil {
		return nil, err
	}
	st, err := c.Status(ctx)
	s.note(ctx, id, c)
	if err != nil {
		s.failed(ctx, id, err)
		return nil, err
	}
	return st, nil
}

// Get returns a source.
func (s *Service) Get(ctx context.Context, id string) (*Source, error) { return s.o.Store.Get(ctx, id) }

// List returns every source, in pairing order.
func (s *Service) List(ctx context.Context) ([]*Source, error) { return s.o.Store.List(ctx) }

// CorePool is one UE address pool a paired packet core announces, from its
// DNS manifest facts: Name is the data network, Subnet the pool CIDR.
type CorePool struct {
	Source  string
	Name    string
	Subnet  string
	Purpose string
}

// CorePools are the UE address pools of every paired core (its data
// networks), decoded from the accepted manifests' facts. EasyDNS's FRR
// import always accepts these, so it tracks a core's pools without a frozen
// accept list (a data network added to the core is accepted on the next
// render). Deduplicated by subnet, in pairing order.
func (s *Service) CorePools() []CorePool {
	s.mu.Lock()
	accepted := append([]acceptedManifest(nil), s.accepted...)
	s.mu.Unlock()
	var out []CorePool
	seen := map[string]bool{}
	for _, a := range accepted {
		if a.m == nil || len(a.m.Facts) == 0 {
			continue
		}
		var f struct {
			DNNs []struct {
				Name     string `json:"name"`
				IPv4Pool string `json:"ipv4_pool"`
				Purpose  string `json:"purpose"`
			} `json:"dnns"`
		}
		if json.Unmarshal(a.m.Facts, &f) != nil {
			continue
		}
		for _, d := range f.DNNs {
			if d.IPv4Pool == "" || seen[d.IPv4Pool] {
				continue
			}
			seen[d.IPv4Pool] = true
			out = append(out, CorePool{Source: a.name, Name: d.Name, Subnet: d.IPv4Pool, Purpose: d.Purpose})
		}
	}
	return out
}

// ---------------------------------------------------------------- sync

// failed records a failed contact: the state says what kind.
func (s *Service) failed(ctx context.Context, id string, err error) {
	state := classify(err)
	now := s.now()
	_, _ = s.update(ctx, id, func(src *Source) error {
		src.State, src.LastError, src.LastErrorAt = state, err.Error(), &now
		return nil
	})
}

var errOtherInstance = errors.New("another appliance answers at this address")

// classify is the state a failed contact leaves a source in. With several
// nodes tried: unlinked when one says the link is gone (the pair shares
// it), trust_failed only when no node's certificate verified, error when
// a node refused the call, else unreachable (every node down or standby:
// tried again).
func classify(err error) string {
	leaves := []error{err}
	var ne NodeErrors
	if errors.As(err, &ne) {
		leaves = ne.Unwrap()
	}
	var e *Error
	for _, l := range leaves {
		if Code(l) == "link.token_revoked" || (errors.As(l, &e) && e.LinkState == "unlinked") {
			return StateUnlinked
		}
	}
	if !slices.ContainsFunc(leaves, func(l error) bool { return !TrustError(l) }) {
		return StateTrustFailed
	}
	for _, l := range leaves {
		if errors.As(l, &e) && e.Status < 500 {
			return StateError
		}
	}
	if errors.Is(err, telecom.ErrSchema) || errors.Is(err, errOtherInstance) {
		return StateError
	}
	return StateUnreachable
}

// fetch reads a source's manifest (full: without If-None-Match and at
// once; else the long poll) and merges it when it changed or on a full
// fetch. It reports whether the manifest changed.
func (s *Service) fetch(ctx context.Context, id string, full bool, actor audit.Actor) (bool, error) {
	src, err := s.o.Store.Get(ctx, id)
	if err != nil {
		return false, err
	}
	c, err := s.client(ctx, src, true)
	if err != nil {
		s.failed(ctx, id, err)
		return false, err
	}
	etag, wait := src.ETag, s.o.Wait
	if full {
		etag, wait = "", 0
	}
	rctx, cancel := context.WithTimeout(ctx, time.Duration(wait+30)*time.Second)
	defer cancel()
	ans, err := c.DNS(rctx, etag, wait)
	s.note(ctx, id, c)
	if err != nil {
		if ctx.Err() == nil {
			s.failed(ctx, id, err)
		}
		return false, err
	}
	s.keepCluster(ans.Cluster)
	return s.received(ctx, id, ans, full, actor)
}

// received stores a manifest answer and merges it. Changes are told by
// the content's hash, never by the core's revision: after a failover the
// revision can repeat with other content or go back (the nodes' replicas
// are asynchronous); either makes a full resync.
func (s *Service) received(ctx context.Context, id string, ans *DNSAnswer, full bool, actor audit.Actor) (bool, error) {
	changed, resync := false, ""
	var rev int64
	var name string
	var notes []string
	now := s.now()
	_, err := s.update(ctx, id, func(src *Source) error {
		name = src.Name
		if !ans.NotModified {
			m, err := telecom.Decode(src.Kind, ans.Manifest)
			if err != nil {
				return err
			}
			if m.InstanceID != src.InstanceID {
				return fmt.Errorf("%w: %s answers as instance %s, paired as %s: pair it again", errOtherInstance, src.Name, m.InstanceID, src.InstanceID)
			}
			if ns, present, bad := apiNodes(ans.Manifest); present {
				notes = append(notes, mergeNodes(src, ns, now)...)
				for _, b := range bad {
					notes = append(notes, "left out of api_nodes: "+b.Error())
				}
			}
			// The answering node's client addresses; the view matches
			// every node's.
			if len(src.Nodes) == 0 {
				src.Nodes = []Node{pairedNode(src)}
			}
			key := ans.Node
			if key == "" {
				key = pairedKey
			}
			if i := slices.IndexFunc(src.Nodes, func(n Node) bool { return n.key() == key }); i >= 0 {
				ca := slices.Clone(m.ClientAddresses)
				slices.Sort(ca)
				src.Nodes[i].ClientAddresses = slices.Compact(ca)
			}
			m.ClientAddresses = unionClients(src)
			hash := contentHash(m)
			if src.ManifestHash != "" {
				switch {
				case m.Revision < src.Revision:
					resync = fmt.Sprintf("the core's revision went back from %d to %d (node %s answered)", src.Revision, m.Revision, key)
				case m.Revision == src.Revision && recordsHash(m) != recordsHashOf(src.Kind, src.Manifest):
					resync = fmt.Sprintf("the core's revision %d came back with other records (node %s answered)", m.Revision, key)
				}
			}
			raw, err := json.Marshal(m)
			if err != nil {
				return err
			}
			changed = hash != src.ManifestHash
			src.Manifest, src.ManifestHash, src.Revision, src.ETag = raw, hash, m.Revision, ans.ETag
			if hash == src.AcceptedHash {
				// The content served: nothing waits.
				src.AcceptedManifest, src.AcceptedRevision = raw, m.Revision
			}
			if resync != "" {
				// The next fetch reads the manifest whole again.
				src.Resync, src.ETag = &Resync{At: now, Reason: resync}, ""
			}
			if src.Product == "" {
				src.Product = m.Product.Name
			}
			if m.Product.Version != "" {
				src.Version = m.Product.Version
			}
		}
		rev = src.Revision
		src.State, src.LastError, src.LastErrorAt = StateLinked, "", nil
		src.LastSyncAt = &now
		return nil
	})
	if err != nil {
		s.failed(ctx, id, err)
		return false, err
	}
	s.logNotes(name, notes)
	if resync != "" {
		s.o.Log.Warn("sources: full resync", "source", name, "reason", resync)
	}
	if changed || full || resync != "" {
		why := fmt.Sprintf("Telecom sync: %s revision %d", name, rev)
		switch {
		case resync != "":
			why = fmt.Sprintf("Telecom sync: %s revision %d (full resync: %s)", name, rev, resync)
		case !changed:
			why = fmt.Sprintf("Telecom sync: %s revision %d (reconcile)", name, rev)
		}
		if _, err := s.reconcile(ctx, why, actor, nil); err != nil {
			return changed, err
		}
	}
	return changed, nil
}

// recordsHash identifies a manifest's records alone.
func recordsHash(m *telecom.Manifest) string {
	x := *m
	x.ClientAddresses = nil
	return contentHash(&x)
}

func recordsHashOf(kind string, raw []byte) string {
	m, err := telecom.Decode(kind, raw)
	if err != nil {
		return ""
	}
	return recordsHash(m)
}

// worker follows one source.
type worker struct {
	cancel context.CancelFunc
	mu     sync.Mutex
	// poll cancels the long poll in flight; now asks for a fetch at once.
	poll context.CancelFunc
	now  bool
	wake chan struct{}
}

func (s *Service) startWorker(id string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.runCtx == nil || s.workers[id] != nil {
		return
	}
	ctx, cancel := context.WithCancel(s.runCtx)
	w := &worker{cancel: cancel, wake: make(chan struct{}, 1)}
	s.workers[id] = w
	go s.pollLoop(ctx, id, w)
	go s.heartbeatLoop(ctx, id, w)
}

func (s *Service) stopWorker(id string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if w := s.workers[id]; w != nil {
		w.cancel()
		delete(s.workers, id)
	}
}

// nudge makes a source's worker fetch at once (cancelling its long poll).
func (s *Service) nudge(id string) {
	s.mu.Lock()
	w := s.workers[id]
	s.mu.Unlock()
	if w == nil {
		return
	}
	w.mu.Lock()
	w.now = true
	if w.poll != nil {
		w.poll()
	}
	w.mu.Unlock()
	select {
	case w.wake <- struct{}{}:
	default:
	}
}

func (s *Service) pollLoop(ctx context.Context, id string, w *worker) {
	backoff := time.Duration(0)
	var lastFull time.Time
	for ctx.Err() == nil {
		src, err := s.o.Store.Get(ctx, id)
		if errors.Is(err, ErrNotFound) {
			return
		}
		if err == nil && (src.State == StateUnlinked || src.State == StateTrustFailed) {
			// Nothing to ask until the administrator acts (sync now).
			select {
			case <-ctx.Done():
				return
			case <-w.wake:
			case <-time.After(s.o.Reconcile):
			}
			w.mu.Lock()
			w.now = false
			w.mu.Unlock()
			_, _ = s.fetch(ctx, id, true, SystemActor)
			continue
		}
		w.mu.Lock()
		full := w.now || s.now().Sub(lastFull) >= s.o.Reconcile
		w.now = false
		pctx, cancel := context.WithCancel(ctx)
		w.poll = cancel
		w.mu.Unlock()
		if err == nil {
			_, err = s.fetch(pctx, id, full, SystemActor)
		}
		nudged := pctx.Err() != nil && ctx.Err() == nil
		cancel()
		w.mu.Lock()
		w.poll = nil
		w.mu.Unlock()
		if nudged {
			continue
		}
		if err != nil {
			backoff = min(max(backoff*2, s.o.Backoff), 60*time.Second)
			select {
			case <-ctx.Done():
				return
			case <-w.wake:
			case <-time.After(backoff):
			}
			continue
		}
		backoff = 0
		if full {
			lastFull = s.now()
		}
	}
}

func (s *Service) heartbeatLoop(ctx context.Context, id string, w *worker) {
	t := time.NewTicker(s.o.Heartbeat)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
		if err := s.beat(ctx, id); err == nil {
			continue
		} else if ctx.Err() != nil {
			return
		}
	}
}

// beat sends one heartbeat with EasyDNS's summary; an ETag other than the
// one held makes the worker fetch at once.
func (s *Service) beat(ctx context.Context, id string) error {
	src, err := s.o.Store.Get(ctx, id)
	if err != nil {
		return err
	}
	if src.State == StateUnlinked || src.State == StateTrustFailed {
		return nil
	}
	c, err := s.client(ctx, src, true)
	if err != nil {
		return err
	}
	st, err := c.Heartbeat(ctx, s.summary(src), s.now())
	s.note(ctx, id, c)
	if err != nil {
		if ctx.Err() == nil {
			s.failed(ctx, id, err)
		}
		return err
	}
	s.refreshNodes(ctx, id, c)
	raw, _ := json.Marshal(st)
	now := s.now()
	recovered := false
	_, err = s.update(ctx, id, func(x *Source) error {
		x.LastHeartbeatAt, x.PeerStatus = &now, raw
		if x.State == StateUnreachable || x.State == StateError {
			x.State, x.LastError, x.LastErrorAt, recovered = StateLinked, "", nil, true
		}
		return nil
	})
	if recovered || (st.DNSETag != "" && st.DNSETag != src.ETag) {
		s.nudge(id)
	}
	return err
}

// refreshNodes reads the pair's nodes from the core's link manifest (its
// api_nodes, over the connection that just verified), then asks each other
// node its role over that node's own pinned connection. A core without
// them (404, 403: no high availability) changes nothing.
func (s *Service) refreshNodes(ctx context.Context, id string, c *Client) {
	src, err := s.o.Store.Get(ctx, id)
	if err != nil {
		return
	}
	cc := &Client{Endpoints: c.Endpoints, Token: c.Token, Sleep: c.Sleep}
	if c.Answered != "" {
		// The node that answered the heartbeat first.
		slices.SortStableFunc(cc.Endpoints, func(a, b Endpoint) int {
			return boolRank(a.Key != c.Answered) - boolRank(b.Key != c.Answered)
		})
	}
	raw, etag, err := cc.CoreManifest(ctx, src.CoreETag)
	if err == nil && raw != nil {
		now := s.now()
		var notes []string
		_, _ = s.update(ctx, id, func(x *Source) error {
			x.CoreETag = etag
			if ns, present, bad := apiNodes(raw); present {
				notes = mergeNodes(x, ns, now)
				for _, b := range bad {
					notes = append(notes, "left out of api_nodes: "+b.Error())
				}
			}
			var ci CoreInfo
			if json.Unmarshal(raw, &ci) == nil && ci.Product.Version != "" {
				x.Version = ci.Product.Version
			}
			return nil
		})
		s.logNotes(src.Name, notes)
	}
	src, err = s.o.Store.Get(ctx, id)
	if err != nil || len(src.Nodes) < 2 {
		return
	}
	for _, n := range src.Nodes {
		if n.key() == src.ActiveNode {
			continue
		}
		hc, err := s.o.HTTP([]byte(n.CAPEM))
		if err != nil {
			continue
		}
		pc := &Client{Endpoints: []Endpoint{{Key: n.key(), Base: n.BaseURL, HTTP: hc}}, Sleep: c.Sleep}
		rctx, cancel := context.WithTimeout(ctx, 10*time.Second)
		r, err := pc.HARole(rctx)
		cancel()
		if ctx.Err() != nil {
			return
		}
		now := s.now()
		_, _ = s.update(ctx, id, func(x *Source) error {
			i := slices.IndexFunc(x.Nodes, func(m Node) bool { return m.key() == n.key() })
			if i < 0 {
				return nil
			}
			m := &x.Nodes[i]
			var e *Error
			switch {
			case err == nil:
				m.LastAnswerAt, m.PinState, m.LastError, m.LastErrorAt = &now, PinVerified, "", nil
				if r.Role != "" {
					m.Role, m.RoleSeenAt = r.Role, &now
				}
			case errors.As(err, &e):
				// It answered (a core without GET /ha/role).
				m.LastAnswerAt, m.PinState = &now, PinVerified
			case TrustError(err):
				m.PinState, m.LastError, m.LastErrorAt = PinMismatch, "refused: its certificate does not chain to the CA pinned for it ("+err.Error()+")", &now
			default:
				m.LastError, m.LastErrorAt = err.Error(), &now
			}
			return nil
		})
	}
}

func boolRank(b bool) int {
	if b {
		return 1
	}
	return 0
}

// summary is EasyDNS's status in a heartbeat (shown on the appliance).
func (s *Service) summary(src *Source) map[string]any {
	zones, records := 0, 0
	s.mu.Lock()
	acc := s.accepted
	s.mu.Unlock()
	for _, d := range generate(acc, "127.0.0.1") {
		if d.Source == src.InstanceID {
			zones, records = len(d.Zones), d.Records()
		}
	}
	result, detail := "pass", fmt.Sprintf("EasyDNS serves revision %d (%d zones, %d records)", src.AcceptedRevision, zones, records)
	if held(src) {
		result, detail = "warn", fmt.Sprintf("revision %d waits on EasyDNS (%s policy); revision %d is served", src.Revision, src.Policy, src.AcceptedRevision)
	}
	return map[string]any{"product": "EasyDNS", "version": s.o.Version, "zones_served": zones, "records_served": records,
		"accepted_revision": src.AcceptedRevision, "policy": src.Policy,
		"checks": []map[string]any{{"id": "easydns.serving", "result": result, "title": "EasyDNS serves the core's records", "detail": detail}}}
}

// ---------------------------------------------------------------- merge

// acceptedManifest is a source's manifest as the merge reads it.
type acceptedManifest struct {
	kind, name string
	m          *telecom.Manifest
}

// manifests decodes every source's accepted manifest, or its latest one
// for the sources in latest.
func manifests(srcs []*Source, latest map[string]bool) []acceptedManifest {
	var out []acceptedManifest
	for _, src := range srcs {
		raw := src.AcceptedManifest
		if latest[src.ID] {
			raw = src.Manifest
		}
		if len(raw) == 0 {
			continue
		}
		m, err := telecom.Decode(src.Kind, raw)
		if err != nil {
			continue
		}
		out = append(out, acceptedManifest{src.Kind, src.Name, m})
	}
	return out
}

// generate makes the sources' records for a plan whose authoritative
// address is auth (telecom.AuthAddress).
func generate(ms []acceptedManifest, auth string) []telecom.Desired {
	out := make([]telecom.Desired, 0, len(ms))
	for _, x := range ms {
		out = append(out, telecom.Generate(x.kind, x.name, x.m, auth))
	}
	return out
}

// mergeInto merges manifests into a plan (the plan's own authoritative
// address for the glue).
func mergeInto(pl dnsplan.Plan, ms []acceptedManifest) telecom.Result {
	return telecom.Merge(pl, generate(ms, telecom.AuthAddress(pl)))
}

// held reports a received manifest whose content isn't the one served.
func held(src *Source) bool {
	return len(src.Manifest) > 0 && src.ManifestHash != src.AcceptedHash
}

func samePlan(a, b dnsplan.Plan) bool {
	ja, _ := json.Marshal(a)
	jb, _ := json.Marshal(b)
	return bytes.Equal(ja, jb)
}

// reconcile merges the sources into the DNS plan: the auto sources' new
// manifests are accepted when they don't conflict; the draft gets every
// accepted record; the plan in force gets them through a deployment
// (nothing is deployed while a merge finds conflicts, before the first
// deployment, or again after a deployment of the same plan failed). base,
// when given, stands for the plan in force (a conflict resolution). It
// returns the deployment's job (0: none).
func (s *Service) reconcile(ctx context.Context, why string, actor audit.Actor, base *dnsplan.Plan) (uint64, error) {
	s.rmu.Lock()
	defer s.rmu.Unlock()
	return s.reconcileLocked(ctx, why, actor, base)
}

// reconcileLocked is reconcile with rmu held (an approval or a resolution
// accepts and deploys in one step, so no other merge slips in between).
func (s *Service) reconcileLocked(ctx context.Context, why string, actor audit.Actor, base *dnsplan.Plan) (uint64, error) {
	if s.o.DNS.Running() != 0 {
		s.retryLater(why)
		return 0, nil
	}
	st, err := s.o.DNS.Load(ctx)
	if err != nil {
		return 0, err
	}
	s.smu.Lock()
	srcs, err := s.o.Store.List(ctx)
	s.smu.Unlock()
	if err != nil {
		return 0, err
	}
	var applied *dnsplan.Plan
	if st.Applied != nil && st.Deployed {
		a := *st.Applied
		applied = &a
	}
	if base != nil {
		applied = base
	}
	ref := st.Plan
	if applied != nil {
		ref = *applied
	}
	names := map[string]string{}
	for _, src := range srcs {
		names[src.InstanceID] = src.Name
	}
	// Accept what the auto sources sent, one at a time, unless it conflicts.
	latest := map[string]bool{}
	for _, src := range srcs {
		if src.Policy != PolicyAuto || !held(src) {
			continue
		}
		trial := map[string]bool{src.ID: true}
		for k := range latest {
			trial[k] = true
		}
		r := mergeInto(ref, manifests(srcs, trial))
		if slices.ContainsFunc(r.Conflicts, func(c telecom.Conflict) bool { return c.Involves(src.InstanceID) }) {
			continue
		}
		now := s.now()
		if _, err := s.update(ctx, src.ID, func(x *Source) error {
			x.AcceptedManifest, x.AcceptedRevision, x.AcceptedHash, x.AcceptedAt = x.Manifest, x.Revision, x.ManifestHash, &now
			return nil
		}); err != nil {
			return 0, err
		}
		latest[src.ID] = true
		src.AcceptedManifest, src.AcceptedRevision, src.AcceptedHash = src.Manifest, src.Revision, src.ManifestHash
	}
	acc := manifests(srcs, nil)
	s.mu.Lock()
	s.accepted, s.names = acc, names
	s.mu.Unlock()
	if len(acc) == 0 && !touches(&st.Plan) && !touches(applied) {
		// Nothing paired, nothing of the sync's in the plans.
		return 0, nil
	}

	// The draft.
	if st.Saved || st.Applied != nil || len(acc) > 0 {
		if r := mergeInto(st.Plan, acc); !samePlan(r.Plan, st.Plan) {
			if _, err := s.o.DNS.SaveDraft(ctx, r.Plan); err != nil {
				return 0, err
			}
		}
	}
	// The plan in force.
	if applied == nil {
		return 0, nil
	}
	r := mergeInto(*applied, acc)
	target := r.Plan
	if samePlan(target, *applied) {
		return 0, nil
	}
	if len(r.Conflicts) > 0 {
		s.setLast(&TelecomDeploy{Status: "refused", Reason: why, Error: fmt.Sprintf("%d conflicts hold the deployment: resolve them on Telecom DNS", len(r.Conflicts)), At: s.now()})
		return 0, nil
	}
	hash := planHash(target)
	s.mu.Lock()
	failed := s.failedHash == hash
	s.mu.Unlock()
	if failed && actor == SystemActor {
		return 0, nil
	}
	reason := describe(why, deploy.ZoneDiffs(applied, target))
	title := "Deploy telecom DNS changes"
	jobID, err := s.o.DNS.Deploy(ctx, deploy.DeployRequest{Plan: &target, KeepDraft: true, Source: deploy.SourceTelecom, Actor: actor,
		Reason: reason, Title: title, Trigger: "Telecom sync"})
	if errors.Is(err, deploy.ErrBusy) {
		s.retryLater(why)
		return 0, nil
	}
	if err != nil {
		s.mu.Lock()
		s.failedHash = hash
		s.mu.Unlock()
		s.setLast(&TelecomDeploy{Status: "refused", Reason: reason, Error: err.Error(), At: s.now()})
		s.auditWrite(ctx, audit.Entry{Actor: actor, Action: "telecom.deploy", TargetType: "dns", TargetID: "plan", Result: audit.ResultFailure,
			Error: err.Error(), Details: map[string]any{"reason": reason}})
		return 0, err
	}
	s.setLast(&TelecomDeploy{JobID: jobID, Status: "running", Reason: reason, At: s.now()})
	go s.watch(context.WithoutCancel(ctx), jobID, hash, target, reason)
	return jobID, nil
}

func planHash(pl dnsplan.Plan) string {
	b, _ := json.Marshal(pl)
	return fmt.Sprintf("%x", b)
}

// describe is a deployment's reason: why, and how many sets change.
func describe(why string, zs []deploy.ZoneDiff) string {
	var a, c, r int
	for _, z := range zs {
		a, c, r = a+len(z.Added), c+len(z.Changed), r+len(z.Removed)
	}
	return fmt.Sprintf("%s (%d sets added, %d changed, %d removed)", why, a, c, r)
}

func (s *Service) setLast(d *TelecomDeploy) {
	s.mu.Lock()
	s.last = d
	s.mu.Unlock()
}

// retryLater merges again once the running deployment is over.
func (s *Service) retryLater(why string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.retrying || s.runCtx == nil {
		return
	}
	s.retrying = true
	ctx := s.runCtx
	go func() {
		for {
			select {
			case <-ctx.Done():
				return
			case <-time.After(s.o.BusyRetry):
			}
			if s.o.DNS.Running() == 0 {
				break
			}
		}
		s.mu.Lock()
		s.retrying = false
		s.mu.Unlock()
		_, _ = s.reconcile(ctx, why, SystemActor, nil)
	}()
}

// watch follows a deployment job to its end and records how it went.
func (s *Service) watch(ctx context.Context, jobID uint64, hash string, target dnsplan.Plan, reason string) {
	deadline := time.Now().Add(30 * time.Minute)
	for s.o.DNS.Running() == jobID && time.Now().Before(deadline) {
		select {
		case <-ctx.Done():
			return
		case <-time.After(s.o.JobPoll):
		}
	}
	st, err := s.o.DNS.Load(ctx)
	ok := err == nil && st.Applied != nil && samePlan(*st.Applied, target)
	info := &TelecomDeploy{JobID: jobID, Status: "verified", Reason: reason, At: s.now()}
	s.mu.Lock()
	if ok {
		s.failedHash = ""
	} else {
		s.failedHash = hash
		info.Status, info.Error = "failed", fmt.Sprintf("the deployment job %d failed: the previous configuration stays (see Jobs)", jobID)
	}
	s.last = info
	s.mu.Unlock()
}

// touches reports whether a plan holds anything the sync made: generated
// sets or zones, or a source's view.
func touches(pl *dnsplan.Plan) bool {
	if pl == nil {
		return false
	}
	for _, v := range pl.Views {
		if telecom.IsSourceView(v.Name) {
			return true
		}
	}
	for _, z := range pl.Zones {
		if z.Origin != nil && z.Origin.Kind == dnsplan.OriginGenerated {
			return true
		}
		for _, r := range z.Records {
			if r.Origin.Kind == dnsplan.OriginGenerated {
				return true
			}
		}
	}
	return false
}

// DraftHook puts the accepted records in a draft being saved (for its own
// authoritative address): generated sets are read-only, so an edited one
// comes back as the appliance sends it. A plan the sync never touched is
// left as it is while nothing is paired.
func (s *Service) DraftHook(_ context.Context, pl dnsplan.Plan) dnsplan.Plan {
	s.mu.Lock()
	acc := s.accepted
	s.mu.Unlock()
	if len(acc) == 0 && !touches(&pl) {
		return pl
	}
	return mergeInto(pl, acc).Plan
}

// ---------------------------------------------------------------- checks

// Checks are the telecom problems of a plan being deployed: every conflict
// is an error (it holds deployment), and so is a generated set edited
// without an override (generated sets are read-only).
func (s *Service) Checks(_ context.Context, pl dnsplan.Plan) []dnsplan.Problem {
	s.mu.Lock()
	acc, names := s.accepted, s.names
	s.mu.Unlock()
	if len(acc) == 0 && !touches(&pl) {
		return nil
	}
	r := mergeInto(pl, acc)
	var ps []dnsplan.Problem
	zoneIdx := map[string]int{}
	for i, z := range pl.Zones {
		if _, ok := zoneIdx[z.Name]; !ok {
			zoneIdx[z.Name] = i
		}
	}
	name := func(id string) string {
		if n := names[id]; n != "" {
			return n
		}
		return id
	}
	for _, c := range r.Conflicts {
		field := ""
		if i, ok := zoneIdx[c.Zone]; ok {
			field = fmt.Sprintf("zones[%d].records", i)
			for j, set := range pl.Zones[i].Records {
				if strings.EqualFold(set.Owner, c.Owner) && set.Type == c.Type {
					field = fmt.Sprintf("zones[%d].records[%d]", i, j)
					break
				}
			}
		}
		var sides []string
		for _, sd := range c.Sides {
			who := "the administrator"
			if sd.Origin.Kind == dnsplan.OriginImported {
				who = "an import"
			}
			if len(sd.Sources) > 0 {
				var ns []string
				for _, id := range sd.Sources {
					ns = append(ns, name(id))
				}
				who = strings.Join(ns, " and ")
			}
			sides = append(sides, fmt.Sprintf("%s: %s", who, strings.Join(sd.Data, " ")))
		}
		ps = append(ps, dnsplan.Problem{Field: field, Severity: dnsplan.SeverityError,
			Message: fmt.Sprintf("Conflict on the %s set of %s (%s). Resolve it on Telecom DNS: keep one version or serve both.", c.Type, c.Name, strings.Join(sides, "; "))})
	}
	// Generated sets must be what the sources generate (a set in a
	// conflict is reported above).
	conflicted := map[string]bool{}
	for _, c := range r.Conflicts {
		conflicted[c.Zone+"\x00"+strings.ToLower(c.Owner)+"\x00"+c.Type] = true
	}
	for i, z := range pl.Zones {
		var mz *dnsplan.Zone
		for k := range r.Plan.Zones {
			if r.Plan.Zones[k].Name == z.Name {
				mz = &r.Plan.Zones[k]
				break
			}
		}
		for j, set := range z.Records {
			if set.Origin.Kind != dnsplan.OriginGenerated || set.Pinned || conflicted[z.Name+"\x00"+strings.ToLower(set.Owner)+"\x00"+set.Type] {
				continue
			}
			found := false
			if mz != nil {
				want, _ := json.Marshal(set)
				for _, m := range mz.Records {
					if got, _ := json.Marshal(m); bytes.Equal(got, want) {
						found = true
						break
					}
				}
			}
			if !found {
				msg := fmt.Sprintf("Generated by %s (%s): generated sets are read-only. Override pins the set to edit it; else the telecom sync puts it back.", name(set.Origin.Source), set.Origin.Rule)
				if _, ok := names[set.Origin.Source]; !ok {
					msg = fmt.Sprintf("Generated by %s, which is no longer paired: the telecom sync removes it. Override pins the set to keep it.", set.Origin.Source)
				}
				ps = append(ps, dnsplan.Problem{Field: fmt.Sprintf("zones[%d].records[%d]", i, j), Severity: dnsplan.SeverityError, Message: msg})
			}
		}
	}
	return ps
}
