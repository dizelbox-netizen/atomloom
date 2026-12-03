package main

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"tradertip/internal/broker"
	"tradertip/internal/strategy"
	"tradertip/internal/tune"
)

func TestCycleIsolationCanceledWaiterNeverRunsAfterRelease(t *testing.T) {
	e, s, owner := cycleIsolationRunningFixture(t)
	ctx, cancel := context.WithTimeout(context.Background(), 50*time.Millisecond)
	defer cancel()
	e.Cycle(ctx, s, mandatoryChoiceIndicator{strategy.Hold}, []Stock{{Ticker: "SBER"}}, 1, 2, 0, 0)
	if ctx.Err() != context.DeadlineExceeded || s.calls.Load() != 1 {
		t.Fatal("waiting deadline did not cover admission")
	}
	close(s.release)
	select {
	case <-owner:
	case <-time.After(2 * time.Second):
		t.Fatal("owner did not finish")
	}
	e.Cycle(context.Background(), s, mandatoryChoiceIndicator{strategy.Hold}, []Stock{{Ticker: "SBER"}}, 1, 2, 0, 0)
	if s.calls.Load() != 2 || e.cycleSequence != 2 || e.CycleObservation().State != "completed" {
		t.Fatal("cancelled waiter left work or status behind", s.calls.Load(), e.cycleSequence, e.CycleObservation())
	}
	if root := os.Getenv("TRADERTIP_CYCLE_ISOLATION_EXPORT"); root != "" {
		if err := os.MkdirAll(root, 0700); err != nil {
			t.Fatal(err)
		}
		raw, err := json.MarshalIndent(map[string]any{"scenario": "owner-queued-deadline-release-next-cycle", "sourceCalls": s.calls.Load(), "startedCycles": e.cycleSequence, "waiterError": ctx.Err().Error(), "observation": e.CycleObservation(), "brokerOrders": 0}, "", "  ")
		if err != nil {
			t.Fatal(err)
		}
		if err = os.WriteFile(filepath.Join(root, "admission.json"), raw, 0600); err != nil {
			t.Fatal(err)
		}
	}
}

func TestCycleIsolationPreCanceledCallerCannotReplaceOwnerStatus(t *testing.T) {
	e, s, _ := cycleIsolationRunningFixture(t)
	before := e.CycleObservation()
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	e.Cycle(ctx, s, mandatoryChoiceIndicator{strategy.Hold}, []Stock{{Ticker: "SBER"}}, 1, 2, 0, 0)
	after := e.CycleObservation()
	if before.StartedAt != after.StartedAt || after.State != "running" || s.calls.Load() != 1 {
		t.Fatal("pre-cancelled caller replaced owner state", before, after)
	}
}

func TestCycleIsolationProfileAPIRefusesActiveCycleWithoutStaleMetadata(t *testing.T) {
	e, _, _ := cycleIsolationRunningFixture(t)
	d := &dashboard{eng: e, ind: strategy.NewSet(strategy.SetConfig{}), interval: 1, history: 2, stocks: []Stock{{Ticker: "SBER"}}}
	w := httptest.NewRecorder()
	d.apiCandidateProfileHandler(w, httptest.NewRequest(http.MethodGet, "/api/execution/profile", nil))
	var result candidateProfileResponse
	if w.Code != http.StatusServiceUnavailable || json.Unmarshal(w.Body.Bytes(), &result) != nil || result.Available || result.ID != "" || result.Definition.Available || result.Observation.Available || !result.ValidUntil.IsZero() {
		t.Fatal("active cycle inherited ready diagnostic metadata", w.Body.String())
	}
}

type cycleIsolationCapturePolicy struct {
	fakeTuneProvider
	started, release chan struct{}
	once             sync.Once
}

func (p *cycleIsolationCapturePolicy) TrySnapshotExecution(tune.Bases) (*tune.ExecutionSnapshot, error) {
	p.once.Do(func() { close(p.started) })
	<-p.release
	return nil, tune.ErrExecutionSnapshotBusy
}

func cycleIsolationCapturingFixture(t *testing.T) (*Engine, chan struct{}, func()) {
	t.Helper()
	e := recoveryEngine(t, filepath.Join(t.TempDir(), "state.json"), &fakeBroker{}, nil)
	p := &cycleIsolationCapturePolicy{started: make(chan struct{}), release: make(chan struct{})}
	e.tuneP = p // isolated fake dependency; no attachment to a running process
	done := make(chan struct{})
	go func() { defer close(done); _, _ = e.captureCandidateProfileAt(time.Now()) }()
	var release sync.Once
	t.Cleanup(func() {
		release.Do(func() { close(p.release) })
		select {
		case <-done:
		case <-time.After(2 * time.Second):
			t.Error("capture did not stop")
		}
	})
	select {
	case <-p.started:
	case <-time.After(2 * time.Second):
		t.Fatal("capture did not reach dependency")
	}
	return e, done, func() { release.Do(func() { close(p.release) }) }
}

func TestCycleIsolationDiagnosticOwnsLifecycleUntilCaptureEnds(t *testing.T) {
	e, done, release := cycleIsolationCapturingFixture(t)
	s := &cycleIsolationSource{started: make(chan struct{}), release: make(chan struct{})}
	ctx, cancel := context.WithTimeout(context.Background(), 50*time.Millisecond)
	defer cancel()
	e.Cycle(ctx, s, mandatoryChoiceIndicator{strategy.Hold}, []Stock{{Ticker: "SBER"}}, 1, 2, 0, 0)
	if s.calls.Load() != 0 || e.CycleObservation().State != "not_started" {
		t.Fatal("cycle crossed an ongoing diagnostic capture")
	}
	release()
	select {
	case <-done:
	case <-time.After(2 * time.Second):
		t.Fatal("capture did not return")
	}
	if !e.cycleMu.TryLock() {
		t.Fatal("capture leaked lifecycle ownership")
	}
	e.cycleMu.Unlock()
}

func TestCycleIsolationRestoreCannotStartUnderDiagnosticCapture(t *testing.T) {
	e, captureDone, release := cycleIsolationCapturingFixture(t)
	done := make(chan struct{})
	go func() { defer close(done); e.RestoreState() }()
	select {
	case <-done:
		t.Fatal("restore crossed active profile capture")
	case <-time.After(50 * time.Millisecond):
	}
	release()
	select {
	case <-captureDone:
	case <-time.After(2 * time.Second):
		t.Fatal("capture did not finish")
	}
	select {
	case <-done:
	case <-time.After(2 * time.Second):
		t.Fatal("restore did not finish")
	}
	if !e.cycleMu.TryLock() {
		t.Fatal("restore leaked lifecycle ownership")
	}
	e.cycleMu.Unlock()
}

func TestCycleIsolationBlockedMarketReadDoesNotBlockIndependentReduction(t *testing.T) {
	br := &fakeBroker{positions: []broker.Position{{Ticker: "SBER", Qty: 10, AvgPrice: 100}}, balance: 1000}
	e := recoveryEngine(t, filepath.Join(t.TempDir(), "state.json"), br, nil)
	e.ledger["SBER"] = &ledgerPos{qty: 10, opened: 10, avg: 100}
	s := &cycleIsolationSource{started: make(chan struct{}), release: make(chan struct{})}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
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
			t.Error("cycle did not stop")
		}
	})
	select {
	case <-s.started:
	case <-time.After(2 * time.Second):
		t.Fatal("cycle not at source")
	}
	operation, stop := context.WithTimeout(context.Background(), time.Second)
	defer stop()
	if err := e.place(operation, Action{Ticker: "SBER", Shares: 5, Price: 100}, nil); err != nil {
		t.Fatal("lifecycle lock blocked independent reduction", err)
	}
	if br.sells != 1 || e.ledger["SBER"].qty != 5 {
		t.Fatal("independent reduction did not settle")
	}
}
