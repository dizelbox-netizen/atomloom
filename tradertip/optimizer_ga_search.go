package main

import (
	"context"
	"math/rand"
)

// Search state is owned by one job and its sequential proposal loop.
type optimizerSearchMemo struct{ results map[string]optRes }

func newOptimizerSearchMemo() *optimizerSearchMemo {
	return &optimizerSearchMemo{results: map[string]optRes{}}
}
func (m *optimizerSearchMemo) evaluate(c gridCombo, run func() optRes) (optRes, bool) {
	key := optComboKey(c)
	if result, exists := m.results[key]; exists {
		return result, false
	}
	r := run()
	m.results[key] = r
	return r, true
}

type optimizerGASummary struct {
	PopulationTarget int    `json:"populationTarget"`
	PopulationSizes  []int  `json:"populationSizes"`
	Proposals        int    `json:"proposals"`
	Generations      int    `json:"generations"`
	Stop             string `json:"stop,omitempty"`
	Error            string `json:"error,omitempty"`
}

func optimizerSearchGA(ctx context.Context, cfg optCfg, chunk optChunk, limit int, rnd *rand.Rand, tops []gridCombo, allow func() bool, evaluate func(map[string]float64) optRes) optimizerGASummary {
	summary := optimizerGASummary{PopulationTarget: cfg.PopSize}
	if err := validateOptCfg(cfg); err != nil {
		summary.Error = err.Error()
		return summary
	}
	if ctx == nil || rnd == nil || allow == nil || evaluate == nil || limit <= 0 {
		summary.Error = "GA requires context, RNG, callbacks and a positive proposal limit"
		return summary
	}
	canContinue := func() bool {
		if ctx.Err() != nil {
			summary.Stop = "отменено"
			return false
		}
		if summary.Proposals >= limit {
			return false
		}
		if !allow() {
			summary.Stop = "лимит бюджета"
			return false
		}
		return true
	}
	var pop []map[string]float64
	var fits []float64
	for i := 0; i < cfg.PopSize && canContinue(); i++ {
		var vals map[string]float64
		if i >= cfg.SeedRandom && i < cfg.SeedRandom+cfg.SeedTop {
			vals = optSeedTopVals(chunk, tops, rnd)
		} else {
			vals = optRandomCombo(chunk, rnd)
		}
		r := evaluate(vals)
		pop = append(pop, vals)
		fits = append(fits, r.Fitness)
		summary.Proposals++
	}
	if len(pop) > 0 {
		summary.PopulationSizes = append(summary.PopulationSizes, len(pop))
	}
	if len(pop) != cfg.PopSize {
		return summary
	}
	for gen := 0; gen < cfg.Generations && canContinue(); gen++ {
		pop = gaEvolve(chunk, pop, fits, cfg.Elitism, rnd)
		fits = fits[:0]
		for _, vals := range pop {
			if !canContinue() {
				break
			}
			r := evaluate(vals)
			fits = append(fits, r.Fitness)
			summary.Proposals++
		}
		summary.Generations++
		summary.PopulationSizes = append(summary.PopulationSizes, len(fits))
		if len(fits) != len(pop) {
			return summary
		}
	}
	return summary
}
