package main

import (
	"context"
	"fmt"
	"math/rand"
	"sort"
	"strconv"
	"sync"
	"time"

	"tradertip/internal/backtest"
)

type optimizerBudgetScope struct{ root, runID string }
type optimizerBudgetPlan struct {
	Total       int `json:"total"`
	Development int `json:"development"`
	Validation  int `json:"validation"`
	Final       int `json:"final"`
	Profiles    int `json:"profiles"`
}
type optimizerBudgetView struct {
	Plan         optimizerBudgetPlan `json:"plan"`
	Admitted     int                 `json:"admitted"`
	Started      int                 `json:"started"`
	ByStage      map[string]int      `json:"byStage"`
	Preparations map[string]int      `json:"preparations"`
	Denied       map[string]int      `json:"denied"`
	Deadline     time.Time           `json:"deadline"`
	RandomSeed   string              `json:"randomSeed"`
	SeedSource   string              `json:"seedSource"`
	TraceEnabled bool                `json:"traceEnabled"`
	Error        string              `json:"error,omitempty"`
}
type optimizerBudgetKey struct{}
type optimizerFinalStageKey struct{}
type optimizerResearchBudget struct {
	mu                                    sync.Mutex
	ctx                                   context.Context
	cancel                                context.CancelFunc
	plan                                  optimizerBudgetPlan
	cfg                                   optCfg
	scope                                 optimizerBudgetScope
	used, started                         int
	buckets, stages, preparations, denied map[string]int
	seedSource, err                       string
}

func optimizerSeed(seed string) (int64, error) {
	value, err := strconv.ParseInt(seed, 10, 64)
	if err != nil || strconv.FormatInt(value, 10) != seed {
		return 0, fmt.Errorf("random_seed must be a canonical signed int64 decimal string")
	}
	return value, nil
}
func optimizerRandom(cfg optCfg) (*rand.Rand, string, error) {
	seed := cfg.RandomSeed
	if seed == "" {
		seed = strconv.FormatInt(time.Now().UnixNano(), 10)
	}
	value, err := optimizerSeed(seed)
	if err != nil {
		return nil, "", err
	}
	return rand.New(rand.NewSource(value)), seed, nil
}
func optimizerOrderTickers(tickers []string) []string {
	out := append([]string(nil), tickers...)
	sort.Strings(out)
	return out
}
func optimizerPlan(cfg optCfg, top int) (optimizerBudgetPlan, error) {
	p := optimizerBudgetPlan{Total: cfg.MaxRuns}
	if err := validateOptCfg(cfg); err != nil {
		return p, err
	}
	if top <= 0 || cfg.Folds >= cfg.MaxRuns || cfg.TopK > cfg.MaxRuns/cfg.Folds {
		return p, fmt.Errorf("configured total budget cannot cover declared validation plan")
	}
	p.Validation = cfg.TopK * cfg.Folds
	p.Final = 1 + cfg.Folds
	groups := top / 3
	if groups > 3 {
		groups = 3
	}
	if cfg.Stratify && groups > 0 {
		if cfg.ProfileRuns > cfg.MaxRuns/groups {
			return p, fmt.Errorf("configured total budget cannot cover declared profile plan")
		}
		p.Profiles = groups * cfg.ProfileRuns
	}
	p.Development = p.Total - p.Validation - p.Final - p.Profiles
	if p.Development < 1 {
		return p, fmt.Errorf("configured total budget cannot cover base, search and reserved later stages")
	}
	return p, nil
}
func newOptimizerResearchContext(ctx context.Context, cfg optCfg, top int, scopes ...optimizerBudgetScope) (context.Context, *optimizerResearchBudget, error) {
	if err := optimizerContextErr(ctx); err != nil {
		return ctx, nil, err
	}
	plan, err := optimizerPlan(cfg, top)
	if err != nil {
		return ctx, nil, err
	}
	_, seed, err := optimizerRandom(cfg)
	if err != nil {
		return ctx, nil, err
	}
	source := "configured"
	if cfg.RandomSeed == "" {
		source = "clock"
	}
	cfg = cloneOptimizerCfg(cfg)
	cfg.RandomSeed = seed
	child, cancel := context.WithTimeout(ctx, time.Duration(cfg.MaxMinutes)*time.Minute)
	b := &optimizerResearchBudget{ctx: child, cancel: cancel, plan: plan, cfg: cfg, seedSource: source, buckets: map[string]int{}, stages: map[string]int{}, preparations: map[string]int{}, denied: map[string]int{}}
	if len(scopes) > 0 {
		b.scope = scopes[0]
		if b.scope.root == "" || b.scope.runID == "" {
			cancel()
			return ctx, nil, fmt.Errorf("optimizer trace scope required")
		}
	}
	return context.WithValue(child, optimizerBudgetKey{}, b), b, nil
}
func optimizerControl(ctx context.Context) *optimizerResearchBudget {
	if ctx == nil {
		return nil
	}
	b, _ := ctx.Value(optimizerBudgetKey{}).(*optimizerResearchBudget)
	return b
}
func optimizerBucket(stage string) string {
	switch stage {
	case "base", "exit_timing", "search", "sensitivity":
		return "development"
	case "validation":
		return "validation"
	case "final", "final_validation", "final_cost_stress":
		return "final"
	case "profile":
		return "profiles"
	}
	return ""
}
func (b *optimizerResearchBudget) fail(err error) {
	b.mu.Lock()
	if b.err == "" {
		b.err = err.Error()
	}
	b.mu.Unlock()
}
func (b *optimizerResearchBudget) error() string { b.mu.Lock(); defer b.mu.Unlock(); return b.err }
func (b *optimizerResearchBudget) canRunFinalStress(folds int) bool {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.err == "" && folds > 0 && folds <= b.plan.Final-b.buckets["final"] && folds <= b.plan.Total-b.used
}

func (b *optimizerResearchBudget) take(stage string) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	if err := optimizerContextErr(b.ctx); err != nil {
		return 0, err
	}
	if b.err != "" {
		return 0, fmt.Errorf("optimizer admission blocked: %s", b.err)
	}
	bucket := optimizerBucket(stage)
	limit := 0
	switch bucket {
	case "development":
		limit = b.plan.Development
	case "validation":
		limit = b.plan.Validation
	case "final":
		limit = b.plan.Final
	case "profiles":
		limit = b.plan.Profiles
	default:
		b.err = "unknown optimizer evaluation stage"
		return 0, fmt.Errorf("%s", b.err)
	}
	if b.used >= b.plan.Total || b.buckets[bucket] >= limit {
		b.denied[stage]++
		err := fmt.Errorf("optimizer %s evaluation budget exhausted", bucket)
		if bucket != "development" {
			b.err = err.Error()
		}
		return 0, err
	}
	b.used++
	b.buckets[bucket]++
	b.stages[stage]++
	return b.used, nil
}
func (b *optimizerResearchBudget) record(event, stage string, sequence int, artifact string) error {
	if b.scope.root == "" {
		return nil
	} // Pure policy tests; every production run supplies its selected store.
	record := map[string]any{"event": event, "jobId": b.scope.runID, "stage": stage, "sequence": sequence, "randomSeed": b.cfg.RandomSeed}
	if artifact != "" {
		record["researchAttemptId"] = artifact
	}
	if err := optRegistryAppend(record, b.scope.root); err != nil {
		b.fail(err)
		return err
	}
	return nil
}
func optimizerBudgetRunner(ctx context.Context, stage string, run optBasketRunner) optBasketRunner {
	if run == nil {
		return nil
	}
	return func(ind interface{}, stocks []backtest.BasketStock, p backtest.BasketParams) *backtest.BasketResult {
		reject := func(err error) *backtest.BasketResult { return backtest.RejectBasketResearch(p, err.Error()) }
		if err := optimizerContextErr(ctx); err != nil {
			return reject(err)
		}
		b := optimizerControl(ctx)
		sequence := 0
		if b != nil {
			var err error
			sequence, err = b.take(stage)
			if err != nil {
				return reject(err)
			}
			if err := b.record("admitted", stage, sequence, ""); err != nil {
				return reject(err)
			}
			if err := optimizerContextErr(ctx); err != nil {
				_ = b.record("cancelled_before_start", stage, sequence, "")
				return reject(err)
			}
			b.mu.Lock()
			b.started++
			b.mu.Unlock()
		}
		result := run(ind, stocks, p)
		if b != nil {
			artifact := ""
			if result != nil && result.Full.Research != nil {
				artifact = result.Full.Research.AttemptID
			}
			// Keep an observed result if the completion trace cannot be written.
			// record latches the error: no further evaluations can start and the
			// terminal report is an error, with the available metrics preserved.
			_ = b.record("returned", stage, sequence, artifact)
		}
		return result
	}
}
func optimizerPreparation(ctx context.Context, stage string) error {
	if err := optimizerContextErr(ctx); err != nil {
		return err
	}
	if b := optimizerControl(ctx); b != nil {
		b.mu.Lock()
		defer b.mu.Unlock()
		if b.err != "" {
			return fmt.Errorf("%s", b.err)
		}
		b.preparations[stage]++
	}
	return nil
}
func optimizerSignals(ctx context.Context, stage string, ind interface{}, stocks []backtest.BasketStock, p backtest.BasketParams) *backtest.SignalCache {
	if err := optimizerPreparation(ctx, stage); err != nil {
		return rejectedBasketCache(err.Error())
	}
	if archive := optimizerArchiveFrom(ctx); archive != nil {
		return precomputeDeclaredBasketSignals(archive.store, archive.profile, ind, stocks, p)
	}
	return precomputeBasketResearchSignals(ind, stocks, p)
}
func (b *optimizerResearchBudget) snapshot() *optimizerBudgetView {
	b.mu.Lock()
	defer b.mu.Unlock()
	copyMap := func(src map[string]int) map[string]int {
		out := map[string]int{}
		for k, v := range src {
			out[k] = v
		}
		return out
	}
	deadline, _ := b.ctx.Deadline()
	return &optimizerBudgetView{Plan: b.plan, Admitted: b.used, Started: b.started, ByStage: copyMap(b.stages), Preparations: copyMap(b.preparations), Denied: copyMap(b.denied), Deadline: deadline, RandomSeed: b.cfg.RandomSeed, SeedSource: b.seedSource, TraceEnabled: b.scope.root != "", Error: b.err}
}
