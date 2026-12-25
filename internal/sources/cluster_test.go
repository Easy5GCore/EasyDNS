package sources

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/Easy5GCore/EasyDNS/internal/cluster"
)

func clusterBody(reporter string) map[string]any {
	return map[string]any{"schema": cluster.Schema, "at": "2026-01-02T03:04:05Z", "reporter": reporter, "pairs": []any{}}
}

func TestDecodeCluster(t *testing.T) {
	if m := decodeCluster([]byte(`{"schema":"x","cluster":{"schema":"easycore.cluster/v1","reporter":"a","pairs":[]}}`)); m == nil || m.Reporter != "a" {
		t.Errorf("with a cluster: %+v", m)
	}
	for name, body := range map[string]string{
		"absent":       `{"schema":"x"}`,
		"null":         `{"cluster":null}`,
		"other schema": `{"cluster":{"schema":"easycore.cluster/v2","pairs":[]}}`,
		"unreadable":   `{"cluster":"text"}`,
		"not json":     `[`,
	} {
		if m := decodeCluster([]byte(body)); m != nil {
			t.Errorf("%s: %+v", name, m)
		}
	}
}

// The cluster view rides on a 200 answer; a 304 carries none and the kept
// view stays. The live read takes only the cluster: it asks without
// If-None-Match and without a wait, caches for a moment, never feeds the
// zone pipeline, and falls back to the kept view when the core is down.
func TestClusterKeptAndLive(t *testing.T) {
	r := newRig(t)
	core := newFakeCore(t, "easyopen5gs-l3-dns-clients.json", nil)
	if _, _, err := r.svc.Cluster(r.ctx); !errors.Is(err, ErrNoSource) {
		t.Fatalf("no source: %v", err)
	}
	core.set(func() { core.cluster = clusterBody("a") })
	src, err := r.svc.Pair(r.ctx, PairSourceRequest{Link: core.link()}, admin)
	if err != nil {
		t.Fatal(err)
	}
	if m, at := r.svc.KeptCluster(); m == nil || m.Reporter != "a" || at.IsZero() {
		t.Fatalf("kept after the first read: %+v %v", m, at)
	}
	// 304 answers (the long poll) carry none: the kept view stays.
	eventually(t, "a 304 poll", func() bool {
		core.mu.Lock()
		defer core.mu.Unlock()
		for _, p := range core.polls {
			if p.status == 304 {
				return true
			}
		}
		return false
	})
	if m, _ := r.svc.KeptCluster(); m == nil || m.Reporter != "a" {
		t.Errorf("kept after a 304: %+v", m)
	}
	r.svc.keepCluster(nil)
	if m, _ := r.svc.KeptCluster(); m == nil {
		t.Error("an answer without a cluster dropped the kept view")
	}

	// A live read: the core's newer view, read without If-None-Match.
	core.set(func() { core.cluster = clusterBody("b") })
	deploys, rev := r.dns.deployCount(), r.source(src.ID).Revision
	r.svc.cmu.Lock()
	r.svc.liveAt = time.Time{}
	r.svc.cmu.Unlock()
	m, _, err := r.svc.Cluster(r.ctx)
	if err != nil || m.Reporter != "b" {
		t.Fatalf("live: %+v %v", m, err)
	}
	core.mu.Lock()
	last := core.polls[len(core.polls)-1]
	core.mu.Unlock()
	if last.ifNoneMatch != "" || (last.wait != "" && last.wait != "0") || last.status != 200 {
		t.Errorf("the live read asked %+v", last)
	}
	if r.dns.deployCount() != deploys || r.source(src.ID).Revision != rev {
		t.Error("the live read fed the zone pipeline")
	}
	// Cached for about 3 s.
	core.set(func() { core.cluster = clusterBody("c") })
	if m, _, _ := r.svc.Cluster(r.ctx); m.Reporter != "b" {
		t.Errorf("cache: %+v", m)
	}
	// Core down: the kept view answers.
	core.set(func() { core.down = true })
	r.svc.cmu.Lock()
	r.svc.liveAt = time.Time{}
	r.svc.cmu.Unlock()
	if m, _, err := r.svc.Cluster(r.ctx); err != nil || m == nil {
		t.Errorf("fallback to the kept view: %+v %v", m, err)
	}
}

func TestClusterOlderCore(t *testing.T) {
	r := newRig(t)
	core := newFakeCore(t, "easyopen5gs-l3-dns-clients.json", nil)
	if _, err := r.svc.Pair(r.ctx, PairSourceRequest{Link: core.link()}, admin); err != nil {
		t.Fatal(err)
	}
	if m, _ := r.svc.KeptCluster(); m != nil {
		t.Fatalf("kept %+v from a core that sends none", m)
	}
	ctx, cancel := context.WithTimeout(r.ctx, 10*time.Second)
	defer cancel()
	if _, _, err := r.svc.Cluster(ctx); !errors.Is(err, ErrNoCluster) {
		t.Errorf("an older core: %v", err)
	}
}
