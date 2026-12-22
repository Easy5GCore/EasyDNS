// Package deploy deploys the DNS plan (internal/dnsplan) on this host, as
// EasyOpen5GS's provision package deploys the core plan: it keeps the
// draft and the plan in force, previews what a deployment changes (every
// rendered file against the live one, each zone's record sets, serial
// bumps, listeners), has BIND check the whole configuration in the agent's
// stage before anything is written, runs the deployment as a job that
// installs the files, reloads named, verifies every changed zone answers
// its new serial and puts the previous files back when it doesn't, and
// records every verified deployment as a version that can be rolled back
// to (a redeploy).
//
// The plan lives in app_settings under "dns.plan"; versions in
// site_versions (history kind "dns"); deployment attempts with the zone
// serials and hashes in dns_deploys. TSIG secrets live in the secret store
// only (dns.tsig.<key>): the plan names them, keys.conf receives them
// through the agent's secret placeholders, and nothing the package returns
// or logs holds one.
package deploy

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"sync"
	"time"

	"github.com/Easy5GCore/EasyDNS/internal/agentapi"
	"github.com/Easy5GCore/EasyDNS/internal/audit"
	"github.com/Easy5GCore/EasyDNS/internal/dnsplan"
	"github.com/Easy5GCore/EasyDNS/internal/jobs"
	"github.com/Easy5GCore/EasyDNS/internal/secretstore"
)

// Job kinds and version sources.
const (
	JobDeploy      = "dns.deploy"
	JobRollback    = "dns.rollback"
	SourceDeploy   = "dns_deploy"
	SourceRollback = "rollback"
	// SourceTelecom: a change of the paired appliances' records (the
	// telecom sync, or an administrator's approval of a held change).
	SourceTelecom = "telecom"
	// SourceHAPromotion: a node of an HA pair took the active role over
	// (it serves the single-writer zones as their primary since).
	SourceHAPromotion = "ha-promotion"
	// SourceHASingle: a node whose pair ended (a dissolve) redeployed the
	// plan in force converted for a single node (SingleNodePlan); the
	// conversion comes first in the version's summary.
	SourceHASingle = "ha-single"
	// JobHAPromotion is the promotion's job kind.
	JobHAPromotion = "dns.ha_promotion"
)

// Deployment statuses (dns_deploys.status).
const (
	DeployRunning  = "running"
	DeployVerified = "verified"
	DeployFailed   = "failed"
	DeployRestored = "restored"
)

// Component is the configuration-engine component of /etc/bind.
const Component = "dns"

// NamedUnit is BIND's unit.
const NamedUnit = "named.service"

// Agent is the part of the agent a deployment uses (the traced client).
type Agent interface {
	ReadFile(ctx context.Context, path string) (*agentapi.FileInfo, error)
	StatFiles(ctx context.Context, paths []string) ([]agentapi.FileInfo, error)
	Units(ctx context.Context, names []string) ([]agentapi.UnitStatus, error)
	jobs.BindAgent
}

// Engine is the part of the configuration engine a deployment uses: the
// /etc/bind files it writes are recorded in the dns component's history,
// and the merge base of the administrator's edits comes from there.
type Engine interface {
	Reserve(names ...string) (func(), error)
	LastBase(ctx context.Context, component, path string) (string, bool, error)
	RecordWrite(ctx context.Context, component, path, content, rawSHA, source, author string, authorID uint64, reason string) error
}

// Secrets is the secret store.
type Secrets interface {
	Get(ctx context.Context, name string) (string, error)
	Put(ctx context.Context, name, value, description string) (bool, error)
	Delete(ctx context.Context, name string) error
	List(ctx context.Context) ([]secretstore.Meta, error)
}

// Jobs starts and reads jobs.
type Jobs interface {
	Start(ctx context.Context, spec jobs.Spec) (uint64, error)
	Get(ctx context.Context, id uint64) (*jobs.Job, error)
}

// Firewall refreshes the firewall for the listeners (optional).
type Firewall interface {
	RefreshFirewall(ctx context.Context, actor audit.Actor) (bool, error)
}

// PairSync brings the standby node of an HA pair to the version the active
// node just deployed (internal/hasync). detail says what the standby
// serves; an error says why it does not (the pair is degraded): it never
// fails the deployment.
type PairSync interface {
	AfterDeploy(ctx context.Context, version uint64) (detail string, err error)
}

// Provisioner deploys the DNS plan.
type Provisioner struct {
	store    Store
	agent    Agent
	engine   Engine
	secrets  Secrets
	jobs     Jobs
	audit    *audit.Logger
	firewall Firewall
	cat      dnsplan.Catalog
	log      *slog.Logger
	now      func() time.Time
	// verifyWait is how long verification waits for named (seconds).
	verifyWait int
	// node is this node of an HA pair (nil: a standalone server); pair
	// brings the standby to each deployed version; roleFile is
	// bind-role.json ("": not kept).
	node     func(ctx context.Context) (dnsplan.Node, error)
	pair     PairSync
	roleFile string

	mu sync.Mutex
	// running is the deployment job in progress (0: none).
	running uint64
	// checks adds problems of its own (the telecom conflicts).
	checks func(ctx context.Context, pl dnsplan.Plan) []dnsplan.Problem
	// draftHook adjusts every draft saved (the telecom records).
	draftHook func(ctx context.Context, pl dnsplan.Plan) dnsplan.Plan
}

// SetDraftHook adjusts every draft before it is saved: the telecom sync
// puts the paired appliances' records in it (for the draft's own
// listeners), so generated sets stay what the appliances send.
func (p *Provisioner) SetDraftHook(f func(ctx context.Context, pl dnsplan.Plan) dnsplan.Plan) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.draftHook = f
}

// SetChecks adds problems to every validation: the telecom sync's
// conflicts (an error holds deployment) and read-only generated sets. A
// rollback is not checked by it.
func (p *Provisioner) SetChecks(f func(ctx context.Context, pl dnsplan.Plan) []dnsplan.Problem) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.checks = f
}

type noChecksKey struct{}

// withoutChecks marks a validation that skips the extra checks (rollbacks).
func withoutChecks(ctx context.Context) context.Context {
	return context.WithValue(ctx, noChecksKey{}, true)
}

// Options configure a Provisioner.
type Options struct {
	Store    Store
	Agent    Agent
	Engine   Engine
	Secrets  Secrets
	Jobs     Jobs
	Audit    *audit.Logger
	Firewall Firewall
	// Catalog types the plan's Extra options (nil: not checked).
	Catalog dnsplan.Catalog
	Log     *slog.Logger
	// Now is the clock (tests).
	Now func() time.Time
	// Node is this node of an HA pair as the API renders it (the active
	// node's view; nil or a zero node: a standalone server).
	Node func(ctx context.Context) (dnsplan.Node, error)
	// Pair brings the standby node to each version deployed here (nil:
	// none).
	Pair PairSync
	// RoleFile is where the view named serves is recorded on a node of a
	// pair (hapeer.RoleFile; "": not recorded).
	RoleFile string
}

// New returns a provisioner.
func New(o Options) *Provisioner {
	if o.Log == nil {
		o.Log = slog.Default()
	}
	if o.Now == nil {
		o.Now = time.Now
	}
	return &Provisioner{store: o.Store, agent: o.Agent, engine: o.Engine, secrets: o.Secrets, jobs: o.Jobs, audit: o.Audit,
		firewall: o.Firewall, cat: o.Catalog, log: o.Log, now: o.Now, verifyWait: 30, node: o.Node, pair: o.Pair, roleFile: o.RoleFile}
}

// Errors.
var (
	// ErrBusy means a DNS deployment is running.
	ErrBusy = errors.New("a DNS deployment is running; wait for it to finish")
	// ErrStale means the plan, the secrets or the live files changed since
	// the preview.
	ErrStale = errors.New("the DNS plan or the live configuration changed since the preview; preview again")
	// ErrVersionNotFound means no such version.
	ErrVersionNotFound = errors.New("no such DNS configuration version")
	// ErrNotDeployed means nothing was deployed yet.
	ErrNotDeployed = errors.New("no DNS plan was deployed yet")
)

// ProblemsError means the plan doesn't validate, or BIND refuses it.
type ProblemsError struct{ Problems []dnsplan.Problem }

func (e *ProblemsError) Error() string {
	var m []string
	for _, p := range e.Problems {
		if p.Severity == dnsplan.SeverityError {
			m = append(m, strings.TrimPrefix(p.Field+": "+p.Message, ": "))
		}
	}
	if len(m) > 5 {
		m = append(m[:5], fmt.Sprintf("and %d more", len(m)-5))
	}
	return "the DNS plan has errors: " + strings.Join(m, "; ")
}

// stored is the app_settings row.
type stored struct {
	// Plan is the draft (meaningful when Saved).
	Plan dnsplan.Plan `json:"plan"`
	// Applied is the plan in force.
	Applied    *dnsplan.Plan `json:"applied,omitempty"`
	Deployed   bool          `json:"deployed"`
	DeployedAt *time.Time    `json:"deployed_at,omitempty"`
	// Saved is false until a draft was saved (the plan in force, or the
	// defaults, are the draft then).
	Saved bool `json:"saved"`
}

// draft is the draft as the wizard sees it.
func (st stored) draft() dnsplan.Plan {
	switch {
	case st.Saved:
		return st.Plan
	case st.Applied != nil:
		return clonePlan(*st.Applied)
	}
	return dnsplan.Default()
}

// State is the DNS plan as the API shows it.
type State struct {
	// Plan is the draft: what the next deployment writes.
	Plan dnsplan.Plan `json:"plan"`
	// Applied is the plan in force (null before the first deployment).
	Applied    *dnsplan.Plan `json:"applied"`
	Deployed   bool          `json:"deployed"`
	DeployedAt *time.Time    `json:"deployed_at" nullable:"true"`
	// Saved: a draft was saved (else the plan in force, or the defaults,
	// are shown).
	Saved bool `json:"saved"`
	// Pending: the draft differs from the plan in force (or nothing is
	// deployed yet).
	Pending bool `json:"pending"`
	// Problems are the draft's validation findings.
	Problems []dnsplan.Problem `json:"problems"`
	// Defaults is a fresh standalone plan.
	Defaults dnsplan.Plan `json:"defaults"`
}

// Load returns the draft, the plan in force and the draft's problems.
func (p *Provisioner) Load(ctx context.Context) (*State, error) {
	st, _, err := p.store.LoadState(ctx)
	if err != nil {
		return nil, err
	}
	out := &State{Plan: normalize(st.draft()), Deployed: st.Deployed, DeployedAt: st.DeployedAt, Saved: st.Saved, Defaults: dnsplan.Default()}
	if st.Applied != nil {
		a := normalize(clonePlan(*st.Applied))
		out.Applied = &a
	}
	out.Pending = out.Applied == nil || !samePlan(out.Plan, *out.Applied)
	node, err := p.nodeOf(ctx)
	out.Problems = p.validate(ctx, out.Plan, node)
	if err != nil {
		out.Problems = append(out.Problems, nodeProblem(err))
	}
	return out, nil
}

// SaveDraft stores the draft (never applied) and returns the new state
// with its problems.
func (p *Provisioner) SaveDraft(ctx context.Context, pl dnsplan.Plan) (*State, error) {
	st, _, err := p.store.LoadState(ctx)
	if err != nil {
		return nil, err
	}
	p.mu.Lock()
	hook := p.draftHook
	p.mu.Unlock()
	if hook != nil {
		pl = hook(ctx, normalize(pl))
	}
	st.Plan, st.Saved = normalize(pl), true
	if err := p.store.SaveState(ctx, st); err != nil {
		return nil, err
	}
	return p.Load(ctx)
}

// Node is this node as the plan is rendered for it (zero: a standalone
// server, Paired false).
func (p *Provisioner) Node(ctx context.Context) (dnsplan.Node, error) { return p.nodeOf(ctx) }

// nodeOf is this node as the API renders it (zero: a standalone server).
func (p *Provisioner) nodeOf(ctx context.Context) (dnsplan.Node, error) {
	if p.node == nil {
		return dnsplan.Node{}, nil
	}
	return p.node(ctx)
}

// nodeProblem is a node identity that can't be read.
func nodeProblem(err error) dnsplan.Problem {
	return dnsplan.Problem{Field: "server", Severity: dnsplan.SeverityError,
		Message: "This node's high-availability identity can't be read (node.yaml), so the plan can't be rendered for it: " + err.Error()}
}

// validate is the pure validation for node n plus the secret store: every
// TSIG key's secret must exist (and on a node of a pair, the pair's
// internal key's).
func (p *Provisioner) validate(ctx context.Context, pl dnsplan.Plan, n dnsplan.Node) []dnsplan.Problem {
	ps := dnsplan.ValidateNode(pl, p.cat, n)
	if n.Paired() && p.secrets != nil {
		ref := haKey(n).SecretRef
		if _, err := p.secrets.Get(ctx, ref); err != nil {
			ps = append(ps, dnsplan.Problem{Field: "server", Severity: dnsplan.SeverityError,
				Message: fmt.Sprintf("The HA pair's internal TSIG key (secret %s) can't be read: the active node creates it when its API starts.", ref)})
		}
	}
	for i, k := range pl.Server.Keys {
		if k.SecretRef == "" || p.secrets == nil {
			continue
		}
		if !strings.HasPrefix(k.SecretRef, TSIGSecretPrefix) {
			ps = append(ps, dnsplan.Problem{Field: fmt.Sprintf("server.keys[%d].secret_ref", i), Severity: dnsplan.SeverityError,
				Message: fmt.Sprintf("TSIG secrets live under %s<key> in the secret store: create or import the key with POST /dns/tsig-keys.", TSIGSecretPrefix)})
			continue
		}
		if _, err := p.secrets.Get(ctx, k.SecretRef); err != nil {
			msg := fmt.Sprintf("The secret %s of TSIG key %s does not exist: create or import it (POST /dns/tsig-keys).", k.SecretRef, k.Name)
			if !errors.Is(err, secretstore.ErrNotFound) {
				msg = fmt.Sprintf("The secret %s of TSIG key %s can't be read.", k.SecretRef, k.Name)
			}
			ps = append(ps, dnsplan.Problem{Field: fmt.Sprintf("server.keys[%d].secret_ref", i), Message: msg, Severity: dnsplan.SeverityError})
		}
	}
	p.mu.Lock()
	checks := p.checks
	p.mu.Unlock()
	if skip, _ := ctx.Value(noChecksKey{}).(bool); checks != nil && !skip {
		ps = append(ps, checks(ctx, pl)...)
	}
	if ps == nil {
		ps = []dnsplan.Problem{}
	}
	return ps
}

// Running is the deployment job in progress (0: none).
func (p *Provisioner) Running() uint64 {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.running == ^uint64(0) {
		return 0
	}
	return p.running
}

// Busy refuses a change while a DNS deployment runs, except from the
// deployment's own job.
func (p *Provisioner) Busy(ctx context.Context) error {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.running == 0 || jobs.JobID(ctx) == p.running {
		return nil
	}
	return fmt.Errorf("%w (job %d)", ErrBusy, p.running)
}

// Applied returns the plan in force (nil, false before the first
// deployment).
func (p *Provisioner) Applied(ctx context.Context) (*dnsplan.Plan, bool) {
	st, _, err := p.store.LoadState(ctx)
	if err != nil || st.Applied == nil || !st.Deployed {
		return nil, false
	}
	a := clonePlan(*st.Applied)
	return &a, true
}

// normalize fills what a client may leave out: the schema version and
// empty lists.
func normalize(pl dnsplan.Plan) dnsplan.Plan {
	if pl.Schema == 0 {
		pl.Schema = dnsplan.SchemaVersion
	}
	if pl.Zones == nil {
		pl.Zones = []dnsplan.Zone{}
	}
	if pl.Server.Listeners == nil {
		pl.Server.Listeners = []dnsplan.Listener{}
	}
	return pl
}
