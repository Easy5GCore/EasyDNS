package main

import (
	"context"
	"errors"
	"sync/atomic"
	"testing"
	"time"

	"github.com/Easy5GCore/EasyCore-HA/hactl"
)

func TestWatchModeStandbyToActiveIsFast(t *testing.T) {
	var active atomic.Bool
	read := func() (hactl.Mode, error) { return hactl.Mode{Paired: true, Active: active.Load()}, nil }
	done := make(chan bool, 1)
	go func() {
		done <- watchMode(context.Background(), read, time.Now, false, 5*time.Millisecond, 20*time.Millisecond, time.Hour)
	}()
	time.Sleep(30 * time.Millisecond)
	select {
	case <-done:
		t.Fatal("changed while the role was standby")
	default:
	}
	start := time.Now()
	active.Store(true)
	select {
	case got := <-done:
		if !got {
			t.Fatal("watch ended without a change")
		}
		if d := time.Since(start); d > 500*time.Millisecond {
			t.Fatalf("took %v", d)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("no change")
	}
}

func TestWatchModeIgnoresAStrayReading(t *testing.T) {
	var n atomic.Int32
	read := func() (hactl.Mode, error) {
		// one "active" reading, then standby again
		return hactl.Mode{Paired: true, Active: n.Add(1) == 3}, nil
	}
	ctx, cancel := context.WithTimeout(context.Background(), 300*time.Millisecond)
	defer cancel()
	if watchMode(ctx, read, time.Now, false, 5*time.Millisecond, 100*time.Millisecond, time.Hour) {
		t.Fatal("a single stray reading changed the mode")
	}
}

func TestWatchModeActiveKeepsTheDownDebounce(t *testing.T) {
	read := func() (hactl.Mode, error) { return hactl.Mode{Paired: true, Active: false}, nil }
	ctx, cancel := context.WithTimeout(context.Background(), 200*time.Millisecond)
	defer cancel()
	if watchMode(ctx, read, time.Now, true, 5*time.Millisecond, time.Millisecond, time.Hour) {
		t.Fatal("an active API went standby before the down debounce")
	}
}

func TestWatchModeSurvivesReadErrors(t *testing.T) {
	var n atomic.Int32
	read := func() (hactl.Mode, error) {
		if n.Add(1) < 3 {
			return hactl.Mode{}, errors.New("unreadable")
		}
		return hactl.Mode{Paired: true, Active: true}, nil
	}
	if !watchMode(context.Background(), read, time.Now, false, time.Millisecond, 0, time.Hour) {
		t.Fatal("no change after the errors")
	}
}

func TestReexecSelfExecsTheSameArguments(t *testing.T) {
	old := execFn
	defer func() { execFn = old }()
	var path string
	var argv []string
	execFn = func(p string, a []string, _ []string) error { path, argv = p, a; return errors.New("stub") }
	if err := reexecSelf(); err == nil {
		t.Fatal("stub error not returned")
	}
	if path == "" || len(argv) == 0 {
		t.Fatalf("exec not called: %q %v", path, argv)
	}
}
