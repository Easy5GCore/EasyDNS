package backup

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path"
	"path/filepath"
	"slices"
	"sort"
	"strings"
	"unicode/utf8"

	"github.com/Easy5GCore/EasyDNS/internal/agentapi"
	"github.com/Easy5GCore/EasyDNS/internal/dnsplan"
)

// Mock restore: what a restore would write, item by item, against this host,
// without restoring anything. The backup side is read from the staged
// archive (the dumps are parsed, never loaded into any database); the
// current side is read the way the backup reads it (a fresh dump of the
// live database into the stage's encrypted spool, deleted after, or the
// live file). Both sides go through the same renderer, so equal data is
// equal text. Secrets never leave: see items_mask.go.

// maxItemText is the most text returned per side of one item.
const maxItemText = 1 << 20

type itemData struct {
	agentapi.MockItem
	language          string
	cur, bak          string
	masked, truncated bool
	note              string
}

type itemSet struct {
	list []*itemData
	byID map[string]*itemData
}

// ListItems lists what restoring the staged backup would write, compared
// with this host. The first call reads the live databases and files, so it
// can take a while; the result is kept with the stage.
func (e *Engine) ListItems(ctx context.Context, stageID string) (*agentapi.MockItems, error) {
	st, err := e.getStage(stageID)
	if err != nil {
		return nil, err
	}
	set, err := e.itemsOf(ctx, st)
	if err != nil {
		return nil, err
	}
	out := &agentapi.MockItems{Stage: st.id, Items: make([]agentapi.MockItem, 0, len(set.list))}
	for _, it := range set.list {
		out.Items = append(out.Items, it.MockItem)
	}
	return out, nil
}

// RenderItem returns one item of the staged backup, now and in the backup.
func (e *Engine) RenderItem(ctx context.Context, stageID, id string) (*agentapi.MockItemDetail, error) {
	st, err := e.getStage(stageID)
	if err != nil {
		return nil, err
	}
	set, err := e.itemsOf(ctx, st)
	if err != nil {
		return nil, err
	}
	it, ok := set.byID[id]
	if !ok {
		return nil, fmt.Errorf("%w: no item %q in this backup", ErrNotFound, id)
	}
	return &agentapi.MockItemDetail{ID: it.ID, Name: it.Name, Language: it.language, Current: it.cur, Backup: it.bak,
		Masked: it.masked, Truncated: it.truncated, Note: it.note}, nil
}

func (e *Engine) itemsOf(ctx context.Context, st *stage) (*itemSet, error) {
	st.itemsMu.Lock()
	defer st.itemsMu.Unlock()
	if st.items != nil {
		return st.items, nil
	}
	b := &itemBuilder{e: e, st: st, m: &masker{key: st.maskKey}, set: &itemSet{byID: map[string]*itemData{}}}
	b.files()
	b.sqlite()
	b.kek(ctx)
	b.databases(ctx)
	sort.SliceStable(b.set.list, func(i, j int) bool {
		a, c := b.set.list[i], b.set.list[j]
		if ra, rc := statusRank(a.Status), statusRank(c.Status); ra != rc {
			return ra < rc
		}
		if ga, gc := groupRank(a.Group), groupRank(c.Group); ga != gc {
			return ga < gc
		}
		return a.Name < c.Name
	})
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	st.items = b.set
	return st.items, nil
}

func statusRank(s string) int {
	switch s {
	case agentapi.ItemChanged, agentapi.ItemAdded, agentapi.ItemRemoved:
		return 0
	case agentapi.ItemKept:
		return 1
	}
	return 2
}

func groupRank(g string) int {
	switch g {
	case "files":
		return 0
	case "database":
		return 1
	}
	return 2
}

type itemBuilder struct {
	e   *Engine
	st  *stage
	m   *masker
	set *itemSet
}

func (b *itemBuilder) add(it *itemData) {
	if it.Summary == "" {
		it.Summary = map[string]string{agentapi.ItemUnchanged: "Identical", agentapi.ItemAdded: "Only in the backup",
			agentapi.ItemRemoved: "Only on this host", agentapi.ItemKept: "Kept as this host has it"}[it.Status]
	}
	if it.language == "" {
		it.language = "text"
	}
	b.set.list = append(b.set.list, it)
	b.set.byID[it.ID] = it
}

// cut limits one side's text.
func cut(s string) (string, bool) {
	if len(s) <= maxItemText {
		return s, false
	}
	s = s[:maxItemText]
	for !utf8.ValidString(s) {
		s = s[:len(s)-1]
	}
	return s, true
}

func (b *itemBuilder) setText(it *itemData, cur, bak string) {
	var t1, t2 bool
	it.cur, t1 = cut(cur)
	it.bak, t2 = cut(bak)
	it.truncated = t1 || t2
	it.masked = b.m.used
	b.m.used = false
	if it.truncated {
		it.note = "Only the first 1 MiB of each side is shown."
	}
	if it.masked {
		it.note = strings.TrimSpace(it.note + " Secret values are replaced by «secret xxxxxxxx», a keyed hash that is the same only when the values are the same.")
	}
}

// ------------------------------------------------------------------ files

// readCapped reads a file or spool entry: its text up to 4 MiB, its total
// size and sha256.
func readCapped(r io.Reader) (data []byte, size int64, sum string, err error) {
	h := sha256.New()
	var buf bytes.Buffer
	n, err := io.Copy(io.MultiWriter(h, &limitWriter{b: &buf, max: 4 << 20}), r)
	return buf.Bytes(), n, hex.EncodeToString(h.Sum(nil)), err
}

type limitWriter struct {
	b   *bytes.Buffer
	max int
}

func (l *limitWriter) Write(p []byte) (int, error) {
	if room := l.max - l.b.Len(); room > 0 {
		l.b.Write(p[:min(room, len(p))])
	}
	return len(p), nil
}

type fileSide struct {
	exists bool
	data   []byte
	size   int64
	sum    string
}

func readHostFile(p string) fileSide {
	f, err := os.Open(p)
	if err != nil {
		return fileSide{}
	}
	defer f.Close()
	if fi, err := f.Stat(); err != nil || !fi.Mode().IsRegular() {
		return fileSide{}
	}
	d, n, s, err := readCapped(f)
	if err != nil {
		return fileSide{}
	}
	return fileSide{exists: true, data: d, size: n, sum: s}
}

func (b *itemBuilder) readStaged(name string) fileSide {
	r, _, err := b.st.sp.open(name)
	if err != nil {
		return fileSide{}
	}
	defer r.Close()
	d, n, s, err := readCapped(r)
	if err != nil {
		return fileSide{}
	}
	return fileSide{exists: true, data: d, size: n, sum: s}
}

// secretFile marks files whose content is a key or a sealed credential.
func secretFile(p string) bool {
	return strings.HasSuffix(p, ".key") || strings.HasSuffix(p, ".private") || strings.Contains(p, "/hnet/") || strings.Contains(p, "/credentials/") ||
		strings.HasSuffix(p, ".cred") || strings.Contains(p, "private")
}

// renderFile is a file's text as shown: secrets replaced, certificates
// described. ok is false for binary content.
func (b *itemBuilder) renderFile(p string, d []byte) (text string, ok bool) {
	if binaryText(d) {
		return "", false
	}
	s := string(d)
	lang := textLanguage(p)
	if lang == "json" {
		if js, ok := b.m.maskJSON(s); ok {
			return js + "\n", true
		}
	}
	if secretFile(p) && !strings.Contains(s, "-----BEGIN ") {
		return b.m.mask(strings.TrimSpace(s)) + "\n", true
	}
	return b.m.maskText(s), true
}

func lineDiff(a, c string) int {
	count := map[string]int{}
	for _, l := range strings.Split(a, "\n") {
		count[l]++
	}
	var onlyC int
	for _, l := range strings.Split(c, "\n") {
		if count[l] > 0 {
			count[l]--
		} else {
			onlyC++
		}
	}
	var onlyA int
	for _, n := range count {
		onlyA += n
	}
	return max(onlyA, onlyC)
}

func human(n int64) string { return fmtBytes(n) }

// fileItem adds the item of one file: cur is this host's, bak the backup's.
func (b *itemBuilder) fileItem(id, name, hostPath, group, kind, status string, cur, bak fileSide) {
	it := &itemData{MockItem: agentapi.MockItem{ID: id, Group: group, Kind: kind, Name: name, Status: status, Diffable: true}, language: textLanguage(hostPath)}
	if status == "" {
		switch {
		case cur.exists && !bak.exists:
			it.Status = agentapi.ItemRemoved
		case !cur.exists:
			it.Status = agentapi.ItemAdded
		case cur.sum == bak.sum:
			it.Status = agentapi.ItemUnchanged
		default:
			it.Status = agentapi.ItemChanged
		}
	}
	ct, cok := b.renderFile(hostPath, cur.data)
	bt, bok := b.renderFile(hostPath, bak.data)
	if (cur.exists && !cok) || (bak.exists && !bok) {
		it.Diffable = false
		side := func(s fileSide) string {
			if !s.exists {
				return "absent"
			}
			sum := s.sum
			if secretFile(hostPath) {
				sum = b.m.mask(s.sum)
			}
			return fmt.Sprintf("%s, sha256 %s", human(s.size), sum)
		}
		it.Summary = fmt.Sprintf("Binary. Backup: %s. Now: %s", side(bak), side(cur))
		it.masked = b.m.used
		b.m.used = false
		it.note = "A binary file is not shown, only its size and sha256."
		b.add(it)
		return
	}
	switch it.Status {
	case agentapi.ItemChanged:
		it.Summary = fmt.Sprintf("%d lines differ", lineDiff(ct, bt))
	case agentapi.ItemKept:
		if cur.exists && bak.exists && cur.sum != bak.sum {
			it.Summary = fmt.Sprintf("Kept as this host has it; the backup's differs by %d lines", lineDiff(ct, bt))
		}
	}
	b.setText(it, ct, bt)
	if cur.size > int64(len(cur.data)) || bak.size > int64(len(bak.data)) {
		it.truncated = true
		it.note = strings.TrimSpace(it.note + " Only the start of a very large file is shown.")
	}
	if secretFile(hostPath) {
		it.Group = "secrets"
		it.Kind = "key"
	}
	b.add(it)
}

// files lists the backup's files against the host's, as restoreFiles
// decides them.
func (b *itemBuilder) files() {
	e, st := b.e, b.st
	staged := make(map[string]bool, len(st.entries))
	for _, en := range st.entries {
		staged[en.name] = true
	}
	for _, en := range st.entries {
		hostPath, ok := strings.CutPrefix(en.name, "files")
		if !ok || !strings.HasPrefix(hostPath, "/") || en.dir {
			continue
		}
		src, rel, ok := sourceOf(hostPath)
		if !ok {
			continue
		}
		kept := false
		if rel != "" {
			if skipped(rel, src.Skip) || !src.includes(rel) {
				continue
			}
			kept = skipped(rel, src.KeepHost)
		}
		root := e.path(src.Path)
		real, err := filepath.EvalSymlinks(root)
		if err != nil {
			real = root
		}
		dst := filepath.Join(real, filepath.FromSlash(rel))
		status := ""
		if kept {
			status = agentapi.ItemKept
		}
		b.fileItem("f:"+hostPath, hostPath, hostPath, "files", "file", status, readHostFile(dst), b.readStaged(en.name))
	}
	// Files a restore removes: the Mirror directories.
	for _, src := range dirSources {
		for _, m := range src.Mirror {
			hostDir := path.Join(src.Path, m)
			if !staged["files"+hostDir] {
				continue
			}
			ents, err := os.ReadDir(e.path(hostDir))
			if err != nil {
				continue
			}
			for _, de := range ents {
				hostPath := path.Join(hostDir, de.Name())
				if !de.Type().IsRegular() || staged["files"+hostPath] || skipped(path.Join(m, de.Name()), src.Skip) {
					continue
				}
				b.fileItem("f:"+hostPath, hostPath, hostPath, "files", "file", agentapi.ItemRemoved, readHostFile(e.path(hostPath)), fileSide{})
			}
		}
	}
}

// sqlite lists Grafana's database: only its size and digest, never rows.
func (b *itemBuilder) sqlite() {
	for _, sq := range b.e.sqliteSources() {
		name := "sqlite" + sq.Path
		bak := b.readStaged(name)
		cur := readHostFile(b.e.path(sq.Path))
		if !bak.exists && !cur.exists {
			continue
		}
		it := &itemData{MockItem: agentapi.MockItem{ID: "sq:" + sq.Path, Group: "database", Kind: "sqlite", Name: sq.Path, Diffable: false}, language: "text"}
		switch {
		case !cur.exists:
			it.Status = agentapi.ItemAdded
		case !bak.exists:
			it.Status = agentapi.ItemRemoved
		case cur.sum == bak.sum:
			it.Status = agentapi.ItemUnchanged
		default:
			it.Status = agentapi.ItemChanged
		}
		side := func(s fileSide) string {
			if !s.exists {
				return "absent"
			}
			return fmt.Sprintf("%s, sha256 %s", human(s.size), s.sum[:16])
		}
		it.Summary = fmt.Sprintf("%s. Backup: %s. Now: %s", sq.Description, side(bak), side(cur))
		it.note = "A SQLite database is compared by size and digest only; its rows are not shown."
		b.add(it)
	}
}

// kek lists the encryption key, only as a keyed fingerprint.
func (b *itemBuilder) kek(ctx context.Context) {
	if !b.st.sp.has(kekEntry) {
		return
	}
	r, _, err := b.st.sp.open(kekEntry)
	if err != nil {
		return
	}
	bak, _ := io.ReadAll(io.LimitReader(r, 4096))
	_ = r.Close()
	var cur []byte
	if b.e.KEK != nil {
		cur, _ = b.e.KEK.Read(ctx)
	}
	norm := func(k []byte) string {
		s := strings.TrimSpace(strings.ToLower(string(k)))
		if len(k) == 32 {
			s = hex.EncodeToString(k)
		}
		return s
	}
	it := &itemData{MockItem: agentapi.MockItem{ID: "k:kek", Group: "secrets", Kind: "key", Name: "Encryption Key (KEK)", Diffable: true}, language: "text"}
	switch {
	case len(cur) == 0:
		it.Status = agentapi.ItemAdded
	case norm(cur) == norm(bak):
		it.Status = agentapi.ItemUnchanged
	default:
		it.Status = agentapi.ItemChanged
		it.Summary = "The backup's key differs; a restore seals it again for this host"
	}
	line := func(k []byte) string {
		if len(k) == 0 {
			return ""
		}
		return "kek: " + b.m.mask(norm(k)) + "\n"
	}
	b.setText(it, line(cur), line(bak))
	clear(cur)
	clear(bak)
	b.add(it)
}

// -------------------------------------------------------------- databases

// dbGroup collects tables of the application database into one item.
type dbGroup struct {
	id, name, kind, group string
	tables                []string
}

// dbGroups are the items the application database is shown as. Tables in
// none of them land in "other".
var dbGroups = []dbGroup{
	{"users", "Users and Roles", "users", "database", []string{"users", "roles", "role_permissions", "user_roles", "passkeys", "audit_head"}},
	{"tokens", "API Tokens", "tokens", "database", []string{"api_tokens"}},
	{"settings", "Settings", "settings", "database", []string{"app_settings", "settings_versions", "log_destinations"}},
	{"plan", "DNS Plan Versions", "plan", "database", []string{"site_versions"}},
	{"deploys", "DNS Deployments", "deploys", "database", []string{"dns_deploys"}},
	{"sources", "DNS Sources and Pairing", "sources", "database", []string{"dns_sources", "ha_pair_state"}},
	{"configs", "Configuration Files and Changes", "configs", "database", []string{"config_revisions", "config_changes", "config_drafts"}},
	{"secrets", "Secret Store", "secrets", "secrets", []string{"secrets"}},
	{"owner", "Ownership", "owner", "database", []string{"owner", "owner_code", "owner_delegate"}},
	{"audit", "Audit Log", "audit", "database", []string{"audit_log"}},
	{"jobs", "Jobs", "jobs", "database", []string{"jobs", "job_steps", "job_events", "job_files"}},
}

func (b *itemBuilder) dumpTables(ctx context.Context, db string, item *itemRef, current bool) (*sqlDump, error) {
	sp := b.st.sp
	if !current {
		r, _, err := sp.open(item.path)
		if err != nil {
			return nil, err
		}
		defer r.Close()
		return parseSQLDump(r)
	}
	name := "items/current-" + db + ".sql"
	w, err := sp.create(name)
	if err != nil {
		return nil, err
	}
	if err := b.e.DB.Dump(ctx, db, item.schemaOnly, w); err != nil {
		w.Abort()
		return nil, err
	}
	if err := w.Close(); err != nil {
		return nil, err
	}
	defer sp.drop(name)
	r, _, err := sp.open(name)
	if err != nil {
		return nil, err
	}
	defer r.Close()
	return parseSQLDump(r)
}

type itemRef struct {
	path       string
	schemaOnly []string
}

// databases adds the MariaDB databases' items.
func (b *itemBuilder) databases(ctx context.Context) {
	for _, it := range b.st.m.Contents {
		if it.Type != "database" {
			continue
		}
		ref := &itemRef{path: it.Path, schemaOnly: it.SchemaOnly}
		bak, err := b.dumpTables(ctx, it.Name, ref, false)
		if err != nil {
			b.fail("db:"+it.Name, it.Name, "database", "The backup's database could not be read: "+err.Error())
			continue
		}
		cur, err := b.dumpTables(ctx, it.Name, ref, true)
		if err != nil {
			// The database does not exist here (or can't be dumped): everything in the backup is new.
			cur = &sqlDump{tables: map[string]*sqlTable{}}
		}
		b.tableItems(it.Name, cur, bak, len(cur.tables) == 0)
		b.zones(it.Name, cur, bak)
	}
}

func (b *itemBuilder) fail(id, name, group, why string) {
	b.add(&itemData{MockItem: agentapi.MockItem{ID: id, Group: group, Kind: "database", Name: name, Status: agentapi.ItemChanged, Summary: why}, language: "text", note: why})
}

func (b *itemBuilder) tableItems(db string, cur, bak *sqlDump, noCur bool) {
	all := map[string]bool{}
	for t := range cur.tables {
		all[t] = true
	}
	for t := range bak.tables {
		all[t] = true
	}
	placed := map[string]bool{}
	groups := slices.Clone(dbGroups)
	var rest []string
	for t := range all {
		if !slices.ContainsFunc(groups, func(g dbGroup) bool { return slices.Contains(g.tables, t) }) && t != "sessions" {
			rest = append(rest, t)
		}
	}
	sort.Strings(rest)
	if len(rest) > 0 {
		groups = append(groups, dbGroup{"other", "Other Tables", "tables", "database", rest})
	}
	for _, g := range groups {
		var tables []string
		for _, t := range g.tables {
			if all[t] && !placed[t] {
				tables = append(tables, t)
				placed[t] = true
			}
		}
		if len(tables) == 0 {
			continue
		}
		b.recordItem("db:"+db+":"+g.id, g.name, g.kind, g.group, "text", func(d *sqlDump) []sectionRecs {
			var out []sectionRecs
			for _, t := range tables {
				tb, ok := d.tables[t]
				if !ok {
					out = append(out, sectionRecs{title: t})
					continue
				}
				recs := renderTable(b.m, tb)
				sortRecords(recs)
				out = append(out, sectionRecs{title: t, exists: true, recs: recs})
			}
			return out
		}, cur, bak)
	}
}

type sectionRecs struct {
	title  string
	exists bool
	recs   []record
}

// recordItem builds an item from sections of records on each side.
func (b *itemBuilder) recordItem(id, name, kind, group, lang string, render func(*sqlDump) []sectionRecs, cur, bak *sqlDump) {
	cs, bs := render(cur), render(bak)
	b.sectionsItem(id, name, kind, group, lang, cs, bs)
}

func (b *itemBuilder) sectionsItem(id, name, kind, group, lang string, cs, bs []sectionRecs) {
	it := &itemData{MockItem: agentapi.MockItem{ID: id, Group: group, Kind: kind, Name: name, Diffable: true}, language: lang}
	curMap, bakMap := map[string]record{}, map[string]record{}
	var curText, bakText strings.Builder
	var curN, bakN int
	var curAny, bakAny bool
	write := func(sb *strings.Builder, sec sectionRecs, m map[string]record, n *int, any *bool) {
		if !sec.exists {
			return
		}
		*any = true
		fmt.Fprintf(sb, "-- %s (%d rows)\n", sec.title, len(sec.recs))
		for _, r := range sec.recs {
			m[r.key] = r
			if r.text != "" {
				sb.WriteString(r.text)
				sb.WriteByte('\n')
			}
		}
		*n += len(sec.recs)
		sb.WriteByte('\n')
	}
	for _, s := range cs {
		write(&curText, s, curMap, &curN, &curAny)
	}
	for _, s := range bs {
		write(&bakText, s, bakMap, &bakN, &bakAny)
	}
	var added, removed, changed int
	for k, r := range bakMap {
		c, ok := curMap[k]
		switch {
		case !ok:
			added++
		case c.sum != r.sum:
			changed++
		}
	}
	for k := range curMap {
		if _, ok := bakMap[k]; !ok {
			removed++
		}
	}
	switch {
	case !curAny && bakAny:
		it.Status = agentapi.ItemAdded
	case curAny && !bakAny:
		it.Status = agentapi.ItemRemoved
	case added+removed+changed == 0 && curN == bakN:
		it.Status = agentapi.ItemUnchanged
	default:
		it.Status = agentapi.ItemChanged
	}
	it.Summary = fmt.Sprintf("Backup: %d, now: %d", bakN, curN)
	if it.Status == agentapi.ItemChanged {
		it.Summary += fmt.Sprintf(" (%d only in the backup, %d only now, %d changed)", added, removed, changed)
	}
	b.setText(it, curText.String(), bakText.String())
	b.add(it)
}

// planZones renders the zone files of the DNS plan in force (the saved draft
// when none was deployed) from a dump's app_settings row "dns.plan", as
// zone-file text under one header per file. ok is false when the dump has
// no plan.
func (b *itemBuilder) planZones(d *sqlDump) (string, bool) {
	t := d.tables["app_settings"]
	if t == nil {
		return "", false
	}
	nameCol, valCol := -1, -1
	for i, c := range t.cols {
		switch c {
		case "name":
			nameCol = i
		case "value":
			valCol = i
		}
	}
	if nameCol < 0 || valCol < 0 {
		return "", false
	}
	for _, row := range t.rows {
		if len(row) <= max(nameCol, valCol) || row[nameCol].s != "dns.plan" {
			continue
		}
		var st struct {
			Plan    dnsplan.Plan  `json:"plan"`
			Applied *dnsplan.Plan `json:"applied"`
		}
		if err := json.Unmarshal([]byte(row[valCol].s), &st); err != nil {
			return "; the stored DNS plan could not be read: " + err.Error() + "\n", true
		}
		plan := st.Plan
		if st.Applied != nil {
			plan = *st.Applied
		}
		files := dnsplan.ZoneFileTexts(plan)
		paths := make([]string, 0, len(files))
		for p := range files {
			paths = append(paths, p)
		}
		sort.Strings(paths)
		var sb strings.Builder
		for _, p := range paths {
			fmt.Fprintf(&sb, "; ---- %s\n%s\n", p, b.m.maskText(files[p]))
		}
		return sb.String(), true
	}
	return "", false
}

// zones adds the DNS zones and records, in zone-file form (serial 0), from
// the plan each side holds.
func (b *itemBuilder) zones(db string, cur, bak *sqlDump) {
	ct, cok := b.planZones(cur)
	bt, bok := b.planZones(bak)
	if !cok && !bok {
		return
	}
	it := &itemData{MockItem: agentapi.MockItem{ID: "db:" + db + ":zones", Group: "database", Kind: "zones", Name: "DNS Zones and Records", Diffable: true}, language: "text"}
	switch {
	case !cok:
		it.Status = agentapi.ItemAdded
	case !bok:
		it.Status = agentapi.ItemRemoved
	case ct == bt:
		it.Status = agentapi.ItemUnchanged
	default:
		it.Status = agentapi.ItemChanged
		it.Summary = fmt.Sprintf("%d lines differ (zone files rendered with serial 0)", lineDiff(ct, bt))
	}
	b.setText(it, ct, bt)
	b.add(it)
}
