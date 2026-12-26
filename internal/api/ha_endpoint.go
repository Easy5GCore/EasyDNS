package api

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/netip"
	"sync"

	"github.com/danielgtaylor/huma/v2"

	"github.com/Easy5GCore/EasyCore-HA/hactl"

	"github.com/Easy5GCore/EasyDNS/internal/agentapi"
	"github.com/Easy5GCore/EasyDNS/internal/haendpoint"
	_ "github.com/Easy5GCore/EasyDNS/internal/haprod" // the HA module's EasyDNS names
	"github.com/Easy5GCore/EasyDNS/internal/tlsutil"
)

// Endpoints is this node's API endpoint record and its peer's (an HA pair):
// what a client that trusts one node needs to reach the other (the active
// node's view of its peer, and the standby render client's certificate
// pin). See package haendpoint.
type Endpoints struct {
	// Listen is the API's listen address (http.listen).
	Listen string
	TLS    *tlsutil.Store
	HA     hactl.Control
	// Key reads the endpoint key (the agent's HAEndpointKey).
	Key func(ctx context.Context) ([]byte, error)
	// Peer tracks the peer's record (the active node runs it).
	Peer *haendpoint.Tracker

	// PeerURL, when set, is where the peer's API answers (tests).
	PeerURL string

	// FetchNode reads the peer's node report (nil: haendpoint.FetchNodeReport).
	FetchNode func(ctx context.Context, base string, key []byte, out *haendpoint.NodeReport) error

	mu  sync.Mutex
	key []byte
}

// NewEndpoints builds the endpoint records' source for this node.
func NewEndpoints(listen string, tls *tlsutil.Store, ha hactl.Control, agent *agentapi.Client) *Endpoints {
	e := &Endpoints{Listen: listen, TLS: tls, HA: ha}
	if agent != nil {
		e.Key = agent.HAEndpointKey
	}
	e.Peer = &haendpoint.Tracker{Key: e.endpointKey, Peer: e.peerBase}
	return e
}

func (e *Endpoints) endpointKey(ctx context.Context) ([]byte, error) {
	e.mu.Lock()
	k := e.key
	e.mu.Unlock()
	if k != nil {
		return k, nil
	}
	if e.Key == nil {
		return nil, errors.New("no agent")
	}
	k, err := e.Key(ctx)
	if err != nil {
		return nil, err
	}
	e.mu.Lock()
	e.key = k
	e.mu.Unlock()
	return k, nil
}

// apiURL is https://host:port for a node: the listen address's host when it
// names one, else the node's management address, on the listen port.
func apiURL(listen string, mgmt netip.Addr) (string, error) {
	host, port, err := net.SplitHostPort(listen)
	if err != nil || port == "" {
		return "", fmt.Errorf("the listen address %q has no port", listen)
	}
	if a, err := netip.ParseAddr(host); host == "" || (err == nil && a.IsUnspecified()) {
		if !mgmt.IsValid() {
			return "", errors.New("no management address")
		}
		host = mgmt.String()
	}
	return "https://" + net.JoinHostPort(host, port), nil
}

// ErrNotPaired: the node is not part of a pair (no records).
var errEndpointNotPaired = errors.New("this node is not part of a high-availability pair")

// Own returns this node's signed record.
func (e *Endpoints) Own(ctx context.Context) (haendpoint.Record, error) {
	mode, err := e.HA.Mode()
	if err != nil || !mode.Paired {
		return haendpoint.Record{}, errEndpointNotPaired
	}
	if e.TLS == nil {
		return haendpoint.Record{}, errors.New("no certificate store")
	}
	url, err := apiURL(e.Listen, mode.Node.Management)
	if err != nil {
		return haendpoint.Record{}, err
	}
	ca, _, err := e.TLS.CA()
	if err != nil {
		return haendpoint.Record{}, err
	}
	key, err := e.endpointKey(ctx)
	if err != nil {
		return haendpoint.Record{}, fmt.Errorf("the endpoint key: %w", err)
	}
	return haendpoint.Sign(key, haendpoint.Record{Node: string(mode.Node.ID), Hostname: mode.Node.Hostname, URL: url, CAPEM: string(ca)})
}

// peerBase is where the peer's API answers: its management address on this
// node's API port (both nodes install the same way).
func (e *Endpoints) peerBase(context.Context) (string, string, bool) {
	mode, err := e.HA.Mode()
	if err != nil || !mode.Paired || !mode.Node.Peer.Management.IsValid() {
		return "", "", false
	}
	if e.PeerURL != "" {
		return e.PeerURL, string(mode.Node.Peer.ID), true
	}
	_, port, err := net.SplitHostPort(e.Listen)
	if err != nil {
		return "", "", false
	}
	return "https://" + net.JoinHostPort(mode.Node.Peer.Management.String(), port), string(mode.Node.Peer.ID), true
}

// endpointProblem maps an Own error to a problem.
func endpointProblem(err error) (int, string) {
	if errors.Is(err, errEndpointNotPaired) {
		return http.StatusNotFound, "ha.not_paired"
	}
	return http.StatusServiceUnavailable, "ha.endpoint"
}

// HAEndpoint is GET /ha/endpoint's answer (haendpoint.Record; the name
// keeps it apart from other Record types in the API's schemas).
type HAEndpoint haendpoint.Record

func (s *Server) registerHAEndpoint() {
	huma.Register(s.api, huma.Operation{OperationID: "getHAEndpoint", Method: http.MethodGet, Path: "/ha/endpoint", Tags: []string{"ha"},
		Summary: "This node's API endpoint and CA, authenticated for its peer (public)",
		Description: "Needs no sign-in; the standby serves it too. The node's API URL, its appliance CA certificate and a MAC under a key both nodes " +
			"derive from the pair key. The active node reads its peer's record this way (over the pair link for a pair deploy, then pins the certificate it vouches for), " +
			"so a client that trusts one node can reach whichever node is active. A single node answers 404 ha.not_paired."},
		func(ctx context.Context, _ *struct{}) (*struct{ Body HAEndpoint }, error) {
			if s.d.Endpoints == nil {
				return nil, huma.NewError(http.StatusNotFound, "this node is not part of a high-availability pair")
			}
			r, err := s.d.Endpoints.Own(ctx)
			if err != nil {
				status, _ := endpointProblem(err)
				return nil, huma.NewError(status, err.Error())
			}
			return &struct{ Body HAEndpoint }{Body: HAEndpoint(r)}, nil
		})
}

// standbyEndpoint serves GET /api/v1/ha/endpoint on the standby.
func (s *Server) standbyEndpoint(w http.ResponseWriter, req *http.Request, writeJSON func(http.ResponseWriter, any)) {
	if s.d.Endpoints == nil {
		writeProblem(w, problem(http.StatusNotFound, "ha.not_paired", errEndpointNotPaired.Error()))
		return
	}
	r, err := s.d.Endpoints.Own(req.Context())
	if err != nil {
		status, code := endpointProblem(err)
		writeProblem(w, problem(status, code, err.Error()))
		return
	}
	writeJSON(w, r)
}
