package sources

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/Easy5GCore/EasyDNS/internal/cluster"
)

// The core's cluster view (easycore.cluster/v1) rides on every 200 answer
// of GET /link/dns. It is not part of the manifest's ETag or content hash,
// so a 304 carries none: the kept view is only as fresh as the last 200.
// Cluster reads a fresh one on demand, without touching the sync.

const (
	// clusterTimeout bounds a live read; clusterCache is how long one
	// answers the next callers.
	clusterTimeout = 8 * time.Second
	clusterCache   = 3 * time.Second
)

// Errors of Cluster.
var (
	// ErrNoSource: nothing is paired.
	ErrNoSource = errors.New("this EasyDNS is not linked to a packet core")
	// ErrNoCluster: the core answered without a cluster view.
	ErrNoCluster = errors.New("the core does not send its cluster view (an older release)")
)

type keptCluster struct {
	m  *cluster.Model
	at time.Time
}

// keepCluster keeps the latest cluster view read from a core's answer (nil:
// the answer had none, the kept one stays).
func (s *Service) keepCluster(m *cluster.Model) {
	if m == nil {
		return
	}
	s.cmu.Lock()
	s.cluster = keptCluster{m: m, at: s.now()}
	s.cmu.Unlock()
}

// KeptCluster is the latest cluster view a core's answer carried and when
// it was read (nil: none yet).
func (s *Service) KeptCluster() (*cluster.Model, time.Time) {
	s.cmu.Lock()
	defer s.cmu.Unlock()
	return s.cluster.m, s.cluster.at
}

// Cluster is the core's cluster view, read live: GET /link/dns without
// If-None-Match and without a wait, 8 s at most, answered from a cache of
// about 3 s. The answer is never merged into the DNS plan: only its cluster
// view is taken. A failed read falls back to the kept view (with the time
// it was read); with none kept, the error is returned.
func (s *Service) Cluster(ctx context.Context) (*cluster.Model, time.Time, error) {
	// One live read at a time: the callers behind it get its answer.
	s.lmu.Lock()
	defer s.lmu.Unlock()
	s.cmu.Lock()
	if m, at := s.cluster.m, s.cluster.at; m != nil && !s.liveAt.IsZero() && s.now().Sub(s.liveAt) < clusterCache {
		s.cmu.Unlock()
		return m, at, nil
	}
	s.cmu.Unlock()
	m, err := s.readCluster(ctx)
	s.cmu.Lock()
	defer s.cmu.Unlock()
	if err == nil {
		s.cluster, s.liveAt = keptCluster{m: m, at: s.now()}, s.now()
		return m, s.cluster.at, nil
	}
	if s.cluster.m != nil {
		return s.cluster.m, s.cluster.at, nil
	}
	return nil, time.Time{}, err
}

// readCluster reads the cluster view from the first paired core that
// answers with one (both nodes of a core pair are tried by the client).
func (s *Service) readCluster(ctx context.Context) (*cluster.Model, error) {
	srcs, err := s.o.Store.List(ctx)
	if err != nil {
		return nil, err
	}
	if len(srcs) == 0 {
		return nil, ErrNoSource
	}
	var last error
	for _, src := range srcs {
		c, err := s.client(ctx, src, true)
		if err != nil {
			last = fmt.Errorf("%s: %w", src.Name, err)
			continue
		}
		rctx, cancel := context.WithTimeout(ctx, clusterTimeout)
		ans, err := c.DNS(rctx, "", 0)
		cancel()
		if err != nil {
			last = fmt.Errorf("%s: %w", src.Name, err)
			continue
		}
		if ans.Cluster == nil {
			last = fmt.Errorf("%s: %w", src.Name, ErrNoCluster)
			continue
		}
		return ans.Cluster, nil
	}
	return nil, last
}
