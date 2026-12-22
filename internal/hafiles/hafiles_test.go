package hafiles

import (
	"context"
	"errors"
	"fmt"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"

	"github.com/Easy5GCore/EasyCore-HA/filesync"
	"github.com/Easy5GCore/EasyCore-HA/hanode"

	"github.com/Easy5GCore/EasyDNS/internal/dnsplan"
)

func put(t *testing.T, root, p, body string) {
	t.Helper()
	full := filepath.Join(root, p)
	if err := os.MkdirAll(filepath.Dir(full), 0o750); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(full, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
}

// pair is an active node a serving a standby node b.
func pair(t *testing.T) (a, b *Files, aRoot, bRoot string) {
	t.Helper()
	aRoot, bRoot = t.TempDir(), t.TempDir()
	key := []byte("pair key for the tests")
	a = New(hanode.Node{}, key, nil)
	a.Root, a.marker = aRoot, filepath.Join(aRoot, "active")
	put(t, aRoot, "/active", "")
	srv := httptest.NewServer(a.Handler())
	t.Cleanup(srv.Close)
	b = New(hanode.Node{}, key, nil)
	b.Root, b.marker = bRoot, filepath.Join(bRoot, "active")
	b.Source = filesync.HTTPSource{Base: srv.URL, Token: filesync.Token(key), MaxSize: MaxSize}
	oldStatus, oldTrash := StatusFile, TrashDir
	StatusFile, TrashDir = filepath.Join(bRoot, "status.json"), "/trash"
	t.Cleanup(func() { StatusFile, TrashDir = oldStatus, oldTrash })
	return a, b, aRoot, bRoot
}

func key(name string) string { return filepath.Join(dnsplan.KeyDir, name) }

func TestStandbyGetsTheDNSSECKeys(t *testing.T) {
	_, b, aRoot, bRoot := pair(t)
	put(t, aRoot, key("Kexample.net.+013+12345.key"), "example.net. IN DNSKEY 257 3 13 AAAA")
	put(t, aRoot, key("Kexample.net.+013+12345.private"), "PrivateKey: secret")
	put(t, aRoot, key("Kexample.net.+013+12345.state"), "KSK: yes")
	put(t, aRoot, "/etc/bind/easydns/keys.conf", "per node") // rendered on each node, not copied
	res, err := b.Pass(context.Background())
	if err != nil || len(res.Changed) != 3 {
		t.Fatalf("%+v %v", res, err)
	}
	for _, n := range []string{"Kexample.net.+013+12345.key", "Kexample.net.+013+12345.private", "Kexample.net.+013+12345.state"} {
		st, err := os.Stat(filepath.Join(bRoot, key(n)))
		if err != nil {
			t.Fatalf("%s: %v", n, err)
		}
		if st.Mode().Perm() != 0o600 {
			t.Errorf("%s: mode %v, want the active's", n, st.Mode().Perm())
		}
	}
	if _, err := os.Stat(filepath.Join(bRoot, "/etc/bind/easydns/keys.conf")); err == nil {
		t.Error("a file outside the key directory was copied")
	}
	if s, ok := ReadStatus(); !ok || !s.OK || s.Written != 3 {
		t.Errorf("status %+v %v", s, ok)
	}
}

// A key the active purged goes to the standby's trash (root only); an
// emptied key directory on the active never empties the standby's.
func TestPurgedKeysAreTrashedEmptiedDirectoryRefused(t *testing.T) {
	_, b, aRoot, bRoot := pair(t)
	for i := range 12 {
		put(t, aRoot, key(fmt.Sprintf("Kzone%02d.example.net.+013+%05d.private", i, i)), "PrivateKey: secret")
	}
	if _, err := b.Pass(context.Background()); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(filepath.Join(aRoot, key("Kzone00.example.net.+013+00000.private"))); err != nil {
		t.Fatal(err)
	}
	res, err := b.Pass(context.Background())
	if err != nil || len(res.Trashed) != 1 {
		t.Fatalf("one purged key: %+v %v", res, err)
	}
	ents, _ := filepath.Glob(filepath.Join(bRoot, "trash", "*"))
	if len(ents) != 1 {
		t.Fatalf("trash: %v", ents)
	}
	if st, err := os.Stat(ents[0]); err != nil || st.Mode().Perm()&0o077 != 0 {
		t.Fatalf("the trash holds private keys: %v %v", st.Mode(), err)
	}
	ks, _ := filepath.Glob(filepath.Join(aRoot, dnsplan.KeyDir, "*"))
	for _, k := range ks {
		_ = os.Remove(k)
	}
	if _, err := b.Pass(context.Background()); !errors.Is(err, filesync.ErrMassDelete) {
		t.Fatalf("an emptied key directory: %v, want ErrMassDelete", err)
	}
	if left, _ := filepath.Glob(filepath.Join(bRoot, dnsplan.KeyDir, "*")); len(left) != 11 {
		t.Fatalf("the standby's keys after a refused pass: %d", len(left))
	}
	if s, ok := ReadStatus(); !ok || s.OK || len(s.Refused) != 1 {
		t.Errorf("status %+v %v", s, ok)
	}
}

func TestNoPassWhileActiveOrPaused(t *testing.T) {
	_, b, aRoot, bRoot := pair(t)
	put(t, aRoot, key("Kexample.net.+013+12345.key"), "k")
	b.Pause()
	if res, err := b.Pass(context.Background()); err != nil || len(res.Changed) != 0 {
		t.Fatalf("paused: %+v %v", res, err)
	}
	b.Resume()
	put(t, bRoot, "/active", "")
	if res, err := b.Pass(context.Background()); err != nil || len(res.Changed) != 0 {
		t.Fatalf("active: %+v %v", res, err)
	}
}

func TestAStandbyNeverServes(t *testing.T) {
	a, b, aRoot, _ := pair(t)
	put(t, aRoot, key("Kexample.net.+013+12345.key"), "k")
	if err := os.Remove(a.marker); err != nil {
		t.Fatal(err)
	}
	if _, err := b.Pass(context.Background()); err == nil {
		t.Fatal("a node that is not active served its files")
	}
}
