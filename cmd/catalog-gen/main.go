// Command catalog-gen builds the settings catalog (internal/catalog/data)
// from the upstream sources of the component versions EasyDNS ships:
//
//   - chrony 4.8: every directive of doc/chrony.conf.adoc;
//   - BIND 9.20: every named.conf statement of the ARM reference
//     (doc/arm/reference.rst), with the grammar of doc/misc/options;
//   - Prometheus 2.53 (Ubuntu's package): every prometheus.yml key of the
//     configuration reference's grammar, and the command-line options
//     (/etc/default/prometheus) with Debian's default-settings patches;
//   - node_exporter 1.10 and bind_exporter 0.8: their command-line options
//     (/etc/default/prometheus-*-exporter), read from the Go sources'
//     kingpin flags with Debian's patches applied;
//   - Grafana 13.4: every grafana.ini key of conf/defaults.ini and
//     conf/sample.ini, explained by the configuration reference and the
//     authentication guides.
//
// Downloads are cached in -cache (never commit them). Output is
// deterministic, so re-running with the same pins produces identical files.
//
//	go run ./cmd/catalog-gen -cache /path/to/cache -out internal/catalog/data
package main

import (
	"bytes"
	"compress/gzip"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"log"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strings"
	"time"

	"github.com/Easy5GCore/EasyDNS/internal/catalog"
)

// Pinned upstream versions. Update these (and re-run) when EasyDNS
// moves to a new release of a component.
const (
	chronyVersion = "4.8"
	bindVersion   = "9.20.18"
)

var (
	chronyDoc     = "https://raw.githubusercontent.com/mlichvar/chrony/" + chronyVersion + "/doc/chrony.conf.adoc"
	bindReference = "https://gitlab.isc.org/isc-projects/bind9/-/raw/v" + bindVersion + "/doc/arm/reference.rst"
	bindGrammar   = "https://gitlab.isc.org/isc-projects/bind9/-/raw/v" + bindVersion + "/doc/misc/options"
)

func main() {
	cache := flag.String("cache", filepath.Join(os.TempDir(), "easydns-catalog-cache"), "download cache directory")
	out := flag.String("out", "internal/catalog/data", "output directory")
	only := flag.String("only", "", "comma-separated projects to build (default: all)")
	flag.Parse()
	log.SetFlags(0)
	if err := os.MkdirAll(*cache, 0o755); err != nil {
		log.Fatal(err)
	}
	f := &fetcher{dir: *cache}
	want := func(p string) bool {
		return *only == "" || slices.Contains(strings.Split(*only, ","), p)
	}
	built := map[string]*catalog.DataFile{}

	if want(catalog.Chrony) {
		df, err := buildChrony(f)
		if err != nil {
			log.Fatalf("chrony: %v", err)
		}
		built[catalog.Chrony] = df
	}
	if want(catalog.Bind) {
		df, err := buildBind(f)
		if err != nil {
			log.Fatalf("bind: %v", err)
		}
		built[catalog.Bind] = df
	}
	if want(catalog.Prometheus) {
		df, err := buildPrometheus(f)
		if err != nil {
			log.Fatalf("prometheus: %v", err)
		}
		built[catalog.Prometheus] = df
	}
	if want(catalog.NodeExporter) {
		df, err := buildNodeExporter(f)
		if err != nil {
			log.Fatalf("node exporter: %v", err)
		}
		built[catalog.NodeExporter] = df
	}
	if want(catalog.BindExporter) {
		df, err := buildBindExporter(f)
		if err != nil {
			log.Fatalf("bind exporter: %v", err)
		}
		built[catalog.BindExporter] = df
	}
	if want(catalog.Grafana) {
		df, err := buildGrafana(f)
		if err != nil {
			log.Fatalf("grafana: %v", err)
		}
		built[catalog.Grafana] = df
	}
	names := make([]string, 0, len(built))
	for n := range built {
		names = append(names, n)
	}
	sort.Strings(names)
	for _, name := range names {
		df := built[name]
		if err := write(filepath.Join(*out, name+".json.gz"), df); err != nil {
			log.Fatal(err)
		}
		log.Printf("%s %s: %d entries", df.Project, df.Version, len(df.Entries))
	}
}

// finalize normalises fields every source shares.
func finalize(e *catalog.Entry) {
	e.Description = strings.TrimSpace(e.Description)
	if e.Type == catalog.TypeEnum && e.Default == "" && e.DefaultText != "" {
		for _, v := range e.Values {
			if strings.HasPrefix(e.DefaultText, v) && (len(e.DefaultText) == len(v) || !isWordByte(e.DefaultText[len(v)])) {
				e.Default = v
				break
			}
		}
	}
	if strings.Trim(e.DefaultText, "\"'“”‘’") == e.Default {
		e.DefaultText = ""
	}
	if e.Impact == "" {
		e.Impact = catalog.ImpactRestart
	}
}

func isWordByte(c byte) bool {
	return c == '_' || c == '-' || c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9'
}

func write(path string, df *catalog.DataFile) error {
	for i := range df.Entries {
		finalize(&df.Entries[i])
	}
	sort.SliceStable(df.Entries, func(i, j int) bool { return df.Entries[i].Key < df.Entries[j].Key })
	raw, err := json.Marshal(df)
	if err != nil {
		return err
	}
	var buf bytes.Buffer
	zw, _ := gzip.NewWriterLevel(&buf, gzip.BestCompression)
	zw.ModTime = time.Time{} // deterministic output
	if _, err := zw.Write(raw); err != nil {
		return err
	}
	if err := zw.Close(); err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	return os.WriteFile(path, buf.Bytes(), 0o644)
}

// fetcher downloads URLs once into a cache directory.
type fetcher struct{ dir string }

func (f *fetcher) get(url string) ([]byte, error) {
	h := sha256.Sum256([]byte(url))
	p := filepath.Join(f.dir, hex.EncodeToString(h[:8])+"-"+filepath.Base(url))
	if b, err := os.ReadFile(p); err == nil {
		return b, nil
	}
	log.Printf("downloading %s", url)
	c := &http.Client{Timeout: 5 * time.Minute}
	resp, err := c.Get(url)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("GET %s: %s", url, resp.Status)
	}
	b, err := io.ReadAll(io.LimitReader(resp.Body, 256<<20))
	if err != nil {
		return nil, err
	}
	tmp := p + ".tmp"
	if err := os.WriteFile(tmp, b, 0o644); err != nil {
		return nil, err
	}
	return b, os.Rename(tmp, p)
}

// --- shared text helpers ---

var spaceRun = strings.NewReplacer("\t", " ", "\r", "")

// collapse normalises whitespace runs within a paragraph to single spaces.
func collapse(s string) string {
	return strings.Join(strings.Fields(spaceRun.Replace(s)), " ")
}
