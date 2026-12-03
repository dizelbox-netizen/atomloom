package main

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"

	"tradertip/internal/backtest"
	"tradertip/internal/strategy"
)

type optimizerRecordingWriter struct {
	mu     sync.Mutex
	calls  int
	saved  optState
	err    error
	panics bool
}

func (w *optimizerRecordingWriter) Save(state optState) error {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.calls++
	w.saved = state
	if w.panics {
		panic("synthetic writer failure")
	}
	return w.err
}

func TestOptimizerLifecyclePublicationStateAndFailure(t *testing.T) {
	writer := &optimizerBlockedWriter{entered: make(chan struct{}), release: make(chan struct{}), err: errors.New("synthetic disk failure")}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	g := &optJob{st: optState{Running: true, Best: &optRes{Valid: true}}, reports: writer, cancel: cancel}
	d := &dashboard{tuneDataDir: t.TempDir(), optJob: g}
	done := make(chan struct{})
	var once sync.Once
	release := func() { once.Do(func() { close(writer.release) }) }
	defer release()
	go func() { defer close(done); _ = g.publishTerminal(ctx, d.tuneDataDir) }()
	optimizerTestWait(t, writer.entered)
	if g.cancelOpt() {
		t.Fatal("cancellation accepted after the terminal decision")
	}
	if _, _, err := d.claimOptimizerJob(1, 1, defaultOptCfg()); err == nil {
		t.Fatal("new task admitted while report writer blocked")
	}
	if _, err := d.applyOpt(""); err == nil {
		t.Fatal("candidate admitted before report persistence")
	}
	w := httptest.NewRecorder()
	d.apiTuneOptStateHandler(w, httptest.NewRequest(http.MethodGet, "/api/tune/opt/state", nil))
	var view optState
	if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &view) != nil || !view.Running || view.Phase != "сохранение отчёта" {
		t.Fatal("API presented terminal state before persistence", w.Code, w.Body.String())
	}
	release()
	optimizerTestWait(t, done)
	terminal := g.snapshot()
	if terminal.Running || !strings.Contains(terminal.Error, "synthetic disk failure") || terminal.Phase != "ошибка" || terminal.RunID == "" {
		t.Fatal("write failure acknowledged as complete", terminal)
	}
	if _, err := d.applyOpt(""); err == nil {
		t.Fatal("failed persistence became a candidate")
	}
}
func TestOptimizerLifecycleOldCleanupCannotCancelNextRun(t *testing.T) {
	oldCtx, cancelOld := context.WithCancel(context.Background())
	defer cancelOld()
	entered, release := make(chan struct{}), make(chan struct{})
	var once sync.Once
	open := func() { once.Do(func() { close(release) }) }
	defer open()
	writer := &optimizerRecordingWriter{}
	old := &optJob{st: optState{Running: true, Verdict: "FIRST"}, reports: writer, cancel: func() { close(entered); <-release; cancelOld() }}
	d := &dashboard{tuneDataDir: t.TempDir(), optJob: old}
	done := make(chan struct{})
	go func() { defer close(done); _ = old.publishTerminal(oldCtx, d.tuneDataDir) }()
	optimizerTestWait(t, entered)
	next, nextCtx, err := d.claimOptimizerJob(1, 1, defaultOptCfg())
	if err != nil {
		t.Fatal(err)
	}
	defer next.runStore.lock.Close()
	defer next.cancelOpt()
	if next == old || next.snapshot().RunID == old.snapshot().RunID || next.snapshot().RunID == "" {
		t.Fatal("run identity or state reused")
	}
	open()
	optimizerTestWait(t, done)
	if nextCtx.Err() != nil || oldCtx.Err() == nil || !next.snapshot().Running || old.snapshot().Verdict != "FIRST" {
		t.Fatal("previous cleanup changed next run")
	}
}
func TestOptimizerLifecycleRepeatedFinishAndWriterPanic(t *testing.T) {
	for _, panics := range []bool{false, true} {
		writer := &optimizerRecordingWriter{panics: panics}
		g := &optJob{st: optState{Running: true}, reports: writer}
		err := g.publishTerminal(context.Background(), t.TempDir())
		if (err != nil) != panics {
			t.Fatal("writer panic not contained", err)
		}
		if err := g.publishTerminal(context.Background(), t.TempDir()); err == nil {
			t.Fatal("terminal state published twice")
		}
		g.runConfigured(context.Background(), &dashboard{tuneDataDir: t.TempDir()}, 1, 1, defaultOptCfg())
		if writer.calls != 1 || g.snapshot().Running {
			t.Fatal("finished task was executed again")
		}
	}
}
func TestOptimizerLifecycleRunEntryPersistsCancellationAndMissingContext(t *testing.T) {
	optIsolationFixture(t) // Registered synthetic scope; no evaluator is entered.
	for _, kind := range []string{"cancelled", "missing_context"} {
		t.Run(kind, func(t *testing.T) {
			writer := &optimizerRecordingWriter{}
			g := &optJob{reports: writer}
			var ctx context.Context
			if kind == "cancelled" {
				c, cancel := context.WithCancel(context.Background())
				cancel()
				ctx = c
			}
			g.runConfigured(ctx, &dashboard{tuneDataDir: t.TempDir()}, 1, 1, defaultOptCfg())
			if writer.calls != 1 || g.snapshot().Running || writer.saved.RunID == "" {
				t.Fatal("early terminal outcome not saved")
			}
			if kind == "cancelled" && !writer.saved.Cancelled {
				t.Fatal("cancelled execution reported completed")
			}
			if kind == "missing_context" && writer.saved.Error == "" {
				t.Fatal("missing context reported success")
			}
		})
	}
}
func TestOptimizerLifecycleCancellationInLastForwardWindow(t *testing.T) {
	raw, stocks, c, fit, folds := optIsolationFixture(t)
	cfg := defaultOptCfg()
	fit.NMinTest = 1
	cfg.Fit = fit
	cfg.WFMinTrades = 1
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	calls := 0
	run := optIsolationRunner(raw)
	controlled := func(ind interface{}, s []backtest.BasketStock, p backtest.BasketParams) *backtest.BasketResult {
		calls++
		r := run(ind, s, p)
		cancel()
		return r
	}
	stable, tested := optForwardValidation(cfg, stocks, folds[:1], []optRes{{Cfg: c, Valid: true}}, strategy.NewSet(strategy.SetConfig{}), controlled, ctx)
	if calls != 1 || len(stable) != 0 || len(tested) != 1 || !tested[0].WFInsufficient || len(tested[0].Validation) != 1 || tested[0].Validation[0].Status != "CANCELLED" || tested[0].Validation[0].Metrics == nil || tested[0].Validation[0].Metrics.Trades < 1 {
		t.Fatal("last in-flight outcome lost or cancellation admitted as stable", stable, tested)
	}
}
func TestOptimizerLifecycleDiskReportBelongsToRun(t *testing.T) {
	root := t.TempDir()
	g := &optJob{st: optState{Running: true, Verdict: "SYNTHETIC_DIAGNOSTIC"}}
	if err := g.publishTerminal(context.Background(), root); err != nil {
		t.Fatal(err)
	}
	saved, err := readOptReport(root)
	if err != nil || saved.RunID != g.snapshot().RunID || saved.Running || saved.Verdict != "SYNTHETIC_DIAGNOSTIC" {
		t.Fatal("terminal report does not identify its run", saved, err)
	}
}
func TestOptimizerLifecycleClaimOwnsConfigAndContext(t *testing.T) {
	d := &dashboard{tuneDataDir: t.TempDir()}
	cfg := defaultOptCfg()
	cfg.ATRStopKs = []float64{1, 2}
	g, ctx, err := d.claimOptimizerJob(1, 1, cfg)
	if err != nil {
		t.Fatal(err)
	}
	defer g.runStore.lock.Close()
	defer g.cancelOpt()
	cfg.ATRStopKs[0] = 99
	if g.snapshot().Configuration.ATRStopKs[0] != 1 || ctx.Err() != nil {
		t.Fatal("caller retained mutable run inputs")
	}
	if _, _, err := d.claimOptimizerJob(1, 1, cfg); err == nil {
		t.Fatal("simultaneous claim admitted")
	}
}
func TestOptimizerLifecycleCancellationBeforeFinalizeAndForward(t *testing.T) {
	raw, stocks, c, fit, folds := optIsolationFixture(t)
	_ = raw
	cfg := defaultOptCfg()
	cfg.Fit = fit
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	calls := 0
	run := func(_ interface{}, _ []backtest.BasketStock, _ backtest.BasketParams) *backtest.BasketResult {
		calls++
		return nil
	}
	r := optFinalizeResult(nil, c, cfg, stocks, folds, strategy.NewSet(strategy.SetConfig{}), run, ctx)
	if r.Valid || calls != 0 {
		t.Fatal("finalization evaluated after cancellation")
	}
	stable, tested := optForwardValidation(cfg, stocks, folds, []optRes{{Valid: true, Cfg: c}}, strategy.NewSet(strategy.SetConfig{}), run, ctx)
	if calls != 0 || len(stable) != 0 || len(tested) != 1 || !tested[0].WFInsufficient {
		t.Fatal("forward replay entered after cancellation")
	}
	for _, window := range tested[0].Validation {
		if window.Status != "CANCELLED" || window.Metrics != nil {
			t.Fatal("cancelled window has fabricated metrics", window)
		}
	}
}
func TestOptimizerLifecycleCancelledPoolIsSerializable(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	pool := startEvalPool(ctx, nil)
	defer pool.close()
	result := pool.submit(gridCombo{})
	if result.Valid || result.Reason != "отменено" {
		t.Fatal("cancelled worker evaluated input", result)
	}
	if _, err := json.Marshal(result); err != nil {
		t.Fatal("cancelled worker outcome cannot be recorded", err)
	}
}
