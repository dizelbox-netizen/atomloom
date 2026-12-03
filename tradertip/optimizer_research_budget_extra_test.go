package main

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"tradertip/internal/backtest"
	"tradertip/internal/strategy"
)

func optimizerBudgetFixture(t *testing.T, total int) (context.Context, *optimizerResearchBudget) {
	t.Helper()
	cfg := defaultOptCfg()
	cfg.MaxRuns = total
	cfg.Folds = 1
	cfg.TopK = 1
	cfg.Stratify = false
	cfg.RandomSeed = "9223372036854775807"
	ctx, b, err := newOptimizerResearchContext(context.Background(), cfg, 1, optimizerBudgetScope{root: t.TempDir(), runID: "synthetic-budget"})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(b.cancel)
	return ctx, b
}
func optimizerCountingRunner(count *atomic.Int64) optBasketRunner {
	return func(_ interface{}, _ []backtest.BasketStock, _ backtest.BasketParams) *backtest.BasketResult {
		count.Add(1)
		return &backtest.BasketResult{Full: backtest.Report{InputError: "SYNTHETIC_COUNTER_ONLY"}}
	}
}
func TestOptimizerBudgetReservationsProtectLaterStages(t *testing.T) {
	ctx, b := optimizerBudgetFixture(t, 6)
	var calls atomic.Int64
	run := optimizerCountingRunner(&calls)
	for _, stage := range []string{"base", "exit_timing", "sensitivity", "search", "validation", "final", "final_validation"} {
		optimizerBudgetRunner(ctx, stage, run)(nil, nil, backtest.BasketParams{})
	}
	state := b.snapshot()
	if calls.Load() != 6 || state.Started != 6 || state.Admitted != 6 || state.Plan.Development != 3 ||
		state.ByStage["exit_timing"] != 1 || state.Denied["search"] != 1 || state.Error != "" {
		t.Fatal("stage reservation/global count differs", calls.Load(), state)
	}
	raw, err := os.ReadFile(optRegistryPath(b.scope.root))
	if err != nil {
		t.Fatal(err)
	}
	lines := strings.Split(strings.TrimSpace(string(raw)), "\n")
	if len(lines) != 12 {
		t.Fatal("all admissions/returns not traced", len(lines))
	}
	for _, line := range lines {
		var record map[string]any
		if json.Unmarshal([]byte(line), &record) != nil || record["jobId"] != "synthetic-budget" || record["randomSeed"] != "9223372036854775807" {
			t.Fatal("trace lost job/seed", line)
		}
	}
}
func TestOptimizerBudgetConcurrentAdmissionNeverOverspends(t *testing.T) {
	ctx, b := optimizerBudgetFixture(t, 11)
	var calls atomic.Int64
	run := optimizerBudgetRunner(ctx, "search", optimizerCountingRunner(&calls))
	var wg sync.WaitGroup
	for i := 0; i < 32; i++ {
		wg.Add(1)
		go func() { defer wg.Done(); run(nil, nil, backtest.BasketParams{}) }()
	}
	wg.Wait()
	state := b.snapshot()
	if calls.Load() != 8 || state.Admitted != 8 || state.Started != 8 || state.Denied["search"] != 24 {
		t.Fatal("concurrent admission exceeded declared development count", calls.Load(), state)
	}
}
func TestOptimizerBudgetRecordFailureBlocksBeforeEvaluator(t *testing.T) {
	ctx, b := optimizerBudgetFixture(t, 6)
	bad := filepath.Join(t.TempDir(), "file")
	if err := os.WriteFile(bad, []byte("obstruction"), 0600); err != nil {
		t.Fatal(err)
	}
	b.scope.root = bad
	var calls atomic.Int64
	r := optimizerBudgetRunner(ctx, "base", optimizerCountingRunner(&calls))(nil, nil, backtest.BasketParams{})
	if calls.Load() != 0 || r.Full.InputError == "" || b.snapshot().Error == "" || b.snapshot().Started != 0 {
		t.Fatal("failed durable admission reached evaluator")
	}
}
func TestOptimizerBudgetRecordReturnFailurePreservesObservationAndBlocks(t *testing.T) {
	ctx, b := optimizerBudgetFixture(t, 6)
	observed := &backtest.BasketResult{Full: backtest.Report{Capital: 98765, Trades: 2, TotalRetPct: -1.235}}
	var calls int
	run := optimizerBudgetRunner(ctx, "base", func(_ interface{}, _ []backtest.BasketStock, _ backtest.BasketParams) *backtest.BasketResult {
		calls++
		// Admission is durable, then simulate an unavailable trace destination.
		path := optRegistryPath(b.scope.root)
		if err := os.Rename(path, path+".retained"); err != nil {
			t.Fatal(err)
		}
		if err := os.Mkdir(path, 0700); err != nil {
			t.Fatal(err)
		}
		return observed
	})
	if result := run(nil, nil, backtest.BasketParams{}); result != observed {
		t.Fatal("completion trace failure discarded an observed result", result)
	}
	if result := run(nil, nil, backtest.BasketParams{}); calls != 1 || result.Full.InputError == "" {
		t.Fatal("trace failure admitted more work", calls, result)
	}
	job := &optJob{control: b, st: optState{Best: &optRes{N: observed.Full.Trades, PnL: -1235}}}
	if err := job.publishTerminal(ctx, t.TempDir()); err != nil {
		t.Fatal(err)
	}
	state := job.snapshot()
	if state.Error == "" || state.Phase != "ошибка" || state.Best == nil || state.Best.PnL != -1235 || state.Runs != 1 {
		t.Fatal("terminal did not preserve metrics together with trace error", state)
	}
}
func TestOptimizerBudgetDeadlineAndUnknownStageDenyWork(t *testing.T) {
	ctx, b := optimizerBudgetFixture(t, 6)
	var calls atomic.Int64
	expired, cancel := context.WithDeadline(ctx, time.Now().Add(-time.Second))
	defer cancel()
	optimizerBudgetRunner(expired, "base", optimizerCountingRunner(&calls))(nil, nil, backtest.BasketParams{})
	if calls.Load() != 0 || b.snapshot().Admitted != 0 {
		t.Fatal("expired context admitted new work")
	}
	optimizerBudgetRunner(ctx, "unregistered_stage", optimizerCountingRunner(&calls))(nil, nil, backtest.BasketParams{})
	if calls.Load() != 0 || b.snapshot().Error == "" {
		t.Fatal("unknown stage escaped budget")
	}
}
func TestOptimizerBudgetSeedReplayAndCanonicalOrder(t *testing.T) {
	ctx, b := optimizerBudgetFixture(t, 6)
	_ = ctx
	first, seed, err := optimizerRandom(b.cfg)
	if err != nil || seed != b.cfg.RandomSeed {
		t.Fatal(err)
	}
	second, _, _ := optimizerRandom(b.cfg)
	chunks := optChunks(gridAxesAll(false), defaultOptCfg().ChunkSize)
	if len(chunks) == 0 {
		t.Fatal("missing real search axes")
	}
	for i := 0; i < 30; i++ {
		if !reflect.DeepEqual(optRandomCombo(chunks[0], first), optRandomCombo(chunks[0], second)) {
			t.Fatal("same recorded seed changed proposals")
		}
	}
	input := []string{"C", "A", "B"}
	optimizerOrderTickers(input)
	if input[0] != "C" {
		t.Fatal("ordering mutated caller inputs")
	}
	cfg := defaultOptCfg()
	_, generated, err := optimizerRandom(cfg)
	if err != nil || generated == "" {
		t.Fatal("automatic seed not returned")
	}
	cfg.RandomSeed = generated
	if _, replayed, err := optimizerRandom(cfg); err != nil || replayed != generated {
		t.Fatal("automatic seed not replayable")
	}
	for _, invalid := range []string{"01", "+1", "-0", "1.5", "9223372036854775808"} {
		cfg.RandomSeed = invalid
		if validateOptCfg(cfg) == nil {
			t.Fatal("noncanonical seed accepted", invalid)
		}
	}
}
func TestOptimizerBudgetSeedReplayTPEAndGA(t *testing.T) {
	cfg := defaultOptCfg()
	cfg.RandomSeed = "-9223372036854775808"
	chunk := optChunks(gridAxesAll(false), cfg.ChunkSize)[0]
	// A synthetic deterministic objective exercises stateful proposal changes.
	// No market data, financial experiment or claim about strategy quality.
	score := func(vals map[string]float64) float64 {
		var value float64
		for i, d := range chunk.Defs {
			value += float64(i+1) * vals[d.Name]
		}
		return value
	}
	for _, engine := range []string{"tpe", "ga"} {
		t.Run(engine, func(t *testing.T) {
			replay := func(c optCfg) []map[string]float64 {
				rnd, _, err := optimizerRandom(c)
				if err != nil {
					t.Fatal(err)
				}
				var trace, pop []map[string]float64
				var hist []optHistItem
				var fits []float64
				for i := 0; i < 12; i++ {
					vals := optRandomCombo(chunk, rnd)
					pop = append(pop, vals)
					fits = append(fits, score(vals))
					hist = append(hist, optHistItem{vals: vals, fitness: score(vals), valid: true})
					trace = append(trace, vals)
				}
				for step := 0; step < 4; step++ {
					if engine == "ga" {
						pop = gaEvolve(chunk, pop, fits, 1, rnd)
						fits = nil
						for _, vals := range pop {
							trace = append(trace, vals)
							fits = append(fits, score(vals))
						}
					} else {
						for i := 0; i < 12; i++ {
							vals := tpeSample(chunk, hist, 0.15, rnd)
							trace = append(trace, vals)
							hist = append(hist, optHistItem{vals: vals, fitness: score(vals), valid: true})
						}
					}
				}
				return trace
			}
			first := replay(cfg)
			if len(first) != 60 || !reflect.DeepEqual(first, replay(cfg)) {
				t.Fatal("same seed and same synthetic history changed proposals")
			}
			cfg2 := cfg
			cfg2.RandomSeed = "123"
			if reflect.DeepEqual(first, replay(cfg2)) {
				t.Fatal("replay check does not distinguish different random streams")
			}
		})
	}
}
func TestOptimizerBudgetForwardAndFinalShareRealQuota(t *testing.T) {
	raw, stocks, c, fit, folds := optIsolationFixture(t)
	cfg := defaultOptCfg()
	cfg.MaxRuns = 7
	cfg.Folds = 2
	cfg.TopK = 1
	cfg.Stratify = false
	cfg.Fit = fit
	cfg.RandomSeed = "123"
	ctx, b, err := newOptimizerResearchContext(context.Background(), cfg, 1, optimizerBudgetScope{root: t.TempDir(), runID: "synthetic-forward"})
	if err != nil {
		t.Fatal(err)
	}
	defer b.cancel()
	run := optIsolationRunner(raw)
	ec := optIsolationContext(t, stocks, folds[0], fit)
	optEvalWith(ec, c, optimizerBudgetRunner(ctx, "base", run))
	optForwardValidation(cfg, stocks, folds, []optRes{{Cfg: c, Valid: true}}, strategy.NewSet(strategy.SetConfig{}), run, ctx)
	optFinalizeResult(ec, c, cfg, stocks, folds, strategy.NewSet(strategy.SetConfig{}), run, ctx)
	state := b.snapshot()
	if state.Admitted > cfg.MaxRuns || state.ByStage["base"] != 1 || state.ByStage["validation"] != 2 || state.ByStage["final"] != 1 {
		t.Fatal("actual helper path bypassed shared quota", state)
	}
}
func TestOptimizerBudgetProfileReservationsAreDeclared(t *testing.T) {
	cfg := defaultOptCfg()
	p, err := optimizerPlan(cfg, 12)
	if err != nil || p.Total != 900 || p.Validation != 30 || p.Final != 4 || p.Profiles != 180 || p.Development != 686 {
		t.Fatal("existing values changed or reserve arithmetic wrong", p, err)
	}
	cfg.ProfileRuns = 2
	p, err = optimizerPlan(cfg, 3)
	if err != nil || p.Profiles != 2 {
		t.Fatal("configurable profile count ignored", p, err)
	}
	cfg.MaxRuns = 2
	if _, err := optimizerPlan(cfg, 12); err == nil {
		t.Fatal("insufficient declared plan silently expanded")
	}
}
func TestOptimizerBudgetProfileReservationsPoolCharges(t *testing.T) {
	raw, stocks, combo, fit, folds := optIsolationFixture(t)
	cfg := defaultOptCfg()
	cfg.MaxRuns, cfg.TopK, cfg.Folds, cfg.ProfileRuns = 6, 1, 1, 2
	cfg.RandomSeed = "17"
	ctx, budget, err := newOptimizerResearchContext(context.Background(), cfg, 3)
	if err != nil {
		t.Fatal(err)
	}
	defer budget.cancel()
	ec := optIsolationContext(t, stocks, folds[0], fit)
	var calls atomic.Int64
	actual := optIsolationRunner(raw)
	ec.runner = func(i interface{}, s []backtest.BasketStock, p backtest.BasketParams) *backtest.BasketResult {
		calls.Add(1)
		return actual(i, s, p)
	}
	pool := startEvalPool(ctx, ec)
	defer pool.close()
	for i := 0; i < 3; i++ {
		result := pool.submit(combo, "profile")
		if i < 2 && !result.Valid || i == 2 && result.Valid {
			t.Fatal("pool failed to distinguish admitted profile from overrun", i, result)
		}
	}
	state := budget.snapshot()
	if calls.Load() != 2 || state.ByStage["profile"] != 2 || state.Denied["profile"] != 1 || state.Plan.Profiles != 2 || state.Error == "" {
		t.Fatal("profile pool did not use declared quota", calls.Load(), state)
	}
}
func TestOptimizerBudgetPreparationIsDistinctFromPortfolioCount(t *testing.T) {
	ctx, b := optimizerBudgetFixture(t, 6)
	for i := 0; i < 3; i++ {
		if err := optimizerPreparation(ctx, "synthetic_signals"); err != nil {
			t.Fatal(err)
		}
	}
	state := b.snapshot()
	if state.Admitted != 0 || state.Started != 0 || state.Preparations["synthetic_signals"] != 3 {
		t.Fatal("preparation confused with portfolio run", state)
	}
}
