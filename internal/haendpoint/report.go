package haendpoint

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"crypto/tls"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"
)

// ReportPath is the signed status report each node serves without a
// sign-in, active or not: what this node itself sees of EasyDNS's BGP
// sessions. The standby has no database and no sign-in, so the active node
// asks it here (the report holds no secret; the MAC says it is the peer's).
const ReportPath = "/api/v1/ha/ims-report"

const reportInfo = "easydns-ha-ims-report-v1"

// Signed is a report with its MAC. Report is the exact JSON the MAC covers.
type Signed struct {
	Report json.RawMessage `json:"report" doc:"The node's report (JSON)"`
	MAC    string          `json:"mac" doc:"HMAC-SHA256 over the report's bytes with a key derived from the pair key (hex)"`
}

// ClusterReportPath is the active node's signed cluster view (the EasyCore
// cluster model with EasyDNS's own pair): what the standby, which cannot read
// the core, serves as its own. Its MAC has its own context, so a report of
// another kind never verifies as this one.
const ClusterReportPath = "/api/v1/ha/cluster-report"

const clusterReportInfo = "easydns-ha-cluster-report-v1"

// NodeReportPath is each node's own facts, signed, served without a sign-in
// by the active node and the standby alike: the version it runs and whether
// it hears its peer on the pair link. The active node reads the standby's
// here (the standby has no database, so the cluster view cannot hold it).
const NodeReportPath = "/api/v1/ha/node-report"

const nodeReportInfo = "easydns-ha-node-report-v1"

// NodeReport is what a node says about itself.
type NodeReport struct {
	Node    string `json:"node" doc:"The node: a or b"`
	Version string `json:"version" doc:"The EasyDNS version it runs"`
	// LinkUp is whether this node heard its peer on the pair link recently.
	LinkUp bool `json:"link_up" doc:"This node hears its peer on the pair link (ha0)"`
}

func reportMAC(key, report []byte) string { return infoMAC(reportInfo, key, report) }

func infoMAC(info string, key, report []byte) string {
	m := hmac.New(sha256.New, key)
	m.Write([]byte(info + "\n"))
	m.Write(report)
	return hex.EncodeToString(m.Sum(nil))
}

// SignReport marshals v and signs it.
func SignReport(key []byte, v any) (Signed, error) { return signWith(reportInfo, key, v) }

// SignClusterReport marshals v and signs it as a cluster report.
func SignClusterReport(key []byte, v any) (Signed, error) { return signWith(clusterReportInfo, key, v) }

// SignNodeReport marshals v and signs it as a node report.
func SignNodeReport(key []byte, v NodeReport) (Signed, error) {
	return signWith(nodeReportInfo, key, v)
}

// VerifyNodeReport checks the MAC of a node report.
func VerifyNodeReport(key []byte, s Signed) error { return verifyWith(nodeReportInfo, key, s) }

// FetchNodeReport reads the peer's signed node report.
func FetchNodeReport(ctx context.Context, base string, key []byte, out *NodeReport) error {
	return fetchSigned(ctx, base, NodeReportPath, 3*time.Second, key, VerifyNodeReport, out)
}

func signWith(info string, key []byte, v any) (Signed, error) {
	b, err := json.Marshal(v)
	if err != nil {
		return Signed{}, err
	}
	return Signed{Report: b, MAC: infoMAC(info, key, b)}, nil
}

// VerifyReport checks the MAC.
func VerifyReport(key []byte, s Signed) error { return verifyWith(reportInfo, key, s) }

// VerifyClusterReport checks the MAC of a cluster report.
func VerifyClusterReport(key []byte, s Signed) error { return verifyWith(clusterReportInfo, key, s) }

func verifyWith(info string, key []byte, s Signed) error {
	got, err := hex.DecodeString(s.MAC)
	if err != nil || len(got) != sha256.Size {
		return ErrMAC
	}
	w, _ := hex.DecodeString(infoMAC(info, key, s.Report))
	if !hmac.Equal(got, w) {
		return ErrMAC
	}
	return nil
}

// FetchReport reads the peer's signed report at base (https://host:port),
// checks its MAC and decodes it into out. The peer's certificate is not
// checked: the MAC under the pair-derived key is what authenticates it, and
// the report is read-only information.
func FetchReport(ctx context.Context, base string, key []byte, out any) error {
	return fetchSigned(ctx, base, ReportPath, 3*time.Second, key, VerifyReport, out)
}

// FetchClusterReport reads the active node's signed cluster report (the
// active node may take a few seconds to read the core).
func FetchClusterReport(ctx context.Context, base string, key []byte, out any) error {
	return fetchSigned(ctx, base, ClusterReportPath, 12*time.Second, key, VerifyClusterReport, out)
}

func fetchSigned(ctx context.Context, base, path string, timeout time.Duration, key []byte, verify func([]byte, Signed) error, out any) error {
	hc := &http.Client{Timeout: timeout, Transport: &http.Transport{
		TLSClientConfig: &tls.Config{InsecureSkipVerify: true, MinVersion: tls.VersionTLS12}}} //nolint:gosec // authenticated by the MAC
	defer hc.CloseIdleConnections()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, strings.TrimSuffix(base, "/")+path, nil)
	if err != nil {
		return err
	}
	req.Header.Set("Accept", "application/json")
	resp, err := hc.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	raw, err := io.ReadAll(io.LimitReader(resp.Body, 256<<10))
	if err != nil {
		return err
	}
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("%s: HTTP %d", path, resp.StatusCode)
	}
	var s Signed
	if err := json.Unmarshal(raw, &s); err != nil {
		return err
	}
	if err := verify(key, s); err != nil {
		return err
	}
	if len(s.Report) == 0 {
		return errors.New("empty report")
	}
	return json.Unmarshal(s.Report, out)
}
