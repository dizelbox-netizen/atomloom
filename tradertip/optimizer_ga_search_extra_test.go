package main

import (
	"context"
	"math"
	"reflect"
	"sync/atomic"
	"testing"
	"time"

	"tradertip/internal/backtest"
)

func TestOptimizerConfigGABoundedPopulationAndPartialGeneration(t *testing.T) {
	for _, tc := range []struct {
		name                                      string
		population, random, top, limit, proposals int
		sizes                                     []int
	}{
		{"explicit_seeds_exceed_population", 3, 24, 8, 48, 12, []int{3, 3, 3, 3}},
		{"fill_remaining_slots", 11, 2, 1, 48, 44, []int{11, 11, 11, 11}},
		{"partial_second_generation", 7, 2, 1, 10, 10, []int{7, 3}},
		{"partial_initial_population", 7, 2, 1, 2, 2, []int{2}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			cfg, chunk := optimizerConfigGAFixture(t)
			cfg.PopSize, cfg.SeedRandom, cfg.SeedTop = tc.population, tc.random, tc.top
			rnd, _, _ := optimizerRandom(cfg)
			calls := 0
			s := optimizerSearchGA(context.Background(), cfg, chunk, tc.limit, rnd, nil, func() bool { return true }, func(vals map[string]float64) optRes {
				calls++
				return optRes{Fitness: float64(calls)}
			})
			if s.Error != "" || calls != tc.proposals || s.Proposals != tc.proposals || !reflect.DeepEqual(s.PopulationSizes, tc.sizes) {
				t.Fatal("bounded population contract differs", s, calls)
			}
		})
	}
}
func TestOptimizerConfigGACancelDeadlineAndInvalidInputs(t *testing.T) {
	for _, name := range []string{"cancelled", "deadline", "admission_closed", "cancel_after_three", "invalid_population", "nil_rng", "nil_context", "nil_allow", "nil_evaluate", "zero_limit"} {
		t.Run(name, func(t *testing.T) {
			cfg, chunk := optimizerConfigGAFixture(t)
			rnd, _, _ := optimizerRandom(cfg)
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			var input context.Context = ctx
			limit, calls := 48, 0
			allow := func() bool { return true }
			evaluate := func(vals map[string]float64) optRes {
				calls++
				if name == "cancel_after_three" && calls == 3 {
					cancel()
				}
				return optRes{Fitness: float64(calls)}
			}
			switch name {
			case "cancelled":
				cancel()
			case "deadline":
				var closeDeadline context.CancelFunc
				input, closeDeadline = context.WithDeadline(ctx, time.Now().Add(-time.Second))
				defer closeDeadline()
			case "admission_closed":
				allow = func() bool { return false }
			case "invalid_population":
				cfg.PopSize = 1
			case "nil_rng":
				rnd = nil
			case "nil_context":
				input = nil
			case "nil_allow":
				allow = nil
			case "nil_evaluate":
				evaluate = nil
			case "zero_limit":
				limit = 0
			}
			s := optimizerSearchGA(input, cfg, chunk, limit, rnd, nil, allow, evaluate)
			want := 0
			if name == "cancel_after_three" {
				want = 3
			}
			if calls != want || s.Proposals != want || s.Stop == "" && s.Error == "" {
				t.Fatal("stopped/invalid GA reached an unpermitted proposal", s, calls)
			}
		})
	}
}
func TestOptimizerConfigGAEliteFitnessReusedWithoutMoreEvaluations(t *testing.T) {
	cfg, chunk := optimizerConfigGAFixture(t)
	chunk.Defs = chunk.Defs[:1]
	chunk.Defs[0].Floats = []float64{0.5, 0.9}
	rnd, _, _ := optimizerRandom(cfg)
	memo := newOptimizerSearchMemo()
	var scores []float64
	computations := 0
	s := optimizerSearchGA(context.Background(), cfg, chunk, 48, rnd, nil, func() bool { return true }, func(vals map[string]float64) optRes {
		c := applyVals(gridBaseCombo(), chunk, vals)
		r, _ := memo.evaluate(c, func() optRes {
			computations++
			return optRes{Cfg: c, Fitness: 10 * c.MinScore, Valid: true}
		})
		scores = append(scores, r.Fitness)
		return r
	})
	if s.Error != "" || s.Proposals != 28 || computations < 1 || computations > 2 {
		t.Fatal(s, computations)
	}
	best := math.Inf(-1)
	for i, score := range scores {
		if i >= cfg.PopSize && i%cfg.PopSize == 0 && score != best {
			t.Fatal("an already measured elite lost fitness", i, score, best)
		}
		if score > best {
			best = score
		}
	}
}
func TestOptimizerConfigGARepeatedRunsAndMemoIsolation(t *testing.T) {
	cfg, chunk := optimizerConfigGAFixture(t)
	replay := func() []string {
		rnd, _, _ := optimizerRandom(cfg)
		memo := newOptimizerSearchMemo()
		var trace []string
		optimizerSearchGA(context.Background(), cfg, chunk, 48, rnd, nil, func() bool { return true }, func(vals map[string]float64) optRes {
			c := applyVals(gridBaseCombo(), chunk, vals)
			trace = append(trace, optComboKey(c))
			r, _ := memo.evaluate(c, func() optRes { return optRes{Cfg: c, Fitness: c.MinScore, Valid: true} })
			return r
		})
		return trace
	}
	if a, b := replay(), replay(); len(a) != 28 || !reflect.DeepEqual(a, b) {
		t.Fatal("same fixed inputs changed GA proposal order")
	}
	c := gridBaseCombo()
	first, _ := newOptimizerSearchMemo().evaluate(c, func() optRes { return optRes{Fitness: 123} })
	second, fresh := newOptimizerSearchMemo().evaluate(c, func() optRes { return optRes{Fitness: -456} })
	if !fresh || first.Fitness != 123 || second.Fitness != -456 {
		t.Fatal("another job inherited cached observations")
	}
}
func TestOptimizerConfigGASharedBudgetRemainsAuthoritative(t *testing.T) {
	cfg, chunk := optimizerConfigGAFixture(t)
	cfg.Folds, cfg.TopK, cfg.MaxRuns, cfg.Stratify = 1, 1, 9, false
	ctx, b, err := newOptimizerResearchContext(context.Background(), cfg, 1)
	if err != nil {
		t.Fatal(err)
	}
	defer b.cancel()
	rnd, _, _ := optimizerRandom(cfg)
	var calls atomic.Int64
	run := optimizerBudgetRunner(ctx, "search", optimizerCountingRunner(&calls))
	s := optimizerSearchGA(ctx, cfg, chunk, 48, rnd, nil, func() bool {
		view := b.snapshot()
		return view.Started < view.Plan.Development
	}, func(vals map[string]float64) optRes {
		run(nil, nil, backtest.BasketParams{})
		return optRes{Fitness: 1}
	})
	if calls.Load() != 6 || b.snapshot().Started != 6 || s.Proposals != 6 || !reflect.DeepEqual(s.PopulationSizes, []int{6}) || s.Stop == "" {
		t.Fatal("GA bypassed shared reservations", s, b.snapshot())
	}
}
