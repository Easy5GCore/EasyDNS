package hapeer

import (
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/hex"
	"encoding/json"
	"encoding/pem"
	"errors"
	"math/big"
	"net"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/Easy5GCore/EasyCore-HA/hanode"

	"github.com/Easy5GCore/EasyDNS/internal/haendpoint"
)

var pairKey = []byte("0123456789abcdef0123456789abcdef")

func TestDeriveToken(t *testing.T) {
	a, b := DeriveToken(pairKey), DeriveToken(pairKey)
	if a != b || len(a) != 64 {
		t.Fatalf("token %q %q", a, b)
	}
	if a == DeriveToken([]byte("another pair key, 32 bytes long!")) {
		t.Error("two pair keys, one token")
	}
	// Not the endpoint key: the uses are separate.
	if a == hex.EncodeToString(haendpoint.DeriveKey(pairKey)) {
		t.Error("the render token is the endpoint key")
	}
}

func TestRequestValidate(t *testing.T) {
	for _, r := range []RenderRequest{
		{ID: "r1"}, {ID: "2026-12-22.a_b", GTID: "0-1-42"}, {ID: "x", GTID: "0-1-42,1-2-7"},
	} {
		if err := r.Validate(); err != nil {
			t.Errorf("%+v: %v", r, err)
		}
	}
	for _, r := range []RenderRequest{
		{}, {ID: "a b"}, {ID: strings.Repeat("a", 65)}, {ID: "x", GTID: "0-1"}, {ID: "x", GTID: "0-1-2; DROP"},
	} {
		if err := r.Validate(); err == nil {
			t.Errorf("%+v: accepted", r)
		}
	}
}

func TestFiles(t *testing.T) {
	dir := t.TempDir()
	req, st := filepath.Join(dir, "render-request.json"), filepath.Join(dir, "render-status.json")
	if _, ok, err := ReadRequest(req); ok || err != nil {
		t.Fatalf("no request: %v %v", ok, err)
	}
	if err := WriteRequest(req, RenderRequest{ID: "r1", GTID: "0-1-5", Version: 7}); err != nil {
		t.Fatal(err)
	}
	if fi, err := os.Stat(req); err != nil || fi.Mode().Perm() != 0o640 {
		t.Fatalf("mode %v %v", fi.Mode(), err)
	}
	if r, ok, err := ReadRequest(req); !ok || err != nil || r.ID != "r1" || r.GTID != "0-1-5" || r.Version != 7 {
		t.Fatalf("request %+v %v %v", r, ok, err)
	}
	// A newer request stays.
	if err := RemoveRequest(req, "r0"); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(req); err != nil {
		t.Fatal("removed another request")
	}
	if err := RemoveRequest(req, "r1"); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(req); !os.IsNotExist(err) {
		t.Fatal("the request is still there")
	}
	if err := WriteStatus(st, RenderStatus{ID: "r1", State: StateDone}); err != nil {
		t.Fatal(err)
	}
	s, ok, err := ReadStatus(st)
	if !ok || err != nil || !s.Final() || s.Zones == nil || s.Lines == nil {
		t.Fatalf("status %+v %v %v", s, ok, err)
	}
	b, _ := os.ReadFile(st)
	if !strings.Contains(string(b), `"zones": []`) || !strings.Contains(string(b), `"lines": []`) {
		t.Errorf("empty lists are not []: %s", b)
	}
}

func TestLinkPeer(t *testing.T) {
	n := hanode.Node{Link: netip.MustParseAddr("192.0.2.110"), Peer: hanode.Peer{Link: netip.MustParseAddr("192.0.2.111")}}
	for _, c := range []struct {
		local, remote string
		ok            bool
	}{
		{"192.0.2.110:8443", "192.0.2.111:40000", true},
		{"[::ffff:192.0.2.110]:8443", "[::ffff:192.0.2.111]:40000", true},
		{"198.51.100.10:8443", "192.0.2.111:40000", false}, // the management address
		{"192.0.2.110:8443", "192.0.2.99:40000", false},    // not the peer
		{"", "192.0.2.111:40000", false},
	} {
		if got := LinkPeer(n, c.local, c.remote); got != c.ok {
			t.Errorf("%s from %s: %v", c.local, c.remote, got)
		}
	}
	if LinkPeer(hanode.Node{}, "192.0.2.110:8443", "192.0.2.111:1") {
		t.Error("a single node accepted")
	}
}

// testCA is a CA and a server certificate it issued for 127.0.0.1.
type testCA struct {
	pem  string
	cert tls.Certificate
}

func newCA(t *testing.T, name string) testCA {
	t.Helper()
	caKey, _ := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	caTpl := &x509.Certificate{SerialNumber: big.NewInt(1), Subject: pkix.Name{CommonName: name},
		NotBefore: time.Now().Add(-time.Hour), NotAfter: time.Now().Add(time.Hour), IsCA: true, BasicConstraintsValid: true,
		KeyUsage: x509.KeyUsageCertSign}
	caDER, err := x509.CreateCertificate(rand.Reader, caTpl, caTpl, &caKey.PublicKey, caKey)
	if err != nil {
		t.Fatal(err)
	}
	ca, _ := x509.ParseCertificate(caDER)
	leafKey, _ := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	leafTpl := &x509.Certificate{SerialNumber: big.NewInt(2), Subject: pkix.Name{CommonName: name + "-leaf"},
		NotBefore: time.Now().Add(-time.Hour), NotAfter: time.Now().Add(time.Hour), IPAddresses: []net.IP{net.ParseIP("127.0.0.1")},
		ExtKeyUsage: []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth}, KeyUsage: x509.KeyUsageDigitalSignature}
	leafDER, err := x509.CreateCertificate(rand.Reader, leafTpl, ca, &leafKey.PublicKey, caKey)
	if err != nil {
		t.Fatal(err)
	}
	return testCA{pem: string(pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: caDER})),
		cert: tls.Certificate{Certificate: [][]byte{leafDER, caDER}, PrivateKey: leafKey}}
}

// standby is a fake standby API on 127.0.0.1: its endpoint record (signed
// with key, stating recordCA) and the render endpoint.
type standby struct {
	mu      sync.Mutex
	tokens  []string
	bodies  []RenderRequest
	status  int
	records int
}

func newStandby(t *testing.T, served, recordCA testCA, key []byte) (*standby, int) {
	t.Helper()
	sb := &standby{status: http.StatusOK}
	mux := http.NewServeMux()
	mux.HandleFunc("GET "+haendpoint.Path, func(w http.ResponseWriter, _ *http.Request) {
		sb.mu.Lock()
		sb.records++
		sb.mu.Unlock()
		r, _ := haendpoint.Sign(key, haendpoint.Record{Node: "b", URL: "https://198.51.100.11:8443", CAPEM: recordCA.pem})
		_ = json.NewEncoder(w).Encode(r)
	})
	mux.HandleFunc(PathRender, func(w http.ResponseWriter, r *http.Request) {
		sb.mu.Lock()
		defer sb.mu.Unlock()
		sb.tokens = append(sb.tokens, r.Header.Get("Authorization"))
		st := RenderStatus{ID: "last", State: StateDone, Zones: []ZoneSerial{{Zone: "example.net", Serial: 2026122201}}}
		if r.Method == http.MethodPost {
			var in RenderRequest
			_ = json.NewDecoder(r.Body).Decode(&in)
			sb.bodies = append(sb.bodies, in)
			st.ID, st.Version = in.ID, in.Version
		}
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(sb.status)
		_ = json.NewEncoder(w).Encode(st)
	})
	srv := httptest.NewUnstartedServer(mux)
	srv.TLS = &tls.Config{Certificates: []tls.Certificate{served.cert}}
	srv.StartTLS()
	t.Cleanup(srv.Close)
	_, port, _ := net.SplitHostPort(srv.Listener.Addr().String())
	p, _ := strconv.Atoi(port)
	return sb, p
}

func client(port int, key []byte) *Client {
	return &Client{
		Node: func() (hanode.Node, error) {
			return hanode.Node{ID: "a", Link: netip.MustParseAddr("127.0.0.2"),
				Peer: hanode.Peer{ID: "b", Link: netip.MustParseAddr("127.0.0.1")}}, nil
		},
		Port:  port,
		Key:   func(context.Context) ([]byte, error) { return key, nil },
		Token: func(context.Context) (string, error) { return DeriveToken(pairKey), nil },
	}
}

func TestClientRender(t *testing.T) {
	ca := newCA(t, "node b")
	key := haendpoint.DeriveKey(pairKey)
	sb, port := newStandby(t, ca, ca, key)
	c := client(port, key)
	st, pending, err := c.Render(context.Background(), RenderRequest{ID: "r1", GTID: "0-1-9", Version: 4})
	if err != nil || pending || st.ID != "r1" || st.Version != 4 || len(st.Zones) != 1 {
		t.Fatalf("render %+v %v %v", st, pending, err)
	}
	if sb.tokens[0] != "Bearer "+DeriveToken(pairKey) || sb.bodies[0].GTID != "0-1-9" {
		t.Errorf("token %q body %+v", sb.tokens[0], sb.bodies[0])
	}
	// The record is read once and kept.
	if _, err := c.LastRender(context.Background()); err != nil {
		t.Fatal(err)
	}
	if sb.records != 1 {
		t.Errorf("records read %d", sb.records)
	}
	// 202: the standby did not finish in time.
	sb.status = http.StatusAccepted
	if _, pending, err := c.Render(context.Background(), RenderRequest{ID: "r2"}); err != nil || !pending {
		t.Errorf("202: %v %v", pending, err)
	}
	sb.status = http.StatusUnauthorized
	if _, _, err := c.Render(context.Background(), RenderRequest{ID: "r3"}); err == nil {
		t.Error("401 accepted")
	}
	if _, _, err := c.Render(context.Background(), RenderRequest{ID: "bad id"}); err == nil {
		t.Error("an invalid request was sent")
	}
}

// A standby whose certificate does not chain to the CA its record vouches
// for is refused (the record is read again once), and so is a record whose
// MAC does not check.
func TestClientPins(t *testing.T) {
	key := haendpoint.DeriveKey(pairKey)
	served, other := newCA(t, "intruder"), newCA(t, "node b")
	sb, port := newStandby(t, served, other, key)
	if _, _, err := client(port, key).Render(context.Background(), RenderRequest{ID: "r1"}); err == nil {
		t.Fatal("an unpinned certificate was accepted")
	}
	if len(sb.tokens) != 0 {
		t.Error("the token was sent to an unpinned server")
	}
	ca := newCA(t, "node b")
	sb, port = newStandby(t, ca, ca, haendpoint.DeriveKey([]byte("not the pair key, 32 bytes long!")))
	_, _, err := client(port, key).Render(context.Background(), RenderRequest{ID: "r1"})
	if err == nil || !errors.Is(err, haendpoint.ErrMAC) && !strings.Contains(err.Error(), "MAC") {
		t.Fatalf("a record with a wrong MAC: %v", err)
	}
	if len(sb.tokens) != 0 {
		t.Error("the token was sent after a wrong MAC")
	}
}

func TestClientNotPaired(t *testing.T) {
	c := &Client{Node: func() (hanode.Node, error) { return hanode.Node{}, hanode.ErrNotPaired }, Port: 8443,
		Token: func(context.Context) (string, error) { return "t", nil }}
	if _, _, err := c.Render(context.Background(), RenderRequest{ID: "r1"}); !errors.Is(err, ErrNotPaired) {
		t.Fatalf("%v", err)
	}
}
