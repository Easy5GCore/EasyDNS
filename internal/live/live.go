// Package live pushes status to the web UI: one shared poller per
// "status:<name>" topic, running only while a WebSocket client is subscribed
// to it. A poller publishes {topic, type:"update", data} on the hub only
// when the JSON of its value changed; event sources call Changed to
// refresh a topic at once instead of waiting for the next poll.
//
// The same package, with the same names, lives in EasyOpen5GS, EasyIMS and
// EasyDNS.
package live

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"sync"
	"time"

	"github.com/Easy5GCore/EasyDNS/internal/ws"
)

// DefaultPeriod is a topic's poll period when Register is given none.
const DefaultPeriod = 2 * time.Second

// MaxBackoff caps the wait between polls of a producer that keeps failing.
const MaxBackoff = 10 * time.Second

// Publisher is the hub's Publish.
type Publisher interface{ Publish(ws.Event) }

// Clock is the time source (a fake in tests).
type Clock interface {
	// After fires once after d.
	After(d time.Duration) <-chan time.Time
}

type realClock struct{}

func (realClock) After(d time.Duration) <-chan time.Time { return time.After(d) }

// Producer reads one topic's current value; the same JSON the REST endpoint
// answers.
type Producer func(ctx context.Context) (any, error)

type topic struct {
	period  time.Duration
	produce Producer
	cur     *poller
}

// Manager owns the topics.
type Manager struct {
	pub   Publisher
	clock Clock

	mu     sync.Mutex
	topics map[string]*topic
}

// New returns a manager publishing on pub.
func New(pub Publisher, clock Clock) *Manager {
	if clock == nil {
		clock = realClock{}
	}
	return &Manager{pub: pub, clock: clock, topics: map[string]*topic{}}
}

// Register adds a topic ("status:<name>"). A period of 0 means DefaultPeriod.
func (m *Manager) Register(name string, period time.Duration, produce Producer) {
	if period <= 0 {
		period = DefaultPeriod
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	m.topics[name] = &topic{period: period, produce: produce}
}

// Has reports whether name is a registered topic.
func (m *Manager) Has(name string) bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	_, ok := m.topics[name]
	return ok
}

// Topics lists the registered topic names.
func (m *Manager) Topics() []string {
	m.mu.Lock()
	defer m.mu.Unlock()
	out := make([]string, 0, len(m.topics))
	for n := range m.topics {
		out = append(out, n)
	}
	return out
}

// Period is a topic's poll period (0 when unknown).
func (m *Manager) Period(name string) time.Duration {
	m.mu.Lock()
	defer m.mu.Unlock()
	if t := m.topics[name]; t != nil {
		return t.period
	}
	return 0
}

// Starter is a hub StreamStarter: the first subscriber of a registered topic
// starts its poller and the last one stops it. Other topics go to next.
func (m *Manager) Starter(next ws.StreamStarter) ws.StreamStarter {
	return func(ctx context.Context, name string, emit func(ws.Event)) (func(), error) {
		m.mu.Lock()
		t := m.topics[name]
		m.mu.Unlock()
		if t == nil {
			if next == nil {
				return nil, nil
			}
			return next(ctx, name, emit)
		}
		p := &poller{m: m, name: name, t: t, emit: emit}
		pctx, cancel := context.WithCancel(context.Background())
		m.mu.Lock()
		t.cur = p
		m.mu.Unlock()
		go p.run(pctx)
		return func() {
			cancel()
			m.mu.Lock()
			if t.cur == p {
				t.cur = nil
			}
			m.mu.Unlock()
		}, nil
	}
}

// Current is the last value a running topic published, for a client that
// subscribes after it (ok false: nothing yet).
func (m *Manager) Current(name string) (ws.Event, bool) {
	m.mu.Lock()
	t := m.topics[name]
	var p *poller
	if t != nil {
		p = t.cur
	}
	m.mu.Unlock()
	if p == nil {
		return ws.Event{}, false
	}
	return p.last()
}

// Changed refreshes a running topic now and publishes it if it changed.
// Without subscribers it does nothing.
func (m *Manager) Changed(name string) {
	m.mu.Lock()
	t := m.topics[name]
	var p *poller
	if t != nil {
		p = t.cur
	}
	m.mu.Unlock()
	if p != nil {
		go p.refresh(context.Background())
	}
}

// ChangedAll refreshes every running topic.
func (m *Manager) ChangedAll() {
	for _, n := range m.Topics() {
		m.Changed(n)
	}
}

type poller struct {
	m    *Manager
	name string
	t    *topic
	emit func(ws.Event)

	mu       sync.Mutex // serialises refresh
	hash     [32]byte
	have     bool
	ev       ws.Event
	errShown bool
	failures int
}

func (p *poller) last() (ws.Event, bool) {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.ev, p.have
}

// refresh produces once and publishes when the value changed; it returns
// whether the producer failed.
func (p *poller) refresh(ctx context.Context) (failed bool) {
	p.mu.Lock()
	defer p.mu.Unlock()
	v, err := p.t.produce(ctx)
	if err != nil {
		p.failures++
		if !p.errShown {
			p.errShown = true
			p.emit(ws.Event{Topic: p.name, Type: "error", Data: map[string]string{"message": err.Error()}})
		}
		return true
	}
	p.failures, p.errShown = 0, false
	b, err := json.Marshal(v)
	if err != nil {
		return true
	}
	h := sha256.Sum256(b)
	if p.have && h == p.hash {
		return false
	}
	p.hash, p.have = h, true
	p.ev = ws.Event{Topic: p.name, Type: "update", TS: time.Now().UTC(), Data: json.RawMessage(b)}
	p.emit(p.ev)
	return false
}

func (p *poller) run(ctx context.Context) {
	for {
		p.refresh(ctx)
		wait := p.t.period
		p.mu.Lock()
		for i := 0; i < p.failures && wait < MaxBackoff; i++ {
			wait *= 2
		}
		p.mu.Unlock()
		if wait > MaxBackoff {
			wait = MaxBackoff
		}
		select {
		case <-ctx.Done():
			return
		case <-p.m.clock.After(wait):
		}
	}
}

var (
	defMu sync.RWMutex
	def   *Manager
)

// SetDefault installs the process's manager for Changed.
func SetDefault(m *Manager) {
	defMu.Lock()
	def = m
	defMu.Unlock()
}

// Changed refreshes a topic of the default manager (a no-op before
// SetDefault); event sources call it.
func Changed(names ...string) {
	defMu.RLock()
	m := def
	defMu.RUnlock()
	if m == nil {
		return
	}
	for _, n := range names {
		m.Changed(n)
	}
}

// ChangedAll refreshes every running topic of the default manager.
func ChangedAll() {
	defMu.RLock()
	m := def
	defMu.RUnlock()
	if m != nil {
		m.ChangedAll()
	}
}
