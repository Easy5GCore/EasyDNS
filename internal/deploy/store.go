package deploy

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/Easy5GCore/EasyDNS/internal/dnsplan"
)

// settingName is the app_settings row holding the draft and the plan in
// force.
const settingName = "dns.plan"

// keepVersions and keepDeploys are the retention limits.
const (
	keepVersions = 100
	keepDeploys  = 200
)

// Store keeps the plan, its versions and the deployment attempts.
type Store interface {
	LoadState(ctx context.Context) (stored, bool, error)
	SaveState(ctx context.Context, st stored) error
	AddVersion(ctx context.Context, v VersionRecord) (uint64, error)
	// Versions lists versions, newest first.
	Versions(ctx context.Context, limit int) ([]VersionMeta, error)
	Version(ctx context.Context, id uint64) (*VersionMeta, *dnsplan.Plan, error)
	StartDeploy(ctx context.Context, d DeployRecord) (uint64, error)
	FinishDeploy(ctx context.Context, id uint64, status, errText string, versionID uint64) error
	// Deploys lists attempts, newest first.
	Deploys(ctx context.Context, limit int) ([]DeployRecord, error)
	// LastVerified is the last verified attempt (nil: none).
	LastVerified(ctx context.Context) (*DeployRecord, error)
	// Floors is, by zone file, the highest serial any attempt wrote.
	Floors(ctx context.Context) (map[string]uint32, error)
}

// DeployRecord is one deployment attempt.
type DeployRecord struct {
	ID         uint64             `json:"id"`
	JobID      uint64             `json:"job_id"`
	VersionID  uint64             `json:"version_id,omitempty"`
	Source     string             `json:"source"`
	Status     string             `json:"status" enum:"running,verified,failed,restored"`
	Error      string             `json:"error,omitempty"`
	ActorName  string             `json:"actor_name"`
	Zones      []dnsplan.ZoneFile `json:"zones"`
	Files      []FileHash         `json:"files"`
	StartedAt  time.Time          `json:"started_at"`
	FinishedAt *time.Time         `json:"finished_at,omitempty"`
}

// FileHash is a rendered file's hash (keys.conf is never listed).
type FileHash struct {
	Path   string `json:"path"`
	SHA256 string `json:"sha256"`
}

// VersionMeta describes a deployed version without its plan.
type VersionMeta struct {
	ID        uint64    `json:"id"`
	Created   time.Time `json:"created"`
	Source    string    `json:"source"`
	JobID     uint64    `json:"job_id"`
	ActorID   uint64    `json:"actor_id"`
	ActorName string    `json:"actor_name"`
	Summary   string    `json:"summary"`
}

// VersionRecord is a version to record.
type VersionRecord struct {
	Plan      dnsplan.Plan
	Files     []VersionFile
	Source    string
	JobID     uint64
	ActorID   uint64
	ActorName string
	Summary   string
}

// VersionFile is one rendered file of a version (keys.conf never is).
type VersionFile struct {
	Path    string `json:"path"`
	SHA256  string `json:"sha256"`
	Content string `json:"content"`
}

// SQLStore is the Store on the management database.
type SQLStore struct{ db *sql.DB }

// NewSQLStore returns the database store.
func NewSQLStore(db *sql.DB) *SQLStore { return &SQLStore{db: db} }

// LoadState implements Store.
func (s *SQLStore) LoadState(ctx context.Context) (stored, bool, error) {
	var raw string
	err := s.db.QueryRowContext(ctx, `SELECT value FROM app_settings WHERE name = ?`, settingName).Scan(&raw)
	if errors.Is(err, sql.ErrNoRows) {
		return stored{}, false, nil
	}
	if err != nil {
		return stored{}, false, err
	}
	var st stored
	if err := json.Unmarshal([]byte(raw), &st); err != nil {
		return stored{}, false, fmt.Errorf("%s: %w", settingName, err)
	}
	return st, true, nil
}

// SaveState implements Store.
func (s *SQLStore) SaveState(ctx context.Context, st stored) error {
	b, err := json.Marshal(st)
	if err != nil {
		return err
	}
	_, err = s.db.ExecContext(ctx, `INSERT INTO app_settings (name, value) VALUES (?, ?) ON DUPLICATE KEY UPDATE value = VALUES(value)`, settingName, string(b))
	return err
}

// AddVersion implements Store.
func (s *SQLStore) AddVersion(ctx context.Context, v VersionRecord) (uint64, error) {
	pb, _ := json.Marshal(v.Plan)
	files := v.Files
	if files == nil {
		files = []VersionFile{}
	}
	fb, _ := json.Marshal(files)
	sum := v.Summary
	if len(sum) > 500 {
		sum = sum[:500] + "…"
	}
	var actorID, job any
	if v.ActorID != 0 {
		actorID = v.ActorID
	}
	if v.JobID != 0 {
		job = v.JobID
	}
	res, err := s.db.ExecContext(ctx, `INSERT INTO site_versions (source, job_id, actor_id, actor_name, summary, site, files, units, firewall, secret_ref)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, NULL, '')`, v.Source, job, actorID, v.ActorName, sum, string(pb), string(fb), `["named.service"]`)
	if err != nil {
		return 0, err
	}
	id, err := res.LastInsertId()
	if err != nil {
		return 0, err
	}
	_, _ = s.db.ExecContext(ctx, `DELETE FROM site_versions WHERE id < (SELECT MIN(id) FROM (SELECT id FROM site_versions ORDER BY id DESC LIMIT ?) AS keep)`, keepVersions)
	return uint64(id), nil
}

// Versions implements Store.
func (s *SQLStore) Versions(ctx context.Context, limit int) ([]VersionMeta, error) {
	if limit <= 0 || limit > 500 {
		limit = 200
	}
	rows, err := s.db.QueryContext(ctx, `SELECT id, created_at, source, COALESCE(job_id, 0), COALESCE(actor_id, 0), actor_name, summary
		FROM site_versions ORDER BY id DESC LIMIT ?`, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []VersionMeta{}
	for rows.Next() {
		var v VersionMeta
		if err := rows.Scan(&v.ID, &v.Created, &v.Source, &v.JobID, &v.ActorID, &v.ActorName, &v.Summary); err != nil {
			return nil, err
		}
		out = append(out, v)
	}
	return out, rows.Err()
}

// Version implements Store.
func (s *SQLStore) Version(ctx context.Context, id uint64) (*VersionMeta, *dnsplan.Plan, error) {
	var v VersionMeta
	var raw string
	err := s.db.QueryRowContext(ctx, `SELECT id, created_at, source, COALESCE(job_id, 0), COALESCE(actor_id, 0), actor_name, summary, site
		FROM site_versions WHERE id = ?`, id).Scan(&v.ID, &v.Created, &v.Source, &v.JobID, &v.ActorID, &v.ActorName, &v.Summary, &raw)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil, ErrVersionNotFound
	}
	if err != nil {
		return nil, nil, err
	}
	var pl dnsplan.Plan
	if err := json.Unmarshal([]byte(raw), &pl); err != nil {
		return nil, nil, fmt.Errorf("version %d: %w", id, err)
	}
	return &v, &pl, nil
}

// StartDeploy implements Store.
func (s *SQLStore) StartDeploy(ctx context.Context, d DeployRecord) (uint64, error) {
	zb, _ := json.Marshal(nonNil(d.Zones))
	fb, _ := json.Marshal(nonNil(d.Files))
	var job any
	if d.JobID != 0 {
		job = d.JobID
	}
	res, err := s.db.ExecContext(ctx, `INSERT INTO dns_deploys (job_id, source, status, actor_name, zones, files) VALUES (?, ?, ?, ?, ?, ?)`,
		job, d.Source, DeployRunning, d.ActorName, string(zb), string(fb))
	if err != nil {
		return 0, err
	}
	id, err := res.LastInsertId()
	if err != nil {
		return 0, err
	}
	_, _ = s.db.ExecContext(ctx, `DELETE FROM dns_deploys WHERE id < (SELECT MIN(id) FROM (SELECT id FROM dns_deploys ORDER BY id DESC LIMIT ?) AS keep)`, keepDeploys)
	return uint64(id), nil
}

// FinishDeploy implements Store.
func (s *SQLStore) FinishDeploy(ctx context.Context, id uint64, status, errText string, versionID uint64) error {
	var ver, e any
	if versionID != 0 {
		ver = versionID
	}
	if errText != "" {
		e = errText
	}
	_, err := s.db.ExecContext(ctx, `UPDATE dns_deploys SET status = ?, error = ?, version_id = COALESCE(?, version_id), finished_at = CURRENT_TIMESTAMP(6) WHERE id = ?`,
		status, e, ver, id)
	return err
}

const deployCols = `id, COALESCE(job_id, 0), COALESCE(version_id, 0), source, status, COALESCE(error, ''), actor_name, zones, files, started_at, finished_at`

func scanDeploy(sc interface{ Scan(...any) error }) (DeployRecord, error) {
	var d DeployRecord
	var zones, files string
	var fin sql.NullTime
	if err := sc.Scan(&d.ID, &d.JobID, &d.VersionID, &d.Source, &d.Status, &d.Error, &d.ActorName, &zones, &files, &d.StartedAt, &fin); err != nil {
		return d, err
	}
	if fin.Valid {
		t := fin.Time
		d.FinishedAt = &t
	}
	if err := json.Unmarshal([]byte(zones), &d.Zones); err != nil {
		return d, fmt.Errorf("deployment %d: %w", d.ID, err)
	}
	if err := json.Unmarshal([]byte(files), &d.Files); err != nil {
		return d, fmt.Errorf("deployment %d: %w", d.ID, err)
	}
	return d, nil
}

// Deploys implements Store.
func (s *SQLStore) Deploys(ctx context.Context, limit int) ([]DeployRecord, error) {
	if limit <= 0 || limit > keepDeploys {
		limit = keepDeploys
	}
	rows, err := s.db.QueryContext(ctx, `SELECT `+deployCols+` FROM dns_deploys ORDER BY id DESC LIMIT ?`, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []DeployRecord{}
	for rows.Next() {
		d, err := scanDeploy(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, d)
	}
	return out, rows.Err()
}

// LastVerified implements Store.
func (s *SQLStore) LastVerified(ctx context.Context) (*DeployRecord, error) {
	d, err := scanDeploy(s.db.QueryRowContext(ctx, `SELECT `+deployCols+` FROM dns_deploys WHERE status = ? ORDER BY id DESC LIMIT 1`, DeployVerified))
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &d, nil
}

// Floors implements Store.
func (s *SQLStore) Floors(ctx context.Context) (map[string]uint32, error) {
	ds, err := s.Deploys(ctx, keepDeploys)
	if err != nil {
		return nil, err
	}
	return floorsOf(ds), nil
}

// floorsOf is the highest serial (RFC 1982) of each zone file over the
// attempts.
func floorsOf(ds []DeployRecord) map[string]uint32 {
	out := map[string]uint32{}
	for _, d := range ds {
		for _, z := range d.Zones {
			if cur, ok := out[z.Path]; !ok || int32(z.Serial-cur) > 0 {
				out[z.Path] = z.Serial
			}
		}
	}
	return out
}

func nonNil[T any](s []T) []T {
	if s == nil {
		return []T{}
	}
	return s
}
