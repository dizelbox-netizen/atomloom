package main

import (
	"context"
	"sync"
	"testing"
	"time"

	"tradertip/internal/backtest"
	"tradertip/internal/strategy"
)

// The writer controls an I/O completion boundary, without sleep-based races or
// market data. The real production publisher and admission method are exercised.
type optimizerBlockedWriter struct {
	entered, release chan struct{}
	mu               sync.Mutex
	saved            optState
	err              error
}

func (w *optimizerBlockedWriter) Save(s optState) error {
	w.mu.Lock()
	w.saved = s
	w.mu.Unlock()
	close(w.entered)
	<-w.release
	return w.err
}
func optimizerTestWait(t *testing.T, c <-chan struct{}) {
	t.Helper()
	select {
	case <-c:
	case <-time.After(5 * time.Second):
		t.Fatal("controlled optimizer operation did not reach boundary")
	}
}

func TestOptimizerLifecycleAdmissionWaitsForPublication(t *testing.T) {
	optIsolationFixture(t)
	ctx := context.Background()
	writer := &optimizerBlockedWriter{entered: make(chan struct{}), release: make(chan struct{})}
	g := &optJob{st: optState{Running: true, Phase: "последний расчёт", Verdict: "first"}, reports: writer}
	d := &dashboard{tuneDataDir: t.TempDir(), optJob: g}
	done := make(chan struct{})
	go func() { defer close(done); _ = g.publishTerminal(ctx, d.tuneDataDir) }()
	optimizerTestWait(t, writer.entered)
	err := d.startOptConfigured(1, 1, defaultOptCfg())
	close(writer.release)
	optimizerTestWait(t, done)
	if err == nil {
		t.Fatal("next start admitted before previous terminal report was persisted")
	}
}
func TestOptimizerLifecycleAcceptedCancelIsPersisted(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	writer := &optimizerBlockedWriter{entered: make(chan struct{}), release: make(chan struct{})}
	g := &optJob{st: optState{Running: true, Phase: "последний расчёт", Best: &optRes{Valid: true}}, cancel: cancel, reports: writer}
	if !g.cancelOpt() {
		t.Fatal("fixture did not accept cancel")
	}
	done := make(chan struct{})
	go func() { defer close(done); _ = g.publishTerminal(ctx, t.TempDir()) }()
	optimizerTestWait(t, writer.entered)
	close(writer.release)
	optimizerTestWait(t, done)
	writer.mu.Lock()
	saved := writer.saved
	writer.mu.Unlock()
	if !saved.Cancelled || saved.Phase != "отменено" || g.snapshot().Running {
		t.Fatal("accepted cancellation persisted as completed", saved.Phase, saved.Cancelled)
	}
}
func TestOptimizerLifecycleCancelBetweenForwardWindows(t *testing.T) {
	raw, stocks, c, fit, folds := optIsolationFixture(t)
	cfg := defaultOptCfg()
	cfg.Fit = fit
	cfg.WFMinTrades = 1
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	calls := 0
	run := optIsolationRunner(raw)
	controlled := func(ind interface{}, s []backtest.BasketStock, p backtest.BasketParams) *backtest.BasketResult {
		calls++
		result := run(ind, s, p)
		cancel()
		return result
	}
	stable, tested := optForwardValidation(cfg, stocks, folds, []optRes{{Cfg: c, Valid: true}}, strategy.NewSet(strategy.SetConfig{}), controlled, ctx)
	if calls != 1 || len(stable) != 0 || len(tested) != 1 || !tested[0].WFInsufficient {
		t.Fatalf("cancellation entered another forward window: calls=%d stable=%d tested=%+v", calls, len(stable), tested)
	}
}
