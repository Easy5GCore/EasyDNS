package sources

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"time"
)

// Policies: what happens to a validated change of a source's records.
const (
	PolicyAuto = "auto" // deploy it at once (the default)
	PolicyHold = "hold" // wait for an administrator's approval
)

// States of a source's link.
const (
	StateLinked      = "linked"
	StateUnreachable = "unreachable"
	StateUnlinked    = "unlinked"     // the appliance revoked the link
	StateTrustFailed = "trust_failed" // its certificate no longer matches the pinned CA
	StateError       = "error"
)

// Source is one paired appliance as stored (the token is in the secret
// store, never here).
type Source struct {
	ID         string
	Kind       string
	InstanceID string
	Name       string
	Product    string
	Version    string
	BaseURLs   []string
	CAPEM      string
	Pin        string
	LinkID     string
	// TokenSecret names the link token in the secret store.
	TokenSecret string
	Scopes      []string
	Policy      string
	State       string
	PairedAt    time.Time
	PairedBy    string

	LastHeartbeatAt *time.Time
	LastSyncAt      *time.Time
	LastError       string
	LastErrorAt     *time.Time
	// PeerStatus is the appliance's last heartbeat answer (its summary).
	PeerStatus json.RawMessage

	// Nodes are the appliance's API endpoints: a high-availability pair's
	// two nodes (each with its own CA) and, when it is neither's, the
	// address paired with; empty: the address paired with alone.
	Nodes []Node
	// ActiveNode is the key of the node that answered last (tried first).
	ActiveNode string
	// CoreETag is the ETag of the core's link manifest last read (for its
	// api_nodes).
	CoreETag string
	// Resync is the last full resync.
	Resync *Resync

	// Revision is the core's revision of the last DNS manifest received:
	// shown, never trusted (after a failover it can repeat or go back).
	Revision int64
	ETag     string
	// Manifest is the last DNS manifest received (its client addresses the
	// union over the nodes), and ManifestHash what identifies its content
	// (contentHash).
	Manifest     json.RawMessage
	ManifestHash string
	// AcceptedRevision, AcceptedManifest and AcceptedHash: the manifest
	// the DNS plan serves.
	AcceptedRevision int64
	AcceptedManifest json.RawMessage
	AcceptedHash     string
	AcceptedAt       *time.Time
}

// haState is the ha column: what EasyDNS knows of the appliance's nodes.
type haState struct {
	Nodes      []Node  `json:"nodes,omitempty"`
	ActiveNode string  `json:"active_node,omitempty"`
	CoreETag   string  `json:"core_etag,omitempty"`
	Resync     *Resync `json:"resync,omitempty"`
}

// ErrNotFound means no such source.
var ErrNotFound = errors.New("no such paired appliance")

// Store keeps the sources.
type Store interface {
	List(ctx context.Context) ([]*Source, error)
	Get(ctx context.Context, id string) (*Source, error)
	// Put inserts or replaces a source.
	Put(ctx context.Context, s *Source) error
	Delete(ctx context.Context, id string) error
	// Setting and PutSetting read and write app_settings (JSON values).
	Setting(ctx context.Context, name string) (json.RawMessage, bool, error)
	PutSetting(ctx context.Context, name string, v json.RawMessage) error
}

// SQLStore is the Store on the management database.
type SQLStore struct{ db *sql.DB }

// NewSQLStore returns the database store.
func NewSQLStore(db *sql.DB) *SQLStore { return &SQLStore{db: db} }

const sourceCols = `id, kind, instance_id, name, product, version, base_urls, ca_pem, pin, link_id, token_secret, scopes, policy, state,
paired_at, paired_by, last_heartbeat_at, last_sync_at, last_error, last_error_at, peer_status, revision, etag, manifest,
accepted_revision, accepted_manifest, accepted_at, ha, manifest_hash, accepted_hash`

func scanSource(sc interface{ Scan(...any) error }) (*Source, error) {
	var s Source
	var urls, scopes string
	var lastErr, peer, man, acc, ha sql.NullString
	var hb, sync, errAt, accAt sql.NullTime
	if err := sc.Scan(&s.ID, &s.Kind, &s.InstanceID, &s.Name, &s.Product, &s.Version, &urls, &s.CAPEM, &s.Pin, &s.LinkID, &s.TokenSecret,
		&scopes, &s.Policy, &s.State, &s.PairedAt, &s.PairedBy, &hb, &sync, &lastErr, &errAt, &peer, &s.Revision, &s.ETag, &man,
		&s.AcceptedRevision, &acc, &accAt, &ha, &s.ManifestHash, &s.AcceptedHash); err != nil {
		return nil, err
	}
	if ha.Valid && ha.String != "" {
		var h haState
		if err := json.Unmarshal([]byte(ha.String), &h); err == nil {
			s.Nodes, s.ActiveNode, s.CoreETag, s.Resync = h.Nodes, h.ActiveNode, h.CoreETag, h.Resync
		}
	}
	_ = json.Unmarshal([]byte(urls), &s.BaseURLs)
	_ = json.Unmarshal([]byte(scopes), &s.Scopes)
	s.LastError = lastErr.String
	if peer.Valid && peer.String != "" {
		s.PeerStatus = json.RawMessage(peer.String)
	}
	if man.Valid && man.String != "" {
		s.Manifest = json.RawMessage(man.String)
	}
	if acc.Valid && acc.String != "" {
		s.AcceptedManifest = json.RawMessage(acc.String)
	}
	for _, p := range []struct {
		n  sql.NullTime
		to **time.Time
	}{{hb, &s.LastHeartbeatAt}, {sync, &s.LastSyncAt}, {errAt, &s.LastErrorAt}, {accAt, &s.AcceptedAt}} {
		if p.n.Valid {
			t := p.n.Time.UTC()
			*p.to = &t
		}
	}
	s.PairedAt = s.PairedAt.UTC()
	return &s, nil
}

// List implements Store (in pairing order).
func (st *SQLStore) List(ctx context.Context) ([]*Source, error) {
	rows, err := st.db.QueryContext(ctx, `SELECT `+sourceCols+` FROM dns_sources ORDER BY paired_at, id`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []*Source{}
	for rows.Next() {
		s, err := scanSource(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, s)
	}
	return out, rows.Err()
}

// Get implements Store.
func (st *SQLStore) Get(ctx context.Context, id string) (*Source, error) {
	s, err := scanSource(st.db.QueryRowContext(ctx, `SELECT `+sourceCols+` FROM dns_sources WHERE id = ?`, id))
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	return s, err
}

func nullText(b []byte) any {
	if len(b) == 0 {
		return nil
	}
	return string(b)
}

func nullTime(t *time.Time) any {
	if t == nil {
		return nil
	}
	return t.UTC()
}

// Put implements Store.
func (st *SQLStore) Put(ctx context.Context, s *Source) error {
	urls, _ := json.Marshal(s.BaseURLs)
	scopes, _ := json.Marshal(s.Scopes)
	var lastErr any
	if s.LastError != "" {
		lastErr = s.LastError
	}
	ha, _ := json.Marshal(haState{Nodes: s.Nodes, ActiveNode: s.ActiveNode, CoreETag: s.CoreETag, Resync: s.Resync})
	_, err := st.db.ExecContext(ctx, `REPLACE INTO dns_sources (`+sourceCols+`) VALUES (?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?)`,
		s.ID, s.Kind, s.InstanceID, s.Name, s.Product, s.Version, string(urls), s.CAPEM, s.Pin, s.LinkID, s.TokenSecret, string(scopes),
		s.Policy, s.State, s.PairedAt.UTC(), s.PairedBy, nullTime(s.LastHeartbeatAt), nullTime(s.LastSyncAt), lastErr,
		nullTime(s.LastErrorAt), nullText(s.PeerStatus), s.Revision, s.ETag, nullText(s.Manifest), s.AcceptedRevision,
		nullText(s.AcceptedManifest), nullTime(s.AcceptedAt), string(ha), s.ManifestHash, s.AcceptedHash)
	return err
}

// Delete implements Store.
func (st *SQLStore) Delete(ctx context.Context, id string) error {
	_, err := st.db.ExecContext(ctx, `DELETE FROM dns_sources WHERE id = ?`, id)
	return err
}

// Setting implements Store.
func (st *SQLStore) Setting(ctx context.Context, name string) (json.RawMessage, bool, error) {
	var v string
	err := st.db.QueryRowContext(ctx, `SELECT value FROM app_settings WHERE name = ?`, name).Scan(&v)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, false, nil
	}
	if err != nil {
		return nil, false, err
	}
	return json.RawMessage(v), true, nil
}

// PutSetting implements Store.
func (st *SQLStore) PutSetting(ctx context.Context, name string, v json.RawMessage) error {
	_, err := st.db.ExecContext(ctx, `INSERT INTO app_settings (name, value) VALUES (?, ?) ON DUPLICATE KEY UPDATE value = VALUES(value)`, name, string(v))
	return err
}
