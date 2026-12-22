package hapeer

import (
	"bytes"
	"context"
	"crypto/tls"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/netip"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/Easy5GCore/EasyCore-HA/hanode"

	"github.com/Easy5GCore/EasyDNS/internal/haendpoint"
	_ "github.com/Easy5GCore/EasyDNS/internal/haprod" // the HA module's EasyDNS names
)

// Client is the active node's side of the standby render: it reaches the
// peer's API over the pair link.
type Client struct {
	// Node reads this node's identity (node.yaml); nil: hanode.Load of
	// hanode.Path.
	Node func() (hanode.Node, error)
	// Port is the API's port (http.listen), the same on both nodes.
	Port int
	// Key returns the pair's endpoint key (the agent's HAEndpointKey).
	Key func(ctx context.Context) ([]byte, error)
	// Token returns the render token (the agent's HAStandbyRenderToken).
	Token func(ctx context.Context) (string, error)
	// Fetch reads and checks the peer's endpoint record (tests replace
	// it); nil: haendpoint.Fetch.
	Fetch func(ctx context.Context, base, node string, key []byte) (haendpoint.Record, error)
	// Wait bounds a render request (the standby waits up to 180 s);
	// 0: 200 s.
	Wait time.Duration

	mu  sync.Mutex
	rec *haendpoint.Record
	at  string // the base the record was read at
}

// ErrNotPaired: this node has no peer.
var ErrNotPaired = errors.New("this node is not part of a high-availability pair")

// Render asks the standby to render req and waits for its report. pending
// is true when the standby did not finish in time (202): the report is
// what it had then (its id may be an earlier request's).
func (c *Client) Render(ctx context.Context, req RenderRequest) (st *RenderStatus, pending bool, err error) {
	if err := req.Validate(); err != nil {
		return nil, false, err
	}
	body, err := json.Marshal(req)
	if err != nil {
		return nil, false, err
	}
	wait := c.Wait
	if wait <= 0 {
		wait = 200 * time.Second
	}
	ctx, cancel := context.WithTimeout(ctx, wait)
	defer cancel()
	st, code, err := c.do(ctx, http.MethodPost, body)
	if err != nil {
		return nil, false, err
	}
	return st, code == http.StatusAccepted, nil
}

// LastRender reads the standby's last report.
func (c *Client) LastRender(ctx context.Context) (*RenderStatus, error) {
	ctx, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()
	st, _, err := c.do(ctx, http.MethodGet, nil)
	return st, err
}

// peer is the peer's id and API base over the pair link.
func (c *Client) peer() (base, id string, err error) {
	load := c.Node
	if load == nil {
		load = func() (hanode.Node, error) { return hanode.Load(hanode.Path) }
	}
	n, err := load()
	if errors.Is(err, hanode.ErrNotPaired) {
		return "", "", ErrNotPaired
	}
	if err != nil {
		return "", "", err
	}
	if !n.Peer.Link.IsValid() || n.Peer.ID == "" {
		return "", "", errors.New("node.yaml names no peer link address")
	}
	if c.Port <= 0 || c.Port > 65535 {
		return "", "", fmt.Errorf("the API port %d is not valid", c.Port)
	}
	return "https://" + net.JoinHostPort(n.Peer.Link.String(), strconv.Itoa(c.Port)), string(n.Peer.ID), nil
}

// record returns the peer's verified endpoint record, read at base once and
// again when fresh is set (its certificate stopped chaining).
func (c *Client) record(ctx context.Context, base, node string, fresh bool) (haendpoint.Record, error) {
	c.mu.Lock()
	if !fresh && c.rec != nil && c.at == base && c.rec.Node == node {
		r := *c.rec
		c.mu.Unlock()
		return r, nil
	}
	c.mu.Unlock()
	if c.Key == nil {
		return haendpoint.Record{}, errors.New("no endpoint key")
	}
	key, err := c.Key(ctx)
	if err != nil {
		return haendpoint.Record{}, fmt.Errorf("the endpoint key: %w", err)
	}
	fetch := c.Fetch
	if fetch == nil {
		fetch = haendpoint.Fetch
	}
	r, err := fetch(ctx, base, node, key)
	if err != nil {
		return haendpoint.Record{}, fmt.Errorf("the peer's endpoint record over the pair link: %w", err)
	}
	c.mu.Lock()
	c.rec, c.at = &r, base
	c.mu.Unlock()
	return r, nil
}

// errPin marks a connection whose certificate does not chain to the CA the
// peer's record vouches for.
var errPin = errors.New("the peer's certificate does not chain to the CA its endpoint record vouches for")

// do sends one request, pinned to the record's CA; a certificate that no
// longer chains reads the record again once (the peer renewed its CA).
func (c *Client) do(ctx context.Context, method string, body []byte) (*RenderStatus, int, error) {
	base, node, err := c.peer()
	if err != nil {
		return nil, 0, err
	}
	if c.Token == nil {
		return nil, 0, errors.New("no render token")
	}
	tok, err := c.Token(ctx)
	if err != nil {
		return nil, 0, fmt.Errorf("the render token: %w", err)
	}
	for attempt := 0; ; attempt++ {
		rec, err := c.record(ctx, base, node, attempt > 0)
		if err != nil {
			return nil, 0, err
		}
		st, code, err := send(ctx, rec, base, method, body, tok)
		if errors.Is(err, errPin) && attempt == 0 {
			continue
		}
		return st, code, err
	}
}

// send makes the request over a connection whose certificate chains to
// rec's CA (the host name is not checked: the record binds the node, and
// the pair link address is node.yaml's).
func send(ctx context.Context, rec haendpoint.Record, base, method string, body []byte, tok string) (*RenderStatus, int, error) {
	var pinned atomic.Bool // set when the certificate did not chain
	tr := &http.Transport{
		TLSClientConfig: &tls.Config{MinVersion: tls.VersionTLS12, InsecureSkipVerify: true, //nolint:gosec // VerifyConnection pins the record's CA
			VerifyConnection: func(cs tls.ConnectionState) error {
				if err := haendpoint.Chains(rec, cs.PeerCertificates); err != nil {
					pinned.Store(true)
					return fmt.Errorf("%w: %v", errPin, err)
				}
				return nil
			}},
	}
	hc := &http.Client{Transport: tr}
	defer hc.CloseIdleConnections()
	var rd io.Reader
	if body != nil {
		rd = bytes.NewReader(body)
	}
	req, err := http.NewRequestWithContext(ctx, method, base+PathRender, rd)
	if err != nil {
		return nil, 0, err
	}
	req.Header.Set("Authorization", "Bearer "+tok)
	req.Header.Set("Accept", "application/json")
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	resp, err := hc.Do(req)
	if err != nil {
		if pinned.Load() {
			return nil, 0, errPin
		}
		return nil, 0, err
	}
	defer resp.Body.Close()
	raw, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if err != nil {
		return nil, 0, err
	}
	if resp.StatusCode != http.StatusOK && resp.StatusCode != http.StatusAccepted {
		return nil, resp.StatusCode, fmt.Errorf("the standby answered HTTP %d: %s", resp.StatusCode, problemText(raw))
	}
	var st RenderStatus
	if err := json.Unmarshal(raw, &st); err != nil {
		return nil, resp.StatusCode, fmt.Errorf("the standby's render report: %w", err)
	}
	if st.Zones == nil {
		st.Zones = []ZoneSerial{}
	}
	if st.Lines == nil {
		st.Lines = []string{}
	}
	return &st, resp.StatusCode, nil
}

// problemText is a problem answer's code and detail (or the start of the
// body).
func problemText(raw []byte) string {
	var p struct {
		Code   string `json:"code"`
		Detail string `json:"detail"`
	}
	if json.Unmarshal(raw, &p) == nil && (p.Code != "" || p.Detail != "") {
		return strings.TrimSpace(p.Code + " " + p.Detail)
	}
	s := strings.TrimSpace(string(raw))
	if len(s) > 200 {
		s = s[:200]
	}
	return s
}

// LinkPeer reports whether a connection came over the pair link from the
// peer: it arrived on this node's link address (local) from the peer's
// (remote). Both are host:port or bare addresses.
func LinkPeer(n hanode.Node, local, remote string) bool {
	l, okL := hostAddr(local)
	r, okR := hostAddr(remote)
	return okL && okR && n.Link.IsValid() && n.Peer.Link.IsValid() && l == n.Link && r == n.Peer.Link
}

func hostAddr(s string) (netip.Addr, bool) {
	if h, _, err := net.SplitHostPort(s); err == nil {
		s = h
	}
	a, err := netip.ParseAddr(s)
	if err != nil {
		return netip.Addr{}, false
	}
	return a.Unmap(), true
}
