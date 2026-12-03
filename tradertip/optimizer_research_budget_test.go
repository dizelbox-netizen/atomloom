package main

import (
	"context"
	"reflect"
	"testing"

	"tradertip/internal/backtest"
	"tradertip/internal/strategy"
)

func TestOptimizerBudgetSeedIsRetained(t *testing.T) {
	cfg := defaultOptCfg()
	cfg.RandomSeed = "1234567890123456789"
	_, seed, err := optimizerRandom(cfg)
	if err != nil || seed != cfg.RandomSeed {
		t.Fatal("actual seed is not reproducible from saved config", seed, err)
	}
}
func TestOptimizerBudgetClaimHasDeadline(t *testing.T) {
	d := &dashboard{tuneDataDir: t.TempDir()}
	job, ctx, err := d.claimOptimizerJob(1, 1, defaultOptCfg())
	if err != nil {
		t.Fatal(err)
	}
	defer job.runStore.lock.Close()
	defer job.cancelOpt()
	if _, ok := ctx.Deadline(); !ok {
		t.Fatal("configured max_time_minutes does not limit the whole job context")
	}
}
func TestOptimizerBudgetValidationCannotExceedTotal(t *testing.T) {
	raw, stocks, c, fit, folds := optIsolationFixture(t)
	cfg := defaultOptCfg()
	cfg.MaxRuns = 1
	cfg.TopK = 1
	cfg.Folds = 2
	cfg.Stratify = false
	cfg.Fit = fit
	ctx, _, err := newOptimizerResearchContext(context.Background(), cfg, 1)
	if err != nil {
		return
	} // Insufficient declared budget must fail before evaluating.
	calls := 0
	run := optIsolationRunner(raw)
	counted := func(i interface{}, s []backtest.BasketStock, p backtest.BasketParams) *backtest.BasketResult {
		calls++
		return run(i, s, p)
	}
	optForwardValidation(cfg, stocks, folds, []optRes{{Cfg: c, Valid: true}}, strategy.NewSet(strategy.SetConfig{}), counted, ctx)
	if calls > cfg.MaxRuns {
		t.Fatalf("forward validation bypassed total budget: callbacks%d limit%d", calls, cfg.MaxRuns)
	}
}
func TestOptimizerBudgetProfileTickerOrderIsStable(t *testing.T) {
	before := []string{"C", "A", "B"}
	got := optimizerOrderTickers(before)
	if !reflect.DeepEqual(got, []string{"A", "B", "C"}) {
		t.Fatal("profile input order is not canonical", got)
	}
}
