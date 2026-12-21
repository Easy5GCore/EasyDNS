package agent

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"net/http"
	"net/netip"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/Easy5GCore/EasyDNS/internal/agentapi"
	"github.com/Easy5GCore/EasyDNS/internal/dnsplan"
)

// lookupDir holds the one-key file dig -k reads for a signed lookup, for
// the run only. Ubuntu confines dig with AppArmor; packaging/bind/
// install-bind.sh lets the dig profile read this directory and nothing
// else of /run.
const lookupDir = "/run/easydns/lookup"

var (
	reLookupName = regexp.MustCompile(`^(\.|(\*\.)?([A-Za-z0-9_-]{1,63}\.)*[A-Za-z0-9_-]{1,63}\.?)$`)
	reLookupKey  = regexp.MustCompile(`^[a-z0-9]([a-z0-9._-]{0,251}[a-z0-9])?$`)
)

// Lookup asks a DNS server one question with dig +yaml and returns the
// parsed answer. A signed lookup copies the one key from the deployed
// keys.conf into a root-only file for dig -k and removes it after; the
// secret is never in an argument, the output or the result.
func (b *bindOps) Lookup(ctx context.Context, req agentapi.BindLookupRequest) (*agentapi.BindLookupResult, error) {
	addr, err := netip.ParseAddr(req.Server)
	if err != nil || addr.Zone() != "" {
		return nil, fmt.Errorf("%w: the server is an IPv4 or IPv6 address", errInvalid)
	}
	port := req.Port
	if port == 0 {
		port = 53
	}
	if port < 1 || port > 65535 {
		return nil, fmt.Errorf("%w: the port is 1 to 65535", errInvalid)
	}
	name := strings.TrimSpace(req.Name)
	if len(name) > 254 || !reLookupName.MatchString(name) {
		return nil, fmt.Errorf("%w: %q is not a domain name", errInvalid, req.Name)
	}
	typ := strings.ToUpper(strings.TrimSpace(req.Type))
	if !slices.Contains(agentapi.LookupTypes, typ) {
		return nil, fmt.Errorf("%w: lookups ask for %s", errInvalid, strings.Join(agentapi.LookupTypes, ", "))
	}
	argv := []string{"dig", "+yaml", "+time=3", "+tries=1"}
	if req.DNSSEC {
		argv = append(argv, "+dnssec")
	}
	if req.NoRec {
		argv = append(argv, "+norec")
	}
	if req.TCP {
		argv = append(argv, "+tcp")
	}
	shown := append([]string(nil), argv...)
	if req.Key != "" {
		if !reLookupKey.MatchString(req.Key) {
			return nil, fmt.Errorf("%w: %q is not a TSIG key name", errInvalid, req.Key)
		}
		file, cleanup, err := b.lookupKeyFile(req.Key)
		if err != nil {
			return nil, err
		}
		defer cleanup()
		argv = append(argv, "-k", file)
		shown = append(shown, "-k", "(key "+req.Key+")")
	}
	tail := []string{"-p", strconv.Itoa(port), "@" + addr.String(), name, typ}
	argv = append(argv, tail...)
	shown = append(shown, tail...)

	start := time.Now()
	out, runErr := b.run(ctx, argv...)
	res := &agentapi.BindLookupResult{
		Command: shown, Server: addr.String(), Port: port,
		Flags: []string{}, Question: []agentapi.BindLookupRecord{}, Answer: []agentapi.BindLookupRecord{},
		Authority: []agentapi.BindLookupRecord{}, Additional: []agentapi.BindLookupRecord{},
		DurationMs: time.Since(start).Milliseconds(),
	}
	if strings.Contains(out, "Couldn't read key") {
		res.Error = "dig could not read the TSIG key file (is the dig AppArmor rule from install-bind.sh in place?)"
		return res, nil
	}
	if perr := parseDigLookup(out, res); perr != nil {
		if runErr != nil && res.Error == "" {
			res.Error = perr.Error()
		}
		if res.Error == "" {
			res.Error = perr.Error()
		}
	}
	return res, nil
}

// lookupKeyFile writes the key statement of name, copied from the
// deployed keys.conf, to a root-only file; cleanup removes it.
func (b *bindOps) lookupKeyFile(name string) (string, func(), error) {
	data, err := os.ReadFile(b.host(dnsplan.KeysPath))
	if errors.Is(err, os.ErrNotExist) {
		return "", nil, fmt.Errorf("%w: no TSIG keys are deployed", errInvalid)
	}
	if err != nil {
		return "", nil, err
	}
	block := keyBlock(string(data), name)
	if block == "" {
		return "", nil, fmt.Errorf("%w: the TSIG key %s is not deployed (deploy the plan that adds it first)", errInvalid, name)
	}
	dir := b.host(lookupDir)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return "", nil, err
	}
	var rnd [8]byte
	_, _ = rand.Read(rnd[:])
	path := filepath.Join(dir, hex.EncodeToString(rnd[:])+".key")
	if err := os.WriteFile(path, []byte(block), 0o600); err != nil {
		return "", nil, err
	}
	return path, func() { _ = os.Remove(path) }, nil
}

// keyBlock is the `key "name" { … };` statement of keys.conf as EasyDNS
// renders it, or "".
func keyBlock(conf, name string) string {
	head := `key "` + name + `" {`
	lines := strings.Split(conf, "\n")
	for i, l := range lines {
		if strings.TrimSpace(l) != head {
			continue
		}
		for j := i + 1; j < len(lines); j++ {
			if strings.TrimSpace(lines[j]) == "};" {
				return strings.Join(lines[i:j+1], "\n") + "\n"
			}
		}
		return ""
	}
	return ""
}

// yNode is a node of the YAML subset dig +yaml prints: maps, lists of
// scalars or maps, quoted scalars, tags and block scalars.
type yNode struct {
	key   string
	value string
	kids  []*yNode
}

func (n *yNode) get(path ...string) *yNode {
	cur := n
	for _, k := range path {
		var next *yNode
		if cur != nil {
			for _, c := range cur.kids {
				if c.key == k {
					next = c
					break
				}
			}
		}
		if next == nil {
			return nil
		}
		cur = next
	}
	return cur
}

func (n *yNode) str(path ...string) string {
	if c := n.get(path...); c != nil {
		return c.value
	}
	return ""
}

// parseYAMLTree reads dig's YAML into a tree; list items have key "-".
func parseYAMLTree(s string) *yNode {
	type frame struct {
		n      *yNode
		indent int // the column of the node's children; -1 until seen
	}
	root := &yNode{}
	stack := []frame{{root, -1}}
	lines := strings.Split(s, "\n")
	entry := func(parent *yNode, t string, ind int, i *int) {
		k, v, _ := strings.Cut(t, ":")
		c := &yNode{key: strings.TrimSpace(k)}
		parent.kids = append(parent.kids, c)
		v = strings.TrimSpace(v)
		switch {
		case v == "":
			stack = append(stack, frame{c, -1})
		case v == "|" || v == ">" || v == "|-" || v == ">-":
			var b []string
			for *i+1 < len(lines) {
				nl := lines[*i+1]
				if strings.TrimSpace(nl) != "" && len(nl)-len(strings.TrimLeft(nl, " ")) <= ind {
					break
				}
				*i++
				if t := strings.TrimSpace(nl); t != "" {
					b = append(b, t)
				}
			}
			c.value = strings.Join(b, " ")
		default:
			c.value = yScalar(v)
		}
	}
	for i := 0; i < len(lines); i++ {
		raw := lines[i]
		t := strings.TrimSpace(raw)
		if t == "" || strings.HasPrefix(t, "#") || t == "---" || t == "..." {
			continue
		}
		ind := len(raw) - len(strings.TrimLeft(raw, " "))
		for len(stack) > 1 && stack[len(stack)-1].indent != -1 && ind < stack[len(stack)-1].indent {
			stack = stack[:len(stack)-1]
		}
		top := &stack[len(stack)-1]
		if top.indent == -1 {
			top.indent = ind
		}
		parent := top.n
		if t == "-" || strings.HasPrefix(t, "- ") {
			item := &yNode{key: "-"}
			parent.kids = append(parent.kids, item)
			rest := strings.TrimSpace(strings.TrimPrefix(t, "-"))
			if rest == "" {
				stack = append(stack, frame{item, -1})
				continue
			}
			if rest[0] != '\'' && rest[0] != '"' && strings.Contains(rest, ":") {
				stack = append(stack, frame{item, ind + 2})
				entry(item, rest, ind+2, &i)
				continue
			}
			item.value = yScalar(rest)
			continue
		}
		entry(parent, t, ind, &i)
	}
	return root
}

// yScalar is a scalar's text: tags dropped, quotes removed.
func yScalar(v string) string {
	if strings.HasPrefix(v, "!!") {
		if _, rest, ok := strings.Cut(v, " "); ok {
			v = strings.TrimSpace(rest)
		}
	}
	return unquoteYAML(v)
}

// parseDigLookup fills res from dig +yaml output: the first message, or
// dig's error.
func parseDigLookup(out string, res *agentapi.BindLookupResult) error {
	for _, l := range strings.Split(out, "\n") {
		if t := strings.TrimSpace(l); strings.HasPrefix(t, ";;") {
			res.Notes = append(res.Notes, strings.TrimSpace(strings.TrimPrefix(t, ";;")))
		}
	}
	tree := parseYAMLTree(out)
	var msg *yNode
	for _, d := range tree.kids {
		switch d.str("type") {
		case "DIG_ERROR":
			res.Error = "dig: " + d.str("message")
			return nil
		case "MESSAGE":
			if msg == nil {
				msg = d.get("message")
			}
		}
	}
	if msg == nil {
		if s := strings.TrimSpace(out); s != "" {
			return errors.New("dig: no answer: " + firstLines(s, 2))
		}
		return errors.New("dig: no answer")
	}
	res.Protocol = msg.str("socket_protocol")
	if n, err := strconv.Atoi(strings.TrimSuffix(msg.str("message_size"), "b")); err == nil {
		res.MessageSize = n
	}
	if q, err := time.Parse(time.RFC3339Nano, msg.str("query_time")); err == nil {
		if r, err := time.Parse(time.RFC3339Nano, msg.str("response_time")); err == nil && !r.Before(q) {
			res.RTTMs = r.Sub(q).Milliseconds()
		}
	}
	data := msg.get("response_message_data")
	if data == nil {
		return errors.New("dig: the answer has no message")
	}
	res.Opcode = data.str("opcode")
	res.Status = data.str("status")
	res.Flags = append(res.Flags, strings.Fields(data.str("flags"))...)
	if e := data.get("OPT_PSEUDOSECTION", "EDNS"); e != nil {
		ed := &agentapi.BindLookupEDNS{Flags: strings.Fields(e.str("flags"))}
		ed.Version, _ = strconv.Atoi(e.str("version"))
		ed.UDP, _ = strconv.Atoi(e.str("udp"))
		res.EDNS = ed
	}
	for _, c := range data.kids {
		if strings.Contains(c.key, "TSIG") {
			res.Signed = true
		}
	}
	section := func(key string, question bool) []agentapi.BindLookupRecord {
		out := []agentapi.BindLookupRecord{}
		s := data.get(key)
		if s == nil {
			return out
		}
		for _, it := range s.kids {
			if it.value == "" {
				continue
			}
			if r, ok := parseRR(it.value, question); ok {
				if r.Type == "TSIG" {
					res.Signed = true
					continue
				}
				out = append(out, r)
			}
		}
		return out
	}
	res.Question = section("QUESTION_SECTION", true)
	res.Answer = section("ANSWER_SECTION", false)
	res.Authority = section("AUTHORITY_SECTION", false)
	res.Additional = section("ADDITIONAL_SECTION", false)
	if res.Status == "" {
		return errors.New("dig: the answer has no status")
	}
	return nil
}

// parseRR reads "owner ttl class type rdata" (a question: "owner class
// type").
func parseRR(s string, question bool) (agentapi.BindLookupRecord, bool) {
	f := strings.Fields(s)
	if question {
		if len(f) < 3 {
			return agentapi.BindLookupRecord{}, false
		}
		return agentapi.BindLookupRecord{Name: f[0], Class: f[1], Type: f[2]}, true
	}
	if len(f) < 4 {
		return agentapi.BindLookupRecord{}, false
	}
	ttl, err := strconv.ParseUint(f[1], 10, 32)
	if err != nil {
		return agentapi.BindLookupRecord{}, false
	}
	data := ""
	if len(f) > 4 {
		// The rdata as dig prints it, after owner, TTL, class and type.
		rest := s
		for i := 0; i < 4; i++ {
			rest = strings.TrimLeft(rest, " \t")
			if j := strings.IndexAny(rest, " \t"); j >= 0 {
				rest = rest[j:]
			}
		}
		data = strings.TrimSpace(rest)
	}
	return agentapi.BindLookupRecord{Name: f[0], TTL: uint32(ttl), Class: f[2], Type: f[3], Data: data}, true
}

func (s *Server) lookupRoutes(mux *http.ServeMux) {
	mux.HandleFunc("POST /v1/bind/lookup", func(w http.ResponseWriter, r *http.Request) {
		var req agentapi.BindLookupRequest
		bindHandle(w, r, &req, func() (any, error) { return s.bind.Lookup(r.Context(), req) })
	})
}
