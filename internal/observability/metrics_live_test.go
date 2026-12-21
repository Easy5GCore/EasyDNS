package observability

import (
	"context"
	"encoding/json"
	"net/http"
	"net/url"
	"os"
	"regexp"
	"sort"
	"strings"
	"testing"
	"time"
)

// conditionalMetrics are metrics a healthy appliance exposes only in some
// states; the live test reports them as absent but doesn't fail.
var conditionalMetrics = []struct {
	re  *regexp.Regexp
	why string
}{
	{regexp.MustCompile(`^frr_`), "dynamic routing is off (L2 networking): the FRR exporter isn't scraped"},
	// BIND's resolver statistics and zone serials need BIND running with
	// its statistics channel on 127.0.0.1:8053.
	{regexp.MustCompile(`^bind_(resolver_|zone_serial|boot_time|recursive_clients|response_rcodes|responses_total|query_|incoming_)`),
		"BIND is not running or has not answered a query yet"},
}

// TestDashboardMetricsLive checks the dashboards against a running
// appliance's Prometheus: every query must evaluate without an error, and
// every metric a query names must be one Prometheus has ingested, unless
// it is one that appears only in some states (conditionalMetrics, reported
// in the log). It is skipped unless EASYDNS_PROMETHEUS_URL names the
// Prometheus to ask (on an appliance http://127.0.0.1:9090; from a
// workstation through an SSH tunnel).
func TestDashboardMetricsLive(t *testing.T) {
	base := strings.TrimRight(os.Getenv("EASYDNS_PROMETHEUS_URL"), "/")
	if base == "" {
		t.Skip("EASYDNS_PROMETHEUS_URL not set")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	getJSON := func(path string, v url.Values, out any) error {
		req, _ := http.NewRequestWithContext(ctx, http.MethodGet, base+path+"?"+v.Encode(), nil)
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			return err
		}
		defer resp.Body.Close()
		return json.NewDecoder(resp.Body).Decode(out)
	}
	var names struct {
		Status string   `json:"status"`
		Data   []string `json:"data"`
	}
	if err := getJSON("/api/v1/label/__name__/values", url.Values{}, &names); err != nil || names.Status != "success" {
		t.Fatalf("metric names: %v (%s)", err, names.Status)
	}
	live := map[string]bool{}
	for _, n := range names.Data {
		live[n] = true
	}

	ds, err := Dashboards()
	if err != nil {
		t.Fatal(err)
	}
	type query struct{ board, panel, expr string }
	var queries []query
	for _, d := range ds {
		var board struct {
			Panels []panel `json:"panels"`
		}
		if err := json.Unmarshal(d.JSON, &board); err != nil {
			t.Fatal(err)
		}
		var walk func([]panel)
		walk = func(ps []panel) {
			for _, p := range ps {
				walk(p.Panels)
				for _, q := range p.Targets {
					queries = append(queries, query{d.UID, p.Title, q.Expr})
				}
			}
		}
		walk(board.Panels)
	}

	absent := map[string]string{} // name -> why
	for _, q := range queries {
		expr := strings.NewReplacer("$__rate_interval", "1m", "$__range", "1h", "$__interval", "15s").Replace(q.expr)
		var r struct {
			Status string `json:"status"`
			Error  string `json:"error"`
		}
		if err := getJSON("/api/v1/query", url.Values{"query": {expr}}, &r); err != nil {
			t.Fatalf("%s %q: %v", q.board, q.panel, err)
		}
		if r.Status != "success" {
			t.Errorf("%s %q: query %q failed: %s", q.board, q.panel, expr, r.Error)
		}
		for _, n := range metricNames(q.expr) {
			if live[n] {
				continue
			}
			why := ""
			for _, c := range conditionalMetrics {
				if c.re.MatchString(n) {
					why = c.why
					break
				}
			}
			if why == "" {
				t.Errorf("%s %q: metric %s is not exposed by any target", q.board, q.panel, n)
				continue
			}
			absent[n] = why
		}
	}
	missing := make([]string, 0, len(absent))
	for n, why := range absent {
		missing = append(missing, n+" ("+why+")")
	}
	sort.Strings(missing)
	t.Logf("%d queries evaluated; %d metrics live; %d absent in this state:\n  %s", len(queries), len(live), len(missing), strings.Join(missing, "\n  "))
}
