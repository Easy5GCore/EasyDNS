package main

// Catalog of BIND's named.conf (the appliance's DNS server).

import (
	"fmt"
	"regexp"
	"strings"

	"github.com/Easy5GCore/EasyDNS/internal/catalog"
)

// --- BIND ---

var (
	rstStmtRe   = regexp.MustCompile(`^(\s*)\.\. namedconf:statement:: ([a-z0-9-]+)\s*$`)
	grammarRe   = regexp.MustCompile(`^(\t*)([a-z0-9-]+)\b(.*?);?\s*(//\s*(.*))?$`)
	bindPrimary = "https://gitlab.isc.org/isc-projects/bind9/-/raw/v" + bindVersion + "/doc/misc/primary.zoneopt"
	// ARM chapters that document statements the reference only lists.
	bindCatz = "https://gitlab.isc.org/isc-projects/bind9/-/raw/v" + bindVersion + "/doc/arm/catz.inc.rst"
	bindDLZ  = "https://gitlab.isc.org/isc-projects/bind9/-/raw/v" + bindVersion + "/doc/arm/dlz.inc.rst"
)

func buildBind(f *fetcher) (*catalog.DataFile, error) {
	ref, err := f.get(bindReference)
	if err != nil {
		return nil, err
	}
	gram, err := f.get(bindGrammar)
	if err != nil {
		return nil, err
	}
	zone, err := f.get(bindPrimary)
	if err != nil {
		return nil, err
	}
	catz, err := f.get(bindCatz)
	if err != nil {
		return nil, err
	}
	dlz, err := f.get(bindDLZ)
	if err != nil {
		return nil, err
	}
	docs := bindDocs(string(ref) + "\n" + string(dlz))
	// Statements whose explanation is a chapter's introduction.
	for name, chapter := range map[string]string{"catalog-zones": string(catz), "dlz": string(dlz)} {
		d := docs[name]
		if d.text == "" {
			d.text = rstIntro(chapter)
			docs[name] = d
		}
	}
	var out []catalog.Entry
	add := func(block, name, syntax, note string) {
		key := "bind:" + name
		section := ""
		if block != "" {
			key = "bind:" + block + "." + name
			section = block
		}
		d := docs[name]
		e := catalog.Entry{Key: key, Kind: "bind", Name: name, Section: section, Type: catalog.TypeString,
			Impact: catalog.ImpactReload, Source: "BIND " + bindVersion + " ARM (doc/arm/reference.rst, doc/misc/options)",
			URL: "https://bind9.readthedocs.io/en/v" + bindVersion + "/reference.html#namedconf-statement-" + name}
		e.Group = bindGroup(block, d.tags)
		// What the statement does first (the row shows the first
		// sentence), then the ARM's reference text, then the grammar. The
		// Advanced editor reads the "Syntax:" line (web/src/lib/editorcatalog.ts).
		var parts []string
		if d.short != "" {
			parts = append(parts, d.short)
		}
		if d.text != "" && !strings.HasPrefix(d.text, d.short) {
			text := d.text
			// The ARM often opens with the short text again ("This option
			// enables DNSSEC validation in named." after "Enables DNSSEC
			// validation in named.").
			if first, rest, _ := strings.Cut(text, "\n\n"); rest != "" && sameSentence(first, d.short) {
				text = rest
			}
			parts = append(parts, text)
		} else if d.text != "" {
			parts = []string{d.text}
		}
		if note != "" {
			parts = append(parts, "Note: "+note+".")
			if strings.Contains(note, "multiple") {
				e.Multi = true
			}
		}
		syntax = strings.TrimSpace(syntax)
		if strings.HasSuffix(syntax, "{") {
			syntax += " ... }" // a block: its statements are listed separately
		}
		parts = append(parts, "Syntax: "+name+" "+syntax+";")
		e.Description = strings.Join(parts, "\n\n")
		switch {
		case syntax == "<boolean>":
			e.Type, e.Values = catalog.TypeEnum, []string{"yes", "no"}
		case syntax == "<integer>":
			e.Type = catalog.TypeInt
		case strings.HasPrefix(syntax, "( ") && strings.HasSuffix(syntax, " )") && !strings.ContainsAny(syntax, "<[{"):
			e.Type = catalog.TypeEnum
			for _, v := range strings.Split(strings.Trim(syntax, "() "), "|") {
				e.Values = append(e.Values, strings.TrimSpace(v))
			}
		}
		if m := regexp.MustCompile(`(?i)the default (?:value )?is ` + "``" + `([^` + "`" + `]+)` + "``").FindStringSubmatch(d.raw); m != nil {
			e.Default = m[1]
		}
		if strings.Contains(syntax, "{") || strings.HasPrefix(syntax, "<string> {") {
			e.Example = name + " " + syntax + ";"
		}
		out = append(out, e)
	}
	// Top-level statements and the options block from the grammar.
	block := ""
	for _, l := range strings.Split(string(gram), "\n") {
		m := grammarRe.FindStringSubmatch(l)
		if m == nil {
			if strings.HasPrefix(l, "}") {
				block = ""
			}
			continue
		}
		depth := len(m[1])
		switch {
		case depth == 0:
			rest := strings.TrimSpace(m[3])
			if strings.HasSuffix(rest, "{") {
				block = m[2]
				rest = strings.TrimSpace(strings.TrimSuffix(rest, "{")) + " { ... }"
			}
			if m[2] != "view" && m[2] != "server" {
				add("", m[2], rest, m[5])
			}
		case depth == 1 && block == "options":
			add("options", m[2], m[3], m[5])
		case depth == 1 && block == "logging":
			add("logging", m[2], m[3], m[5])
		}
	}
	// Zone statements of a primary zone.
	for _, l := range strings.Split(string(zone), "\n") {
		m := grammarRe.FindStringSubmatch(l)
		if m == nil || len(m[1]) != 1 {
			continue
		}
		add("zone", m[2], m[3], m[5])
	}
	add("", "zone", `<string> [ <class> ] { type primary; file <quoted_string>; ... }`, "may occur multiple times")
	add("", "include", `<quoted_string>`, "may occur multiple times")
	if len(out) < 200 {
		return nil, fmt.Errorf("only %d statements found", len(out))
	}
	return &catalog.DataFile{Project: "BIND", Version: bindVersion, Sources: []string{bindReference, bindGrammar, bindPrimary, bindCatz, bindDLZ}, Entries: dedupe(out)}, nil
}

func dedupe(in []catalog.Entry) []catalog.Entry {
	seen := map[string]bool{}
	var out []catalog.Entry
	for _, e := range in {
		if !seen[e.Key] {
			seen[e.Key] = true
			out = append(out, e)
		}
	}
	return out
}

type bindDoc struct {
	short, text, raw string
	tags             []string
}

// bindDocs reads the ARM's ".. namedconf:statement:: name" blocks. The ARM
// documents related statements together: a run of statement headers with
// no text of their own ("listen-on" right before "listen-on-v6") shares the
// text of the last one.
func bindDocs(rst string) map[string]bindDoc {
	out := map[string]bindDoc{}
	conv := &rstConv{subst: map[string]string{}}
	lines := strings.Split(rst, "\n")
	var waiting []string // statements whose text is the next one's
	for i := 0; i < len(lines); i++ {
		m := rstStmtRe.FindStringSubmatch(lines[i])
		if m == nil {
			continue
		}
		m = m[1:] // m[1]: the statement's name
		ind := len(m[0])
		var d bindDoc
		var body []string
		j := i + 1
		for ; j < len(lines); j++ {
			l := lines[j]
			if rstStmtRe.MatchString(l) || (strings.TrimSpace(l) != "" && indentOf(l) <= ind) {
				break
			}
			t := strings.TrimSpace(l)
			switch {
			case strings.HasPrefix(t, ":tags:"):
				for _, tg := range strings.Split(strings.TrimPrefix(t, ":tags:"), ",") {
					d.tags = append(d.tags, strings.TrimSpace(tg))
				}
			case strings.HasPrefix(t, ":short:"):
				d.short = rstText(strings.TrimSpace(strings.TrimPrefix(t, ":short:")))
			default:
				body = append(body, l)
			}
		}
		d.raw = strings.Join(body, "\n")
		d.text = conv.Text(body)
		// The next statement header right after this one (blank lines
		// only between them) means the text is shared.
		next := j
		for next < len(lines) && strings.TrimSpace(lines[next]) == "" {
			next++
		}
		if _, dup := out[m[1]]; !dup {
			out[m[1]] = d
		}
		if d.text == "" && next < len(lines) && rstStmtRe.MatchString(lines[next]) {
			waiting = append(waiting, m[1])
		} else {
			for _, w := range waiting {
				if wd := out[w]; wd.text == "" {
					wd.text, wd.raw = d.text, d.raw
					out[w] = wd
				}
			}
			waiting = nil
		}
		i = j - 1
	}
	return out
}

// rstIntro is a chapter's text between its title and its first section.
func rstIntro(doc string) string {
	lines := strings.Split(doc, "\n")
	var body []string
	started := false
	for i := 0; i < len(lines); i++ {
		next := ""
		if i+1 < len(lines) {
			next = strings.TrimSpace(lines[i+1])
		}
		heading := next != "" && strings.Trim(next, "-~=^\"'") == "" && len(next) >= len(strings.TrimSpace(lines[i])) && strings.TrimSpace(lines[i]) != ""
		if heading {
			if started {
				break
			}
			started = true
			i++
			continue
		}
		if started {
			body = append(body, lines[i])
		}
	}
	return (&rstConv{}).Text(body)
}

func rstText(s string) string {
	return collapse((&rstConv{}).inline(s))
}

var bindTagGroups = map[string]string{
	"query": "Queries and recursion", "transfer": "Zone transfers", "dnssec": "DNSSEC", "logging": "Logging",
	"server": "Server", "zone": "Zones", "server-resource": "Resources and limits", "resolver": "Resolver",
	"cache": "Cache", "security": "Access control", "view": "Views", "query-perf": "Performance", "deprecated": "Deprecated",
}

func bindGroup(block string, tags []string) string {
	switch block {
	case "":
		return "Top-level statements"
	case "logging":
		return "Logging"
	case "zone":
		return "Zone"
	}
	for _, t := range tags {
		if g, ok := bindTagGroups[t]; ok {
			return "Options: " + g
		}
	}
	return "Options"
}

var restateRe = regexp.MustCompile(`^(?:this (?:option|statement|clause|grammar|block) |it )`)

// sameSentence reports whether two sentences say the same ("This option
// enables X." and "Enables X.").
func sameSentence(a, b string) bool {
	norm := func(s string) string {
		s = restateRe.ReplaceAllString(strings.ToLower(strings.TrimSpace(s)), "")
		return strings.TrimRight(s, ".")
	}
	return norm(a) == norm(b) && norm(a) != ""
}
