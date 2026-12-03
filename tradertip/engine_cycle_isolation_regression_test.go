package main

import (
	"context"
	"path/filepath"
	"sync/atomic"
	"testing"
	"time"

	"tradertip/internal/moex"
	"tradertip/internal/strategy"
)

type cycleIsolationSource struct {
	started chan struct{}
	release chan struct{}
	calls   atomic.Int32
}

func (s *cycleIsolationSource) Candles(ctx context.Context, ticker string, interval int, from, to time.Time) ([]moex.Candle, error) {
	if s.calls.Add(1) == 1 {
		close(s.started)
		select {
		case <-s.release:
		case <-ctx.Done():
			return nil, ctx.Err()
		}
	}
	return (workflowTestSource{}).Candles(ctx, ticker, interval, from, to)
}

func cycleIsolationRunningFixture(t *testing.T) (*Engine, *cycleIsolationSource, chan struct{}) {
	t.Helper()
	e := recoveryEngine(t, filepath.Join(t.TempDir(), "state.json"), &fakeBroker{}, nil)
	s := &cycleIsolationSource{started: make(chan struct{}), release: make(chan struct{})}
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() {
		defer close(done)
		e.Cycle(ctx, s, mandatoryChoiceIndicator{strategy.Hold}, []Stock{{Ticker: "SBER"}}, 1, 2, 0, 0)
	}()
	t.Cleanup(func() {
		cancel()
		select {
		case <-done:
		case <-time.After(2 * time.Second):
			t.Error("owner cycle did not stop")
		}
	})
	select {
	case <-s.started:
	case <-time.After(2 * time.Second):
		t.Fatal("owner cycle did not reach source")
	}
	return e, s, done
}

func TestCycleIsolationConcurrentCycleCannotOverlapOrReplaceOwnerStatus(t *testing.T) {
	e, s, _ := cycleIsolationRunningFixture(t)
	owner := e.CycleObservation()
	ctx, cancel := context.WithTimeout(context.Background(), 100*time.Millisecond)
	defer cancel()
	done := make(chan struct{})
	go func() {
		defer close(done)
		e.Cycle(ctx, s, mandatoryChoiceIndicator{strategy.Hold}, []Stock{{Ticker: "SBER"}}, 1, 2, 0, 0)
	}()
	select {
	case <-done:
	case <-time.After(2 * time.Second):
		t.Fatal("waiting cycle ignored cancellation")
	}
	if s.calls.Load() != 1 {
		t.Errorf("concurrent cycle entered source while owner was active: calls=%d", s.calls.Load())
	}
	after := e.CycleObservation()
	if after.StartedAt != owner.StartedAt || after.State != "running" {
		t.Errorf("waiter replaced the active owner's observation: before=%+v after=%+v", owner, after)
	}
}

func TestCycleIsolationProfileCannotCaptureHalfActiveCycle(t *testing.T) {
	e, _, _ := cycleIsolationRunningFixture(t)
	if snapshot, err := e.captureCandidateProfileAt(time.Now()); err == nil || snapshot != nil {
		t.Fatal("profile capture returned a tuple during an active cycle", err)
	}
}

func TestCycleIsolationRestoreCannotResetActiveCycle(t *testing.T) {
	e, s, owner := cycleIsolationRunningFixture(t)
	done := make(chan struct{})
	go func() { defer close(done); e.RestoreState() }()
	select {
	case <-done:
		t.Error("restore reset runtime state while owner cycle was fetching source")
	case <-time.After(100 * time.Millisecond):
	}
	close(s.release)
	select {
	case <-owner:
	case <-time.After(2 * time.Second):
		t.Fatal("owner cycle did not finish")
	}
	select {
	case <-done:
	case <-time.After(2 * time.Second):
		t.Fatal("restore did not finish after cycle owner left")
	}
}
