package owner

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"errors"
	"fmt"
	"net/url"
	"strings"
	"time"
	"unicode"

	"github.com/Easy5GCore/EasyDNS/internal/audit"
	"github.com/Easy5GCore/EasyDNS/internal/auth"
)

// SSOTicketTTL is how long an SSO ticket can be redeemed.
const SSOTicketTTL = 60 * time.Second

// SSOVia words the chain in the audit log and on the session.
const SSOVia = "via EasyOpen5GS owner (EasyManager)"

// Errors of the SSO tickets.
var (
	ErrReturnTo  = errors.New("return_to must be a path on this node (starting with one /, no scheme, host or backslash)")
	ErrSSOTicket = errors.New("this sign-in link is invalid, has expired or was already used")
)

// SSORequest is what the owner asks for: who the person is, the role they
// get and where they land.
type SSORequest struct {
	User        string `json:"user" minLength:"1" maxLength:"64" doc:"The person's user name in EasyManager"`
	DisplayName string `json:"display_name,omitempty" required:"false" maxLength:"128" doc:"The person's display name (default: user)"`
	Role        string `json:"role" maxLength:"32" doc:"admin, operator or viewer; any other value becomes viewer. The session gets that built-in role in full (an admin has user administration, full backups, reboots and Advanced mode too); it never acts on the owner account itself" example:"operator"`
	ReturnTo    string `json:"return_to" maxLength:"512" doc:"Where the session lands: a path on this node (one leading /, no scheme or host), without the proxy's base path (GET /sso adds X-Forwarded-Prefix)" example:"/zones"`
}

// SSOTicket is a made ticket.
type SSOTicket struct {
	URL       string    `json:"url" doc:"Relative URL of the form /sso?ticket=...: open it once within 60 seconds to start the session (GET /sso)" example:"/sso?ticket=Zm9v"`
	ExpiresAt time.Time `json:"expires_at"`
}

// SSOGrant is a redeemed ticket.
type SSOGrant struct {
	AccountID   uint64
	User        string
	DisplayName string
	Role        string
	ReturnTo    string
	Owner       string // the owning core's name
}

type ssoEntry struct {
	g       SSOGrant
	expires time.Time
}

// ValidReturnTo reports whether p is a same-origin path: one leading "/",
// no second "/" or backslash after it (a protocol-relative URL), no scheme,
// host, control characters or dot segments.
func ValidReturnTo(p string) bool {
	if p == "" || len(p) > 512 || p[0] != '/' || strings.HasPrefix(p, "//") || strings.ContainsAny(p, "\\") {
		return false
	}
	for _, r := range p {
		if unicode.IsControl(r) || r == ' ' {
			return false
		}
	}
	u, err := url.Parse(p)
	if err != nil || u.Scheme != "" || u.Host != "" || u.User != nil || !strings.HasPrefix(u.Path, "/") || strings.HasPrefix(u.Path, "//") {
		return false
	}
	for _, seg := range strings.Split(u.Path, "/") {
		if seg == ".." || seg == "." {
			return false
		}
	}
	return true
}

func ticketKey(t string) [32]byte { return sha256.Sum256([]byte(t)) }

// NewSSOTicket makes a one-use ticket for the person in req. Only the
// owner's token may ask (the caller checks); the ticket works for 60
// seconds on this node.
func (s *Service) NewSSOTicket(ctx context.Context, req SSORequest, actor audit.Actor) (*SSOTicket, error) {
	user := strings.TrimSpace(req.User)
	display := strings.TrimSpace(req.DisplayName)
	switch {
	case user == "" || len(user) > 64 || strings.ContainsFunc(user, unicode.IsControl):
		return nil, fmt.Errorf("%w: user is 1-64 characters", ErrInvalid)
	case len(display) > 128 || strings.ContainsFunc(display, unicode.IsControl):
		return nil, fmt.Errorf("%w: display_name is at most 128 characters", ErrInvalid)
	case !ValidReturnTo(req.ReturnTo):
		return nil, ErrReturnTo
	}
	rec, err := s.Current(ctx)
	if err != nil {
		return nil, err
	}
	if rec == nil {
		return nil, ErrNotOwned
	}
	role := auth.NormalizeSSORole(req.Role)
	raw := make([]byte, 32)
	if _, err := rand.Read(raw); err != nil {
		return nil, err
	}
	ticket := base64.RawURLEncoding.EncodeToString(raw)
	now := s.now()
	exp := now.Add(SSOTicketTTL)
	s.smu.Lock()
	if s.tickets == nil {
		s.tickets = map[[32]byte]ssoEntry{}
	}
	for k, e := range s.tickets {
		if !now.Before(e.expires) {
			delete(s.tickets, k)
		}
	}
	if len(s.tickets) >= 1000 {
		s.smu.Unlock()
		return nil, fmt.Errorf("%w: too many open sign-in links; wait a minute", ErrRateLimit)
	}
	s.tickets[ticketKey(ticket)] = ssoEntry{g: SSOGrant{AccountID: rec.AccountID, User: user, DisplayName: display, Role: role, ReturnTo: req.ReturnTo, Owner: rec.Name}, expires: exp}
	s.smu.Unlock()
	s.audit(ctx, audit.Entry{Actor: actor, Action: "owner.sso_ticket", TargetType: "user", TargetID: user,
		Details: map[string]any{"user": user, "role": role, "return_to": req.ReturnTo, "via": SSOVia, "expires_at": exp}})
	return &SSOTicket{URL: "/sso?ticket=" + ticket, ExpiresAt: exp}, nil
}

// RedeemSSOTicket spends a ticket (ErrSSOTicket: unknown, expired or
// already used) and checks the owner still owns the node.
func (s *Service) RedeemSSOTicket(ctx context.Context, ticket string) (*SSOGrant, error) {
	k := ticketKey(ticket)
	s.smu.Lock()
	e, ok := s.tickets[k]
	delete(s.tickets, k)
	s.smu.Unlock()
	if !ok || !s.now().Before(e.expires) {
		return nil, ErrSSOTicket
	}
	rec, err := s.Current(ctx)
	if err != nil {
		return nil, err
	}
	if rec == nil || rec.AccountID != e.g.AccountID {
		return nil, ErrSSOTicket
	}
	g := e.g
	return &g, nil
}

// SSOActorName is the audit name of a person whose session the owner
// opened.
func SSOActorName(user string) string { return user + " " + SSOVia }

// IsOwnerSession reports whether the principal is a session the owner's SSO
// opened.
func IsOwnerSession(r *Record, p *auth.Principal) bool {
	return r != nil && p != nil && p.ViaOwner && p.UserID == r.AccountID
}

// MayWriteOwned reports whether the principal may change owned areas: the
// owner's token, or a person the owner signed in (SSO).
func MayWriteOwned(r *Record, p *auth.Principal) bool {
	return IsOwner(r, p) || IsOwnerSession(r, p)
}
