package sources

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"time"
)

// switchoverTimeout bounds a cluster switchover passed on to the core: the
// core may wait for EasyIMS (15 s) or try both ePDG nodes (10 s each).
const switchoverTimeout = 45 * time.Second

// ClusterSwitchover passes a cluster switchover on to the packet core this
// EasyDNS is linked to (POST /link/cluster-switchover, the link token over
// the pinned TLS, the core pair's active node): pair and node as the user
// asked, user the signed-in user who asked (whose ha.write the caller
// checked), host this node's name. Each request carries a fresh nonce and
// the time it was issued, so the core takes it once. The first source whose
// core answers decides; ErrNoSource when nothing is paired. A problem
// answer is *Error with the core's status and code.
func (s *Service) ClusterSwitchover(ctx context.Context, pair, node, user, host string) (*SwitchoverResult, error) {
	srcs, err := s.o.Store.List(ctx)
	if err != nil {
		return nil, err
	}
	if len(srcs) == 0 {
		return nil, ErrNoSource
	}
	ctx, cancel := context.WithTimeout(ctx, switchoverTimeout)
	defer cancel()
	var last error
	for _, src := range srcs {
		c, err := s.client(ctx, src, true)
		if err != nil {
			last = fmt.Errorf("%s: %w", src.Name, err)
			continue
		}
		b := make([]byte, 16)
		if _, err := rand.Read(b); err != nil {
			return nil, err
		}
		res, err := c.ClusterSwitchover(ctx, SwitchoverRequest{Pair: pair, Node: node, User: user, Host: host, Nonce: hex.EncodeToString(b), IssuedAt: s.now()})
		s.note(ctx, src.ID, c)
		if err == nil {
			return res, nil
		}
		for _, a := range c.Tried {
			if a.Answered || (a.Err != nil && !notSent(a.Err)) {
				// A core answered, or may have acted on it: its word stands.
				return nil, err
			}
		}
		last = fmt.Errorf("%s: %w", src.Name, err)
	}
	return nil, last
}
