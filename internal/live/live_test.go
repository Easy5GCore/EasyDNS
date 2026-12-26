package live

import (
	"context"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/Easy5GCore/EasyDNS/internal/ws"
)

type fakeHub struct {
	mu sync.Mutex
	ev []ws.Event
}

func (h *fakeHub) Publish(e ws.Event) { h.mu.Lock(); h.ev = append(h.ev, e); h.mu.Unlock() }
func (h *fakeHub) n() int             { h.mu.Lock(); defer h.mu.Unlock(); return len(h.ev) }

type fakeClock struct {
	mu sync.Mutex
	w  []chan time.Time
}

func (c *fakeClock) After(time.Duration) <-chan time.Time {
	c.mu.Lock()
	defer c.mu.Unlock()
	ch := make(chan time.Time, 1)
	c.w = append(c.w, ch)
	return ch
}
func (c *fakeClock) waiters() int { c.mu.Lock(); defer c.mu.Unlock(); return len(c.w) }
func (c *fakeClock) tick() {
	c.mu.Lock()
	w := c.w
	c.w = nil
	c.mu.Unlock()
	for _, ch := range w {
		ch <- time.Now()
	}
}

func wait(t *testing.T, cond func() bool) {
	t.Helper()
	for i := 0; i < 400; i++ {
		if cond() {
			return
		}
		time.Sleep(5 * time.Millisecond)
	}
	t.Fatal("condition not reached")
}

func setup(produce Producer) (*Manager, *fakeHub, *fakeClock, func() (func(), error)) {
	h, c := &fakeHub{}, &fakeClock{}
	m := New(h, c)
	m.Register("status:x", 2*time.Second, produce)
	start := func() (func(), error) { return m.Starter(nil)(context.Background(), "status:x", h.Publish) }
	return m, h, c, start
}

func TestOnePollerPerTopicStopsWithoutSubscribers(t *testing.T) {
	var calls atomic.Int32
	_, h, c, start := setup(func(context.Context) (any, error) { calls.Add(1); return map[string]int{"n": 1}, nil })
	stop, _ := start()
	wait(t, func() bool { return h.n() == 1 && c.waiters() == 1 })
	c.tick()
	wait(t, func() bool { return calls.Load() == 2 && c.waiters() == 1 })
	stop()
	c.tick()
	time.Sleep(30 * time.Millisecond)
	if calls.Load() != 2 {
		t.Fatalf("poller kept running after stop: %d calls", calls.Load())
	}
}

func TestUnchangedValueIsNotPublished(t *testing.T) {
	var v atomic.Int32
	_, h, c, start := setup(func(context.Context) (any, error) { return map[string]int32{"n": v.Load()}, nil })
	stop, _ := start()
	defer stop()
	wait(t, func() bool { return h.n() == 1 && c.waiters() == 1 })
	c.tick()
	wait(t, func() bool { return c.waiters() == 1 })
	time.Sleep(20 * time.Millisecond)
	if h.n() != 1 {
		t.Fatalf("published an unchanged value: %d", h.n())
	}
	v.Store(1)
	c.tick()
	wait(t, func() bool { return h.n() == 2 })
}

func TestChangedPublishesAtOnce(t *testing.T) {
	var v atomic.Int32
	m, h, c, start := setup(func(context.Context) (any, error) { return v.Load(), nil })
	stop, _ := start()
	defer stop()
	wait(t, func() bool { return h.n() == 1 && c.waiters() == 1 })
	v.Store(7)
	m.Changed("status:x") // no clock tick
	wait(t, func() bool { return h.n() == 2 })
	if e, ok := m.Current("status:x"); !ok || e.Type != "update" {
		t.Fatalf("current: %v %v", e, ok)
	}
}

func TestChangedWithoutSubscribersDoesNothing(t *testing.T) {
	var calls atomic.Int32
	m, _, _, _ := setup(func(context.Context) (any, error) { calls.Add(1); return 1, nil })
	m.Changed("status:x")
	Changed("status:x") // no default manager
	time.Sleep(20 * time.Millisecond)
	if calls.Load() != 0 {
		t.Fatal("produced with no subscriber")
	}
}

func TestErrorPublishedOnceAndBacksOff(t *testing.T) {
	_, h, c, start := setup(func(context.Context) (any, error) { return nil, context.DeadlineExceeded })
	stop, _ := start()
	defer stop()
	wait(t, func() bool { return h.n() == 1 && c.waiters() == 1 })
	c.tick()
	wait(t, func() bool { return c.waiters() == 1 })
	if h.n() != 1 || h.ev[0].Type != "error" {
		t.Fatalf("events: %+v", h.ev)
	}
}

func TestUnregisteredTopicGoesToNext(t *testing.T) {
	m := New(&fakeHub{}, &fakeClock{})
	called := false
	_, _ = m.Starter(func(context.Context, string, func(ws.Event)) (func(), error) { called = true; return nil, nil })(context.Background(), "logs:x", nil)
	if !called {
		t.Fatal("next not called")
	}
}
