// Package hapeer is the pair deploy's channel between the two nodes of an
// EasyDNS high-availability pair: the active node asks its standby, over the
// encrypted pair link (ha0), to render the DNS configuration from the
// replicated database, and reads the standby's report.
//
// On the standby the request and the report are two files in Dir (owned by
// the easydns user): the API writes render-request.json and starts
// easydns-ha-render.service through the agent; the render (easydns-api
// -ha-render-standby) reads the request, waits for replication to reach the
// request's GTID, renders, and writes render-status.json, which the API
// returns to the active node.
//
// The request is authenticated with a token both nodes derive from the pair
// key (DeriveToken; the agent derives it, the pair key never leaves the
// agent) and accepted only on the pair link from the peer's link address.
// The active node reaches the standby at https://<peer link>:<API port>: it
// reads the peer's signed endpoint record there (package haendpoint), checks
// its MAC with the pair's endpoint key, and pins the CA the record vouches
// for.
package hapeer

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"time"
)

// Dir holds the standby render's request and report.
const Dir = "/var/lib/easydns/ha"

// Files are the request and the report (tests point them elsewhere).
var Files = struct{ Request, Status string }{
	Request: filepath.Join(Dir, "render-request.json"),
	Status:  filepath.Join(Dir, "render-status.json"),
}

// PathRender is the standby render's endpoint on the standby's API: POST
// starts a render and waits for it, GET returns the last report.
const PathRender = "/api/v1/ha/standby/render"

// tokenInfo separates the render token from the pair key's other uses.
const tokenInfo = "easydns-standby-render-v1"

// DeriveToken is the standby render token: HMAC-SHA256 of tokenInfo under
// the pair key, hex. Only the agent calls it (it holds the pair key).
func DeriveToken(pairKey []byte) string {
	m := hmac.New(sha256.New, pairKey)
	m.Write([]byte(tokenInfo))
	return hex.EncodeToString(m.Sum(nil))
}

// Render states.
const (
	StateStarted = "started"
	StateDone    = "done"
	StateFailed  = "failed"
)

// RenderRequest asks the standby to render the DNS configuration.
type RenderRequest struct {
	ID        string    `json:"id" maxLength:"64" pattern:"^[A-Za-z0-9._-]{1,64}$" doc:"The request's id (the active node's choice): the report carries it back"`
	GTID      string    `json:"gtid,omitempty" required:"false" maxLength:"4096" doc:"MariaDB GTID position the active node wrote the version at: the standby waits for replication to reach it (60 s) before it renders"`
	Version   uint64    `json:"version" doc:"The DNS version in force on the active node (the deployed version id)"`
	Requested time.Time `json:"requested,omitzero" required:"false" doc:"When the standby took the request (set by the standby)"`
}

// idRe is what a request id may be.
var idRe = regexp.MustCompile(`^[A-Za-z0-9._-]{1,64}$`)

// gtidRe is a MariaDB GTID list (domain-server-sequence, comma separated).
var gtidRe = regexp.MustCompile(`^\d+-\d+-\d+(,\s*\d+-\d+-\d+)*$`)

// Validate checks a request's id and GTID.
func (r RenderRequest) Validate() error {
	if !idRe.MatchString(r.ID) {
		return errors.New("id: 1-64 letters, digits, '.', '_' or '-'")
	}
	if r.GTID != "" && (len(r.GTID) > 4096 || !gtidRe.MatchString(r.GTID)) {
		return errors.New("gtid: a MariaDB GTID position (domain-server-sequence, comma separated)")
	}
	return nil
}

// ZoneSerial is one zone the standby renders, with its serial.
type ZoneSerial struct {
	Zone   string `json:"zone" example:"example.net"`
	View   string `json:"view,omitempty" required:"false"`
	Serial uint32 `json:"serial" example:"2026122201"`
}

// RenderStatus is the standby's report on its last render.
type RenderStatus struct {
	ID       string       `json:"id" doc:"The request's id (empty for a render the timer started)"`
	State    string       `json:"state" enum:"started,done,failed"`
	Started  time.Time    `json:"started"`
	Finished *time.Time   `json:"finished,omitempty" required:"false"`
	GTID     string       `json:"gtid,omitempty" required:"false" doc:"The GTID position waited for"`
	Version  uint64       `json:"version" doc:"The DNS version requested"`
	Zones    []ZoneSerial `json:"zones" doc:"The zones the standby serves after the render, with their serials"`
	Lines    []string     `json:"lines" doc:"What the render did, one line per step (never a key or a secret)"`
	Error    string       `json:"error,omitempty" required:"false"`
}

// Final reports whether the render ended (done or failed).
func (s RenderStatus) Final() bool { return s.State == StateDone || s.State == StateFailed }

// Why a pair is degraded (PairState.ReasonCode).
const (
	ReasonPeerLost          = "peer_lost"
	ReasonUnreachable       = "unreachable"
	ReasonRenderFailed      = "render_failed"
	ReasonReplicationBehind = "replication_behind"
	ReasonSerialMismatch    = "serial_mismatch"
	ReasonTimeout           = "timeout"
)

// PairState is the pair deploy's state as the active node sees it (GET
// /ha/status, pair).
type PairState struct {
	Degraded   bool       `json:"degraded" doc:"True when the standby does not serve the DNS version in force (a render failed or is behind); the active node serves on"`
	Reason     string     `json:"reason,omitempty" required:"false" doc:"Why the pair is degraded, in words"`
	ReasonCode string     `json:"reason_code" enum:"peer_lost,unreachable,render_failed,replication_behind,serial_mismatch,timeout," doc:"Why the pair is degraded: peer_lost (the HA controller hears the standby on neither path), unreachable (the standby's API can't be reached over the pair link), render_failed (the standby's rendering failed), replication_behind (the standby's database had not reached the version), serial_mismatch (the standby serves other serials than the active node), timeout (the standby did not finish rendering in time); empty when not degraded"`
	Since      *time.Time `json:"since,omitempty" required:"false" doc:"Since when the pair is degraded"`
	Version    uint64     `json:"version" doc:"The DNS version deployed on the active node"`
	// Zones are the active node's verified zones and serials.
	Zones   []ZoneSerial  `json:"zones" doc:"The zones the active node serves as their primary in the version in force, with the serials it verified (compare with standby.zones: a zone the standby holds as a secondary of the active node, signed or dynamic, may show another serial while it transfers)"`
	Standby *RenderStatus `json:"standby,omitempty" required:"false" doc:"The last render report the active node got from its standby"`
}

// ReadRequest reads the pending request (ok false: none).
func ReadRequest(path string) (RenderRequest, bool, error) {
	var r RenderRequest
	ok, err := readJSON(path, &r)
	return r, ok, err
}

// WriteRequest writes the request.
func WriteRequest(path string, r RenderRequest) error { return writeJSON(path, r) }

// ReadStatus reads the last report (ok false: none).
func ReadStatus(path string) (RenderStatus, bool, error) {
	var s RenderStatus
	ok, err := readJSON(path, &s)
	if ok && s.Zones == nil {
		s.Zones = []ZoneSerial{}
	}
	if ok && s.Lines == nil {
		s.Lines = []string{}
	}
	return s, ok, err
}

// WriteStatus writes the report.
func WriteStatus(path string, s RenderStatus) error {
	if s.Zones == nil {
		s.Zones = []ZoneSerial{}
	}
	if s.Lines == nil {
		s.Lines = []string{}
	}
	return writeJSON(path, s)
}

// RemoveRequest removes the request if it is still the one with id (a newer
// request stays for the next render).
func RemoveRequest(path, id string) error {
	r, ok, err := ReadRequest(path)
	if err != nil || !ok || r.ID != id {
		return err
	}
	if err := os.Remove(path); err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	return nil
}

func readJSON(path string, v any) (bool, error) {
	b, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	if err := json.Unmarshal(b, v); err != nil {
		return false, fmt.Errorf("%s: %w", path, err)
	}
	return true, nil
}

// writeJSON replaces path atomically (mode 0640: the easydns user and its
// group).
func writeJSON(path string, v any) error {
	b, err := json.MarshalIndent(v, "", "  ")
	if err != nil {
		return err
	}
	tmp, err := os.CreateTemp(filepath.Dir(path), "."+filepath.Base(path)+".*")
	if err != nil {
		return err
	}
	name := tmp.Name()
	defer func() { _ = os.Remove(name) }()
	if _, err := tmp.Write(append(b, '\n')); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Chmod(0o640); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	return os.Rename(name, path)
}
