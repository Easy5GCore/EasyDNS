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
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"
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

// Client talks to one appliance. Token is empty for the public calls.
type Client struct {
	Base  string // https://host:port
	Token string
	HTTP  *http.Client
	// Sleep waits between retries (tests replace it).
	Sleep func(time.Duration)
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

// send makes one request; a 503 with Retry-After is retried. Errors are
// *Error for problem answers (any status but 2xx and 304).
func (c *Client) send(ctx context.Context, method, path string, in any, hdr map[string]string) (*answer, error) {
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
		req, err := http.NewRequestWithContext(ctx, method, strings.TrimSuffix(c.Base, "/")+"/api/v1"+path, bytes.NewReader(body))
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
		resp, err := c.HTTP.Do(req)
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
		if resp.StatusCode == http.StatusServiceUnavailable && e.RetryAfter > 0 && attempt < maxRetries {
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
	c := &Client{Base: "https://" + host, HTTP: hc}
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
	CoreManifest   struct {
		InstanceID string `json:"instance_id"`
		UIURL      string `json:"ui_url"`
		Product    struct {
			Name    string `json:"name"`
			Version string `json:"version"`
		} `json:"product"`
	} `json:"core_manifest"`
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
	out := &DNSAnswer{ETag: a.header.Get("ETag")}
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
	return out, nil
}
