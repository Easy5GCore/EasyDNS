package sources

import (
	"bytes"
	"context"
	"crypto/sha256"
	"crypto/tls"
	"crypto/x509"
	"encoding/base64"
	"encoding/json"
	"encoding/pem"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/Easy5GCore/EasyDNS/internal/cluster"
)

// The link client: EasyDNS is always the client of an appliance's link
// (/api/v1/link/*), as EasyIMS is to the core. Every call after the
// public hello goes over TLS verified against the appliance CA pinned at
// pairing, with the link token; the token never reaches a log, an audit
// entry or an API answer.

// PairingLink is a parsed eo5glink:// pairing link.
type PairingLink struct {
	Host string // host[:port]
	Code string
	Pin  string // sha256:<base64url of the CA's DER digest>
	Exp  time.Time
	// Kind is the peer kind the code pairs (easydns for EasyDNS; ""
	// means an EasyIMS link).
	Kind string
}

// ErrPairingLink means the pasted text is not a usable pairing link.
var ErrPairingLink = errors.New("not a pairing link")

// PeerKind is EasyDNS's peer kind on the appliances' links.
const PeerKind = "easydns"

// ParsePairingLink reads eo5glink://host:port?v=1&code=…&pin=sha256:…&exp=…&kind=easydns.
func ParsePairingLink(s string) (*PairingLink, error) {
	s = strings.TrimSpace(s)
	u, err := url.Parse(s)
	if err != nil || u.Scheme != "eo5glink" || u.Host == "" {
		return nil, fmt.Errorf("%w: it must start with eo5glink://", ErrPairingLink)
	}
	q := u.Query()
	if v := q.Get("v"); v != "" && v != "1" {
		return nil, fmt.Errorf("%w: link version %s is not supported (1)", ErrPairingLink, v)
	}
	p := &PairingLink{Host: u.Host, Code: q.Get("code"), Pin: q.Get("pin"), Kind: q.Get("kind")}
	if p.Code == "" {
		return nil, fmt.Errorf("%w: the code is missing", ErrPairingLink)
	}
	if !strings.HasPrefix(p.Pin, "sha256:") || len(p.Pin) < 20 {
		return nil, fmt.Errorf("%w: the CA pin is missing", ErrPairingLink)
	}
	if e := q.Get("exp"); e != "" {
		t, err := time.Parse(time.RFC3339, e)
		if err != nil {
			return nil, fmt.Errorf("%w: the expiry is not a time", ErrPairingLink)
		}
		p.Exp = t
	}
	switch p.Kind {
	case PeerKind:
	case "", "easyims":
		return nil, fmt.Errorf("%w: this pairing link is for EasyIMS; on EasyOpen5GS make one for EasyDNS (IMS & voice → Pair → EasyDNS)", ErrPairingLink)
	default:
		return nil, fmt.Errorf("%w: this pairing link is for %s, not EasyDNS", ErrPairingLink, p.Kind)
	}
	return p, nil
}

// Pin computes a CA's pin: sha256: + base64url of the SHA-256 of its DER.
func Pin(caPEM []byte) (string, error) {
	blk, _ := pem.Decode(caPEM)
	if blk == nil {
		return "", errors.New("no CA certificate")
	}
	if _, err := x509.ParseCertificate(blk.Bytes); err != nil {
		return "", err
	}
	h := sha256.Sum256(blk.Bytes)
	return "sha256:" + base64.RawURLEncoding.EncodeToString(h[:]), nil
}

// Error is a problem answer of the appliance.
type Error struct {
	Status     int
	Code       string // the appliance's stable code, e.g. link.token_revoked
	Detail     string
	RetryAfter time.Duration
	LinkState  string
}

func (e *Error) Error() string {
	if e.Code != "" {
		return fmt.Sprintf("the appliance answered %d %s: %s", e.Status, e.Code, e.Detail)
	}
	return fmt.Sprintf("the appliance answered %d: %s", e.Status, e.Detail)
}

// Code returns the appliance's problem code in err, or "".
func Code(err error) string {
	var e *Error
	if errors.As(err, &e) {
		return e.Code
	}
	return ""
}

// TrustError reports a certificate that doesn't verify against the pinned
// CA.
func TrustError(err error) bool {
	var ue x509.UnknownAuthorityError
	var he x509.HostnameError
	var ce x509.CertificateInvalidError
	var ve *tls.CertificateVerificationError
	return errors.As(err, &ue) || errors.As(err, &he) || errors.As(err, &ce) || errors.As(err, &ve)
}

// Client talks to one appliance: to the first of its endpoints that
// takes the call. Token is empty for the public calls.
type Client struct {
	// Endpoints are the appliance's nodes in the order to try them (the
	// node that answered last first). Only the active node of a
	// high-availability pair serves the link API: a node that answers 503
	// ha.standby, or that can't be reached or verified before the request
	// is sent, hands the call to the next one; a GET whose connection
	// broke (a long poll cut by the node's role change) is repeated on the
	// next one.
	Endpoints []Endpoint
	Token     string
	// Sleep waits between retries (tests replace it).
	Sleep func(time.Duration)
	// Tried is what each node did in the last call; Answered the key of
	// the node that took it.
	Tried    []Attempt
	Answered string
}

// Endpoint is one node a call can go to, with an HTTP client that trusts
// only that node's CA.
type Endpoint struct {
	Key  string
	Base string // https://host:port
	HTTP *http.Client
}

// Attempt is what one node did in a call: Answered when an HTTP answer
// came back (its certificate verified), with Err when it was an error.
type Attempt struct {
	Key      string
	Answered bool
	Err      error
}

// single is a client of one address.
func single(base string, hc *http.Client) *Client {
	return &Client{Endpoints: []Endpoint{{Key: pairedKey, Base: base, HTTP: hc}}}
}

// IsStandby reports a node that is the standby of its pair.
func IsStandby(err error) bool { return Code(err) == "ha.standby" }

// notSent reports a failure before the request went out: the connection
// or the TLS handshake failed (also a certificate the node's pin refuses),
// so no node acted on it.
func notSent(err error) bool {
	var op *net.OpError
	if errors.As(err, &op) && op.Op == "dial" {
		return true
	}
	return TrustError(err)
}

// NodeError is one node's failure in a call that tried several.
type NodeError struct {
	Node string
	Err  error
}

func (e NodeError) Error() string { return "node " + e.Node + ": " + e.Err.Error() }
func (e NodeError) Unwrap() error { return e.Err }

// NodeErrors are the failures of every node a call tried.
type NodeErrors []NodeError

func (e NodeErrors) Error() string {
	parts := make([]string, len(e))
	for i, x := range e {
		parts[i] = x.Error()
	}
	return strings.Join(parts, "; ")
}

func (e NodeErrors) Unwrap() []error {
	out := make([]error, len(e))
	for i, x := range e {
		out[i] = x.Err
	}
	return out
}

const (
	maxRetries = 2
	maxWait    = 30 * time.Second
)

// PinnedHTTP returns an HTTP client that trusts only caPEM (with the
// usual host name checks). Long polls set their own deadline.
func PinnedHTTP(caPEM []byte) (*http.Client, error) {
	pool := x509.NewCertPool()
	if !pool.AppendCertsFromPEM(caPEM) {
		return nil, errors.New("the appliance's CA certificate is unreadable")
	}
	return &http.Client{Timeout: 90 * time.Second, Transport: &http.Transport{
		TLSClientConfig: &tls.Config{RootCAs: pool, MinVersion: tls.VersionTLS12}, IdleConnTimeout: 2 * time.Minute}}, nil
}

type answer struct {
	status int
	header http.Header
	body   []byte
}

// send makes a request, following a pair's active node (see Client).
// Errors are *Error for problem answers (any status but 2xx and 304),
// NodeErrors when more than one node was tried.
func (c *Client) send(ctx context.Context, method, path string, in any, hdr map[string]string) (*answer, error) {
	c.Tried, c.Answered = nil, ""
	var errs NodeErrors
	for i, ep := range c.Endpoints {
		a, err := c.sendAt(ctx, ep, method, path, in, hdr)
		var he *Error
		answered := err == nil || errors.As(err, &he)
		c.Tried = append(c.Tried, Attempt{Key: ep.Key, Answered: answered, Err: err})
		if err == nil {
			c.Answered = ep.Key
			return a, nil
		}
		// A GET that broke in transport is safe to repeat on another node.
		retry := ctx.Err() == nil && (IsStandby(err) || notSent(err) || (!answered && method == http.MethodGet))
		errs = append(errs, NodeError{Node: ep.Key, Err: err})
		if !retry || i == len(c.Endpoints)-1 {
			if len(errs) == 1 {
				return nil, err
			}
			return nil, errs
		}
	}
	return nil, errors.New("no address to reach the appliance at")
}

// sendAt makes one request to one node; a 503 with Retry-After (not a
// standby's) is retried there.
func (c *Client) sendAt(ctx context.Context, ep Endpoint, method, path string, in any, hdr map[string]string) (*answer, error) {
	var body []byte
	if in != nil {
		b, err := json.Marshal(in)
		if err != nil {
			return nil, err
		}
		body = b
	}
	sleep := c.Sleep
	if sleep == nil {
		sleep = time.Sleep
	}
	for attempt := 0; ; attempt++ {
		req, err := http.NewRequestWithContext(ctx, method, strings.TrimSuffix(ep.Base, "/")+"/api/v1"+path, bytes.NewReader(body))
		if err != nil {
			return nil, err
		}
		req.Header.Set("Accept", "application/json")
		if body != nil {
			req.Header.Set("Content-Type", "application/json")
		}
		if c.Token != "" {
			req.Header.Set("Authorization", "Bearer "+c.Token)
		}
		for k, v := range hdr {
			req.Header.Set(k, v)
		}
		resp, err := ep.HTTP.Do(req)
		if err != nil {
			return nil, scrubErr(err, c.Token)
		}
		raw, rerr := io.ReadAll(io.LimitReader(resp.Body, 32<<20))
		_ = resp.Body.Close()
		if rerr != nil {
			return nil, scrubErr(rerr, c.Token)
		}
		if (resp.StatusCode >= 200 && resp.StatusCode < 300) || resp.StatusCode == http.StatusNotModified {
			return &answer{status: resp.StatusCode, header: resp.Header, body: raw}, nil
		}
		e := &Error{Status: resp.StatusCode, Detail: http.StatusText(resp.StatusCode)}
		var p struct {
			Code      string `json:"code"`
			Detail    string `json:"detail"`
			LinkState string `json:"link_state"`
			Retry     int    `json:"retry_after"`
		}
		if json.Unmarshal(raw, &p) == nil {
			e.Code, e.LinkState = p.Code, p.LinkState
			if p.Detail != "" {
				e.Detail = p.Detail
			}
			if p.Retry > 0 {
				e.RetryAfter = time.Duration(p.Retry) * time.Second
			}
		}
		if h := resp.Header.Get("Retry-After"); h != "" {
			if n, err := strconv.Atoi(h); err == nil && n > 0 {
				e.RetryAfter = time.Duration(n) * time.Second
			}
		}
		if resp.StatusCode == http.StatusServiceUnavailable && e.Code != "ha.standby" && e.RetryAfter > 0 && attempt < maxRetries {
			sleep(min(e.RetryAfter, maxWait))
			continue
		}
		return nil, e
	}
}

func (c *Client) do(ctx context.Context, method, path string, in, out any) error {
	a, err := c.send(ctx, method, path, in, nil)
	if err != nil {
		return err
	}
	if out == nil || len(a.body) == 0 {
		return nil
	}
	return json.Unmarshal(a.body, out)
}

// scrubErr keeps the token out of transport errors.
func scrubErr(err error, token string) error {
	if token != "" && strings.Contains(err.Error(), token) {
		return errors.New(strings.ReplaceAll(err.Error(), token, "***"))
	}
	return err
}

// Hello is GET /link/hello.
type Hello struct {
	Product     string   `json:"product"`
	InstanceID  string   `json:"instance_id"`
	LinkAPI     []int    `json:"link_api"`
	PairingOpen bool     `json:"pairing_open"`
	LinkedKinds []string `json:"linked_kinds"`
	TLS         struct {
		Mode  string `json:"mode"`
		CAPEM string `json:"ca_pem"`
		Pin   string `json:"pin"`
	} `json:"tls"`
}

// HelloUnverified greets the appliance. It is the one call made without
// verifying the certificate: it only reads the public CA, whose digest the
// caller compares with the pairing link's pin before anything is sent.
func HelloUnverified(ctx context.Context, host string) (*Hello, error) {
	hc := &http.Client{Timeout: 15 * time.Second, Transport: &http.Transport{
		TLSClientConfig: &tls.Config{InsecureSkipVerify: true, MinVersion: tls.VersionTLS12}}} //nolint:gosec // the CA's pin is checked next
	c := single("https://"+host, hc)
	var h Hello
	if err := c.do(ctx, http.MethodGet, "/link/hello", nil, &h); err != nil {
		return nil, err
	}
	return &h, nil
}

// Peer describes EasyDNS to the appliance.
type Peer struct {
	Kind       string `json:"kind"`
	InstanceID string `json:"instance_id"`
	Name       string `json:"name"`
	UIURL      string `json:"ui_url"`
	Version    string `json:"version"`
	LinkAPI    []int  `json:"link_api"`
}

// PairResult is the part of POST /link/pair's answer EasyDNS keeps.
type PairResult struct {
	LinkID         string   `json:"link_id"`
	Token          string   `json:"token"`
	Scopes         []string `json:"scopes"`
	AllowedSources []string `json:"allowed_sources"`
	// CoreManifest is the core's link manifest (its product, and api_nodes
	// on a high-availability pair).
	CoreManifest json.RawMessage `json:"core_manifest"`
}

// CoreInfo is the part of the core's link manifest (GET /link/manifest,
// and the pairing's answer) EasyDNS reads; api_nodes is read from the raw
// manifest (see apiNodes).
type CoreInfo struct {
	InstanceID string `json:"instance_id"`
	Product    struct {
		Name    string `json:"name"`
		Version string `json:"version"`
	} `json:"product"`
}

// CoreManifest reads the core's link manifest (GET /link/manifest) for its
// api_nodes; etag (If-None-Match) answers 304 (nil raw) while it is
// current.
func (c *Client) CoreManifest(ctx context.Context, etag string) (raw json.RawMessage, newETag string, err error) {
	var hdr map[string]string
	if etag != "" {
		hdr = map[string]string{"If-None-Match": etag}
	}
	a, err := c.send(ctx, http.MethodGet, "/link/manifest", nil, hdr)
	if err != nil {
		return nil, "", err
	}
	if a.status == http.StatusNotModified {
		return nil, etag, nil
	}
	if !json.Valid(a.body) {
		return nil, "", errors.New("the core's link manifest is not JSON")
	}
	return json.RawMessage(a.body), a.header.Get("ETag"), nil
}

// HARole is GET /ha/role: a node's role in its pair (public; a single
// core answers paired=false, an older one 404).
type HARole struct {
	Paired bool   `json:"paired"`
	Node   string `json:"node"`
	Role   string `json:"role"`
}

// HARole asks the client's first node for its role, without the token.
func (c *Client) HARole(ctx context.Context) (*HARole, error) {
	cc := &Client{Endpoints: c.Endpoints[:1], Sleep: c.Sleep}
	var r HARole
	err := cc.do(ctx, http.MethodGet, "/ha/role", nil, &r)
	c.Tried, c.Answered = cc.Tried, cc.Answered
	if err != nil {
		return nil, err
	}
	return &r, nil
}

// Pair exchanges the code for the link token.
func (c *Client) Pair(ctx context.Context, code string, peer Peer) (*PairResult, error) {
	var r PairResult
	if err := c.do(ctx, http.MethodPost, "/link/pair", map[string]any{"code": code, "peer": peer}, &r); err != nil {
		return nil, err
	}
	return &r, nil
}

// SourceLinkStatus is the appliance's answer to a heartbeat (and GET
// /link/status).
type SourceLinkStatus struct {
	LinkState   string          `json:"link_state"`
	LinkID      string          `json:"link_id"`
	PeerKind    string          `json:"peer_kind"`
	DNSRevision *int64          `json:"dns_revision"`
	DNSETag     string          `json:"dns_etag"`
	ServerTime  time.Time       `json:"server_time"`
	CoreStatus  json.RawMessage `json:"core_status,omitempty"`
	Checks      json.RawMessage `json:"checks,omitempty"`
}

// Heartbeat is POST /link/heartbeat with EasyDNS's own summary.
func (c *Client) Heartbeat(ctx context.Context, status map[string]any, now time.Time) (*SourceLinkStatus, error) {
	var r SourceLinkStatus
	if err := c.do(ctx, http.MethodPost, "/link/heartbeat", map[string]any{"sent_at": now.UTC(), "status": status}, &r); err != nil {
		return nil, err
	}
	return &r, nil
}

// Status is GET /link/status.
func (c *Client) Status(ctx context.Context) (*SourceLinkStatus, error) {
	var r SourceLinkStatus
	if err := c.do(ctx, http.MethodGet, "/link/status", nil, &r); err != nil {
		return nil, err
	}
	return &r, nil
}

// RotateResult is a rotated link token.
type RotateResult struct {
	Token         string    `json:"token"`
	OldValidUntil time.Time `json:"old_valid_until"`
}

// Rotate is POST /link/token/rotate.
func (c *Client) Rotate(ctx context.Context) (*RotateResult, error) {
	var r RotateResult
	if err := c.do(ctx, http.MethodPost, "/link/token/rotate", nil, &r); err != nil {
		return nil, err
	}
	return &r, nil
}

// Unpair unlinks from EasyDNS's side; the token is revoked at once.
func (c *Client) Unpair(ctx context.Context) error {
	return c.do(ctx, http.MethodPost, "/link/unpair", map[string]any{"mode": "detach"}, nil)
}

// DNSAnswer is GET /link/dns: the manifest and its ETag, or NotModified.
type DNSAnswer struct {
	Manifest    json.RawMessage
	ETag        string
	NotModified bool
	// Node is the key of the node that answered.
	Node string
	// Cluster is the core's cluster view (easycore.cluster/v1) that rides
	// on a 200 answer: absent on a 304, on an older core and when it is not
	// this schema. It is status, not part of the manifest or its ETag.
	Cluster *cluster.Model
}

// DNS reads the DNS manifest. etag (If-None-Match) answers 304 while it
// is current; wait > 0 long-polls up to that many seconds for a change.
func (c *Client) DNS(ctx context.Context, etag string, wait int) (*DNSAnswer, error) {
	path := "/link/dns"
	if wait > 0 {
		path += "?wait=" + strconv.Itoa(wait)
	}
	var hdr map[string]string
	if etag != "" {
		hdr = map[string]string{"If-None-Match": etag}
	}
	a, err := c.send(ctx, http.MethodGet, path, nil, hdr)
	if err != nil {
		return nil, err
	}
	out := &DNSAnswer{ETag: a.header.Get("ETag"), Node: c.Answered}
	if a.status == http.StatusNotModified {
		out.NotModified = true
		if out.ETag == "" {
			out.ETag = etag
		}
		return out, nil
	}
	if !json.Valid(a.body) {
		return nil, errors.New("the appliance's DNS manifest is not JSON")
	}
	out.Manifest = json.RawMessage(a.body)
	out.Cluster = decodeCluster(a.body)
	return out, nil
}

// decodeCluster reads the manifest's optional cluster field; nil when it
// is absent, null, unreadable or another schema (never an error: the
// manifest is what matters).
func decodeCluster(body []byte) *cluster.Model {
	var env struct {
		Cluster json.RawMessage `json:"cluster"`
	}
	if json.Unmarshal(body, &env) != nil || len(env.Cluster) == 0 || string(env.Cluster) == "null" {
		return nil
	}
	var m cluster.Model
	if json.Unmarshal(env.Cluster, &m) != nil || m.SchemaID != cluster.Schema {
		return nil
	}
	return &m
}

// SwitchoverRequest is the core's POST /link/cluster-switchover: a
// switchover of a cluster pair this EasyDNS's user asked for.
type SwitchoverRequest struct {
	Pair     string    `json:"pair"`
	Node     string    `json:"node"`
	User     string    `json:"user"`
	Host     string    `json:"host"`
	Nonce    string    `json:"nonce"`
	IssuedAt time.Time `json:"issued_at"`
}

// SwitchoverResult is the core's answer.
type SwitchoverResult struct {
	Accepted bool   `json:"accepted"`
	Reason   string `json:"reason"`
}

// ClusterSwitchover sends a cluster switchover to the core (its active
// node; a POST is never repeated on another node once one answered or the
// request may have been sent).
func (c *Client) ClusterSwitchover(ctx context.Context, in SwitchoverRequest) (*SwitchoverResult, error) {
	var out SwitchoverResult
	if err := c.do(ctx, http.MethodPost, "/link/cluster-switchover", in, &out); err != nil {
		return nil, err
	}
	return &out, nil
}
