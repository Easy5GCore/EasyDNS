package agent

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"net"
	"net/http"
	"os"
	"os/exec"
	"os/user"
	"path/filepath"
	"regexp"
	"slices"
	"sort"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/Easy5GCore/EasyDNS/internal/agentapi"
	"github.com/Easy5GCore/EasyDNS/internal/dnsplan"
)

// BIND deployment of the DNS plan (agentapi/bind.go): stage, validate,
// apply, verify, restore. A staged set lives in /run/easydns/stage/dns-<id>
// (root 0700): set/ holds the files as they will be installed (secrets
// filled in), root/ the check tree (a copy of /etc/bind with the set laid
// over it and every path under /etc/bind, /var/lib/bind and /var/cache/bind
// pointed into the stage). Apply keeps the files it replaces in
// /var/lib/easydns-agent/bind-previous/<id> for Restore. Nothing here
// returns the content of keys.conf or of the DNSSEC key directory, and
// BIND's messages have the staged secrets and secret-looking values
// redacted.

const (
	bindPrevBase  = "/var/lib/easydns-agent/bind-previous"
	bindStagePref = "dns-"
	namedUnit     = "named.service"
	// keepPrevious is how many previous sets are kept.
	keepPrevious = 3
)

// bindRoots are the directories whose paths a stage rewrites.
var bindRoots = []string{"/etc/bind", "/var/lib/bind", "/var/cache/bind"}

// confPaths are the server-wide files: a change of any of them reloads
// named fully. LocalPath (zone statements) reconfigures.
var confPaths = []string{dnsplan.OptionsPath, dnsplan.KeysPath, dnsplan.PoliciesPath, dnsplan.RootHintsPath}

var (
	reBindID   = regexp.MustCompile(`^[0-9a-f]{16}$`)
	reBindZone = regexp.MustCompile(`^(\.|[A-Za-z0-9_][A-Za-z0-9._-]{0,252})$`)
	reBindView = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9_-]{0,62}$`)
)

// bindOps does the BIND work; its hooks are replaced in tests.
type bindOps struct {
	// root prefixes every host path ("" in production).
	root      string
	stageBase string
	prevBase  string
	// run runs a command; out is stdout and stderr; err is set when it
	// could not run or exited non-zero.
	run func(ctx context.Context, argv ...string) (out string, err error)
	// named controls and reads named.service.
	named      func(ctx context.Context, action string) error
	namedState func(ctx context.Context) (active, enabled bool, state string, err error)
	// ids resolves an owner; chown changes one (no-ops in tests).
	ids   func(userName, group string) (uid, gid int, err error)
	chown func(path string, uid, gid int) error
	// wait is the pause between verification attempts.
	wait time.Duration

	mu sync.Mutex
}

func newBindOps(s *Server) *bindOps {
	return &bindOps{
		stageBase: stageBase,
		prevBase:  bindPrevBase,
		run:       runCommand,
		named: func(ctx context.Context, action string) error {
			res, err := s.runUnitAction(ctx, namedUnit, action)
			if err != nil {
				return err
			}
			if res != "done" {
				return fmt.Errorf("systemctl %s named: %s", action, res)
			}
			return nil
		},
		namedState: func(ctx context.Context) (bool, bool, string, error) {
			st, err := s.units.status(ctx, namedUnit)
			if err != nil {
				return false, false, "", err
			}
			return st.ActiveState == "active", st.UnitFileState == "enabled", st.ActiveState + "/" + st.SubState, nil
		},
		ids:   lookupIDs,
		chown: os.Chown,
		wait:  time.Second,
	}
}

func runCommand(ctx context.Context, argv ...string) (string, error) {
	cctx, cancel := context.WithTimeout(ctx, 60*time.Second)
	defer cancel()
	cmd := exec.CommandContext(cctx, argv[0], argv[1:]...)
	var buf bytes.Buffer
	cmd.Stdout = &buf
	cmd.Stderr = &buf
	err := cmd.Run()
	out := buf.String()
	if len(out) > 64*1024 {
		out = out[:64*1024] + "\n… (truncated)"
	}
	return out, err
}

func lookupIDs(userName, group string) (int, int, error) {
	u, err := user.Lookup(userName)
	if err != nil {
		return 0, 0, err
	}
	g, err := user.LookupGroup(group)
	if err != nil {
		return 0, 0, err
	}
	uid, _ := strconv.Atoi(u.Uid)
	gid, _ := strconv.Atoi(g.Gid)
	return uid, gid, nil
}

// host is a host path under the ops' root.
func (b *bindOps) host(p string) string { return b.root + p }

func (b *bindOps) stageDir(id string) string {
	return filepath.Join(b.host(b.stageBase), bindStagePref+id)
}
func (b *bindOps) prevDir(id string) string { return filepath.Join(b.host(b.prevBase), id) }

// bindManifest is a staged set's description (stage/manifest.json).
type bindManifest struct {
	Files     []bindEntry         `json:"files"`
	Remove    []string            `json:"remove"`
	Fresh     []string            `json:"fresh,omitempty"`
	Seed      []agentapi.BindSeed `json:"seed,omitempty"`
	Zones     []agentapi.BindZone `json:"zones"`
	Changed   []string            `json:"changed"`
	Removed   []string            `json:"removed"`
	Validated bool                `json:"validated"`
	Applied   bool                `json:"applied"`
}

type bindEntry struct {
	Path string `json:"path"`
	Mode uint32 `json:"mode"`
}

// prevManifest is a kept previous set (prev/manifest.json).
type prevManifest struct {
	Entries []prevEntry `json:"entries"`
	// NamedActive and NamedEnabled are named's state before the apply.
	NamedActive  bool `json:"named_active"`
	NamedEnabled bool `json:"named_enabled"`
}

type prevEntry struct {
	Path    string `json:"path"`
	Existed bool   `json:"existed"`
	Mode    uint32 `json:"mode,omitempty"`
	UID     int    `json:"uid,omitempty"`
	GID     int    `json:"gid,omitempty"`
}

// setPathAllowed reports whether p may be part of a rendered set: a file
// under /etc/bind or the zone directory, never the key directory.
func setPathAllowed(p string) bool {
	if p == "" || !filepath.IsAbs(p) || filepath.Clean(p) != p {
		return false
	}
	if strings.HasPrefix(p+"/", dnsplan.KeyDir+"/") {
		return false
	}
	return strings.HasPrefix(p, "/etc/bind/") || strings.HasPrefix(p, dnsplan.ZoneDir+"/")
}

// isZonePath reports whether p is in the zone directory (removable).
func isZonePath(p string) bool {
	return filepath.Clean(p) == p && strings.HasPrefix(p, dnsplan.ZoneDir+"/") && !strings.Contains(strings.TrimPrefix(p, dnsplan.ZoneDir+"/"), "/")
}

// rewriteBindPaths points quoted absolute paths under the BIND roots into
// the check tree.
func rewriteBindPaths(s, tree string) string {
	for _, r := range bindRoots {
		s = strings.ReplaceAll(s, `"`+r+`/`, `"`+tree+r+`/`)
		s = strings.ReplaceAll(s, `"`+r+`"`, `"`+tree+r+`"`)
	}
	return s
}

func newBindID() (string, error) {
	b := make([]byte, 8)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	return hex.EncodeToString(b), nil
}

func checkZones(zs []agentapi.BindZone) error {
	for _, z := range zs {
		if !reBindZone.MatchString(z.Zone) {
			return fmt.Errorf("zone %q: bad name: %w", z.Zone, errInvalid)
		}
		if z.View != "" && !reBindView.MatchString(z.View) {
			return fmt.Errorf("view %q: bad name: %w", z.View, errInvalid)
		}
		if z.Path != "" && !isZonePath(z.Path) {
			return fmt.Errorf("zone %s: %s is not in %s: %w", z.Zone, z.Path, dnsplan.ZoneDir, errInvalid)
		}
	}
	return nil
}

// Stage writes a rendered set into a new stage and reports which files
// differ from the live ones.
func (b *bindOps) Stage(req agentapi.BindStageRequest) (*agentapi.BindStage, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	seen := map[string]bool{}
	for _, f := range req.Files {
		if !setPathAllowed(f.Path) {
			return nil, fmt.Errorf("%s: not a BIND file EasyDNS renders: %w", f.Path, errForbidden)
		}
		if seen[f.Path] {
			return nil, fmt.Errorf("%s: listed twice: %w", f.Path, errInvalid)
		}
		seen[f.Path] = true
	}
	for _, p := range req.Remove {
		if !isZonePath(p) || seen[p] {
			return nil, fmt.Errorf("%s: only zone files of removed zones can be removed: %w", p, errForbidden)
		}
	}
	for _, p := range req.Fresh {
		if !isZonePath(p) || !seen[p] {
			return nil, fmt.Errorf("%s: only zone files of the set can be fresh: %w", p, errInvalid)
		}
	}
	for _, sd := range req.Seed {
		if err := checkZoneRef(agentapi.BindZoneRef{Zone: sd.Zone, View: sd.View}); err != nil {
			return nil, err
		}
		if !isZonePath(sd.From) {
			return nil, fmt.Errorf("%s: a standby copy is seeded from a zone file: %w", sd.From, errInvalid)
		}
	}
	if err := checkZones(req.Zones); err != nil {
		return nil, err
	}
	for _, z := range req.Zones {
		if !seen[z.Path] {
			return nil, fmt.Errorf("zone %s: %s is not in the set: %w", z.Zone, z.Path, errInvalid)
		}
	}
	id, err := newBindID()
	if err != nil {
		return nil, err
	}
	dir := b.stageDir(id)
	if err := os.MkdirAll(filepath.Dir(dir), 0o700); err != nil {
		return nil, err
	}
	if err := os.Mkdir(dir, 0o700); err != nil {
		return nil, err
	}
	ok := false
	defer func() {
		if !ok {
			_ = os.RemoveAll(dir)
		}
	}()
	tree := filepath.Join(dir, "root")
	// The check tree: the live /etc/bind, the directories the set needs and
	// BIND's working directory.
	if live := b.host("/etc/bind"); dirExists(live) {
		if err := copyTree(live, tree+"/etc/bind"); err != nil {
			return nil, fmt.Errorf("stage copy: %w", err)
		}
	}
	for _, d := range append([]string{dnsplan.WorkDir, "/var/lib/bind"}, dirPaths()...) {
		if err := os.MkdirAll(tree+d, 0o700); err != nil {
			return nil, err
		}
	}
	m := bindManifest{Remove: slices.Clone(req.Remove), Fresh: slices.Clone(req.Fresh), Seed: slices.Clone(req.Seed), Zones: req.Zones, Changed: []string{}, Removed: []string{}}
	for _, f := range req.Files {
		content, err := substituteSecrets(f.Content, req.Secrets)
		if err != nil {
			return nil, err
		}
		mode := f.Mode
		if mode == 0 {
			mode = 0o644
		}
		if f.Path == dnsplan.KeysPath {
			mode = 0o640
		}
		m.Files = append(m.Files, bindEntry{Path: f.Path, Mode: mode})
		if err := writeNew(filepath.Join(dir, "set")+f.Path, []byte(content)); err != nil {
			return nil, err
		}
		if err := writeNew(tree+f.Path, []byte(rewriteBindPaths(content, tree))); err != nil {
			return nil, err
		}
		live, err := os.ReadFile(b.host(f.Path))
		if err != nil || !bytes.Equal(live, []byte(content)) {
			m.Changed = append(m.Changed, f.Path)
		}
	}
	// The live tree's own references (named.conf's includes, files the
	// set doesn't render) point into the stage too.
	if err := filepath.WalkDir(tree+"/etc/bind", func(p string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() || seen[strings.TrimPrefix(p, tree)] {
			return err
		}
		c, err := os.ReadFile(p)
		if err != nil {
			return err
		}
		return os.WriteFile(p, []byte(rewriteBindPaths(string(c), tree)), 0o600)
	}); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return nil, err
	}
	for _, p := range req.Remove {
		if _, err := os.Stat(b.host(p)); err == nil {
			m.Removed = append(m.Removed, p)
		}
	}
	sort.Strings(m.Changed)
	if err := writeJSONFile(filepath.Join(dir, "manifest.json"), m); err != nil {
		return nil, err
	}
	// The secrets, to redact BIND's messages later (the set holds them
	// anyway, in the same root-only directory).
	if err := writeJSONFile(filepath.Join(dir, "secrets.json"), req.Secrets); err != nil {
		return nil, err
	}
	ok = true
	return &agentapi.BindStage{ID: id, Changed: m.Changed, Removed: m.Removed}, nil
}

func dirPaths() []string {
	out := make([]string, len(dnsplan.Directories))
	for i, d := range dnsplan.Directories {
		out[i] = d.Path
	}
	return out
}

func dirExists(p string) bool {
	st, err := os.Stat(p)
	return err == nil && st.IsDir()
}

func writeNew(p string, b []byte) error {
	if err := os.MkdirAll(filepath.Dir(p), 0o700); err != nil {
		return err
	}
	return os.WriteFile(p, b, 0o600)
}

func writeJSONFile(p string, v any) error {
	b, err := json.Marshal(v)
	if err != nil {
		return err
	}
	return os.WriteFile(p, b, 0o600)
}

func readJSONFile(p string, v any) error {
	b, err := os.ReadFile(p)
	if err != nil {
		return err
	}
	return json.Unmarshal(b, v)
}

func (b *bindOps) load(id string) (string, *bindManifest, map[string]string, error) {
	if !reBindID.MatchString(id) {
		return "", nil, nil, fmt.Errorf("bad stage id: %w", errInvalid)
	}
	dir := b.stageDir(id)
	var m bindManifest
	if err := readJSONFile(filepath.Join(dir, "manifest.json"), &m); err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			return "", nil, nil, fmt.Errorf("no staged set %s: %w", id, os.ErrNotExist)
		}
		return "", nil, nil, err
	}
	var sec map[string]string
	_ = readJSONFile(filepath.Join(dir, "secrets.json"), &sec)
	return dir, &m, sec, nil
}

// redactor scrubs a BIND message: the stage becomes the live paths, the
// set's secrets their placeholders, then the generic secret redaction.
func redactor(dir string, secrets map[string]string) func(string) string {
	tree := filepath.Join(dir, "root")
	set := filepath.Join(dir, "set")
	names := make([]string, 0, len(secrets))
	for name := range secrets {
		names = append(names, name)
	}
	sort.Strings(names)
	return func(s string) string {
		s = strings.ReplaceAll(s, tree, "")
		s = strings.ReplaceAll(s, set, "")
		// Secrets become neutral tokens first, so the generic redaction
		// (which blanks what follows "secret") leaves the placeholders.
		for i, name := range names {
			if v := secrets[name]; len(v) >= 4 {
				s = strings.ReplaceAll(s, v, "\x00"+strconv.Itoa(i)+"\x00")
			}
		}
		s = RedactLogLine(s)
		for i, name := range names {
			s = strings.ReplaceAll(s, "\x00"+strconv.Itoa(i)+"\x00", "«secret:"+name+"»")
		}
		return s
	}
}

// Validate runs named-checkconf -z on the staged tree and named-checkzone
// on every changed zone.
func (b *bindOps) Validate(ctx context.Context, id string) (*agentapi.BindValidation, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	dir, m, sec, err := b.load(id)
	if err != nil {
		return nil, err
	}
	red := redactor(dir, sec)
	tree := filepath.Join(dir, "root")
	out := &agentapi.BindValidation{Checks: []agentapi.BindCheck{}, Problems: []agentapi.BindProblem{}}
	check := func(tool string, z *agentapi.BindZone, argv ...string) {
		start := time.Now()
		o, err := b.run(ctx, argv...)
		c := agentapi.BindCheck{Command: red(strings.Join(argv, " ")), OK: err == nil, DurationMS: time.Since(start).Milliseconds()}
		out.Checks = append(out.Checks, c)
		ps := parseBindOutput(tool, red(o), err != nil)
		for i := range ps {
			if z != nil && ps[i].Zone == "" {
				ps[i].Zone, ps[i].View = z.Zone, z.View
			}
			if z != nil && ps[i].File == "" {
				ps[i].File = z.Path
			}
		}
		if err != nil && !hasError(ps) {
			msg := strings.TrimSpace(red(o))
			if msg == "" {
				msg = err.Error()
			}
			p := agentapi.BindProblem{Tool: tool, Severity: "error", Message: firstLines(msg, 5)}
			if z != nil {
				p.Zone, p.View, p.File = z.Zone, z.View, z.Path
			}
			ps = append(ps, p)
		}
		out.Problems = append(out.Problems, ps...)
	}
	check("named-checkconf", nil, "named-checkconf", "-z", tree+"/etc/bind/named.conf")
	for i := range m.Zones {
		z := m.Zones[i]
		if !z.Changed {
			continue
		}
		check("named-checkzone", &z, "named-checkzone", z.Zone, tree+z.Path)
	}
	out.OK = !hasError(out.Problems)
	m.Validated = out.OK
	if err := writeJSONFile(filepath.Join(dir, "manifest.json"), m); err != nil {
		return nil, err
	}
	return out, nil
}

func hasError(ps []agentapi.BindProblem) bool {
	for _, p := range ps {
		if p.Severity == "error" {
			return true
		}
	}
	return false
}

func firstLines(s string, n int) string {
	ls := strings.Split(s, "\n")
	if len(ls) > n {
		ls = append(ls[:n], "…")
	}
	return strings.Join(ls, "\n")
}

var (
	// "/etc/bind/named.conf.options:12: unknown option 'foo'"
	reFileLine = regexp.MustCompile(`^(?:dns_master_load: |dns_rdata_fromtext: )?(/[^:\s]+):(\d+): (.*)$`)
	// "zone example.net/IN: loaded serial 1" or "zone example.net/IN/internal: ..."
	reZoneMsg = regexp.MustCompile(`^zone ([^/\s]+)/([A-Z]+)(?:/([^:\s]+))?: (.*)$`)
)

// parseBindOutput turns named-checkconf or named-checkzone output into
// problems: progress lines ("loaded serial", "OK") are dropped; anything
// else is an error when the tool failed, else a warning.
func parseBindOutput(tool, out string, failed bool) []agentapi.BindProblem {
	var ps []agentapi.BindProblem
	sev := "warning"
	if failed {
		sev = "error"
	}
	for _, l := range strings.Split(out, "\n") {
		l = strings.TrimSpace(l)
		if l == "" || l == "OK" || strings.Contains(l, ": loaded serial ") {
			continue
		}
		p := agentapi.BindProblem{Tool: tool, Severity: sev, Message: l}
		if m := reFileLine.FindStringSubmatch(l); m != nil {
			p.File, p.Message = m[1], m[3]
			p.Line, _ = strconv.Atoi(m[2])
		} else if m := reZoneMsg.FindStringSubmatch(l); m != nil {
			p.Zone, p.View, p.Message = strings.TrimSuffix(m[1], "."), m[3], m[4]
			if p.Zone == "" {
				p.Zone = "."
			}
		}
		if strings.HasPrefix(strings.ToLower(p.Message), "warning") {
			p.Severity = "warning"
		}
		ps = append(ps, p)
		if len(ps) >= 50 {
			break
		}
	}
	return ps
}

// Apply installs a validated set: the files it replaces (and the zone
// files it removes, with named's journal and signed copies) are kept, the
// directories get their owners and modes, every changed file is written
// atomically (temporary file, then rename), and named takes the change
// the least disruptive way. On any failure the previous files are put back
// and named reloaded before the error is returned.
func (b *bindOps) Apply(ctx context.Context, id string) (*agentapi.BindApplyResult, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	dir, m, sec, err := b.load(id)
	if err != nil {
		return nil, err
	}
	if !m.Validated {
		return nil, fmt.Errorf("the staged set %s did not pass BIND's checks: %w", id, errInvalid)
	}
	if m.Applied {
		return nil, fmt.Errorf("the staged set %s was applied already: %w", id, errConflict)
	}
	red := redactor(dir, sec)
	res := &agentapi.BindApplyResult{Written: []string{}, Removed: []string{}, Actions: []string{}, Reload: "none"}
	active, enabled, _, err := b.namedState(ctx)
	if err != nil {
		return nil, fmt.Errorf("named's state: %w", err)
	}
	// What changes, as of now.
	var write []bindEntry
	for _, f := range m.Files {
		want, err := os.ReadFile(filepath.Join(dir, "set") + f.Path)
		if err != nil {
			return nil, err
		}
		live, err := os.ReadFile(b.host(f.Path))
		if err == nil && bytes.Equal(live, want) {
			res.Unchanged++
			continue
		}
		write = append(write, f)
	}
	var remove []string
	for _, p := range m.Remove {
		for _, x := range []string{p, p + ".jnl", p + ".signed", p + ".signed.jnl"} {
			if _, err := os.Lstat(b.host(x)); err == nil {
				remove = append(remove, x)
			}
		}
	}
	// A fresh zone file's journal and signed copies belong to an earlier
	// content of the file: named must not replay them onto the new one.
	for _, p := range m.Fresh {
		for _, x := range []string{p + ".jnl", p + ".signed", p + ".signed.jnl"} {
			if _, err := os.Lstat(b.host(x)); err == nil && !slices.Contains(remove, x) {
				remove = append(remove, x)
			}
		}
	}
	// Keep what is replaced.
	prev := prevManifest{NamedActive: active, NamedEnabled: enabled}
	pdir := b.prevDir(id)
	_ = os.RemoveAll(pdir)
	if err := os.MkdirAll(pdir, 0o700); err != nil {
		return nil, err
	}
	if err := os.Chmod(b.host(b.prevBase), 0o700); err != nil {
		return nil, err
	}
	keep := func(p string) error {
		e := prevEntry{Path: p}
		st, err := os.Lstat(b.host(p))
		switch {
		case errors.Is(err, fs.ErrNotExist):
		case err != nil:
			return err
		case !st.Mode().IsRegular():
			return fmt.Errorf("%s is not a regular file: %w", p, errInvalid)
		default:
			c, err := os.ReadFile(b.host(p))
			if err != nil {
				return err
			}
			if err := writeNew(filepath.Join(pdir, "files")+p, c); err != nil {
				return err
			}
			e.Existed, e.Mode = true, uint32(st.Mode().Perm())
			if sys, ok := st.Sys().(*syscall.Stat_t); ok {
				e.UID, e.GID = int(sys.Uid), int(sys.Gid)
			}
		}
		prev.Entries = append(prev.Entries, e)
		return nil
	}
	for _, f := range write {
		if err := keep(f.Path); err != nil {
			return nil, err
		}
	}
	for _, p := range remove {
		if err := keep(p); err != nil {
			return nil, err
		}
	}
	if err := writeJSONFile(filepath.Join(pdir, "manifest.json"), prev); err != nil {
		return nil, err
	}
	b.prunePrevious(id)

	fail := func(cause error) (*agentapi.BindApplyResult, error) {
		r, rerr := b.restore(ctx, id, red)
		if rerr != nil {
			return res, fmt.Errorf("%s; putting the previous files back failed too: %v", cause, rerr)
		}
		_ = r
		return res, fmt.Errorf("%s (the previous files were put back)", cause)
	}

	// Directories, with their owners and modes.
	for _, d := range dnsplan.Directories {
		p := b.host(d.Path)
		if err := os.MkdirAll(p, os.FileMode(d.Mode)); err != nil {
			return fail(err)
		}
		uid, gid, err := b.ids(d.User, d.Group)
		if err != nil {
			return fail(fmt.Errorf("%s: owner %s:%s: %w", d.Path, d.User, d.Group, err))
		}
		if err := b.chown(p, uid, gid); err != nil {
			return fail(err)
		}
		if err := os.Chmod(p, os.FileMode(d.Mode)); err != nil {
			return fail(err)
		}
	}
	_, bindGID, err := b.ids("root", "bind")
	if err != nil {
		return fail(fmt.Errorf("group bind: %w", err))
	}
	for _, sd := range m.Seed {
		res.Actions = append(res.Actions, b.seedStandbyCopy(ctx, sd, bindGID))
	}
	changedZones := map[string]agentapi.BindZone{}
	for _, z := range m.Zones {
		for _, f := range write {
			if f.Path == z.Path {
				changedZones[z.Path] = z
			}
		}
	}
	existed := map[string]bool{}
	for _, e := range prev.Entries {
		existed[e.Path] = e.Existed
	}
	rndc := func(args ...string) error {
		res.Actions = append(res.Actions, "rndc "+strings.Join(args, " "))
		o, err := b.run(ctx, append([]string{"rndc"}, args...)...)
		if err != nil {
			return fmt.Errorf("rndc %s: %s", strings.Join(args, " "), strings.TrimSpace(red(o+" "+err.Error())))
		}
		return nil
	}
	zoneArgs := func(z agentapi.BindZone) []string {
		a := []string{z.Zone}
		if z.View != "" {
			a = append(a, "IN", z.View)
		}
		return a
	}
	// Dynamic zones named already serves are frozen while their file is
	// replaced (named would otherwise overwrite it from its journal).
	var frozen []agentapi.BindZone
	if active {
		for _, z := range changedZones {
			if z.Dynamic && existed[z.Path] {
				if err := rndc(append([]string{"freeze"}, zoneArgs(z)...)...); err != nil {
					for _, f := range frozen {
						_ = rndc(append([]string{"thaw"}, zoneArgs(f)...)...)
					}
					return fail(err)
				}
				frozen = append(frozen, z)
			}
		}
	}
	for _, f := range write {
		c, err := os.ReadFile(filepath.Join(dir, "set") + f.Path)
		if err == nil {
			err = b.atomicWrite(f.Path, c, os.FileMode(f.Mode), 0, bindGID)
		}
		if err != nil {
			return fail(err)
		}
		res.Written = append(res.Written, f.Path)
	}
	for _, p := range remove {
		if err := os.Remove(b.host(p)); err != nil && !errors.Is(err, fs.ErrNotExist) {
			return fail(err)
		}
		res.Removed = append(res.Removed, p)
	}

	// named takes the change.
	confChanged, localChanged := false, false
	for _, f := range write {
		switch {
		case slices.Contains(confPaths, f.Path):
			confChanged = true
		case f.Path == dnsplan.LocalPath:
			localChanged = true
		case strings.HasPrefix(f.Path, "/etc/bind/"):
			confChanged = true
		}
	}
	thawed := map[string]bool{}
	switch {
	case !active:
		if !enabled {
			res.Actions = append(res.Actions, "systemctl enable named")
			if err := b.named(ctx, "enable"); err != nil {
				return fail(err)
			}
		}
		res.Actions = append(res.Actions, "systemctl start named")
		if err := b.named(ctx, "start"); err != nil {
			return fail(err)
		}
		res.Started, res.Reload = true, "start"
	case len(write) == 0 && len(remove) == 0:
		if !enabled {
			res.Actions = append(res.Actions, "systemctl enable named")
			if err := b.named(ctx, "enable"); err != nil {
				return fail(err)
			}
		}
	case confChanged:
		for _, z := range frozen {
			thawed[z.Path] = true
			if err := rndc(append([]string{"thaw"}, zoneArgs(z)...)...); err != nil {
				return fail(err)
			}
		}
		if err := rndc("reload"); err != nil {
			return fail(err)
		}
		res.Reload = "full"
	default:
		if localChanged || len(remove) > 0 {
			if err := rndc("reconfig"); err != nil {
				return fail(err)
			}
			res.Reload = "reconfig"
		} else {
			res.Reload = "zones"
		}
		paths := make([]string, 0, len(changedZones))
		for p := range changedZones {
			paths = append(paths, p)
		}
		sort.Strings(paths)
		for _, p := range paths {
			z := changedZones[p]
			if !existed[p] {
				continue // a new zone: reconfig loaded it
			}
			verb := "reload"
			if slices.ContainsFunc(frozen, func(f agentapi.BindZone) bool { return f.Path == p }) {
				verb, thawed[p] = "thaw", true
			}
			if err := rndc(append([]string{verb}, zoneArgs(z)...)...); err != nil {
				return fail(err)
			}
		}
	}
	for _, z := range frozen {
		if !thawed[z.Path] {
			_ = rndc(append([]string{"thaw"}, zoneArgs(z)...)...)
		}
	}
	m.Applied = true
	if err := writeJSONFile(filepath.Join(dir, "manifest.json"), m); err != nil {
		return res, err
	}
	return res, nil
}

// atomicWrite writes p through a temporary file in its directory, with
// mode and owner, synced before the rename.
func (b *bindOps) atomicWrite(p string, c []byte, mode os.FileMode, uid, gid int) error {
	hp := b.host(p)
	if err := os.MkdirAll(filepath.Dir(hp), 0o755); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(filepath.Dir(hp), "."+filepath.Base(hp)+".easydns-")
	if err != nil {
		return err
	}
	name := tmp.Name()
	defer os.Remove(name)
	if _, err := tmp.Write(c); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Chmod(mode); err != nil {
		tmp.Close()
		return err
	}
	if err := b.chown(name, uid, gid); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Sync(); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	return os.Rename(name, hp)
}

// prunePrevious keeps the newest previous sets (and id's).
func (b *bindOps) prunePrevious(id string) {
	es, err := os.ReadDir(b.host(b.prevBase))
	if err != nil {
		return
	}
	type d struct {
		name string
		t    time.Time
	}
	var ds []d
	for _, e := range es {
		if info, err := e.Info(); err == nil && e.IsDir() && e.Name() != id {
			ds = append(ds, d{e.Name(), info.ModTime()})
		}
	}
	sort.Slice(ds, func(i, j int) bool { return ds[i].t.After(ds[j].t) })
	for i, x := range ds {
		if i >= keepPrevious-1 {
			_ = os.RemoveAll(filepath.Join(b.host(b.prevBase), x.name))
		}
	}
}

// Restore puts back the files an apply of id replaced or removed, deletes
// the ones it created, and brings named back to its state: stopped and
// disabled again after a failed first deployment, else fully reloaded.
func (b *bindOps) Restore(ctx context.Context, id string) (*agentapi.BindRestoreResult, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	if !reBindID.MatchString(id) {
		return nil, fmt.Errorf("bad stage id: %w", errInvalid)
	}
	var sec map[string]string
	_ = readJSONFile(filepath.Join(b.stageDir(id), "secrets.json"), &sec)
	return b.restore(ctx, id, redactor(b.stageDir(id), sec))
}

func (b *bindOps) restore(ctx context.Context, id string, red func(string) string) (*agentapi.BindRestoreResult, error) {
	pdir := b.prevDir(id)
	var prev prevManifest
	if err := readJSONFile(filepath.Join(pdir, "manifest.json"), &prev); err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			return nil, fmt.Errorf("no previous set kept for %s: %w", id, os.ErrNotExist)
		}
		return nil, err
	}
	res := &agentapi.BindRestoreResult{Restored: []string{}, Removed: []string{}, Actions: []string{}}
	var errs []string
	for _, e := range prev.Entries {
		if !e.Existed {
			if err := os.Remove(b.host(e.Path)); err == nil {
				res.Removed = append(res.Removed, e.Path)
			} else if !errors.Is(err, fs.ErrNotExist) {
				errs = append(errs, err.Error())
			}
			continue
		}
		c, err := os.ReadFile(filepath.Join(pdir, "files") + e.Path)
		if err == nil {
			err = b.atomicWrite(e.Path, c, os.FileMode(e.Mode), e.UID, e.GID)
		}
		if err != nil {
			errs = append(errs, err.Error())
			continue
		}
		res.Restored = append(res.Restored, e.Path)
	}
	if len(errs) > 0 {
		return res, errors.New(strings.Join(errs, "; "))
	}
	active, enabled, _, err := b.namedState(ctx)
	if err != nil {
		return res, err
	}
	switch {
	case !prev.NamedActive:
		if active {
			res.Actions = append(res.Actions, "systemctl stop named")
			if err := b.named(ctx, "stop"); err != nil {
				return res, err
			}
		}
		if !prev.NamedEnabled && enabled {
			res.Actions = append(res.Actions, "systemctl disable named")
			if err := b.named(ctx, "disable"); err != nil {
				return res, err
			}
		}
		res.Stopped = true
	case !active:
		res.Actions = append(res.Actions, "systemctl start named")
		if err := b.named(ctx, "start"); err != nil {
			return res, err
		}
	default:
		res.Actions = append(res.Actions, "rndc reload")
		if o, err := b.run(ctx, "rndc", "reload"); err != nil {
			return res, fmt.Errorf("rndc reload: %s", strings.TrimSpace(red(o+" "+err.Error())))
		}
	}
	return res, nil
}

// Discard removes a stage (the files with their secrets). The previous
// set an apply kept stays, pruned to the newest few.
func (b *bindOps) Discard(id string) error {
	b.mu.Lock()
	defer b.mu.Unlock()
	if !reBindID.MatchString(id) {
		return fmt.Errorf("bad stage id: %w", errInvalid)
	}
	return os.RemoveAll(b.stageDir(id))
}

// Verify waits until named is active and every zone is loaded with its
// serial (rndc zonestatus) and answers it with the aa flag on every
// listener (dig +yaml; zones of a view and redirect zones: rndc only).
func (b *bindOps) Verify(ctx context.Context, req agentapi.BindVerifyRequest) (*agentapi.BindVerification, error) {
	if err := checkZones(req.Zones); err != nil {
		return nil, err
	}
	var listeners []string
	for _, l := range req.Listeners {
		a, err := netipAddr(l.Address)
		if err != nil {
			return nil, fmt.Errorf("listener %q: %w", l.Address, errInvalid)
		}
		port := l.Port
		if port == 0 {
			port = 53
		}
		if port < 1 || port > 65535 {
			return nil, fmt.Errorf("listener port %d: %w", port, errInvalid)
		}
		listeners = append(listeners, a+"#"+strconv.Itoa(port))
	}
	wait := time.Duration(req.WaitSec) * time.Second
	if req.WaitSec <= 0 {
		wait = 20 * time.Second
	}
	if wait > 120*time.Second {
		wait = 120 * time.Second
	}
	deadline := time.Now().Add(wait)
	for {
		v := b.verifyOnce(ctx, req.Zones, listeners)
		if v.OK || time.Now().After(deadline) {
			return v, nil
		}
		select {
		case <-ctx.Done():
			return v, nil
		case <-time.After(b.wait):
		}
	}
}

func netipAddr(s string) (string, error) {
	ip := net.ParseIP(strings.TrimSpace(s))
	if ip == nil {
		return "", errInvalid
	}
	return ip.String(), nil
}

func (b *bindOps) verifyOnce(ctx context.Context, zones []agentapi.BindZone, listeners []string) *agentapi.BindVerification {
	v := &agentapi.BindVerification{Checks: []agentapi.BindZoneCheck{}, Problems: []string{}}
	active, _, state, err := b.namedState(ctx)
	v.NamedActive, v.NamedState = active, state
	if err != nil {
		v.Problems = append(v.Problems, "named's state can't be read: "+err.Error())
		return v
	}
	if !active {
		v.Problems = append(v.Problems, "named is not running ("+state+")")
		return v
	}
	for _, z := range zones {
		st := b.zoneStatus(ctx, z)
		c := agentapi.BindZoneCheck{Zone: z.Zone, View: z.View, Via: "rndc zonestatus", Serial: st.Serial}
		switch {
		case st.Error != "":
			c.Message = st.Error
		case !st.Loaded:
			c.Message = "not loaded"
		case !serialOK(st.Serial, z.Serial, z.Signed):
			c.Message = fmt.Sprintf("serial %d, expected %d", st.Serial, z.Serial)
		default:
			c.OK = true
		}
		v.Checks = append(v.Checks, c)
		if z.View != "" || z.Redirect {
			continue
		}
		for _, l := range listeners {
			addr, port, _ := strings.Cut(l, "#")
			name := z.Zone
			if name != "." {
				name += "."
			}
			o, err := b.run(ctx, "dig", "+yaml", "+norec", "+time=2", "+tries=1", "-p", port, "@"+addr, name, "SOA")
			c := agentapi.BindZoneCheck{Zone: z.Zone, Via: l}
			a, perr := parseDigYAML(o)
			switch {
			case perr != nil:
				c.Message = perr.Error()
			case err != nil:
				c.Message = "dig: " + err.Error()
			default:
				c.AA, c.Rcode = a.AA(), a.Status
				c.Serial, _ = a.SOASerial(name)
				switch {
				case a.Status != "NOERROR":
					c.Message = "answered " + a.Status
				case !c.AA:
					c.Message = "the answer is not authoritative (no aa flag)"
				case !serialOK(c.Serial, z.Serial, z.Signed):
					c.Message = fmt.Sprintf("serial %d, expected %d", c.Serial, z.Serial)
				default:
					c.OK = true
				}
			}
			v.Checks = append(v.Checks, c)
		}
	}
	for _, c := range v.Checks {
		if !c.OK {
			z := c.Zone
			if c.View != "" {
				z += " (view " + c.View + ")"
			}
			v.Problems = append(v.Problems, fmt.Sprintf("%s via %s: %s", z, c.Via, c.Message))
		}
	}
	v.OK = len(v.Problems) == 0
	return v
}

// serialOK: the served serial is the file's, or for a signed zone not
// below it (RFC 1982 arithmetic).
func serialOK(got, want uint32, signed bool) bool {
	if got == want {
		return true
	}
	return signed && got != 0 && int32(got-want) > 0
}

// zoneStatus asks named for a zone (rndc zonestatus).
func (b *bindOps) zoneStatus(ctx context.Context, z agentapi.BindZone) agentapi.BindZoneStatus {
	args := []string{"rndc", "zonestatus", z.Zone}
	if z.View != "" {
		args = append(args, "IN", z.View)
	}
	o, err := b.run(ctx, args...)
	st := parseZoneStatus(o)
	st.Zone, st.View = z.Zone, z.View
	if err != nil {
		msg := strings.TrimSpace(RedactLogLine(o))
		if msg == "" {
			msg = err.Error()
		}
		st.Error, st.Loaded = firstLines(msg, 3), false
	}
	return st
}

// ZoneStatus reports zones' state.
func (b *bindOps) ZoneStatus(ctx context.Context, req agentapi.BindZoneStatusRequest) (*agentapi.BindZoneStatusResponse, error) {
	if err := checkZones(req.Zones); err != nil {
		return nil, err
	}
	active, _, _, err := b.namedState(ctx)
	if err != nil {
		return nil, err
	}
	out := &agentapi.BindZoneStatusResponse{NamedActive: active, Zones: []agentapi.BindZoneStatus{}}
	if !active {
		return out, nil
	}
	for _, z := range req.Zones {
		out.Zones = append(out.Zones, b.zoneStatus(ctx, z))
	}
	return out, nil
}

// parseZoneStatus reads rndc zonestatus output ("name: x", "serial: n",
// "signed serial: n", "type: primary", "last loaded: ...").
func parseZoneStatus(out string) agentapi.BindZoneStatus {
	var st agentapi.BindZoneStatus
	var serial, signed uint32
	for _, l := range strings.Split(out, "\n") {
		k, v, ok := strings.Cut(strings.TrimSpace(l), ":")
		if !ok {
			continue
		}
		v = strings.TrimSpace(v)
		switch strings.ToLower(strings.TrimSpace(k)) {
		case "serial":
			if n, err := strconv.ParseUint(v, 10, 32); err == nil {
				serial = uint32(n)
			}
		case "signed serial":
			if n, err := strconv.ParseUint(v, 10, 32); err == nil {
				signed = uint32(n)
			}
		case "type":
			st.Type = v
		case "last loaded":
			st.LastLoaded = v
		}
	}
	st.Serial = serial
	if signed != 0 {
		st.Serial = signed
	}
	st.Loaded = serial != 0 || signed != 0
	return st
}

// digAnswer is what verification needs of a dig +yaml answer.
type digAnswer struct {
	Status string
	Flags  []string
	Answer []string
}

// AA reports the authoritative-answer flag.
func (a digAnswer) AA() bool { return slices.Contains(a.Flags, "aa") }

// SOASerial is the serial of the answer's SOA record for name.
func (a digAnswer) SOASerial(name string) (uint32, bool) {
	for _, rr := range a.Answer {
		f := strings.Fields(rr)
		for i := 0; i+3 < len(f); i++ {
			if f[i] == "SOA" && i >= 1 && strings.EqualFold(f[0], name) {
				n, err := strconv.ParseUint(f[i+3], 10, 32)
				return uint32(n), err == nil
			}
		}
	}
	return 0, false
}

// parseDigYAML reads the first message of dig +yaml output with the
// standard library: the response's status and flags (the direct children
// of response_message_data) and the ANSWER_SECTION items. A DIG_ERROR
// document is an error with dig's message.
func parseDigYAML(out string) (digAnswer, error) {
	var a digAnswer
	lines := strings.Split(out, "\n")
	indent := func(l string) int { return len(l) - len(strings.TrimLeft(l, " ")) }
	for i, l := range lines {
		t := strings.TrimSpace(l)
		if t == "- type: DIG_ERROR" || t == "type: DIG_ERROR" {
			var msg []string
			for _, m := range lines[i+1:] {
				mt := strings.TrimSpace(m)
				if mt == "" || strings.HasPrefix(mt, "- ") {
					break
				}
				if strings.HasPrefix(mt, "message:") {
					if v := strings.TrimSpace(strings.TrimPrefix(mt, "message:")); v != "|" && v != "" {
						msg = append(msg, unquoteYAML(v))
					}
					continue
				}
				msg = append(msg, mt)
			}
			return a, errors.New("dig: " + strings.Join(msg, " "))
		}
	}
	start := -1
	for i, l := range lines {
		if strings.TrimSpace(l) == "response_message_data:" {
			start = i
			break
		}
	}
	if start < 0 {
		if s := strings.TrimSpace(out); s != "" {
			return a, errors.New("dig: no answer: " + firstLines(s, 2))
		}
		return a, errors.New("dig: no answer")
	}
	base := indent(lines[start])
	child := -1
	section := ""
	for _, l := range lines[start+1:] {
		if strings.TrimSpace(l) == "" {
			continue
		}
		in := indent(l)
		if in <= base {
			break
		}
		if child < 0 {
			child = in
		}
		t := strings.TrimSpace(l)
		if in == child {
			k, v, _ := strings.Cut(t, ":")
			section = ""
			switch k {
			case "status":
				a.Status = strings.TrimSpace(v)
			case "flags":
				a.Flags = strings.Fields(v)
			case "ANSWER_SECTION":
				section = k
			}
			continue
		}
		if section == "ANSWER_SECTION" && strings.HasPrefix(t, "- ") {
			a.Answer = append(a.Answer, unquoteYAML(strings.TrimSpace(t[2:])))
		}
	}
	if a.Status == "" {
		return a, errors.New("dig: the answer has no status")
	}
	return a, nil
}

// unquoteYAML strips a YAML scalar's quotes.
func unquoteYAML(s string) string {
	if len(s) >= 2 && s[0] == '\'' && s[len(s)-1] == '\'' {
		return strings.ReplaceAll(s[1:len(s)-1], "''", "'")
	}
	if len(s) >= 2 && s[0] == '"' && s[len(s)-1] == '"' {
		if u, err := strconv.Unquote(s); err == nil {
			return u
		}
		return s[1 : len(s)-1]
	}
	return s
}

// HTTP handlers.

func (s *Server) bindRoutes(mux *http.ServeMux) {
	mux.HandleFunc("POST /v1/bind/stage", func(w http.ResponseWriter, r *http.Request) {
		var req agentapi.BindStageRequest
		bindHandle(w, r, &req, func() (any, error) { return s.bind.Stage(req) })
	})
	mux.HandleFunc("POST /v1/bind/validate", func(w http.ResponseWriter, r *http.Request) {
		var req agentapi.BindStageRef
		bindHandle(w, r, &req, func() (any, error) { return s.bind.Validate(r.Context(), req.ID) })
	})
	mux.HandleFunc("POST /v1/bind/apply", func(w http.ResponseWriter, r *http.Request) {
		var req agentapi.BindStageRef
		bindHandle(w, r, &req, func() (any, error) {
			ctx, cancel := context.WithTimeout(context.WithoutCancel(r.Context()), 3*time.Minute)
			defer cancel()
			res, err := s.bind.Apply(ctx, req.ID)
			if res != nil {
				s.log.Info("agent: bind apply", "stage", req.ID, "written", len(res.Written), "removed", len(res.Removed), "reload", res.Reload, "err", err)
			}
			return res, err
		})
	})
	mux.HandleFunc("POST /v1/bind/verify", func(w http.ResponseWriter, r *http.Request) {
		var req agentapi.BindVerifyRequest
		bindHandle(w, r, &req, func() (any, error) { return s.bind.Verify(r.Context(), req) })
	})
	mux.HandleFunc("POST /v1/bind/restore", func(w http.ResponseWriter, r *http.Request) {
		var req agentapi.BindStageRef
		bindHandle(w, r, &req, func() (any, error) {
			ctx, cancel := context.WithTimeout(context.WithoutCancel(r.Context()), 3*time.Minute)
			defer cancel()
			res, err := s.bind.Restore(ctx, req.ID)
			if res != nil {
				s.log.Info("agent: bind restore", "stage", req.ID, "restored", len(res.Restored), "removed", len(res.Removed), "err", err)
			}
			return res, err
		})
	})
	mux.HandleFunc("POST /v1/bind/discard", func(w http.ResponseWriter, r *http.Request) {
		var req agentapi.BindStageRef
		bindHandle(w, r, &req, func() (any, error) { return struct{}{}, s.bind.Discard(req.ID) })
	})
	mux.HandleFunc("POST /v1/bind/zonestatus", func(w http.ResponseWriter, r *http.Request) {
		var req agentapi.BindZoneStatusRequest
		bindHandle(w, r, &req, func() (any, error) { return s.bind.ZoneStatus(r.Context(), req) })
	})
	mux.HandleFunc("POST /v1/bind/zonecopy", func(w http.ResponseWriter, r *http.Request) {
		var req agentapi.BindZoneRef
		bindHandle(w, r, &req, func() (any, error) { return s.bind.ZoneCopy(r.Context(), req) })
	})
	mux.HandleFunc("POST /v1/bind/retransfer", func(w http.ResponseWriter, r *http.Request) {
		var req agentapi.BindRetransferRequest
		bindHandle(w, r, &req, func() (any, error) { return s.bind.Retransfer(r.Context(), req) })
	})
}

func bindHandle(w http.ResponseWriter, r *http.Request, req any, do func() (any, error)) {
	if err := decode(r, req); err != nil {
		writeErr(w, http.StatusBadRequest, "invalid", err)
		return
	}
	out, err := do()
	if err != nil {
		st, code := statusFor(err)
		writeErr(w, st, code, err)
		return
	}
	writeJSON(w, out)
}
