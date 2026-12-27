package backup

import (
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/json"
	"encoding/pem"
	"errors"
	"fmt"
	"io"
	"math/big"
	"net"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/Easy5GCore/EasyDNS/internal/agentapi"
	"github.com/Easy5GCore/EasyDNS/internal/dnsplan"
)

// itemsDB dumps a fixed SQL text, as mariadb-dump would write it.
type itemsDB struct {
	mu    sync.Mutex
	sql   string
	dumps int
}

func (d *itemsDB) Databases(context.Context) ([]string, error) { return []string{"easydns"}, nil }
func (d *itemsDB) Size(context.Context, string) (int64, error) { return 100, nil }
func (d *itemsDB) Dump(_ context.Context, _ string, _ []string, w io.Writer) error {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.dumps++
	_, err := io.WriteString(w, d.sql)
	return err
}
func (d *itemsDB) Load(context.Context, io.Reader) error {
	panic("a mock restore must never load a dump")
}
func (d *itemsDB) Query(context.Context, string) (string, error) { return "1\n", nil }

func (d *itemsDB) set(s string) { d.mu.Lock(); d.sql = s; d.mu.Unlock() }

const (
	secPassHash = "$argon2id$v=19$m=65536$SECRETSALT1$SECRETPASSHASH1"
	secTokHash  = "TOKENHASH0123456789abcdef0123456789"
	secTSIG     = "dGVzdC1vbmx5LXRzaWctc2VjcmV0LW5vdC1yZWFs"
	secTSIGNew  = "bmV3LXRzaWctc2VjcmV0LW5vdC1yZWFsLW9ubHk="
	secCipher   = "CIPHERTEXTOFTSIGSECRET0001"
	secRNDC     = "cm5kYy1rZXktc2VjcmV0LW9ubHk="
	secDNSSEC   = "PRIVATEEXPONENTBYTESOFTHEDNSSECKEY"
	secKEK      = "00112233445566778899aabbccddeeff00112233445566778899aabbccddeeff"
	secYAMLPass = "hunter2-yaml-password"
)

func planJSON(t *testing.T, ttl uint32, extraRecord bool) string {
	t.Helper()
	recs := []dnsplan.RRSet{{Owner: "www", Type: "A", Data: []string{"192.0.2.10"}, Origin: dnsplan.Origin{Kind: dnsplan.OriginAdmin}}}
	if extraRecord {
		recs = append(recs, dnsplan.RRSet{Owner: "api", Type: "A", Data: []string{"192.0.2.11"}, Origin: dnsplan.Origin{Kind: dnsplan.OriginAdmin}})
	}
	p := dnsplan.Plan{Schema: dnsplan.SchemaVersion, Zones: []dnsplan.Zone{{Name: "example.net", Type: "primary", DefaultTTL: ttl,
		SOA: &dnsplan.SOA{MName: "ns1.example.net.", RName: "hostmaster.example.net.", Refresh: 3600, Retry: 600, Expire: 604800, Minimum: 300}, Records: recs}}}
	b, err := json.Marshal(map[string]any{"plan": p, "applied": p, "saved": true, "deployed": true})
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func appSQL(users, tokens, plan string) string {
	return "-- MariaDB dump\n/*M!999999\\- enable the sandbox mode */\nDROP DATABASE IF EXISTS `easydns`;\nUSE `easydns`;\n" +
		"DROP TABLE IF EXISTS `users`;\nCREATE TABLE `users` (\n  `id` bigint(20) NOT NULL AUTO_INCREMENT,\n  `username` varchar(64) NOT NULL,\n  `password_hash` varchar(255) NOT NULL,\n  `disabled` tinyint(1) NOT NULL,\n  PRIMARY KEY (`id`)\n) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4;\n" +
		"LOCK TABLES `users` WRITE;\nINSERT INTO `users` VALUES " + users + ";\nUNLOCK TABLES;\n" +
		"DROP TABLE IF EXISTS `api_tokens`;\nCREATE TABLE `api_tokens` (\n  `id` bigint(20) NOT NULL,\n  `name` varchar(64) NOT NULL,\n  `token_hash` varbinary(64) NOT NULL,\n  `permissions` longtext DEFAULT NULL,\n  PRIMARY KEY (`id`)\n) ENGINE=InnoDB;\n" +
		"INSERT INTO `api_tokens` VALUES " + tokens + ";\n" +
		"DROP TABLE IF EXISTS `secrets`;\nCREATE TABLE `secrets` (\n  `name` varchar(128) NOT NULL,\n  `ciphertext` blob NOT NULL,\n  PRIMARY KEY (`name`)\n) ENGINE=InnoDB;\n" +
		"INSERT INTO `secrets` VALUES ('tsig/xfr',0x" + fmt.Sprintf("%x", secCipher) + ");\n" +
		"DROP TABLE IF EXISTS `app_settings`;\nCREATE TABLE `app_settings` (\n  `name` varchar(64) NOT NULL,\n  `value` blob NOT NULL,\n  PRIMARY KEY (`name`)\n) ENGINE=InnoDB;\n" +
		"INSERT INTO `app_settings` VALUES ('dns.plan',0x" + fmt.Sprintf("%x", plan) + "),('smtp',0x" + fmt.Sprintf("%x", `{"host":"mail","password":"`+secYAMLPass+`"}`) + ");\n" +
		"DROP TABLE IF EXISTS `sessions`;\nCREATE TABLE `sessions` (\n  `id_hash` varchar(64) NOT NULL,\n  PRIMARY KEY (`id_hash`)\n) ENGINE=InnoDB;\n"
}
func testKeyAndCert(t *testing.T) (keyPEM, certPEM string) {
	t.Helper()
	k, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	der, err := x509.MarshalECPrivateKey(k)
	if err != nil {
		t.Fatal(err)
	}
	tpl := &x509.Certificate{SerialNumber: big.NewInt(7), Subject: pkix.Name{CommonName: "amf.test.example"}, NotBefore: time.Now(),
		NotAfter: time.Date(2031, 1, 2, 3, 4, 5, 0, time.UTC), DNSNames: []string{"amf.test.example"}, IPAddresses: []net.IP{net.ParseIP("192.0.2.9")}}
	cder, err := x509.CreateCertificate(rand.Reader, tpl, tpl, &k.PublicKey, k)
	if err != nil {
		t.Fatal(err)
	}
	return string(pem.EncodeToMemory(&pem.Block{Type: "EC PRIVATE KEY", Bytes: der})), string(pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: cder}))
}

type mockRig struct {
	e    *Engine
	root string
	db   *itemsDB
	kek  *fakeKEK
	ctx  context.Context
	pass string
	t    *testing.T
}

func newMockRig(t *testing.T) (*mockRig, string) {
	t.Helper()
	root := t.TempDir()
	keyPEM, certPEM := testKeyAndCert(t)
	write(t, root+"/etc/hostname", "dns-test\n")
	write(t, root+"/etc/machine-id", "0123456789abcdef\n")
	write(t, root+"/etc/easydns/easydns.yaml", "listen: backup-host\n")
	write(t, root+"/var/lib/easydns/net/tx.json", "backup net\n")
	write(t, root+"/var/lib/easydns/tls/ui.key", keyPEM)
	write(t, root+"/var/lib/easydns/tls/ui.crt", certPEM)
	write(t, root+"/etc/bind/named.conf.options", "options {\n  listen-on { 192.0.2.53; };\n  recursion no;\n};\n")
	write(t, root+"/etc/bind/named.conf.local", "zone \"example.net\" { type primary; file \"/var/lib/bind/easydns/db.example.net\"; };\n")
	write(t, root+"/etc/bind/rndc.key", "key \"rndc-key\" {\n  algorithm hmac-sha256;\n  secret \""+secRNDC+"\";\n};\n")
	write(t, root+"/var/lib/bind/easydns/keys.conf", "key \"xfr\" {\n    algorithm hmac-sha256;\n    secret \""+secTSIG+"\";\n};\n")
	write(t, root+"/var/lib/bind/easydns/Kexample.net.+013+11111.private", "Private-key-format: v1.3\nPrivateExponent: "+secDNSSEC+"\n")
	write(t, root+"/var/lib/bind/easydns/db.example.net", "zone v1\n")
	write(t, root+"/etc/chrony/chrony.conf", "chrony v1\n")
	write(t, root+"/var/lib/grafana/grafana.db", "grafana v1")
	db := &itemsDB{}
	db.set(appSQL("(1,'admin','"+secPassHash+"',0),(2,'viewer','h2',0),(3,'gone','h3',1)", "(1,'ci',0x"+fmt.Sprintf("%x", secTokHash)+",'[\"a\"]')", planJSON(t, 3600, false)))
	kek := &fakeKEK{b: []byte(secKEK)}
	r := &mockRig{root: root, db: db, kek: kek, ctx: context.Background(), pass: randHex(16), t: t}
	r.e = &Engine{Dir: filepath.Join(root, "backups"), Root: root, DB: db, Units: &fakeUnits{}, KEK: kek, Version: "1.0.0", RAMDir: t.TempDir()}
	if err := r.e.Init(); err != nil {
		t.Fatal(err)
	}
	info, err := r.e.Create(r.ctx, CreateOptions{Passphrase: r.pass}, nil)
	if err != nil {
		t.Fatal(err)
	}
	return r, info.Name
}

func byName(items []agentapi.MockItem) map[string]agentapi.MockItem {
	m := map[string]agentapi.MockItem{}
	for _, it := range items {
		m[it.Name] = it
	}
	return m
}

func TestMockRestoreItems(t *testing.T) {
	r, name := newMockRig(t)
	root := r.root
	// What changes on the host after the backup.
	write(t, root+"/etc/bind/named.conf.options", "options {\n  listen-on { 192.0.2.99; };\n  recursion no;\n};\n")
	write(t, root+"/var/lib/bind/easydns/keys.conf", "key \"xfr\" {\n    algorithm hmac-sha256;\n    secret \""+secTSIGNew+"\";\n};\n")
	write(t, root+"/etc/easydns/easydns.yaml", "listen: this-host\n")      // kept
	write(t, root+"/var/lib/easydns/net/tx.json", "host net\n")            // kept
	if err := os.Remove(root + "/etc/bind/named.conf.local"); err != nil { // absent on the host: added
		t.Fatal(err)
	}
	r.db.set(appSQL("(1,'admin','"+secPassHash+"X',0),(2,'viewer','h2',0),(4,'new','h4',0)", "(1,'ci',0x"+fmt.Sprintf("%x", secTokHash)+",'[\"a\"]')", planJSON(t, 7200, true)))
	r.kek.b = []byte(strings.Repeat("ab", 32))
	write(t, root+"/var/lib/grafana/grafana.db", "grafana v2 changed")

	ins, err := r.e.Inspect(r.ctx, "", name, r.pass)
	if err != nil {
		t.Fatal(err)
	}
	list, err := r.e.ListItems(r.ctx, ins.Stage)
	if err != nil {
		t.Fatal(err)
	}
	dumps := r.db.dumps
	if _, err := r.e.ListItems(r.ctx, ins.Stage); err != nil {
		t.Fatal(err)
	}
	if r.db.dumps != dumps {
		t.Errorf("listing again dumped again")
	}
	items := byName(list.Items)
	want := map[string]string{
		"/etc/bind/named.conf.options":    agentapi.ItemChanged,
		"/etc/bind/named.conf.local":      agentapi.ItemAdded,
		"/var/lib/bind/easydns/keys.conf": agentapi.ItemChanged,
		"/etc/bind/rndc.key":              agentapi.ItemUnchanged,
		"/var/lib/easydns/tls/ui.crt":     agentapi.ItemUnchanged,
		"/etc/easydns/easydns.yaml":       agentapi.ItemKept,
		"/var/lib/easydns/net/tx.json":    agentapi.ItemKept,
		"Users and Roles":                 agentapi.ItemChanged,
		"API Tokens":                      agentapi.ItemUnchanged,
		"Secret Store":                    agentapi.ItemUnchanged,
		"DNS Zones and Records":           agentapi.ItemChanged,
		"/var/lib/grafana/grafana.db":     agentapi.ItemChanged,
		"Encryption Key (KEK)":            agentapi.ItemChanged,
	}
	for n, st := range want {
		if items[n].Status != st {
			t.Errorf("%s: status %q, want %q (%+v)", n, items[n].Status, st, items[n])
		}
	}
	for _, n := range []string{"/var/lib/easydns/tls/ui.key", "/etc/bind/rndc.key", "/var/lib/bind/easydns/Kexample.net.+013+11111.private"} {
		if items[n].Group != "secrets" {
			t.Errorf("%s belongs to secrets: %+v", n, items[n])
		}
	}
	if items["/var/lib/grafana/grafana.db"].Diffable {
		t.Error("a SQLite database is not diffable")
	}
	for i := 1; i < len(list.Items); i++ {
		if statusRank(list.Items[i-1].Status) > statusRank(list.Items[i].Status) {
			t.Fatalf("items out of order at %d: %+v", i, list.Items)
		}
	}

	// Every item renders, and no secret leaves.
	var all strings.Builder
	for _, it := range list.Items {
		d, err := r.e.RenderItem(r.ctx, ins.Stage, it.ID)
		if err != nil {
			t.Fatalf("%s: %v", it.ID, err)
		}
		b, _ := json.Marshal(d)
		all.Write(b)
		all.WriteString(fmt.Sprintf("%+v", it))
		all.WriteString(d.Current + d.Backup)
	}
	for _, s := range []string{secPassHash, "SECRETPASSHASH1", "SECRETSALT1", secTokHash, secCipher, secKEK, secYAMLPass, secTSIG, secTSIGNew, secRNDC, secDNSSEC,
		"BEGIN EC PRIVATE KEY", strings.Repeat("ab", 32)} {
		if strings.Contains(all.String(), s) {
			t.Errorf("the secret %q is in the rendered output", s)
		}
	}
	// A changed secret shows as changed, an unchanged one as equal.
	keys, _ := r.e.RenderItem(r.ctx, ins.Stage, "f:/var/lib/bind/easydns/keys.conf")
	if !keys.Masked || secretOf(keys.Current) == "" || secretOf(keys.Current) == secretOf(keys.Backup) || !strings.Contains(keys.Backup, "algorithm hmac-sha256;") {
		t.Fatalf("keys.conf %+v", keys)
	}
	rndc, _ := r.e.RenderItem(r.ctx, ins.Stage, "f:/etc/bind/rndc.key")
	if rndc.Current != rndc.Backup || !strings.Contains(rndc.Current, "«secret ") {
		t.Errorf("unchanged key: %q vs %q", rndc.Current, rndc.Backup)
	}
	crt, _ := r.e.RenderItem(r.ctx, ins.Stage, "f:/var/lib/easydns/tls/ui.crt")
	for _, s := range []string{"amf.test.example", "192.0.2.9", "2031-01-02 03:04:05 UTC", "spki sha256: "} {
		if !strings.Contains(crt.Backup, s) {
			t.Errorf("certificate shows %q: %q", s, crt.Backup)
		}
	}
	zones, _ := r.e.RenderItem(r.ctx, ins.Stage, "db:easydns:zones")
	if !strings.Contains(zones.Backup, "www") || strings.Contains(zones.Backup, "192.0.2.11") || !strings.Contains(zones.Current, "192.0.2.11") ||
		!strings.Contains(zones.Current, "7200") {
		t.Errorf("zones %q / %q", zones.Backup, zones.Current)
	}
	users, _ := r.e.RenderItem(r.ctx, ins.Stage, "db:easydns:users")
	if !strings.Contains(users.Backup, "id=1 username=\"admin\" password_hash=«secret ") || !strings.Contains(users.Current, "username=\"new\"") ||
		strings.Contains(users.Backup, "username=\"new\"") {
		t.Errorf("users %q / %q", users.Backup, users.Current)
	}
	set, _ := r.e.RenderItem(r.ctx, ins.Stage, "db:easydns:settings")
	if !strings.Contains(set.Backup, `"host": "mail"`) || !strings.Contains(set.Backup, "«secret ") {
		t.Errorf("settings %q", set.Backup)
	}
	if _, err := r.e.RenderItem(r.ctx, ins.Stage, "f:/nope"); !errors.Is(err, ErrNotFound) {
		t.Errorf("unknown item: %v", err)
	}
	if _, err := r.e.ListItems(r.ctx, "nostage"); !errors.Is(err, ErrNotFound) {
		t.Errorf("unknown stage: %v", err)
	}
	if err := r.e.DiscardStage(ins.Stage); err != nil {
		t.Fatal(err)
	}
	if _, err := r.e.ListItems(r.ctx, ins.Stage); !errors.Is(err, ErrNotFound) {
		t.Errorf("a discarded stage: %v", err)
	}
}

func secretOf(s string) string {
	i := strings.Index(s, "«secret ")
	if i < 0 {
		return ""
	}
	return s[i : i+len("«secret ")+9]
}

func TestMockRestoreTruncatesAndBinary(t *testing.T) {
	r, _ := newMockRig(t)
	big := strings.Repeat("line of text that is long enough\n", 50000) // > 1 MiB
	write(t, r.root+"/etc/bind/big.conf", big)
	write(t, r.root+"/etc/bind/bin.dat", "a\x00b\x01binary")
	info, err := r.e.Create(r.ctx, CreateOptions{Passphrase: r.pass}, nil)
	if err != nil {
		t.Fatal(err)
	}
	write(t, r.root+"/etc/bind/big.conf", big+"changed\n")
	write(t, r.root+"/etc/bind/bin.dat", "a\x00b\x02binary2")
	ins, err := r.e.Inspect(r.ctx, "", info.Name, r.pass)
	if err != nil {
		t.Fatal(err)
	}
	list, _ := r.e.ListItems(r.ctx, ins.Stage)
	items := byName(list.Items)
	d, err := r.e.RenderItem(r.ctx, ins.Stage, items["/etc/bind/big.conf"].ID)
	if err != nil {
		t.Fatal(err)
	}
	if !d.Truncated || len(d.Current) > maxItemText || len(d.Backup) > maxItemText || len(d.Backup) < maxItemText-10 {
		t.Errorf("truncation: %v %d %d", d.Truncated, len(d.Current), len(d.Backup))
	}
	bin := items["/etc/bind/bin.dat"]
	if bin.Diffable || bin.Status != agentapi.ItemChanged || !strings.Contains(bin.Summary, "sha256") {
		t.Errorf("binary %+v", bin)
	}
	bd, _ := r.e.RenderItem(r.ctx, ins.Stage, bin.ID)
	if bd.Current != "" || bd.Backup != "" {
		t.Errorf("a binary file has no text: %+v", bd)
	}
}

func TestParseSQLDump(t *testing.T) {
	d, err := parseSQLDump(strings.NewReader("CREATE TABLE `t` (\n  `id` int(11) NOT NULL,\n  `s` text,\n  `b` blob,\n  PRIMARY KEY (`id`)\n) ENGINE=InnoDB;\n" +
		"INSERT INTO `t` VALUES (10,'it''s \\'q\\'\\nx',0x4142),(2,NULL,0xff00),(3,'a,b)(c',NULL);\n"))
	if err != nil {
		t.Fatal(err)
	}
	tb := d.tables["t"]
	if len(tb.rows) != 3 || tb.rows[0][1].s != "it's 'q'\nx" || tb.rows[0][2].s != "AB" || !tb.rows[1][1].null || tb.rows[2][1].s != "a,b)(c" {
		t.Fatalf("%+v", tb.rows)
	}
	recs := renderTable(&masker{key: newMaskKey()}, tb)
	sortRecords(recs)
	if !strings.HasPrefix(recs[0].text, "id=2 s=NULL b=<binary 2 bytes") || !strings.HasPrefix(recs[2].text, "id=10 ") {
		t.Errorf("numeric primary-key order: %q", recs)
	}
	if _, err := parseSQLDump(strings.NewReader("INSERT INTO `x` VALUES (1);\n")); err == nil {
		t.Error("an insert into a missing table is an error")
	}
}

func TestSecretName(t *testing.T) {
	for _, n := range []string{"k", "opc", "op", "password", "password_hash", "token_hash", "client_secret", "psk", "private_key", "ciphertext", "key", "api_key", "totp_secret_enc", "Authorization_token"} {
		if !secretName(n) {
			t.Errorf("%s should be secret", n)
		}
	}
	for _, n := range []string{"imsi", "public_key", "username", "address", "amf", "msisdn", "name", "public_key_fp", "key_id"} {
		if secretName(n) {
			t.Errorf("%s should not be secret", n)
		}
	}
	m := &masker{key: []byte("k1")}
	m2 := &masker{key: []byte("k2")}
	first := m.mask("x")
	if first == m2.mask("x") || first != m.mask("x") || first == m.mask("y") {
		t.Error("the mask is keyed per stage and equal only for equal values")
	}
}
// mariadb-dump 11.x writes an extended INSERT over many lines, one row per line. Every row must be read, and a ';',
// a quote or a "),(" inside a value must not end or split the statement.
func TestParseSQLDumpMultiLineInsert(t *testing.T) {
	dump := "CREATE TABLE `roles` (\n  `id` int(11) NOT NULL,\n  `name` varchar(64) NOT NULL,\n  `note` text,\n  PRIMARY KEY (`id`)\n) ENGINE=InnoDB;\n" +
		"LOCK TABLES `roles` WRITE;\n" +
		"INSERT INTO `roles` VALUES\n" +
		"(1,'admin','Full control; including users'),\n" +
		"(2,'operator','it\\'s \"quoted\"),(9,\\'fake\\');'),\n" +
		"(3,'viewer',NULL);\n" +
		"UNLOCK TABLES;\n" +
		"INSERT INTO `roles` (`id`, `name`, `note`) VALUES\n(4,'x','y');\n"
	d, err := parseSQLDump(strings.NewReader(dump))
	if err != nil {
		t.Fatal(err)
	}
	rows := d.tables["roles"].rows
	if len(rows) != 4 {
		t.Fatalf("rows = %d, want 4: %+v", len(rows), rows)
	}
	if got := rows[1][2].s; got != `it's "quoted"),(9,'fake');` {
		t.Errorf("row 2 note = %q", got)
	}
	if _, err := parseSQLDump(strings.NewReader("CREATE TABLE `t` (\n  `id` int(11)\n) ENGINE=InnoDB;\nINSERT INTO `t` VALUES\n(1),\n")); err == nil {
		t.Error("a dump that ends inside an INSERT was accepted")
	}
}
