package sources

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/json"
	"encoding/pem"
	"fmt"
	"hash/crc32"
	"math/big"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"strings"
	"sync"
	"testing"
	"time"
)

// ---------------------------------------------------------------- an HA core

// fakeCA is an appliance CA: each node of a pair has its own.
type fakeCA struct {
	cert *x509.Certificate
	key  *ecdsa.PrivateKey
	pem  string
}

func newFakeCA(t *testing.T, cn string) *fakeCA {
	t.Helper()
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	tpl := &x509.Certificate{SerialNumber: big.NewInt(time.Now().UnixNano()), Subject: pkix.Name{CommonName: cn},
		NotBefore: time.Now().Add(-time.Hour), NotAfter: time.Now().Add(24 * time.Hour), IsCA: true, BasicConstraintsValid: true,
		KeyUsage: x509.KeyUsageCertSign | x509.KeyUsageDigitalSignature}
	der, err := x509.CreateCertificate(rand.Reader, tpl, tpl, &key.PublicKey, key)
	if err != nil {
		t.Fatal(err)
	}
	cert, _ := x509.ParseCertificate(der)
	return &fakeCA{cert: cert, key: key, pem: string(pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der}))}
}

// serverCert is a certificate for 127.0.0.1 signed by the CA.
func (ca *fakeCA) serverCert(t *testing.T) tls.Certificate {
	t.Helper()
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	tpl := &x509.Certificate{SerialNumber: big.NewInt(time.Now().UnixNano()), Subject: pkix.Name{CommonName: "core"},
		NotBefore: time.Now().Add(-time.Hour), NotAfter: time.Now().Add(24 * time.Hour), IPAddresses: []net.IP{net.ParseIP("127.0.0.1")},
		KeyUsage: x509.KeyUsageDigitalSignature, ExtKeyUsage: []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth}}
	der, err := x509.CreateCertificate(rand.Reader, tpl, ca.cert, &key.PublicKey, ca.key)
	if err != nil {
		t.Fatal(err)
	}
	return tls.Certificate{Certificate: [][]byte{der, ca.cert.Raw}, PrivateKey: key}
}

// fakeNode is one node of the pair.
type fakeNode struct {
	name string
	ca   *fakeCA // the CA its certificate chains to
	srv  *httptest.Server
	// manifest and rev are its replica of the DNS manifest.
	manifest map[string]any
	rev      int64
	down     bool
}

func (n *fakeNode) base() string { return n.srv.URL }

// fakePair is an EasyOpen5GS high-availability pair as feat/ha serves it:
// each node with its own CA; only the active node serves the link API
// (the standby answers 503 ha.standby, except GET /ha/role); the link
// manifest (GET /link/manifest, and the pairing's answer) lists both
// nodes in api_nodes. The pair shares the link (its tokens).
type fakePair struct {
	t *testing.T

	mu       sync.Mutex
	instance string
	code     string
	tokens   map[string]bool
	nodes    map[string]*fakeNode
	active   string
	changed  chan struct{}
	// vouch is the CA the pair states for a node (default: its own).
	vouch map[string]string
	// dnsNodes also lists api_nodes in GET /link/dns.
	dnsNodes bool
	// peerKnown: the active node lists its peer (it read its record).
	peerKnown bool
	// polling counts the long polls waiting on each node; tokenCalls the
	// calls with a token each node's handler saw.
	polling    map[string]int
	tokenCalls map[string]int
}

func newFakePair(t *testing.T, fixture string) *fakePair {
	t.Helper()
	raw, err := os.ReadFile("../telecom/testdata/" + fixture)
	if err != nil {
		t.Fatal(err)
	}
	p := &fakePair{t: t, code: "K7QF-9MZD-2WXC-HT4N-PV8R-6JLA", tokens: map[string]bool{}, nodes: map[string]*fakeNode{},
		active: "a", changed: make(chan struct{}), vouch: map[string]string{}, peerKnown: true,
		polling: map[string]int{}, tokenCalls: map[string]int{}}
	for _, name := range []string{"a", "b"} {
		var m map[string]any
		if err := json.Unmarshal(raw, &m); err != nil {
			t.Fatal(err)
		}
		p.instance = m["instance_id"].(string)
		n := &fakeNode{name: name, ca: newFakeCA(t, "EasyOpen5GS appliance CA "+name), manifest: m, rev: 3}
		n.srv = httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { p.serve(n, w, r) }))
		n.srv.TLS = &tls.Config{Certificates: []tls.Certificate{n.ca.serverCert(t)}}
		n.srv.StartTLS()
		t.Cleanup(n.srv.Close)
		p.nodes[name] = n
	}
	return p
}

func (p *fakePair) link() string {
	a := p.nodes["a"]
	pin, _ := Pin([]byte(a.ca.pem))
	u, _ := url.Parse(a.base())
	return "eo5glink://" + u.Host + "?v=1&code=" + p.code + "&pin=" + pin + "&exp=" + time.Now().Add(15*time.Minute).UTC().Format(time.RFC3339) + "&kind=easydns"
}

// apiNodes is the pair's api_nodes (locked).
func (p *fakePair) apiNodes() []map[string]any {
	var out []map[string]any
	for _, name := range []string{"a", "b"} {
		if name != p.active && !p.peerKnown {
			continue
		}
		n := p.nodes[name]
		ca := n.ca.pem
		if v, ok := p.vouch[name]; ok {
			ca = v
		}
		role := "standby"
		if name == p.active {
			role = "active"
		}
		out = append(out, map[string]any{"node": name, "hostname": "core-" + name, "url": n.base(), "ca_pem": ca, "role": role})
	}
	return out
}

func (n *fakeNode) etag() string {
	b, _ := json.Marshal(n.manifest["zones"])
	c, _ := json.Marshal(n.manifest["client_addresses"])
	return fmt.Sprintf(`"d%d-%08x"`, n.rev, crc32.ChecksumIEEE(append(b, c...)))
}

// edit changes a node's replica (rev: its new revision) and wakes the
// long polls.
func (p *fakePair) edit(node string, rev int64, f func(m map[string]any)) {
	p.mu.Lock()
	n := p.nodes[node]
	if f != nil {
		f(n.manifest)
	}
	n.rev = rev
	close(p.changed)
	p.changed = make(chan struct{})
	p.mu.Unlock()
}

// switchover makes node the active one: the old active's API restarts
// (its connections, long polls included, are cut).
func (p *fakePair) switchover(node string) {
	p.mu.Lock()
	old := p.nodes[p.active]
	p.active = node
	close(p.changed)
	p.changed = make(chan struct{})
	p.mu.Unlock()
	old.srv.CloseClientConnections()
}

func (p *fakePair) serve(n *fakeNode, w http.ResponseWriter, r *http.Request) {
	p.mu.Lock()
	down, active := n.down, p.active == n.name
	p.mu.Unlock()
	if down {
		if hj, ok := w.(http.Hijacker); ok {
			if conn, _, err := hj.Hijack(); err == nil {
				_ = conn.Close()
				return
			}
		}
		return
	}
	path := strings.TrimPrefix(r.URL.Path, "/api/v1")
	if path == "/ha/role" && r.Method == http.MethodGet {
		if r.Header.Get("Authorization") != "" {
			p.t.Errorf("the link token was sent to GET /ha/role")
		}
		role := "standby"
		if active {
			role = "active"
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"paired": true, "node": n.name, "role": role, "term": 1})
		return
	}
	if !active {
		problemJSON(w, http.StatusServiceUnavailable, "ha.standby", "this node is the standby of a high-availability pair: use the active node", "")
		return
	}
	switch {
	case path == "/link/hello" && r.Method == http.MethodGet:
		pin, _ := Pin([]byte(n.ca.pem))
		_ = json.NewEncoder(w).Encode(map[string]any{"product": "EasyOpen5GS", "instance_id": p.instance, "link_api": []int{1},
			"pairing_open": true, "linked_kinds": []string{}, "tls": map[string]any{"mode": "appliance_ca", "ca_pem": n.ca.pem, "pin": pin}})
		return
	case path == "/link/pair" && r.Method == http.MethodPost:
		var in struct {
			Code string `json:"code"`
		}
		_ = json.NewDecoder(r.Body).Decode(&in)
		p.mu.Lock()
		defer p.mu.Unlock()
		if in.Code != p.code {
			problemJSON(w, 401, "link.code_invalid", "the pairing code is wrong", "")
			return
		}
		p.code = "spent"
		tok := fmt.Sprintf("eo5g_ha_%d", len(p.tokens)+1)
		p.tokens[tok] = true
		w.WriteHeader(http.StatusCreated)
		_ = json.NewEncoder(w).Encode(map[string]any{"link_id": "lnk_ha", "token": tok, "scopes": []string{"link.peer", "dns.read"},
			"allowed_sources": []string{"127.0.0.1/32"}, "core_manifest": map[string]any{"instance_id": p.instance,
				"product": map[string]any{"name": "EasyOpen5GS", "version": "1.1.0"}, "api_nodes": p.apiNodes()}})
		return
	}
	tok := strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer ")
	p.mu.Lock()
	ok := p.tokens[tok]
	p.tokenCalls[n.name]++
	p.mu.Unlock()
	if !ok {
		problemJSON(w, 401, "unauthorized", "unknown token", "")
		return
	}
	switch {
	case path == "/link/heartbeat" && r.Method == http.MethodPost, path == "/link/status" && r.Method == http.MethodGet:
		p.mu.Lock()
		out := map[string]any{"link_state": "linked", "link_id": "lnk_ha", "peer_kind": "easydns", "dns_revision": n.rev, "dns_etag": n.etag(),
			"server_time": time.Now().UTC()}
		p.mu.Unlock()
		_ = json.NewEncoder(w).Encode(out)
	case path == "/link/manifest" && r.Method == http.MethodGet:
		p.mu.Lock()
		body, _ := json.Marshal(map[string]any{"instance_id": p.instance, "product": map[string]any{"name": "EasyOpen5GS", "version": "1.1.0"},
			"api_nodes": p.apiNodes()})
		p.mu.Unlock()
		etag := fmt.Sprintf(`"m-%08x"`, crc32.ChecksumIEEE(body))
		w.Header().Set("ETag", etag)
		if r.Header.Get("If-None-Match") == etag {
			w.WriteHeader(http.StatusNotModified)
			return
		}
		_, _ = w.Write(body)
	case path == "/link/dns" && r.Method == http.MethodGet:
		inm, wait := r.Header.Get("If-None-Match"), r.URL.Query().Get("wait")
		p.mu.Lock()
		cur, ch := n.etag(), p.changed
		p.mu.Unlock()
		if inm == cur && wait != "" && wait != "0" {
			var secs int
			_, _ = fmt.Sscanf(wait, "%d", &secs)
			p.mu.Lock()
			p.polling[n.name]++
			p.mu.Unlock()
			select {
			case <-ch:
			case <-time.After(time.Duration(secs) * time.Second):
			case <-r.Context().Done():
			}
			p.mu.Lock()
			p.polling[n.name]--
			p.mu.Unlock()
			if r.Context().Err() != nil {
				return
			}
		}
		p.mu.Lock()
		if p.active != n.name {
			// It lost the active role while the poll waited: its API
			// restarts (the connection is cut).
			p.mu.Unlock()
			if hj, ok := w.(http.Hijacker); ok {
				if conn, _, err := hj.Hijack(); err == nil {
					_ = conn.Close()
				}
			}
			return
		}
		cur = n.etag()
		n.manifest["revision"] = n.rev
		m := map[string]any{}
		for k, v := range n.manifest {
			m[k] = v
		}
		if p.dnsNodes {
			m["api_nodes"] = p.apiNodes()
		}
		body, _ := json.Marshal(m)
		p.mu.Unlock()
		w.Header().Set("ETag", cur)
		if inm == cur {
			w.WriteHeader(http.StatusNotModified)
			return
		}
		_, _ = w.Write(body)
	default:
		http.NotFound(w, r)
	}
}

// setClients sets a replica's client addresses (the node's own address
// first).
func setClients(m map[string]any, mgmt string) {
	cs := m["client_addresses"].([]any)
	out := []any{mgmt}
	for _, c := range cs[1:] {
		out = append(out, c)
	}
	m["client_addresses"] = out
}

func (p *fakePair) get(f func() int) int { p.mu.Lock(); defer p.mu.Unlock(); return f() }
