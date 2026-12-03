package main

import (
	"encoding/json"
	"math/rand"
	"testing"

	"tradertip/internal/backtest"
)

func TestOptimizerBudgetedTPEUsesShortSearchHistory(t *testing.T) {
	cfg := defaultOptCfg()
	chunk := optChunks(gridAxesAll(false), cfg.ChunkSize)[0]
	rng := rand.New(rand.NewSource(20261129))
	warmup := optimizerTPEWarmup(cfg.SeedRandom, 12)
	var history []optHistItem
	for i := 0; i < 12; i++ {
		vals, guided := optimizerObservedTPE(chunk, history, warmup, false, rng)
		if guided != (i >= 4) || len(vals) == 0 {
			t.Fatalf("proposal %d: guided=%v, history=%d, warmup=%d", i, guided, len(history), warmup)
		}
		history = append(history, optHistItem{vals: vals, fitness: float64(i) - 100})
	}
	if _, guided := optimizerObservedTPE(chunk, history, warmup, true, rng); guided {
		t.Fatal("rejected observations guided the sampler after an admissible anchor existed")
	}
	if history[0].fitness != -100 {
		t.Fatal("sampling changed the original observations")
	}
	for i := range history {
		history[i].fitness = FitInvalid
	}
	if _, guided := optimizerObservedTPE(chunk, history, warmup, false, rng); guided {
		t.Fatal("unscored results displaced random exploration")
	}
}

func TestOptimizerBudgetedTPEExplorationRequiresSettledAccount(t *testing.T) {
	fit := defaultFitCfg()
	fit.NMin = 10
	base := optRes{
		N: 6, Reason: optimizerMinimumTradesReason(6, 10), CapitalPnL: -400, Fitness: FitInvalid,
		DD: 0.01, Research: &backtest.BasketResearchInfo{BindingsConsistent: true}, ResearchArtifact: json.RawMessage(`{}`),
		Execution: &optCapitalExecution{EntryNotional: 1000, Turnover: 2000, PriceMove: -350, Adjustment: 20, Commission: 30},
	}
	if got, ok := optimizerTPEExplorationScore(base, fit, 1_000_000); !ok || got != -460 || base.Valid || base.Fitness != FitInvalid {
		t.Fatalf("expected a diagnostic score of -460 outside validation, got %v (%v)", got, ok)
	}
	for name, change := range map[string]func(*optRes){
		"unbound":    func(r *optRes) { r.Research = &backtest.BasketResearchInfo{} },
		"unsettled":  func(r *optRes) { r.Execution = nil },
		"ledger gap": func(r *optRes) { r.CapitalPnL = -401 },
		"loss limit": func(r *optRes) { r.Reason = "дневной лимит убытка" },
		"drawdown":   func(r *optRes) { r.DD = fit.DDMax + 0.01 },
		"admissible": func(r *optRes) { r.Valid = true },
	} {
		t.Run(name, func(t *testing.T) {
			result := base
			change(&result)
			if _, ok := optimizerTPEExplorationScore(result, fit, 1_000_000); ok {
				t.Fatal("unexpected diagnostic score", result)
			}
		})
	}
}
