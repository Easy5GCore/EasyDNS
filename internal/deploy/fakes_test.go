package deploy

import (
	"context"
	"errors"
	"fmt"
	"regexp"
	"sort"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/Easy5GCore/EasyDNS/internal/agentapi"
	"github.com/Easy5GCore/EasyDNS/internal/dnsplan"
	"github.com/Easy5GCore/EasyDNS/internal/jobs"
	"github.com/Easy5GCore/EasyDNS/internal/secretstore"
)

// memStore is the Store in memory.
type memStore struct {
	mu       sync.Mutex
	st       stored
	has      bool
	versions []struct {
		meta VersionMeta
		plan dnsplan.Plan
	}
	deploys []DeployRecord
}

func (m *memStore) LoadState(context.Context) (stored, bool, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	return clonedState(m.st), m.has, nil
}

func clonedState(st stored) stored {
	st.Plan = clonePlan(st.Plan)
	if st.Applied != nil {
		a := clonePlan(*st.Applied)
		st.Applied = &a
	}
	return st
}

func (m *memStore) SaveState(_ context.Context, st stored) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.st, m.has = clonedState(st), true
	return nil
}

func (m *memStore) AddVersion(_ context.Context, v VersionRecord) (uint64, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	id := uint64(len(m.versions) + 1)
	m.versions = append(m.versions, struct {
		meta VersionMeta
		plan dnsplan.Plan
	}{VersionMeta{ID: id, Created: time.Now(), Source: v.Source, JobID: v.JobID, ActorName: v.ActorName, Summary: v.Summary}, clonePlan(v.Plan)})
	return id, nil
}

func (m *memStore) Versions(context.Context, int) ([]VersionMeta, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	out := []VersionMeta{}
	for i := len(m.versions) - 1; i >= 0; i-- {
		out = append(out, m.versions[i].meta)
	}
	return out, nil
}

func (m *memStore) Version(_ context.Context, id uint64) (*VersionMeta, *dnsplan.Plan, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if id == 0 || int(id) > len(m.versions) {
		return nil, nil, ErrVersionNotFound
	}
	v := m.versions[id-1]
	pl := clonePlan(v.plan)
	return &v.meta, &pl, nil
}

func (m *memStore) StartDeploy(_ context.Context, d DeployRecord) (uint64, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	d.ID = uint64(len(m.deploys) + 1)
	d.Status, d.StartedAt = DeployRunning, time.Now()
	m.deploys = append(m.deploys, d)
	return d.ID, nil
}

func (m *memStore) FinishDeploy(_ context.Context, id uint64, status, errText string, versionID uint64) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	d := &m.deploys[id-1]
	d.Status, d.Error = status, errText
	if versionID != 0 {
		d.VersionID = versionID
	}
	now := time.Now()
	d.FinishedAt = &now
	return nil
}

func (m *memStore) Deploys(_ context.Context, limit int) ([]DeployRecord, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	out := []DeployRecord{}
	for i := len(m.deploys) - 1; i >= 0 && len(out) < limit; i-- {
		out = append(out, m.deploys[i])
	}
	return out, nil
}

func (m *memStore) LastVerified(context.Context) (*DeployRecord, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	for i := len(m.deploys) - 1; i >= 0; i-- {
		if m.deploys[i].Status == DeployVerified {
			d := m.deploys[i]
			return &d, nil
		}
	}
	return nil, nil
}

func (m *memStore) Floors(ctx context.Context) (map[string]uint32, error) {
	ds, _ := m.Deploys(ctx, 1000)
	return floorsOf(ds), nil
}

// fakeSecrets is the secret store in memory.
type fakeSecrets struct {
	m map[string]string
	t map[string]time.Time
}

func newFakeSecrets() *fakeSecrets {
	return &fakeSecrets{m: map[string]string{}, t: map[string]time.Time{}}
}

func (f *fakeSecrets) Get(_ context.Context, name string) (string, error) {
	v, ok := f.m[name]
	if !ok {
		return "", secretstore.ErrNotFound
	}
	return v, nil
}

func (f *fakeSecrets) Put(_ context.Context, name, value, _ string) (bool, error) {
	changed := f.m[name] != value
	f.m[name], f.t[name] = value, time.Now()
	return changed, nil
}

func (f *fakeSecrets) Delete(_ context.Context, name string) error {
	delete(f.m, name)
	return nil
}

func (f *fakeSecrets) List(context.Context) ([]secretstore.Meta, error) {
	var out []secretstore.Meta
	for n := range f.m {
		out = append(out, secretstore.Meta{Name: n, UpdatedAt: f.t[n]})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Name < out[j].Name })
	return out, nil
}

// fakeAgent is the host: live files, named, and the BIND operations as
// the real agent does them (stage, validate, apply with the previous set,
// verify, restore), recording every call.
type fakeAgent struct {
	mu     sync.Mutex
	files  map[string]string
	active bool
	calls  []string
	stages map[string]agentapi.BindStageRequest
	prev   map[string]map[string]*string // stage -> path -> content (nil: absent)
	n      int
	// refuse makes BIND refuse a stage whose file contains the string.
	refuse string
	// failVerify makes the next verification fail.
	failVerify bool
	// staged keeps every stage request (to look for secrets).
	staged []agentapi.BindStageRequest
	// copies are the standby copies of zones (by zone name) a node of a
	// pair holds as secondaries.
	copies map[string]agentapi.BindZoneCopy
	// served are the serials named serves (by zone name) when they differ
	// from the files' (a dynamic zone's journal).
	served map[string]uint32
}

func newFakeAgent() *fakeAgent {
	return &fakeAgent{files: map[string]string{
		dnsplan.OptionsPath:   "options {\n\tdirectory \"/var/cache/bind\";\n};\n",
		dnsplan.LocalPath:     "// stock\n",
		dnsplan.RootHintsPath: "// stock hints\n",
	}, stages: map[string]agentapi.BindStageRequest{}, prev: map[string]map[string]*string{}}
}

func (a *fakeAgent) call(s string) {
	a.calls = append(a.calls, s)
}

func (a *fakeAgent) ReadFile(_ context.Context, path string) (*agentapi.FileInfo, error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	if dnsplan.IsSecretFile(path) {
		return nil, errors.New("holds secret material: its content is never returned")
	}
	c, ok := a.files[path]
	if !ok {
		return &agentapi.FileInfo{Path: path}, nil
	}
	return &agentapi.FileInfo{Path: path, Exists: true, Content: c, SHA256: sha(c)}, nil
}

func (a *fakeAgent) StatFiles(_ context.Context, paths []string) ([]agentapi.FileInfo, error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	var out []agentapi.FileInfo
	for _, p := range paths {
		c, ok := a.files[p]
		fi := agentapi.FileInfo{Path: p, Exists: ok}
		if ok {
			fi.SHA256 = sha(c)
		}
		out = append(out, fi)
	}
	return out, nil
}

func (a *fakeAgent) Units(context.Context, []string) ([]agentapi.UnitStatus, error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	st := "inactive"
	if a.active {
		st = "active"
	}
	return []agentapi.UnitStatus{{Name: NamedUnit, ActiveState: st}}, nil
}

var rePlaceholder = regexp.MustCompile(`«secret:([A-Za-z0-9_.\-]+)»`)

func (a *fakeAgent) BindStage(_ context.Context, req agentapi.BindStageRequest) (*agentapi.BindStage, error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.n++
	id := fmt.Sprintf("%016x", a.n)
	a.call("stage " + id)
	a.stages[id] = req
	a.staged = append(a.staged, req)
	return &agentapi.BindStage{ID: id}, nil
}

func (a *fakeAgent) BindValidate(_ context.Context, id string) (*agentapi.BindValidation, error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.call("validate " + id)
	v := &agentapi.BindValidation{OK: true, Checks: []agentapi.BindCheck{{Command: "named-checkconf -z /etc/bind/named.conf", OK: true, DurationMS: int64(a.n)}}, Problems: []agentapi.BindProblem{}}
	if a.refuse != "" {
		for _, f := range a.stages[id].Files {
			if strings.Contains(f.Content, a.refuse) {
				v.OK = false
				v.Problems = append(v.Problems, agentapi.BindProblem{Tool: "named-checkconf", File: f.Path, Line: 3, Message: "unknown option '" + a.refuse + "'", Severity: "error"})
			}
		}
	}
	return v, nil
}

func (a *fakeAgent) BindApply(_ context.Context, id string) (*agentapi.BindApplyResult, error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.call("apply " + id)
	req := a.stages[id]
	prev := map[string]*string{}
	res := &agentapi.BindApplyResult{Written: []string{}, Removed: []string{}, Actions: []string{}}
	for _, f := range req.Files {
		content := rePlaceholder.ReplaceAllStringFunc(f.Content, func(m string) string {
			return req.Secrets[rePlaceholder.FindStringSubmatch(m)[1]]
		})
		if cur, ok := a.files[f.Path]; ok && cur == content {
			res.Unchanged++
			continue
		}
		if cur, ok := a.files[f.Path]; ok {
			prev[f.Path] = &cur
		} else {
			prev[f.Path] = nil
		}
		a.files[f.Path] = content
		res.Written = append(res.Written, f.Path)
	}
	for _, p := range req.Remove {
		if cur, ok := a.files[p]; ok {
			prev[p] = &cur
			delete(a.files, p)
			res.Removed = append(res.Removed, p)
		}
	}
	a.prev[id] = prev
	if !a.active {
		a.active, res.Reload, res.Started = true, ReloadStart, true
	} else if len(res.Written)+len(res.Removed) > 0 {
		res.Reload = ReloadZones
	} else {
		res.Reload = ReloadNone
	}
	return res, nil
}

func (a *fakeAgent) BindVerify(_ context.Context, req agentapi.BindVerifyRequest) (*agentapi.BindVerification, error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	var zs []string
	for _, z := range req.Zones {
		zs = append(zs, fmt.Sprintf("%s@%d", z.Zone, z.Serial))
	}
	a.call("verify " + strings.Join(zs, ","))
	if a.failVerify {
		a.failVerify = false
		return &agentapi.BindVerification{NamedActive: true, Problems: []string{"example.net via 192.0.2.53#53: serial 1, expected 2"}}, nil
	}
	return &agentapi.BindVerification{OK: a.active, NamedActive: a.active}, nil
}

func (a *fakeAgent) BindRestore(_ context.Context, id string) (*agentapi.BindRestoreResult, error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.call("restore " + id)
	res := &agentapi.BindRestoreResult{}
	for p, c := range a.prev[id] {
		if c == nil {
			delete(a.files, p)
			res.Removed = append(res.Removed, p)
		} else {
			a.files[p] = *c
			res.Restored = append(res.Restored, p)
		}
	}
	return res, nil
}

func (a *fakeAgent) BindDiscard(_ context.Context, id string) error {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.call("discard " + id)
	return nil
}

func (a *fakeAgent) BindZoneStatus(_ context.Context, req agentapi.BindZoneStatusRequest) (*agentapi.BindZoneStatusResponse, error) {
	out := &agentapi.BindZoneStatusResponse{NamedActive: a.active}
	for _, z := range req.Zones {
		serial := z.Serial
		if v, ok := a.served[z.Zone]; ok {
			serial = v
		}
		out.Zones = append(out.Zones, agentapi.BindZoneStatus{Zone: z.Zone, View: z.View, Serial: serial, Loaded: true})
	}
	return out, nil
}

func (a *fakeAgent) BindZoneCopy(_ context.Context, z agentapi.BindZoneRef) (*agentapi.BindZoneCopy, error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.call("zonecopy " + z.Zone)
	c, ok := a.copies[z.Zone]
	if !ok {
		return &agentapi.BindZoneCopy{Zone: z.Zone, View: z.View}, nil
	}
	c.Zone, c.View, c.Exists = z.Zone, z.View, true
	return &c, nil
}

func (a *fakeAgent) BindRetransfer(_ context.Context, req agentapi.BindRetransferRequest) (*agentapi.BindRetransferResponse, error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	out := &agentapi.BindRetransferResponse{Zones: []agentapi.BindRetransferResult{}}
	for _, z := range req.Zones {
		a.call("retransfer " + z.Zone)
		out.Zones = append(out.Zones, agentapi.BindRetransferResult{Zone: z.Zone, View: z.View, OK: true})
	}
	return out, nil
}

// writes are the agent calls that change the host.
func (a *fakeAgent) writes() []string {
	a.mu.Lock()
	defer a.mu.Unlock()
	var out []string
	for _, c := range a.calls {
		if strings.HasPrefix(c, "apply ") || strings.HasPrefix(c, "restore ") {
			out = append(out, c)
		}
	}
	return out
}

// fakeJobs runs a job's steps at once, with the runner's compensation.
type fakeJobs struct {
	mu   sync.Mutex
	jobs map[uint64]*jobs.Job
	// details are the steps' details, in order.
	details []string
}

func (f *fakeJobs) Start(ctx context.Context, spec jobs.Spec) (uint64, error) {
	f.mu.Lock()
	if f.jobs == nil {
		f.jobs = map[uint64]*jobs.Job{}
	}
	id := uint64(len(f.jobs) + 1)
	f.jobs[id] = &jobs.Job{ID: id, Kind: spec.Kind, Title: spec.Title, Status: jobs.StatusRunning}
	f.mu.Unlock()
	sc := &jobs.StepContext{Context: ctx, JobID: id, Values: map[string]any{}, Detail: func(d string) {
		f.mu.Lock()
		defer f.mu.Unlock()
		f.details = append(f.details, d)
	}}
	var done []int
	var failErr error
	for i, s := range spec.Steps {
		if err := s.Do(sc); err != nil {
			failErr = err
			break
		}
		done = append(done, i)
	}
	status := jobs.StatusSucceeded
	if failErr != nil {
		status = jobs.StatusRolledBack
		for k := len(done) - 1; k >= 0; k-- {
			if u := spec.Steps[done[k]].Undo; u != nil {
				if err := u(sc); err != nil {
					status = jobs.StatusPartial
				}
			}
		}
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	j := f.jobs[id]
	now := time.Now()
	j.Status, j.FinishedAt = status, &now
	if failErr != nil {
		j.Error = failErr.Error()
	}
	return id, nil
}

func (f *fakeJobs) Get(_ context.Context, id uint64) (*jobs.Job, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	j, ok := f.jobs[id]
	if !ok {
		return nil, errors.New("no such job")
	}
	c := *j
	return &c, nil
}

// fakeEngine is the dns component's history.
type fakeEngine struct {
	mu   sync.Mutex
	base map[string]string
	recs []string
}

func (e *fakeEngine) Reserve(...string) (func(), error) { return func() {}, nil }

func (e *fakeEngine) LastBase(_ context.Context, _, path string) (string, bool, error) {
	e.mu.Lock()
	defer e.mu.Unlock()
	b, ok := e.base[path]
	return b, ok, nil
}

func (e *fakeEngine) RecordWrite(_ context.Context, _, path, content, _, source, _ string, _ uint64, _ string) error {
	e.mu.Lock()
	defer e.mu.Unlock()
	if e.base == nil {
		e.base = map[string]string{}
	}
	if source == "base" {
		e.base[path] = content
	}
	e.recs = append(e.recs, source+" "+path)
	return nil
}

// env is a provisioner on fakes.
type env struct {
	p       *Provisioner
	store   *memStore
	agent   *fakeAgent
	secrets *fakeSecrets
	jobs    *fakeJobs
	engine  *fakeEngine
	now     time.Time
}

func newEnv(t *testing.T) *env {
	t.Helper()
	e := &env{store: &memStore{}, agent: newFakeAgent(), secrets: newFakeSecrets(), jobs: &fakeJobs{}, engine: &fakeEngine{},
		now: time.Date(2026, 12, 21, 12, 0, 0, 0, time.UTC)}
	e.p = New(Options{Store: e.store, Agent: e.agent, Secrets: e.secrets, Jobs: e.jobs, Engine: e.engine, Now: func() time.Time { return e.now }})
	e.p.verifyWait = 1
	return e
}

// deploy previews the draft and deploys it with the preview's expect,
// waiting for the job.
func (e *env) deploy(t *testing.T) (*Preview, *jobs.Job) {
	t.Helper()
	ctx := context.Background()
	pv, err := e.p.Preview(ctx)
	if err != nil {
		t.Fatal(err)
	}
	id, err := e.p.Deploy(ctx, DeployRequest{Expect: pv.Expect})
	if err != nil {
		t.Fatalf("deploy: %v", err)
	}
	return pv, e.wait(t, id)
}

func (e *env) wait(t *testing.T, id uint64) *jobs.Job {
	t.Helper()
	for i := 0; i < 200 && e.p.Running() != 0; i++ {
		time.Sleep(10 * time.Millisecond)
	}
	j, err := e.jobs.Get(context.Background(), id)
	if err != nil {
		t.Fatal(err)
	}
	return j
}

func soa() *dnsplan.SOA {
	return &dnsplan.SOA{MName: "ns1.example.net.", RName: "hostmaster.example.net.", Refresh: 3600, Retry: 900, Expire: 1209600, Minimum: 300}
}

// testPlan is a standalone plan: example.net and its reverse zone on
// 192.0.2.53, with generated and admin records.
func testPlan() dnsplan.Plan {
	p := dnsplan.Default()
	p.Server.Listeners = append(p.Server.Listeners, dnsplan.Listener{Address: "192.0.2.53", Port: 53, Role: dnsplan.RoleAuth})
	p.Zones = []dnsplan.Zone{
		{Name: "example.net", Type: dnsplan.ZonePrimary, SOA: soa(), Records: []dnsplan.RRSet{
			{Owner: "@", Type: "NS", Data: []string{"ns1.example.net."}},
			{Owner: "ns1", Type: "A", Data: []string{"192.0.2.53"}},
			{Owner: "www", Type: "A", Data: []string{"192.0.2.80"}, Origin: dnsplan.Origin{Kind: dnsplan.OriginAdmin, Reason: "the web site"}},
			{Owner: "smf", Type: "A", Data: []string{"192.0.2.81"}, Origin: dnsplan.Origin{Kind: dnsplan.OriginGenerated, Source: "core-1", Rule: "nf-a", Reason: "the SMF's N4 address"}},
		}},
		{Name: "2.0.192.in-addr.arpa", Type: dnsplan.ZonePrimary, SOA: soa(), Records: []dnsplan.RRSet{
			{Owner: "@", Type: "NS", Data: []string{"ns1.example.net."}},
			{Owner: "80", Type: "PTR", Data: []string{"www.example.net."}},
		}},
	}
	return p
}
