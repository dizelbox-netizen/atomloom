package main

import (
	"bytes"
	"context"
	"encoding/json"
	"testing"

	"tradertip/internal/backtest"
	"tradertip/internal/strategy"
)

func TestOptimizerCostStressReplaysSelectedFoldsWithinFinalBudget(t *testing.T) {
	raw, stocks, combo, fit, folds := optIsolationFixture(t)
	cfg := defaultOptCfg()
	cfg.MaxRuns, cfg.Folds, cfg.TopK, cfg.Stratify = 7, len(folds), 1, false
	fit.NMinTest = 1
	cfg.Fit, cfg.WFMinTrades, cfg.InitialCapital = fit, 1, 1_000_000
	ctx, budget, err := newOptimizerResearchContext(context.Background(), cfg, 1)
	if err != nil {
		t.Fatal(err)
	}
	defer budget.cancel()
	ind := strategy.NewSet(strategy.SetConfig{})
	run := optIsolationRunner(raw)
	development := optEvalWith(optIsolationContext(t, stocks, folds[0], fit), combo, run)
	stable, _ := optForwardValidation(cfg, stocks, folds, []optRes{development}, ind, run, ctx)
	if len(stable) != 1 {
		t.Fatalf("expected a profitable base candidate, got %d", len(stable))
	}
	selected := stable[0]
	base := optimizerParams(combo, cfg.InitialCapital)
	calls := 0
	stress := optEvaluateCostStress(ctx, cfg, stocks, folds, selected, ind,
		func(ind interface{}, slice []backtest.BasketStock, p backtest.BasketParams) *backtest.BasketResult {
			calls++
			if p.Cost.CommissionPct != base.Cost.CommissionPct*2 || p.Cost.SpreadPct != base.Cost.SpreadPct*2 ||
				p.Cost.SlippagePct != base.Cost.SlippagePct*2 || p.Initial != cfg.InitialCapital || p.Signals == nil {
				t.Fatal("stress execution used different sizing or failed to double costs", p.Cost, p.Initial)
			}
			return run(ind, slice, p)
		})
	if calls != len(folds) || stress.NetRub == nil || len(stress.Folds) != len(folds) || *stress.NetRub >= selected.TestPnL {
		t.Fatalf("expected higher costs to lower measured net, got %+v against %.2f", stress, selected.TestPnL)
	}
	for i, fold := range stress.Folds {
		if fold.Window != folds[i] || fold.Metrics.Initial != cfg.InitialCapital || fold.Metrics.Trades != 1 {
			t.Fatalf("stress evaluated different dates, capital or trade count: %+v", fold)
		}
	}
	selected.CostStress = stress
	persisted, err := json.Marshal(optState{Best: &selected})
	if err != nil {
		t.Fatal(err)
	}
	var restored optState
	if err := json.Unmarshal(persisted, &restored); err != nil {
		t.Fatal(err)
	}
	want, err := json.Marshal(stress)
	if err != nil {
		t.Fatal(err)
	}
	reencoded, err := json.Marshal(restored.Best.CostStress)
	if err != nil || !bytes.Equal(want, reencoded) || restored.Best.TestPnL != selected.TestPnL {
		t.Fatal("candidate report did not round-trip stress results or base net", err)
	}
	exhausted := optEvaluateCostStress(ctx, cfg, stocks, folds, selected, ind, nil)
	view := budget.snapshot()
	if exhausted.NetRub != nil || exhausted.Reason == "" || len(exhausted.Folds) != 0 ||
		view.ByStage["final_cost_stress"] != len(folds) || view.Error != "" || len(view.Denied) > 0 {
		t.Fatal("insufficient stress budget should leave a reason and preserve the run", exhausted, view)
	}
}
