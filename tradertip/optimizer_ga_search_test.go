package main

import (
	"context"
	"testing"
)

func optimizerConfigGAFixture(t *testing.T) (optCfg, optChunk) {
	t.Helper()
	cfg := defaultOptCfg()
	cfg.Engine, cfg.RandomSeed = "ga", "17"
	cfg.PopSize, cfg.SeedRandom, cfg.SeedTop, cfg.Elitism, cfg.Generations = 7, 2, 1, 1, 3
	return cfg, optChunks(gridAxesAll(false), cfg.ChunkSize)[0]
}
func TestOptimizerConfigGAPopulationMatches(t *testing.T) {
	cfg, chunk := optimizerConfigGAFixture(t)
	rnd, _, _ := optimizerRandom(cfg)
	calls := 0
	summary := optimizerSearchGA(context.Background(), cfg, chunk, 48, rnd, nil, func() bool { return true }, func(vals map[string]float64) optRes {
		calls++
		return optRes{Fitness: float64(calls), Valid: true}
	})
	if len(summary.PopulationSizes) != 4 || calls != 28 {
		t.Fatal("configured population not honored", summary, calls)
	}
	for _, size := range summary.PopulationSizes {
		if size != cfg.PopSize {
			t.Fatal("population depends on explicit seed count instead of ga_population", summary)
		}
	}
}
func TestOptimizerConfigGAZeroExplicitSeedsStillFillsPopulation(t *testing.T) {
	cfg, chunk := optimizerConfigGAFixture(t)
	cfg.SeedRandom, cfg.SeedTop = 0, 0
	rnd, _, _ := optimizerRandom(cfg)
	calls := 0
	summary := optimizerSearchGA(context.Background(), cfg, chunk, 48, rnd, nil, func() bool { return true }, func(vals map[string]float64) optRes {
		calls++
		return optRes{Fitness: float64(calls), Valid: true}
	})
	if calls != 28 || summary.PopulationSizes[0] != 7 {
		t.Fatal("valid zero seed counts silently disabled configured GA", calls, summary)
	}
}
func TestOptimizerConfigGADuplicateKeepsObservedFitness(t *testing.T) {
	memo := newOptimizerSearchMemo()
	calls := 0
	c := gridBaseCombo()
	compute := func() optRes { calls++; return optRes{Cfg: c, Fitness: 123, Valid: true, N: 7, PnL: -17} }
	first, fresh := memo.evaluate(c, compute)
	again, repeated := memo.evaluate(c, compute)
	if !fresh || repeated || calls != 1 || again.Fitness != first.Fitness || again.Valid != first.Valid || again.PnL != -17 {
		t.Fatal("duplicate loses the real observation used for selection", first, again, calls)
	}
}
