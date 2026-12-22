package agentapi

import (
	"context"
	"net/http"
)

// BIND deployment of the DNS plan. easydns-api renders the files; the agent
// stages them in /run/easydns/stage/<id> (paths under /etc/bind,
// /var/lib/bind and /var/cache/bind rewritten into the stage), checks them
// with named-checkconf -z and named-checkzone, installs them (the set they
// replace is kept), reloads named the least disruptive way, verifies that
// every changed zone answers its new serial, and puts the previous set back
// when asked. Nothing the agent returns holds the content of keys.conf or
// of the DNSSEC key directory, and BIND's messages have secrets redacted.

// BindFile is one file of a rendered set: an absolute path under /etc/bind
// or the zone directory. keys.conf carries «secret:NAME» placeholders that
// the agent fills from the request's Secrets. The directories the files
// need (dnsplan.Directories) are created with their owners and modes.
type BindFile struct {
	Path    string `json:"path"`
	Content string `json:"content"`
	// Mode of the file; 0 = 0644. The owner is root, the group bind.
	Mode uint32 `json:"mode,omitempty"`
}

// BindZone is one zone file of a set.
type BindZone struct {
	// Zone without the trailing dot ("." is the root).
	Zone string `json:"zone"`
	// View serving this copy ("" without views).
	View string `json:"view,omitempty"`
	Path string `json:"path"`
	// Serial is the SOA serial the file carries.
	Serial uint32 `json:"serial"`
	// Changed: the zone's content changed (checked, reloaded and verified).
	Changed bool `json:"changed"`
	// Dynamic: the zone accepts updates; it is frozen around the write.
	Dynamic bool `json:"dynamic,omitempty"`
	// Redirect zones answer instead of NXDOMAIN: verified with rndc only.
	Redirect bool `json:"redirect,omitempty"`
	// Signed zones (DNSSEC, inline signing) may serve a serial above the
	// file's: named increments the signed copy's. A dynamic zone is marked
	// too: its journal holds the updates since its file.
	Signed bool `json:"signed,omitempty"`
}

// BindStageRequest stages a full rendered set.
type BindStageRequest struct {
	Files []BindFile `json:"files"`
	// Remove are files of the previous set the new one drops (the zone
	// files of removed zones): left out of the stage, deleted on apply.
	Remove []string `json:"remove,omitempty"`
	// Fresh are zone files of the set whose content comes from elsewhere
	// than this node's last rendering (a promotion takes a zone over from
	// the standby's copy): their journal and signed copies (.jnl, .signed,
	// .signed.jnl) are removed on apply, so named does not replay a stale
	// one onto them.
	Fresh []string `json:"fresh,omitempty"`
	// Seed are zones this node serves as primaries now that the new set
	// holds as standby secondaries (a demotion): their standby copies are
	// made from this node's own data on apply, before named loads them.
	Seed  []BindSeed `json:"seed,omitempty"`
	Zones []BindZone `json:"zones"`
	// Secrets fill the «secret:NAME» placeholders (TSIG secrets).
	Secrets map[string]string `json:"secrets,omitempty"`
}

// BindSeed is a zone whose standby copy is made from this node's own
// primary data on apply (a demotion): From is its zone file in ZoneDir,
// read with its journal (named-compilezone -j); Signed reads the signed
// copy (From.signed, with its journal) instead. named then serves this
// node's current data, not an older copy from an earlier standby spell,
// until the active node's next transfer.
type BindSeed struct {
	Zone   string `json:"zone"`
	View   string `json:"view,omitempty"`
	From   string `json:"from"`
	Signed bool   `json:"signed,omitempty"`
}

// BindStage is a staged set.
type BindStage struct {
	ID string `json:"id"`
	// Changed are the files whose staged content differs from the live
	// file (or that don't exist yet), and Removed the files to delete that
	// exist.
	Changed []string `json:"changed"`
	Removed []string `json:"removed"`
}

// BindStageRef names a staged set.
type BindStageRef struct {
	ID string `json:"id"`
}

// BindProblem is one finding of BIND's checks, without raw tool output.
type BindProblem struct {
	// Tool is named-checkconf or named-checkzone.
	Tool string `json:"tool"`
	// File is the live path the finding is about (the stage is never
	// named), Line its line when BIND gives one.
	File string `json:"file,omitempty"`
	Line int    `json:"line,omitempty"`
	// Zone (and View) the finding is about, when it is about a zone.
	Zone     string `json:"zone,omitempty"`
	View     string `json:"view,omitempty"`
	Message  string `json:"message"`
	Severity string `json:"severity"` // error | warning
}

// BindCheck is one BIND tool run.
type BindCheck struct {
	Command    string `json:"command"`
	OK         bool   `json:"ok"`
	DurationMS int64  `json:"duration_ms"`
}

// BindValidation is the outcome of BIND's checks of a staged set.
type BindValidation struct {
	OK       bool          `json:"ok"`
	Checks   []BindCheck   `json:"checks"`
	Problems []BindProblem `json:"problems"`
}

// BindApplyResult is what installing a staged set did.
type BindApplyResult struct {
	// Written and Removed are the files changed on disk; Unchanged counts
	// the files already as staged.
	Written   []string `json:"written"`
	Removed   []string `json:"removed"`
	Unchanged int      `json:"unchanged"`
	// Actions are what named was told, in order ("rndc reconfig",
	// "rndc reload example.net IN default", "systemctl enable named", ...).
	Actions []string `json:"actions"`
	// Started: named was enabled and started (the first deployment).
	Started bool `json:"started"`
	// Reload is how named took the change: none, zones, reconfig, full or
	// start.
	Reload string `json:"reload"`
}

// BindListener is an address named answers on.
type BindListener struct {
	Address string `json:"address"`
	Port    int    `json:"port,omitempty"`
}

// BindVerifyRequest checks named serves the zones.
type BindVerifyRequest struct {
	Listeners []BindListener `json:"listeners"`
	// Zones to check: each must answer its Serial with the aa flag on
	// every listener (zones of a view: rndc zonestatus only, as the view a
	// query from this host matches is not known) and rndc zonestatus must
	// show it loaded with that serial.
	Zones []BindZone `json:"zones"`
	// WaitSec is how long to wait for named to load them (default 20).
	WaitSec int `json:"wait_sec,omitempty"`
}

// BindZoneCheck is one check of a zone.
type BindZoneCheck struct {
	Zone string `json:"zone"`
	View string `json:"view,omitempty"`
	// Via is "rndc zonestatus" or the listener queried ("192.0.2.53#53").
	Via    string `json:"via"`
	Serial uint32 `json:"serial"`
	// AA and Rcode: the answer's authoritative flag and status (queries).
	AA      bool   `json:"aa,omitempty"`
	Rcode   string `json:"rcode,omitempty"`
	OK      bool   `json:"ok"`
	Message string `json:"message,omitempty"`
}

// BindVerification is the outcome of a verification.
type BindVerification struct {
	OK bool `json:"ok"`
	// NamedActive: named.service is active.
	NamedActive bool            `json:"named_active"`
	NamedState  string          `json:"named_state"`
	Checks      []BindZoneCheck `json:"checks"`
	// Problems say what failed, in words.
	Problems []string `json:"problems"`
}

// BindRestoreResult is what putting the previous set back did.
type BindRestoreResult struct {
	Restored []string `json:"restored"`
	Removed  []string `json:"removed"`
	Actions  []string `json:"actions"`
	// Stopped: the restored state had named stopped (a failed first
	// deployment): it was stopped and disabled again.
	Stopped bool `json:"stopped"`
}

// BindZoneStatusRequest asks named for the state of zones.
type BindZoneStatusRequest struct {
	Zones []BindZone `json:"zones"`
}

// BindZoneStatus is a zone's state in named (rndc zonestatus).
type BindZoneStatus struct {
	Zone   string `json:"zone"`
	View   string `json:"view,omitempty"`
	Loaded bool   `json:"loaded"`
	Serial uint32 `json:"serial"`
	Type   string `json:"type,omitempty"`
	// LastLoaded is BIND's "last loaded" time as it prints it.
	LastLoaded string `json:"last_loaded,omitempty"`
	Error      string `json:"error,omitempty"`
}

// BindZoneStatusResponse lists zone states.
type BindZoneStatusResponse struct {
	NamedActive bool             `json:"named_active"`
	Zones       []BindZoneStatus `json:"zones"`
}

// BindStage stages a rendered set.
func (c *Client) BindStage(ctx context.Context, req BindStageRequest) (*BindStage, error) {
	var out BindStage
	return &out, c.do(ctx, http.MethodPost, "/v1/bind/stage", req, &out)
}

// BindValidate runs BIND's checks on a staged set.
func (c *Client) BindValidate(ctx context.Context, id string) (*BindValidation, error) {
	var out BindValidation
	return &out, c.do(ctx, http.MethodPost, "/v1/bind/validate", BindStageRef{ID: id}, &out)
}

// BindApply installs a staged set (it must have passed BindValidate) and
// reloads named; the set it replaces is kept for BindRestore.
func (c *Client) BindApply(ctx context.Context, id string) (*BindApplyResult, error) {
	var out BindApplyResult
	return &out, c.do(ctx, http.MethodPost, "/v1/bind/apply", BindStageRef{ID: id}, &out)
}

// BindVerify checks named serves the zones.
func (c *Client) BindVerify(ctx context.Context, req BindVerifyRequest) (*BindVerification, error) {
	var out BindVerification
	return &out, c.do(ctx, http.MethodPost, "/v1/bind/verify", req, &out)
}

// BindRestore puts back the set an apply of id replaced and reloads named.
func (c *Client) BindRestore(ctx context.Context, id string) (*BindRestoreResult, error) {
	var out BindRestoreResult
	return &out, c.do(ctx, http.MethodPost, "/v1/bind/restore", BindStageRef{ID: id}, &out)
}

// BindDiscard removes a staged set (the previous set an apply kept stays).
func (c *Client) BindDiscard(ctx context.Context, id string) error {
	return c.do(ctx, http.MethodPost, "/v1/bind/discard", BindStageRef{ID: id}, nil)
}

// BindZoneStatus reports zones' state in named.
func (c *Client) BindZoneStatus(ctx context.Context, req BindZoneStatusRequest) (*BindZoneStatusResponse, error) {
	var out BindZoneStatusResponse
	return &out, c.do(ctx, http.MethodPost, "/v1/bind/zonestatus", req, &out)
}

// BindZoneRef names a zone (and its view) in named.
type BindZoneRef struct {
	Zone string `json:"zone"`
	View string `json:"view,omitempty"`
}

// BindZoneCopy is a standby node's copy of a zone it holds as a secondary
// of the active node (dnsplan.StandbyDir), as zone file text: named writes
// its journal into it first (rndc sync -clean).
type BindZoneCopy struct {
	Zone string `json:"zone"`
	View string `json:"view,omitempty"`
	// Exists is false when there is no copy (never transferred).
	Exists bool `json:"exists"`
	// Serial is the copy's SOA serial.
	Serial uint32 `json:"serial,omitempty"`
	// Text is the copy as zone file text (one record per line, fully
	// qualified: named-compilezone -s full). Zone data only: never key
	// material.
	Text string `json:"text,omitempty"`
	// Note says what could not be done (the sync, when named does not
	// hold the zone): the copy is the file as it was.
	Note string `json:"note,omitempty"`
}

// BindRetransferRequest asks named to transfer secondary zones again.
type BindRetransferRequest struct {
	Zones []BindZoneRef `json:"zones"`
}

// BindRetransferResult is one zone's rndc retransfer.
type BindRetransferResult struct {
	Zone  string `json:"zone"`
	View  string `json:"view,omitempty"`
	OK    bool   `json:"ok"`
	Error string `json:"error,omitempty"`
}

// BindRetransferResponse lists the retransfers.
type BindRetransferResponse struct {
	Zones []BindRetransferResult `json:"zones"`
}

// BindZoneCopy reads this standby node's copy of a zone (see BindZoneCopy).
func (c *Client) BindZoneCopy(ctx context.Context, ref BindZoneRef) (*BindZoneCopy, error) {
	var out BindZoneCopy
	return &out, c.do(ctx, http.MethodPost, "/v1/bind/zonecopy", ref, &out)
}

// BindRetransfer has named transfer secondary zones again (rndc
// retransfer), each on its own.
func (c *Client) BindRetransfer(ctx context.Context, req BindRetransferRequest) (*BindRetransferResponse, error) {
	var out BindRetransferResponse
	return &out, c.do(ctx, http.MethodPost, "/v1/bind/retransfer", req, &out)
}

// LookupTypes are the record types a lookup may ask for.
var LookupTypes = []string{"A", "AAAA", "ANY", "CAA", "CDNSKEY", "CDS", "CNAME", "DNSKEY", "DS", "HTTPS", "MX", "NAPTR",
	"NS", "NSEC", "NSEC3PARAM", "PTR", "RRSIG", "SOA", "SRV", "SVCB", "TLSA", "TXT"}

// BindLookupRequest asks a DNS server one question with dig.
type BindLookupRequest struct {
	// Server is the IP address asked (a listener of this host or any
	// other server).
	Server string `json:"server"`
	// Port; 0 = 53.
	Port int    `json:"port,omitempty"`
	Name string `json:"name"`
	Type string `json:"type"`
	// DNSSEC sets the DO bit (+dnssec): signatures come back.
	DNSSEC bool `json:"dnssec,omitempty"`
	// NoRec clears the RD bit (+norec): the server answers from what it
	// holds and doesn't recurse.
	NoRec bool `json:"norec,omitempty"`
	// TCP asks over TCP (+tcp) instead of UDP.
	TCP bool `json:"tcp,omitempty"`
	// Key names a deployed TSIG key (keys.conf) that signs the query; its
	// secret never leaves the host.
	Key string `json:"key,omitempty"`
}

// BindLookupRecord is one record of an answer.
type BindLookupRecord struct {
	Name  string `json:"name"`
	TTL   uint32 `json:"ttl"`
	Class string `json:"class"`
	Type  string `json:"type"`
	Data  string `json:"data"`
}

// BindLookupEDNS is the answer's EDNS pseudo-section.
type BindLookupEDNS struct {
	Version int      `json:"version"`
	Flags   []string `json:"flags"`
	UDP     int      `json:"udp"`
}

// BindLookupResult is dig's answer, parsed; never key material (a TSIG
// pseudo-section is reduced to Signed).
type BindLookupResult struct {
	// Command is the dig command line, the key file shown as "(key NAME)".
	Command []string `json:"command"`
	Server  string   `json:"server"`
	Port    int      `json:"port"`
	// Protocol is UDP or TCP.
	Protocol string `json:"protocol,omitempty"`
	// Status is the response code (NOERROR, NXDOMAIN, SERVFAIL, REFUSED…).
	Status string `json:"status,omitempty"`
	Opcode string `json:"opcode,omitempty"`
	// Flags are the header flags of the response (qr aa tc rd ra ad cd).
	Flags      []string           `json:"flags"`
	Question   []BindLookupRecord `json:"question"`
	Answer     []BindLookupRecord `json:"answer"`
	Authority  []BindLookupRecord `json:"authority"`
	Additional []BindLookupRecord `json:"additional"`
	EDNS       *BindLookupEDNS    `json:"edns,omitempty"`
	// Signed: the response carried a TSIG signature.
	Signed bool `json:"signed,omitempty"`
	// RTTMs is the time between query and response as dig reports it;
	// DurationMs the whole dig run.
	RTTMs       int64 `json:"rtt_ms"`
	DurationMs  int64 `json:"duration_ms"`
	MessageSize int   `json:"message_size,omitempty"`
	// Notes are dig's remarks (";; …" lines, such as a TSIG that didn't
	// verify).
	Notes []string `json:"notes,omitempty"`
	// Error is why no answer came (dig's message: timed out, no servers
	// could be reached…).
	Error string `json:"error,omitempty"`
}

// BindLookup asks a DNS server one question with dig.
func (c *Client) BindLookup(ctx context.Context, req BindLookupRequest) (*BindLookupResult, error) {
	var out BindLookupResult
	return &out, c.do(ctx, http.MethodPost, "/v1/bind/lookup", req, &out)
}
