package api

import (
	"context"
	"net/http"
	"slices"
	"strings"

	"github.com/danielgtaylor/huma/v2"

	"github.com/Easy5GCore/EasyDNS/internal/agentapi"
	"github.com/Easy5GCore/EasyDNS/internal/auth"
)

// LookupRequest is one DNS question for POST /dns/lookup.
type LookupRequest struct {
	Name string `json:"name" minLength:"1" maxLength:"255" doc:"The name to look up (www.example.net; a trailing dot is optional)"`
	Type string `json:"type" doc:"The record type asked for (A, AAAA, SOA, MX, TXT, SRV, NAPTR, NS, PTR, CAA, TLSA, DS, DNSKEY, RRSIG, ANY, ...)"`
	// Server: a listener of this host or any other DNS server.
	Server string `json:"server,omitempty" required:"false" doc:"The IP address of the server asked: a listener of this host or any other server; empty = 127.0.0.1"`
	Port   int    `json:"port,omitempty" required:"false" minimum:"0" maximum:"65535" doc:"The server's port; 0 = 53"`
	DNSSEC bool   `json:"dnssec,omitempty" required:"false" doc:"Set the DO bit (dig +dnssec): DNSSEC signatures come back"`
	NoRec  bool   `json:"norec,omitempty" required:"false" doc:"Clear the RD bit (dig +norec): the server answers only from what it holds"`
	TCP    bool   `json:"tcp,omitempty" required:"false" doc:"Ask over TCP (dig +tcp) instead of UDP"`
	Key    string `json:"key,omitempty" required:"false" doc:"Sign the query with this deployed TSIG key (by name); its secret never leaves the host"`
}

func (s *Server) registerLookup() {
	huma.Register(s.api, huma.Operation{OperationID: "lookupDNS", Method: http.MethodPost, Path: "/dns/lookup",
		Summary: "Ask a DNS server one question with dig: the answer, authority and additional sections, flags, response code and timing", Tags: []string{"dns"},
		Description: "The agent runs dig +yaml against the server (a listener of this host by default) and returns the parsed message. " +
			"With key, the query is signed with that deployed TSIG key: the agent copies the key from keys.conf into a root-only file for " +
			"the run, and neither the request, the response nor any log holds the secret. A server that doesn't answer is a 200 with error set."},
		func(ctx context.Context, in *struct{ Body LookupRequest }) (*struct{ Body *agentapi.BindLookupResult }, error) {
			if _, err := require(ctx, auth.PermDNSRead); err != nil {
				return nil, err
			}
			server := in.Body.Server
			if server == "" {
				server = "127.0.0.1"
			}
			if !slices.Contains(agentapi.LookupTypes, in.Body.Type) {
				return nil, problem(http.StatusUnprocessableEntity, "dns.lookup_invalid", "unsupported record type",
					&huma.ErrorDetail{Location: "body.type", Message: "one of " + strings.Join(agentapi.LookupTypes, ", "), Value: in.Body.Type})
			}
			res, err := s.d.Agent.BindLookup(ctx, agentapi.BindLookupRequest{
				Server: server, Port: in.Body.Port, Name: in.Body.Name, Type: in.Body.Type,
				DNSSEC: in.Body.DNSSEC, NoRec: in.Body.NoRec, TCP: in.Body.TCP, Key: in.Body.Key,
			})
			if err != nil {
				return nil, s.agentErr(err)
			}
			return &struct{ Body *agentapi.BindLookupResult }{Body: res}, nil
		})
}
