package auth

import (
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/hex"
	"slices"
	"strings"
	"time"
)

// ownerSSO is the SSO columns of a session row (all NULL for an ordinary
// sign-in).
type ownerSSO struct {
	user    sql.NullString
	display string
	role    sql.NullString
}

// SSORoles are the roles the owner's SSO may give; any other name becomes
// SSODefaultRole.
var SSORoles = []string{"admin", "operator", "viewer"}

// SSODefaultRole is the role an unknown role name gets.
const SSODefaultRole = "viewer"

// NormalizeSSORole returns role when it is one the SSO may give (case and
// spaces ignored), else SSODefaultRole.
func NormalizeSSORole(role string) string {
	r := strings.ToLower(strings.TrimSpace(role))
	if slices.Contains(SSORoles, r) {
		return r
	}
	return SSODefaultRole
}

// apply makes p the person of the session: their name and the built-in
// role they were given, with that role's permissions (an admin gets the full
// admin role). The owner account's own, narrower role applies to the owner
// token only; the person behind the session is an EasyManager user, audited
// with the via chain.
func (o ownerSSO) apply(p *Principal) {
	role := NormalizeSSORole(o.role.String)
	perms := map[Permission]bool{}
	for _, br := range BuiltinRoles {
		if br.Name != role {
			continue
		}
		for _, perm := range br.Permissions {
			perms[perm] = true
		}
	}
	p.Permissions = perms
	p.Roles = []string{role}
	p.Username = o.user.String
	p.DisplayName = o.display
	if p.DisplayName == "" {
		p.DisplayName = p.Username
	}
	p.ViaOwner = true
}

// CreateOwnerSession opens a session for a person the owner vouches for
// (the SSO ticket's redemption). The session belongs to the owner's service
// account (accountID); user, display and role describe the person. It
// counts as a second-factor sign-in: the owner did the signing in.
func (s *Service) CreateOwnerSession(ctx context.Context, accountID uint64, user, display, role, ip, ua string) (*LoginResult, error) {
	tok, err := randomToken(32)
	if err != nil {
		return nil, err
	}
	csrf := make([]byte, 32)
	if _, err := rand.Read(csrf); err != nil {
		return nil, err
	}
	csrfHex := hex.EncodeToString(csrf)
	ttl := s.cfg.SessionTTL
	if ttl <= 0 {
		ttl = 8 * time.Hour
	}
	exp := time.Now().UTC().Add(ttl)
	if len(ua) > 255 {
		ua = ua[:255]
	}
	if _, err := s.db.ExecContext(ctx,
		`INSERT INTO sessions (id_hash, user_id, csrf_token, mfa_ok, ip, user_agent, expires_at, sso_user, sso_display, sso_role)
		 VALUES (?,?,?,?,?,?,?,?,?,?)`,
		hashToken(tok), accountID, csrfHex, true, ip, ua, exp, user, display, NormalizeSSORole(role)); err != nil {
		return nil, err
	}
	p, err := s.loadPrincipal(ctx, accountID)
	if err != nil {
		return nil, err
	}
	ownerSSO{user: sql.NullString{String: user, Valid: true}, display: display, role: sql.NullString{String: role, Valid: true}}.apply(p)
	p.Via = "session"
	p.SessionHash = hashToken(tok)
	p.CSRFToken = csrfHex
	return &LoginResult{SessionToken: tok, Principal: p, ExpiresAt: exp}, nil
}
