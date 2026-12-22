package deploy

import (
	"context"
	"crypto/rand"
	"encoding/base64"
	"errors"
	"fmt"
	"regexp"
	"slices"
	"sort"
	"strings"
	"time"

	"github.com/Easy5GCore/EasyDNS/internal/dnsplan"
	"github.com/Easy5GCore/EasyDNS/internal/secretstore"
)

// TSIG keys. The plan holds each key's name, algorithm and secret
// reference; the secret is in the secret store under dns.tsig.<name>,
// written once (generated or imported), replaced by a rotation, removed
// with the key, and never returned: the only way out is keys.conf, which
// the agent writes (root:bind 0640) and never reads back.

// TSIGSecretPrefix starts every TSIG secret's name in the secret store.
const TSIGSecretPrefix = "dns.tsig."

// tsigSizes are the generated secrets' sizes (bytes) by algorithm: the
// digest size, as tsig-keygen makes them.
var tsigSizes = map[string]int{"hmac-md5": 16, "hmac-sha1": 20, "hmac-sha224": 28, "hmac-sha256": 32, "hmac-sha384": 48, "hmac-sha512": 64}

var reTSIGName = regexp.MustCompile(`^[a-z0-9]([a-z0-9._-]{0,61}[a-z0-9])?$`)

// TSIG errors.
var (
	ErrKeyExists   = errors.New("a TSIG key of that name exists")
	ErrKeyNotFound = errors.New("no such TSIG key")
	ErrKeyInUse    = errors.New("the DNS plan in force uses this TSIG key: deploy a plan without it first")
)

// KeyError is a TSIG request the API refuses (422), with the field.
type KeyError struct {
	Field, Message string
}

func (e *KeyError) Error() string { return e.Field + ": " + e.Message }

// TSIGKey is a TSIG key as the API shows it: never its secret.
type TSIGKeyInfo struct {
	Name      string `json:"name" example:"xfr-secondary"`
	Algorithm string `json:"algorithm" example:"hmac-sha256"`
	SecretRef string `json:"secret_ref" example:"dns.tsig.xfr-secondary"`
	// SecretSet: the secret store holds the secret; SecretBits is its size.
	SecretSet  bool       `json:"secret_set"`
	SecretBits int        `json:"secret_bits,omitempty" required:"false"`
	UpdatedAt  *time.Time `json:"updated_at,omitempty" required:"false" doc:"When the secret was last set (created, imported or rotated)"`
	// InDraft and InForce: the draft and the plan in force declare it.
	InDraft bool `json:"in_draft"`
	InForce bool `json:"in_force"`
	// Pending: the secret changed after the last deployment (a rotation
	// waits for the next one).
	Pending bool `json:"pending"`
	// UsedBy are the draft's references to it (field paths).
	UsedBy []string `json:"used_by"`
}

// TSIGKeyRequest creates or imports a key.
type TSIGKeyRequest struct {
	Name      string `json:"name" example:"xfr-secondary" doc:"Key name as BIND knows it: lower-case letters, digits, dots, hyphens and underscores"`
	Algorithm string `json:"algorithm" enum:"hmac-sha256,hmac-sha384,hmac-sha512,hmac-sha224,hmac-sha1,hmac-md5" example:"hmac-sha256"`
	// Secret imports an existing key's secret (base64); empty generates
	// one. Write-only: never returned.
	Secret string `json:"secret,omitempty" required:"false" writeOnly:"true" doc:"Import: the existing secret, base64 (as in a BIND key statement). Leave it out to generate one (crypto/rand, the algorithm's digest size). Never returned"`
}

// resolver hands the renderer the TSIG secrets.
type resolver struct {
	ctx context.Context
	s   Secrets
}

func (r resolver) TSIGSecret(ref string) (string, error) {
	if r.s == nil {
		return "", errors.New("no secret store")
	}
	return r.s.Get(r.ctx, ref)
}

// placeholderName is the agent placeholder of a key's secret.
func placeholderName(key string) string { return "tsig." + key }

// haKey is the HA pair's internal TSIG key as node n renders it (its
// defaults filled in).
func haKey(n dnsplan.Node) dnsplan.TSIGKey {
	k := n.Key
	if k.Name == "" {
		k.Name = dnsplan.HAKeyName
	}
	if k.Algorithm == "" {
		k.Algorithm = dnsplan.HAKeyAlgorithm
	}
	if k.SecretRef == "" {
		k.SecretRef = dnsplan.HAKeySecretRef
	}
	return k
}

// withPlaceholders replaces each key's secret in keys.conf by its agent
// placeholder and returns the values by placeholder name: keys.conf
// travels to the agent (and into job logs) without the secrets. On a node
// of a pair the pair's internal key (one per view, one secret) is replaced
// too.
func withPlaceholders(ctx context.Context, s Secrets, pl dnsplan.Plan, n dnsplan.Node, keysConf string) (string, map[string]string, error) {
	vals := map[string]string{}
	keys := slices.Clone(pl.Server.Keys)
	if n.Paired() {
		keys = append(keys, haKey(n))
	}
	for _, k := range keys {
		v, err := s.Get(ctx, k.SecretRef)
		if err != nil {
			return "", nil, fmt.Errorf("TSIG key %s: its secret is unavailable", k.Name)
		}
		vals[placeholderName(k.Name)] = v
		keysConf = strings.ReplaceAll(keysConf, `"`+v+`"`, `"«secret:`+placeholderName(k.Name)+`»"`)
	}
	return keysConf, vals, nil
}

func generateSecret(alg string) (string, error) {
	n := tsigSizes[alg]
	if n == 0 {
		return "", &KeyError{"body.algorithm", "unknown algorithm " + alg}
	}
	b := make([]byte, n)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	return base64.StdEncoding.EncodeToString(b), nil
}

// checkSecret accepts an imported secret: base64 of at least 16 bytes.
func checkSecret(s string) (string, error) {
	s = strings.TrimSpace(s)
	b, err := base64.StdEncoding.DecodeString(s)
	if err != nil {
		return "", &KeyError{"body.secret", "the secret is not base64"}
	}
	if len(b) < 16 {
		return "", &KeyError{"body.secret", "the secret is shorter than 128 bits"}
	}
	return s, nil
}

// TSIGKeys lists the keys of the draft and the plan in force, and secrets
// under dns.tsig. that neither declares any more.
func (p *Provisioner) TSIGKeys(ctx context.Context) ([]TSIGKeyInfo, error) {
	st, _, err := p.store.LoadState(ctx)
	if err != nil {
		return nil, err
	}
	draft := st.draft()
	metas := map[string]secretstore.Meta{}
	if p.secrets != nil {
		ms, err := p.secrets.List(ctx)
		if err != nil {
			return nil, err
		}
		for _, m := range ms {
			metas[m.Name] = m
		}
	}
	var deployedAt time.Time
	if st.DeployedAt != nil {
		deployedAt = *st.DeployedAt
	}
	byName := map[string]*TSIGKeyInfo{}
	var order []string
	add := func(k dnsplan.TSIGKey) *TSIGKeyInfo {
		if x, ok := byName[k.Name]; ok {
			return x
		}
		x := &TSIGKeyInfo{Name: k.Name, Algorithm: k.Algorithm, SecretRef: k.SecretRef, UsedBy: []string{}}
		if m, ok := metas[k.SecretRef]; ok {
			t := m.UpdatedAt
			x.SecretSet, x.UpdatedAt = true, &t
			x.Pending = st.Applied != nil && t.After(deployedAt)
			if v, err := p.secrets.Get(ctx, k.SecretRef); err == nil {
				if b, err := base64.StdEncoding.DecodeString(v); err == nil {
					x.SecretBits = len(b) * 8
				}
			}
		}
		byName[k.Name] = x
		order = append(order, k.Name)
		return x
	}
	for _, k := range draft.Server.Keys {
		add(k).InDraft = true
	}
	if st.Applied != nil {
		for _, k := range st.Applied.Server.Keys {
			add(k).InForce = true
		}
	}
	for _, x := range byName {
		x.UsedBy = keyUses(draft, x.Name)
	}
	// Secrets no key declares any more (deletable).
	var orphans []string
	for name := range metas {
		if !strings.HasPrefix(name, TSIGSecretPrefix) {
			continue
		}
		used := false
		for _, x := range byName {
			used = used || x.SecretRef == name
		}
		if !used {
			orphans = append(orphans, name)
		}
	}
	sort.Strings(orphans)
	for _, ref := range orphans {
		add(dnsplan.TSIGKey{Name: strings.TrimPrefix(ref, TSIGSecretPrefix), SecretRef: ref})
	}
	out := make([]TSIGKeyInfo, 0, len(order))
	for _, n := range order {
		out = append(out, *byName[n])
	}
	return out, nil
}

// keyUses lists where the plan refers to key name: remotes, ACL elements,
// address match lists ("key <name>").
func keyUses(pl dnsplan.Plan, name string) []string {
	out := []string{}
	remotes := func(f string, rs []dnsplan.Remote) {
		for i, r := range rs {
			if r.Key == name {
				out = append(out, fmt.Sprintf("%s[%d].key", f, i))
			}
		}
	}
	aml := func(f string, els []string) {
		for i, e := range els {
			fs := strings.Fields(strings.TrimPrefix(strings.TrimSpace(e), "!"))
			if len(fs) == 2 && fs[0] == "key" && strings.Trim(fs[1], `"`) == name {
				out = append(out, fmt.Sprintf("%s[%d]", f, i))
			}
		}
	}
	s := pl.Server
	remotes("server.also_notify", s.AlsoNotify)
	aml("server.allow_query", s.AllowQuery)
	aml("server.allow_transfer", s.AllowTransfer)
	aml("server.recursion.allow_recursion", s.Recursion.AllowRecursion)
	for i, a := range s.ACLs {
		aml(fmt.Sprintf("server.acls[%d].elements", i), a.Elements)
	}
	for i, v := range pl.Views {
		aml(fmt.Sprintf("views[%d].match_clients", i), v.MatchClients)
	}
	for i, z := range pl.Zones {
		f := fmt.Sprintf("zones[%d]", i)
		remotes(f+".primaries", z.Primaries)
		remotes(f+".also_notify", z.AlsoNotify)
		aml(f+".allow_query", z.AllowQuery)
		aml(f+".allow_transfer", z.AllowTransfer)
		aml(f+".allow_update", z.AllowUpdate)
	}
	return out
}

// CreateTSIGKey stores a new key's secret (generated, or imported) and
// declares the key in the draft. The secret is never returned.
func (p *Provisioner) CreateTSIGKey(ctx context.Context, req TSIGKeyRequest) (*TSIGKeyInfo, error) {
	if !reTSIGName.MatchString(req.Name) {
		return nil, &KeyError{"body.name", "key names are lower-case letters, digits, dots, hyphens and underscores, starting and ending with a letter or digit"}
	}
	if tsigSizes[req.Algorithm] == 0 {
		return nil, &KeyError{"body.algorithm", "unknown algorithm " + req.Algorithm}
	}
	secret := req.Secret
	var err error
	if secret != "" {
		secret, err = checkSecret(secret)
	} else {
		secret, err = generateSecret(req.Algorithm)
	}
	if err != nil {
		return nil, err
	}
	st, _, err := p.store.LoadState(ctx)
	if err != nil {
		return nil, err
	}
	draft := st.draft()
	ref := TSIGSecretPrefix + req.Name
	if slices.ContainsFunc(draft.Server.Keys, func(k dnsplan.TSIGKey) bool { return k.Name == req.Name }) {
		return nil, ErrKeyExists
	}
	if st.Applied != nil && slices.ContainsFunc(st.Applied.Server.Keys, func(k dnsplan.TSIGKey) bool { return k.Name == req.Name }) {
		return nil, ErrKeyExists
	}
	if _, err := p.secrets.Put(ctx, ref, secret, "TSIG key "+req.Name+" ("+req.Algorithm+") of the DNS plan"); err != nil {
		return nil, err
	}
	draft.Server.Keys = append(draft.Server.Keys, dnsplan.TSIGKey{Name: req.Name, Algorithm: req.Algorithm, SecretRef: ref})
	st.Plan, st.Saved = normalize(draft), true
	if err := p.store.SaveState(ctx, st); err != nil {
		return nil, err
	}
	return p.tsigKey(ctx, req.Name)
}

// RotateTSIGKey replaces a key's secret (generated, or imported). The new
// secret takes effect with the next deployment.
func (p *Provisioner) RotateTSIGKey(ctx context.Context, name, secret string) (*TSIGKeyInfo, error) {
	k, err := p.tsigKey(ctx, name)
	if err != nil {
		return nil, err
	}
	if k.Algorithm == "" {
		return nil, ErrKeyNotFound // an orphan secret: create the key again
	}
	if secret != "" {
		secret, err = checkSecret(secret)
	} else {
		secret, err = generateSecret(k.Algorithm)
	}
	if err != nil {
		return nil, err
	}
	if _, err := p.secrets.Put(ctx, k.SecretRef, secret, "TSIG key "+name+" ("+k.Algorithm+") of the DNS plan"); err != nil {
		return nil, err
	}
	return p.tsigKey(ctx, name)
}

// DeleteTSIGKey removes a key from the draft and deletes its secret. The
// plan in force must not use it.
func (p *Provisioner) DeleteTSIGKey(ctx context.Context, name string) error {
	k, err := p.tsigKey(ctx, name)
	if err != nil {
		return err
	}
	if k.InForce {
		return ErrKeyInUse
	}
	st, _, err := p.store.LoadState(ctx)
	if err != nil {
		return err
	}
	if k.InDraft {
		draft := st.draft()
		draft.Server.Keys = slices.DeleteFunc(draft.Server.Keys, func(x dnsplan.TSIGKey) bool { return x.Name == name })
		st.Plan, st.Saved = normalize(draft), true
		if err := p.store.SaveState(ctx, st); err != nil {
			return err
		}
	}
	if strings.HasPrefix(k.SecretRef, TSIGSecretPrefix) {
		if err := p.secrets.Delete(ctx, k.SecretRef); err != nil && !errors.Is(err, secretstore.ErrNotFound) {
			return err
		}
	}
	return nil
}

func (p *Provisioner) tsigKey(ctx context.Context, name string) (*TSIGKeyInfo, error) {
	ks, err := p.TSIGKeys(ctx)
	if err != nil {
		return nil, err
	}
	for _, k := range ks {
		if k.Name == name {
			return &k, nil
		}
	}
	return nil, ErrKeyNotFound
}
