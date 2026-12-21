package main

// Catalogs of the host components' config files: chrony.

import (
	"fmt"
	"regexp"
	"slices"
	"strings"

	"github.com/Easy5GCore/EasyDNS/internal/catalog"
)

// fdTerminalRe matches text that ends a sentence or clause (named for the
// freeDiameter generator it came from; the other generators share it).
var fdTerminalRe = regexp.MustCompile(`[.:!?,;]$`)

// --- chrony ---

var (
	chronyHeadRe   = regexp.MustCompile(`^\[\[([a-z_0-9]+)\]\]\s*(\*.*)?$`)
	chronyNameRe   = regexp.MustCompile(`^\*([a-z_]+)\*(.*?)::\s*$`)
	chronyOptionRe = regexp.MustCompile(`^\*([a-z_0-9-]+)\*(.*?):::\s*$`)
	chronyDefRe    = regexp.MustCompile(`(?:^|\. )The default(?: value)? is ([^.;,]*)`)
	asciiLinkRe    = regexp.MustCompile(`<<[^,>]*,([^>]*)>>`)
	asciiBoldRe    = regexp.MustCompile(`\*{1,2}([^*\n]+?)\*{1,2}`)
	asciiItalicRe  = regexp.MustCompile(`(^|[^A-Za-z0-9])_{1,2}([^_\n]+?)_{1,2}($|[^A-Za-z0-9])`)
)

// chronyMulti lists the directives chrony takes more than once.
var chronyMulti = []string{"server", "pool", "peer", "refclock", "allow", "deny", "cmdallow", "cmddeny", "include", "confdir",
	"sourcedir", "hwtimestamp", "bindaddress", "bindcmdaddress", "ntstrustedcerts", "ntsserverkey", "ntsservercert", "initstepslew"}

func buildChrony(f *fetcher) (*catalog.DataFile, error) {
	doc, err := f.get(chronyDoc)
	if err != nil {
		return nil, err
	}
	entries := chronyEntries(string(doc))
	if len(entries) < 80 {
		return nil, fmt.Errorf("only %d directives found", len(entries))
	}
	return &catalog.DataFile{Project: "chrony", Version: chronyVersion, Sources: []string{chronyDoc}, Entries: entries}, nil
}

func asciiText(s string) string {
	s = asciiLinkRe.ReplaceAllString(s, "$1")
	s = strings.ReplaceAll(s, "<<", "")
	s = strings.ReplaceAll(s, ">>", "")
	s = asciiBoldRe.ReplaceAllString(s, "$1")
	for i := 0; i < 2; i++ {
		s = asciiItalicRe.ReplaceAllString(s, "$1$2$3")
	}
	return s
}

func chronyEntries(doc string) []catalog.Entry {
	var out []catalog.Entry
	seen := map[string]bool{}
	lines := strings.Split(doc, "\n")
	group := ""
	inDirectives := false
	for i := 0; i < len(lines); i++ {
		l := lines[i]
		if strings.HasPrefix(l, "== ") {
			inDirectives = strings.TrimSpace(l) == "== DIRECTIVES"
			continue
		}
		if !inDirectives {
			continue
		}
		if strings.HasPrefix(l, "=== ") {
			group = strings.TrimSpace(strings.TrimPrefix(l, "=== "))
			continue
		}
		h := chronyHeadRe.FindStringSubmatch(l)
		if h == nil {
			continue
		}
		// The synopsis is on the anchor's line or on the next lines.
		var syn []string
		rest := strings.TrimSpace(h[2])
		j := i + 1
		if rest == "" {
			for j < len(lines) && chronyNameRe.MatchString(lines[j]) {
				syn = append(syn, lines[j])
				j++
			}
		} else {
			syn = append(syn, rest)
		}
		if len(syn) == 0 {
			continue
		}
		nm := chronyNameRe.FindStringSubmatch(syn[0])
		if nm == nil {
			continue
		}
		name := nm[1]
		// The body runs to the next anchor or heading.
		var body []string
		k := j
		for ; k < len(lines); k++ {
			if chronyHeadRe.MatchString(lines[k]) || strings.HasPrefix(lines[k], "==") {
				break
			}
			body = append(body, lines[k])
		}
		i = k - 1
		if seen[name] {
			// ntsaeads and ntsdumpdir are documented twice (client and
			// server); the second text adds the server side.
			for n := range out {
				if out[n].Name == name {
					out[n].Description += "\n\nServer side: " + chronyBody(body, nil)
				}
			}
			continue
		}
		seen[name] = true
		var synopsis []string
		for _, s := range syn {
			synopsis = append(synopsis, collapse(asciiText(strings.TrimSuffix(strings.TrimSpace(s), "::"))))
		}
		var examples []string
		desc := chronyBody(body, &examples)
		e := catalog.Entry{Key: "chrony:" + name, Kind: "chrony", Name: name, Group: group, Impact: catalog.ImpactRestart,
			Source: "chrony " + chronyVersion + " chrony.conf(5)", URL: "https://chrony-project.org/doc/" + chronyVersion + "/chrony.conf.html#" + h[1]}
		e.Description = desc + "\n\nSyntax: " + strings.Join(synopsis, " | ")
		if strings.TrimSpace(nm[2]) == "" && len(syn) == 1 {
			e.Type = catalog.TypeFlag
		} else {
			e.Type = catalog.TypeString
		}
		// The directive's own default: in the text before its options.
		main := desc
		if i := strings.Index(main, "\n\n• "); i >= 0 {
			main = main[:i]
		}
		if d := chronyDefRe.FindStringSubmatch(main); d != nil && e.Type != catalog.TypeFlag {
			e.DefaultText = strings.TrimSpace(strings.SplitN(d[1], " and ", 2)[0])
			if len(e.DefaultText) > 60 {
				e.DefaultText = ""
			}
		}
		if len(examples) > 0 {
			e.Example = examples[0]
		}
		if slices.Contains(chronyMulti, name) {
			e.Multi = true
		}
		out = append(out, e)
	}
	return out
}

// chronyBody turns an asciidoc directive body into plain paragraphs; option
// sub-lists ("*minpoll* _poll_:::") become "minpoll poll: text" paragraphs
// and code blocks ("----") are kept as examples.
func chronyBody(body []string, examples *[]string) string {
	var paras []string
	var cur []string
	flush := func() {
		if len(cur) > 0 {
			paras = append(paras, collapse(asciiText(strings.Join(cur, " "))))
			cur = nil
		}
	}
	for i := 0; i < len(body); i++ {
		l := strings.TrimSpace(body[i])
		switch {
		case l == "----":
			flush()
			var code []string
			for i++; i < len(body) && strings.TrimSpace(body[i]) != "----"; i++ {
				code = append(code, strings.TrimRight(body[i], " "))
			}
			if examples != nil && len(code) > 0 {
				*examples = append(*examples, strings.Join(code, "\n"))
			}
			paras = append(paras, "Example:\n"+strings.Join(code, "\n"))
		case l == "+" || l == "" || strings.HasPrefix(l, "{blank}"):
			flush()
		case chronyOptionRe.MatchString(l):
			flush()
			m := chronyOptionRe.FindStringSubmatch(l)
			cur = append(cur, "• "+m[1]+collapse(asciiText(m[2]))+":")
		default:
			cur = append(cur, l)
		}
	}
	flush()
	return strings.Join(paras, "\n\n")
}
